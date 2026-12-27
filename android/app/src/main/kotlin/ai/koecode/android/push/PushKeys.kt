// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.JsonFile
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.io.File
import java.io.IOException
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.SecureRandom
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.util.Base64
import javax.crypto.KeyAgreement
import kotlinx.serialization.Serializable

/**
 * This install's Web Push keys (RFC 8291 §2): one P-256 key pair whose private half never leaves its store, and a
 * 16-byte auth secret per paired engine. Each engine gets only its own secret, so a push that opens with an engine's
 * secret comes from that engine: no engine can write as another, and forgetting an unpaired engine's secret leaves
 * it unable to write at all. The engine encrypts each push to them; [WebPushDecrypter] opens it.
 */
interface PushKeys {
    /** The public key, uncompressed (65 bytes): KoeWire's `PushKeys.p256dh`. */
    val publicKey: ByteArray

    /** The ECDH shared secret with [peer], the sender's ephemeral key. */
    fun agree(peer: ECPublicKey): ByteArray

    /** The auth secret (16 bytes) of [engineId], made the first time: KoeWire's `PushKeys.auth` for that engine. */
    fun authFor(engineId: String): ByteArray

    /** Every engine's auth secret, by engine id. */
    fun auths(): Map<String, ByteArray>

    /** Drops [engineId]'s auth secret (the engine was unpaired). */
    fun forget(engineId: String)

    /** [publicKey] as KoeWire sends it: unpadded base64url. */
    val p256dh: String get() = base64Url(publicKey)

    companion object {
        fun base64Url(bytes: ByteArray): String = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)

        /** A fresh auth secret. */
        fun newAuth(): ByteArray = ByteArray(WebPushDecrypter.AUTH_SECRET).also { SecureRandom().nextBytes(it) }
    }
}

/**
 * The engines' auth secrets, in `noBackupFilesDir/push/auths.json`: `{"version": 1, "auths": {"<engine id>":
 * "<base64url>"}}`. A file that cannot be read starts from nothing, and each engine gets a new secret on its next
 * registration. Blocking; safe for concurrent use.
 */
class PushAuthSecrets(file: File, private val logger: ConnectionLogger = ConnectionLogger.NONE) {
    @Serializable
    private data class Contents(val version: Int = 1, val auths: Map<String, String> = emptyMap())

    private val store = JsonFile(file, Contents.serializer(), "push_auths_unreadable", logger)
    private var held: Map<String, ByteArray>? = null

    @Synchronized
    fun all(): Map<String, ByteArray> = held ?: load().also { held = it }

    /** [engineId]'s secret, made and saved the first time. Throws [IOException] when it cannot be saved. */
    @Synchronized
    fun of(engineId: String): ByteArray {
        all()[engineId]?.let { return it }
        val auth = PushKeys.newAuth()
        save(all() + (engineId to auth))
        return auth
    }

    @Synchronized
    fun forget(engineId: String) {
        if (engineId !in all()) return
        save(all() - engineId)
    }

    /** Keeps only the secrets of [engines] (the paired ones): an engine unpaired while the app was not looking. */
    @Synchronized
    fun retain(engines: Set<String>) {
        val kept = all().filterKeys { it in engines }
        if (kept.size != all().size) save(kept)
    }

    private fun load(): Map<String, ByteArray> =
        store.load()?.auths.orEmpty().mapNotNull { (engine, text) ->
            val bytes = try {
                Base64.getUrlDecoder().decode(text)
            } catch (_: IllegalArgumentException) {
                null
            }
            bytes?.takeIf { it.size == WebPushDecrypter.AUTH_SECRET }?.let { engine to it }
        }.toMap()

    private fun save(auths: Map<String, ByteArray>) {
        store.save(Contents(auths = auths.mapValues { PushKeys.base64Url(it.value) }))
        held = auths
    }
}

/**
 * The keys in the Android Keystore: the private key is made there with `PURPOSE_AGREE_KEY` (API 31) and the
 * Keystore runs the ECDH; the engines' auth secrets are [PushAuthSecrets]. Nothing of it is backed up: a restored
 * phone makes new keys, and each engine gets them on its next registration.
 */
class KeystorePushKeys private constructor(
    private val privateKey: PrivateKey,
    override val publicKey: ByteArray,
    private val secrets: PushAuthSecrets,
) : PushKeys {
    override fun agree(peer: ECPublicKey): ByteArray =
        KeyAgreement.getInstance("ECDH", KEYSTORE).run {
            init(privateKey)
            doPhase(peer, true)
            generateSecret()
        }

    override fun authFor(engineId: String): ByteArray = secrets.of(engineId)

    override fun auths(): Map<String, ByteArray> = secrets.all()

    override fun forget(engineId: String) = secrets.forget(engineId)

    companion object {
        private const val KEYSTORE = "AndroidKeyStore"
        const val ALIAS = "koecode_push_p256"

        /**
         * The keys of this install, the key pair made the first time. [alias]: another only in the device tests.
         * Throws [java.security.GeneralSecurityException] or [java.security.ProviderException] when the Keystore fails.
         */
        fun load(secrets: PushAuthSecrets, alias: String = ALIAS): KeystorePushKeys {
            val store = KeyStore.getInstance(KEYSTORE).apply { load(null) }
            val entry = store.getEntry(alias, null) as? KeyStore.PrivateKeyEntry
            if (entry != null) {
                val public = entry.certificate.publicKey as ECPublicKey
                return KeystorePushKeys(entry.privateKey, WebPushDecrypter.uncompressed(public), secrets)
            }
            val pair = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, KEYSTORE).run {
                initialize(
                    KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_AGREE_KEY)
                        .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                        .build(),
                )
                generateKeyPair()
            }
            return KeystorePushKeys(pair.private, WebPushDecrypter.uncompressed(pair.public as ECPublicKey), secrets)
        }
    }
}
