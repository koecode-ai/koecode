// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.engine.SecretCipher
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.security.ProviderException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Seals the secrets of the paired engines file (each engine's Tailcat address and node key) with an
 * AES-256-GCM key of the Android Keystore: made on first use, never exportable, no user
 * authentication (the connections run with the screen locked). A sealed value is
 * `version (1) | IV (12) | ciphertext and tag`; the IV is the Keystore's own, random per seal.
 *
 * The key is not in Auto Backup: a restored phone cannot open the old values, and the engines keep
 * no remote route until they learn it again (`JsonFilePairedEngineStore`).
 */
class KeystoreSecretCipher(private val alias: String = ALIAS) : SecretCipher {
    private val lock = Any()

    override fun seal(plain: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        wrap { cipher.init(Cipher.ENCRYPT_MODE, key(create = true)) }
        val iv = cipher.iv
        if (iv == null || iv.size != IV_BYTES) throw GeneralSecurityException("Unexpected IV")
        return byteArrayOf(FORMAT) + iv + wrap { cipher.doFinal(plain) }
    }

    override fun open(sealed: ByteArray): ByteArray {
        if (sealed.size < 1 + IV_BYTES + TAG_BYTES || sealed[0] != FORMAT) throw GeneralSecurityException("Not a sealed value")
        val key = key(create = false) ?: throw GeneralSecurityException("No key")
        val cipher = Cipher.getInstance(TRANSFORMATION)
        return wrap {
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(TAG_BYTES * 8, sealed, 1, IV_BYTES))
            cipher.doFinal(sealed, 1 + IV_BYTES, sealed.size - 1 - IV_BYTES)
        }
    }

    /** Deletes the key: whatever it sealed can no longer be opened. */
    fun delete() = synchronized(lock) {
        keyStore().takeIf { it.containsAlias(alias) }?.deleteEntry(alias)
        Unit
    }

    private fun key(create: Boolean): SecretKey? = synchronized(lock) {
        val store = keyStore()
        (store.getKey(alias, null) as? SecretKey)?.let { return it }
        if (!create) return null
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KeystoreIdentity.ANDROID_KEYSTORE)
        generator.init(
            KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(KEY_BITS)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                // The Keystore picks the IV: a caller cannot reuse one.
                .setRandomizedEncryptionRequired(true)
                .setUserAuthenticationRequired(false)
                .build(),
        )
        generator.generateKey()
    }

    private fun keyStore(): KeyStore = KeyStore.getInstance(KeystoreIdentity.ANDROID_KEYSTORE).apply { load(null) }

    /** Keystore failures come as [ProviderException] or [IllegalStateException] too: all are «cannot». */
    private inline fun <T> wrap(block: () -> T): T = try {
        block()
    } catch (e: GeneralSecurityException) {
        throw e
    } catch (e: ProviderException) {
        throw GeneralSecurityException("Keystore: ${e::class.simpleName}", e)
    } catch (e: IllegalStateException) {
        throw GeneralSecurityException("Keystore: ${e::class.simpleName}", e)
    }

    companion object {
        const val ALIAS: String = "koecode_engine_secrets"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val KEY_BITS = 256
        private const val IV_BYTES = 12
        private const val TAG_BYTES = 16
        private const val FORMAT: Byte = 1
    }
}
