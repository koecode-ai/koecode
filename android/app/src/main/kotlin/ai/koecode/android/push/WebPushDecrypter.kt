// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import java.math.BigInteger
import java.nio.ByteBuffer
import java.security.AlgorithmParameters
import java.security.GeneralSecurityException
import java.security.KeyFactory
import java.security.ProviderException
import java.security.interfaces.ECPublicKey
import java.security.spec.ECFieldFp
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.ECPoint
import java.security.spec.ECPublicKeySpec
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/**
 * The device's side of Web Push message encryption (RFC 8291) with the `aes128gcm` content coding (RFC 8188), as
 * the engine encrypts each push for this install ([PushKeys]). A push message is one record (RFC 8291 §4): the
 * header (salt, record size, the sender's ephemeral public key as the key id) and one AES-128-GCM record whose
 * plaintext ends with the last record's padding delimiter (`0x02`) and zeros. Each engine has its own auth secret
 * ([PushKeys.authFor]), so the secret that opens a message names the engine that wrote it.
 */
object WebPushDecrypter {
    /** Why a payload was not decrypted; never its content. */
    enum class Failure { Malformed, KeyAgreement, Authentication, Padding }

    sealed interface Result {
        /** Opened with [engineId]'s auth secret: that engine wrote it. */
        data class Plain(val bytes: ByteArray, val engineId: String) : Result {
            override fun equals(other: Any?) = other is Plain && bytes.contentEquals(other.bytes) && engineId == other.engineId
            override fun hashCode() = 31 * bytes.contentHashCode() + engineId.hashCode()
        }

        data class Refused(val failure: Failure) : Result
    }

    /**
     * [body], the payload as an engine wrote it (the decoded `aes128gcm` message), decrypted with [keys]: tried with
     * each engine's auth secret, since only the right one authenticates (a GCM tag).
     */
    fun decrypt(body: ByteArray, keys: PushKeys): Result {
        if (body.size < HEADER + TAG + 1) return Result.Refused(Failure.Malformed)
        val header = ByteBuffer.wrap(body)
        val salt = ByteArray(SALT).also { header.get(it) }
        val recordSize = header.int.toLong() and 0xFFFFFFFFL
        val idLength = header.get().toInt() and 0xFF
        if (idLength != PUBLIC_KEY || recordSize < MIN_RECORD_SIZE) return Result.Refused(Failure.Malformed)
        val senderKey = ByteArray(PUBLIC_KEY).also { header.get(it) }
        val record = body.copyOfRange(HEADER, body.size)
        // One record only: a longer message is not a push message (RFC 8291 §4).
        if (record.size > recordSize) return Result.Refused(Failure.Malformed)
        val sender = publicKey(senderKey) ?: return Result.Refused(Failure.Malformed)

        val ecdhSecret = try {
            keys.agree(sender)
        } catch (_: GeneralSecurityException) {
            return Result.Refused(Failure.KeyAgreement)
        } catch (_: ProviderException) {
            // The Android Keystore reports its own failures (KeyMint's) as ProviderException.
            return Result.Refused(Failure.KeyAgreement)
        }
        val keyInfo = "WebPush: info".toByteArray() + byteArrayOf(0) + keys.publicKey + senderKey + byteArrayOf(1)
        for ((engineId, auth) in keys.auths()) {
            val padded = open(record, salt, ecdhSecret, auth, keyInfo) ?: continue
            // The last (and only) record: the plaintext, the delimiter 0x02, then only zeros.
            val delimiter = padded.indexOfLast { it != 0.toByte() }
            if (delimiter < 0 || padded[delimiter] != LAST_RECORD) return Result.Refused(Failure.Padding)
            return Result.Plain(padded.copyOf(delimiter), engineId)
        }
        return Result.Refused(Failure.Authentication)
    }

    /** The record decrypted with [auth]'s keys (RFC 8291 §3.4, RFC 8188 §2.2–2.3); null when its tag does not match. */
    private fun open(record: ByteArray, salt: ByteArray, ecdhSecret: ByteArray, auth: ByteArray, keyInfo: ByteArray): ByteArray? {
        val ikm = hmac(hmac(auth, ecdhSecret), keyInfo)
        val prk = hmac(salt, ikm)
        val cek = hmac(prk, "Content-Encoding: aes128gcm".toByteArray() + byteArrayOf(0, 1)).copyOf(CEK)
        val nonce = hmac(prk, "Content-Encoding: nonce".toByteArray() + byteArrayOf(0, 1)).copyOf(NONCE)
        return try {
            Cipher.getInstance("AES/GCM/NoPadding").run {
                init(Cipher.DECRYPT_MODE, SecretKeySpec(cek, "AES"), GCMParameterSpec(TAG * 8, nonce))
                doFinal(record)
            }
        } catch (_: GeneralSecurityException) {
            null
        }
    }

    /**
     * An uncompressed P-256 point (`0x04 ‖ x ‖ y`) as a public key; null when it is not one on the curve. The curve's
     * equation is checked here, since not every provider checks it before the key agreement.
     */
    fun publicKey(point: ByteArray): ECPublicKey? {
        if (point.size != PUBLIC_KEY || point[0] != UNCOMPRESSED) return null
        val x = BigInteger(1, point.copyOfRange(1, 33))
        val y = BigInteger(1, point.copyOfRange(33, PUBLIC_KEY))
        if (!onCurve(x, y)) return null
        return try {
            KeyFactory.getInstance("EC").generatePublic(ECPublicKeySpec(ECPoint(x, y), p256)) as ECPublicKey
        } catch (e: GeneralSecurityException) {
            null
        }
    }

    /** y² = x³ + ax + b (mod p), with both coordinates below p. */
    private fun onCurve(x: BigInteger, y: BigInteger): Boolean {
        val field = p256.curve.field as ECFieldFp
        val prime = field.p
        if (x >= prime || y >= prime) return false
        val left = y.multiply(y).mod(prime)
        val right = x.pow(3).add(p256.curve.a.multiply(x)).add(p256.curve.b).mod(prime)
        return left == right
    }

    /** [key] as RFC 8291 writes it: the uncompressed point, 65 bytes. */
    fun uncompressed(key: ECPublicKey): ByteArray =
        byteArrayOf(UNCOMPRESSED) + fixed(key.w.affineX) + fixed(key.w.affineY)

    private fun fixed(coordinate: BigInteger): ByteArray {
        val bytes = coordinate.toByteArray()
        return when {
            bytes.size == COORDINATE -> bytes
            bytes.size > COORDINATE -> bytes.copyOfRange(bytes.size - COORDINATE, bytes.size)
            else -> ByteArray(COORDINATE - bytes.size) + bytes
        }
    }

    private val p256: ECParameterSpec by lazy {
        AlgorithmParameters.getInstance("EC").run {
            init(ECGenParameterSpec("secp256r1"))
            getParameterSpec(ECParameterSpec::class.java)
        }
    }

    private fun hmac(key: ByteArray, data: ByteArray): ByteArray =
        Mac.getInstance("HmacSHA256").run {
            init(SecretKeySpec(key, "HmacSHA256"))
            doFinal(data)
        }

    const val SALT = 16
    const val PUBLIC_KEY = 65
    const val AUTH_SECRET = 16
    private const val COORDINATE = 32
    private const val HEADER = SALT + 4 + 1 + PUBLIC_KEY
    private const val TAG = 16
    private const val CEK = 16
    private const val NONCE = 12
    private const val MIN_RECORD_SIZE = 18L
    private const val UNCOMPRESSED: Byte = 0x04
    private const val LAST_RECORD: Byte = 0x02
}
