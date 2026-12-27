// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.sessions.*
import ai.koecode.android.feature.sessions.SessionAction
import ai.koecode.android.feature.sessions.SessionAgent
import ai.koecode.android.feature.sessions.SessionListModel
import ai.koecode.android.feature.sessions.agentId
import ai.koecode.android.feature.sessions.hasAgentTerminal
import ai.koecode.android.navigation.FilesRoute
import ai.koecode.connection.currentQuestion
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.isQuestion
import ai.koecode.connection.isWithKoe
import ai.koecode.connection.offersAllowAlways
import ai.koecode.connection.shownKoeNote
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.Diff
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.PermissionOption
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.SessionKind
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.SessionUsage
import ai.koecode.koewire.Text
import ai.koecode.koewire.ToolApproval
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.EngineState
import ai.koecode.state.SessionBlock
import ai.koecode.state.SessionOrder
import ai.koecode.state.SessionPhase
import ai.koecode.state.SessionRef
import ai.koecode.state.alerts.waitingSessionIds
import ai.koecode.state.block
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.ChatThread
import ai.koecode.state.chat.ChatThreadBlock
import ai.koecode.state.git.header
import ai.koecode.state.hasKoeFootprint
import ai.koecode.state.isBackgroundTurn
import ai.koecode.state.isInTurn
import ai.koecode.state.isKoe
import ai.koecode.state.isProcessing
import ai.koecode.state.isRunning
import ai.koecode.state.phase
import androidx.annotation.StringRes

/** The pending permission of a session, as its card shows it. */
data class PermissionCard(
    /** Which request it is (`PendingPermission.request_id`), what `permission.answer` names. */
    val requestId: String,
    val tool: String,
    /** `PendingPermission.message`, shown in the app's language. */
    val message: Text,
    /** «Permitir siempre» is offered. */
    val allowAlways: Boolean,
    /** The host can take the answer (`permission.answer`) and the engine is connected. */
    val canAnswer: Boolean,
    /** The request's own options (`PendingPermission.options`). */
    val options: List<PermissionOption>,
) {
    /** The card's buttons in the thread, one per option. */
    val buttons: List<ThreadPermissionButton> get() = ThreadPermissionButton.of(options)

    companion object {
        /** [pending]'s card. */
        fun of(pending: PendingPermission, canAnswer: Boolean): PermissionCard {
            return PermissionCard(
                requestId = pending.requestId,
                tool = pending.tool,
                message = pending.message,
                allowAlways = pending.offersAllowAlways,
                canAnswer = canAnswer,
                options = pending.options.orEmpty(),
            )
        }
    }
}

/**
 * The question being answered of a session's `AskUserQuestion`, as its card shows it.
 * [text] is null, with no options, while the question has not arrived (the host named the tool only):
 * the card says to answer it on the host, and fills in once it arrives.
 */
data class QuestionCard(
    /** Which request it is (`PendingPermission.request_id`), what `question.answer` and its «Cancel» name. */
    val requestId: String,
    /** `Question.current_index`: what `question.answer` names. */
    val questionIndex: Long,
    /** How many questions there are. */
    val count: Int,
    val header: String?,
    val text: String?,
    val options: List<QuestionOption>,
    /** The host can take the answer (`question.answer`) and the engine is connected. */
    val canAnswer: Boolean,
    /**
     * «Cancel» declines the question (`permission.answer` deny, as iOS's): the host takes it and the engine is
     * connected.
     */
    val canCancel: Boolean = false,
    /**
     * The engine routed it to Koe first (`route: koe`): the card says «Koe lo está mirando», and it stays
     * answerable here.
     */
    val withKoe: Boolean = false,
    /** Koe's note on it (`koe_note`), shown as Koe's, in plain text; null when it has none. */
    val koeNote: String? = null,
)

/**
 * Where the `session.start` stands that the user sent by opening a stopped session's terminal (the iPhone's
 * `sessionsStartedForTerminal`): the one action that starts a stopped session. The terminal is subscribed only once
 * it is [Answered] and the session runs.
 */
