// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.OkHttpClient

/** Where the account answer is kept: only sealed by a key of the platform's secure storage (the app's Keystore). */
interface AccountStore {
    fun read(): ByteArray?

    /** False when it could not be kept. */
    fun write(bytes: ByteArray): Boolean

    fun delete()
}

/** What the account logs: events and state names only, never the address, a code, the key or a proof. */
fun interface AccountLog {
    fun log(event: String, fields: Map<String, Any?>)

    companion object {
        val NONE = AccountLog { _, _ -> }
    }
}

/** This installation as it signs in: its platform (`android`), a label for the account's list, and the language for the e-mail. */
data class AccountDeviceInfo(val platform: String, val label: String?, val locale: () -> String?)

/** The account as the screens show it. Every Pro lock reads only [state] `== Pro`. */
data class AccountView(
    val state: ProState = ProState.SignedOut,
    val email: String? = null,
    val renewsAt: Long? = null,
    val endsAt: Long? = null,
    val subscription: String? = null,
    val trialEndsAt: Long? = null,
    val endedAt: Long? = null,
    val devices: List<AccountDevice> = emptyList(),
    val replacementOptions: List<AccountDevice> = emptyList(),
    /** The stored proof is valid for push alerts ([ProProof.PUSH]); a plan may grant it apart from several engines. */
    val hasPush: Boolean = false,
    val step: SignInStep = SignInStep.Address,
    val failure: AccountFailure? = null,
    val busy: Boolean = false,
    /** Whether the stored record was read ([Account.load]): before, [state] is the default, not the account's. */
    val loaded: Boolean = false,
)

sealed interface SignInStep {
    data object Address : SignInStep

    /** A code was asked for this address. */
    data class Code(val email: String) : SignInStep
}

enum class AccountFailure {
    WrongCode,
    Unreachable,
    ClockWrong,
    RateLimited,

    /** The account has no free slot. Only a reusable code supplies replacement options. */
    InstallationLimit,
    Other,
}

/**
 * The app's KoeCode account: sign-in to an account that exists by address and code, the
 * Pro state and signing out. The one holder of the account in the app.
 *
 * It asks the service at [start], on [foreground], every 12 hours while the app runs, after signing in and when the
 * stored proof stops counting. Nothing waits for it: the free engine connects at once. With the service unreachable a
 * valid stored proof keeps Pro until it expires; then the state is `Unreachable`, never `NoPro`.
 */
