// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.TransportDialer
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.WebSocketTransport
import java.io.IOException
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketTimeoutException
import java.util.Base64
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicLong
import kotlin.concurrent.thread
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertTrue
import kotlin.test.fail

/**
 * The preview's local proxy against a fake engine over real TLS (the same tunnel dialer the app uses) and a
 * fake «internet» for the targets that are dialled directly. Each defence of the proxy has a test here that
 * fails without it: credentials, proxy form only, the literal loopback decision, the main-frame gate, the
 * limits, what the engine answers, the end of the KoeWire connection, and stop.
 */
class LoopbackProxyTest {
    private val engine = FakeTunnelEngine()
    private val identity = InMemoryIdentityStore()
    private val transport = WebSocketTransport()
    private val log = CopyOnWriteArrayList<Pair<String, Map<String, Any?>>>()
    private val logger = ConnectionLogger { event, fields -> log += event to fields }
    private val clock = AtomicLong(1_000_000)
    private val internet = EchoServer()
    private val dialled = CopyOnWriteArrayList<String>()
    private val direct = DirectDialer { host, port, _ ->
        dialled += "$host:$port"
        Socket(InetAddress.getLoopbackAddress(), internet.port)
    }
    private val failures = CopyOnWriteArrayList<Pair<Int, String>>()
    private val proxies = CopyOnWriteArrayList<LoopbackProxy>()
    private val clients = CopyOnWriteArrayList<Socket>()

    private val tunnels = LoopbackTunnelDialer(
        "engine-1",
        TransportDialer(transport, identity),
        TunnelTimeouts(connectMs = 5_000, answerMs = 2_000),
        logger,
    ).apply { attach(SESSION, TunnelWay(ConnectionRoute.Host("127.0.0.1"), engine.port, ServerTrustPolicy.Pinned(engine.spkiSha256)), true) }

    @AfterTest
    fun tearDown() {
        clients.forEach { runCatching { it.close() } }
        proxies.forEach { it.stop() }
        engine.close()
        internet.close()
        transport.shutdown()
    }

    private fun proxy(limits: ProxyLimits = ProxyLimits()): LoopbackProxy =
        LoopbackProxy.start(tunnels, direct, limits, logger, clock::get, onTunnelFailed = { port, e -> failures += port to e.reason })
            .also { proxies += it }

    private fun LoopbackProxy.client(): Socket = Socket(InetAddress.getByName("127.0.0.1"), port).apply {
        soTimeout = 5_000
        clients += this
    }

    private fun LoopbackProxy.auth(): String = authFor(credentials)

    private fun authFor(credentials: ProxyCredentials): String =
        "Proxy-Authorization: Basic " +
            Base64.getEncoder().encodeToString("${credentials.username}:${credentials.password}".toByteArray()) + "\r\n"

    // The tunnel through the proxy

    @Test
    fun `a CONNECT to localhost with the credentials is a tunnel to the engine, CONNECT localhost and nothing else`() {
        val proxy = proxy()
        val client = proxy.client()
        client.send("CONNECT localhost:5173 HTTP/1.1\r\nHost: localhost:5173\r\n${proxy.auth()}\r\n")
        assertEquals("HTTP/1.1 200 Connection Established", client.readHead().lines().first())
        client.send("ping")
        assertEquals("ping", client.readExactly(4).decodeToString())

        assertEquals(listOf("CONNECT localhost:5173 HTTP/1.1\r\nHost: localhost:5173\r\n\r\n"), engine.requests)
        assertTrue(engine.requests.none { "Proxy-Authorization" in it }, "the credentials do not go to the engine")
        assertEquals(emptyList(), dialled)
        assertEquals(1, tunnels.openCount)
        client.close()
        eventually { tunnels.openCount == 0 && proxy.connectionCount == 0 }
    }