enum class TerminalStart {
    Sent,
    Answered,
}

/** One session's chat, as one page of the pager shows it. */
data class ChatPageModel(
    val ref: SessionRef,
    val name: String,
    val engineName: String,
    val phase: SessionPhase,
    /** Why it is blocked, with when it can be used again; null when it is not. */
    val block: SessionBlock? = null,
    /** A turn or a compaction in progress: the line at the end of the chat. */
    val processing: Boolean,
    /** ...of the engine's own ([isBackgroundTurn]): a discreet line, and no stop button ([canCancel]). */
    val background: Boolean,
    /** Its engine is connected: prompts go now (otherwise they wait in the outbox) and answers can be sent. */
    val online: Boolean,
    val notice: ConnectionNotice? = null,
    val tone: StatusTone = StatusTone.Off,
    val badge: ProjectBadge? = null,
    /** Oldest first. */
    val entries: List<ChatEntry>,
    /**
     * The entries as the work thread draws them ([ChatThread.blocks]), oldest first, with the pending permission's card
     * where its call is.
     */
    val blocks: List<ChatThreadBlock> = emptyList(),
    /**
     * The user's turn is in course, also while it waits for the user: the thread's line says «Trabajando» in place of
     * [ProcessingItem]. Not for a compaction nor the engine's own turn, which keep the plain line ([processingLine]).
     */
    val working: Boolean = false,
    /** The agent's plan above the chat bar while the user's turn works; null hides it. */
    val planBar: ThreadPlanBar? = null,
    /** The session's folder on its engine, where «Abrir en Archivos» opens a relative path; blank when unknown. */
    val folder: String = "",
    val usesACPToolTitles: Boolean = false,
    /** The newest history page arrived. */
    val loaded: Boolean,
    /** There are older pages to load (`chat.history {before}`). */
    val hasMoreBefore: Boolean,
    val permission: PermissionCard?,
    val question: QuestionCard?,
    val imageInput: Boolean? = null,
    /** The user's turn in progress can be stopped (`session.cancel`): the stop button, by text or by voice. */
    val canCancel: Boolean,
    /** The project's screens this session opens from its top bar. */
    val places: Set<ProjectPlace> = emptySet(),
    /** The session's project, where its places open (its knowledge, its processes); null: it has none. */
    val projectId: String? = null,
    /**
     * Its agent has a terminal to show: the agent has one of its own (`agent_terminal`:
     * [hasAgentTerminal]), running or to start
     * (`session.start`, which opening a stopped session's terminal sends). Without one, the page is its chat alone,
     * with no toggle.
     */
    val hasTerminal: Boolean = false,
    /**
     * The page shows the agent's terminal instead of the chat: the terminal is this device's
     * ([ai.koecode.state.EngineState.showsAgentTerminal]) and there is one to show; a stopped session's only once the
     * user opened it ([TerminalStart]), so reading a stopped session never starts it.
     */
    val showsTerminal: Boolean = false,
    /**
     * The user just opened it and its engine has not said yet whether it shows its terminal here
     * ([ai.koecode.state.EngineState.isDecidingAgentView]): neither view is drawn.
     */
    val deciding: Boolean = false,
    /** It shows the terminal of a stopped session the user opened it for, which is not running yet: nothing to follow. */
    val terminalStarting: Boolean = false,
    /**
     * Its agent has no terminal of its own (Codex, an ACP agent…): the page is its chat alone, marked «Chat only»
     * where the terminal's button would be. Not for Koe's session nor a shell.
     */
    val chatOnly: Boolean = false,
    /** Its agent, named in the header when it is not Claude Code ([SessionAgent.shown]). */
    val agent: SessionAgent? = null,
    /** Koe's session, whose header wears the fox, as its band in the list does. */
    val isKoe: Boolean = false,
    /** Koe looks after it (`koe_footprint` `koe`): its header wears the 🦊 next to its name. Never Koe's own session. */
    val hasKoeFootprint: Boolean = false,
    /** Its agent's catalogue id, by which its subscription use is kept; null for a shell. */
    val agentId: String? = null,
    val signIn: SignInCard? = null,
    /**
     * «Clear context», «Close session» and «Llévala tú, Koe» / «La llevo yo» of its «⋯» menu: the list's own
     * ([SessionListModel.actions]), for an agent's session (not Koe's) while its engine is connected.
     */
    val dormant: Boolean = false,
    val sessionActions: List<SessionAction> = emptyList(),
    /**
     * «Approve the plan and continue» at the end of the chat ([PlanApproval.card]); null while it does not apply or
     * while the approval is on its way.
     */
    val plan: PlanCard? = null,
    /** The tokens of its conversation in the status line above the chat bar ([TokenUsage.shown]); null hides it. */
    val usage: SessionUsage? = null,
    /**
     * Every agent's subscription use on its engine, its own agent's first ([SubscriptionUse.all]), for the usage
     * sheet; empty while the engine publishes none.
     */
    val subscriptions: List<SubscriptionStatus> = emptyList(),
    /** The messages waiting for the session, the line above the chat bar and its sheet; null hides it. */
    val queue: SessionQueueModel? = null,
) {
    /**
     * The plain «Procesando» line at the end of the chat: a compaction, the engine's own turn, or a turn whose thread has
     * no line of its own yet. Never while a permission waits.
     */
    val processingLine: Boolean
        get() = processing && blocks.none { it is ChatThreadBlock.Permission || (it is ChatThreadBlock.Meta && it.working) }

    /** The use of its own agent's subscription, the indicator under the chat with its warning near the limit; null hides it. */
    val subscription: SubscriptionStatus? get() = subscriptions.firstOrNull { it.agent.id == agentId }

    companion object {
        /** The session's actions its chat's menu offers, in the list's order. */
        private val CHAT_ACTIONS = setOf(SessionAction.Clear, SessionAction.Close, SessionAction.GiveToKoe, SessionAction.TakeFromKoe)

        /**
         * The page of [ref] in [state]; null while its engine or the session is not known. [hasWebPage]: the
         * app keeps a page the session's agent opened (its «Web» entry). [ownView]: what this device opens sessions in
         * ([SessionView.own]), while the engine decides which view it shows. The terminal shows only while there is one; a
         * stopped session's only after the user opened it ([terminalStart]).
         * [approving]: its «Approve the plan and continue» is on its way, so its
         * card is not shown. [hasGitRepository]: its folder holds a repository (the «Git» entry), null while not known.
         */
        fun of(
            state: ClientState,
            ref: SessionRef,
            hasWebPage: Boolean = false,
            ownView: SessionView = SessionView.Chat,
            terminalStart: TerminalStart? = null,
            approving: Boolean = false,
            hasGitRepository: Boolean? = null,
            previous: ChatPageModel? = null,
        ): ChatPageModel? {
            val engine = state.engine(ref.engineId) ?: return null
            val session = engine.state.sessions[ref.sessionId] ?: return null
            val chat = engine.state.chat(ref.sessionId)
            val online = engine.isConnected
            val pending = session.pendingPermission
            val asks = pending?.isQuestion == true
            val question = pending?.question
            val processing = session.isProcessing
            val background = processing && session.isBackgroundTurn
            val agentTerminal = session.hasAgentTerminal
            val stopped = session.status == SessionStatus.Stopped
            val permission = if (pending != null && !asks) {
                PermissionCard.of(pending, canAnswer = engine.canDo(EngineAction.AnswerPermission))
            } else {
                null
            }
            // The user's turn goes on while it waits for the user (a permission, a question): the thread's turn is in
            // course, and its plan stays.
            val working = session.isInTurn && !session.isBackgroundTurn && session.phase != SessionPhase.Compacting
            val unchanged = previous?.takeIf { it.ref == ref && it.entries === chat.entries && it.working == working }
            val hasTerminal = agentTerminal
            val showsTerminal = hasTerminal && !session.needsSignIn && (!stopped || terminalStart != null) &&
                engine.state.showsAgentTerminal(ref.sessionId, opensInTerminal = ownView == SessionView.Terminal)
            return ChatPageModel(
                ref = ref,
                name = session.name,
                engineName = engine.name,
                notice = engine.notice,
                tone = session.tone,
                badge = engine.state.projects[session.projectId]?.let { ProjectBadge.of(it) },
                phase = session.phase,
                block = session.block,
                processing = processing,
                background = background,
                online = online,
                dormant = session.dormant == true,
                entries = chat.entries,
                blocks = unchanged?.blocks ?: run {
                    // A save failure can leave no image references, only the following error.
                    val rows = if (chat.entries.none { it is ChatEntry.User && it.delivery == ChatEntry.Delivery.Discarded }) chat.entries
                    else chat.entries.mapIndexed { index, row ->
                        val next = chat.entries.getOrNull(index + 1) as? ChatEntry.Error
                        val code = next?.error?.message?.code
                        if (row is ChatEntry.User && row.delivery == ChatEntry.Delivery.Discarded && code?.startsWith("session_image_") == true)
                            row.copy(failureCode = code)
                        else row
                    }
                    ChatThread.blocks(rows, working)
                },
                working = working,
                planBar = if (unchanged != null) unchanged.planBar else ThreadPlanBar.of(chat.entries, working),
                folder = session.fullPath,
                usesACPToolTitles = session.provider == AgentProvider.Acp,
                places = ProjectPlace.offered(session, hasWebPage, hasGitRepository),
                projectId = session.projectId,
                hasTerminal = hasTerminal,
                showsTerminal = showsTerminal,
                deciding = hasTerminal && !stopped && engine.state.isDecidingAgentView(ref.sessionId),
                terminalStarting = showsTerminal && (stopped || terminalStart == TerminalStart.Sent),
                chatOnly = session.kind == SessionKind.Agent && !session.isKoe && !agentTerminal,
                agent = SessionAgent.shown(session, engine.state.agentCatalog),
                isKoe = session.isKoe,
                hasKoeFootprint = session.hasKoeFootprint && !session.isKoe,
                sessionActions = if (online && !session.isKoe) {
                    SessionListModel.actions(session).filter { it in CHAT_ACTIONS }
                } else {
                    emptyList()
                },
                plan = if (approving) null else PlanApproval.card(engine, session, chat),
                usage = TokenUsage.shown(engine, session),
                agentId = session.agentId,
                signIn = if (session.needsSignIn) {
                    val catalog = engine.state.agentCatalog
                    SessionAgent.of(session, catalog)?.let { agent ->
                        SignInCard(agent, catalog?.firstOrNull { it.id == agent.id }?.loginCommand, engine.canDo(EngineAction.Start))
                    }
                } else null,
                subscriptions = SubscriptionUse.all(engine, session),
                queue = SessionQueueModel.of(engine, session),
                loaded = chat.loaded,
                hasMoreBefore = chat.hasMoreBefore,
                permission = permission,
                question = when {
                    !asks -> null
                    question == null -> QuestionCard(
                        questionIndex = 0,
                        count = 0,
                        header = null,
                        text = null,
                        options = emptyList(),
                        canAnswer = false,
                        requestId = pending.requestId,
                        canCancel = engine.canDo(EngineAction.AnswerPermission),
                        withKoe = pending.isWithKoe,
                        koeNote = pending.shownKoeNote,
                    )
                    else -> pending.currentQuestion?.let { item ->
                        QuestionCard(
                            questionIndex = question.currentIndex,
                            count = question.questions.size,
                            header = item.header,
                            text = item.question,
                            options = item.options,
                            canAnswer = engine.canDo(EngineAction.AnswerQuestion),
                            requestId = pending.requestId,
                            canCancel = engine.canDo(EngineAction.AnswerPermission),
                            withKoe = pending.isWithKoe,
                            koeNote = pending.shownKoeNote,
                        )
                    }
                },
                imageInput = session.imageInput,
                canCancel = processing && !background && engine.canDo(EngineAction.Cancel),
            )
        }
    }
}