class Account(
    private val config: AccountConfig,
    private val store: AccountStore,
    /** The installation key, loaded or made on first use; null when the device cannot keep one. Called off the main thread. */
    private val key: () -> InstallationKey?,
    private val http: OkHttpClient,
    private val device: AccountDeviceInfo,
    private val scope: CoroutineScope,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    /** The device's clock, Unix seconds. */
    private val now: () -> Long = { System.currentTimeMillis() / 1000 },
    private val log: AccountLog = AccountLog.NONE,
) {
    private val lock = Mutex()
    private val _view = MutableStateFlow(AccountView())
    private var answer: AccountAnswer? = null
    private var reached = false

    private var client: AccountClient? = null
    private var refreshing: Job? = null

    /** When the stored proof stops counting (its `exp`, Unix seconds); null without a valid one. */
    private val expiresAt = MutableStateFlow<Long?>(null)

    val view: StateFlow<AccountView> = _view.asStateFlow()

    private val _pushProof = MutableStateFlow<String?>(null)

    /**
     * The proof the push relay takes, only while it is valid for push: null otherwise, and then no permit is asked.
     * It changes with each answer that renews the proof, which is when the registrar may renew its permits.
     */
    val pushProof: StateFlow<String?> = _pushProof.asStateFlow()

    /** Reads what is stored and decides the state; the first thing the app does with the account, off the main thread. */
    fun load() {
        store.read()?.let { bytes -> Json.parseObject(String(bytes, Charsets.UTF_8)) }?.takeIf { it.long("version") == 1L }?.let { stored ->
            answer = (stored["answer"] as? JsonObject)?.let(AccountAnswer::parse)
            reached = stored.boolean("reached") == true
        }
        recompute()
        _view.update { it.copy(loaded = true) }
    }

    /**
     * Asks the service now, every 12 hours while the app runs, and when the stored proof stops counting: with an answer
     * the state follows it, and without one the rule says `Unreachable`, never Pro kept past the proof. Called once at
     * launch; a second call does nothing.
     */
    fun start() {
        if (refreshing != null) return
        refreshing = scope.launch {
            while (true) {
                refresh()
                delay(REFRESH_INTERVAL_MS)
            }
        }
        scope.launch {
            expiresAt.collectLatest { exp ->
                if (exp == null) return@collectLatest
                delay((exp + ProProof.SKEW - now()).coerceAtLeast(0) * 1000)
                refresh()
            }
        }
    }

    /** The app came to the foreground. */
    fun foreground() {
        scope.launch { refresh() }
    }

    // Sign-in

    suspend fun startSignIn(email: String) {
        val address = trimmedAddress(email)
        if (!looksLikeAnAddress(address)) return _view.update { it.copy(failure = AccountFailure.Other) }
        run { client ->
            client.startSignIn(address, device.platform, device.label, device.locale())
            _view.update { it.copy(step = SignInStep.Code(address)) }
        }
    }

    /** Finishes the sign-in with the code mailed to the address of the step. */
    suspend fun finishSignIn(code: String, replacement: String? = null) {
        if (_view.value.step !is SignInStep.Code) return
        run { client ->
            val digits = normalizedCode(code)
            val answer = try {
                client.finishSignIn(digits, replacement)
            } catch (limit: ServiceError.InstallationLimit) {
                // The old service consumes the code on the first refusal. Only offer replacement
                // when the same attempt is still live. Neither call evicts a device.
                if (replacement != null) throw limit
                try {
                    client.finishSignIn(digits)
                } catch (_: ServiceError.WrongCode) {
                    throw limit.copy(devices = emptyList())
                }
            }
            reached = true
            save(answer)
            _view.update { it.copy(step = SignInStep.Address) }
        }
    }

    /** A new code to the same address, after a wrong code or a refusal. */
    suspend fun askCodeAgain() {
        val step = _view.value.step as? SignInStep.Code ?: return
        startSignIn(step.email)
    }

    /** Back to the address, to use another one. */
    fun restartSignIn() {
        _view.update { it.copy(step = SignInStep.Address, failure = null, replacementOptions = emptyList()) }
    }

    // The account

    /** Asks the service for the account when signed in; a failure leaves the state as the rule says. */
    suspend fun refresh() {
        lock.withLock {
            if (answer == null) return
            val client = client() ?: return
            try {
                val fresh = client.account()
                reached = true
                save(fresh)
            } catch (e: CancellationException) {
                throw e
            } catch (_: ServiceError.NotSignedIn) {
                clearLocally()
            } catch (e: ServiceError) {
                reached = false
                persist()
                recompute()
                log.log("account_unreached", mapOf("error" to e.javaClass.simpleName))
            }
        }
    }

    /** Signs this installation out. The local state goes even when the service cannot be reached. */
    suspend fun signOut() {
        lock.withLock {
            _view.update { it.copy(busy = true) }
            client()?.let { runCatching { it.signOut() }.exceptionOrNull()?.let { e -> if (e is CancellationException) throw e } }
            clearLocally()
        }
    }

    suspend fun removeDevice(id: String) {
        val current = view.value
        if (current.subscription == null || current.devices.none { !it.isThis && it.id == id }) return
        run { client ->
            client.removeDevice(id)
            answer?.let { save(it.copy(devices = it.devices.filterNot { device -> device.id == id })) }
        }
    }

    /** Signs out every installation and web session of the person. */
    suspend fun signOutEverywhere() {
        run { client ->
            client.signOutEverywhere()
            clearLocally()
        }
    }

    /** Registers this device's FCM destination with the relay, with [proof] (the [pushProof] the registrar asked with). */
    suspend fun registerPush(relay: RelayConfig, proof: String, token: String, engines: List<String>): Map<String, RelayPermit> {
        val client = lock.withLock { client() } ?: throw RelayError.Refused("no_installation_key")
        return client.registerPush(relay, proof, token, engines)
    }

    // State

    private suspend fun run(work: suspend (AccountClient) -> Unit) {
        lock.withLock {
            _view.update { it.copy(busy = true, failure = null, replacementOptions = emptyList()) }
            val failure = try {
                val client = client() ?: throw ServiceError.Refused("no_installation_key")
                work(client)
                null
            } catch (e: CancellationException) {
                throw e
            } catch (e: ServiceError) {
                when (e) {
                    ServiceError.WrongCode -> AccountFailure.WrongCode
                    ServiceError.Unreachable -> AccountFailure.Unreachable
                    ServiceError.ClockSkew -> AccountFailure.ClockWrong
                    is ServiceError.RateLimited -> AccountFailure.RateLimited
                    is ServiceError.InstallationLimit -> {
                        _view.update { it.copy(replacementOptions = e.devices.sortedBy { d -> d.lastActive ?: Long.MAX_VALUE }) }
                        AccountFailure.InstallationLimit
                    }
                    ServiceError.NotSignedIn -> {
                        clearLocally()
                        null
                    }
                    is ServiceError.Refused -> AccountFailure.Other
                }
            }
            failure?.let { log.log("account_failed", mapOf("failure" to it.name)) }
            _view.update { it.copy(busy = false, failure = failure) }
        }
    }

    private fun save(fresh: AccountAnswer) {
        answer = fresh
        recompute()
        persist()
    }

    private fun persist() {
        val held = answer ?: return
        val record = buildJsonObject {
            put("version", 1)
            put("answer", held.toJson())
            put("reached", reached)
        }
        if (!store.write(record.toString().toByteArray(Charsets.UTF_8))) log.log("account_not_kept", emptyMap())
    }

    private fun clearLocally() {
        answer = null
        reached = false
        store.delete()
        _view.update { it.copy(busy = false) }
        recompute()
    }

    /**
     * The state from the stored answer by the shared rule, and the proof for push by the same rule for that feature.
     * While a proof counts, the account asks the service again when it stops counting.
     */
    private fun recompute() {
        val time = now()
        val held = answer
        val fingerprint = if (held?.proof != null) key()?.fingerprint else null
        fun checked(feature: String): ProProof.Checked? = held?.proof?.let { proof ->
            fingerprint?.let { ProProof.check(proof, it, config.keys, config.allowTestKey, time, feature) }
        }
        val engines = checked(ProProof.MULTI_ENGINE)
        val push = checked(ProProof.PUSH)
        val next = ProState.of(ProState.Inputs(held != null, engines?.verdict, reached, held?.serverTime ?: 0, time))
        if (next != _view.value.state) log.log("account_state", mapOf("state" to next.code))
        _view.update {
            it.copy(
                state = next,
                email = held?.email,
                renewsAt = held?.renewsAt,
                endsAt = held?.endsAt,
                subscription = held?.subscription,
                trialEndsAt = held?.trialEndsAt,
                endedAt = held?.endedAt,
                devices = held?.devices.orEmpty(),
                hasPush = push?.verdict == ProProof.Verdict.Valid,
            )
        }
        _pushProof.value = held?.proof?.takeIf { push?.verdict == ProProof.Verdict.Valid }
        expiresAt.value = listOfNotNull(engines, push).filter { it.verdict == ProProof.Verdict.Valid }.mapNotNull { it.expiresAt }.maxOrNull()
    }

    private fun client(): AccountClient? {
        client?.let { return it }
        val made = key()?.let { AccountClient(config, it, http, io, now) }
        if (made == null) log.log("account_no_key", emptyMap())
        client = made
        return made
    }

    companion object {
        const val REFRESH_INTERVAL_MS: Long = 12 * 60 * 60 * 1000L

        /** A sign-in code: exactly this many digits (the contract's `code`). */
        const val CODE_DIGITS: Int = 6

        fun trimmedAddress(text: String): String = text.trim()

        /** A light check before asking for a code: something@something.something, no spaces. */
        fun looksLikeAnAddress(text: String): Boolean {
            val parts = text.split("@")
            if (parts.size != 2 || parts[0].isEmpty() || text.length > 254 || text.any(Char::isWhitespace)) return false
            val domain = parts[1].split(".")
            return domain.size >= 2 && domain.all { it.isNotEmpty() }
        }

        /** The code as typed, without spaces or dashes: its ASCII digits. */
        fun normalizedCode(text: String): String = text.filter { it in '0'..'9' }

        /** Exactly [CODE_DIGITS] digits, once spaces and dashes are gone. */
        fun isCode(text: String): Boolean {
            val digits = text.filter { !it.isWhitespace() && it != '-' }
            return digits.length == CODE_DIGITS && digits.all { it in '0'..'9' }
        }
    }
}

/**
 * The engine lock's one input and the notice of engines out of view (the
 * Mac's `ProEngines.hiddenNotice`, the desktop's `hiddenNotice`). Which engines are hidden is the registry's.
 */
object HiddenEngines {
    /** Whether the account allows several engines at once: only with Pro. */
    fun allowsSeveral(state: ProState): Boolean = state == ProState.Pro

    data class Next(val told: List<String>, val notice: Boolean)

    /**
     * Shown whenever an engine is hidden that is not among [told] (the engines told of while they stayed hidden),
     * whatever hid it: Pro ended, signing out, engines paired before the lock. An engine back in view leaves [told],
     * so hiding it again tells again. `Unreachable` and `ClockWrong` say nothing of the subscription: they hide the
     * engines but change nothing here.
     */
    fun next(told: List<String>, hidden: List<String>, state: ProState): Next {
        if (state == ProState.Unreachable || state == ProState.ClockWrong) return Next(told, notice = false)
        if (told.containsAll(hidden)) return Next(told.filter { it in hidden }, notice = false)
        return Next(hidden, notice = true)
    }
}
