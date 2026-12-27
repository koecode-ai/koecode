// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import ai.koecode.account.testing.BillingLocal
import ai.koecode.account.testing.MemoryAccountStore
import ai.koecode.account.testing.RecordingAccountLog
import ai.koecode.account.testing.SoftwareInstallationKey
import java.util.concurrent.atomic.AtomicLong
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.ResponseBody.Companion.toResponseBody
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

/**
 * The account against the shared app simulator (`appsim`): signing in to an account that exists,
 * the service's answer on Pro for every subscription state, the sixth installation, signing out, and the service out
 * of reach (contract points 5 to 10).
 */
class AccountBillingLocalTest {
    @Test
    fun aConsumedCodeNeverOffersToReplaceAnInstallation() = runBlocking {
        var attempts = 0
        val old = http.newBuilder().addInterceptor { chain ->
            val request = chain.request()
            val response = when (request.url.encodedPath) {
                "/v1/app/login/start" -> 200 to "{}"
                "/v1/app/login/finish" -> if (++attempts == 1) {
                    409 to """{"error":{"code":"installation_limit","limit":1,"devices":[{"id":"other","platform":"ios"}]}}"""
                } else {
                    400 to """{"error":{"code":"code_wrong_or_expired"}}"""
                }
                else -> error("unexpected account call")
            }
            okhttp3.Response.Builder().request(request).protocol(okhttp3.Protocol.HTTP_1_1)
                .code(response.first).message("fixture").body(response.second.toResponseBody()).build()
        }.build()
        val key = SoftwareInstallationKey()
        val account = Account(config(), MemoryAccountStore(), { key }, old, AccountDeviceInfo("android", null) { "es" }, scope)
        account.load()
        account.startSignIn("ana@example.com")
        account.finishSignIn("123456")
        assertEquals(2, attempts)
        assertEquals(AccountFailure.InstallationLimit, account.view.value.failure)
        assertTrue(account.view.value.replacementOptions.isEmpty())
        assertEquals(ProState.SignedOut, account.view.value.state)
    }

    private lateinit var billing: BillingLocal
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val http = OkHttpClient()

    /** The device's clock: the real one, moved by the tests. */
    private val offset = AtomicLong()
    private val now = { System.currentTimeMillis() / 1000 + offset.get() }
    private val log = RecordingAccountLog()

    @BeforeTest
    fun startService() {
        billing = BillingLocal()
    }

    @AfterTest
    fun stop() {
        scope.cancel()
        if (::billing.isInitialized) billing.close()
    }

    private fun config() = assertNotNull(AccountConfig.local(billing.service.baseUrl, billing.service.audience, billing.keys, debugBuild = true))

    private fun installation(key: InstallationKey = SoftwareInstallationKey(), store: MemoryAccountStore = MemoryAccountStore()) =
        Account(config(), store, { key }, http, AccountDeviceInfo("android", "Pixel", { "es" }), scope, Dispatchers.IO, now, log)
            .also { it.load(); keys[it] = key }

    /** Signs [account] in to [email] with the mailed code; the code, to tell the next one apart. */
    private suspend fun signIn(account: Account, email: String, previous: String? = null): String {
        account.startSignIn(email)
        val address = email.trim()
        assertEquals(SignInStep.Code(address), account.view.value.step)
        val code = assertNotNull(billing.code(address, previous), "a code to $address")
        account.finishSignIn(code)
        return code
    }

    @Test
    fun signingInToAnAccountWithProUnlocksIt() = runBlocking {
        billing.checkout("ana@example.com")
        val account = installation()
        val code = signIn(account, "  ana@example.com ")
        val view = account.view.value
        assertEquals(ProState.Pro, view.state)
        assertEquals("ana@example.com", view.email)
        assertTrue(view.hasPush)
        assertNotNull(view.renewsAt ?: view.endsAt)
        assertNotNull(account.pushProof.value)
        assertNull(view.failure)
        // Nothing of the address, the code or the proof reaches the log.
        val logged = log.lines.joinToString("\n")
        assertFalse("ana@example.com" in logged || code in logged || account.pushProof.value!! in logged, logged)
    }

