// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import ai.koecode.account.testing.BillingLocal
import ai.koecode.account.testing.MemoryAccountStore
import ai.koecode.account.testing.SoftwareInstallationKey
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient

/** The signed account proof buys one permit per engine. */
class PushRelayLocalTest {
    private lateinit var billing: BillingLocal
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val engines = setOf("0a".repeat(32), "0b".repeat(32))

    @BeforeTest
    fun start() {
        billing = BillingLocal()
    }

    @AfterTest
    fun stop() {
        scope.cancel()
        if (::billing.isInitialized) billing.close()
    }

    @Test
    fun proGetsAPermitPerEngineAndLosingProAsksNothing() = runBlocking {
        val accountId = billing.checkout("ana@example.com")
        val config = assertNotNull(AccountConfig.local(billing.service.baseUrl, billing.service.audience, billing.keys, debugBuild = true))
        val services = assertNotNull(ProServices.parse(proCases("services.json").readText()))
        val relay = assertNotNull(RelayConfig.local(services, billing.service.baseUrl, billing.service.pushAudience, debugBuild = true))
        val key = SoftwareInstallationKey()
        val account = Account(config, MemoryAccountStore(), { key }, OkHttpClient(), AccountDeviceInfo("android", "Pixel", { "en" }), scope, Dispatchers.IO)
        account.load()
        account.startSignIn("ana@example.com")
        account.finishSignIn(assertNotNull(billing.code("ana@example.com")))
        assertEquals(ProState.Pro, account.view.value.state)

        val permits = RelayPermits(register = { account.registerPush(it.relay, it.proof, it.token, it.engines) })
        val got = permits.permits(relay, account.pushProof.value, "fcm-token:1", engines)
        assertEquals(engines, got.keys)
        got.values.forEach { assertTrue(it.startsWith("{"), "a permit is the relay's JSON envelope") }
        assertEquals(1, billing.registrations())

        permits.permits(relay, account.pushProof.value, "fcm-token:1", engines)
        assertEquals(1, billing.registrations(), "the permits in hand serve")

        billing.setSubscription(accountId, "canceled")
        account.refresh()
        assertEquals(ProState.NoPro, account.view.value.state)
        assertNull(account.pushProof.value)
        assertEquals(emptyMap(), permits.permits(relay, account.pushProof.value, "fcm-token:1", engines))
        assertEquals(1, billing.registrations(), "without Pro the relay is not asked")
    }
}
