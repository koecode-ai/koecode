// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.identity

import java.security.PrivateKey
import java.security.cert.X509Certificate

/**
 * The client's TLS identity: a P-256 key and its self-signed certificate, **one for every host**
 * (as `CertificateService` on iOS). An engine knows a device by the exact DER bytes of its
 * certificate, so the identity is never regenerated while any host is paired: it is deleted
 * only when the last one is unpaired.
 *
 * On Android the key lives in the Keystore and never leaves it (`KeystoreIdentity` in `app`):
 * [privateKey] is then only a handle, and Conscrypt signs through the Keystore. The JVM tests use
 * `SoftwareIdentity` (test fixtures of this module).
 */
interface ClientIdentity {
    /** Alias handed to the TLS stack by `IdentityKeyManager`. */
    val alias: String
    val privateKey: PrivateKey
    val certificate: X509Certificate
    val certificateChain: Array<X509Certificate> get() = arrayOf(certificate)

    /** Where the key lives, for the logs: "software", "TEE", "StrongBox"… */
    val keyStorage: String
}

/** Where the identity comes from: created on first use, deleted when the last host is unpaired. */
interface ClientIdentityStore {
    /** The identity, created the first time; the same one afterwards. */
    fun getOrCreate(): ClientIdentity

    /** Whether an identity exists already (without creating one). */
    fun exists(): Boolean

    /** Deletes the identity. Only when no host is paired: the hosts know it by its certificate. */
    fun delete()
}

/** Identity values shared by every implementation, copied from iOS. */
object IdentityDefaults {
    /** The Keystore alias of the client key. */
    const val ALIAS: String = "koecode-client"

    /** iOS uses `KoeCode-<device name>` for the certificate's CN. */
    fun commonName(deviceName: String): String = "KoeCode-$deviceName"

    /** Ten years, as `CertificateService.createSelfSignedCertificate` (365-day years). */
    const val VALIDITY_DAYS: Long = 365L * 10
}
