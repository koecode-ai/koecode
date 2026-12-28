// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.feature.common.ChatWatcher
import ai.koecode.android.feature.common.HeldListLoader
import ai.koecode.android.feature.common.SessionViewModel
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.android.settings.SessionListPrefs
import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.NetworkKind
import ai.koecode.koewire.DecisionAnswerParams
import ai.koecode.koewire.DecisionPauseParams
import ai.koecode.koewire.KoeEnsureParams
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.ProjectMainSession
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientDispatcher
import ai.koecode.state.CreationId
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.EngineStatus
import ai.koecode.state.HeldList
import ai.koecode.state.SessionRef
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.agents.AgentSettingsRef
import ai.koecode.state.agents.StartingAgentsRef
import ai.koecode.state.processes.ProcessScopeRef
import androidx.annotation.StringRes
import androidx.compose.ui.graphics.ImageBitmap
import androidx.lifecycle.viewModelScope
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.shareIn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/** The session actions the list sends: [ClientDispatcher] in the app, a fake in the tests. */
interface SessionActions : ChatWatcher {
    suspend fun start(ref: SessionRef): ActionResult<Unit>
    suspend fun close(ref: SessionRef): ActionResult<Unit>
    suspend fun clear(ref: SessionRef): ActionResult<Unit>
    suspend fun dismiss(ref: SessionRef): ActionResult<Unit>
    suspend fun delete(ref: SessionRef): ActionResult<Unit>

    /** «Llévala tú, Koe» ([koe] true) or «La llevo yo» (`session.set_koe_footprint`). */
    suspend fun setKoeFootprint(ref: SessionRef, koe: Boolean): ActionResult<Unit>
    /**
     * A new session [id] ([CreationId], `session.create`); [agent] is the catalogue's id, null for the engine's default agent; [cwd] its
     * folder relative to the project's root, null the root.
     */
    suspend fun create(engineId: String, id: String, projectId: String, name: String?, agent: String?, cwd: String?): ActionResult<SessionRef>

    /**
     * A new project [id] ([CreationId]) with root [root] and its main session [mainSession], made together by the
     * engine (`project.create`); the main session's address.
     */
    suspend fun createProject(engineId: String, id: String, name: String, root: String, mainSession: ProjectMainSession): ActionResult<SessionRef>

    /** Loads the newest page of [ref]'s chat (`chat.history`): its last message, for the row. */
    suspend fun loadChat(ref: SessionRef): ActionResult<Unit>

    /** Loads [engineId]'s sessions and projects again (`session.list`, `project.list`): the list pulled to refresh. */
    suspend fun refresh(engineId: String): ActionResult<Unit>

    /** Loads [list] into [engineId]'s state (a project's plans, for its cards; its processes, for its icon); its events keep it. */
    suspend fun loadList(engineId: String, list: HeldList<*, *>): ActionResult<Unit>

    /** Calls [method] on [engineId] (an inbox item's answer, Koe's mode); its result reaches the state as the engine's event. */
    suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(engineId: String, method: RpcMethod<P, R>, params: P): ActionResult<R>

    companion object {
        fun of(dispatcher: ClientDispatcher): SessionActions = object : SessionActions {
            override suspend fun start(ref: SessionRef) = dispatcher.start(ref)
            override suspend fun close(ref: SessionRef) = dispatcher.close(ref)
            override suspend fun clear(ref: SessionRef) = dispatcher.clear(ref)
            override suspend fun dismiss(ref: SessionRef) = dispatcher.dismiss(ref)
            override suspend fun delete(ref: SessionRef) = dispatcher.delete(ref)
            override suspend fun setKoeFootprint(ref: SessionRef, koe: Boolean) = dispatcher.setKoeFootprint(ref, koe)
            override suspend fun create(engineId: String, id: String, projectId: String, name: String?, agent: String?, cwd: String?) =
                dispatcher.create(engineId, projectId, name, agent, cwd, id)
            override suspend fun createProject(engineId: String, id: String, name: String, root: String, mainSession: ProjectMainSession) =
                dispatcher.createProject(engineId, name, root, mainSession, id)
            override suspend fun watch(visible: Set<SessionRef>) = dispatcher.watch(visible)
            override suspend fun loadChat(ref: SessionRef) = dispatcher.openChat(ref)
            override suspend fun refresh(engineId: String) = dispatcher.refresh(engineId)
            override suspend fun loadList(engineId: String, list: HeldList<*, *>) = dispatcher.loadList(engineId, list)
            override suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(engineId: String, method: RpcMethod<P, R>, params: P) =
                dispatcher.request(engineId, method, params)
        }
    }
}

