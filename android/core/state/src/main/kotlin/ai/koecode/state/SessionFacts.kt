// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.isQuestion
import ai.koecode.koewire.Project
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionRole
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionKoeFootprint
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import ai.koecode.koewire.TurnOrigin
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat

/**
 * What a session is doing, as the list and the chat show it. From the engine's one state (`state`, `waiting_for`)
 * when the session carries one this app knows; else from KoeWire's `status`, `activity`, `pending_permission` and `awaiting_reply_since` (no booleans combined into states that cannot exist).
 */
enum class SessionPhase {
    /** The agent's process is not running. */
    Stopped,

    /** The agent's process is starting. */
    Starting,

    /** Running and waiting for a prompt. */
    Idle,

    /** In a turn: «procesando». */
    Working,

    /** Compacting its context. */
    Compacting,

    /**
     * The turn is over and work the agent started in the background (a command, a monitor, a subagent) goes on; the
     * agent wakes up by itself when it ends (`waiting_for_background`).
     */
    WaitingForBackground,

    /** Blocked on a permission prompt. */
    NeedsPermission,

    /** Blocked on an `AskUserQuestion`. */
    HasQuestion,

    /** Stopped by something only the user can solve (`blocked`), with its reason when the engine knows it ([block]). */
    Blocked,

    /** The engine read a wait from the agent's screen (`signal: terminal`): it seems to wait, it is not firm. */
    SeemsWaiting,

    /** The turn ended and its answer is not read yet (`awaiting_reply_since`). */
    AwaitingReply,

    /** A status or activity this app does not know yet. */
    Unknown,
}

/** Why a session calls for the user, or null when it does not. */
enum class Attention {
    Permission,
    Question,

    /** Stopped by something only the user can solve ([block]). */
    Blocked,
    Reply,
}

/** What [this] session is doing (see [SessionPhase]). */
val Session.phase: SessionPhase
    get() = enginePhase ?: activityPhase

/**
 * The phase from the engine's one state (`state`, `waiting_for`), or null when the session has none or
 * one this app does not know: then [activityPhase] reads it. `activity` only
 * tells the folder's trust from other dialogs; `pending_permission` only gives the cards their content.
 */
private val Session.enginePhase: SessionPhase?
    get() = when (state) {
        null, is SessionState.Unknown -> null
        SessionState.Stopped -> if (awaitingReplySince != null) SessionPhase.AwaitingReply else SessionPhase.Stopped
        SessionState.Starting -> SessionPhase.Starting
        SessionState.Idle -> if (awaitingReplySince != null) SessionPhase.AwaitingReply else SessionPhase.Idle
        SessionState.Working -> SessionPhase.Working
        SessionState.Compacting -> SessionPhase.Compacting
        SessionState.WaitingForBackground -> SessionPhase.WaitingForBackground
        SessionState.WaitingForUser -> waitPhase
    }

/** What a `waiting_for_user` session waits for; null for a wait missing or of a kind this app does not know. */
private val Session.waitPhase: SessionPhase?
    get() {
        val wait = waitingFor ?: return null
        if (!wait.kind.isKnown) return null
        // Read from the agent's screen: never shown as firm, whatever it seems to be.
        if (wait.signal == WaitSignal.Terminal) return SessionPhase.SeemsWaiting
        return when (wait.kind) {
            SessionWaitKind.Question -> SessionPhase.HasQuestion
            SessionWaitKind.Permission -> SessionPhase.NeedsPermission
            SessionWaitKind.Blocked -> SessionPhase.Blocked
            else -> null
        }
    }

/** What [this] session is doing by its `status` and `activity`, without a [enginePhase]. */
private val Session.activityPhase: SessionPhase
    get() = when (status) {
        SessionStatus.Stopped -> if (awaitingReplySince != null) SessionPhase.AwaitingReply else SessionPhase.Stopped
        // Claude Code asks for the folder's trust before it is ready: «starting» and a dialog at once. The block matters.
        SessionStatus.Starting -> runningPhase.takeIf { it == SessionPhase.Blocked } ?: SessionPhase.Starting
        SessionStatus.Running -> runningPhase
        is SessionStatus.Unknown -> SessionPhase.Unknown
    }

/** What [this] session is doing by its activity, as when it runs. */
private val Session.runningPhase: SessionPhase
    get() = when (activity) {
        SessionActivity.Idle -> if (awaitingReplySince != null) SessionPhase.AwaitingReply else SessionPhase.Idle
        SessionActivity.Working -> SessionPhase.Working
        SessionActivity.Compacting -> SessionPhase.Compacting
        // Waiting on a prompt whose detail has not arrived yet: still a permission.
        SessionActivity.WaitingPermission ->
            if (pendingPermission?.isQuestion == true) SessionPhase.HasQuestion else SessionPhase.NeedsPermission
        // Blocked on a dialog in the agent's terminal, answered there: a block without its reason.
        SessionActivity.WaitingFolderTrust, SessionActivity.WaitingDialog -> SessionPhase.Blocked
        is SessionActivity.Unknown -> SessionPhase.Unknown
    }

/**
 * Why [this] session calls for the user: a permission, a question, a block or an unread answer. Null otherwise (also
 * for a wait only read from its screen). From the engine's one state when the session carries it, as [phase] is. It
 * only paints the session: what waits for the user is the engine's «What's waiting for you».
 */
