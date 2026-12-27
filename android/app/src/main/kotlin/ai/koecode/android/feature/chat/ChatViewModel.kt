// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.feature.common.ChatWatcher
import ai.koecode.android.feature.common.HeldListLoader
import ai.koecode.android.feature.common.SessionViewModel
import ai.koecode.android.feature.sessions.SessionAction
import ai.koecode.android.notifications.saysAlreadyAnswered
import ai.koecode.koewire.GitReposParams
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.PermissionOption
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientDispatcher
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.EngineState
import ai.koecode.state.EngineView
import ai.koecode.state.HeldList
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionQueueRef
import ai.koecode.state.SessionRef
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.isProcessing
import ai.koecode.state.isRunning
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.shareIn
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** The actions the chat sends: [ClientDispatcher] in the app, a fake in the tests. */
interface ChatActions : ChatWatcher {
    /** Sends a prompt; its `message_id`, or null when nothing was sent. */
    fun send(ref: SessionRef, text: String): String?
    fun imageInput(ref: SessionRef): Boolean? = null
    fun sendImages(ref: SessionRef, text: String, images: List<ai.koecode.koewire.PromptImage>, voice: ai.koecode.koewire.VoiceOptions?): String? = null
    fun frameLimit(ref: SessionRef): Long = 1048576
    suspend fun image(ref: SessionRef, id: String): ai.koecode.koewire.ChatImageResult? = null

    /** Sends a failed prompt again. */
    fun retry(ref: SessionRef, messageId: String): Boolean

