// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.EngineReach
import ai.koecode.connection.isQuestion
import ai.koecode.connection.log
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Whether the engine refused an answer to a permission or a question because it is no longer open (`conflict`, or
 * `not_found` with its session gone): answered elsewhere, or the agent moved on. There is nothing to tell.
 */
val CallException.saysAlreadyAnswered: Boolean
    get() = this is CallException.Remote && (code == RpcErrorCode.Conflict || code == RpcErrorCode.NotFound)

/** How an answer from a notification ended. */
sealed interface AnswerOutcome {
    /** The engine took it. */
    data class Answered(val answer: AlertAnswer) : AnswerOutcome

    /**
     * It was no longer open: answered elsewhere, or another one came. Seen before sending (a permission no longer
     * pending), or the engine refused it as resolved (`conflict`, `not_found`).
     */
    data object AlreadyAnswered : AnswerOutcome

    /** The engine could not be reached within the limit: nothing was sent. */
    data object NotConnected : AnswerOutcome

    /**
     * Sent, but the engine did not confirm it (no answer in time, or the connection dropped after it left):
     * it may have been taken, so it is not offered again.
     */
    data object Unconfirmed : AnswerOutcome

    /** The engine refused it, or it could not be sent. */
    data class Failed(val message: String?) : AnswerOutcome
}

/**
 * A button pressed on an alert's notification: sends its [AlertAnswer] (`permission.answer`, `question.answer` or
 * `decision.answer`) through the engine's connection, without opening the app. Pure Kotlin.
 *
 * The connection is held open only for the answer ([connection]: `ConnectionLifecycle.withConnection`), so an engine
 * closed in the background, or not yet connected in a process the notification just started, is connected first; the
 * answer waits for it at most [waitMs] (an answer to a session, with its sessions loaded on this connection). In that
 * process [state] is still empty and an engine that needs Pro still hidden: only [reach] says an engine is gone. A
 * permission no longer pending is not answered; a question or an escalation is checked by the engine, which refuses
 * one already resolved. All of it within [limitMs], under the about one minute a receiver may take.
 */
class AlertAnswerer(
    private val state: StateFlow<ClientState>,
    /** Whether the engine can be connected to ([ai.koecode.connection.engine.EngineConnections.reach]). */
    private val reach: (engineId: String) -> Flow<EngineReach>,
    private val connection: suspend (engineId: String, block: suspend () -> AnswerOutcome) -> AnswerOutcome,
    private val send: suspend (engineId: String, AlertAnswer) -> ActionResult<Unit>,
    private val waitMs: Long = WAIT_MS,
    private val limitMs: Long = LIMIT_MS,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) {
    suspend fun answer(action: AlertAction): AnswerOutcome {
        // Whether the answer left: past the limit, the difference between «not sent» and «sent, not confirmed».
        var sending = false
        val outcome = withTimeoutOrNull(limitMs) {
            when (withTimeoutOrNull(waitMs) { reach(action.engineId).first { it != EngineReach.Hidden } }) {
                EngineReach.Shown -> connection(action.engineId) { send(action) { sending = true } }
                EngineReach.Unpaired -> AnswerOutcome.AlreadyAnswered
                else -> AnswerOutcome.NotConnected
            }
        } ?: if (sending) AnswerOutcome.Unconfirmed else AnswerOutcome.NotConnected
        logger.log(
            "alert_action_answered",
            "engine_id" to action.engineId,
            "answer" to action.answer::class.simpleName,
            "outcome" to outcome::class.simpleName,
        )
        return outcome
    }

    /** Waits for the engine, and answers; [sending] runs as the answer leaves. */
    private suspend fun send(action: AlertAction, sending: () -> Unit): AnswerOutcome {
        val engineId = action.engineId
        val toSession = action.answer !is AlertAnswer.Decision
        val ready = withTimeoutOrNull(waitMs) {
            combine(state, reach(engineId), ::Pair).first { (client, reach) ->
                val engine = client.engine(engineId)
                // Unpaired meanwhile: nothing to wait for. Connected, an answer to a session waits for the sessions
                // loaded on this connection: the request may have been answered or replaced meanwhile.
                reach == EngineReach.Unpaired || (engine != null && engine.isConnected && (!toSession || engine.state.sessionsCurrent))
            }
        }
        return when {
            ready == null -> AnswerOutcome.NotConnected
            ready.second == EngineReach.Unpaired -> AnswerOutcome.AlreadyAnswered
            !ready.first.stillOpen(engineId, action.answer) -> AnswerOutcome.AlreadyAnswered
            else -> {
                sending()
                when (val result = send(engineId, action.answer)) {
                    is ActionResult.Done -> AnswerOutcome.Answered(action.answer)
                    is ActionResult.NotConnected -> AnswerOutcome.NotConnected
                    is ActionResult.Unavailable -> AnswerOutcome.Failed(null)
                    is ActionResult.Failed -> outcomeOf(result.error)
                }
            }
        }
    }

    /** A permission is answered only while it is the one pending; the engine checks the rest. */
    private fun ClientState.stillOpen(engineId: String, answer: AlertAnswer): Boolean {
        if (answer !is AlertAnswer.Permission) return true
        val pending = session(SessionRef(engineId, answer.sessionId))?.pendingPermission ?: return false
        return !pending.isQuestion && pending.requestId == answer.requestId
    }

    companion object {
        /** How long an answer waits for its engine's connection (a receiver has about a minute in all). */
        const val WAIT_MS = 20_000L

        /** The whole answer, connection included. */
        const val LIMIT_MS = 40_000L

        /** A failed call as an outcome: refused as resolved, maybe taken, or failed. */
        fun outcomeOf(error: CallException): AnswerOutcome = when {
            error.saysAlreadyAnswered -> AnswerOutcome.AlreadyAnswered
            error.mayHaveArrived -> AnswerOutcome.Unconfirmed
            else -> AnswerOutcome.Failed(error.message)
        }
    }
}

/**
 * Runs the answers from the notifications ([AlertActionReceiver]): the notification says «Respondiendo…»,
 * [answerer] sends it, and the notification shows the outcome.
 */
class AlertAnswers internal constructor(
    private val answerer: AlertAnswerer,
    private val notifier: AlertNotifications,
    private val scope: CoroutineScope,
) {
    /** Answers [action]; [done] runs once its outcome is shown, whatever it was. */
    fun answer(action: AlertAction, done: () -> Unit = {}) {
        scope.launch {
            try {
                notifier.answering(action)
                notifier.answered(action, answerer.answer(action))
            } finally {
                done()
            }
        }
    }
}