    @Test
    fun `every loopback literal, other ports and the engine's own port go to the engine as CONNECT localhost, never to the device`() {
        val proxy = proxy()
        val cases = listOf(
            "CONNECT localhost:8765" to 8765,
            "CONNECT localhost:22" to 22,
            "CONNECT 127.0.0.1:5174" to 5174,
            "CONNECT 127.9.9.9:5175" to 5175,
            "CONNECT [::1]:5176" to 5176,
            "CONNECT 0.0.0.0:5177" to 5177,
            "CONNECT [::]:5178" to 5178,
            "CONNECT app.localhost:5179" to 5179,
            "GET http://127.0.0.1:3000/api" to 3000,
            "GET http://[::1]:3001/" to 3001,
            "GET http://LOCALHOST:3002/" to 3002,
            "GET http://localhost/" to 80,
        )
        for ((line, port) in cases) {
            val client = proxy.client()
            client.send("$line HTTP/1.1\r\nHost: x\r\n${proxy.auth()}\r\n")
            client.readHead()
            assertEquals("CONNECT localhost:$port HTTP/1.1", engine.requests.last().lines().first(), line)
            client.close()
        }
        assertEquals(cases.size, engine.requests.size)
        assertEquals(emptyList(), dialled, "nothing for loopback is dialled from the device")
    }

    @Test
    fun `the engine's refusal reaches the web view as that request's failure`() {
        engine.answer = { FakeTunnelEngine.Answer.Write("HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n") }
        val proxy = proxy()
        val client = proxy.client()
        client.send("CONNECT localhost:8765 HTTP/1.1\r\n${proxy.auth()}\r\n")
        assertEquals("HTTP/1.1 403 Forbidden", client.readHead().lines().first())
        assertTrue(client.closedByPeer())
        assertEquals(listOf(8765 to "refused_403"), failures)
    }

    @Test
    fun `an absolute URL is forwarded in origin form, the Host and every header as they were, without the proxy's`() {
        val proxy = proxy()
        val client = proxy.client()
        client.send(
            "GET http://localhost:5173/src/main.ts?t=1 HTTP/1.1\r\nHost: localhost:5173\r\n${proxy.auth()}" +
                "Proxy-Connection: keep-alive\r\nAccept: */*\r\nCookie: a=b\r\n\r\n",
        )
        val forwarded = client.readHead()
        assertEquals("GET /src/main.ts?t=1 HTTP/1.1\r\nHost: localhost:5173\r\nAccept: */*\r\nCookie: a=b\r\n\r\n", forwarded)
        assertEquals("CONNECT localhost:5173 HTTP/1.1", engine.requests.single().lines().first())
        assertFalse(forwarded.contains(proxy.credentials.password))
    }

    @Test
    fun `an absolute URL without a path or with only a query becomes slash`() {
        val proxy = proxy()
        for ((url, origin) in listOf("http://localhost:5173" to "/", "http://localhost:5173?x=1" to "/?x=1")) {
            val client = proxy.client()
            client.send("GET $url HTTP/1.1\r\nHost: localhost:5173\r\n${proxy.auth()}\r\n")
            assertEquals("GET $origin HTTP/1.1", client.readHead().lines().first())
            client.close()
        }
    }

    @Test
    fun `bodies by length and chunked go through as they are`() {
        val proxy = proxy()
        val client = proxy.client()
        val sized = "POST http://localhost:5173/api HTTP/1.1\r\nHost: localhost:5173\r\n${proxy.auth()}Content-Length: 5\r\n\r\nhello"
        client.send(sized)
        assertEquals("POST /api HTTP/1.1\r\nHost: localhost:5173\r\nContent-Length: 5\r\n\r\n", client.readHead())
        assertEquals("hello", client.readExactly(5).decodeToString())

        val chunked = "3;x=y\r\nabc\r\n0\r\nTrailer: 1\r\n\r\n"
        client.send("POST http://localhost:5173/api HTTP/1.1\r\nHost: localhost:5173\r\nTransfer-Encoding: chunked\r\n\r\n$chunked")
        assertEquals("POST /api HTTP/1.1\r\nHost: localhost:5173\r\nTransfer-Encoding: chunked\r\n\r\n", client.readHead())
        assertEquals(chunked, client.readExactly(chunked.length).decodeToString())
        assertEquals(1, engine.requests.size, "the same target keeps its tunnel")
    }

