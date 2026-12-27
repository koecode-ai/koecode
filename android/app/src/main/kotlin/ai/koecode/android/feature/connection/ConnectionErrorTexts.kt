// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.android.R
import ai.koecode.connection.ConnectionError
import androidx.annotation.StringRes

/** What the user can do about an error, shown as the button next to its text. */
enum class ErrorAction {
    /** Try the same thing again (the host may be back, the network may have changed). */
    Retry,

    /** Scan a new QR code (the link's token was used or is wrong). */
    ScanAgain,

    /** Pair with the QR code instead of the PIN (the PIN exchange could not verify the engine). */
    UseQr,

    /** Back to the start of pairing (a new PIN is needed, or another host). */
    StartOver,

    /** Nothing to retry here (an incompatible host): only close the message. */
    Dismiss,
}

/** The text of the button of each error action. */
@get:StringRes
val ErrorAction.label: Int
    get() = when (this) {
        ErrorAction.Retry -> R.string.retry
        ErrorAction.ScanAgain -> R.string.pairing_scan_again
        ErrorAction.UseQr -> R.string.pairing_scan_qr
        ErrorAction.StartOver -> R.string.add_engine_start_over
        ErrorAction.Dismiss -> R.string.ok
    }

/** An error as a screen shows it: its localized text and the one clear action. */
data class ErrorText(@param:StringRes val message: Int, val action: ErrorAction)

/**
 * The localized texts of [ConnectionError]s. The engine's own text
 * ([ConnectionError.message], in the engine's language) is only logged: the app shows its own.
 */
object ConnectionErrorTexts {

    /** How the pairing screen reports [error]; [viaLink] for a QR or link. */
    fun pairing(error: Throwable, viaLink: Boolean): ErrorText = when (error) {
        is ConnectionError.InvalidCredentials -> when {
            viaLink -> ErrorText(R.string.pairing_error_invalid_token, ErrorAction.ScanAgain)
            else -> ErrorText(R.string.incorrect_pin, ErrorAction.Retry)
        }
        is ConnectionError.PairingClosed -> when {
            viaLink -> ErrorText(R.string.pairing_error_closed_link, ErrorAction.ScanAgain)
            else -> ErrorText(R.string.pairing_error_closed, ErrorAction.StartOver)
        }
        is ConnectionError.TooManyAttempts -> ErrorText(R.string.pairing_error_too_many_attempts, ErrorAction.StartOver)
        is ConnectionError.PairingRefused -> ErrorText(R.string.pairing_error_refused, ErrorAction.StartOver)
        is ConnectionError.PinRejected ->
            ErrorText(if (viaLink) R.string.pairing_error_not_the_engine else R.string.error_certificate_changed, ErrorAction.Retry)
        // The PIN exchange did not verify the engine (maybe a machine in the middle): the QR does not depend on the network.
        is ConnectionError.PairingNotVerified -> ErrorText(R.string.pairing_error_not_verified, ErrorAction.UseQr)
        is ConnectionError -> ErrorText(connection(error), if (error.reconnect) ErrorAction.Retry else ErrorAction.Dismiss)
        is IllegalArgumentException -> ErrorText(R.string.pairing_error_invalid_link, ErrorAction.StartOver)
        else -> ErrorText(R.string.pairing_error_not_saved, ErrorAction.Retry)
    }

    /** The text of a paired engine's connection error (Settings › Connection). */
    @StringRes
    fun connection(error: ConnectionError): Int = when (error) {
        is ConnectionError.ProtocolIncompatible -> R.string.error_protocol_incompatible
        is ConnectionError.Unpaired -> when (error.signal) {
            ai.koecode.connection.PairingFailure.Revoked -> R.string.host_status_revoked
            ai.koecode.connection.PairingFailure.CertificateRejected -> R.string.host_status_certificate_rejected
            ai.koecode.connection.PairingFailure.NotPaired -> R.string.error_unpaired
        }
        is ConnectionError.PinRejected -> R.string.error_certificate_changed
        is ConnectionError.Unreachable -> R.string.error_unreachable
        is ConnectionError.HandshakeFailed -> R.string.add_engine_error_handshake
        is ConnectionError.InvalidCredentials -> R.string.incorrect_pin
        is ConnectionError.PairingClosed -> R.string.pairing_error_closed
        is ConnectionError.TooManyAttempts -> R.string.pairing_error_too_many_attempts
        is ConnectionError.PairingRefused -> R.string.pairing_error_refused
        is ConnectionError.PairingNotVerified -> R.string.pairing_error_not_verified
        is ConnectionError.ClosedByHost,
        is ConnectionError.ConnectionLost,
        is ConnectionError.ProtocolViolation,
        -> R.string.error_connection_lost
    }
}