/**
 * The sessions the chat's pager swipes through: the list it was opened from, as on the iPhone
 * (`ContentView.pagerSessionIds`). Always of the opened session's engine, the one the list shows.
 */
sealed interface ChatScope {
    /** Every session of the engine, in «Activas» order (projects, their main session first; loose ones; Koe). */
    data object Running : ChatScope

    /** The sessions of project [projectId], the main one first: it was open in the list. */
    data class Project(val projectId: String) : ChatScope

    /**
     * The sessions of «Lo que te espera» as it was when the chat opened ([sessionIds]), plus the ones that join it
     * after: answering one takes it out of the engine's list, and its page must not go from under the user.
     */
    data class Inbox(val sessionIds: List<String>) : ChatScope {
        /** [sessionIds] with the sessions of [state]'s «Lo que te espera» that were not in it yet, last. */
        fun withArrivals(state: EngineState): Inbox {
            val arrivals = state.alerts.waitingSessionIds.filterNot { it in sessionIds }
            return if (arrivals.isEmpty()) this else Inbox(sessionIds + arrivals)
        }

        /** [sessionId] left behind: out, unless the engine still lists it in «Lo que te espera». */
        fun left(state: EngineState, sessionId: String): Inbox =
            if (sessionId in state.alerts.waitingSessionIds) this else Inbox(sessionIds - sessionId)
    }

