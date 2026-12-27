// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import ai.koecode.connection.testing.SoftwareIdentity
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import java.io.IOException
import java.net.ConnectException
import java.net.Socket
import java.net.SocketTimeoutException
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString

/**
 * The transport over a tunnel: a fake [TailcatTunnel] whose streams are plain TCP sockets to a TLS
 * server, so what is checked is that the TLS, the pin, the client certificate and the frame limit
 * are ours and the same as over TCP, whatever carries the bytes.
 */
class TailcatTransportTest {
    private val identity = SoftwareIdentity.generate("JVM")
    private val servers = mutableListOf<MtlsWebSocketServer>()
    private val transports = mutableListOf<WebSocketTransport>()
    private val received = CopyOnWriteArrayList<String>()

    @AfterTest
    fun tearDown() {
        transports.forEach { it.shutdown() }
        servers.forEach { it.close() }
    }

    private fun server(onOpen: (WebSocket) -> Unit = { it.send("hi") }): MtlsWebSocketServer = MtlsWebSocketServer {
        object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) = onOpen(webSocket)
            override fun onMessage(webSocket: WebSocket, text: String) {
                received += text
            }
            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                received += bytes.utf8()
            }
            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
            }
        }
    }.start().also { servers += it }

    private fun transport() = WebSocketTransport().also { transports += it }

    @Test
    fun theConnectionGoesThroughTheTunnelWithTheSameTlsAndPin() = runBlocking {
        val server = server()
        val tunnel = LoopbackTunnel(server.port)
        val connection = transport().connect(Endpoint.tailcat(8765), identity, ServerTrustPolicy.Pinned(server.spkiSha256), tunnel)

        assertEquals("hi", withTimeout(10_000) { connection.incoming.first().decodeToString() })
        assertEquals(1, tunnel.opened.get())
        assertEquals(listOf(8765), tunnel.ports.toList())
        assertEquals("TLSv1.3", connection.tls.tlsVersion)
        assertTrue(connection.tls.clientCertificateSent)
        assertContentEquals(identity.certificate.encoded, server.clientCertificates.single()!!.encoded)
        connection.send("hello".encodeToByteArray())
        withTimeout(10_000) { while (received.isEmpty()) kotlinx.coroutines.delay(10) }
        assertEquals(listOf("hello"), received.toList())
        connection.close()
    }

    @Test
    fun aTunnelToAnotherServerIsRejectedByThePinBeforeAnyMessage() = runBlocking {
        val real = server()
        val attacker = server(onOpen = { it.send("stolen") })
        // The address points to the attacker's endpoint; the pin is the real engine's.
        val tunnel = LoopbackTunnel(attacker.port)
        val error = assertFailsWith<TransportException.ServerRejected> {
            transport().connect(Endpoint.tailcat(8765), identity, ServerTrustPolicy.Pinned(real.spkiSha256), tunnel)
        }
        assertContentEquals(attacker.spkiSha256, error.presentedSpkiSha256)
        assertTrue(received.isEmpty())
    }

    @Test
    fun aMessageLargerThanTheLimitClosesATunnelConnectionToo() = runBlocking {
        val server = server(onOpen = { ws ->
            ws.send("before")
            ws.send(ByteArray(TransportConfig.MAX_FRAME_BYTES + 1) { 'x'.code.toByte() }.toByteString())
        })
        val connection = transport().connect(
            Endpoint.tailcat(8765), identity, ServerTrustPolicy.Pinned(server.spkiSha256), LoopbackTunnel(server.port),
        )
        val frames = withTimeout(10_000) { connection.incoming.toList() }
        assertEquals(listOf("before"), frames.map { it.decodeToString() })
        assertEquals(
            TransportClose.FrameTooLarge(TransportConfig.MAX_FRAME_BYTES + 1L, TransportConfig.MAX_FRAME_BYTES),
            connection.closeReason.await(),
        )
    }

    @Test
    fun aTunnelThatCannotOpenAStreamIsUnreachable() = runBlocking {
        val timedOut = object : TailcatTunnel {
            override fun openStream(port: Int, timeoutMs: Long): TunnelStream = throw SocketTimeoutException("no stream")
        }
        val refused = object : TailcatTunnel {
            override fun openStream(port: Int, timeoutMs: Long): TunnelStream = throw ConnectException("relay down")
        }
        for (tunnel in listOf(timedOut, refused)) {
            assertFailsWith<TransportException.Unreachable> {
                transport().connect(Endpoint.tailcat(8765), identity, ServerTrustPolicy.Pinned(ByteArray(32)), tunnel)
            }
        }
    }

    @Test
    fun theTunnelEndpointNamesNoAddress() {
        val endpoint = Endpoint.tailcat(8765)
        assertEquals("engine.tailcat:8765", endpoint.toString())
        assertEquals(listOf(TailcatDns.ADDRESS), TailcatDns.lookup(Endpoint.TAILCAT_HOST))
        val socket = TailcatSocket(object : TailcatTunnel {
            override fun openStream(port: Int, timeoutMs: Long): TunnelStream = throw IOException("unused")
        }, 8765)
        assertEquals("TailcatSocket[port=8765]", socket.toString())
    }
}

/** A tunnel to the TLS server listening on [serverPort], whatever port the engine endpoint names. */
internal class LoopbackTunnel(private val serverPort: Int) : TailcatTunnel {
    val opened = AtomicInteger()
    val ports = CopyOnWriteArrayList<Int>()

    override fun openStream(port: Int, timeoutMs: Long): TunnelStream {
        ports += port
        opened.incrementAndGet()
        val socket = Socket("127.0.0.1", serverPort)
        return object : TunnelStream {
            override fun read(buffer: ByteArray, offset: Int, length: Int, timeoutMs: Long): Int {
                socket.soTimeout = timeoutMs.toInt()
                return socket.getInputStream().read(buffer, offset, length)
            }
            override fun write(buffer: ByteArray, offset: Int, length: Int) = socket.getOutputStream().write(buffer, offset, length)
            override fun shutdownOutput() = socket.shutdownOutput()
            override fun abort() = socket.close()
        }
    }
}
