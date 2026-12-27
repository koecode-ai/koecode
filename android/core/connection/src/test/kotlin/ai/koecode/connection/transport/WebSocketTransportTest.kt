// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import ai.koecode.connection.SessionContext
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionMode
import ai.koecode.connection.koewire.KoeWireSession
import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.koewire.welcome
import ai.koecode.connection.testing.CLIENT
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Message
import ai.koecode.koewire.Rpc
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import ai.koecode.connection.testing.SoftwareIdentity
import ai.koecode.connection.testing.waitUntil
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tls.MutualTls
import ai.koecode.connection.tls.Spki
import java.net.ServerSocket
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString

/** The mTLS WebSocket transport against a TLS server that requires a client certificate. */
class WebSocketTransportTest {
    private val identity = SoftwareIdentity.generate("JVM")
    private val servers = mutableListOf<MtlsWebSocketServer>()
    private val transports = mutableListOf<WebSocketTransport>()

    /** What the server received, as text. */
    private val received = CopyOnWriteArrayList<String>()

    @AfterTest
    fun tearDown() {
        transports.forEach { it.shutdown() }
        servers.forEach { it.close() }
    }

    private fun server(
        onBinary: ((ByteArray) -> Unit)? = null,
        protocols: List<String>? = null,
        onOpen: (WebSocket) -> Unit = { it.send("hi") },
    ): MtlsWebSocketServer = MtlsWebSocketServer(protocols = protocols) {
        object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) = onOpen(webSocket)
            override fun onMessage(webSocket: WebSocket, text: String) {
                received += text
            }
            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                if (onBinary != null) onBinary(bytes.toByteArray()) else received += bytes.utf8()
            }
            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
            }
        }
    }.start().also { servers += it }

    private fun transport(config: TransportConfig = TransportConfig()) =
        WebSocketTransport(config = config).also { transports += it }

    // 127.0.0.1, not localhost: the server listens on IPv4 only, and localhost is ::1 first.
    private fun endpoint(server: MtlsWebSocketServer) = Endpoint("127.0.0.1", server.port)

    @Test
    fun trustOnFirstUseCapturesTheServerAndPresentsTheClientCertificate() = runBlocking {
        val server = server()
        val connection = transport().connect(endpoint(server), identity, ServerTrustPolicy.TrustOnFirstUse)

        assertEquals("hi", withTimeout(10_000) { connection.incoming.first().decodeToString() })
        assertEquals("TLSv1.3", connection.tls.tlsVersion)
        assertEquals("127.0.0.1", connection.capture.endpoints?.second?.hostAddress)
        assertTrue(connection.tls.clientCertificateSent)
        assertContentEquals(server.spkiSha256, connection.tls.serverSpkiSha256)
        assertContentEquals(identity.certificate.encoded, server.clientCertificates.single()!!.encoded)
        connection.close()
        assertEquals(TransportClose.ByClient, connection.closeReason.await())
    }

    @Test
    fun pinnedConnectionAcceptsThePinnedServer() = runBlocking {
        val server = server()
        val connection = transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))

        assertEquals("hi", withTimeout(10_000) { connection.incoming.first().decodeToString() })
        connection.send("ping".encodeToByteArray())
        waitUntil(10_000) { "ping" in received }
        connection.close()
    }

    @Test
    fun pinnedIdentityIsUnavailableUntilTrustSucceeds() {
        val server = server()
        val attempt = MutualTls.newAttempt(identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        val manager = attempt.keyManager
        assertNull(manager.chooseClientAlias(null, null, null))
        assertNull(manager.chooseEngineClientAlias(null, null, null))
        assertNull(manager.getClientAliases(null, null))
        assertNull(manager.getCertificateChain(identity.alias))
        assertNull(manager.getPrivateKey(identity.alias))
        attempt.trustManager.checkServerTrusted(arrayOf(server.certificate.certificate), "EC")
        assertEquals(identity.alias, manager.chooseClientAlias(null, null, null))
        assertEquals(identity.privateKey, manager.getPrivateKey(identity.alias))
    }

    @Test
    fun wrongPeerReceivesNeitherIdentityNorUpgradeNorPayloadOnEitherRoute() = runBlocking {
        for (tunneled in listOf(false, true)) {
            val wrongData = CopyOnWriteArrayList<String>()
            val wrong = MtlsWebSocketServer {
                object : WebSocketListener() {
                    override fun onMessage(webSocket: WebSocket, bytes: ByteString) { wrongData += bytes.utf8() }
                    override fun onMessage(webSocket: WebSocket, text: String) { wrongData += text }
                }
            }.start().also { servers += it }
            val valid = server()
            val transport = transport()
            val pin = ServerTrustPolicy.Pinned(valid.spkiSha256)
            suspend fun sendTo(peer: MtlsWebSocketServer) {
                val tunnel = if (tunneled) LoopbackTunnel(peer.port) else null
                val target = if (tunneled) Endpoint.tailcat(8765) else endpoint(peer)
                val connection = transport.connect(target, identity, pin, tunnel)
                connection.send("synthetic-token".encodeToByteArray())
                connection.send("data".encodeToByteArray())
                waitUntil(10_000) { received.size >= 2 }
                connection.close()
            }
            received.clear()
            assertFailsWith<TransportException.ServerRejected> { sendTo(wrong) }
            sendTo(valid)
            assertFailsWith<TransportException.ServerRejected> { sendTo(wrong) }
            assertContentEquals(identity.certificate.encoded, valid.presented.single().encoded)
            assertEquals(1, valid.clientCertificates.size)
            assertEquals(listOf("synthetic-token", "data"), received.toList())
            assertTrue(wrong.presented.isEmpty())
            assertTrue(wrong.clientCertificates.isEmpty())
            assertTrue(wrongData.isEmpty())
        }
    }

    @Test
    fun anotherServerIsRejectedByThePin() = runBlocking {
        val server = server()
        val other = MtlsWebSocketServer.newServerCertificate("KoeCode-Other")
        val error = assertFailsWith<TransportException.ServerRejected> {
            transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(Spki.sha256(other.certificate)))
        }
        assertContentEquals(server.spkiSha256, error.presentedSpkiSha256)
    }

    @Test
    fun everyAttemptIsAFullHandshakeWithoutResumption() = runBlocking {
        val server = server()
        val transport = transport()
        repeat(3) {
            val connection = transport.connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
            // The server asked for the client certificate again: a resumed session would not.
            assertTrue(connection.tls.clientCertificateSent, "attempt ${it + 1} resumed a TLS session")
            connection.close()
        }
        assertEquals(3, server.clientCertificates.size)
        assertTrue(server.clientCertificates.all { it?.encoded.contentEquals(identity.certificate.encoded) })
    }

    @Test
    fun onlyTls13IsOfferedAlsoWhenPairingByPin() = runBlocking {
        val server = server(protocols = listOf("TLSv1.2"))
        assertFailsWith<TransportException.HandshakeFailed> {
            transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        }
        assertFailsWith<TransportException.HandshakeFailed> {
            transport().connect(endpoint(server), identity, ServerTrustPolicy.TrustOnFirstUse)
        }
        Unit
    }

    @Test
    fun aClosedPortIsUnreachable() = runBlocking {
        val port = ServerSocket(0).use { it.localPort }
        assertFailsWith<TransportException.Unreachable> {
            transport().connect(Endpoint("127.0.0.1", port), identity, ServerTrustPolicy.TrustOnFirstUse)
        }
        Unit
    }

    @Test
    fun aMessageLargerThanTheLimitClosesTheConnection() = runBlocking {
        val server = server(onOpen = { ws ->
            ws.send("before")
            ws.send(ByteArray(TransportConfig.MAX_FRAME_BYTES + 1) { 'x'.code.toByte() }.toByteString())
            ws.send("after")
        })
        val connection = transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        val frames = withTimeout(10_000) { connection.incoming.toList() }
        assertEquals(listOf("before"), frames.map { it.decodeToString() })
        assertEquals(
            TransportClose.FrameTooLarge(TransportConfig.MAX_FRAME_BYTES + 1L, TransportConfig.MAX_FRAME_BYTES),
            connection.closeReason.await(),
        )
    }

    @Test
    fun anUnverifiedServerAnnouncingAHugeMessageIsCutBeforeItsPayload() = runBlocking {
        // PIN pairing meets a server nobody verified yet: it opens the WebSocket and announces 1 TiB.
        RawWebSocketServer { out ->
            out.write(FrameLimitInputStreamTest.frame(FrameLimitInputStreamTest.TEXT, 2))
            out.write(FrameLimitInputStreamTest.header(FrameLimitInputStreamTest.BINARY, 1L shl 40))
            out.write(ByteArray(64 shl 10))
            out.flush()
        }.use { server ->
            val connection = transport().connect(Endpoint("127.0.0.1", server.port), identity, ServerTrustPolicy.TrustOnFirstUse)
            val frames = withTimeout(10_000) { connection.incoming.toList() }
            assertEquals(listOf(2), frames.map { it.size })
            assertEquals(TransportClose.FrameTooLarge(1L shl 40, TransportConfig.MAX_FRAME_BYTES), connection.closeReason.await())
        }
    }

    @Test
    fun aPongBetweenFragmentsLeavesTheMessageIntact() = runBlocking {
        RawWebSocketServer { out ->
            out.write(FrameLimitInputStreamTest.frame(2, 16384, fin = false))
            out.write(byteArrayOf(0x8a.toByte(), 2, 72, 73, 0, 1, 66, 0x80.toByte(), 0))
            out.flush()
        }.use { server ->
            val connection = transport().connect(Endpoint("127.0.0.1", server.port), identity, ServerTrustPolicy.TrustOnFirstUse)
            val frame = withTimeout(10_000) { connection.incoming.first() }
            assertContentEquals(("x".repeat(16384) + "B").encodeToByteArray(), frame)
        }
    }

    @Test
    fun aServerThatCompressesIsCut() = runBlocking {
        // It negotiates permessage-deflate (OkHttp always offers it): a compressed message could inflate
        // past the limit inside OkHttp, where nothing measures it.
        RawWebSocketServer(extraHeaders = "Sec-WebSocket-Extensions: permessage-deflate\r\n") { out ->
            out.write(FrameLimitInputStreamTest.frame(FrameLimitInputStreamTest.TEXT, 10, rsv1 = true))
            out.flush()
        }.use { server ->
            val connection = transport().connect(Endpoint("127.0.0.1", server.port), identity, ServerTrustPolicy.TrustOnFirstUse)
            assertEquals(emptyList(), withTimeout(10_000) { connection.incoming.toList() })
            assertIs<TransportClose.Failure>(connection.closeReason.await())
        }
        Unit
    }

    @Test
    fun aSlowReaderLosesNoFrames() = runBlocking {
        // More frames than the buffer holds, read slowly: the host waits, nothing is dropped.
        val count = 200
        val server = server(onOpen = { ws -> repeat(count) { ws.send("f$it") } })
        val connection = transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        val frames = mutableListOf<String>()
        withTimeout(20_000) {
            connection.incoming.first { frame ->
                if (frames.size % 50 == 0) Thread.sleep(200)
                frames += frame.decodeToString()
                frames.size == count
            }
        }
        assertEquals(List(count) { "f$it" }, frames)
        connection.close()
    }

    @Test
    fun closingWithoutReadingLetsOkHttpsReaderGo() = runBlocking {
        // A session that failed before reading (an unreadable auth_status…) closes a connection whose
        // buffer is full; OkHttp's reader thread, waiting for room, must not stay there holding its frames.
        val server = server(onOpen = { ws -> repeat(30) { ws.send("f$it") } })
        val connection = transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        waitUntil(10_000, "the reader waiting for room") { readersWaitingForRoom() > 0 }
        connection.close()
        waitUntil(10_000, "the reader let go") { readersWaitingForRoom() == 0 }
    }

    private fun readersWaitingForRoom(): Int = Thread.getAllStackTraces().values.count { stack ->
        stack.any { it.className == WebSocketConnection::class.java.name && it.methodName == "inbound" }
    }

    @Test
    fun aRaisedLimitLetsLargeFramesThrough() = runBlocking {
        val serverSocket = AtomicReference<WebSocket>()
        val server = server(onOpen = { serverSocket.set(it) })
        val connection = transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        waitUntil(10_000) { serverSocket.get() != null }
        // The limit a session sets once the host is verified (KoeWireSession.maxInboundFrameBytes).
        connection.setMaxFrameBytes(TransportConfig.AUTHENTICATED_MAX_FRAME_BYTES)
        val large = 1_500_000 // Above the limit before authentication.
        serverSocket.get().send(ByteArray(large) { 'x'.code.toByte() }.toByteString())
        serverSocket.get().send("after")
        val frames = mutableListOf<ByteArray>()
        withTimeout(10_000) {
            connection.incoming.first { frames += it; it.decodeToString() == "after" }
        }
        assertEquals(listOf(large, 5), frames.map { it.size })
        connection.close()
    }

    @Test
    fun aServerCloseEndsTheConnection() = runBlocking {
        val server = server(onOpen = { it.close(4000, "bye") })
        val connection = transport().connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        assertEquals(TransportClose.ByServer(4000, "bye"), withTimeout(10_000) { connection.closeReason.await() })
        assertFailsWith<TransportException.NotConnected> { connection.send(byteArrayOf(1)) }
        Unit
    }

    @Test
    @OptIn(ExperimentalCoroutinesApi::class)
    fun onlyPairedSessionsProbeAndSilenceClosesAtSixtySeconds() = runBlocking {
        for (paired in listOf(false, true)) {
            val requests = CopyOnWriteArrayList<Message>()
            val server = server(onBinary = { requests.add(Frame.decode(it).message) }) {
                it.send(Frame(welcome(authenticated = paired)).encode().toByteString())
            }
            val dispatcher = StandardTestDispatcher()
            val time = dispatcher.scheduler
            val transport = WebSocketTransport(clock = { time.currentTime }, context = dispatcher)
            transports += transport
            val connection = transport.connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
            val mode = if (paired) SessionMode.Paired else SessionMode.Pairing
            val session = KoeWireSession.open(connection, authStatus(paired), SessionContext(CLIENT, mode, SessionContinuity()))
            waitUntil { requests.isNotEmpty() } // hello
            time.advanceTimeBy(30_000)
            time.runCurrent()
            if (paired) waitUntil { requests.size >= 2 }
            time.advanceTimeBy(29_999)
            assertFalse(connection.closeReason.isCompleted)
            time.advanceTimeBy(1)
            time.runCurrent()
            if (paired) {
                assertTrue(connection.closeReason.isCompleted)
                val reason = assertIs<TransportClose.KeepAliveTimeout>(connection.closeReason.await())
                assertEquals(60_000L, reason.idleMs)
                assertEquals(2, requests.size)
                assertEquals("engine.ping", assertIs<Rpc>(requests.last()).method)
            } else {
                assertFalse(connection.closeReason.isCompleted)
                assertEquals(1, requests.size)
            }
            session.close()
        }
    }

    @Test
    @OptIn(ExperimentalCoroutinesApi::class)
    fun aFrozenReaderGetsTimeToCatchUpWithoutSendingAnotherProbe() = runBlocking {
        val dispatcher = StandardTestDispatcher()
        val time = dispatcher.scheduler
        var pause = 0L
        val transport = WebSocketTransport(clock = { time.currentTime + pause }, context = dispatcher)
        transports += transport
        val server = server(onOpen = {})
        val connection = transport.connect(endpoint(server), identity, ServerTrustPolicy.Pinned(server.spkiSha256))
        var probes = 0
        connection.startKeepAlive {
            probes++
            CompletableDeferred<Unit>()
        }
        time.advanceTimeBy(55_000)
        pause = 120_000
        time.advanceTimeBy(34_999)
        assertFalse(connection.closeReason.isCompleted)
        assertEquals(1, probes)
        time.advanceTimeBy(1)
        time.runCurrent()
        assertTrue(connection.closeReason.isCompleted)
    }

    @Test
    fun aSlowDownloadKeepsOneProbePendingUntilTrafficStopsOnEitherRoute() = runBlocking {
        for (remote in listOf(false, true)) {
            RawWebSocketServer { out ->
                out.write(byteArrayOf(0x82.toByte(), 16))
                repeat(16) {
                    out.write(42)
                    out.flush()
                    Thread.sleep(50)
                }
                // A control reply cannot overtake the payload of a single frame.
                out.write(byteArrayOf(0x8a.toByte(), 0))
                out.flush()
            }.use { server ->
                val tunnel = if (remote) LoopbackTunnel(server.port) else null
                val endpoint = if (remote) Endpoint.tailcat(8765) else Endpoint("127.0.0.1", server.port)
                val config = TransportConfig(pingIntervalMs = 150, idleTimeoutMs = 450)
                val connection = transport(config).connect(endpoint, identity, ServerTrustPolicy.TrustOnFirstUse, tunnel)
                val probes = AtomicInteger()
                connection.startKeepAlive {
                    probes.incrementAndGet()
                    CompletableDeferred<Unit>()
                }
                val frame = withTimeout(5_000) { connection.incoming.first() }
                assertContentEquals(ByteArray(16) { 42 }, frame)
                assertFalse(connection.closeReason.isCompleted)
                val reason = withTimeout(5_000) { connection.closeReason.await() }
                assertIs<TransportClose.KeepAliveTimeout>(reason)
                assertTrue(reason.idleMs >= 300)
                assertEquals(1, probes.get())
            }
        }
    }
}