    companion object {
        /** The scope of a chat opened from the list: [projectId]'s when one was open, else the inbox frozen now [fromInbox], else every one. */
        fun of(state: ClientState, engineId: String, projectId: String?, fromInbox: Boolean): ChatScope = when {
            projectId != null -> Project(projectId)
            fromInbox -> Inbox(emptyList()).let { inbox -> state.engine(engineId)?.let { inbox.withArrivals(it.state) } ?: inbox }
            else -> Running
        }
    }
}

/**
 * The pages of the chat on [current] (the iPhone's pattern): the sessions of [scope] whose
 * agent is not stopped, plus the ones of [keepStopped] (a stopped session the user entered: its history can be
 * read). A scope that does not hold [current] (a session of another project, or no longer in the inbox)
 * gives way to every session of the engine.
 */
fun chatPages(state: ClientState, current: SessionRef, scope: ChatScope, keepStopped: Set<SessionRef>): List<SessionRef> {
    val engine = state.engine(current.engineId)?.state ?: return emptyList()
    val order = SessionOrder.of(engine)
    val opened = engine.sessions[current.sessionId]
    val sessions = when {
        scope is ChatScope.Project && opened?.projectId == scope.projectId -> order.project(scope.projectId)
        scope is ChatScope.Inbox && current.sessionId in scope.sessionIds -> scope.sessionIds.mapNotNull { engine.sessions[it] }
        else -> order.all
    }
    return sessions
        .map { engine.ref(it.id) to it }
        .filter { (ref, session) -> session.isRunning || ref in keepStopped || (ref == current && session.needsSignIn) }
        .map { it.first }
}

