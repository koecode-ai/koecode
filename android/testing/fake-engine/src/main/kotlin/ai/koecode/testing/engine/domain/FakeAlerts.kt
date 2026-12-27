// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertListResult
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.AlertRemoved
import ai.koecode.koewire.AlertReply
import ai.koecode.koewire.AlertReplyKind
import ai.koecode.koewire.AlertReplyOption
import ai.koecode.koewire.AlertSettings
import ai.koecode.koewire.AlertUpsert
import ai.koecode.koewire.AlertSettingsChanged
import ai.koecode.koewire.AlertSettingsResult
import ai.koecode.koewire.AlertUpdateSettingsResult
import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionAnswer
import ai.koecode.koewire.DecisionAnswerResult
import ai.koecode.koewire.DecisionKind
import ai.koecode.koewire.DecisionListResult
import ai.koecode.koewire.DecisionOption
import ai.koecode.koewire.DecisionPauseResult
import ai.koecode.koewire.DecisionPaused
import ai.koecode.koewire.DecisionStatus
import ai.koecode.koewire.DecisionUpsert
import ai.koecode.koewire.DecisionUrgency
import ai.koecode.koewire.QuestionRoute
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitingChanged
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError
import ai.koecode.testing.scenario.catalogText

/**
 * The engine's alerts and Koe's escalations: the one piece that decides
 * what the user is told, as the real engine does, so that the app only shows and withdraws.
 *
 * - The alerts in force: one per session that needs the user ([follow], from its `waiting_for` and
 *   `attention_route`: a permission, a question or a block; a session whose reason Koe has gets none), and one per
 *   open escalation ([seed]). Each change is told as `alert.upsert` / `alert.removed` and `waiting.changed`; the
 *   same set answers `alert.list` and `waiting.list` (newest first).
 * - The four switches (`alert.settings`, `alert.update_settings`, `alert.settings_changed`).
 * - Koe's escalations: `decision.list`, `decision.answer` (an option, or «Hecho» for an action; a settled one is
 *   refused with `conflict`), and `decision.pause` / `decision.paused`.
 *
 * Simplified on purpose: an alert's id is derived from what it is about, so that the same wait keeps its id;
 * turns that end and plans tell nothing.
 */
class FakeAlerts(private val engine: FakeEngine, private val wallClock: () -> Long = System::currentTimeMillis) {
    private val lock = Any()
    private val sessionAlerts = LinkedHashMap<String, Alert>()
    private val decisions = LinkedHashMap<String, Decision>()

    /** The escalations' topics by id, which the engine keeps outside KoeWire's Decision. */
    private val topics = HashMap<String, String>()
    private var settings = AlertSettings(needsYou = true, planFinished = true, koeMessage = true, turnEnded = false)
    private var paused = false

    /** What the engine received, in order: `settings <needs_you> <turn_ended> <at>`, `decision <id> <option|done>`, `pause <bool>`. */
    val received: MutableList<String> = java.util.Collections.synchronizedList(mutableListOf())