    @Test
    fun aWrongCodeIsTheSingleErrorAndANewCodeCanBeAsked() = runBlocking {
        billing.checkout("bo@example.com")
        val account = installation()
        account.startSignIn("bo@example.com")
        val first = assertNotNull(billing.code("bo@example.com"))
        account.finishSignIn(if (first == "000000") "111111" else "000000")
        assertEquals(AccountFailure.WrongCode, account.view.value.failure)
        assertEquals(ProState.SignedOut, account.view.value.state)
        account.askCodeAgain()
        account.finishSignIn(assertNotNull(billing.code("bo@example.com", first)))
        assertEquals(ProState.Pro, account.view.value.state)
    }

    @Test
    fun anUnknownAddressShowsTheCodeStepAndRejectsAWrongCode() = runBlocking {
        val account = installation()
        account.startSignIn("nobody@example.com")
        // The same answer as for any address: the code step.
        assertEquals(SignInStep.Code("nobody@example.com"), account.view.value.step)
        assertNull(account.view.value.failure)
        account.finishSignIn("123456")
        assertEquals(AccountFailure.WrongCode, account.view.value.failure)
        assertEquals(ProState.SignedOut, account.view.value.state)
    }

    @Test
    fun everyStateShowsTheServicesAnswer() = runBlocking {
        val accountId = billing.checkout("cy@example.com")
        val account = installation()
        signIn(account, "cy@example.com")
        assertEquals(ProState.Pro, account.view.value.state)
        for (status in listOf("active", "trialing", "canceled")) {
            billing.setSubscription(accountId, status)
            account.refresh()
            val answer = accountAnswer(account)
            assertEquals(if (answer.pro) ProState.Pro else ProState.NoPro, account.view.value.state, status)
            assertEquals(answer.pro, answer.proof != null, status)
        }
        // An account that never had a subscription: a computer's sign-in opens one; the phone then enters it.
        openAccountFromAComputer("dot@example.com")
        val phone = installation()
        signIn(phone, "dot@example.com", billing.code("dot@example.com"))
        assertEquals(ProState.NoPro, phone.view.value.state)
        assertFalse(accountAnswer(phone).pro)
    }

    @Test
    fun theSixthInstallationCanReplaceOneWithTheSameCode() = runBlocking {
        billing.checkout("dee@example.com")
        var code: String? = null
        repeat(5) {
            val account = installation()
            code = signIn(account, "dee@example.com", code)
            assertEquals(ProState.Pro, account.view.value.state)
        }
        val sixth = installation()
        val last = signIn(sixth, "dee@example.com", code)
        assertEquals(AccountFailure.InstallationLimit, sixth.view.value.failure)
        assertEquals(ProState.SignedOut, sixth.view.value.state)
        val devices = sixth.view.value.replacementOptions
        assertEquals(5, devices.size)
        sixth.finishSignIn(last, devices.first().id)
        assertEquals(ProState.Pro, sixth.view.value.state)
        assertEquals(5, sixth.view.value.devices.size)
        assertEquals(false, sixth.view.value.devices.any { it.id == devices.first().id })
        sixth.removeDevice(devices.last().id)
        assertEquals(4, sixth.view.value.devices.size)
    }

    @Test
    fun signingOutForgetsTheAccountAndEverywhereEndsTheOthers() = runBlocking {
        billing.checkout("eve@example.com")
        val store = MemoryAccountStore()
        val one = installation(store = store)
        val first = signIn(one, "eve@example.com")
        val two = installation()
        signIn(two, "eve@example.com", first)
        assertNotNull(store.bytes)

        one.signOut()
        assertEquals(ProState.SignedOut, one.view.value.state)
        assertNull(one.view.value.email)
        assertNull(store.bytes, "nothing of the account is kept")
        assertNull(one.pushProof.value)

        val three = installation()
        signIn(three, "eve@example.com", billing.code("eve@example.com"))
        three.signOutEverywhere()
        assertEquals(ProState.SignedOut, three.view.value.state)
        // The other installation learns it at its next call.
        two.refresh()
        assertEquals(ProState.SignedOut, two.view.value.state)
    }