    @Test
    fun `a request to another target on the same connection gets its own tunnel and the previous one is closed`() {
        val proxy = proxy()
        val client = proxy.client()
        client.send("GET http://localhost:5173/ HTTP/1.1\r\nHost: localhost:5173\r\n${proxy.auth()}\r\n")
        assertEquals("GET / HTTP/1.1", client.readHead().lines().first())
        client.send("GET http://localhost:3000/api HTTP/1.1\r\nHost: localhost:3000\r\n\r\n")
        assertEquals("GET /api HTTP/1.1\r\nHost: localhost:3000\r\n\r\n", client.readHead())
        assertEquals(listOf("CONNECT localhost:5173 HTTP/1.1", "CONNECT localhost:3000 HTTP/1.1"), engine.requests.map { it.lines().first() })
        eventually { tunnels.openCount == 1 }
        assertEquals("next_target", log.first { it.first == "tunnel_closed" }.second["reason"])

        // And from loopback to a host that is not: it leaves the tunnel too.
        client.send("GET http://example.com/ HTTP/1.1\r\nHost: example.com\r\n\r\n")
        assertEquals("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n", client.readHead())
        assertEquals(listOf("example.com:80"), dialled)
        eventually { tunnels.openCount == 0 }
        assertEquals(2, engine.requests.size)
    }

    @Test
    fun `bytes the engine sends with its 200 reach the client after the proxy's 200`() {
        val early = "HTTP/1.1 101 Switching Protocols\r\n\r\nhello"
        engine.answer = { FakeTunnelEngine.Answer.Echo(early.encodeToByteArray()) }
        val proxy = proxy()
        val client = proxy.client()
        client.send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n")
        assertEquals("HTTP/1.1 200 Connection Established\r\n\r\n", client.readHead())
        assertContentEquals(early.encodeToByteArray(), client.readExactly(early.length))
    }

    // Hosts that are not loopback

    @Test
    fun `hosts that are not loopback, also names that would resolve to it, are dialled directly and never tunnelled`() {
        val proxy = proxy()
        val hosts = listOf("example.com:80", "evil.example:5173", "localhost.evil.com:5173", "127.0.0.1.nip.io:5173", "[::ffff:192.168.1.10]:5173")
        for (host in hosts) {
            for (line in listOf("CONNECT $host", "GET http://$host/")) {
                val client = proxy.client()
                client.send("$line HTTP/1.1\r\nHost: $host\r\n${proxy.auth()}\r\n")
                val head = client.readHead()
                if (line.startsWith("CONNECT")) assertEquals("HTTP/1.1 200 Connection Established\r\n\r\n", head)
                client.close()
            }
        }
        assertEquals(hosts.flatMap { listOf(it, it) }, dialled)
        assertEquals(emptyList(), engine.requests, "no tunnel for a host that is not loopback")
    }

    @Test
    fun `the system dialer refuses a name or address that lands on the device's own loopback`() {
        val local = ServerSocket(0, 1, InetAddress.getLoopbackAddress())
        local.use {
            assertFailsWith<IOException> { DirectDialer.SYSTEM.dial("[::ffff:127.0.0.1]", it.localPort, 1_000) }
            assertFailsWith<IOException> { DirectDialer.SYSTEM.dial("127.0.0.2", it.localPort, 1_000) }
        }
    }

    // Another app on the device

    @Test
    fun `without the credentials, with wrong ones or with a previous run's, it answers 407 and the engine gets nothing`() {
        val previous = proxy().also { it.stop() }.credentials
        val proxy = proxy()
        assertNotEquals(previous.password, proxy.credentials.password)
        val wrong = "Proxy-Authorization: Basic " + Base64.getEncoder().encodeToString("user:pass".toByteArray()) + "\r\n"
        val attempts = listOf("", wrong, authFor(previous), "Proxy-Authorization: Bearer ${proxy.credentials.password}\r\n")
        for (auth in attempts) {
            for (line in listOf("CONNECT localhost:5173", "GET http://localhost:5173/")) {
                val client = proxy.client()
                client.send("$line HTTP/1.1\r\nHost: localhost:5173\r\n$auth\r\n")
                val head = client.readHead()
                assertEquals("HTTP/1.1 407 Proxy Authentication Required", head.lines().first())
                assertTrue("Proxy-Authenticate: Basic realm=\"${proxy.credentials.realm}\"" in head)
                assertTrue(client.closedByPeer())
            }
        }
        assertEquals(emptyList(), engine.requests)
        assertEquals(emptyList(), dialled)
    }

