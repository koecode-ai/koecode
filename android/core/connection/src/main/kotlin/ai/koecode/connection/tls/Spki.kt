// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tls

import java.security.MessageDigest
import java.security.cert.X509Certificate
import java.util.Base64

/**
 * The SHA-256 of a certificate's SubjectPublicKeyInfo: the pin of a paired engine (from the QR's
 * `fp`, or from the certificate received while pairing). The hosts' certificates are self-signed
 * and their names change between LAN and Tailscale, so the pin is the whole check.
 */
object Spki {
    /** Length of a pin, in bytes. */
    const val PIN_BYTES: Int = 32

    fun sha256(certificate: X509Certificate): ByteArray =
        MessageDigest.getInstance("SHA-256").digest(certificate.publicKey.encoded)

    fun sha256Hex(certificate: X509Certificate): String = sha256(certificate).toHex()

    fun matches(certificate: X509Certificate, pin: ByteArray): Boolean =
        MessageDigest.isEqual(sha256(certificate), pin)

    /**
     * Reads a pin written as 64 hex digits (how `PairedEngine.spkiPin` stores it) or as base64 /
     * base64url of 32 bytes, with or without padding (the QR's `fp`); null when it is neither.
     */
    fun parsePin(text: String): ByteArray? {
        val s = text.trim()
        if (s.length == PIN_BYTES * 2 && s.all { it.isHexDigit() }) return s.hexToBytes()
        val bytes = runCatching { Base64.getUrlDecoder().decode(s.replace('+', '-').replace('/', '_').trimEnd('=')) }.getOrNull()
        return bytes?.takeIf { it.size == PIN_BYTES }
    }

    /**
     * The short fingerprint shown to the user to compare with the host's while pairing by PIN:
     * the first 8 bytes of the pin, upper-case hex in groups of four (`1A2B 3C4D 5E6F 7A8B`).
     */
    fun shortFingerprint(pin: ByteArray): String =
        pin.copyOf(minOf(8, pin.size)).toHex().uppercase().chunked(4).joinToString(" ")

    fun shortFingerprint(certificate: X509Certificate): String = shortFingerprint(sha256(certificate))

    private fun Char.isHexDigit(): Boolean = this in '0'..'9' || this in 'a'..'f' || this in 'A'..'F'
}

fun ByteArray.toHex(): String = joinToString("") { "%02x".format(it) }

/** Hex digits to bytes; throws [IllegalArgumentException] when [this] is not hex. */
fun String.hexToBytes(): ByteArray {
    require(length % 2 == 0) { "Odd hex length" }
    return ByteArray(length / 2) { i -> substring(i * 2, i * 2 + 2).toInt(16).toByte() }
}
