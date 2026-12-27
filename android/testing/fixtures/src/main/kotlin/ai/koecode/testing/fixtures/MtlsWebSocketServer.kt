// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.fixtures

import ai.koecode.connection.tls.Spki
import java.io.Closeable
import java.net.InetAddress
import java.net.Socket
import java.security.cert.X509Certificate
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLEngine
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.X509ExtendedTrustManager
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.WebSocketListener
import okhttp3.tls.HandshakeCertificates
import okhttp3.tls.HeldCertificate

/**
 * A TLS WebSocket server for the JVM tests and the fake hosts, built like the hosts' own listeners:
 * a **mandatory** client certificate, any certificate accepted in the handshake (the host judges the
 * client by it afterwards), a self-signed server certificate.
 *
 * Each WebSocket upgrade is answered with the listener [onUpgrade] returns for it.
 */
class MtlsWebSocketServer(
    val certificate: HeldCertificate = newServerCertificate("KoeCode-Test"),
    /** The TLS versions the server accepts, e.g. `TLSv1.2` alone to check a client that wants 1.3. */
    private val protocols: List<String>? = null,
    private val onUpgrade: (RecordedRequest) -> WebSocketListener,
) : Closeable {
    private val server = MockWebServer()

    /** The client certificates presented in each handshake, in order. */
    val clientCertificates: MutableList<X509Certificate?> = CopyOnWriteArrayList()

    // Count at TLS verification, even if the peer never sends HTTP.
    val presented = CopyOnWriteArrayList<X509Certificate>()

    val port: Int get() = server.port

    val spkiSha256: ByteArray get() = Spki.sha256(certificate.certificate)

    init {
        val keyManager = HandshakeCertificates.Builder().heldCertificate(certificate).build().keyManager
        val context = SSLContext.getInstance("TLS").apply { init(arrayOf(keyManager), arrayOf(AcceptAnyClient(presented)), null) }
        server.useHttps(protocols?.let { ProtocolsSocketFactory(context.socketFactory, it.toTypedArray()) } ?: context.socketFactory)
        server.requireClientAuth()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                clientCertificates += request.clientCertificate
                return MockResponse.Builder().webSocketUpgrade(onUpgrade(request)).build()
            }
        }
    }

    fun start(port: Int = 0, address: InetAddress = InetAddress.getLoopbackAddress()): MtlsWebSocketServer {
        server.start(address, port)
        return this
    }

    override fun close() = server.close()

    companion object {
        /**
         * A self-signed P-256 server certificate, valid for [validDays] (a day for a test; years for a
         * fake host that keeps it in its state folder between runs).
         */
        fun newServerCertificate(commonName: String, validDays: Long = 1): HeldCertificate =
            HeldCertificate.Builder().ecdsa256().commonName(commonName).duration(validDays, TimeUnit.DAYS).build()
    }
}

/** The certificate the client presented in the TLS handshake of [this] upgrade, if any. */
val RecordedRequest.clientCertificate: X509Certificate?
    get() = handshake?.peerCertificates?.firstOrNull() as? X509Certificate

/** Accepts any client certificate during the handshake, as the hosts' verify blocks do. */
private class AcceptAnyClient(private val presented: MutableList<X509Certificate>) : X509ExtendedTrustManager() {
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) { presented.add(chain!!.first()) }
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) { presented.add(chain!!.first()) }
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) { presented.add(chain!!.first()) }
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) = Unit
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) = Unit
    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/** Restricts the TLS versions of the server's sockets. */
private class ProtocolsSocketFactory(private val delegate: SSLSocketFactory, private val protocols: Array<String>) : SSLSocketFactory() {
    private fun Socket.restricted(): Socket = apply { (this as? SSLSocket)?.enabledProtocols = protocols }

    override fun getDefaultCipherSuites(): Array<String> = delegate.defaultCipherSuites
    override fun getSupportedCipherSuites(): Array<String> = delegate.supportedCipherSuites
    override fun createSocket(s: Socket?, host: String?, port: Int, autoClose: Boolean): Socket =
        delegate.createSocket(s, host, port, autoClose).restricted()
    override fun createSocket(host: String?, port: Int): Socket = delegate.createSocket(host, port).restricted()
    override fun createSocket(host: String?, port: Int, localHost: InetAddress?, localPort: Int): Socket =
        delegate.createSocket(host, port, localHost, localPort).restricted()
    override fun createSocket(host: InetAddress?, port: Int): Socket = delegate.createSocket(host, port).restricted()
    override fun createSocket(address: InetAddress?, port: Int, localAddress: InetAddress?, localPort: Int): Socket =
        delegate.createSocket(address, port, localAddress, localPort).restricted()
}