    @Test
    fun `the credentials are random for each run and never in the log`() {
        val a = proxy()
        val b = proxy()
        assertNotEquals(a.credentials.username, b.credentials.username)
        assertNotEquals(a.credentials.password, b.credentials.password)
        assertNotEquals(a.credentials.realm, b.credentials.realm)
        assertTrue(a.credentials.password.length >= 32)
        val client = a.client()
        client.send("CONNECT localhost:5173 HTTP/1.1\r\n${a.auth()}\r\n")
        client.readHead()
        a.stop()
        val text = log.toString() + a.credentials.toString()
        for (secret in listOf(a.credentials.username, a.credentials.password, b.credentials.password)) assertFalse(secret in text)
    }

    @Test
    fun `it listens on 127_0_0_1 alone`() {
        val proxy = proxy()
        assertEquals("127.0.0.1", proxy.host)
        assertFailsWith<IOException> { Socket().use { it.connect(InetSocketAddress("::1", proxy.port), 1_000) } }
        val outside = NetworkInterface.networkInterfaces().toList().filter { it.isUp && !it.isLoopback }
            .flatMap { it.inetAddresses.toList() }.firstOrNull { it is Inet4Address }
        if (outside != null) assertFailsWith<IOException> { Socket().use { it.connect(InetSocketAddress(outside, proxy.port), 1_000) } }
    }

    // A page rebound to the proxy's port, and malformed requests

    @Test
    fun `a request in origin form gets 400 and is closed, with the credentials or without`() {
        val proxy = proxy()
        for (auth in listOf("", proxy.auth())) {
            val client = proxy.client()
            client.send("GET / HTTP/1.1\r\nHost: evil.example:${proxy.port}\r\n$auth\r\n")
            assertEquals("HTTP/1.1 400 Bad Request", client.readHead().lines().first())
            assertTrue(client.closedByPeer())
        }
        assertEquals(emptyList(), engine.requests)
        assertEquals(emptyList(), dialled)
    }

