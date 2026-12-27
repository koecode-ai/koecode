// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.android.R
import ai.koecode.connection.ConnectionError
import java.io.IOException
import org.junit.Assert.assertEquals
import org.junit.Test

class ConnectionErrorTextsTest {

    @Test
    fun everyConnectionErrorHasItsText() {
        val texts = mapOf(
            ConnectionError.ProtocolIncompatible("x") to R.string.error_protocol_incompatible,
            ConnectionError.Unpaired("x") to R.string.error_unpaired,
            ConnectionError.Unpaired("x", ai.koecode.connection.PairingFailure.Revoked) to R.string.host_status_revoked,
            ConnectionError.Unpaired("x", ai.koecode.connection.PairingFailure.CertificateRejected) to R.string.host_status_certificate_rejected,
            ConnectionError.PinRejected(null) to R.string.error_certificate_changed,
            ConnectionError.Unreachable(IOException("x")) to R.string.error_unreachable,
            ConnectionError.HandshakeFailed(IOException("x")) to R.string.add_engine_error_handshake,
            ConnectionError.ClosedByHost("slow_consumer", "x") to R.string.error_connection_lost,
            ConnectionError.ConnectionLost("x") to R.string.error_connection_lost,
            ConnectionError.ProtocolViolation("x") to R.string.error_connection_lost,
            ConnectionError.PairingNotVerified("x") to R.string.pairing_error_not_verified,
        )
        for ((error, text) in texts) assertEquals(error::class.simpleName, text, ConnectionErrorTexts.connection(error))
    }

    @Test
    fun pairingErrorsDependOnTheWay() {
        val wrong = ConnectionError.InvalidCredentials("x")
        assertEquals(ErrorText(R.string.pairing_error_invalid_token, ErrorAction.ScanAgain), ConnectionErrorTexts.pairing(wrong, viaLink = true))
        assertEquals(ErrorText(R.string.incorrect_pin, ErrorAction.Retry), ConnectionErrorTexts.pairing(wrong, viaLink = false))

        val closed = ConnectionError.PairingClosed("x")
        assertEquals(R.string.pairing_error_closed_link, ConnectionErrorTexts.pairing(closed, viaLink = true).message)
        assertEquals(R.string.pairing_error_closed, ConnectionErrorTexts.pairing(closed, viaLink = false).message)

        // The PIN exchange could not verify the engine: its own text, and the way out is the QR.
        val notVerified = ConnectionError.PairingNotVerified("x")
        assertEquals(ErrorText(R.string.pairing_error_not_verified, ErrorAction.UseQr), ConnectionErrorTexts.pairing(notVerified, viaLink = false))
        assertEquals(R.string.pairing_scan_qr, ErrorAction.UseQr.label)

        assertEquals(
            ErrorText(R.string.error_protocol_incompatible, ErrorAction.Dismiss),
            ConnectionErrorTexts.pairing(ConnectionError.ProtocolIncompatible("x"), viaLink = false),
        )
        assertEquals(
            ErrorText(R.string.error_unreachable, ErrorAction.Retry),
            ConnectionErrorTexts.pairing(ConnectionError.Unreachable(), viaLink = false),
        )
        assertEquals(
            ErrorText(R.string.pairing_error_not_saved, ErrorAction.Retry),
            ConnectionErrorTexts.pairing(IOException("disk full"), viaLink = true),
        )
    }
}