    @Test
    fun theServiceOutOfReachKeepsProUntilTheProofExpires() = runBlocking {
        billing.checkout("fay@example.com")
        val store = MemoryAccountStore()
        val key = SoftwareInstallationKey()
        signIn(installation(key, store), "fay@example.com")
        billing.close()

        // Started again with the service gone: the stored proof keeps Pro.
        val again = installation(key, store)
        assertEquals(ProState.Pro, again.view.value.state)
        again.refresh()
        assertEquals(ProState.Pro, again.view.value.state)

        // Past its expiry (72 hours at most) the state is unreachable, never «no Pro».
        offset.set(73 * 3600L)
        again.refresh()
        assertEquals(ProState.Unreachable, again.view.value.state)
        assertFalse(again.view.value.hasPush)
    }

    @Test
    fun whenTheProofStopsCountingTheAccountAsksAgainAndLocks() = runBlocking {
        billing.checkout("hal@example.com")
        val account = installation()
        signIn(account, "hal@example.com")
        val payload = kotlinx.serialization.json.Json.parseToJsonElement(assertNotNull(account.pushProof.value)).jsonObject.getValue("payload").jsonPrimitive.content
        val exp = kotlinx.serialization.json.Json.parseToJsonElement(String(java.util.Base64.getDecoder().decode(payload))).jsonObject.getValue("exp").jsonPrimitive.content.toLong()
        billing.close()
        // Two seconds before the proof stops counting, with the service gone: Pro until then, then unreachable.
        offset.set(exp + ProProof.SKEW - 2 - System.currentTimeMillis() / 1000)
        account.start()
        val deadline = System.currentTimeMillis() + 10_000
        while (account.view.value.state == ProState.Pro && System.currentTimeMillis() < deadline) kotlinx.coroutines.delay(50)
        assertEquals(ProState.Unreachable, account.view.value.state)
    }

    @Test
    fun aClockAheadOfTheServiceSaysTheDateIsWrong() = runBlocking {
        billing.checkout("gil@example.com")
        offset.set(80 * 3600L)
        val account = installation()
        signIn(account, "gil@example.com")
        assertEquals(ProState.ClockWrong, account.view.value.state)
    }

    /** The account answer as the service gives it to [account]'s installation now. */
    private suspend fun accountAnswer(account: Account): AccountAnswer =
        AccountClient(config(), keyOf(account), http, Dispatchers.IO, now).account()

    private val keys = HashMap<Account, InstallationKey>()

    private fun keyOf(account: Account): InstallationKey = keys.getValue(account)

    /** A Linux app's sign-in, which opens the account of an address that has none (the phone never does). */
    private fun openAccountFromAComputer(email: String) {
        val key = SoftwareInstallationKey()
        fun post(path: String, body: String): JsonObject {
            val bytes = body.toByteArray()
            val request = Request.Builder().url(billing.service.baseUrl.newBuilder().encodedPath(path).build())
                .post(bytes.toRequestBody("application/json".toMediaType()))
                .apply { SignedRequest.headers(key, billing.service.audience, "POST", path, bytes, now()).forEach { (k, v) -> header(k, v) } }
                .build()
            return http.newCall(request).execute().use { kotlinx.serialization.json.Json.parseToJsonElement(it.body.string()).jsonObject }
        }
        post("/v1/app/login/start", """{"email":"$email","platform":"linux"}""")
        val code = assertNotNull(billing.code(email))
        val answer = post("/v1/app/login/finish", """{"code":"$code","email":"$email"}""")
        assertEquals(email, answer["account"]?.jsonObject?.get("email")?.jsonPrimitive?.content, answer.toString())
    }
}
