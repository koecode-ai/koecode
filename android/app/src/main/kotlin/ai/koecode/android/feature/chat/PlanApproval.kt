// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.feature.sessions.agentId
import ai.koecode.android.feature.sessions.isClaudeCode
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionKind
import ai.koecode.state.EngineView
import ai.koecode.state.SessionPhase
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import ai.koecode.state.isKoe
import ai.koecode.state.phase

/**
 * The «plan ready» card at the end of a chat: its «Approve the plan and continue» asks the engine to switch the
 * session to [mode] and go on (`session.set_permission_mode` with `continue`).
 */
data class PlanCard(
    /** The mode the session goes to ([PlanApproval.targetMode]). */
    val mode: PermissionMode,
    /** The button can be pressed: the engine is connected. */
    val canApprove: Boolean,
)

/**
 * When a session shows «Approve the plan and continue», and to which mode it goes. Claude Code keeps its own approval
 * (the permission card of ExitPlanMode); every other agent that can switch modes with the session open gets this card
 * once it has answered in `plan` and waits.
 */
object PlanApproval {

    /**
     * [session]'s card on [engine], with its [chat]; null when it shows none. It shows when the session is an agent's (not Claude Code's nor Koe's) in
     * `plan` whose agent can switch modes while open (`permission_mode_switch`), and it is idle after answering: it
     * runs, waits for nothing, and its newest prompt has an answer of the agent after it.
     */
    fun card(engine: EngineView, session: Session, chat: SessionChat): PlanCard? {
        if (!shows(session, chat)) return null
        return PlanCard(mode = targetMode(session, engine.state.agentCatalog), canApprove = engine.isConnected)
    }

    /** [card]'s conditions on the session and its chat alone. */
    fun shows(session: Session, chat: SessionChat): Boolean =
        session.kind == SessionKind.Agent &&
            !session.isClaudeCode &&
            !session.isKoe &&
            session.permissionMode == PermissionMode.Plan &&
            session.providerCapabilities?.contains(ProviderCapability.PermissionModeSwitch) == true &&
            session.phase in IDLE &&
            session.pendingPermission == null &&
            answered(chat)

    /** The mode «Approve the plan and continue» asks for: the agent's default when it is not `plan`, else `default`. */
    fun targetMode(defaultMode: PermissionMode?): PermissionMode =
        defaultMode?.takeIf { it != PermissionMode.Plan } ?: PermissionMode.Default

    /** [targetMode] of [session]'s agent, by its entry of [catalog] (`default_permission_mode`). */
    fun targetMode(session: Session, catalog: List<CatalogAgent>?): PermissionMode =
        targetMode(catalog?.firstOrNull { it.id == session.agentId }?.defaultPermissionMode)

    /** Running and waiting for a prompt, its answer read or not. */
    private val IDLE = setOf(SessionPhase.Idle, SessionPhase.AwaitingReply)

    /** The agent answered the newest prompt: an agent's text comes after the user's last one. */
    private fun answered(chat: SessionChat): Boolean {
        val lastAnswer = chat.entries.indexOfLast { it is ChatEntry.Assistant }
        return lastAnswer >= 0 && lastAnswer > chat.entries.indexOfLast { it is ChatEntry.User }
    }
}
