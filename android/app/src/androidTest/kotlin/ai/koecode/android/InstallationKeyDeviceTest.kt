// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.account.SignedRequest
import ai.koecode.android.account.KeystoreInstallationKey
import ai.koecode.android.connection.KeystoreIdentity
import ai.koecode.connection.identity.IdentityDefaults
import android.security.keystore.KeyInfo
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.security.KeyFactory
import java.security.KeyStore
import java.security.PrivateKey
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The installation key: in the Keystore, not exportable, the same on every load,
 * apart from the identity the engines know, and its signatures verify with the public key it sends.
 */
@RunWith(AndroidJUnit4::class)
class InstallationKeyDeviceTest {
    private val alias = "koecode-installation-test"

    @Test
    fun theKeyIsTheKeystoresStableAndSigns() {
        val store = KeyStore.getInstance(KeystoreIdentity.ANDROID_KEYSTORE).apply { load(null) }
        store.deleteEntry(alias)
        try {
            val key = requireNotNull(KeystoreInstallationKey.load(alias))
            assertEquals(key.fingerprint, KeystoreInstallationKey.load(alias)!!.fingerprint)
            assertNotEquals(IdentityDefaults.ALIAS, KeystoreInstallationKey.ALIAS)

            val private = store.getKey(alias, null) as PrivateKey
            val info = KeyFactory.getInstance(private.algorithm, KeystoreIdentity.ANDROID_KEYSTORE).getKeySpec(private, KeyInfo::class.java)
            assertTrue("inside secure hardware or the Keystore", info.securityLevel != android.security.keystore.KeyProperties.SECURITY_LEVEL_UNKNOWN)
            assertEquals(null, private.encoded)

            val message = SignedRequest.stringToSign("billing.test", "POST", "/v1/app/account", ByteArray(0), 1_795_000_000, "n", key.fingerprint)
            val public = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(key.spki))
            val verified = Signature.getInstance("SHA256withECDSA").run {
                initVerify(public)
                update(message)
                verify(key.sign(message))
            }
            assertTrue(verified)
        } finally {
            store.deleteEntry(alias)
        }
    }
}