/** What the chat screen shows: the pages and the one on screen. */
data class ChatScreenModel(
    /** The current page and its immediate neighbours. */
    val pages: List<ChatPageModel>,
    /** The session on screen. */
    val current: SessionRef,
    /** Complete pager order, including sessions whose histories are off screen. */
    val refs: List<SessionRef> = pages.map { it.ref },
) {
    val currentPage: ChatPageModel? get() = pages.firstOrNull { it.ref == current }

    /** The index of [current] in [refs]; -1 while it is not known yet (its engine is not connected). */
    val currentIndex: Int get() = refs.indexOf(current)

    /** The session on screen is not known yet: its engine is not connected (a link opened it). */
    val waiting: Boolean get() = currentIndex < 0
}

// --- Tool summaries ----------------------------------------------------------------------------------

/** How tools' inputs and diffs are summarized for their detail: inputs and outputs in short, diffs as text. */
object ToolText {
    /** At most this many input fields. */
    const val MAX_INPUT_FIELDS = 8

    /** At most this many characters per input value. */
    const val MAX_VALUE_CHARS = 240

    /** At most this many diff lines; the rest is counted. */
    const val MAX_DIFF_LINES = 60

    /** The input fields that say best what a call does, in order of preference. */
    private val SUMMARY_KEYS = listOf("command", "file_path", "path", "pattern", "url", "query", "description", "prompt")

