// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.log
import ai.koecode.state.ActionResult
import java.io.IOException
import java.security.GeneralSecurityException
import java.security.ProviderException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull

/** One connection to an engine: its [session] is new each time the engine connects, so a reconnection is never missed. */
data class EngineConnectionRef(val engineId: String, val session: ProtocolSession)

/** `device.register_push` / `device.unregister_push` with `fcm` on one engine. */
interface PushChannelCalls {
    /**
     * [p256dh] and [auth]: the install's public key and the auth secret of that engine alone, base64url. [permit]: the
     * relay's permit for this phone and that engine (`relay_permit`), or null without Pro, which drops the last one.
     */
    suspend fun register(engineId: String, token: String, p256dh: String, auth: String, permit: String?): ActionResult<Unit>

    suspend fun unregister(engineId: String): ActionResult<Unit>
}

/**
 * Keeps each engine's FCM channel as this phone is now: every time an engine that
 * pushes through the relay connects ([offering] gains it), and for every one connected when FCM hands a new token,
 * it registers the token, the install's public key and that engine's own auth secret; with notifications not allowed
 * it unregisters instead, and each change of that permission ([permissionChanges]) sets again the engines connected.
 * Which alerts the engine sends is its own setting (`alert.settings`). Nothing without FCM on this phone. One sync runs
 * at a time, so a slow registration never lands after a newer token's. A call that fails is sent again on the engine's
 * next connection, never on a timer. A new token also goes to the engines whose connection is closed with the app
 * ([wake]): with the old one they could no longer reach this phone.
 */
class PushRegistrar(
    private val tokens: PushTokens,
    private val keys: suspend () -> PushKeys,
    private val calls: PushChannelCalls,
    /** The connections open now to engines that announce push through the relay. */
    private val offering: Flow<Set<EngineConnectionRef>>,
    /** The paired engines now: no secret is made for one unpaired on the way. */
    private val paired: () -> Set<String>,
    /** The tokens FCM hands over (`onNewToken`). */
    private val newTokens: Flow<String>,
    /** Whether Android lets the app post notifications now. */
    private val notificationsAllowed: () -> Boolean,
    /** That answer each time it changes, the current one first. */
    private val permissionChanges: Flow<Boolean> = emptyFlow(),
    /** The relay's permit of each engine for [token] ([ai.koecode.account.RelayPermits]), by engine id; none without Pro. */
    private val permits: suspend (token: String, engineIds: Set<String>) -> Map<String, String> = { _, _ -> emptyMap() },
    /** Each change of the account's proof for push: the engines connected register again where their permit changed. */
    private val proofs: Flow<Any?> = emptyFlow(),
    /**
     * Runs the block with the engine's connection open, when it is closed only because the app is not in use; does
     * nothing otherwise.
     */
    private val wake: suspend (engineId: String, block: suspend () -> Unit) -> Unit = { _, _ -> },
    private val scope: CoroutineScope,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) {
    private val mutex = Mutex()
    private var handled: Set<EngineConnectionRef> = emptySet()
    private var started = false

    /** What each engine was last told, on its current connection: a proof or a permission change resends only what differs. */
    private val sent = MutableStateFlow<Map<String, Sent>>(emptyMap())

    /** [token] null: unregistered. */
    private data class Sent(val session: ProtocolSession, val token: String?, val permit: String?)

    /** Starts following [offering] and [newTokens]; a second call does nothing. */
    @Synchronized
    fun start() {
        if (started) return
        started = true
        if (tokens.availability != PushAvailability.Ready) {
            logger.log("push_unavailable", "reason" to tokens.availability.name)
            return
        }
        scope.launch {
            offering.collect { now ->
                mutex.withLock {
                    val arrived = now - handled
                    handled = now
                    sent.update { sent -> sent.filterKeys { id -> now.any { it.engineId == id } } }
                    if (arrived.isNotEmpty()) sync(arrived.mapTo(HashSet()) { it.engineId })
                }
            }
        }
        scope.launch {
            var telling: Job? = null
            newTokens.collect { token ->
                mutex.withLock { sync(handled.mapTo(HashSet()) { it.engineId }) }
                telling?.cancel()
                telling = scope.launch { tellAsleep(token) }
            }
        }
        scope.launch { proofs.drop(1).collect { mutex.withLock { sync(handled.mapTo(HashSet()) { it.engineId }, onlyChanged = true) } } }
        scope.launch { permissionChanges.collect { mutex.withLock { sync(handled.mapTo(HashSet()) { it.engineId }, onlyChanged = true) } } }
    }

    /** Opens the engines closed with the app until each registers [token], as on any connection, or [WAKE_MS] pass. */
    private suspend fun tellAsleep(token: String) {
        if (!notificationsAllowed()) return
        coroutineScope {
            for (engine in paired()) launch {
                withTimeoutOrNull(WAKE_MS) { wake(engine) { sent.first { it[engine]?.token == token } } }
            }
        }
    }

    /** Called with [mutex] held. An engine whose channel was not set is tried again on its next connection. */
    private suspend fun sync(offered: Set<String>, onlyChanged: Boolean = false) {
        // No engine to tell: neither FCM nor the Keystore is asked for anything.
        val engines = offered intersect paired()
        if (engines.isEmpty()) return
        if (!notificationsAllowed()) {
            for (engine in engines) {
                val want = Sent(sessionOf(engine) ?: continue, token = null, permit = null)
                if (!onlyChanged || sent.value[engine] != want) set(engine, "unregister", want, calls.unregister(engine))
            }
            return
        }
        val token = try {
            tokens.token()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // FCM could not give one now (no network to Google, for instance): the next connection asks again.
            logger.log("push_token_failed", "error" to e.javaClass.simpleName)
            return
        } ?: return
        val keys = try {
            keys()
        } catch (e: GeneralSecurityException) {
            logger.log("push_keys_unavailable", "error" to e.javaClass.simpleName)
            return
        } catch (e: ProviderException) {
            logger.log("push_keys_unavailable", "error" to e.javaClass.simpleName)
            return
        }
        val relayPermits = permits(token, engines)
        for (engine in engines) {
            val session = sessionOf(engine) ?: continue
            val want = Sent(session, token, relayPermits[engine])
            if (onlyChanged && sent.value[engine] == want) continue
            val auth = try {
                PushKeys.base64Url(keys.authFor(engine))
            } catch (e: IOException) {
                // Not saved, so not sent: an engine never holds a secret this phone would lose.
                logger.log("push_auth_save_failed", "engine_id" to engine, "error" to e.message)
                continue
            }
            set(engine, "register", want, calls.register(engine, token, keys.p256dh, auth, want.permit))
        }
    }

    private fun sessionOf(engine: String): ProtocolSession? = handled.firstOrNull { it.engineId == engine }?.session

    /** [engine] was told [want] by [call]: remembered only if it took it. */
    private fun set(engine: String, call: String, want: Sent, result: ActionResult<Unit>) {
        sent.update { if (result is ActionResult.Done) it + (engine to want) else it - engine }
        report(engine, call, result, want.permit != null)
    }

    private fun report(engine: String, call: String, result: ActionResult<Unit>, permit: Boolean) {
        val outcome = when (result) {
            is ActionResult.Done -> "done"
            ActionResult.Unavailable -> "unavailable"
            ActionResult.NotConnected -> "not_connected"
            is ActionResult.Failed -> "failed"
        }
        logger.log("push_channel", "engine_id" to engine, "call" to call, "result" to outcome, "permit" to permit)
    }

    companion object {
        /** How long an engine closed with the app is held open for a new token, as for an answer from a notification. */
        const val WAKE_MS = 20_000L
    }
}