    suspend fun cancel(ref: SessionRef): ActionResult<Unit>
    suspend fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision): ActionResult<Unit>

    /**
     * A button of the permission card in the thread: [option] with its kind's decision and its `option_id`
     * ([ClientDispatcher.answerPermission]).
     */
    suspend fun answerPermission(ref: SessionRef, requestId: String, option: PermissionOption): ActionResult<Unit> =
        answerPermission(ref, requestId, PermissionDecision.of(option.kind))
    suspend fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Long): ActionResult<Unit>

    /** Restarts the session with an empty context (`session.clear`). */
    suspend fun clear(ref: SessionRef): ActionResult<Unit>

    /** Stops the session's agent (`session.close`). */
    suspend fun close(ref: SessionRef): ActionResult<Unit>

    /** Starts a stopped session's agent (`session.start`): the user opened its terminal. */
    suspend fun start(ref: SessionRef, ifOpen: Boolean? = null): ActionResult<Unit>

    /** The Chat/Terminal button of [ref]'s agent ([ClientDispatcher.chooseAgentTerminal]): the chat releases it. */
    suspend fun chooseAgentTerminal(ref: SessionRef, terminal: Boolean): ActionResult<Unit>

    /** [ref]'s Chat/Terminal choice not confirmed is dropped ([ClientDispatcher.forgetAgentTerminalChoice]). */
    fun forgetAgentTerminalChoice(ref: SessionRef)

    /** This device shows [ref] and opens sessions in [view] (`session.open_view`). */
    suspend fun openView(ref: SessionRef, view: SessionView): ActionResult<Unit>

    /** «Llévala tú, Koe» ([koe] true) or «La llevo yo» (`session.set_koe_footprint`). */
    suspend fun setKoeFootprint(ref: SessionRef, koe: Boolean): ActionResult<Unit>

    /** Switches the session's permission mode, and with [continueWork] tells it to go on (`session.set_permission_mode`). */
    suspend fun setPermissionMode(ref: SessionRef, mode: PermissionMode, continueWork: Boolean): ActionResult<Unit>

    /** The engine's agent catalogue (`agents.list`): what each agent's default mode is. */
    suspend fun loadAgents(engineId: String): ActionResult<Unit>

    /** The newest page of the chat (`chat.history`). */
    suspend fun openChat(ref: SessionRef): ActionResult<Unit>

    /** Loads a list the chat shows into the state: the waiting messages of the session on screen ([SessionQueueRef]). */
    suspend fun loadList(engineId: String, list: HeldList<*, *>): ActionResult<Unit>

    /** The page before the oldest one held (`chat.history {before}`). */
    suspend fun loadOlder(ref: SessionRef): ActionResult<Unit>

    /** An item of the chat with its whole input (`chat.item`). */
    suspend fun loadWholeItem(ref: SessionRef, itemId: String): ActionResult<Unit>

    /** The engine's subscription meter, the agents asked again (`agents.subscription_usage {refresh}`). */
    suspend fun refreshSubscriptionUsage(engineId: String): ActionResult<Unit>

    /** Whether the session's folder holds a Git repository (`git.repos`); null when the engine did not answer. */
    suspend fun hasGitRepository(ref: SessionRef): Boolean?

    companion object {
        fun of(dispatcher: ClientDispatcher): ChatActions = object : ChatActions {
            override fun send(ref: SessionRef, text: String) = dispatcher.send(ref, text)
            override fun imageInput(ref: SessionRef) = dispatcher.imageInput(ref)
            override fun sendImages(ref: SessionRef, text: String, images: List<ai.koecode.koewire.PromptImage>, voice: ai.koecode.koewire.VoiceOptions?) =
                dispatcher.send(ref, text, voice, images)
            override fun frameLimit(ref: SessionRef) = dispatcher.frameLimit(ref)
            override suspend fun image(ref: SessionRef, id: String) = dispatcher.image(ref, id)
            override fun retry(ref: SessionRef, messageId: String) = dispatcher.retry(ref, messageId)
            override suspend fun cancel(ref: SessionRef) = dispatcher.cancel(ref)
            override suspend fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision) =
                dispatcher.answerPermission(ref, requestId, decision)
            override suspend fun answerPermission(ref: SessionRef, requestId: String, option: PermissionOption) =
                dispatcher.answerPermission(ref, requestId, option)
            override suspend fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Long) =
                dispatcher.answerQuestion(ref, requestId, questionIndex, optionIndex)
            override suspend fun clear(ref: SessionRef) = dispatcher.clear(ref)
            override suspend fun close(ref: SessionRef) = dispatcher.close(ref)
            override suspend fun start(ref: SessionRef, ifOpen: Boolean?) = dispatcher.start(ref, ifOpen)
            override suspend fun chooseAgentTerminal(ref: SessionRef, terminal: Boolean) = dispatcher.chooseAgentTerminal(ref, terminal)
            override fun forgetAgentTerminalChoice(ref: SessionRef) = dispatcher.forgetAgentTerminalChoice(ref)
            override suspend fun openView(ref: SessionRef, view: SessionView) = dispatcher.openView(ref, view.wire)
            override suspend fun setKoeFootprint(ref: SessionRef, koe: Boolean) = dispatcher.setKoeFootprint(ref, koe)
            override suspend fun setPermissionMode(ref: SessionRef, mode: PermissionMode, continueWork: Boolean) =
                dispatcher.setPermissionMode(ref, mode, continueWork)
            override suspend fun loadAgents(engineId: String) = dispatcher.loadList(engineId, AgentCatalogRef)
            override suspend fun openChat(ref: SessionRef) = dispatcher.openChat(ref)
            override suspend fun loadList(engineId: String, list: HeldList<*, *>) = dispatcher.loadList(engineId, list)
            override suspend fun loadOlder(ref: SessionRef) = dispatcher.loadOlder(ref)
            override suspend fun loadWholeItem(ref: SessionRef, itemId: String) = dispatcher.loadWholeItem(ref, itemId)
            override suspend fun refreshSubscriptionUsage(engineId: String) = dispatcher.refreshSubscriptionUsage(engineId)
            override suspend fun hasGitRepository(ref: SessionRef): Boolean? =
                (dispatcher.request(ref.engineId, RpcMethods.GitRepos, GitReposParams(sessionId = ref.sessionId)) as? ActionResult.Done)
                    ?.value?.repos?.isNotEmpty()
            override suspend fun watch(visible: Set<SessionRef>) = dispatcher.watch(visible)
        }
    }
}