val Session.attention: Attention?
    get() = when (enginePhase) {
        null -> if (activityPhase == SessionPhase.Blocked) Attention.Blocked else activityAttention
        SessionPhase.HasQuestion -> Attention.Question
        SessionPhase.NeedsPermission -> Attention.Permission
        SessionPhase.Blocked -> Attention.Blocked
        SessionPhase.AwaitingReply -> Attention.Reply
        else -> null
    }

/** [attention] without a [enginePhase]: from `pending_permission` and `awaiting_reply_since`. */
private val Session.activityAttention: Attention?
    get() = when {
        pendingPermission?.isQuestion == true -> Attention.Question
        pendingPermission != null -> Attention.Permission
        awaitingReplySince != null -> Attention.Reply
        else -> null
    }

/**
 * Why a `blocked` session is stopped ([SessionWait.reason], null when the engine does not know it), since when the agent
 * says it can be used again ([retryAt], usage limit, credentials or a service down) and since when it is blocked.
 */
data class SessionBlock(val reason: SessionBlockReason?, val retryAt: Long?, val since: Long?)

/** [this] session's block (`waiting_for.kind` `blocked`, firm), or null when it is not blocked. */
val Session.block: SessionBlock?
    get() = waitingFor
        ?.takeIf { state == SessionState.WaitingForUser && it.kind == SessionWaitKind.Blocked && it.signal != WaitSignal.Terminal }
        ?.let { SessionBlock(it.reason?.takeIf { reason -> reason.isKnown }, it.retryAt, it.since) }

/** Koe looks after [this] session (`koe_footprint` `koe`): the 🦊 of its row, its chat and its menu. */
val Session.hasKoeFootprint: Boolean
    get() = koeFootprint == SessionKoeFootprint.Koe

/** Koe, the orchestrator. */
val Session.isKoe: Boolean
    get() = role == SessionRole.Orchestrator

/** The agent is busy (a turn or a compaction): the «procesando» indicator. */
val Session.isProcessing: Boolean
    get() = enginePhase?.let { it == SessionPhase.Working || it == SessionPhase.Compacting }
        ?: (status == SessionStatus.Running && (activity == SessionActivity.Working || activity == SessionActivity.Compacting))

/**
 * The turn in progress was opened by the engine, not the user (`turn_origin: background`): a KoeCode notice to
 * Koe, a delegation, another session's message, a task's notification. It is not «procesando» for the user, and
 * the user's stop button does not cancel it (the Mac's criterion: what the user did not write is not their turn).
 */
val Session.isBackgroundTurn: Boolean
    get() = turnOrigin == TurnOrigin.Background

/**
 * In a turn: working, compacting, or blocked on a permission or a question of the turn. Wider than
 * [isProcessing] (the «procesando» indicator): the turn goes on while it waits for the user. Voice follows it.
 */
val Session.isInTurn: Boolean
    get() = phase in TURN_PHASES

private val TURN_PHASES = setOf(SessionPhase.Working, SessionPhase.Compacting, SessionPhase.NeedsPermission, SessionPhase.HasQuestion)

/** The last thing said in this chat (a prompt, an answer of the agent or a peer message), if loaded. */
val SessionChat.lastMessage: ChatEntry?
    get() = entries.lastOrNull { it is ChatEntry.User || it is ChatEntry.Assistant || it is ChatEntry.Peer }

/** The text of a message entry ([lastMessage]); null for entries that are not messages. */
val ChatEntry.messageText: String?
    get() = when (this) {
        is ChatEntry.User -> text
        is ChatEntry.Assistant -> text
        is ChatEntry.Peer -> peer.text
        else -> null
    }

/**
 * An engine's sessions in the list's order, the iPhone's: each project's in the host's project order, its main
 * session first; then the ones outside any project (or of a project not known yet); Koe apart. The list and the
 * chat's pager (the iPhone's `idsInActiveListOrder`) both go by it.
 */
data class SessionOrder(
    val projects: List<Pair<Project, List<Session>>>,
    val loose: List<Session>,
    val koe: Session?,
) {
    /** Every session, as «Activas» lists them: the projects', the loose ones, then Koe. */
    val all: List<Session> get() = projects.flatMap { it.second } + loose + listOfNotNull(koe)

    /** The sessions of project [projectId], its main one first. */
    fun project(projectId: String): List<Session> = projects.firstOrNull { it.first.id == projectId }?.second.orEmpty()

    companion object {
        fun of(state: EngineState): SessionOrder {
            val sessions = state.sessions.values.sortedBy(Session::sortOrder)
            val (koe, others) = sessions.partition { it.isKoe }
            val byProject = others.groupBy { session -> session.projectId?.takeIf { it in state.projects } }
            return SessionOrder(
                // The engine's order (`sort_order`), else the order they came in.
                projects = state.projects.values.sortedWith(compareBy(nullsLast()) { it.sortOrder }).map { project ->
                    project to byProject[project.id].orEmpty().sortedBy { it.id != project.mainSessionId }
                },
                // Those of a project not known yet first, as the iPhone orders them.
                loose = byProject[null].orEmpty().sortedBy { it.projectId == null },
                koe = koe.firstOrNull(),
            )
        }
    }
}

/** The agent's process runs, or starts: a page of the chat, a row of «Activas», its dot coloured. */
val Session.isRunning: Boolean
    get() = status == SessionStatus.Running || status == SessionStatus.Starting