    init {
        engine.handle(RpcMethods.AlertList) { _ -> synchronized(lock) { AlertListResult(alerts = inForce()) } }
        engine.handle(RpcMethods.WaitingList) { _ -> synchronized(lock) { ai.koecode.koewire.WaitingListResult(alerts = inForce()) } }
        engine.handle(RpcMethods.AlertSettings) { _ -> synchronized(lock) { AlertSettingsResult(settings = settings) } }
        engine.handle(RpcMethods.AlertUpdateSettings) { p ->
            synchronized(lock) {
                received += "settings ${p.needsYou} ${p.turnEnded} ${p.at}"
                val at = p.at ?: wallClock()
                settings = settings.copy(
                    needsYou = p.needsYou ?: settings.needsYou,
                    needsYouAt = if (p.needsYou != null) at else settings.needsYouAt,
                    planFinished = p.planFinished ?: settings.planFinished,
                    planFinishedAt = if (p.planFinished != null) at else settings.planFinishedAt,
                    koeMessage = p.koeMessage ?: settings.koeMessage,
                    koeMessageAt = if (p.koeMessage != null) at else settings.koeMessageAt,
                    turnEnded = p.turnEnded ?: settings.turnEnded,
                    turnEndedAt = if (p.turnEnded != null) at else settings.turnEndedAt,
                )
                engine.emit(AlertSettingsChanged(settings = settings))
                AlertUpdateSettingsResult(settings = settings)
            }
        }
        engine.handle(RpcMethods.DecisionList) { _ ->
            synchronized(lock) {
                DecisionListResult(decisions = decisions.values.filter { it.status == DecisionStatus.Open }, koePaused = paused)
            }
        }
        engine.handle(RpcMethods.DecisionAnswer) { p ->
            synchronized(lock) {
                val decision = decisions[p.decisionId] ?: throw FakeRpcError(RpcErrorCode.NotFound, "no decision ${p.decisionId}")
                if (decision.status != DecisionStatus.Open) throw FakeRpcError(RpcErrorCode.Conflict, "already answered")
                received += "decision ${p.decisionId} ${p.optionIndex ?: p.text ?: "done"}"
                val answered = decision.copy(
                    status = DecisionStatus.Answered,
                    answer = DecisionAnswer(optionIndex = p.optionIndex, text = p.text, at = wallClock(), device = "fake"),
                )
                decisions[decision.id] = answered
                engine.emit(DecisionUpsert(decision = answered))
                withdraw(escalationId(decision.id))
                DecisionAnswerResult(decision = answered)
            }
        }
        engine.handle(RpcMethods.DecisionPause) { p ->
            synchronized(lock) {
                received += "pause ${p.paused}"
                val changed = paused != p.paused
                paused = p.paused
                if (changed) engine.emit(DecisionPaused(koePaused = paused))
                DecisionPauseResult(koePaused = paused, changed = changed)
            }
        }
    }

    /**
     * Starts over with [escalations] open (their alerts in force), with [topics] by id, and the switches on; the
     * sessions' alerts come with [follow].
     */
    fun seed(escalations: List<Decision>, topics: Map<String, String> = emptyMap()) = synchronized(lock) {
        sessionAlerts.clear()
        decisions.clear()
        escalations.forEach { decisions[it.id] = it }
        this.topics.clear()
        this.topics.putAll(topics)
        settings = AlertSettings(needsYou = true, planFinished = true, koeMessage = true, turnEnded = false)
        paused = false
    }

    /**
     * Brings the sessions' alerts in line with [sessions]: a new wait is told (`alert.upsert`), one that ended is
     * withdrawn (`alert.removed`), and `waiting.changed` follows any change.
     */
    fun follow(sessions: List<Session>) = synchronized(lock) {
        val wanted = sessions.mapNotNull(::alertOf).associateBy { it.id }
        val gone = sessionAlerts.keys - wanted.keys
        val changed = wanted.values.filter { sessionAlerts[it.id] != it }
        gone.forEach { id -> sessionAlerts.remove(id); engine.emit(AlertRemoved(alertId = id)) }
        changed.forEach { alert -> sessionAlerts[alert.id] = alert; engine.emit(AlertUpsert(alert = alert)) }
        if (gone.isNotEmpty() || changed.isNotEmpty()) engine.emit(WaitingChanged(alerts = inForce()))
    }

    /** The alerts in force (sessions' and escalations'), newest first. */
    fun inForce(): List<Alert> = synchronized(lock) {
        (sessionAlerts.values + decisions.values.filter { it.status == DecisionStatus.Open }.map(::escalationAlert))
            .sortedByDescending { it.since }
    }

    private fun withdraw(id: String) {
        engine.emit(AlertRemoved(alertId = id))
        engine.emit(WaitingChanged(alerts = inForce()))
    }