/**
 * The chat: the open sessions of the list it was opened from ([scope]) as pages ([model]), the one on screen first
 * ([opened], then [select]). Each page's history is loaded when it shows (once per connection), and
 * older pages on demand. When the session on screen is closed (its agent stopped, or the session
 * removed) [closed] fires and the screen goes back to the list.
 */
class ChatViewModel(
    private val client: StateFlow<ClientState>,
    private val actions: ChatActions,
    opened: SessionRef,
    /** The sessions the pager swipes through: the list the chat was opened from. */
    scope: ChatScope = ChatScope.Running,
    /** The sessions the app keeps a web page for ([ai.koecode.android.web.WebPages]): their «Web» entry. */
    webPages: Flow<Set<SessionRef>> = flowOf(emptySet()),
    /** The Terminal buttons whose terminal has not opened yet: the app's, shared with the chat's terminals. */
    private val takes: AgentTerminalTakes = AgentTerminalTakes(),
    /** What this device opens sessions in ([SessionView.own]), read when it is needed. */
    private val ownView: suspend () -> SessionView = { SessionView.Chat },
    /**
     * The user opened [opened] (from the list, a link, a notice): it becomes the session on screen, and the engine is
     * told ([showing]). False for a chat the system brings back as it was (the app started again).
     */
    openedByUser: Boolean = true,
    private val pictureStore: PictureStore? = null,
    modelDispatcher: CoroutineDispatcher = Dispatchers.Default,
) : SessionViewModel(actions) {

    private val current = MutableStateFlow(opened)

    private val within = MutableStateFlow(scope)

    /** Stopped sessions shown anyway: the one entered from the list while stopped (its history can be read). */
    private val keepStopped = MutableStateFlow<Set<SessionRef>>(emptySet())

    /** Stopped sessions whose terminal the user opened, until they run ([TerminalStart]). */
    private val terminalStarts = MutableStateFlow<Map<SessionRef, TerminalStart>>(emptyMap())

    /** Sessions whose «Approve the plan and continue» is on its way: their card is hidden meanwhile. */
    private val approving = MutableStateFlow<Set<SessionRef>>(emptySet())

    /** Whether each session's folder holds a Git repository, as its engine answered (its «Git» entry). */
    private val repositories = MutableStateFlow<Map<SessionRef, Boolean>>(emptyMap())

    /** Sessions whose repository was asked for. */
    private val repositoriesAsked = HashSet<SessionRef>()

    /** Sessions whose newest page was asked for while their engine was connected. */
    private val requested = HashSet<SessionRef>()

    /** Sessions with a `chat.history {before}` in flight. */
    private val loadingOlder = HashSet<SessionRef>()

    /**
     * Per engine, the loader of the waiting messages of the session on screen (`session.queue`, then its
     * `session.queue_changed` events): read when it shows and when its engine comes back, never polled.
     */
    private val queueLoaders = HashMap<String, HeldListLoader>()

    /** The session on screen was seen among the pages (a link may open it before its engine connects). */
    private var currentSeen = false

    /**
     * The pages, and what the state they were made from settles: the sessions kept while stopped that run in it, and
     * the terminals' starts answered whose session runs in it. Pruned from that same state, never from a newer one
     * the pages have not seen yet, which would drop a session from them before they see it run.
     */
    private class Pages(
        val state: ClientState,
        val current: SessionRef,
        val scope: ChatScope,
        val keep: Set<SessionRef>,
        starts: Map<SessionRef, TerminalStart>,
        previous: Pages?,
    ) {
        private val engine = state.engine(current.engineId)?.state
        // Chat deltas leave the ordered session and project maps in place.
        val refs: List<SessionRef> = if (previous != null && previous.current == current && previous.scope == scope &&
            previous.keep == keep && previous.engine?.sessions === engine?.sessions &&
            previous.engine?.projects === engine?.projects
        ) previous.refs else chatPages(state, current, scope, keep)

        val runningKept = keep.filterTo(HashSet()) { state.session(it).runs }
        val startedTerminals = starts.filter { (it, start) -> start == TerminalStart.Answered && state.session(it).runs }.keys
    }

    private val pages = flow {
        var previous: Pages? = null
        combine(client, current, within, keepStopped, terminalStarts) { state, ref, scope, keep, starts ->
            Pages(state, ref, scope, keep, starts, previous).also { previous = it }
        }.collect { emit(it) }
    }.flowOn(modelDispatcher).shareIn(viewModelScope, SharingStarted.Eagerly, replay = 1)

    /** The actions on their way and what the pages learnt, apart from the engine's state. */
    private data class Choices(
        val starts: Map<SessionRef, TerminalStart>,
        val approving: Set<SessionRef>,
        val repositories: Map<SessionRef, Boolean>,
    )

    private val choices = combine(terminalStarts, approving, repositories) { starts, approvals, repos -> Choices(starts, approvals, repos) }

    private data class PageInput(
        val engine: EngineView,
        val ref: SessionRef,
        val web: Boolean,
        val opening: SessionView,
        val start: TerminalStart?,
        val approving: Boolean,
        val repository: Boolean?,
    ) {
        fun render(previous: ChatPageModel?) = checkNotNull(ChatPageModel.of(
            ClientState(listOf(engine)), ref, web, opening, start, approving, repository, previous,
        ))
    }

    // Only the inputs read by a page cross this boundary. In particular a sibling's
    // history, permissions, queue and terminal choice cannot invalidate this page.
    private fun EngineView.forPage(id: String): EngineView {
        val session = state.sessions.getValue(id)
        val project = state.projects[session.projectId]
        return copy(state = EngineState(
            engineId = engineId,
            sessions = mapOf(id to session),
            projects = if (project == null) emptyMap() else mapOf(project.id to project),
            chats = mapOf(id to state.chat(id)),
            capabilities = state.capabilities,
            agentCatalog = state.agentCatalog,
            subscription = state.subscription,
            queues = state.queues[id]?.let { mapOf(id to it) }.orEmpty(),
            terminalDevice = state.terminalDevice,
            agentTerminalChoices = state.agentTerminalChoices[id]?.let { mapOf(id to it) }.orEmpty(),
            openingViews = if (id in state.openingViews) setOf(id) else emptySet(),
        ))
    }

    val model: StateFlow<ChatScreenModel> = flow {
        var previous = emptyMap<SessionRef, Pair<PageInput, ChatPageModel>>()
        combine(pages, webPages, choices) { pages, web, choices ->
            val opening = ownView()
            val index = pages.refs.indexOf(pages.current)
            val window = if (index < 0) emptyList() else pages.refs.subList(
                maxOf(0, index - 1), minOf(pages.refs.size, index + 2),
            )
            previous = window.associateWith { ref ->
                val engine = checkNotNull(pages.state.engine(ref.engineId))
                val input = PageInput(
                    engine.forPage(ref.sessionId), ref, ref in web, opening, choices.starts[ref],
                    ref in choices.approving, choices.repositories[ref],
                )
                val old = previous[ref]
                if (old != null && old.first == input) old else input to input.render(old?.second)
            }
            ChatScreenModel(previous.values.map { it.second }, pages.current, pages.refs)
        }.collect { emit(it) }
    }.flowOn(modelDispatcher).stateIn(viewModelScope, SharingStarted.Eagerly, ChatScreenModel(emptyList(), opened))

    private val _closed = MutableStateFlow(false)

    /** The user closed the session on screen from its menu: back to the list, whatever the pages do meanwhile. */
    private var closedHere = false

    /**
     * The session on screen was closed or removed: back to the list. A state, not an event: a chat under
     * another screen (Git, a terminal) when its agent stops (an engine restart stops them all) goes back
     * when it shows again, instead of waiting for a session that is no longer a page. It turns false if
     * the session runs again first.
     */
    val closed: StateFlow<Boolean> = _closed.asStateFlow()

    init {
        if (openedByUser) showing(opened)
        keepIfStopped(opened)
        followQueue(opened.engineId)
        // A session that starts waiting while the chat is open from «Te necesitan» joins its pages.
        if (scope is ChatScope.Inbox) {
            viewModelScope.launch {
                client.collect { state ->
                    val inbox = within.value as? ChatScope.Inbox ?: return@collect
                    state.engine(opened.engineId)?.let { within.value = inbox.withArrivals(it.state) }
                }
            }
        }
        // An approval that went through is over once its session leaves `plan` or starts working on it.
        viewModelScope.launch {
            client.collect { state ->
                val over = approving.value.filterTo(HashSet()) { ref -> state.session(ref)?.waitsForApproval != true }
                if (over.isNotEmpty()) approving.value -= over
            }
        }
        viewModelScope.launch {
            pages.collect { pages ->
                // A session kept while stopped that runs is a page anyway: if it stops again, it is closed.
                if (pages.runningKept.isNotEmpty()) keepStopped.update { it - pages.runningKept }
                // A terminal's start answered and its session running: an ordinary terminal from now on.
                if (pages.startedTerminals.isNotEmpty()) terminalStarts.update { it - pages.startedTerminals }
            }
        }
        viewModelScope.launch {
            model.collect { screen ->
                if (screen.current != current.value) return@collect
                val page = screen.currentPage
                when {
                    page != null -> {
                        currentSeen = true
                        if (!closedHere) _closed.value = false
                    }
                    currentSeen -> {
                        currentSeen = false
                        _closed.value = true
                    }
                }
                // An engine that drops loads its pages again when it comes back.
                if (page?.online == false) requested.removeAll { it.engineId == page.ref.engineId }
                if (page != null) load(page)
            }
        }
    }

    fun wakeVisible(ref: SessionRef) {
        viewModelScope.launch { actions.start(ref, ifOpen = true) }
    }

    /** The page on screen changed to [ref] (a swipe). */
    fun select(ref: SessionRef) {
        val previous = current.value
        if (previous == ref) return
        keepIfStopped(ref)
        followQueue(ref.engineId)
        // An answered session of «Te necesitan» goes once the user leaves it (while on it, it stays).
        (within.value as? ChatScope.Inbox)?.let { inbox ->
            client.value.engine(previous.engineId)?.let { within.value = inbox.left(it.state, previous.sessionId) }
        }
        current.value = ref
        showing(ref)
    }

    /**
     * The top bar's button: [ref]'s page shows its agent's terminal, or its chat again. Opening a stopped session's
     * terminal is the one action that starts it (`session.start`), as on the iPhone; its terminal is subscribed once
     * the start is answered and it runs. A start that fails goes back to the chat and says why, unless the session
     * runs anyway (another device started it meanwhile).
     */
    fun toggleTerminal(ref: SessionRef) {
        val page = model.value.pages.firstOrNull { it.ref == ref } ?: return
        if (page.showsTerminal) {
            terminalStarts.update { it - ref }
            takes.drop(ref)
            act({ actions.chooseAgentTerminal(ref, terminal = false) }) { result ->
                // Not let go: the page follows the engine again. Without the release (no connection), only
                // this device's view changes.
                if (result is ActionResult.Failed) {
                    actions.forgetAgentTerminalChoice(ref)
                    report(result)
                }
            }
            return
        }
        takes.take(ref)
        act({ actions.chooseAgentTerminal(ref, terminal = true) })
        if (client.value.session(ref).runs || ref in terminalStarts.value) return
        terminalStarts.update { it + (ref to TerminalStart.Sent) }
        act({ actions.start(ref) }) { result ->
            when {
                ref !in terminalStarts.value -> Unit
                result is ActionResult.Done || client.value.session(ref).runs -> terminalStarts.update { it + (ref to TerminalStart.Answered) }
                else -> {
                    terminalStarts.update { it - ref }
                    takes.drop(ref)
                    actions.forgetAgentTerminalChoice(ref)
                    report(result)
                }
            }
        }
    }

    /**
     * [ref]'s terminal ended (`terminal.closed`, its agent stopped): the page shows its chat while the session is
     * stopped. Where the terminal is open stays as it was: when the agent starts again, its terminal shows on the
     * device whose it is.
     */
    fun terminalClosed(ref: SessionRef) {
        terminalStarts.update { it - ref }
        actions.forgetAgentTerminalChoice(ref)
    }

    /**
     * The user changed the session on screen to [ref]: `session.open_view` with this device's own view, and the engine
     * decides whether its terminal comes here (the view its user last chose here, else
     * this one). Only then: not when its engine comes back nor when a screen over the chat closes. Once: with its engine
     * not connected nothing is sent, now or later; a failure changes nothing.
     */
    private fun showing(ref: SessionRef) {
        if (client.value.engine(ref.engineId)?.canDo(EngineAction.OpenView) != true) return
        viewModelScope.launch { actions.openView(ref, ownView()) }
    }

    /** Loads an item of [ref]'s chat with its whole input; false when it could not (what shows it says so). */
    suspend fun loadWholeItem(ref: SessionRef, itemId: String): Boolean = actions.loadWholeItem(ref, itemId) is ActionResult.Done

    /** Loads the page before the oldest one held, once at a time. */
    fun loadOlder(ref: SessionRef) {
        if (!loadingOlder.add(ref)) return
        act({ actions.loadOlder(ref) }) { result ->
            loadingOlder -= ref
            report(result)
        }
    }

    /**
     * [ref]'s usage detail opened: when it shows the subscription, its engine asks the agents again, and their new
     * figures reach the open detail. Only a failure is told.
     */
    fun openedUsage(ref: SessionRef) {
        if (model.value.pages.firstOrNull { it.ref == ref }?.subscriptions.isNullOrEmpty()) return
        act({ actions.refreshSubscriptionUsage(ref.engineId) }) { result -> if (result is ActionResult.Failed) report(result) }
    }

    /** Sends [text] to [ref]; false when nothing was sent (the field keeps its text). */
    private val pictures by lazy { pictureStore ?: PictureStore(actions, viewModelScope) }
    fun pictures(ref: SessionRef) = pictures.get(ref)

    fun send(ref: SessionRef, text: String): Boolean {
        val prompt = ChatBarRules.sendable(text) ?: return false
        val sent = actions.send(ref, prompt) != null
        if (!sent) report(ActionProblem.Unavailable)
        return sent
    }

    fun retry(ref: SessionRef, messageId: String) {
        if (!actions.retry(ref, messageId)) report(ActionProblem.Failed())
    }

    fun cancel(ref: SessionRef) {
        act({ actions.cancel(ref) })
    }

    /** Answers [ref]'s permission [requestId]; whether the engine took it, as every card's answer here. */
    fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision): Deferred<Boolean> =
        answer { actions.answerPermission(ref, requestId, decision) }

    /** A button of the permission card in the thread. */
    fun answerPermission(ref: SessionRef, requestId: String, option: PermissionOption): Deferred<Boolean> =
        answer { actions.answerPermission(ref, requestId, option) }

    fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Int): Deferred<Boolean> =
        answer { actions.answerQuestion(ref, requestId, questionIndex, optionIndex.toLong()) }

    /** Sends a card's answer and says what went wrong; nothing when it was already answered elsewhere, as from a notification. */
    private fun answer(call: suspend () -> ActionResult<Unit>): Deferred<Boolean> = viewModelScope.async {
        val result = call()
        if (!(result is ActionResult.Failed && result.error.saysAlreadyAnswered)) report(result)
        result is ActionResult.Done
    }

    /** The question card's «Cancel»: declines the question (`permission.answer` deny), as iOS's. */
    fun cancelQuestion(ref: SessionRef, requestId: String) = answerPermission(ref, requestId, PermissionDecision.Deny)

    private val retrying = mutableSetOf<SessionRef>()

    fun retryStart(ref: SessionRef) {
        if (client.value.session(ref)?.needsSignIn != true || !retrying.add(ref)) return
        act({ actions.start(ref) }) { result ->
            retrying.remove(ref)
            if (result !is ActionResult.Done) report(result)
        }
    }

    /**
     * «Clear context», «Close session», «Llévala tú, Koe» or «La llevo yo» of the chat's menu, as the list's (no
     * confirmation there either). Once the session on screen is closed, the chat goes back to the list. The 🦊 changes
     * only when the engine publishes it.
     */
    fun perform(ref: SessionRef, action: SessionAction) {
        when (action) {
            SessionAction.Clear -> act({ actions.clear(ref) })
            SessionAction.Close -> act({ actions.close(ref) }) { result ->
                if (result is ActionResult.Done && ref == current.value) {
                    closedHere = true
                    _closed.value = true
                } else {
                    report(result)
                }
            }
            SessionAction.GiveToKoe -> act({ actions.setKoeFootprint(ref, koe = true) })
            SessionAction.TakeFromKoe -> act({ actions.setKoeFootprint(ref, koe = false) })
            else -> Unit
        }
    }

    /**
     * The plan card's «Approve the plan and continue»: [ref] switches to its agent's default mode (or `default`) and
     * goes on. The card goes meanwhile; if the engine refuses, its reason shows and the card comes back while the
     * session is still in `plan` and idle. A refusal once the session left `plan` (another press or another device
     * got there first) is no error.
     */
    fun approvePlan(ref: SessionRef) {
        if (ref in approving.value) return
        approving.value += ref
        act({
            if (client.value.engine(ref.engineId)?.let { it.state.agentCatalog == null && it.canDo(EngineAction.ListAgents) } == true) {
                actions.loadAgents(ref.engineId)
            }
            val engine = client.value.engine(ref.engineId)
            val session = engine?.state?.sessions?.get(ref.sessionId)
            val mode = session?.let { PlanApproval.targetMode(it, engine.state.agentCatalog) } ?: PermissionMode.Default
            actions.setPermissionMode(ref, mode, continueWork = true)
        }) { result ->
            if (result is ActionResult.Done) return@act
            approving.value -= ref
            if (client.value.session(ref)?.permissionMode == PermissionMode.Plan) report(result)
        }
    }

    private fun load(page: ChatPageModel) {
        lookUpRepository(page)
        if (page.loaded || !page.online || !requested.add(page.ref)) return
        act({ actions.openChat(page.ref) }) { result ->
            if (result is ActionResult.Failed) report(result)
            // Failed: asked again when the engine comes back (not on every change meanwhile).
            if (result is ActionResult.NotConnected) requested -= page.ref
        }
    }

    /** Asks once whether the page's folder holds a repository; asked again after an engine that did not answer. */
    private fun lookUpRepository(page: ChatPageModel) {
        if (!page.online || !repositoriesAsked.add(page.ref)) return
        viewModelScope.launch {
            val found = actions.hasGitRepository(page.ref)
            if (found == null) repositoriesAsked -= page.ref else repositories.update { it + (page.ref to found) }
        }
    }

    /** The queue of the session on screen, while it is one of [engineId]'s, is held in the state ([SessionQueueRef]). */
    private fun followQueue(engineId: String) {
        if (engineId in queueLoaders) return
        queueLoaders[engineId] = HeldListLoader(client, engineId, viewModelScope, actions::loadList).apply {
            followAll(combine(current, client) { ref, state ->
                if (ref.engineId != engineId) emptyList() else listOfNotNull(
                    SessionQueueRef(ref.sessionId),
                    AgentCatalogRef.takeIf { state.session(ref)?.needsSignIn == true },
                )
            })
        }
    }

    private fun keepIfStopped(ref: SessionRef) {
        val session = client.value.session(ref)
        // Not known yet (a link, before its engine connects): kept until it is, in case it is stopped.
        if (session?.isRunning != true) keepStopped.value += ref
    }
}

/** Its agent's process is not stopped: its terminal can be subscribed. */
private val Session?.runs: Boolean
    get() = this != null && status != SessionStatus.Stopped

/** Still where an approval of its plan leaves it: in `plan`, and not working on it yet. */
private val Session.waitsForApproval: Boolean
    get() = permissionMode == PermissionMode.Plan && !isProcessing
