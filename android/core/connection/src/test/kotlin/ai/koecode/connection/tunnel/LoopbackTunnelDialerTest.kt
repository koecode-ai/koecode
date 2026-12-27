// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.NodeKey
import ai.koecode.connection.engine.TailcatRoute
import ai.koecode.connection.engine.TailcatTunnels
import ai.koecode.connection.engine.TransportDialer
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.tailcatAddress
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.TailcatTunnel
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import ai.koecode.connection.transport.LoopbackTunnel as SocketTailcatTunnel
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertTrue

/**
 * The tunnel dialer against a fake engine over real TLS: what it sends, every answer it can get, the pin, the
 * way of the live KoeWire connection, and the end of that connection.
 */
class LoopbackTunnelDialerTest {
    private val engine = FakeTunnelEngine()
    private val identity = InMemoryIdentityStore()
    private val transport = WebSocketTransport()
    private val log = CopyOnWriteArrayList<Pair<String, Map<String, Any?>>>()
    private val logger = ConnectionLogger { event, fields -> log += event to fields }
    private val pool = Executors.newCachedThreadPool()

    @AfterTest
    fun tearDown() {
        engine.close()
        transport.shutdown()
        pool.shutdownNow()
    }

    private fun way(trust: ServerTrustPolicy = ServerTrustPolicy.Pinned(engine.spkiSha256)) =
        TunnelWay(ConnectionRoute.Host("127.0.0.1"), engine.port, trust)

    private fun dialer(
        tunnels: TailcatTunnels? = null,
        timeouts: TunnelTimeouts = TunnelTimeouts(connectMs = 5_000, answerMs = 5_000),
    ) = LoopbackTunnelDialer("engine-1", TransportDialer(transport, identity, tunnels = tunnels), timeouts, logger)

    private fun LoopbackTunnelDialer.ready(way: TunnelWay = way()): LoopbackTunnelDialer = apply { attach(SESSION, way, supported = true) }

    private fun events(name: String) = log.filter { it.first == name }.map { it.second }