    @Test
    fun `malformed requests get 400, send nothing to the engine and the proxy goes on serving`() {
        val proxy = proxy()
        val auth = proxy.auth()
        val cases = listOf(
            "CONNECT localhost HTTP/1.1\r\n$auth\r\n",
            "CONNECT localhost: HTTP/1.1\r\n$auth\r\n",
            "CONNECT localhost:0 HTTP/1.1\r\n$auth\r\n",
            "CONNECT localhost:65536 HTTP/1.1\r\n$auth\r\n",
            "CONNECT localhost:99999 HTTP/1.1\r\n$auth\r\n",
            "CONNECT ::1:5173 HTTP/1.1\r\n$auth\r\n",
            "CONNECT user@localhost:5173 HTTP/1.1\r\n$auth\r\n",
            "GET http://localhost:0/ HTTP/1.1\r\n$auth\r\n",
            "GET http://localhost:70000/ HTTP/1.1\r\n$auth\r\n",
            "CONNECT localhost:5173 HTTP/1.0\r\n$auth\r\n",
            "GET http://localhost:5173/ HTTP/2.0\r\n$auth\r\n",
            "GET http://localhost:5173/\r\n$auth\r\n",
            "GET localhost:5173 HTTP/1.1\r\n$auth\r\n",
            "POST * HTTP/1.1\r\n$auth\r\n",
            "GET https://localhost:5173/ HTTP/1.1\r\n$auth\r\n",
            "GET ftp://localhost:5173/ HTTP/1.1\r\n$auth\r\n",
            "GET http://localhost:5173/#x HTTP/1.1\r\n$auth\r\n",
            "GET  http://localhost:5173/ HTTP/1.1\r\n$auth\r\n",
            "G(T http://localhost:5173/ HTTP/1.1\r\n$auth\r\n",
            "GET http://localhost:5173/ HTTP/1.1\r\nX: 1\r\n folded\r\n$auth\r\n",
            "GET http://localhost:5173/ HTTP/1.1\r\nNo colon\r\n$auth\r\n",
            "GET http://localhost:5173/ HTTP/1.1\r\nBad\n: 1\r\n$auth\r\n",
            "POST http://localhost:5173/ HTTP/1.1\r\nContent-Length: 3\r\nTransfer-Encoding: chunked\r\n$auth\r\n",
            "POST http://localhost:5173/ HTTP/1.1\r\nContent-Length: 3\r\nContent-Length: 4\r\n$auth\r\n",
            "POST http://localhost:5173/ HTTP/1.1\r\nContent-Length: -1\r\n$auth\r\n",
            "POST http://localhost:5173/ HTTP/1.1\r\nTransfer-Encoding: gzip, chunked\r\n$auth\r\n",
            "GET http://localhost:5173/ HTTP/1.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n$auth\r\n",
            "GET http://localhost:5173/ HTTP/1.1\r\nX: " + "a".repeat(5_000) + "\r\n$auth\r\n",
        )
        for (case in cases) {
            val client = proxy.client()
            client.send(case)
            assertEquals("HTTP/1.1 400 Bad Request", client.readHead().lines().first(), case.take(80))
            assertTrue(client.closedByPeer(), case.take(80))
        }
        assertEquals(emptyList(), engine.requests)
        assertEquals(emptyList(), dialled)

        val client = proxy.client()
        client.send("CONNECT localhost:5173 HTTP/1.1\r\n$auth\r\n")
        assertEquals("HTTP/1.1 200 Connection Established", client.readHead().lines().first())
    }

    @Test
    fun `after a refusal a client that trickles bytes is closed within the drain's time, not held`() {
        val proxy = proxy()
        val client = proxy.client()
        client.send("GET / HTTP/1.1\r\n\r\n")
        assertEquals("HTTP/1.1 400 Bad Request", client.readHead().lines().first())
        val started = System.nanoTime()
        val writeFailed = java.util.concurrent.CountDownLatch(1)
        val trickling = thread(isDaemon = true) {
            try {
                while (true) {
                    Thread.sleep(300)
                    client.send("x")
                }
            } catch (_: IOException) {
                writeFailed.countDown()
            } catch (_: InterruptedException) {
                // The test ended.
            }
        }
        // The answer ends with a half close at once; the slot is what a trickle must not hold.
        while (proxy.connectionCount > 0) {
            val elapsedMs = (System.nanoTime() - started) / 1_000_000
            if (elapsedMs > 2_000) fail("still held after $elapsedMs ms, a byte every 300 ms")
            Thread.sleep(20)
        }
        assertTrue(writeFailed.await(3, java.util.concurrent.TimeUnit.SECONDS), "the socket is closed, the trickle's writes fail")
        trickling.interrupt()
        trickling.join(2_000)
    }

    @Test
    fun `a head of exactly the limit is read, one byte more is not`() {
        val proxy = proxy()
        val base = "CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}X: \r\n\r\n"
        val fits = base.replace("X: ", "X: " + "a".repeat(ProxyLimits().maxHeadBytes - base.length))
        assertEquals(4096, fits.length)
        proxy.client().apply { send(fits) }.also { assertEquals("HTTP/1.1 200 Connection Established", it.readHead().lines().first()) }
        val over = fits.replace("X: ", "X: a")
        proxy.client().apply { send(over) }.also { assertEquals("HTTP/1.1 400 Bad Request", it.readHead().lines().first()) }
    }

