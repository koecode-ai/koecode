// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import ai.koecode.connection.tls.Spki
import java.io.IOException
import java.security.cert.X509Certificate

/** Where a host listens: `wss://<host>:<port><path>`. */
data class Endpoint(val host: String, val port: Int, val path: String = "/") {
    init {
        require(host.isNotBlank()) { "No host" }
        requirePort(port)
    }

    internal val logLabel: String
        get() = if (safeHost.matches(host)) toString() else "invalid:$port"

    val url: String get() = "wss://${hostForUrl(host)}:$port$path"

    override fun toString(): String = "${hostForUrl(host)}:$port"

    companion object {
        private val safeHost = Regex("[a-zA-Z0-9._:-]{1,253}")

        /** The name of an engine reached through its Tailcat tunnel (never resolved, never its address). */
        const val TAILCAT_HOST: String = "engine.tailcat"

        /** [port] of an engine through its Tailcat tunnel: given to [WebSocketTransport.connect] with the tunnel. */
        fun tailcat(port: Int): Endpoint = Endpoint(TAILCAT_HOST, port)

        /** The TCP ports a host can listen on. */
        val PORTS: IntRange = 1..65535

        /** Throws [IllegalArgumentException] when [port] is not one of [PORTS] (an endpoint, a link, a paired engine). */
        fun requirePort(port: Int) = require(port in PORTS) { "Port out of range: $port" }

        /** An IPv6 literal goes between brackets in a URL. */
        fun hostForUrl(host: String): String =
            if (host.contains(':') && !host.startsWith("[")) "[$host]" else host
    }
}

/** The timings and limits of the transport. */
data class TransportConfig(
    /** Delay before the first engine.ping and after each reply. */
    val pingIntervalMs: Long = 30_000,
    /** Total silence budget, including the delay before probing. */
    val idleTimeoutMs: Long = 60_000,
    /** Maximum time between clock checks during a probe. */
    val keepAliveCheckMs: Long = 10_000,
    /** TCP connect and TLS handshake. */
    val connectTimeoutMs: Long = 10_000,
    /** The largest inbound message a connection starts with; a larger one closes it. */
    val maxFrameBytes: Int = MAX_FRAME_BYTES,
) {
    companion object {
        /** The limit before the host is verified (schema KoeWire); see `KoeWireSession.maxInboundFrameBytes`. */
        const val MAX_FRAME_BYTES: Int = 1 shl 20

        /** The limit once a pinned host knows this device; see `KoeWireSession.maxInboundFrameBytes`. */
        const val AUTHENTICATED_MAX_FRAME_BYTES: Int = 32 shl 20
    }
}

/** What the TLS handshake of a connection was. */
data class TlsInfo(
    val tlsVersion: String,
    val cipherSuite: String,
    /**
     * The server's certificate, taken from our trust manager: OkHttp's `Handshake.peerCertificates`
     * is empty for a self-signed server.
     */
    val serverCertificate: X509Certificate?,
    /** Whether the server asked for, and got, the client certificate in this handshake. */
    val clientCertificateSent: Boolean,
) {
    val serverSpkiSha256: ByteArray? get() = serverCertificate?.let { Spki.sha256(it) }
}

/** Why a connection attempt failed before the WebSocket opened. */
sealed class TransportException(message: String, cause: Throwable? = null) : IOException(message, cause) {
    /** The server's SPKI is not the pinned one: another server, or the host was reinstalled. */
    class ServerRejected(val presentedSpkiSha256: ByteArray?, cause: Throwable?) :
        TransportException("The server's certificate does not match the pin", cause)

    /** No route, refused, timed out, unknown name: try the other host or later. */
    class Unreachable(cause: Throwable) : TransportException("Host unreachable: ${cause.message}", cause)

    /** TLS failed for another reason (no common version, the server refused our certificate…). */
    class HandshakeFailed(cause: Throwable) : TransportException("TLS handshake failed: ${cause.message}", cause)

    /** The server answered the upgrade with something else than a WebSocket. */
    class UpgradeRefused(val httpCode: Int) : TransportException("WebSocket upgrade refused with HTTP $httpCode")

    /** Anything else. */
    class Failed(cause: Throwable) : TransportException("Connection failed: ${cause.message}", cause)

    /** A frame was sent on a connection that is closed. */
    class NotConnected : TransportException("Not connected")
}

/** How an open connection ended. */
sealed interface TransportClose {
    /** [WebSocketConnection.close] was called. */
    data object ByClient : TransportClose

    /** The server closed the WebSocket. */
    data class ByServer(val code: Int, val reason: String) : TransportClose

    /** The outstanding probe exhausted its silence budget. */
    data class KeepAliveTimeout(val idleMs: Long) : TransportClose

    /** The host sent a message of [bytes] over the connection's [limit]; it was never buffered. */
    data class FrameTooLarge(val bytes: Long, val limit: Int) : TransportClose

    /** The socket failed (reset, pong missing, read error…). */
    data class Failure(val cause: Throwable) : TransportClose
}
