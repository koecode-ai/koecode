// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import ai.koecode.testing.fixtures.MtlsWebSocketServer
import java.io.Closeable
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.security.MessageDigest
import java.util.Base64
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLServerSocket
import kotlin.concurrent.thread
import okhttp3.tls.HandshakeCertificates

/**
 * A TLS server that answers one WebSocket upgrade by hand and then writes whatever [afterUpgrade]
 * writes, byte for byte: frames no well-behaved WebSocket library would send (a 1 TiB length, RSV bits).
 * It asks for no client certificate, like a server met while pairing by PIN.
 */
internal class RawWebSocketServer(
    /** Extra lines for the 101 answer, each ending in CRLF (a negotiated extension…). */
    private val extraHeaders: String = "",
    private val afterUpgrade: (OutputStream) -> Unit,
) : Closeable {
    private val socket: SSLServerSocket

    val port: Int get() = socket.localPort

    init {
        val certificate = MtlsWebSocketServer.newServerCertificate("KoeCode-Raw")
        val keyManager = HandshakeCertificates.Builder().heldCertificate(certificate).build().keyManager
        val context = SSLContext.getInstance("TLS").apply { init(arrayOf(keyManager), null, null) }
        socket = context.serverSocketFactory.createServerSocket(0, 1, InetAddress.getLoopbackAddress()) as SSLServerSocket
        thread(isDaemon = true, name = "raw-websocket-server") {
            runCatching {
                socket.accept().use { client ->
                    val key = requestHead(client.inputStream).lineSequence()
                        .first { it.startsWith("Sec-WebSocket-Key:", ignoreCase = true) }
                        .substringAfter(':').trim()
                    val out = client.outputStream
                    out.write(
                        ("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
                            "Sec-WebSocket-Accept: ${accept(key)}\r\n$extraHeaders\r\n").encodeToByteArray(),
                    )
                    afterUpgrade(out)
                    // Holds the connection open until the client closes it.
                    while (client.inputStream.read() >= 0) Unit
                }
            }
        }
    }

    override fun close() = socket.close()

    private fun requestHead(input: InputStream): String {
        val head = StringBuilder()
        while (!head.endsWith("\r\n\r\n")) {
            val b = input.read()
            check(b >= 0) { "The client closed before its request ended" }
            head.append(b.toChar())
        }
        return head.toString()
    }

    private fun accept(key: String): String = Base64.getEncoder().encodeToString(
        MessageDigest.getInstance("SHA-1").digest("${key}258EAFA5-E914-47DA-95CA-C5AB0DC85B11".encodeToByteArray()),
    )
}
