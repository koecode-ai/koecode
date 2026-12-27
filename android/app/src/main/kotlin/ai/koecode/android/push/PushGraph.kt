// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.account.RelayPermits
import ai.koecode.android.account.AccountGraph
import ai.koecode.android.notifications.EngineAlerts
import ai.koecode.android.notifications.NotificationPermission
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.log
import android.content.Context
import java.io.File
import java.io.IOException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Push through FCM: this install's keys, the FCM token, and what a data message becomes. Nothing here
 * starts Firebase; [tokens] does, and only in a build with a Firebase app on a phone with Google Play services.
 */
class PushGraph(
    private val context: Context,
    private val registry: EngineRegistry,
    /** The one piece that shows and withdraws the engines' alerts, the same the connection feeds. */
    private val alerts: EngineAlerts,
    permission: NotificationPermission,
    /** The connections open now to engines that push through the relay (`push_relay`). */
    offering: Flow<Set<EngineConnectionRef>>,
    /** The account, whose proof for push gets the relay's permits. */
    account: AccountGraph,
    calls: PushChannelCalls,
    /** [PushRegistrar]'s: opens an engine's connection closed with the app, while the block runs. */
    wake: suspend (engineId: String, block: suspend () -> Unit) -> Unit,
    scope: CoroutineScope,
    io: CoroutineDispatcher,
    private val logger: ConnectionLogger,
) {
    val tokens: PushTokens = FirebasePushTokens(context, FirebaseConfig.ofBuild())

    /** The engines' auth secrets: a file, apart from the Keystore, so unpairing forgets one whatever the Keystore does. */
    private val secrets = PushAuthSecrets(File(File(context.noBackupFilesDir, FOLDER), AUTHS_FILE), logger)

    /** The Keystore key pair with [secrets], made on first use. Blocking: off the main thread. */
    val keys: PushKeys by lazy { KeystorePushKeys.load(secrets) }

    // Kept for [registrar], which may not have started yet in a process FCM starts to hand a token over.
    private val _newTokens = MutableSharedFlow<String>(replay = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    /** The tokens FCM hands over after the first. */
    val newTokens: SharedFlow<String> = _newTokens.asSharedFlow()

    private val inbox: PushInbox = PushInbox(
        keys = { keys },
        paired = { registry.engines.value.mapTo(HashSet()) { it.id } },
        logger = logger,
    )

    /** The relay's permits for the engines shown, asked with the account's proof. */
    private val relayPermits = RelayPermits(register = { ask -> account.account.registerPush(ask.relay, ask.proof, ask.token, ask.engines) })

    private val registrar = PushRegistrar(
        tokens = tokens,
        keys = { withContext(io) { keys } },
        calls = calls,
        offering = offering,
        paired = { registry.engines.value.mapTo(HashSet()) { it.id } },
        newTokens = newTokens,
        wake = wake,
        notificationsAllowed = permission::refresh,
        permissionChanges = permission.allowed,
        // One request for every engine shown (their SPKI fingerprints), mapped back to the engines asked for.
        permits = { token, engineIds ->
            val shown = registry.shown.value
            val byPin = relayPermits.permits(account.relay, account.account.pushProof.value, token, shown.mapTo(HashSet()) { it.spkiPin })
            shown.filter { it.id in engineIds }.mapNotNull { engine -> byPin[engine.spkiPin]?.let { engine.id to it } }.toMap()
        },
        proofs = account.account.pushProof,
        scope = scope,
        logger = logger,
    )

    init {
        // Asking whether the phone has Google Play services reads the package manager: off the main thread.
        scope.launch(io) { registrar.start() }
        // Only paired engines keep a secret, so an unpaired one can no longer write to this phone: the registry is the
        // source, also for an engine unpaired while the app was not running.
        scope.launch(io) {
            registry.engines.collect { engines ->
                try {
                    secrets.retain(engines.mapTo(HashSet()) { it.id })
                } catch (e: IOException) {
                    logger.log("push_auth_forget_failed", "error" to e.message)
                }
            }
        }
    }

    /** A data message from FCM ([KoePushService]), on FCM's worker thread. */
    fun receive(data: Map<String, String>) {
        when (val outcome = inbox.receive(data)) {
            is PushOutcome.Upsert -> alerts.upsert(outcome.engineId, outcome.alert, viaPush = true)
            is PushOutcome.Resolved -> alerts.remove(outcome.engineId, outcome.alertId)
            is PushOutcome.Drop -> logger.log("push_dropped", "reason" to outcome.reason)
        }
    }

    fun newToken(token: String) {
        _newTokens.tryEmit(token)
    }

    private companion object {
        const val FOLDER = "push"
        const val AUTHS_FILE = "auths.json"
    }
}
