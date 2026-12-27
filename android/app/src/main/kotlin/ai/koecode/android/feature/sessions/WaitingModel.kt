// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.feature.common.originNames
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionKind
import ai.koecode.koewire.DecisionUrgency
import ai.koecode.koewire.Text
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.EngineView
import ai.koecode.state.SessionRef
import ai.koecode.state.block

/*
 * «Lo que te espera», as the engine lists it (`waiting.list`, replaced by each `waiting.changed`): the sessions and plans
 * stopped by the user (a permission, a question, a block) and Koe's open escalations, of every connected engine. The
 * app adds, filters and deduces nothing: it joins the engines' lists, newest first (the user's choice), and paints them.
 * Pure: the screen paints it, and every answer goes to the engine, which takes the item out once it is closed.
 */

/** How an escalation is answered (`decision.answer`), by what the engine says it is. */
enum class InboxAnswer {
    /** An option (Koe's pick marked) or the user's own words: a decision. */
    Choose,

    /** «Hecho»: an action done. */
    Done,

    /** Nothing from here: a kind this app does not know. */
    None,
}

/** A null option identifies the written answer or Done, depending on the decision kind. */
data class AnswerAttempt(val option: Int?, val failed: Boolean = false, val text: String? = null)

/** An escalation of Koe's, open: what its sheet shows and answers. */
data class InboxItem(
    val engineId: String,
    val decision: Decision,
    /** «project · session», the session, the project, or null. */
    val origin: String?,
    /** The session it comes from, when this engine has it: «Go to the session». */
    val session: SessionRef?,
    /** This device can answer it (its role, the engine connected). */
    val canAnswer: Boolean,
    val attempt: AnswerAttempt? = null,
) {
    val id: String get() = decision.id
    val blocking: Boolean get() = decision.urgency == DecisionUrgency.Blocking

    /** How it is answered: a decision by an option or words, an action by «Hecho». */
    val answer: InboxAnswer
        get() = when (decision.kind) {
            DecisionKind.Decision -> InboxAnswer.Choose
            DecisionKind.Action -> InboxAnswer.Done
            else -> InboxAnswer.None
        }

    /** Koe's pick among the options, when it names one of them. */
    val recommended: Int? get() = decision.recommendation?.toInt()?.takeIf { it in decision.options.indices }
}

/** What tapping an item of «Lo que te espera» opens. */
sealed interface WaitingTarget {
    /** The escalation's sheet, where it is answered. */
    data class Escalation(val item: InboxItem) : WaitingTarget

    data class Session(val ref: SessionRef) : WaitingTarget

    data class Plan(val engineId: String, val projectId: String, val planId: String) : WaitingTarget

    /** Nothing this app holds: an escalation not loaded yet, or a session gone. */
    data object Nothing : WaitingTarget
}

/** One item of «Lo que te espera»: the engine's [alert] (its reason, block reason, title, since), with where it is from. */
data class WaitingItem(
    val engineId: String,
    val alert: Alert,
    /** «project · session», the plan's project, or null. */
    val origin: String?,
    /** Its engine's name while more than one engine is connected; null otherwise. */
    val engineName: String?,
    val target: WaitingTarget,
    /** A block's `retry_at`, from its session: since when it can be used again. Null for anything else. */
    val retryAt: Long? = null,
) {
    val id: String get() = alert.id
    val since: Long get() = alert.since

    /**
     * The engine's own words under the title, for an escalation: its alert's body, «Decide: …» or «Te toca: …» with the
     * question, under its topic as the title. Null for the rest, which say why they wait in the app's words.
     */
    val engineLine: Text? get() = alert.body.takeIf { alert.reason == AlertReason.Escalation }
}

/** «Lo que te espera» of every connected engine: [items], newest first; [offered] while some engine is connected. */
data class WaitingForYou(val items: List<WaitingItem> = emptyList(), val offered: Boolean = false, val loadedEngines: Set<String> = emptySet()) {
    /** The count the list always shows. */
    val count: Int get() = items.size

    /** The escalation [id] of [engineId], while it is open and loaded. */
    fun decision(engineId: String, id: String): InboxItem? = items.firstNotNullOfOrNull { item ->
        (item.target as? WaitingTarget.Escalation)?.item?.takeIf { it.engineId == engineId && it.id == id }
    }

    companion object {
        /** The connected engines' lists as one, newest first; an engine not connected neither shows nor counts. */
        fun of(state: ClientState): WaitingForYou {
            val connected = state.engines.filter { it.isConnected }
            val named = connected.size > 1
            val items = connected.flatMap { engine ->
                engine.state.alerts.waiting.orEmpty().map { item(engine, it, engine.name.takeIf { named }) }
            }
            return WaitingForYou(
                items.sortedByDescending { it.since },
                offered = connected.isNotEmpty(),
                loadedEngines = connected.filter { it.state.alerts.waiting != null }.map { it.engineId }.toSet(),
            )
        }

        private fun item(engine: EngineView, alert: Alert, engineName: String?): WaitingItem {
            val state = engine.state
            val session = alert.sessionId?.let { state.sessions[it] }
            val project = (alert.projectId ?: session?.projectId)?.let { state.projects[it] }
            val decision = alert.decisionId?.let { id -> state.koe.inbox?.decisions?.firstOrNull { it.id == id } }
            val target = when {
                decision != null -> WaitingTarget.Escalation(escalation(engine, decision, alert))
                alert.planId != null && project != null -> WaitingTarget.Plan(engine.engineId, project.id, alert.planId!!)
                session != null -> WaitingTarget.Session(state.ref(session.id))
                else -> WaitingTarget.Nothing
            }
            val retryAt = if (alert.reason == AlertReason.Blocked) session?.block?.retryAt else null
            return WaitingItem(engine.engineId, alert, origin(project?.name, session?.name), engineName, target, retryAt)
        }

        private fun escalation(engine: EngineView, decision: Decision, alert: Alert): InboxItem {
            val state = engine.state
            val project = (decision.projectId ?: alert.projectId)?.let { state.projects[it] }
            val session = (decision.sessionId ?: decision.cause?.sessionId ?: alert.sessionId)?.let { state.sessions[it] }
            return InboxItem(
                engineId = engine.engineId,
                decision = decision,
                origin = origin(project?.name, session?.name),
                session = session?.let { state.ref(it.id) },
                canAnswer = engine.canDo(EngineAction.AnswerDecision),
            )
        }

        /** «project · session» (one when both are the same), the session, the project, or null. */
        fun origin(project: String?, session: String?): String? =
            originNames(project, session).takeIf { it.isNotEmpty() }?.joinToString(" · ")
    }
}