/**
 * The session list, as the iPhone's: [model] joins every paired engine, filtered by [engineFilter] (for this run of the
 * app only, «Todos» at start), [filter] is the view chosen and [openProject] the project open (level 2), kept while a
 * chat is on top. The actions go to the engine of their
 * [SessionRef]. What went wrong comes out of [problems]; a session just created, out of [created] (the screen
 * opens it).
 */
class SessionsViewModel(
    private val client: StateFlow<ClientState>,
    private val actions: SessionActions,
    private val prefs: SessionListPrefs,
    /** The projects' pictures: the list asks for the ones it shows. */
    private val pictures: ProjectImages<ImageBitmap>? = null,
    /** Wakes a waiting connection and returns when the attempt finishes. */
    private val wakeUp: suspend (engineId: String) -> Unit = {},
    /**
     * The user's «Retry» on an engine ([ai.koecode.connection.engine.EngineConnections.retry]): it tries now, also
     * from a stopped connection (disconnected by hand, incompatible), where [wakeUp] does nothing.
     */
    private val retryEngine: (engineId: String) -> Unit = {},
    network: StateFlow<NetworkKind> = MutableStateFlow(NetworkKind.Other),
    /** Whether an engine has an address to dial. Without one it never tries: only pairing it again gives it one. */
    private val hasRoute: (engineId: String) -> Boolean = { true },
    /** The sessions that finished unseen ([ai.koecode.state.UnseenFinishes]), for their bell. */
    unseenFinishes: StateFlow<Set<SessionRef>> = MutableStateFlow(emptySet()),
    modelDispatcher: CoroutineDispatcher = Dispatchers.Default,
) : SessionViewModel(actions) {

    private val _engineFilter = MutableStateFlow<String?>(null)

    /** The engine chosen in the strip; null for «Todos». Not remembered: every run of the app starts with all of them. */
    val engineFilter: StateFlow<String?> = _engineFilter.asStateFlow()

    private val shown: SharedFlow<SessionListModel>
    val model: StateFlow<SessionListModel>

    init {
        // Seed the projection before its single collector starts. Keep equal emissions too
        // so a failed preview can retry on the next client event.
        val projection = SessionListProjection()
        val initial = projection.project(client.value, null, unseenFinishes.value)
        shown = combine(client, _engineFilter, unseenFinishes, projection::project)
            .flowOn(modelDispatcher)
            .shareIn(viewModelScope, SharingStarted.Eagerly, replay = 1)
        model = shown.stateIn(viewModelScope, SharingStarted.Eagerly, initial)
    }

    /** What the connection screen shows in place of the list; null while the list shows. */
    val connecting: StateFlow<Connecting?> = combine(shown, network, ::connecting)
        .stateIn(viewModelScope, SharingStarted.Eagerly, connecting(model.value, network.value))

    private fun connecting(list: SessionListModel, network: NetworkKind): Connecting? {
        if (!list.waitsForEngines) return null
        return Connecting(
            engines = list.engines.map {
                val notice = if (hasRoute(it.engineId)) it.notice else ConnectionNotice.Failed(ConnectionReason.PairAgain)
                ConnectingEngine(it.engineId, it.name, notice, it.attemptFailed)
            },
            online = network.isOnline || list.engines.any { it.status == EngineStatus.Connected },
        )
    }

    /** The projects' pictures held, by hash. */
    val images: StateFlow<Map<String, ImageBitmap>> = pictures?.images ?: MutableStateFlow(emptyMap())

    val filter: StateFlow<SessionListFilter> =
        prefs.sessionListFilter.stateIn(viewModelScope, SharingStarted.Eagerly, SessionListFilter.Projects)

    private val _openProject = MutableStateFlow<ProjectKey?>(null)

    /** The project open (level 2), or null on the first level. */
    val openProject: StateFlow<ProjectKey?> = _openProject.asStateFlow()

    private val _created = MutableSharedFlow<SessionRef>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val created: SharedFlow<SessionRef> = _created.asSharedFlow()

    /** The sessions whose chat was asked for (by the list, to show their last message), or is in [previews]. */
    private val previewed = HashSet<SessionRef>()

    /** The sessions whose newest page the list asks for, one at a time, apart from the list's changes. */
    private val previews = Channel<SessionRef>(Channel.UNLIMITED)

    /** The held lists the list shows, by engine: its projects' plans and the open project's processes. */
    private val lists = HashMap<String, HeldListLoader>()

    init {
        viewModelScope.launch {
            shown.collect { list ->
                list.images.forEach { (engineId, projectId, hash) -> pictures?.want(engineId, projectId, hash) }
                list.plansToLoad.keys.forEach(::followLists)
                loadPreviews(list)
            }
        }
        viewModelScope.launch {
            for (ref in previews) {
                // Failed: asked again on the next change of the list.
                if (actions.loadChat(ref) !is ActionResult.Done) previewed -= ref
            }
        }
    }

    /**
     * The last message of each row: a session whose chat is not held yet gets its newest page, one session at a
     * time, while its engine is connected, and again after a failure. Then chat.watch keeps it live.
     */
    private fun loadPreviews(list: SessionListModel) {
        val rows = list.projects.flatMap { it.sessions } + list.loose
        for (row in rows) {
            if (row.online && row.lastMessage == null && previewed.add(row.ref)) previews.trySend(row.ref)
        }
    }

    /**
     * The held lists of [engineId] the list shows, while it is paired: the plans of its projects, for their cards, and
     * the processes of the project open, for the icon of its top bar (the same `process.list` the processes screen
     * shows, which it then finds held). A [HeldListLoader] asks for those it does not hold (again after a
     * reconnection; the store loads them again after a gap, and their events keep them).
     */
    private fun followLists(engineId: String) {
        if (engineId in lists) return
        lists[engineId] = HeldListLoader(client, engineId, viewModelScope, actions::loadList).apply {
            followAll(
                combine(shown, _openProject) { list, open ->
                    list.plansToLoad[engineId].orEmpty() + listOfNotNull(openProcesses(list, open, engineId))
                },
            )
        }
    }

    /** The processes of the project open, when it is [engineId]'s and its engine offers them. */
    private fun openProcesses(list: SessionListModel, open: ProjectKey?, engineId: String): ProcessScopeRef? =
        open?.takeIf { it.engineId == engineId && list.project(it)?.online == true }?.let { ProcessScopeRef(it.projectId) }

    /** The view of the list (the iPhone's three icons), remembered. */
    fun selectFilter(filter: SessionListFilter) {
        viewModelScope.launch { prefs.setSessionListFilter(filter) }
    }

    /** A chip of the engine strip: filters the list to [engineId], or back to «Todos» when it was the one chosen. */
    fun toggleEngineFilter(engineId: String) {
        _engineFilter.value = engineId.takeIf { it != _engineFilter.value }
    }

    /** «Todos» of the strip, or an engine from the strip ([engineId]). */
    fun showEngines(engineId: String? = null) {
        _engineFilter.value = engineId
    }

    /**
     * «Retry» of an engine not connected: that engine alone tries now, also when its connection had stopped, keeping
     * the chosen engine.
     */
    fun retry(engineId: String) = retryEngine(engineId)

    private val _refreshing = MutableStateFlow(false)

    /** The list was pulled and its refresh is not over: the indicator shows. */
    val refreshing: StateFlow<Boolean> = _refreshing.asStateFlow()

    /**
     * The list pulled down, as the iPhone's: every engine not connected tries now, and the connected ones send
     * their sessions and projects again. The indicator stays until each engine woken connects or fails (at most
     * [RECONNECT_WAIT]) and each list arrives or fails. A connection that fails shows its error as before; a list
     * that fails comes out of [problems].
     */
    fun refresh() {
        if (_refreshing.value) return
        _refreshing.value = true
        viewModelScope.launch {
            try {
                coroutineScope {
                    for (engine in client.value.engines) {
                        if (engine.isConnected) {
                            launch { report(actions.refresh(engine.engineId)) }
                        } else {
                            launch { withTimeoutOrNull(RECONNECT_WAIT) { wakeUp(engine.engineId) } }
                        }
                    }
                }
            } finally {
                _refreshing.value = false
            }
        }
    }

    /** Opens [project] (level 2), or goes back to the first level with null. */
    fun openProject(project: ProjectKey?) {
        project?.let { followLists(it.engineId) }
        _openProject.value = project
    }

    private val _openDecision = MutableStateFlow<InboxItem?>(null)
    val openDecision = _openDecision.asStateFlow()
    private var focus: Pair<String, String>? = null
    // An answer outlives its sheet and another decision may be answered in the meantime.
    private val pendingAnswers = mutableMapOf<Pair<String, String>, AnswerAttempt>()

    init {
        viewModelScope.launch {
            model.map { it.waiting }.distinctUntilChanged().collect { waiting ->
                val (engineId, id) = focus ?: return@collect
                // A missing list during reconnection says nothing about whether the answer arrived.
                if (engineId !in waiting.loadedEngines) {
                    _openDecision.value = openDecision.value?.copy(canAnswer = false)
                } else if (openDecision.value != null && waiting.items.none { it.engineId == engineId && it.alert.decisionId == id }) {
                    openDecision(null)
                } else {
                    showEscalation(waiting, engineId, id)
                }
            }
        }
    }

    private fun showEscalation(waiting: WaitingForYou, engineId: String, id: String) {
        val item = waiting.decision(engineId, id) ?: return
        _openDecision.value = item.copy(attempt = pendingAnswers[engineId to id] ?: openDecision.value?.attempt)
    }

    fun openWaiting() {
        openDecision(null)
        openProject(null)
        showEngines()
        selectFilter(SessionListFilter.Inbox)
    }

    fun openDecision(item: InboxItem?) {
        focus = item?.let { it.engineId to it.id }
        _openDecision.value = item?.copy(attempt = pendingAnswers[item.engineId to item.id])
    }

    /** Notifications may arrive before the first list. */
    fun openEscalation(engineId: String, decisionId: String) {
        if (focus == (engineId to decisionId)) return
        openDecision(null)
        focus = engineId to decisionId
        showEscalation(model.value.waiting, engineId, decisionId)
    }

    fun answer(item: InboxItem, optionIndex: Int? = null, text: String? = null) {
        val key = item.engineId to item.id
        val current = openDecision.value ?: return
        if (current.engineId != item.engineId || current.id != item.id || !current.canAnswer ||
            current.answer == InboxAnswer.None || key in pendingAnswers
        ) return
        val params = DecisionAnswerParams(decisionId = item.id, optionIndex = optionIndex?.toLong(), text = text?.trim()?.ifEmpty { null })
        val attempt = AnswerAttempt(optionIndex, text = params.text)
        pendingAnswers[key] = attempt
        _openDecision.value = current.copy(attempt = attempt)
        act({ actions.request(item.engineId, RpcMethods.DecisionAnswer, params) }) { result ->
            pendingAnswers.remove(key)
            val shown = openDecision.value
            if (shown == null || shown.attempt !== attempt) return@act report(result)
            if (result is ActionResult.Done) openDecision(null)
            else _openDecision.value = shown.copy(attempt = attempt.copy(failed = true))
        }
    }

    /** «Pausar a Koe» ([paused] true) or «Reanudar a Koe» on [engineId] (`decision.pause`); `decision.paused` shows it. */
    fun setKoePaused(engineId: String, paused: Boolean) {
        if (client.value.engine(engineId)?.canDo(EngineAction.PauseKoe) != true) return
        act({ actions.request(engineId, RpcMethods.DecisionPause, DecisionPauseParams(paused = paused)) })
    }

    /** Runs [action] on [ref]; deleting is only called once the user confirmed it. */
    fun perform(ref: SessionRef, action: SessionAction) {
        act({
            when (action) {
                SessionAction.Start -> actions.start(ref)
                SessionAction.Close -> actions.close(ref)
                SessionAction.Clear -> actions.clear(ref)
                SessionAction.Dismiss -> actions.dismiss(ref)
                SessionAction.Delete -> actions.delete(ref)
                SessionAction.GiveToKoe -> actions.setKoeFootprint(ref, koe = true)
                SessionAction.TakeFromKoe -> actions.setKoeFootprint(ref, koe = false)
            }
        })
    }

    /**
     * «Nueva sesión» is on screen with [engineId] chosen: its agent catalogue is asked for (again) while the engine
     * is connected. Each call looks for the agents' CLIs again, so one installed meanwhile shows up; `agents.changed`
     * keeps it current while the form is open.
     */
    fun loadAgents(engineId: String) {
        val engine = client.value.engine(engineId) ?: return
        if (!engine.canDo(EngineAction.ListAgents)) return
        viewModelScope.launch { actions.loadList(engineId, AgentCatalogRef) }
        // Which agents it lists (the engine's agent settings) and which one it starts on.
        viewModelScope.launch { actions.loadList(engineId, AgentSettingsRef) }
        viewModelScope.launch { actions.loadList(engineId, StartingAgentsRef) }
    }

    private val newSessions = CreationId()

    /**
     * A new session in [projectId] of [engineId]; [name] blank lets the host name it. [agent] is the id of the
     * engine's catalogue the user chose, sent untouched; null runs the one the engine starts on. [subfolder]:
     * its folder relative to the project's root, blank the root.
     */
    fun create(engineId: String, projectId: String, name: String, agent: String? = null, subfolder: String = "") {
        val cwd = subfolder.trim().ifEmpty { null }
        val sessionName = name.trim().ifEmpty { null }
        val id = newSessions.of(listOf(engineId, projectId, sessionName, agent, cwd))
        act({ actions.create(engineId, id, projectId, sessionName, agent, cwd) }) { result ->
            if (result !is ActionResult.Done) return@act report(result)
            newSessions.done()
            _created.emit(result.value)
        }
    }

    private val newProjects = CreationId()

    /**
     * «Crear» of «Nueva sesión» in [project], the project its «Nuevo proyecto…» drafted, not on [engineId] yet: one
     * `project.create` makes the project and this session, its main one, together, and starts its agent. [name] blank:
     * the session carries the project's name; [agent] as [create] sends it; [subfolder]: its folder relative to the
     * project's root, blank the root. Done, the session comes out of [created] to be opened, as one made by [create];
     * refused, nothing was made, and the form, which stays, says why itself, so it is not [report]ed. It runs on to the
     * end even when the form goes away meanwhile.
     */
    suspend fun createInNewProject(
        engineId: String,
        project: NewProjectDraft,
        name: String,
        agent: String? = null,
        subfolder: String = "",
    ): ActionResult<SessionRef> {
        val mainSession = ProjectMainSession(
            name = name.trim().ifEmpty { null },
            agent = agent,
            cwd = subfolder.trim().ifEmpty { null },
            start = true,
        )
        val projectName = project.name.trim()
        val root = EnginePaths.trimmed(project.folder)
        val id = newProjects.of(listOf(engineId, projectName, root, mainSession))
        return viewModelScope.async {
            actions.createProject(engineId, id, projectName, root, mainSession).also { result ->
                if (result is ActionResult.Done) {
                    newProjects.done()
                    _created.emit(result.value)
                }
            }
        }.await()
    }

    private val _koeFailure = MutableStateFlow<Int?>(null)

    val koeFailure: StateFlow<Int?> = _koeFailure.asStateFlow()

    /** Open the tapped engine’s Koe, creating it only if its session is missing. */
    fun openKoe(engineId: String) {
        val list = model.value
        list.koe.firstOrNull { it.koe.ref.engineId == engineId }?.let { band ->
            _created.tryEmit(band.koe.ref)
            return
        }
        if (list.engines.none { it.engineId == engineId && it.status == EngineStatus.Connected }) {
            _koeFailure.value = R.string.engine_koe_no_connection
            return
        }
        viewModelScope.launch {
            when (val result = actions.request(engineId, RpcMethods.KoeEnsure, KoeEnsureParams())) {
                is ActionResult.Done -> _created.emit(SessionRef(engineId, result.value.session.id))
                else -> _koeFailure.value = koeEnsureFailure(result)
            }
        }
    }

    /** The alert of [koeFailure] closed. */
    fun dismissKoeFailure() {
        _koeFailure.value = null
    }

    companion object {
        /**
         * Why `koe.ensure` gave no Koe, as the iPhone's `KoeEnsureFailure`: the engine has no agent to start it with, it
         * refused or answered what does not read, or it could not be reached.
         */
        @StringRes
        fun koeEnsureFailure(result: ActionResult<*>): Int {
            val error = (result as? ActionResult.Failed)?.error
            return when {
                error is CallException.Remote && error.code == RpcErrorCode.Unavailable -> R.string.engine_koe_unavailable
                error is CallException.Remote || error is CallException.Malformed -> R.string.engine_koe_failed
                else -> R.string.engine_koe_no_connection
            }
        }

        /** How long the refresh indicator waits for an engine woken to connect or fail. */
        val RECONNECT_WAIT = 15.seconds
    }
}
