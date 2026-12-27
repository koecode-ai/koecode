// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.identity.ClientIdentity
import ai.koecode.connection.identity.ClientIdentityStore
import ai.koecode.connection.identity.IdentityDefaults
import ai.koecode.connection.log
import ai.koecode.connection.tls.Spki
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyInfo
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import java.math.BigInteger
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.ProviderException
import java.security.SecureRandom
import java.security.cert.X509Certificate
import java.security.spec.ECGenParameterSpec
import java.util.Date
import java.util.concurrent.TimeUnit

/**
 * The client identity in the Android Keystore: a
 * non-exportable EC P-256 key with purpose SIGN and no user authentication, and the self-signed
 * certificate the Keystore issues for it (CN `KoeCode-<device name>`, ten years, as iOS).
 *
 * Digests SHA-256 **and NONE**: Conscrypt signs the TLS 1.3 handshake through the Keystore with
 * `NONEwithECDSA` (it hands over a digest already computed); without NONE the client handshake fails.
 *
 * [privateKey] is only a handle: the key never leaves the Keystore.
 */
class KeystoreIdentity internal constructor(
    override val alias: String,
    override val privateKey: PrivateKey,
    override val certificate: X509Certificate,
) : ClientIdentity {

    /** `KeyInfo.securityLevel` as a name: STRONGBOX, TEE, SOFTWARE… */
    override val keyStorage: String by lazy {
        runCatching { securityLevelName(keyInfo().securityLevel) }.getOrDefault("UNKNOWN")
    }

    fun keyInfo(): KeyInfo =
        KeyFactory.getInstance(privateKey.algorithm, ANDROID_KEYSTORE).getKeySpec(privateKey, KeyInfo::class.java)

    companion object {
        const val ANDROID_KEYSTORE: String = "AndroidKeyStore"

        fun securityLevelName(level: Int): String = when (level) {
            KeyProperties.SECURITY_LEVEL_SOFTWARE -> "SOFTWARE"
            KeyProperties.SECURITY_LEVEL_TRUSTED_ENVIRONMENT -> "TEE"
            KeyProperties.SECURITY_LEVEL_STRONGBOX -> "STRONGBOX"
            KeyProperties.SECURITY_LEVEL_UNKNOWN_SECURE -> "UNKNOWN_SECURE"
            else -> "UNKNOWN($level)"
        }
    }
}

/**
 * The one identity of the app, in the Keystore under [alias]: created the first time it is needed
 * (asking for StrongBox, falling back to the TEE when the device has none), loaded afterwards, and
 * deleted only by [ai.koecode.connection.engine.EngineRegistry] when the last host is unpaired. The
 * Keystore never goes into Auto Backup: a new phone pairs again.
 */
class KeystoreIdentityStore(
    /** The device's name for the certificate's CN, read when the key is created. */
    private val deviceName: () -> String,
    private val alias: String = IdentityDefaults.ALIAS,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val clock: () -> Long = System::currentTimeMillis,
    private val mayGenerate: () -> Boolean = { true },
) : ClientIdentityStore {
    private val lock = Any()
    @Volatile private var cached: KeystoreIdentity? = null

    override fun getOrCreate(): ClientIdentity = synchronized(lock) {
        cached ?: (load() ?: generate()).also { cached = it }
    }

    override fun exists(): Boolean = synchronized(lock) { cached != null || keyStore().containsAlias(alias) }

    override fun delete() = synchronized(lock) {
        cached = null
        val keyStore = keyStore()
        if (keyStore.containsAlias(alias)) {
            keyStore.deleteEntry(alias)
            logger.log("identity_deleted", "alias" to alias)
        }
    }

    private fun load(): KeystoreIdentity? {
        val entry = keyStore().getEntry(alias, null) as? KeyStore.PrivateKeyEntry ?: return null
        val certificate = entry.certificate as? X509Certificate ?: return null
        return KeystoreIdentity(alias, entry.privateKey, certificate)
    }

    private fun generate(): KeystoreIdentity {
        if (!mayGenerate() || keyStore().containsAlias(alias)) throw java.io.IOException("Client identity unavailable")
        val strongBox = try {
            generateKey(strongBox = true)
            true
        } catch (e: StrongBoxUnavailableException) {
            generateKey(strongBox = false)
            false
        } catch (e: ProviderException) {
            // Some devices report a StrongBox they cannot use with a generic provider error.
            logger.log("identity_strongbox_failed", "error" to e.message)
            generateKey(strongBox = false)
            false
        }
        val identity = load() ?: error("The Keystore did not keep the key $alias")
        logger.log(
            "identity_created",
            "alias" to alias,
            "storage" to identity.keyStorage,
            "strongbox_requested" to true,
            "strongbox" to strongBox,
            "subject" to identity.certificate.subjectX500Principal.name,
            "spki_sha256" to Spki.sha256Hex(identity.certificate),
        )
        return identity
    }

    private fun generateKey(strongBox: Boolean) {
        val now = clock()
        val spec = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256, KeyProperties.DIGEST_NONE)
            .setUserAuthenticationRequired(false)
            .setCertificateSubject(IdentitySubject.of(deviceName()))
            .setCertificateSerialNumber(BigInteger(64, SecureRandom()).add(BigInteger.ONE))
            .setCertificateNotBefore(Date(now))
            .setCertificateNotAfter(Date(now + TimeUnit.DAYS.toMillis(IdentityDefaults.VALIDITY_DAYS)))
            .setIsStrongBoxBacked(strongBox)
            .build()
        KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, KeystoreIdentity.ANDROID_KEYSTORE).apply {
            initialize(spec)
            generateKeyPair()
        }
    }

    private fun keyStore(): KeyStore = KeyStore.getInstance(KeystoreIdentity.ANDROID_KEYSTORE).apply { load(null) }
}
