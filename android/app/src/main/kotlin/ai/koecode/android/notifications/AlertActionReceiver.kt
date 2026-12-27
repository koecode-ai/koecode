// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.appGraph
import ai.koecode.connection.log
import ai.koecode.koewire.Alert
import ai.koecode.koewire.KoeJson
import ai.koecode.state.PermissionDecision
import kotlinx.serialization.SerializationException
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri

/**
 * What a button of an alert's notification answers, as the engine's `AlertReply` says: one method of KoeWire each.
 * Its ids come from the alert, never from the app's state.
 */
sealed interface AlertAnswer {
    /** Permitir or Rechazar: `permission.answer {session_id, request_id, decision}`. */
    data class Permission(val sessionId: String, val requestId: String, val decision: PermissionDecision) : AlertAnswer

    /** An option of a session's question: `question.answer {session_id, request_id, question_index: 0, option_index}`. */
    data class Question(val sessionId: String, val requestId: String, val optionIndex: Int) : AlertAnswer

    /** An option of an escalation ([optionIndex]), or «Hecho» on an action (null): `decision.answer {decision_id, option_index}`. */
    data class Decision(val decisionId: String, val optionIndex: Int?) : AlertAnswer
}

/**
 * A button pressed on an alert's notification: what it answers, carried by the notification's
 * [android.app.PendingIntent] to [AlertActionReceiver].
 */
data class AlertAction(
    val engineId: String,
    /** The engine's alert whose notification was pressed: the one it updates. */
    val alertId: String,
    val answer: AlertAnswer,
    /**
     * The alert as the notification showed it: what a failed answer shows again, with its buttons, in a process the
     * button started whose short connection failed (nothing else holds it there). Null when it could not be read back.
     */
    val alert: Alert? = null,
) {
    /**
     * What the broadcast carries. Pure, so it is tested on the JVM; [from] reads it back. The intent's data is
     * built from it too, but for the alert, so every button of every notification is a PendingIntent of its own.
     */
    fun extras(): Map<String, String> = buildMap {
        put(EXTRA_ENGINE_ID, engineId)
        put(EXTRA_ALERT_ID, alertId)
        alert?.let { put(EXTRA_ALERT, KoeJson.json.encodeToString(Alert.serializer(), it)) }
        when (answer) {
            is AlertAnswer.Permission -> {
                put(EXTRA_KIND, KIND_PERMISSION)
                put(EXTRA_SESSION_ID, answer.sessionId)
                put(EXTRA_REQUEST_ID, answer.requestId)
                put(EXTRA_DECISION, answer.decision.name)
            }
            is AlertAnswer.Question -> {
                put(EXTRA_KIND, KIND_QUESTION)
                put(EXTRA_SESSION_ID, answer.sessionId)
                put(EXTRA_REQUEST_ID, answer.requestId)
                put(EXTRA_OPTION, answer.optionIndex.toString())
            }
            is AlertAnswer.Decision -> {
                put(EXTRA_KIND, KIND_DECISION)
                put(EXTRA_DECISION_ID, answer.decisionId)
                answer.optionIndex?.let { put(EXTRA_OPTION, it.toString()) }
            }
        }
    }

    /** The broadcast for [AlertActionReceiver]. */
    fun intent(context: Context): Intent {
        val extras = extras()
        val data = Uri.Builder().scheme(SCHEME).authority("answer")
        (extras - EXTRA_ALERT).toSortedMap().forEach { (key, value) -> data.appendQueryParameter(key, value) }
        val intent = Intent(context, AlertActionReceiver::class.java).setAction(ACTION).setData(data.build())
        extras.forEach { (key, value) -> intent.putExtra(key, value) }
        return intent
    }

    companion object {
        const val ACTION = "ai.koecode.android.action.ANSWER_ALERT"
        private const val SCHEME = "koecode-alert"
        private const val EXTRA_ENGINE_ID = "engine_id"
        private const val EXTRA_ALERT_ID = "alert_id"
        private const val EXTRA_ALERT = "alert"
        private const val EXTRA_KIND = "kind"
        private const val EXTRA_SESSION_ID = "session_id"
        private const val EXTRA_REQUEST_ID = "request_id"
        private const val EXTRA_DECISION = "decision"
        private const val EXTRA_DECISION_ID = "decision_id"
        private const val EXTRA_OPTION = "option_index"
        private const val KIND_PERMISSION = "permission"
        private const val KIND_QUESTION = "question"
        private const val KIND_DECISION = "decision"

        /** What [extras] carried ([get] reads one), or null when it is not a complete [AlertAction]. */
        fun from(get: (String) -> String?): AlertAction? {
            val engineId = get(EXTRA_ENGINE_ID) ?: return null
            val alertId = get(EXTRA_ALERT_ID) ?: return null
            val answer = when (get(EXTRA_KIND)) {
                KIND_PERMISSION -> AlertAnswer.Permission(
                    sessionId = get(EXTRA_SESSION_ID) ?: return null,
                    requestId = get(EXTRA_REQUEST_ID) ?: return null,
                    decision = PermissionDecision.entries.firstOrNull { it.name == get(EXTRA_DECISION) } ?: return null,
                )
                KIND_QUESTION -> AlertAnswer.Question(
                    sessionId = get(EXTRA_SESSION_ID) ?: return null,
                    requestId = get(EXTRA_REQUEST_ID) ?: return null,
                    optionIndex = get(EXTRA_OPTION)?.toIntOrNull() ?: return null,
                )
                KIND_DECISION -> AlertAnswer.Decision(
                    decisionId = get(EXTRA_DECISION_ID) ?: return null,
                    optionIndex = get(EXTRA_OPTION)?.let { it.toIntOrNull() ?: return null },
                )
                else -> return null
            }
            return AlertAction(engineId, alertId, answer, get(EXTRA_ALERT)?.let(::alertOf)?.takeIf { it.id == alertId })
        }

        /** The alert a button carried, or null when it does not read back (the answer still goes). */
        private fun alertOf(json: String): Alert? =
            try {
                KoeJson.json.decodeFromString(Alert.serializer(), json)
            } catch (_: SerializationException) {
                null
            } catch (_: IllegalArgumentException) {
                null
            }

        /** What [intent] carries, or null when it is not a complete [AlertAction]. */
        fun from(intent: Intent): AlertAction? =
            if (intent.action != ACTION) null else from { intent.getStringExtra(it) }
    }
}

/**
 * Receives [AlertAction]s from the notifications (not exported: only this app's PendingIntents reach it) and answers
 * them without opening the app ([AlertAnswers]): the answer through a connection held only for it, and the
 * notification updated with the outcome. The broadcast is kept alive ([goAsync]) until the answer ends, so a process
 * the notification started is not dropped halfway; no foreground service is started.
 */
class AlertActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val action = AlertAction.from(intent) ?: return
        val graph = context.appGraph
        graph.connectionLogger.log(
            "alert_action_received",
            "engine_id" to action.engineId,
            "answer" to action.answer::class.simpleName,
        )
        val pending = goAsync()
        graph.alertAnswers.answer(action) { pending.finish() }
    }
}
