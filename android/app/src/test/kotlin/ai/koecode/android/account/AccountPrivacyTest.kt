// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.account

import ai.koecode.account.Account
import ai.koecode.account.AccountConfig
import ai.koecode.account.AccountDeviceInfo
import ai.koecode.account.ProState
import ai.koecode.account.testing.BillingLocal
import ai.koecode.account.testing.SoftwareInstallationKey
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.SecretCipher
import java.nio.file.Files
import java.security.GeneralSecurityException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Test

/**
 * The address, the code and the proof never reach the app's log or a file in clear: a sign-in against appsim through the app's store and logger, then a search of both.
 */
class AccountPrivacyTest {
    private lateinit var billing: BillingLocal
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val folder = Files.createTempDirectory("account").toFile()
    private val logged = java.util.Collections.synchronizedList(mutableListOf<String>())
    private val logger = ConnectionLogger { event, fields -> logged += "$event $fields" }

    /** A cipher that changes every byte, as the Keystore's does: what reaches the disk is never the plain record. */
    private val cipher = object : SecretCipher {
        override fun seal(plain: ByteArray) = byteArrayOf(1) + plain.map { (it.toInt() xor 0x5a).toByte() }
        override fun open(sealed: ByteArray): ByteArray {
            if (sealed.firstOrNull() != 1.toByte()) throw GeneralSecurityException("not sealed")
            return sealed.drop(1).map { (it.toInt() xor 0x5a).toByte() }.toByteArray()
        }
    }

    @Before
    fun start() {
        billing = BillingLocal()
    }

    @After
    fun stop() {
        scope.cancel()
        if (::billing.isInitialized) billing.close()
        folder.deleteRecursively()
    }

    @Test
    fun aSignInLeavesNoAddressCodeOrProofInTheLogOrOnDisk() = runBlocking {
        billing.checkout("ana@example.com")
        val config = requireNotNull(AccountConfig.local(billing.service.baseUrl, billing.service.audience, billing.keys, debugBuild = true))
        val store = SealedAccountStore(java.io.File(folder, SealedAccountStore.FILE_NAME), cipher, logger)
        val key = SoftwareInstallationKey()
        val account = Account(config, store, { key }, OkHttpClient(), AccountDeviceInfo(AccountGraph.PLATFORM, "Pixel", { "en" }), scope, Dispatchers.IO, log = AccountGraph.accountLog(logger))
        account.load()
        account.startSignIn("ana@example.com")
        val code = requireNotNull(billing.code("ana@example.com"))
        account.finishSignIn(code)
        assertEquals(ProState.Pro, account.view.value.state)
        val proof = requireNotNull(account.pushProof.value)

        val secrets = listOf("ana@example.com", code, proof, key.fingerprint)
        val log = logged.joinToString("\n")
        secrets.forEach { assertFalse("the log holds a secret: $log", it in log) }
        val files = folder.walk().filter { it.isFile }.toList()
        assertFalse("the record was kept", files.isEmpty())
        files.forEach { file -> secrets.forEach { assertFalse("${file.name} holds a secret in clear", it in file.readText(Charsets.ISO_8859_1)) } }

        // Read back through the same store, it is the same account.
        val again = Account(config, store, { key }, OkHttpClient(), AccountDeviceInfo(AccountGraph.PLATFORM, null, { null }), scope, Dispatchers.IO)
        again.load()
        assertEquals("ana@example.com", again.view.value.email)
        assertEquals(ProState.Pro, again.view.value.state)
    }
}
