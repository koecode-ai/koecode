// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import java.security.SecureRandom
import java.util.Base64

/**
 * The installation's P-256 key: its identity toward the accounts service and the push relay, made on the device and
 * never leaving it (the app's is in the Android Keystore). It is not the device's key toward its engines, so engines
 * and the service cannot link the two.
 */
interface InstallationKey {
    /** The SubjectPublicKeyInfo in DER, sent with every signed request. */
    val spki: ByteArray

    /** The ASN.1 DER ECDSA P-256 SHA-256 signature of [message]. */
    fun sign(message: ByteArray): ByteArray

    /** Lower-case hex of the SHA-256 of [spki]: the installation's id at the service. */
    val fingerprint: String get() = sha256(spki).toHex()
}

/**
 * A signed request (the contract's «Signed requests»): the canonical string an installation key signs for each call,
 * as `assets/pro/request-cases.json` gives it, and the four headers that carry it.
 */
object SignedRequest {
    const val IDENTITY: String = "KoeCode-Identity"
    const val TIMESTAMP: String = "KoeCode-Timestamp"
    const val NONCE: String = "KoeCode-Nonce"
    const val SIGNATURE: String = "KoeCode-Signature"

    private val random = SecureRandom()

    /** Prefix, audience, method, path and query, the body's SHA-256, timestamp, nonce and the fingerprint, one per line. */
    fun stringToSign(audience: String, method: String, pathQuery: String, body: ByteArray, timestamp: Long, nonce: String, fingerprint: String): ByteArray =
        listOf("KoeCode signed request v1", audience, method.uppercase(), pathQuery, sha256(body).toHex(), timestamp.toString(), nonce, fingerprint)
            .joinToString("\n").toByteArray(Charsets.UTF_8)

    /** 128 random bits, base64url without padding (22 characters). */
    fun nonce(): String = Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(16).also(random::nextBytes))

    /** The four headers of a signed request by [key]. */
    fun headers(key: InstallationKey, audience: String, method: String, pathQuery: String, body: ByteArray, timestamp: Long, nonce: String = nonce()): Map<String, String> {
        val message = stringToSign(audience, method, pathQuery, body, timestamp, nonce, key.fingerprint)
        return linkedMapOf(
            IDENTITY to Base64.getEncoder().encodeToString(key.spki),
            TIMESTAMP to timestamp.toString(),
            NONCE to nonce,
            SIGNATURE to Base64.getEncoder().encodeToString(key.sign(message)),
        )
    }
}
