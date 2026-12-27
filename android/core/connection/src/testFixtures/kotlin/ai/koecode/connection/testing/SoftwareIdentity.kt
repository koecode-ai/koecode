// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.testing

import ai.koecode.connection.identity.ClientIdentity
import ai.koecode.connection.identity.ClientIdentityStore
import ai.koecode.connection.identity.IdentityDefaults
import java.security.PrivateKey
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import okhttp3.tls.HeldCertificate

/** Software P-256 identity built with okhttp-tls. Only for the JVM: the key is exportable. */
class SoftwareIdentity private constructor(
    val held: HeldCertificate,
    override val alias: String,
) : ClientIdentity {
    override val privateKey: PrivateKey get() = held.keyPair.private
    override val certificate: X509Certificate get() = held.certificate
    override val keyStorage: String get() = "software"

    companion object {
        fun generate(deviceName: String = "JVM", alias: String = IdentityDefaults.ALIAS): SoftwareIdentity {
            val held = HeldCertificate.Builder()
                .ecdsa256()
                .commonName(IdentityDefaults.commonName(deviceName))
                .duration(IdentityDefaults.VALIDITY_DAYS, TimeUnit.DAYS)
                .build()
            return SoftwareIdentity(held, alias)
        }
    }
}

/** A [ClientIdentityStore] in memory, with [SoftwareIdentity]: counts how many identities it created. */
class InMemoryIdentityStore(private val deviceName: String = "JVM") : ClientIdentityStore {
    private var identity: SoftwareIdentity? = null

    /** How many identities were created (a regenerated identity would show as 2). */
    @get:Synchronized
    var created: Int = 0
        private set

    @Synchronized
    override fun getOrCreate(): ClientIdentity =
        identity ?: SoftwareIdentity.generate(deviceName).also {
            identity = it
            created++
        }

    @Synchronized
    override fun exists(): Boolean = identity != null

    @Synchronized
    override fun delete() {
        identity = null
    }
}
