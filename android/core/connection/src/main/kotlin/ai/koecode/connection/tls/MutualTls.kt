// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tls

import ai.koecode.connection.identity.ClientIdentity
import java.net.Socket
import java.security.Principal
import java.security.PrivateKey
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.atomic.AtomicInteger
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLEngine
import javax.net.ssl.SSLSocket
import javax.net.ssl.X509ExtendedKeyManager
import javax.net.ssl.X509ExtendedTrustManager

/**
 * Hands the identity's key and certificate to the TLS stack (SunJSSE on the JVM, Conscrypt on
 * Android). With a Keystore key the private key is only a handle: Conscrypt signs through the
 * Keystore (it asks for a raw `NONEwithECDSA` signature in TLS 1.3, hence `DIGEST_NONE`) and
 * the key never leaves it.
 */
class IdentityKeyManager internal constructor(
    private val identity: ClientIdentity,
    private val server: ServerTrustManager,
) : X509ExtendedKeyManager() {
    private val requests = AtomicInteger()

    /**
     * How many times the TLS stack asked for the client certificate, that is, how many full
     * handshakes with a CertificateRequest this key manager saw (a resumed session asks none).
     */
    val clientCertificateRequests: Int get() = requests.get()

    override fun chooseClientAlias(keyType: Array<out String>?, issuers: Array<out Principal>?, socket: Socket?): String? {
        if (!server.accepted) return null
        requests.incrementAndGet()
        return identity.alias
    }

    override fun chooseEngineClientAlias(keyType: Array<out String>?, issuers: Array<out Principal>?, engine: SSLEngine?): String? {
        if (!server.accepted) return null
        requests.incrementAndGet()
        return identity.alias
    }

    override fun getClientAliases(keyType: String?, issuers: Array<out Principal>?): Array<String>? =
        if (server.accepted) arrayOf(identity.alias) else null

    override fun getCertificateChain(alias: String?): Array<X509Certificate>? =
        if (server.accepted && alias == identity.alias) identity.certificateChain else null

    override fun getPrivateKey(alias: String?): PrivateKey? =
        if (server.accepted && alias == identity.alias) identity.privateKey else null

    override fun getServerAliases(keyType: String?, issuers: Array<out Principal>?): Array<String>? = null
    override fun chooseServerAlias(keyType: String?, issuers: Array<out Principal>?, socket: Socket?): String? = null
}

/** How the server's certificate is judged. */
sealed interface ServerTrustPolicy {
    /** PIN pairing: accept any certificate and capture it (trust on first use, its fingerprint shown to the user). */
    data object TrustOnFirstUse : ServerTrustPolicy

    /**
     * Paired, or pairing from a QR link: accept only a certificate whose SPKI SHA-256 equals
     * [spkiSha256] (the QR's `fp` is pinned from the first byte, with no trust on first use).
     */
    class Pinned(spkiSha256: ByteArray) : ServerTrustPolicy {
        val spkiSha256: ByteArray = spkiSha256.copyOf()

        init {
            require(spkiSha256.size == Spki.PIN_BYTES) { "An SPKI pin has ${Spki.PIN_BYTES} bytes" }
        }

        override fun toString(): String = "Pinned"
    }
}

/**
 * Judges the server by [policy]. No chain building, no CA, no hostname check (self-signed
 * certificates, hosts that change between LAN and Tailscale): in pinned mode the pin is the check.
 *
 * It also keeps the server's certificate, because OkHttp's `Handshake.peerCertificates` is empty for
 * a self-signed server (its chain cleaner finds no trusted root and swallows the error).
 */
class ServerTrustManager(private val policy: ServerTrustPolicy) : X509ExtendedTrustManager() {
    // Only the trust callback for this attempt may release its client identity.
    @Volatile internal var accepted = false
        private set

    /** The server's leaf certificate, as presented in the last handshake (accepted or not). */
    @Volatile var capturedCertificate: X509Certificate? = null
        private set

    /** True when the pin rejected the server. */
    @Volatile var rejectedServer: Boolean = false
        private set

    private fun check(chain: Array<out X509Certificate>?) {
        accepted = false
        val leaf = chain?.firstOrNull() ?: throw CertificateException("The server sent no certificate")
        capturedCertificate = leaf
        when (policy) {
            is ServerTrustPolicy.TrustOnFirstUse -> Unit
            is ServerTrustPolicy.Pinned -> if (!Spki.matches(leaf, policy.spkiSha256)) {
                rejectedServer = true
                throw CertificateException("Server SPKI does not match the pin")
            }
        }
        accepted = true
    }

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) = check(chain)
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) = check(chain)
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) = check(chain)

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) =
        throw CertificateException("Client-side trust manager")
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) =
        throw CertificateException("Client-side trust manager")
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) =
        throw CertificateException("Client-side trust manager")

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/** The TLS pieces of one connection attempt. */
class TlsAttempt internal constructor(
    val context: SSLContext,
    val keyManager: IdentityKeyManager,
    val trustManager: ServerTrustManager,
)

/**
 * Builds the TLS context of one connection attempt. **A fresh `SSLContext` every time**, on purpose:
 * no TLS session resumption, so every handshake carries the client certificate (the engine knows a
 * device by its exact DER bytes) and judges the server with this attempt's [ServerTrustPolicy]: a
 * session cached under another policy (a PIN pairing's trust on first use) is never resumed under a pin.
 */
object MutualTls {
    /**
     * Layers this attempt's TLS over [raw] (a TCP socket, or a stream in a Tailcat tunnel) as a KoeWire connection
     * does: TLS 1.3 only, with [alpn], the handshake done within [timeoutMs]. For the connections that are not a
     * WebSocket (the loopback tunnel); OkHttp layers the WebSocket's itself with the same context.
     */
    fun handshake(raw: Socket, host: String, port: Int, attempt: TlsAttempt, alpn: List<String>, timeoutMs: Long): SSLSocket {
        val socket = attempt.context.socketFactory.createSocket(raw, host, port, true) as SSLSocket
        try {
            socket.sslParameters = socket.sslParameters.apply {
                protocols = arrayOf(TLS_1_3)
                applicationProtocols = alpn.toTypedArray()
            }
            socket.soTimeout = timeoutMs.coerceIn(1, Int.MAX_VALUE.toLong()).toInt()
            socket.startHandshake()
        } catch (e: Exception) {
            runCatching { socket.close() }
            throw e
        }
        return socket
    }

    private const val TLS_1_3 = "TLSv1.3"

    fun newAttempt(identity: ClientIdentity, policy: ServerTrustPolicy): TlsAttempt {
        val trustManager = ServerTrustManager(policy)
        val keyManager = IdentityKeyManager(identity, trustManager)
        // The platform's provider: Conscrypt on Android, SunJSSE on the JVM.
        val context = SSLContext.getInstance("TLS")
        context.init(arrayOf(keyManager), arrayOf(trustManager), null)
        return TlsAttempt(context, keyManager, trustManager)
    }
}
