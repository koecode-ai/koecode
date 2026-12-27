// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import ai.koecode.connection.tls.Spki
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import java.io.Closeable
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.net.Socket
import java.net.SocketException
import java.security.cert.X509Certificate
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLEngine
import javax.net.ssl.SSLServerSocket
import javax.net.ssl.SSLSocket
import javax.net.ssl.X509ExtendedTrustManager
import kotlin.concurrent.thread
import okhttp3.tls.HandshakeCertificates
import okhttp3.tls.HeldCertificate

/**
 * A fake engine for the tunnel tests: the engine's TLS listener (TLS 1.3, a client certificate required, any
 * accepted, a self-signed server certificate) that reads each connection's request head, records it, and does
 * what [answer] says for it. It never dials anything: an [Answer.Echo] tunnel echoes what it gets.
 */
class FakeTunnelEngine(
    val certificate: HeldCertificate = MtlsWebSocketServer.newServerCertificate("KoeCode-Tunnel"),
    @Volatile var answer: (requestHead: String) -> Answer = { Answer.Echo() },
) : Closeable {
    /** What the engine does with one request. */
    sealed interface Answer {
        /** `200`, then [extra] in the same write, then echoes every byte back. */
        class Echo(val extra: ByteArray = ByteArray(0)) : Answer

        /** Writes [bytes] and closes. */
        class Write(val bytes: ByteArray) : Answer {
            constructor(text: String) : this(text.encodeToByteArray())
        }

        /** Writes [bytes] and keeps the connection open without another byte. */
        class WriteAndHold(val bytes: ByteArray) : Answer {
            constructor(text: String) : this(text.encodeToByteArray())
        }

        /** Closes at once, without an answer. */
        data object Close : Answer

        /** Never answers. */
        data object Silent : Answer
    }

    private val server: SSLServerSocket
    private val accepted = CopyOnWriteArrayList<Socket>()
    private val handshakes = AtomicInteger()

    /** Every request head received, in order (each up to its blank line). */
    val requests: MutableList<String> = CopyOnWriteArrayList()

    /** The client certificate of each connection that completed its handshake. */
    val clientCertificates: MutableList<X509Certificate?> = CopyOnWriteArrayList()

    /** The ALPN protocol each connection agreed. */
    val alpn: MutableList<String?> = CopyOnWriteArrayList()

    val port: Int get() = server.localPort

    val spkiSha256: ByteArray get() = Spki.sha256(certificate.certificate)

    /** Connections whose TLS handshake completed. */
    val connections: Int get() = handshakes.get()

    init {
        val keyManager = HandshakeCertificates.Builder().heldCertificate(certificate).build().keyManager
        val context = SSLContext.getInstance("TLS").apply { init(arrayOf(keyManager), arrayOf(AcceptAnyClient), null) }
        server = context.serverSocketFactory.createServerSocket(0, 128, InetAddress.getLoopbackAddress()) as SSLServerSocket
        server.needClientAuth = true
        server.enabledProtocols = arrayOf("TLSv1.3")
        server.sslParameters = server.sslParameters.apply { applicationProtocols = arrayOf("http/1.1") }
        thread(isDaemon = true, name = "fake-tunnel-engine") {
            while (true) {
                val client = try {
                    server.accept()
                } catch (_: SocketException) {
                    return@thread
                }
                accepted += client
                thread(isDaemon = true, name = "fake-tunnel-conn") { serve(client as SSLSocket) }
            }
        }
    }

    private fun serve(client: SSLSocket) {
        try {
            client.startHandshake()
            handshakes.incrementAndGet()
            clientCertificates += client.session.peerCertificates.firstOrNull() as? X509Certificate
            alpn += client.applicationProtocol
            val input = client.inputStream
            val head = readHead(input) ?: return client.close()
            requests += head
            val out = client.outputStream
            when (val a = answer(head)) {
                is Answer.Echo -> {
                    out.write("HTTP/1.1 200 OK\r\n\r\n".encodeToByteArray() + a.extra)
                    out.flush()
                    echo(input, out)
                    client.close()
                }
                is Answer.Write -> {
                    out.write(a.bytes)
                    out.flush()
                    client.close()
                }
                is Answer.WriteAndHold -> {
                    out.write(a.bytes)
                    out.flush()
                    while (input.read() >= 0) Unit
                }
                Answer.Close -> client.close()
                Answer.Silent -> while (input.read() >= 0) Unit
            }
        } catch (_: Exception) {
            runCatching { client.close() }
        }
    }

    private fun echo(input: InputStream, out: OutputStream) {
        val buffer = ByteArray(8192)
        while (true) {
            val n = input.read(buffer)
            if (n < 0) return
            out.write(buffer, 0, n)
            out.flush()
        }
    }

    private fun readHead(input: InputStream): String? {
        val head = StringBuilder()
        while (!head.endsWith("\r\n\r\n")) {
            val b = input.read()
            if (b < 0) return null
            head.append(b.toChar())
        }
        return head.toString()
    }

    /** Drops every connection it accepted (a revoked device, an engine that stopped). */
    fun dropAll() {
        accepted.forEach { runCatching { it.close() } }
    }

    override fun close() {
        runCatching { server.close() }
        dropAll()
    }

    /** Accepts any client certificate, as the engine's handshake does (it judges the device afterwards). */
    private object AcceptAnyClient : X509ExtendedTrustManager() {
        override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
        override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) = Unit
        override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) = Unit
        override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
        override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) = Unit
        override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) = Unit
        override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
    }
}