    @Test
    fun `a head that has not arrived in 10 seconds is closed, without an answer, and others are still served`() {
        val proxy = proxy()
        val slow = proxy.client()
        slow.send("CONNECT localhost:5173 HTTP/1.1\r\n")
        val idle = proxy.client()
        Thread.sleep(600)
        assertTrue(slow.stillOpen() && idle.stillOpen(), "nothing closes before the time is up")
        clock.addAndGet(9_000)
        Thread.sleep(600)
        assertTrue(slow.stillOpen(), "9 s is not yet 10")
        clock.addAndGet(1_001)
        assertTrue(slow.closedByPeer(), "closed once 10 s passed")
        assertTrue(idle.closedByPeer(), "a connection that never sent a byte too")
        assertEquals(emptyList(), engine.requests)

        val client = proxy.client()
        client.send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n")
        assertEquals("HTTP/1.1 200 Connection Established", client.readHead().lines().first())
    }

    @Test
    fun `an idle kept-alive connection waits for its next request, which then has its own time`() {
        val proxy = proxy()
        val client = proxy.client()
        client.send("GET http://localhost:5173/ HTTP/1.1\r\nHost: localhost:5173\r\n${proxy.auth()}\r\n")
        client.readHead()
        clock.addAndGet(60_000)
        Thread.sleep(600)
        assertTrue(client.stillOpen(), "idle between requests is not slow")
        client.send("GET http://localhost:5173/a HTTP/1.1\r\n")
        Thread.sleep(300)
        clock.addAndGet(10_001)
        assertTrue(client.closedByPeer(), "a next head that started must end within its time")
    }

    // Any page