    private fun alertOf(session: Session): Alert? {
        // A scenario may give only the prompt: its kind is the wait's.
        val kind = session.waitingFor?.kind ?: when {
            session.pendingPermission?.question != null -> SessionWaitKind.Question
            session.pendingPermission != null -> SessionWaitKind.Permission
            else -> return null
        }
        // A reason Koe has is Koe's: the user is not told.
        if (session.attentionRoute == QuestionRoute.Koe) return null
        val since = session.waitingSince ?: session.attentionRoutedAt ?: wallClock()
        val title = catalogText("push_title", "title" to session.name)
        val pending = session.pendingPermission
        fun alert(reason: AlertReason, key: String, body: ai.koecode.koewire.Text, reply: AlertReply? = null, block: ai.koecode.koewire.SessionBlockReason? = null) = Alert(
            id = "${session.id}-${reason.rawValue}-$key", family = AlertFamily.NeedsYou, reason = reason, blockReason = block,
            title = title, body = body, since = since, sessionId = session.id, projectId = session.projectId, reply = reply,
        )
        return when (kind) {
            SessionWaitKind.Permission -> {
                val request = pending?.message?.text ?: session.currentTool.orEmpty()
                val requestId = pending?.requestId
                alert(
                    AlertReason.Permission, requestId ?: "held", catalogText("alert_permission", "request" to request),
                    reply = requestId?.let { AlertReply(kind = AlertReplyKind.Permission, requestId = it) },
                )
            }
            SessionWaitKind.Question -> {
                val questions = pending?.question?.questions.orEmpty()
                val first = questions.firstOrNull()
                val text = first?.question.orEmpty()
                val body = pending?.koeNote?.let { catalogText("alert_question_note", "question" to text, "note" to it) }
                    ?: catalogText("alert_question", "question" to text)
                // One question with up to 4 options answers from the notification; anything more only opens.
                val reply = first?.takeIf { questions.size == 1 && it.options.size <= 4 }?.let { q ->
                    AlertReply(
                        kind = AlertReplyKind.Question, requestId = pending?.requestId,
                        options = q.options.map { AlertReplyOption(label = it.label) },
                    )
                }
                alert(AlertReason.Question, pending?.requestId ?: "question", body, reply = reply)
            }
            SessionWaitKind.Blocked -> {
                val reason = session.waitingFor?.reason
                val body = reason?.let { catalogText("alert_blocked_${it.rawValue}") } ?: catalogText("alert_blocked")
                alert(AlertReason.Blocked, reason?.rawValue ?: "blocked", body, block = reason)
            }
            else -> null
        }
    }

    private fun escalationAlert(decision: Decision): Alert {
        val action = decision.kind == DecisionKind.Action
        val options = if (action) {
            emptyList()
        } else {
            decision.options.mapIndexed { i, option -> AlertReplyOption(label = option.label, id = option.id ?: i.toString()) }
        }
        // An escalation with 5 options only opens.
        val reply = if (!action && options.size > 4) {
            null
        } else {
            AlertReply(kind = if (action) AlertReplyKind.Action else AlertReplyKind.Decision, options = options.takeIf { it.isNotEmpty() })
        }
        // As the engine words it (alerts.escalationEvent): the topic is the title (Koe's name without one), and the
        // body the question without the «topic: » that heads the title kept.
        val topic = topics[decision.id]
        val head = "$topic: "
        val question = if (topic != null && decision.title.startsWith(head, ignoreCase = true)) decision.title.substring(head.length).trim() else decision.title
        return Alert(
            id = escalationId(decision.id), family = AlertFamily.Escalation, reason = AlertReason.Escalation,
            title = catalogText("push_title", "title" to (topic ?: "Koe")),
            body = catalogText(if (action) "alert_action" else "alert_decision", "title" to question),
            since = decision.createdAt, sessionId = decision.sessionId, projectId = decision.projectId,
            decisionId = decision.id, reply = reply,
        )
    }

    companion object {
        /** The id of [decisionId]'s alert. */
        fun escalationId(decisionId: String) = "decision-$decisionId"

        /** An open escalation of Koe's: a decision with [options] (the first recommended), or an action without them. */
        fun escalation(id: String, title: String, context: String, createdAt: Long, options: List<String> = emptyList(), sessionId: String? = null, projectId: String? = null) = Decision(
            id = id, kind = if (options.isEmpty()) DecisionKind.Action else DecisionKind.Decision, title = title, context = context,
            options = options.mapIndexed { i, label -> DecisionOption(id = "o$i", label = label) },
            recommendation = if (options.isEmpty()) null else 0, sessionId = sessionId, projectId = projectId,
            urgency = DecisionUrgency.Blocking, status = DecisionStatus.Open, createdAt = createdAt,
        )
    }
}