    /** One line for the collapsed row: the host's summary, else the most telling input field. */
    fun summary(primaryInfo: String?, input: Map<String, KoeValue>?): String? {
        primaryInfo?.takeIf { it.isNotBlank() }?.let { return firstLine(it) }
        val value = SUMMARY_KEYS.firstNotNullOfOrNull { key -> input?.get(key)?.let(::valueText)?.takeIf { it.isNotBlank() } }
        return value?.let(::firstLine)
    }

    /** The call has a detail to open to: its input, the host's summary of its result, or its diff. */
    fun hasDetail(tool: ChatTool): Boolean =
        !tool.input.isNullOrEmpty() || tool.detail?.secondaryInfo != null || tool.detail?.resultInfo != null || tool.diff != null

    /** The input as `key: value` lines, each value cut to [MAX_VALUE_CHARS]; null when there is none. */
    fun input(input: Map<String, KoeValue>?): String? {
        if (input.isNullOrEmpty()) return null
        return input.entries.take(MAX_INPUT_FIELDS).joinToString("\n") { (key, value) ->
            "$key: ${cut(valueText(value), MAX_VALUE_CHARS)}"
        }
    }

    /**
     * The diff as unified-diff text (hunk headers and their lines), at most [MAX_DIFF_LINES] lines.
     * Returns the text and how many lines were left out.
     */
    fun diff(diff: Diff): Pair<String, Int> {
        val lines = diff.hunks.flatMap { hunk ->
            listOf(hunk.header) + hunk.lines
        }
        return lines.take(MAX_DIFF_LINES).joinToString("\n") to (lines.size - MAX_DIFF_LINES).coerceAtLeast(0)
    }

    /** A free value as short text: strings as they are, the rest as compact JSON-like text. */
    fun valueText(value: KoeValue): String = when (value) {
        is KoeValue.Str -> value.value
        KoeValue.Nil -> "null"
        is KoeValue.Bool -> value.value.toString()
        is KoeValue.Int -> value.value.toString()
        is KoeValue.UInt -> value.value.toString()
        is KoeValue.Double -> value.value.toString()
        is KoeValue.Bin -> "<${value.value.size} B>"
        is KoeValue.Arr -> value.value.joinToString(", ", "[", "]") { valueText(it) }
        is KoeValue.Obj -> value.value.entries.joinToString(", ", "{", "}") { (k, v) -> "$k: ${valueText(v)}" }
    }

    // Not messageOneLine: an input is no markdown (a command keeps its backticks, `-` and `#`), so only its
    // first line is shown, as it is.
    private fun firstLine(text: String): String = cut(text.lineSequence().firstOrNull { it.isNotBlank() }?.trim() ?: "", MAX_VALUE_CHARS)

    private fun cut(text: String, max: Int): String = if (text.length <= max) text else text.take(max - 1) + "…"
}

/**
 * The mark of a tool call the engine approved on its own (`ChatTool.approval`): automatically, or by
 * an earlier «Permitir siempre». Such a call has no permission card, and the voice does not announce it: only the
 * permissions the user answers are cards. A value this app does not know is still an automatic approval.
 */
internal enum class ToolApprovalMark(@StringRes val description: Int) {
    Auto(R.string.tool_approved_automatically),
    Always(R.string.tool_approved_always),
    ;

