// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.connection.pairing.PinExchange
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.x509FromDer
import ai.koecode.koewire.EngineInfo
import ai.koecode.koewire.PairingClaimParams
import ai.koecode.koewire.PairingPinConfirmParams
import ai.koecode.koewire.PairingPinExchangeParams
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import java.io.IOException
import java.security.cert.CertificateException
import java.security.cert.X509Certificate

/** What proves the user may pair: the token `t` of a pairing link (QR), or the PIN the host shows. */
sealed interface PairingCredential {
    data class Token(val token: String) : PairingCredential {
        override fun toString(): String = "Token(…)"
    }

    data class Pin(val pin: String) : PairingCredential {
        override fun toString(): String = "Pin(…)"
    }
}

/** A successful pairing: what the app pins and stores for the host. */
class PairingOutcome(
    /** This device's id on the host. */
    val deviceId: String,
    /** The host's certificate, from `pairing.claim`'s (or `pairing.pin_confirm`'s) `engine_certificate`. */
    val certificate: X509Certificate,
    /** The SHA-256 of its SPKI: the pin of every later connection. */
    val spkiSha256: ByteArray,
    /** The host's identity. */
    val engine: EngineInfo,
)

/**
 * The two certificates of a pairing connection as this device saw them in TLS: the server's (captured
 * in the handshake) and its own. The PIN exchange of an engine binds the PIN to both
 * ([PinExchange.channelId]), so a machine in the middle, which shows other certificates to each end,
 * cannot complete it even with the right PIN.
 */
class PairingCertificates(val server: X509Certificate, val client: X509Certificate)

/**
 * Pairing on an open, not yet authenticated session:
 *
 * - **Token** (a pairing link or QR, any host): `pairing.claim {token, device_name, client}`.
 * - **PIN**: the PIN never travels. `pairing.pin_exchange {sid, share, device_name, client}`
 *   and `pairing.pin_confirm {confirmation}` run CPace bound to the connection's [PairingCertificates]
 *   ([PinExchange], `engine/internal/pairing/pin.go`); the engine's `Tb` and its `engine_certificate`
 *   (which must be the one seen in TLS) are checked before anything is returned.
 *
 * The certificate the host returns must then have the SPKI the app expects: the `fp` of the QR, or the
 * one of the certificate captured in the handshake (PIN, trust on first use, shown to the user as a short
 * fingerprint). Then the caller pins it, stores the host and reconnects.
 */
object PairingClaim {
    /**
     * Claims with [credential] and checks the host's certificate against [expectedSpkiSha256].
     * [certificates] are the connection's, needed for a PIN on an engine. Throws [ConnectionError]:
     * [ConnectionError.InvalidCredentials] (wrong PIN or token, or a machine in the middle that relays to
     * the engine), [ConnectionError.PairingNotVerified] (the engine's confirmation or certificate does not
     * check: a machine in the middle answering itself), [ConnectionError.PairingClosed] (no window open),
     * [ConnectionError.TooManyAttempts], [ConnectionError.PinRejected] (another certificate), or the
     * connection's error. A cancelled claim abandons its exchange.
     */
    suspend fun claim(
        session: ProtocolSession,
        credential: PairingCredential,
        client: ClientDescription,
        expectedSpkiSha256: ByteArray,
        certificates: PairingCertificates? = null,
        logger: ConnectionLogger = ConnectionLogger.NONE,
    ): PairingOutcome = claim(session, credential, client, expectedSpkiSha256, certificates, logger, PinExchange::Initiator)