    private fun eventually(condition: () -> Boolean) {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5)
        while (!condition()) {
            check(System.nanoTime() < deadline) { "not within 5 s" }
            Thread.sleep(10)
        }
    }

    @Test
    fun `it sends exactly CONNECT localhost with the device's certificate, and on 200 the stream is the server's`() {
        val tunnels = dialer().ready()
        val tunnel = tunnels.open(5173)
        tunnel.output.write("ping".encodeToByteArray())
        tunnel.output.flush()
        val back = ByteArray(4)
        var read = 0
        while (read < 4) read += tunnel.input.read(back, read, 4 - read)
        assertEquals("ping", back.decodeToString())

        assertEquals(listOf("CONNECT localhost:5173 HTTP/1.1\r\nHost: localhost:5173\r\n\r\n"), engine.requests)
        assertEquals(identity.getOrCreate().certificate, engine.clientCertificates.single())
        assertEquals("http/1.1", engine.alpn.single())
        assertEquals(1, tunnels.openCount)

        tunnel.close()
        assertEquals(0, tunnels.openCount)
        val closed = events("tunnel_closed").single()
        assertEquals("engine-1", closed["engine_id"])
        assertEquals(5173, closed["port"])
        assertEquals("closed", closed["reason"])
        assertEquals(4L, closed["bytes_up"])
        assertEquals(4L, closed["bytes_down"])
        assertFalse(log.toString().contains("ping"), "the log has no content")
    }

    @Test
    fun `bytes that come in the same read as the 200 reach the reader`() {
        val early = "HTTP/1.1 101 Switching Protocols\r\n\r\nhello".encodeToByteArray()
        engine.answer = { FakeTunnelEngine.Answer.Echo(early) }
        val tunnel = dialer().ready().open(3000)
        val got = ByteArray(early.size)
        var read = 0
        while (read < got.size) {
            val n = tunnel.input.read(got, read, got.size - read)
            assertTrue(n > 0)
            read += n
        }
        assertContentEquals(early, got)
        tunnel.close()
    }

    @Test
    fun `every answer but 200 is a failure, once, without a retry`() {
        val cases = listOf(
            "HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n" to { e: TunnelException -> (e as TunnelException.Refused).status == 403 },
            "HTTP/1.1 429 Too Many Requests\r\nConnection: close\r\n\r\n" to { e: TunnelException -> (e as TunnelException.Refused).status == 429 },
            "HTTP/1.1 503 Service Unavailable\r\nConnection: close\r\n\r\n" to { e: TunnelException -> (e as TunnelException.Refused).status == 503 },
            "HTTP/1.1 502 Bad Gateway\r\n\r\n" to { e: TunnelException -> (e as TunnelException.Refused).status == 502 },
            "SSH-2.0-OpenSSH_9.6\r\n\r\n" to { e: TunnelException -> e is TunnelException.Malformed },
            "HTTP/1.1 OK\r\n\r\n" to { e: TunnelException -> e is TunnelException.Malformed },
            "HTTP/1.1 200 OK\r\nX: " + "a".repeat(5_000) + "\r\n\r\n" to { e: TunnelException -> e is TunnelException.TooLarge },
            "HTTP/1.1 20" to { e: TunnelException -> e is TunnelException.ClosedWithoutAnswer },
        )
        val tunnels = dialer().ready()
        for ((index, case) in cases.withIndex()) {
            val (answer, expected) = case
            engine.answer = { FakeTunnelEngine.Answer.Write(answer) }
            val error = assertFailsWith<TunnelException> { tunnels.open(4000 + index) }
            assertTrue(expected(error), "answer ${answer.take(30)}: got $error")
            assertEquals(index + 1, engine.requests.size, "one CONNECT each, no retry")
        }
        assertEquals(0, tunnels.openCount)
        val failed = events("tunnel_failed")
        assertEquals(cases.size, failed.size)
        assertEquals("refused_403", failed.first()["reason"])
        assertEquals(4000, failed.first()["port"])
    }

    @Test
    fun `the answer's head may be 4 KiB, one byte more is too large, and it is awaited 10 seconds by default`() {
        assertEquals(4096, LoopbackTunnelDialer.MAX_HEAD_BYTES)
        assertEquals(10_000, TunnelTimeouts().answerMs)
        fun answer(size: Int): String {
            val start = "HTTP/1.1 200 Connection Established\r\nX: "
            return start + "a".repeat(size - start.length - 4) + "\r\n\r\n"
        }
        val tunnels = dialer().ready()
        engine.answer = { FakeTunnelEngine.Answer.Write(answer(4096)) }
        val tunnel = tunnels.open(5173)
        tunnel.close()
        engine.answer = { FakeTunnelEngine.Answer.Write(answer(4097)) }
        assertIs<TunnelException.TooLarge>(assertFailsWith<TunnelException> { tunnels.open(5174) })
    }

    @Test
    fun `a close without an answer is the engine not letting the device in`() {
        engine.answer = { FakeTunnelEngine.Answer.Close }
        assertIs<TunnelException.ClosedWithoutAnswer>(assertFailsWith<TunnelException> { dialer().ready().open(5173) })
    }

    @Test
    fun `an engine that never answers fails at its time, not later`() {
        engine.answer = { FakeTunnelEngine.Answer.Silent }
        val tunnels = dialer(timeouts = TunnelTimeouts(connectMs = 5_000, answerMs = 300)).ready()
        val started = System.nanoTime()
        assertIs<TunnelException.Timeout>(assertFailsWith<TunnelException> { tunnels.open(5173) })
        val ms = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - started)
        assertTrue(ms < 3_000, "took $ms ms")
    }

    @Test
    fun `at most four tunnels open at once, the others wait their turn and then open`() {
        engine.answer = { FakeTunnelEngine.Answer.Silent }
        val tunnels = dialer(timeouts = TunnelTimeouts(connectMs = 5_000, answerMs = 600)).ready()
        val opens = (1..6).map { pool.submit<TunnelException> { assertFailsWith<TunnelException> { tunnels.open(5173) } } }
        // The first four reach the engine; the other two wait while those wait for their answer.
        eventually { engine.requests.size == 4 }
        Thread.sleep(300)
        assertEquals(4, engine.connections)
        assertEquals(4, engine.requests.size)
        // Each failure gives its turn to the next.
        opens.forEach { assertIs<TunnelException.Timeout>(it.get(5, TimeUnit.SECONDS)) }
        assertEquals(6, engine.requests.size)
    }

    @Test
    fun `a server that is not the pinned engine never gets the CONNECT`() {
        val other = MtlsWebSocketServer.newServerCertificate("Someone-Else")
        val pin = ai.koecode.connection.tls.Spki.sha256(other.certificate)
        val error = assertFailsWith<TunnelException> { dialer().ready(way(ServerTrustPolicy.Pinned(pin))).open(5173) }
        assertIs<TunnelException.PinRejected>(error)
        assertTrue(engine.requests.isEmpty())
    }

    @Test
    fun `without a KoeWire connection, or with an engine without the tunnel, nothing is dialled`() {
        val tunnels = dialer()
        assertIs<TunnelException.NotConnected>(assertFailsWith<TunnelException> { tunnels.open(5173) })
        tunnels.attach(SESSION, way(), supported = false)
        assertIs<TunnelException.Unsupported>(assertFailsWith<TunnelException> { tunnels.open(5173) })
        tunnels.detach(SESSION)
        assertIs<TunnelException.NotConnected>(assertFailsWith<TunnelException> { tunnels.open(5173) })
        Thread.sleep(100)
        assertEquals(0, engine.connections)
        assertTrue(engine.requests.isEmpty())
    }

    @Test
    fun `when the KoeWire connection ends its tunnels close, and no new one opens`() {
        val tunnels = dialer().ready()
        val first = tunnels.open(5173)
        val second = tunnels.open(5174)
        assertEquals(2, tunnels.openCount)

        tunnels.detach(SESSION)
        assertTrue(first.isClosed && second.isClosed)
        assertEquals(0, tunnels.openCount)
        assertTrue(runCatching { first.input.read() }.let { it.isFailure || it.getOrNull() == -1 })
        assertEquals(listOf("p4_closed", "p4_closed"), events("tunnel_closed").map { it["reason"] })
        assertIs<TunnelException.NotConnected>(assertFailsWith<TunnelException> { tunnels.open(5175) })
        assertEquals(2, engine.requests.size)
    }

    @Test
    fun `another connection's end does not close this one's tunnels`() {
        val tunnels = dialer().ready()
        val tunnel = tunnels.open(5173)
        tunnels.detach(Any())
        assertFalse(tunnel.isClosed)
        assertTrue(tunnels.isReady)
        tunnel.close()
    }

    @Test
    fun `a tunnel still waiting for its answer when the connection ends fails at once`() {
        engine.answer = { FakeTunnelEngine.Answer.Silent }
        val tunnels = dialer(timeouts = TunnelTimeouts(connectMs = 5_000, answerMs = 30_000)).ready()
        val opening = pool.submit<Result<LoopbackTunnel>> { runCatching { tunnels.open(5173) } }
        while (engine.requests.isEmpty()) Thread.sleep(10)
        val started = System.nanoTime()
        tunnels.detach(SESSION)
        val result = opening.get(5, TimeUnit.SECONDS)
        assertIs<TunnelException.Ended>(result.exceptionOrNull())
        assertTrue(TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - started) < 3_000)
    }

    @Test
    fun `a new connection on another route closes the old route's tunnels`() {
        val tunnels = dialer().ready()
        val old = tunnels.open(5173)
        val next = Any()
        tunnels.attach(next, way(), supported = true)
        assertTrue(old.isClosed)
        assertEquals("p4_replaced", events("tunnel_closed").single()["reason"])
        val fresh = tunnels.open(5173)
        assertFalse(fresh.isClosed)
        tunnels.detach(next)
        assertTrue(fresh.isClosed)
    }

    @Test
    fun `by Tailcat a tunnel is a new stream to the KoeWire port inside the open tunnel, never a new tunnel`() {
        val socketTunnel = SocketTailcatTunnel(engine.port)
        val starts = AtomicInteger()
        val route = TailcatRoute(tailcatAddress(), NodeKey.generate())
        var open: TailcatTunnel? = socketTunnel
        val tailcat = object : TailcatTunnels {
            override suspend fun tunnel(route: TailcatRoute): TailcatTunnel {
                starts.incrementAndGet()
                return socketTunnel
            }

            override fun opened(route: TailcatRoute): TailcatTunnel? = open
        }
        val tunnels = dialer(tailcat)
        tunnels.attach(SESSION, TunnelWay(ConnectionRoute.Tailcat, 8765, ServerTrustPolicy.Pinned(engine.spkiSha256), route), supported = true)
        val tunnel = tunnels.open(5173)
        assertEquals(listOf(8765), socketTunnel.ports)
        assertEquals(listOf("CONNECT localhost:5173 HTTP/1.1\r\nHost: localhost:5173\r\n\r\n"), engine.requests)
        assertEquals(identity.getOrCreate().certificate, engine.clientCertificates.single())
        tunnel.close()

        // The connection's tunnel is gone: no tunnel is started for it.
        open = null
        assertIs<TunnelException.Unreachable>(assertFailsWith<TunnelException> { tunnels.open(5173) })
        assertEquals(0, starts.get())
        assertEquals(1, socketTunnel.opened.get())
    }

    @Test
    fun `an engine that cannot be reached fails as unreachable`() {
        val closedPort = engine.port
        engine.close()
        val error = assertFailsWith<TunnelException> {
            dialer().ready(TunnelWay(ConnectionRoute.Host("127.0.0.1"), closedPort, ServerTrustPolicy.Pinned(engine.spkiSha256))).open(5173)
        }
        assertIs<TunnelException.Unreachable>(error)
    }

    private companion object {
        val SESSION = Any()
    }
}