    @Test
    fun `it tunnels loopback from its start, whatever the page shows, as a browser on the engine's computer`() {
        // A site of the internet in the preview, or its sign-in coming back to localhost (OAuth): the proxy is not
        // told what the main frame shows.
        val proxy = proxy()
        val callback = proxy.client().apply {
            send("GET http://localhost:3000/callback?code=1 HTTP/1.1\r\nHost: localhost:3000\r\n${proxy.auth()}\r\n")
        }
        assertEquals("GET /callback?code=1 HTTP/1.1", callback.readHead().lines().first())
        val connect = proxy.client().apply { send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n") }
        assertEquals("HTTP/1.1 200 Connection Established", connect.readHead().lines().first())
        assertEquals(listOf("CONNECT localhost:3000 HTTP/1.1", "CONNECT localhost:5173 HTTP/1.1"), engine.requests.map { it.lines().first() })
        assertEquals(emptyList(), dialled, "the device's loopback is never dialled")
    }

    // What the engine answers

    @Test
    fun `every failure of the engine is an error for that request, once, logged with its port and reason, and the tunnel stays usable`() {
        val cases = listOf(
            "HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n" to ("403" to "refused_403"),
            "HTTP/1.1 429 Too Many Requests\r\n\r\n" to ("429" to "refused_429"),
            "HTTP/1.1 503 Service Unavailable\r\n\r\n" to ("503" to "refused_503"),
            "HTTP/1.1 302 Found\r\n\r\n" to ("502" to "refused_302"),
            "SSH-2.0-OpenSSH_9.6\r\n\r\n" to ("502" to "malformed"),
            "HTTP/1.1 200 OK\r\nX: " + "a".repeat(5_000) + "\r\n\r\n" to ("502" to "too_large"),
            "HTTP/1.1 20" to ("502" to "closed"),
        )
        val proxy = proxy()
        for ((index, case) in cases.withIndex()) {
            val (answer, expected) = case
            engine.answer = { FakeTunnelEngine.Answer.Write(answer) }
            val port = 5000 + index
            val client = proxy.client()
            client.send("CONNECT localhost:$port HTTP/1.1\r\n${proxy.auth()}\r\n")
            assertEquals(expected.first, client.readHead().lines().first().split(' ')[1], answer.take(30))
            assertTrue(client.closedByPeer())
            assertEquals(port to expected.second, failures.last())
            assertEquals(index + 1, engine.requests.size, "no retry")
            val failed = log.last { it.first == "tunnel_failed" }.second
            assertEquals(port, failed["port"])
            assertEquals(expected.second, failed["reason"])
        }
        engine.answer = { FakeTunnelEngine.Answer.Close }
        proxy.client().apply { send("CONNECT localhost:6000 HTTP/1.1\r\n${proxy.auth()}\r\n") }
            .also { assertEquals("HTTP/1.1 502 Bad Gateway", it.readHead().lines().first()) }

        engine.answer = { FakeTunnelEngine.Answer.Echo() }
        assertTrue(tunnels.isReady)
        proxy.client().apply { send("CONNECT localhost:6001 HTTP/1.1\r\n${proxy.auth()}\r\n") }
            .also { assertEquals("HTTP/1.1 200 Connection Established", it.readHead().lines().first()) }
    }

    @Test
    fun `an engine that never answers fails at the dialer's time limit with 504`() {
        engine.answer = { FakeTunnelEngine.Answer.Silent }
        val proxy = proxy()
        val client = proxy.client()
        client.send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n")
        assertEquals("HTTP/1.1 504 Gateway Timeout", client.readHead().lines().first())
        assertEquals(listOf(5173 to "timeout"), failures)
        assertEquals(1, engine.requests.size)
    }

    // Exhaustion

    @Test
    fun `the 65th connection is closed as it is accepted, without a tunnel`() {
        val proxy = proxy()
        val held = (1..64).map { proxy.client() }
        eventually { proxy.connectionCount == 64 }
        val extra = proxy.client()
        assertTrue(extra.closedByPeer(), "closed at once")
        extra.runCatching { send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n") }
        assertEquals(emptyList(), engine.requests)
        assertTrue(log.any { it.first == "proxy_full" })

        held.first().close()
        eventually { proxy.connectionCount == 63 }
        val next = proxy.client()
        next.send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n")
        assertEquals("HTTP/1.1 200 Connection Established", next.readHead().lines().first())
    }

    @Test
    fun `100 requests against an engine that answers 503 make at most 100 CONNECTs and leave the connection ready`() {
        engine.answer = { FakeTunnelEngine.Answer.Write("HTTP/1.1 503 Service Unavailable\r\n\r\n") }
        val proxy = proxy()
        val workers = (0 until 4).map { worker ->
            thread {
                repeat(25) {
                    val client = Socket(InetAddress.getByName("127.0.0.1"), proxy.port).apply { soTimeout = 10_000 }
                    client.use {
                        it.send("CONNECT localhost:${5000 + worker} HTTP/1.1\r\n${proxy.auth()}\r\n")
                        assertEquals("HTTP/1.1 503 Service Unavailable", it.readHead().lines().first())
                    }
                }
            }
        }
        workers.forEach { it.join(60_000) }
        assertEquals(100, engine.requests.size)
        assertEquals(100, failures.size)
        assertTrue(tunnels.isReady)
        assertEquals(0, tunnels.openCount)
    }

    // The KoeWire connection ends

    @Test
    fun `when the KoeWire connection ends every tunnel is cut and nothing new is sent until it is back`() {
        val proxy = proxy()
        val open = (5173..5175).map { port ->
            proxy.client().apply {
                send("CONNECT localhost:$port HTTP/1.1\r\n${proxy.auth()}\r\n")
                readHead()
            }
        }
        val absolute = proxy.client().apply {
            send("GET http://localhost:3000/ HTTP/1.1\r\nHost: localhost:3000\r\n${proxy.auth()}\r\n")
            readHead()
        }
        assertEquals(4, tunnels.openCount)
        tunnels.detach(SESSION)
        (open + absolute).forEach { assertTrue(it.closedByPeer()) }
        eventually { proxy.connectionCount == 0 }

        val before = engine.requests.size
        val refused = proxy.client().apply { send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n") }
        assertEquals("HTTP/1.1 502 Bad Gateway", refused.readHead().lines().first())
        assertEquals(before, engine.requests.size)
        assertEquals(5173 to "not_connected", failures.last())

        tunnels.attach(SESSION, TunnelWay(ConnectionRoute.Host("127.0.0.1"), engine.port, ServerTrustPolicy.Pinned(engine.spkiSha256)), true)
        val again = proxy.client().apply { send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n") }
        assertEquals("HTTP/1.1 200 Connection Established", again.readHead().lines().first())
    }

    // Start and stop

    @Test
    fun `stop leaves no connection, no tunnel and no listener`() {
        val proxy = proxy()
        val connections = (5173..5176).map { port ->
            proxy.client().apply {
                send("CONNECT localhost:$port HTTP/1.1\r\n${proxy.auth()}\r\n")
                readHead()
            }
        }
        val half = proxy.client().apply { send("CONNECT local") }
        val direct = proxy.client().apply {
            send("CONNECT example.com:443 HTTP/1.1\r\n${proxy.auth()}\r\n")
            readHead()
        }
        eventually { proxy.connectionCount == 6 }
        assertEquals(4, tunnels.openCount)

        proxy.stop()
        assertFalse(proxy.isRunning)
        assertEquals(0, proxy.connectionCount)
        assertEquals(0, tunnels.openCount)
        (connections + half + direct).forEach { assertTrue(it.closedByPeer()) }
        eventually { internet.open == 0 }
        assertFailsWith<IOException> { Socket().use { it.connect(InetSocketAddress("127.0.0.1", proxy.port), 1_000) } }
        assertTrue(tunnels.isReady, "the KoeWire connection is not the proxy's to close")
    }

    @Test
    fun `a dial that ends after stop does not leave its tunnel open`() {
        engine.answer = { _ -> Thread.sleep(500); FakeTunnelEngine.Answer.Echo() }
        val proxy = proxy()
        val client = proxy.client()
        client.send("CONNECT localhost:5173 HTTP/1.1\r\n${proxy.auth()}\r\n")
        eventually { engine.connections == 1 }
        proxy.stop()
        Thread.sleep(1_000)
        assertEquals(0, tunnels.openCount)
        assertTrue(client.closedByPeer())
    }

    // Helpers

    private fun Socket.send(text: String) {
        getOutputStream().apply {
            write(text.toByteArray(Charsets.ISO_8859_1))
            flush()
        }
    }

    /** Up to and with the blank line. */
    private fun Socket.readHead(): String {
        val head = StringBuilder()
        val input = getInputStream()
        while (!head.endsWith("\r\n\r\n")) {
            val b = input.read()
            if (b < 0) fail("Closed after «$head»")
            head.append(b.toChar())
        }
        return head.toString()
    }

    private fun Socket.readExactly(count: Int): ByteArray {
        val bytes = ByteArray(count)
        var read = 0
        while (read < count) {
            val n = getInputStream().read(bytes, read, count - read)
            if (n < 0) fail("Closed after $read bytes")
            read += n
        }
        return bytes
    }

    /** The peer closed: a read ends (after any bytes still pending) within the socket's time limit. */
    private fun Socket.closedByPeer(): Boolean = try {
        val input = getInputStream()
        while (input.read() >= 0) Unit
        true
    } catch (_: SocketTimeoutException) {
        false
    } catch (_: IOException) {
        true
    }

    private fun Socket.stillOpen(): Boolean {
        val before = soTimeout
        soTimeout = 100
        return try {
            getInputStream().read() >= 0
        } catch (_: SocketTimeoutException) {
            true
        } catch (_: IOException) {
            false
        } finally {
            soTimeout = before
        }
    }

    private fun eventually(what: () -> Boolean) {
        val until = System.nanoTime() + 5_000_000_000
        while (!what()) {
            if (System.nanoTime() > until) fail("Not within 5 s")
            Thread.sleep(20)
        }
    }

    /** The «internet» behind the direct dials: echoes what it gets, and counts its open connections. */
    private class EchoServer : AutoCloseable {
        private val server = ServerSocket(0, 50, InetAddress.getLoopbackAddress())
        private val count = java.util.concurrent.atomic.AtomicInteger()
        val port: Int get() = server.localPort
        val open: Int get() = count.get()

        init {
            thread(isDaemon = true) {
                while (true) {
                    val socket = try {
                        server.accept()
                    } catch (_: IOException) {
                        return@thread
                    }
                    count.incrementAndGet()
                    thread(isDaemon = true) {
                        try {
                            socket.getInputStream().copyTo(socket.getOutputStream(), 1)
                        } catch (_: IOException) {
                        } finally {
                            count.decrementAndGet()
                            runCatching { socket.close() }
                        }
                    }
                }
            }
        }

        override fun close() = server.close()
    }

    private companion object {
        val SESSION = Any()
    }
}
