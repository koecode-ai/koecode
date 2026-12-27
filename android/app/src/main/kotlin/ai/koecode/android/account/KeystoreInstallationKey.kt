// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.account

import ai.koecode.account.InstallationKey
import ai.koecode.android.connection.KeystoreIdentity
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import java.security.GeneralSecurityException
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.ProviderException
import java.security.Signature
import java.security.spec.ECGenParameterSpec

/**
 * The installation's key toward the accounts service and the push relay: a non-exportable
 * EC P-256 key of the Android Keystore, purpose SIGN, made on first use (StrongBox when the phone has one, else the
 * TEE) and never backed up. It is not the client identity the engines know (`KeystoreIdentity`), so engines and the
 * service cannot link the two. The private key is only a handle: it never leaves the Keystore.
 */
class KeystoreInstallationKey private constructor(private val privateKey: PrivateKey, override val spki: ByteArray) : InstallationKey {
    override val fingerprint: String = super.fingerprint

    override fun sign(message: ByteArray): ByteArray = Signature.getInstance("SHA256withECDSA").run {
        initSign(privateKey)
        update(message)
        sign()
    }

    companion object {
        const val ALIAS: String = "koecode-installation"
        private val lock = Any()

        /** The stored key, or a new one. Null when the Keystore cannot keep one: the app then never signs in. Blocking. */
        fun load(alias: String = ALIAS): KeystoreInstallationKey? = synchronized(lock) {
            try {
                val store = KeyStore.getInstance(KeystoreIdentity.ANDROID_KEYSTORE).apply { load(null) }
                if (!store.containsAlias(alias)) generate(alias)
                val key = store.getKey(alias, null) as? PrivateKey ?: return null
                val spki = store.getCertificate(alias)?.publicKey?.encoded ?: return null
                KeystoreInstallationKey(key, spki)
            } catch (_: GeneralSecurityException) {
                null
            } catch (_: ProviderException) {
                null
            }
        }

        private fun generate(alias: String) {
            fun spec(strongBox: Boolean) = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                .setDigests(KeyProperties.DIGEST_SHA256)
                .setUserAuthenticationRequired(false)
                .setIsStrongBoxBacked(strongBox)
                .build()
            val generator = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, KeystoreIdentity.ANDROID_KEYSTORE)
            try {
                generator.initialize(spec(strongBox = true))
                generator.generateKeyPair()
            } catch (_: StrongBoxUnavailableException) {
                generator.initialize(spec(strongBox = false))
                generator.generateKeyPair()
            }
        }
    }
}
