// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.connection.transport.TransportClose
import ai.koecode.connection.transport.TransportException
import ai.koecode.koewire.CloseCode
import java.io.IOException

/**
 * Why a connection to a host failed or ended: KoeWire's `close {code}`, the transport's failures and
 * pairing's errors all end up here, so the
 * layers above (EngineConnection, the screens) decide on one type. Each screen shows its own localized
 * text for the kind. Never log the raw [message] or use it for classification.
 *
 * - [reconnect]: whether reconnecting later can help. When false, the host waits until the user asks.
 * - [forgetsHost]: the host no longer knows this device: unpair that host (only that one).
 */
sealed class ConnectionError(message: String, cause: Throwable? = null) : IOException(message, cause) {
    /** Null for silent reconnects, explicit stops and pairing RPC errors. */
    open val reason: ConnectionReason? get() = null
    open val reconnect: Boolean get() = reason?.autoRetry == true
    open val forgetsHost: Boolean get() = false

    /**
     * The host itself is at fault, not the network: asked again, it is likely to answer the same, so a
     * host fault is diagnostic only and uses the same retry schedule.
     */
    open val hostFault: Boolean get() = false

    /**
     * The host and the app share no protocol version (KoeWire `close protocol_incompatible`, or a host older than KoeWire).
     * [older] is the side to update when the versions say it ([ProtocolSide.Engine] for a host older than this
     * app's oldest line, [ProtocolSide.App] for an engine whose oldest line is newer than this app's), null when
     * only the engine's `close` tells.
     */
    class ProtocolIncompatible(message: String, val older: ProtocolSide? = null) : ConnectionError(message) {
        override val reason get() = if (older == ProtocolSide.Engine) ConnectionReason.UpdateEngine else ConnectionReason.UpdateApp
    }

    /** The host no longer knows this device (KoeWire `close revoked`, `auth_status`/`welcome` unauthenticated on a paired engine). */
    class Unpaired(message: String, val signal: PairingFailure = PairingFailure.NotPaired) : ConnectionError(message) {
        override val reason get() = ConnectionReason.PairAgain
        // A missing certificate does not establish that the engine forgot the device.
        override val forgetsHost get() = signal != PairingFailure.CertificateRejected
    }

    /** Wrong PIN or token (`invalid_credentials`). [message] is the host's text. */
    class InvalidCredentials(message: String) : ConnectionError(message)

    /**
     * A PIN pairing whose other end could not be verified: the engine's confirmation (`Tb`) does not
     * match, its share is unusable, or the `engine_certificate` it returns is not the certificate of the
     * TLS handshake. With the right PIN this means someone in the middle answered instead of the engine
     * (`engine/internal/pairing/pin.go`): nothing is stored, and the screen invites to pair with the QR instead. A
     * relaying machine in the middle is [InvalidCredentials] instead, as the engine answers it.
     */
    class PairingNotVerified(message: String) : ConnectionError(message)

    /** No pairing window open on the host (`pairing_closed`), or it closed after a wrong PIN. */
    class PairingClosed(message: String) : ConnectionError(message)

    /** Too many pairing attempts (`rate_limited`); try again after [retryAfterMs] when the host says. */
    class TooManyAttempts(message: String, val retryAfterMs: Long?) : ConnectionError(message)

    /** The host refused the pairing with another code ([code], an `RpcErrorCode`). */
    class PairingRefused(val code: String, message: String) : ConnectionError("pairing refused ($code): $message")

    /**
     * The server is not the pinned one: its SPKI differs from the pin (a reinstalled host, or another
     * server), or the certificate a host sent when pairing differs from the one of the handshake or the QR.
     * Each rejection eliminates one route. If every route rejects the pin, stop without unpairing.
     */
    class PinRejected(val presentedSpkiSha256: ByteArray?, cause: Throwable? = null) :
        ConnectionError("The server's certificate does not match the pinned one", cause) {
        override val reason get() = ConnectionReason.Unreachable
    }

    /** The host cannot be reached (no route, refused, timed out). Try the other host, or later. */
    class Unreachable(cause: Throwable? = null) : ConnectionError("Host unreachable${cause?.message?.let { ": $it" } ?: ""}", cause) {
        override val reason get() = ConnectionReason.Unreachable
    }

    /** TLS failed for a reason other than the pin (the host refused our certificate, no common version…). */
    class HandshakeFailed(cause: Throwable?) : ConnectionError("TLS handshake failed: ${cause?.message}", cause) {
        override val reason get() = ConnectionReason.Unreachable
    }

    /** The host closed for a reason that a later connection may not have (`slow_consumer`). */
    class ClosedByHost(val code: String, message: String) : ConnectionError("Closed by the host ($code): $message") {
        override val reconnect get() = true
    }

    /** The connection dropped (socket failure, keep-alive timeout, closed without a reason). */
    class ConnectionLost(
        message: String,
        cause: Throwable? = null,
        val signal: LossSignal = LossSignal.Transport,
    ) : ConnectionError(message, cause) {
        override val reason get() = ConnectionReason.Unreachable.takeIf { signal == LossSignal.Transport }
        override val reconnect get() = signal != LossSignal.ClientStop
    }

    /** The host broke the protocol: a first frame that is not `auth_status`, no `welcome` in time, a message over the limit… */
    class ProtocolViolation(message: String) : ConnectionError(message) {
        override val reason get() = ConnectionReason.Unreachable
        override val hostFault get() = true
    }

    companion object {
        /** The error of a KoeWire `close {code, message}`. */
        fun fromClose(code: CloseCode, message: String, older: ProtocolSide? = null): ConnectionError = when (code) {
            CloseCode.ProtocolIncompatible -> ProtocolIncompatible(message, older)
            CloseCode.Revoked -> Unpaired(message, PairingFailure.Revoked)
            else -> ClosedByHost(code.rawValue, message)
        }

        /** The error of a failed connection attempt. */
        fun fromTransport(e: TransportException): ConnectionError = when (e) {
            is TransportException.ServerRejected -> PinRejected(e.presentedSpkiSha256, e)
            is TransportException.Unreachable -> Unreachable(e)
            is TransportException.HandshakeFailed -> HandshakeFailed(e)
            is TransportException.UpgradeRefused -> ProtocolViolation(e.message ?: "WebSocket upgrade refused")
            is TransportException.Failed -> ConnectionLost(e.message ?: "Connection failed", e)
            is TransportException.NotConnected -> ConnectionLost("Not connected", e)
        }

        /** The error of an open connection that ended without a protocol reason. */
        fun fromTransportClose(close: TransportClose): ConnectionError = when (close) {
            TransportClose.ByClient -> ConnectionLost("Closed by the client", signal = LossSignal.ClientStop)
            is TransportClose.ByServer -> ConnectionLost("Closed by the host (WebSocket ${close.code} ${close.reason})")
            is TransportClose.KeepAliveTimeout -> ConnectionLost("No traffic for ${close.idleMs} ms")
            is TransportClose.FrameTooLarge -> ProtocolViolation("A message of ${close.bytes} bytes, over the limit of ${close.limit}")
            is TransportClose.Failure -> ConnectionLost("Connection failed: ${close.cause.message}", close.cause)
        }
    }
}

/** One end of a connection, for the protocol line that is too old ([ConnectionError.ProtocolIncompatible.older]). */
enum class ProtocolSide { Engine, App }