    /** [claim] with the PIN exchange made by [newExchange] (the tests watch it be wiped). */
    internal suspend fun claim(
        session: ProtocolSession,
        credential: PairingCredential,
        client: ClientDescription,
        expectedSpkiSha256: ByteArray,
        certificates: PairingCertificates?,
        logger: ConnectionLogger,
        newExchange: (pin: String, serverCertificateDer: ByteArray, clientCertificateDer: ByteArray) -> PinExchange.Initiator,
    ): PairingOutcome {
        val claimed = try {
            when (credential) {
                is PairingCredential.Token -> session.call(
                    RpcMethods.PairingClaim,
                    PairingClaimParams(token = credential.token, deviceName = client.deviceName, client = client.toClientInfo()),
                ).let { Claimed(it.deviceId, it.engineCertificate, it.engine) }
                is PairingCredential.Pin -> pinExchange(session, credential.pin, client, certificates, logger, newExchange)
            }
        } catch (e: CallException) {
            throw errorOf(e).also { logFailure(logger, it) }
        } catch (e: ConnectionError.PairingNotVerified) {
            throw e.also { logFailure(logger, it) }
        }
        val certificate = try {
            x509FromDer(claimed.engineCertificate)
        } catch (e: CertificateException) {
            throw ConnectionError.ProtocolViolation("pairing: unreadable engine_certificate (${e.message})")
        }
        val spki = Spki.sha256(certificate)
        if (!spki.contentEquals(expectedSpkiSha256)) {
            logger.log("pairing_certificate_mismatch")
            throw ConnectionError.PinRejected(spki)
        }
        logger.log("paired", "engine_id" to claimed.engine.engineId, "device_id" to claimed.deviceId)
        return PairingOutcome(claimed.deviceId, certificate, spki, claimed.engine)
    }

    /** What every way of claiming returns: `pairing.claim`'s result, or `pairing.pin_confirm`'s once checked. */
    private class Claimed(val deviceId: String, val engineCertificate: ByteArray, val engine: EngineInfo)

    private fun logFailure(logger: ConnectionLogger, error: ConnectionError) =
        logger.log("pairing_failed", "error" to error::class.simpleName)

    /**
     * An engine's PIN pairing: `pairing.pin_exchange` → `pairing.pin_confirm`, then `Tb` and the engine's
     * certificate checked. The exchange is wiped whatever happens (a failed call, a cut, a cancellation).
     */
    private suspend fun pinExchange(
        session: ProtocolSession,
        pin: String,
        client: ClientDescription,
        certificates: PairingCertificates?,
        logger: ConnectionLogger,
        newExchange: (String, ByteArray, ByteArray) -> PinExchange.Initiator,
    ): Claimed {
        certificates ?: throw ConnectionError.HandshakeFailed(IOException("No TLS certificates for the PIN exchange"))
        val serverDer = certificates.server.encoded
        val exchange = newExchange(pin, serverDer, certificates.client.encoded)
        try {
            logger.log("pairing_pin_exchange")
            val answer = session.call(
                RpcMethods.PairingPinExchange,
                PairingPinExchangeParams(
                    sid = exchange.sessionId,
                    share = exchange.share,
                    deviceName = client.deviceName,
                    client = client.toClientInfo(),
                ),
            )
            val ta = try {
                exchange.confirm(answer.share)
            } catch (e: PinExchange.InvalidShareException) {
                throw ConnectionError.PairingNotVerified("pairing.pin_exchange: unusable engine share (${e.message})")
            }
            val result = session.call(RpcMethods.PairingPinConfirm, PairingPinConfirmParams(confirmation = ta))
            if (!exchange.verify(result.confirmation)) {
                throw ConnectionError.PairingNotVerified("pairing.pin_confirm: the engine's confirmation does not match")
            }
            if (!result.engineCertificate.contentEquals(serverDer)) {
                throw ConnectionError.PairingNotVerified("pairing.pin_confirm: engine_certificate is not the certificate of the TLS handshake")
            }
            return Claimed(result.deviceId, result.engineCertificate, result.engine)
        } finally {
            exchange.abandon()
        }
    }

    /** The common error of a failed pairing call (`pairing.claim`, `pairing.pin_exchange`, `pairing.pin_confirm`). */
    fun errorOf(e: CallException): ConnectionError = when (e) {
        is CallException.Remote -> when (e.code) {
            RpcErrorCode.InvalidCredentials -> ConnectionError.InvalidCredentials(e.error.message)
            RpcErrorCode.PairingClosed -> ConnectionError.PairingClosed(e.error.message)
            RpcErrorCode.RateLimited -> ConnectionError.TooManyAttempts(e.error.message, e.error.retryAfterMs)
            else -> ConnectionError.PairingRefused(e.code.rawValue, e.error.message)
        }
        is CallException.Timeout -> ConnectionError.ConnectionLost("pairing: no answer in ${e.timeoutMs} ms", e)
        is CallException.Disconnected -> e.reason ?: ConnectionError.ConnectionLost("pairing: disconnected", e)
        is CallException.Expired -> ConnectionError.ConnectionLost(e.message ?: "pairing call expired", e)
        is CallException.Malformed -> ConnectionError.ProtocolViolation(e.message ?: "pairing: malformed result")
    }
}
