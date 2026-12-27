// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.R
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.push.PushAlertContentBuilder
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.AlertReplyKind
import ai.koecode.koewire.AlertReplyOption
import ai.koecode.state.PermissionDecision
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.service.notification.StatusBarNotification
import androidx.annotation.StringRes
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat

/**
 * Shows the engines' alerts as Android notifications ([AlertDisplay], for [EngineAlerts]): one per alert, tagged
 * `alert/<engineId>/<id>`, so the same alert by the connection and by push is one notification and its withdrawal
 * takes exactly it. What it shows comes from the alert alone ([PushAlertContentBuilder]: its title, its `alert_*` body
 * in the app's language or the engine's English) and the engine's name from this app ([engineName]); its channel
 * from its family ([channelOf]); a tap opens what it names ([linkOf]); its buttons come from its `reply`
 * ([buttonsOf]). A button pressed ([AlertActionReceiver]) turns it into «Respondiendo…» ([answering]) and then into
 * the outcome ([answered]).
 * Safe for concurrent use.
 */
internal class AlertNotifications(
    private val context: Context,
    private val content: PushAlertContentBuilder,
    /** The engine's name as this app knows it; never the alert's. */
    private val engineName: (String) -> String?,
    /** The alert [alertId] of an engine in force in the app's state, if loaded. */
    private val inForce: (engineId: String, alertId: String) -> Alert?,
    private val logger: ConnectionLogger,
    private val activeNotifications: () -> Array<StatusBarNotification> = {
        context.getSystemService(NotificationManager::class.java).activeNotifications
    },
) : AlertDisplay {
    private val manager = NotificationManagerCompat.from(context)

    /** The alerts up, by tag: what a failed answer shows again. */
    private val up = HashMap<String, Alert>()

    // Android queues cancellations. A snapshot can still include several withdrawn children.
    private val pendingCancellations = HashSet<String>()

    /** The tags whose answer is on its way, and those the engine withdrew meanwhile: these stay withdrawn. */
    private val answeringNow = HashSet<String>()
    private val withdrawnWhileAnswering = HashSet<String>()

    @Synchronized
    override fun show(engineId: String, alert: Alert, quiet: Boolean) {
        NotificationChannels.ensure(context)
        up[tag(engineId, alert.id)] = alert
        post(engineId, alert, build(engineId, alert, quiet, failure = null), "shown")
    }

    @Synchronized
    override fun withdraw(engineId: String, alertId: String) {
        val tag = tag(engineId, alertId)
        up.remove(tag)
        if (tag in answeringNow) withdrawnWhileAnswering += tag
        cancelAlert(tag)
    }

    private fun cancelAlert(tag: String) {
        manager.cancel(tag, ID)
        pendingCancellations += tag
        // Cancelling the summary removes all children, including those posted by an earlier process.
        val children = activeNotifications().mapNotNullTo(HashSet()) {
            if (it.id == ID && it.notification.group == GROUP) it.tag else null
        }
        pendingCancellations.retainAll(children)
        if (pendingCancellations.containsAll(children)) {
            manager.cancel(GROUP, SUMMARY_ID)
        }
    }

    // Android displays the child alone while the group has only one member.
    private fun publish(tag: String, child: android.app.Notification): Boolean {
        if (!manager.notifyIfAllowed(tag, ID, child, logger, KIND)) return false
        pendingCancellations -= tag
        val summary = notification(context, child.channelId, false, openLink(context, AppLink.Waiting))
            .setContentTitle(context.getString(R.string.filter_inbox_sessions))
            .setGroup(GROUP)
            .setGroupSummary(true)
            .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setAutoCancel(false)
            .build()
        manager.notifyIfAllowed(GROUP, SUMMARY_ID, summary, logger, KIND)
        return true
    }

    override fun shown(engineId: String): Set<String> {
        val prefix = engineTagPrefix(engineId)
        return activeNotifications()
            .mapNotNullTo(HashSet()) { it.tag?.takeIf { tag -> it.id == ID && tag.startsWith(prefix) }?.removePrefix(prefix) }
    }

    /** A button was pressed: the notification says «Respondiendo…», without buttons, until the answer ends. */
    @Synchronized
    fun answering(action: AlertAction) {
        val tag = tag(action.engineId, action.alertId)
        answeringNow += tag
        val alert = alertOf(action)
        val notification = base(action.engineId, alert, NotificationChannels.ATTENTION, quiet = true)
            .setContentTitle(alert?.let(::title) ?: engineName(action.engineId) ?: context.getString(R.string.notification_answer_title))
            .setContentText(context.getString(R.string.notification_answering))
            .setProgress(0, 0, true)
            .setAutoCancel(false)
            .build()
        if (publish(tag, notification)) {
            logger.log("notification_answering", "engine_id" to action.engineId)
        }
    }

    /**
     * The answer of [action] ended with [outcome]. Withdrawn by the engine meanwhile: it stays gone. Taken: what was
     * answered, until the engine withdraws the alert; already resolved: said so, until the withdrawal; sent but not
     * confirmed: said so, without the buttons; not sent: the alert again with the reason and its buttons.
     */
    @Synchronized
    fun answered(action: AlertAction, outcome: AnswerOutcome) {
        val engineId = action.engineId
        val tag = tag(engineId, action.alertId)
        answeringNow -= tag
        if (withdrawnWhileAnswering.remove(tag)) {
            cancelAlert(tag)
            return
        }
        val alert = alertOf(action)
        val after = afterAnswer(outcome)
        val text = when (after.text) {
            R.string.notification_answer_allowed, R.string.notification_answer_denied ->
                context.getString(after.text, context.getString(R.string.notification_answer_the_tool))
            else -> if (after.namesEngine) context.getString(after.text, hostName(engineId)) else context.getString(after.text)
        }
        val failed = after.buttonsAgain
        val notification = if (failed && alert != null) {
            build(engineId, alert, quiet = false, failure = text)
        } else {
            base(engineId, alert, NotificationChannels.ATTENTION, quiet = !failed)
                .setContentTitle(alert?.let(::title) ?: engineName(engineId).orEmpty())
                .setContentText(text)
                .setStyle(NotificationCompat.BigTextStyle().bigText(text))
                .build()
        }
        if (publish(tag, notification)) {
            logger.log("notification_posted", "engine_id" to engineId, "outcome" to outcome::class.simpleName, "what" to "answered")
        }
    }

    private fun alertOf(action: AlertAction): Alert? =
        alertOf(action, up[tag(action.engineId, action.alertId)]) { inForce(action.engineId, action.alertId) }

    private fun post(engineId: String, alert: Alert, notification: android.app.Notification, what: String) {
        if (publish(tag(engineId, alert.id), notification)) {
            logger.log("notification_posted", "engine_id" to engineId, "reason" to alert.reason.rawValue, "what" to what)
        }
    }

    private fun hostName(engineId: String): String = engineName(engineId) ?: context.getString(R.string.notification_answer_the_host)

    private fun title(alert: Alert): String? = content.build(alert)?.title?.takeIf { it.isNotEmpty() }

    private fun base(engineId: String, alert: Alert?, channel: String, quiet: Boolean): NotificationCompat.Builder {
        val tap = alert?.let { linkOf(engineId, it) }?.let { openLink(context, it) } ?: openLink(context, AppLink.Sessions)
        return notification(context, channel, channel == NotificationChannels.ATTENTION, tap)
            .setGroup(GROUP)
            .setSubText(engineName(engineId))
            .setSilent(quiet)
    }

    /** [failure]: why its answer could not be sent (shown again after Permitir or Rechazar). */
    private fun build(engineId: String, alert: Alert, quiet: Boolean, failure: String?): android.app.Notification {
        val shown = content.build(alert)
        val title = shown?.title?.takeIf { it.isNotEmpty() } ?: engineName(engineId).orEmpty()
        val body = listOfNotNull(failure, shown?.body?.takeIf { it.isNotEmpty() }).joinToString("\n")
        val builder = base(engineId, alert, channelOf(alert), quiet)
            .setContentTitle(title)
            .setWhen(alert.since)
        if (body.isNotEmpty()) builder.setContentText(body).setStyle(NotificationCompat.BigTextStyle().bigText(body))
        buttonsOf(alert).forEach { builder.addAction(answerAction(AlertAction(engineId, alert.id, it.answer, alert), it)) }
        return builder.build()
    }

    private fun answerAction(action: AlertAction, button: AlertButton): NotificationCompat.Action {
        val intent = PendingIntent.getBroadcast(context, 0, action.intent(context), PENDING_INTENT_FLAGS)
        val label = when (val label = button.label) {
            is ButtonLabel.Resource -> context.getString(label.id)
            is ButtonLabel.Literal -> label.text
        }
        return NotificationCompat.Action.Builder(0, label, intent)
            .setAuthenticationRequired(button.needsUnlock)
            .build()
    }

    companion object {
        /** Every alert's notification has this id; its tag tells them apart. */
        const val ID = 2
        private const val GROUP = "engine-alerts"
        private const val SUMMARY_ID = 3

        private const val KIND = "Alert"

        /**
         * The alert a button's answer updates: as this process last showed it ([shown]), as the engine's state holds
         * it ([inForce]), or as the button carried it, in a process the button started whose connection failed.
         */
        fun alertOf(action: AlertAction, shown: Alert?, inForce: () -> Alert?): Alert? = shown ?: inForce() ?: action.alert

        /** The notification's tag: `alert/<engineId>/<id>`. */
        fun tag(engineId: String, alertId: String): String = "${engineTagPrefix(engineId)}$alertId"

        /** What every notification of [engineId] has in its tag. */
        fun engineTagPrefix(engineId: String): String = "alert/$engineId/"

        /**
         * The channel of [alert]: Other alerts for `informs_you`, waiting alerts (high) for `needs_you`, an
         * escalation, the test alert and a family this app does not know.
         */
        fun channelOf(alert: Alert): String = when {
            alert.reason == AlertReason.Test -> NotificationChannels.ATTENTION
            alert.family == AlertFamily.InformsYou -> NotificationChannels.TURNS
            else -> NotificationChannels.ATTENTION
        }

        /** What a tap on [alert] opens: its escalation, its plan, its session, or the list (nothing it names). */
        fun linkOf(engineId: String, alert: Alert): AppLink {
            val decision = alert.decisionId?.takeIf { it.isNotBlank() }
            val session = alert.sessionId?.takeIf { it.isNotBlank() }
            val plan = alert.planId?.takeIf { it.isNotBlank() }
            val project = alert.projectId?.takeIf { it.isNotBlank() }
            return when {
                decision != null -> AppLink.Escalation(engineId, decision)
                plan != null && project != null -> AppLink.Plan(engineId, project, plan)
                session != null -> AppLink.Session(engineId, session)
                else -> AppLink.Sessions
            }
        }

        /**
         * What the notification says once an answer ended: its text; whether that text names the engine; and whether
         * the alert comes back with its buttons (nothing was sent). Otherwise it stays without buttons until the engine
         * withdraws the alert (`alert.removed`, `PushResolved`, or its absence from the next `alert.list`): no timer.
         */
        fun afterAnswer(outcome: AnswerOutcome): AfterAnswer = when (outcome) {
            is AnswerOutcome.Answered -> when (val answer = outcome.answer) {
                is AlertAnswer.Permission -> AfterAnswer(
                    if (answer.decision == PermissionDecision.Deny) R.string.notification_answer_denied else R.string.notification_answer_allowed,
                )
                is AlertAnswer.Question, is AlertAnswer.Decision -> AfterAnswer(R.string.notification_answer_sent)
            }
            AnswerOutcome.AlreadyAnswered -> AfterAnswer(R.string.alert_reply_settled)
            AnswerOutcome.Unconfirmed -> AfterAnswer(R.string.notification_answer_unconfirmed, namesEngine = true)
            AnswerOutcome.NotConnected -> AfterAnswer(R.string.notification_answer_not_connected, namesEngine = true, buttonsAgain = true)
            is AnswerOutcome.Failed -> AfterAnswer(R.string.notification_answer_failed, buttonsAgain = true)
        }

        /** The most buttons a notification shows: a question or escalation with more options only opens. */
        const val MAX_BUTTONS = 3

        /**
         * The buttons of [alert], from its `reply` alone: Permitir and Rechazar on a permission; one per option of a
         * question or an escalation with 1 to [MAX_BUTTONS] options; «Hecho» on an action. None when the reply lacks
         * what its answer needs. Every button but Rechazar asks to unlock the device first: with the notification on
         * the lock screen, whoever holds the phone could otherwise act on the user's machine.
         */
        fun buttonsOf(alert: Alert): List<AlertButton> {
            val reply = alert.reply ?: return emptyList()
            val session = alert.sessionId?.takeIf { it.isNotBlank() }
            val decision = alert.decisionId?.takeIf { it.isNotBlank() }
            val options = reply.options.orEmpty()
            val fits = options.size in 1..MAX_BUTTONS
            return when (reply.kind) {
                AlertReplyKind.Permission -> {
                    val requestId = reply.requestId?.takeIf { it.isNotBlank() }
                    if (session == null || requestId == null) emptyList()
                    else PermissionButton.entries.map {
                        AlertButton(ButtonLabel.Resource(it.label), AlertAnswer.Permission(session, requestId, it.decision), it.needsUnlock)
                    }
                }
                AlertReplyKind.Question -> {
                    val requestId = reply.requestId?.takeIf { it.isNotBlank() }
                    if (session == null || requestId == null || !fits) emptyList()
                    else options.mapIndexed { index, option ->
                        AlertButton(labelOf(option), AlertAnswer.Question(session, requestId, index), needsUnlock = true)
                    }
                }
                AlertReplyKind.Decision ->
                    if (decision == null || !fits) emptyList()
                    else options.mapIndexed { index, option ->
                        AlertButton(labelOf(option), AlertAnswer.Decision(decision, index), needsUnlock = true)
                    }
                AlertReplyKind.Action ->
                    if (decision == null) emptyList()
                    else listOf(AlertButton(ButtonLabel.Resource(R.string.done), AlertAnswer.Decision(decision, null), needsUnlock = true))
                is AlertReplyKind.Unknown -> emptyList()
            }
        }

        /** An option's label: the app's words for an option the engine writes itself (by its id), else as written. */
        fun labelOf(option: AlertReplyOption): ButtonLabel = when (option.id) {
            OPTION_APPROVE_SERIES -> ButtonLabel.Resource(R.string.alert_option_approve_series)
            OPTION_NOT_YET -> ButtonLabel.Resource(R.string.alert_option_not_yet)
            else -> ButtonLabel.Literal(option.label)
        }

        private const val OPTION_APPROVE_SERIES = "approve_series"
        private const val OPTION_NOT_YET = "not_yet"
    }
}

/** What a notification says after an answer ([AlertNotifications.afterAnswer]). */
data class AfterAnswer(@StringRes val text: Int, val namesEngine: Boolean = false, val buttonsAgain: Boolean = false)

/** A button of an alert's notification: its label, what it answers, and whether it asks to unlock the device first. */
data class AlertButton(val label: ButtonLabel, val answer: AlertAnswer, val needsUnlock: Boolean)

/** A button's label: the app's words, or the agent's or Koe's as written. */
sealed interface ButtonLabel {
    data class Resource(@StringRes val id: Int) : ButtonLabel
    data class Literal(val text: String) : ButtonLabel
}

/**
 * The buttons of a permission's notification, in their order. Neither asks to unlock the device first: the user
 * chose to give a quick OK from the lock screen or the watch, as from the iPhone's Live Activity, over asking for
 * the phone's unlock on every permission. A question's, a decision's and Hecho's buttons still ask.
 */
enum class PermissionButton(val decision: PermissionDecision, @StringRes val label: Int, val needsUnlock: Boolean) {
    Allow(PermissionDecision.Allow, R.string.allow, needsUnlock = false),
    Deny(PermissionDecision.Deny, R.string.deny, needsUnlock = false),
}