    companion object {
        /** [tool]'s mark; null when it needed no permission or the user answered its card. */
        fun of(tool: ChatTool): ToolApprovalMark? = when (tool.approval) {
            null -> null
            ToolApproval.Always -> Always
            else -> Auto
        }
    }
}

/**
 * Why the agent's automatic mode blocked [tool] (`ChatTool.denial_reason`), verbatim as the engine kept it, as the
 * iPhone's: only for a denied call, and null when absent or blank, so such a row stays as before.
 */
internal fun toolDenialReason(tool: ChatTool): String? =
    tool.denialReason?.takeIf { tool.state == ChatToolState.Denied && it.isNotBlank() }

/**
 * The mark under a prompt (as on the iPhone): a clock while it goes out, one check
 * once the engine has it, two blue ones once the agent took it. Android also tells a prompt waiting for the
 * engine to come back ([Queued], still the clock) and one that could not go ([Failed], with its retry).
 */
internal enum class DeliveryMark(@StringRes val description: Int) {
    Sending(R.string.delivery_sending),
    Queued(R.string.delivery_queued),
    Received(R.string.delivery_received),
    Delivered(R.string.delivery_delivered),
    Failed(R.string.message_not_sent),

    /** Cancelled before the agent saw it: a grey bubble and «Cancelado» (Android's; the Mac has no such mark yet). */
    Discarded(R.string.message_cancelled),
    ;

    companion object {
        fun of(delivery: ChatEntry.Delivery, online: Boolean): DeliveryMark = when (delivery) {
            ChatEntry.Delivery.Sending -> if (online) Sending else Queued
            ChatEntry.Delivery.Received -> Received
            ChatEntry.Delivery.Delivered -> Delivered
            ChatEntry.Delivery.Failed -> Failed
            ChatEntry.Delivery.Discarded -> Discarded
        }
    }
}

/**
 * «Abrir en Archivos»: the one way the chat opens a file, the Files viewer's own route ([FilesRoute] with `file`), as
 * the Files screen opens one. KoeWire gives a path inside the session's folder relative to it: it is joined to the
 * session's [folder]. An absolute path, or a session whose folder is not known, opens nothing (and shows no button).
 */
internal object ThreadFileOpener {
    fun route(ref: SessionRef, folder: String, path: String, line: Long? = null): FilesRoute? {
        val relative = ThreadFormat.projectPath(path) ?: return null
        val root = folder.replace('\\', '/')
        val windows = root.startsWith("//") || Regex("^[A-Za-z]:/").containsMatchIn(root)
        if (!windows && !folder.startsWith('/')) return null
        if ('\u0000' in folder || root.split('/').any { it == ".." || it == "." }) return null
        if (root.startsWith("//") && root.drop(2).split('/').takeWhile { it.isNotBlank() }.size < 2) return null
        val joined = folder.trimEnd('/', '\\') + "/" + relative
        return FilesRoute(
            ref.engineId, ref.sessionId, if (windows) joined.replace('/', '\\') else joined,
            file = true, line = line?.takeIf { it in 1..Int.MAX_VALUE.toLong() }?.toInt(),
        )
    }
}

/** The chronological list and its indices exclude the working line when the last card draws it. */
internal class ThreadList(blocks: List<ChatThreadBlock>) {
    private val footer = (blocks.lastOrNull() as? ChatThreadBlock.Meta)
        ?.takeIf { it.working && blocks.getOrNull(blocks.lastIndex - 1) is ChatThreadBlock.Steps }
    val entries = if (footer == null) blocks else blocks.subList(0, blocks.lastIndex)

    fun footerFor(block: ChatThreadBlock) = footer?.takeIf { block === entries.last() }
}

internal val Session.needsSignIn: Boolean
    get() = status == SessionStatus.Stopped && block?.reason == SessionBlockReason.Credentials

data class SignInCard(val agent: SessionAgent, val command: String?, val canRetry: Boolean)
