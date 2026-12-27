// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import java.math.BigInteger
import java.nio.ByteBuffer
import java.security.AlgorithmParameters
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.PrivateKey
import java.security.SecureRandom
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.ECPrivateKeySpec
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

internal fun b64(text: String): ByteArray = Base64.getUrlDecoder().decode(text.replace(" ", ""))

internal fun b64(bytes: ByteArray): String = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)

private val p256: ECParameterSpec by lazy {
    AlgorithmParameters.getInstance("EC").run {
        init(ECGenParameterSpec("secp256r1"))
        getParameterSpec(ECParameterSpec::class.java)
    }
}

internal fun privateKey(scalar: ByteArray): PrivateKey =
    KeyFactory.getInstance("EC").generatePrivate(ECPrivateKeySpec(BigInteger(1, scalar), p256))

private fun ecdh(private: PrivateKey, peer: ECPublicKey): ByteArray =
    KeyAgreement.getInstance("ECDH").run {
        init(private)
        doPhase(peer, true)
        generateSecret()
    }

/** [PushKeys] in software, as the Keystore's would be (the JVM tests have no Keystore). */
internal class SoftwarePushKeys(
    private val private: PrivateKey,
    override val publicKey: ByteArray,
    auths: Map<String, ByteArray> = emptyMap(),
) : PushKeys {
    private val auths = auths.toMutableMap()

    override fun agree(peer: ECPublicKey): ByteArray = ecdh(private, peer)

    @Synchronized
    override fun authFor(engineId: String): ByteArray = auths.getOrPut(engineId) { PushKeys.newAuth() }

    @Synchronized
    override fun auths(): Map<String, ByteArray> = auths.toMap()

    @Synchronized
    override fun forget(engineId: String) {
        auths.remove(engineId)
    }

    companion object {
        /** Fresh keys, with a secret for each of [engines]. */
        fun random(vararg engines: String): SoftwarePushKeys {
            val pair = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
            return SoftwarePushKeys(pair.private, WebPushDecrypter.uncompressed(pair.public as ECPublicKey), engines.associateWith { PushKeys.newAuth() })
        }
    }
}

/**
 * The engine's side (RFC 8291 §3.4, one `aes128gcm` record), for the tests: with [salt] and [sender] fixed, it is the
 * RFC's example. [engine]: whose auth secret of [to] it uses, as that engine would.
 */
internal object WebPushTestEncrypter {
    fun encrypt(
        plaintext: ByteArray,
        to: PushKeys,
        engine: String,
        salt: ByteArray = ByteArray(16).also { SecureRandom().nextBytes(it) },
        sender: Pair<PrivateKey, ByteArray> = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }
            .generateKeyPair().let { it.private to WebPushDecrypter.uncompressed(it.public as ECPublicKey) },
        recordSize: Int = 4096,
        /** The padding delimiter: 0x02 ends the last record, 0x01 another one; null writes none. */
        delimiter: Byte? = 2,
        zeros: Int = 0,
    ): ByteArray {
        val (senderPrivate, senderPublic) = sender
        val secret = ecdh(senderPrivate, WebPushDecrypter.publicKey(to.publicKey)!!)
        val prkKey = hmac(to.authFor(engine), secret)
        val ikm = hmac(prkKey, "WebPush: info".toByteArray() + byteArrayOf(0) + to.publicKey + senderPublic + byteArrayOf(1))
        val prk = hmac(salt, ikm)
        val cek = hmac(prk, "Content-Encoding: aes128gcm".toByteArray() + byteArrayOf(0, 1)).copyOf(16)
        val nonce = hmac(prk, "Content-Encoding: nonce".toByteArray() + byteArrayOf(0, 1)).copyOf(12)
        val record = Cipher.getInstance("AES/GCM/NoPadding").run {
            init(Cipher.ENCRYPT_MODE, SecretKeySpec(cek, "AES"), GCMParameterSpec(128, nonce))
            doFinal(plaintext + (delimiter?.let { byteArrayOf(it) } ?: ByteArray(0)) + ByteArray(zeros))
        }
        val header = ByteBuffer.allocate(16 + 4 + 1 + 65).put(salt).putInt(recordSize).put(65.toByte()).put(senderPublic).array()
        return header + record
    }

    private fun hmac(key: ByteArray, data: ByteArray): ByteArray =
        Mac.getInstance("HmacSHA256").run {
            init(SecretKeySpec(key, "HmacSHA256"))
            doFinal(data)
        }
}
