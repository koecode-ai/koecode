// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.tunnel.LoopbackTunnelDialer
import java.io.IOException
import java.net.ConnectException
import java.net.InetSocketAddress
import java.net.Socket
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** The preview's proxy lives only while a preview is on screen, and loopback waits for WebView's override. */
class PreviewProxiesTest {
    private class FakeOverride(override val isSupported: Boolean = true) : ProxyOverride {
        val sets = mutableListOf<Pair<String, Int>>()
        val pending = mutableListOf<(Boolean) -> Unit>()
        var clears = 0

        override fun set(host: String, port: Int, done: (Boolean) -> Unit) {
            sets += host to port
            pending += done
        }

        override fun clear() {
            clears++
        }
    }

    private val override = FakeOverride()
    private val logged = mutableListOf<String>()
    private val logger = ConnectionLogger { event, _ -> logged += event }
    private val dialers = mapOf(
        "a" to LoopbackTunnelDialer("a", { _, _ -> throw IOException("no engine in this test") }),
        "b" to LoopbackTunnelDialer("b", { _, _ -> throw IOException("no engine in this test") }),
    )

    private fun proxies(over: ProxyOverride = override) = PreviewProxies(dialer = { dialers[it] }, override = over, logger = logger)

    private fun accepts(port: Int): Boolean = try {
        Socket().use { it.connect(InetSocketAddress("127.0.0.1", port), 1_000) }
        true
    } catch (_: ConnectException) {
        false
    }

    @Test
    fun loopbackIsReadyOnlyOnceTheOverrideIsInForce() {
        val lease = proxies().open("a")
        assertEquals(PreviewRoute.Starting, lease.state.value)
        val (host, port) = override.sets.single()
        assertEquals("127.0.0.1", host)
        assertTrue(accepts(port))
        override.pending.single()(true)
        val ready = lease.state.value as PreviewRoute.Ready
        assertEquals(port, ready.proxy.port)
        assertTrue(ready.auth.answers("127.0.0.1", ready.proxy.credentials.realm))
        lease.close()
    }

    @Test
    fun closingStopsTheProxyAndClearsTheOverride() {
        val lease = proxies().open("a")
        override.pending.single()(true)
        val proxy = (lease.state.value as PreviewRoute.Ready).proxy
        assertTrue(accepts(proxy.port))
        lease.close()
        assertEquals(PreviewRoute.Stopped, lease.state.value)
        assertFalse(proxy.isRunning)
        assertEquals(0, proxy.connectionCount)
        assertFalse(accepts(proxy.port))
        assertEquals(1, override.clears)
    }

    /**
     * While a preview page lives, closing its lease never clears the override: loopback goes to a listener of the
     * app's own that resets every connection unread, until no page lives.
     */
    @Test
    fun whileAPageLivesLoopbackGoesToARefusingListenerNeverDirect() {
        val proxies = proxies()
        proxies.pageOpened()
        // A page with no lease yet: refused from the start.
        val (host, refusing) = override.sets.single()
        assertEquals("127.0.0.1", host)
        val lease = proxies.open("a")
        override.pending.last()(true)
        assertTrue(proxies.loopbackReady("a"))
        assertFalse(proxies.loopbackReady("b"))
        assertTrue(proxies.loopbackReady(null))
        lease.close()
        assertFalse(proxies.loopbackReady("a"))
        assertEquals(0, override.clears)
        assertEquals(refusing, override.sets.last().second)
        assertRefused(refusing)

        proxies.pageClosed()
        assertEquals(1, override.clears)
        assertFalse(accepts(refusing))
    }

    /** A page destroyed while its lease is open: the lease's close clears the override, nothing stays listening. */
    @Test
    fun theLastPageGoneBeforeItsLeaseClosesClearsOnClose() {
        val proxies = proxies()
        proxies.pageOpened()
        val refusing = override.sets.single().second
        assertRefused(refusing)
        val lease = proxies.open("a")
        proxies.pageClosed()
        assertEquals(0, override.clears)
        lease.close()
        assertEquals(1, override.clears)
        assertFalse(accepts(refusing))
    }

    /**
     * Something listens on [port] (no other app can take it) and resets each connection at once, maybe even before
     * the connect returns: nothing is answered.
     */
    private fun assertRefused(port: Int) {
        Socket().use { socket ->
            val read = try {
                socket.connect(InetSocketAddress("127.0.0.1", port), 1_000)
                socket.soTimeout = 2_000
                socket.getOutputStream().write("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n".toByteArray())
                socket.getInputStream().read()
            } catch (e: ConnectException) {
                throw AssertionError("nothing listens on $port", e)
            } catch (_: IOException) {
                -1
            }
            assertEquals(-1, read)
        }
    }

    @Test
    fun anOverrideThatFailsLeavesNoProxyAndLoadsNoLoopback() {
        val lease = proxies().open("a")
        override.pending.single()(false)
        assertEquals(PreviewRoute.Unavailable, lease.state.value)
        assertFalse(accepts(override.sets.single().second))
        assertTrue("preview_proxy_override_failed" in logged)
    }

    @Test
    fun aWebViewWithoutTheOverrideStartsNoProxyAndSaysSoOnce() {
        val unsupported = FakeOverride(isSupported = false)
        val proxies = proxies(unsupported)
        assertEquals(PreviewRoute.Unavailable, proxies.open("a").state.value)
        assertEquals(PreviewRoute.Unavailable, proxies.open("a").state.value)
        assertTrue(unsupported.sets.isEmpty())
        assertEquals(1, logged.count { it == "preview_proxy_unsupported" })
    }

    @Test
    fun anEngineNotPairedHasNoProxy() {
        val lease = proxies().open("gone")
        assertEquals(PreviewRoute.Unavailable, lease.state.value)
        assertTrue(override.sets.isEmpty())
    }

    @Test
    fun anotherPreviewReplacesTheOneBefore() {
        val proxies = proxies()
        val first = proxies.open("a")
        val firstPort = override.sets.single().second
        val second = proxies.open("b")
        assertEquals(PreviewRoute.Stopped, first.state.value)
        assertFalse(accepts(firstPort))
        assertSame(second, proxies.active)
        // The first one's late confirmation changes nothing.
        override.pending[0](true)
        assertEquals(PreviewRoute.Stopped, first.state.value)
        assertEquals(PreviewRoute.Starting, second.state.value)
        override.pending[1](true)
        assertNotNull(second.state.value as? PreviewRoute.Ready)
        // The first one closed again (its screen leaving late) does not clear the second one's override.
        val clears = override.clears
        first.close()
        assertEquals(clears, override.clears)
        assertNotNull(second.state.value as? PreviewRoute.Ready)
        second.close()
        assertNull(proxies.active)
    }

    @Test
    fun eachStayOnScreenHasNewCredentials() {
        val proxies = proxies()
        val first = proxies.open("a")
        override.pending.last()(true)
        val one = (first.state.value as PreviewRoute.Ready).proxy.credentials
        first.close()
        val second = proxies.open("a")
        override.pending.last()(true)
        val two = (second.state.value as PreviewRoute.Ready).proxy.credentials
        if (one.realm == two.realm || one.password == two.password) fail("the credentials of a new proxy are new")
        second.close()
    }
}
