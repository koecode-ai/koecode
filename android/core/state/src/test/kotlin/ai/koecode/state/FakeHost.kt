// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.Answer
import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.SessionState
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.toFields
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentsSettingsResult
import ai.koecode.koewire.AgentsSubscriptionUsageResult
import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatHistoryResult
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemResult
import ai.koecode.koewire.DecisionListResult
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KnowledgeListResult
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertListResult
import ai.koecode.koewire.AlertSettings
import ai.koecode.koewire.AlertSettingsResult
import ai.koecode.koewire.KoeAgentResult
import ai.koecode.koewire.WaitingListResult
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.Message
import ai.koecode.koewire.Project
import ai.koecode.koewire.PlanListResult
import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.ProjectCreateResult
import ai.koecode.koewire.ProjectListResult
import ai.koecode.koewire.ProjectMainSession
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionCreateResult
import ai.koecode.koewire.SessionListResult
import ai.koecode.koewire.SessionOpenViewResult
import ai.koecode.koewire.SessionSendResult
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.SessionView
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskScope
import ai.koecode.koewire.TaskStatus
import ai.koecode.koewire.TaskCreateResult
import ai.koecode.koewire.TaskDeleteResult
import ai.koecode.koewire.TaskListResult
import ai.koecode.koewire.TaskUpdateResult
import ai.koecode.koewire.TerminalSubscribeResult
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent

/** One call a [FakeSession] received. */
data class Call(val method: String, val params: Map<String, KoeValue>?) {
    /** The params decoded as [method]'s. */
    fun <P : KoeValueConvertible> params(method: RpcMethod<P, *>): P = method.params(KoeValue.Obj(params ?: emptyMap()))
}

/**
 * What a fake host holds and answers: its sessions and projects with the `seq` of their lists, the
 * chat pages, the methods it lacks, and every call it received (across its sessions).
 */
class FakeHost(val engineId: String) {
    var sessions: List<Session> = emptyList()
    var projects: List<Project> = emptyList()
    var seq: Long = 0

    /** `welcome.capabilities`. */
    var capabilities: Set<Capability> = emptySet()

    /** `welcome.terminal_device`: this device for the engine's terminals. */
    var terminalDevice: String? = "device-$engineId"

    /** `task.list` answers, by `scope_id`, and by `scope_id#cursor` the pages that follow (an empty list at [seq] otherwise). */
    var tasks: Map<String, TaskListResult> = emptyMap()

    /** `knowledge.list` answers, by `project_id` (null: global; an empty list at [seq] otherwise). */
    var knowledge: Map<String?, KnowledgeListResult> = emptyMap()

    /** `process.list` answers, by `project_id` (none otherwise). */
    var processes: Map<String, ProcessListResult> = emptyMap()

    /** `plan.list` answers, by `project_id` (an empty list at [seq] otherwise). */
    var plans: Map<String, PlanListResult> = emptyMap()

    /** `agents.subscription_usage`'s answer. */
    var subscriptionUsage: AgentsSubscriptionUsageResult = AgentsSubscriptionUsageResult(agents = emptyList())

    /** The alerts in force (`alert.list`). */
    var alerts: List<Alert> = emptyList()

    /** «What's waiting for you» (`waiting.list`). */
    var waiting: List<Alert> = emptyList()

    /** The four switches (`alert.settings`). */
    var alertSettings: AlertSettings = AlertSettings(needsYou = true)

    /** `agents.settings`' answer. */
    var agentSettings: AgentSettings = AgentSettings(sessionAgent = "claude_code", planAgent = "claude_code", coAuthorship = false, agents = emptyList())

    /** `koe.agent`'s answer. */
    var koeAgent: KoeAgentResult = KoeAgentResult(agents = emptyList())

    /** `decision.list`'s answer (no items at [seq] otherwise). */
    var decisions: DecisionListResult? = null

    /** `session.open_view`'s answer: the view this device shows the session in. */
    var opensIn: SessionView = SessionView.Chat

    /** What `terminal.subscribe` replays, by `session_id` (nothing otherwise). */
    var terminalBuffers: Map<String, ByteArray> = emptyMap()

    /** The terminals (by session id) this client asked to drive when it subscribed. */
    private val drivenTerminals = mutableSetOf<String>()

    /** `chat.history` answers, by session id: (before, after) → page. */
    var history: (sessionId: String, before: String?, after: String?) -> ChatHistoryResult =
        { _, _, _ -> ChatHistoryResult(items = emptyList(), hasMore = false) }

    /** `chat.item` answers, by item id. */
    val items = mutableMapOf<String, ChatItem>()

    /** Methods answered with this error. */
    val failing = mutableMapOf<String, RpcErrorCode>()

    /** A call of the method waits for this before it answers (to hold a list in flight). */
    val gates = mutableMapOf<String, CompletableDeferred<Unit>>()

    val calls = mutableListOf<Call>()

    /** The `main_session` of each `project.create`, in order (null: the call had none). */
    val mainSessionsAsked = mutableListOf<ProjectMainSession?>()

    /** The events its calls published, in order (`project.create`'s `session.upsert` and `project.upsert`). */
    val published = mutableListOf<Message>()

    fun calls(method: String): List<Call> = calls.filter { it.method == method }

    suspend fun answer(method: String, params: Map<String, KoeValue>?): Map<String, KoeValue> {
        calls += Call(method, params)
        gates[method]?.await()
        failing[method]?.let { throw CallException.Remote(method, RpcError(it, "failing $method")) }
        val p = KoeValue.Obj(params ?: emptyMap())
        val result: KoeValueConvertible? = when (method) {
            RpcMethods.SessionList.name -> SessionListResult(sessions)
            RpcMethods.ProjectList.name -> ProjectListResult(projects)
            RpcMethods.ChatItem.name -> RpcMethods.ChatItem.params(p).let { ChatItemResult(items.getValue(it.itemId)) }
            RpcMethods.ChatHistory.name -> RpcMethods.ChatHistory.params(p).let { history(it.sessionId, it.before, it.after) }
            RpcMethods.AgentsSubscriptionUsage.name -> subscriptionUsage
            RpcMethods.TaskList.name -> RpcMethods.TaskList.params(p).let { tasks[listOfNotNull(it.scopeId, it.cursor).joinToString("#")] ?: TaskListResult(emptyList(), emptyList()) }
            RpcMethods.ProcessList.name -> RpcMethods.ProcessList.params(p).let { processes[it.projectId] ?: ProcessListResult(emptyList()) }
            RpcMethods.PlanList.name -> RpcMethods.PlanList.params(p).let { plans[it.projectId] ?: PlanListResult(emptyList()) }
            RpcMethods.KnowledgeList.name -> RpcMethods.KnowledgeList.params(p).let { knowledge[it.projectId] ?: KnowledgeListResult(emptyList()) }
            RpcMethods.AlertList.name -> AlertListResult(alerts)
            RpcMethods.WaitingList.name -> WaitingListResult(waiting)
            RpcMethods.AlertSettings.name -> AlertSettingsResult(alertSettings)
            RpcMethods.AgentsSettings.name -> AgentsSettingsResult(agentSettings)
            RpcMethods.KoeAgent.name -> koeAgent
            RpcMethods.DecisionList.name -> decisions ?: DecisionListResult(emptyList(), koePaused = false)
            RpcMethods.TaskCreate.name -> RpcMethods.TaskCreate.params(p).let { TaskCreateResult(task(it.title)) }
            RpcMethods.TaskUpdate.name -> RpcMethods.TaskUpdate.params(p).let { TaskUpdateResult(TaskScope.Project, it.scopeId.orEmpty(), task(it.taskId)) }
            RpcMethods.TaskDelete.name -> RpcMethods.TaskDelete.params(p).let { TaskDeleteResult(TaskScope.Project, it.scopeId.orEmpty(), it.taskIds) }
            RpcMethods.SessionOpenView.name -> SessionOpenViewResult(opensIn)
            RpcMethods.TerminalSubscribe.name -> RpcMethods.TerminalSubscribe.params(p).let {
                // As the engine: a subscriber that asks to drive does, and still does when it subscribes again.
                if (it.drive == true) drivenTerminals += it.sessionId
                val driver = "c-$engineId".takeIf { _ -> it.sessionId in drivenTerminals }
                TerminalSubscribeResult(buffer = terminalBuffers[it.sessionId] ?: ByteArray(0), cols = it.cols ?: 80, rows = it.rows ?: 24, driverClientId = driver, openOnDevice = terminalDevice.takeIf { driver != null })
            }
            RpcMethods.SessionSend.name -> SessionSendResult(itemId = RpcMethods.SessionSend.params(p).messageId)
            RpcMethods.SessionCreate.name -> {
                val created = KoeWire.session(id = NEW_SESSION, projectId = RpcMethods.SessionCreate.params(p).projectId, name = "new")
                sessions = sessions + created
                SessionCreateResult(created)
            }
            RpcMethods.ProjectCreate.name -> RpcMethods.ProjectCreate.params(p).let {
                // As the engine: the project with its main session, made together (at the root, named after the project,
                // unless `main_session` says otherwise); the session is published first, then the project.
                mainSessionsAsked += it.mainSession
                val asked = it.mainSession ?: ProjectMainSession()
                val main = KoeWire.session(id = NEW_SESSION, projectId = NEW_PROJECT, name = asked.name ?: it.name)
                    .copy(agent = asked.agent, provider = asked.provider)
                val created = KoeWire.project(NEW_PROJECT, name = it.name).copy(rootDirectory = it.rootDirectory, mainSessionId = main.id)
                sessions = sessions + main
                projects = projects + created
                published += SessionUpsert(main)
                published += ProjectUpsert(created)
                ProjectCreateResult(created, main)
            }
            else -> null
        }
        return result?.toFields().orEmpty()
    }

    private fun task(title: String) = Task(id = "t-$title", title = title, status = TaskStatus.Pending, priority = TaskPriority.None, createdAt = 0)

    fun connectionInfo() = ConnectionInfo(
        protocolVersion = 5,
        authenticated = true,
        engine = null,
        appVersion = "0.4.0",
        hostName = engineId,
        clientId = "c-$engineId",
        deviceId = "d-$engineId",
        terminalDevice = terminalDevice,
        capabilities = capabilities,
        maxFrameBytes = TransportConfig.MAX_FRAME_BYTES.toLong(),
        lastSeq = seq,
    )

    companion object {
        const val NEW_SESSION = "0e3b9f6c-1111-4a2b-9c3d-5e6f7a8b9c0d"
        const val NEW_PROJECT = "0e3b9f6c-2222-4a2b-9c3d-5e6f7a8b9c0d"
    }
}

/**
 * A protocol session over a [FakeHost]: events and stream frames pushed by the test, calls answered by the
 * host, frames sent kept in [sent].
 */
class FakeSession(
    private val fake: FakeHost,
    override val continuity: SessionContinuity,
    override val host: ConnectionInfo = fake.connectionInfo(),
) : ProtocolSession {
    override val watching = continuity.chatWatch
    private val queue = Channel<SessionEvent>(Channel.UNLIMITED)
    private val mutableState = MutableStateFlow<SessionState>(SessionState.Open)

    override val state: StateFlow<SessionState> = mutableState
    override val events: Flow<SessionEvent> = queue.receiveAsFlow()

    fun emit(frame: Frame) {
        queue.trySend(SessionEvent.Event(frame))
    }

    /** A stream frame (`terminal.out`…): no `seq`. */
    fun stream(frame: Frame) {
        queue.trySend(SessionEvent.Stream(frame))
    }

    val sent = mutableListOf<Frame>()

    fun resynced(gap: Boolean) {
        queue.trySend(SessionEvent.Resynced(lastSeq = fake.seq, replayed = 0, gap = gap))
    }

    override suspend fun call(method: String, params: Map<String, KoeValue>?, timeoutMs: Long): Answer<Map<String, KoeValue>> {
        if (mutableState.value != SessionState.Open) throw CallException.Disconnected(method, null)
        val asOfSeq = fake.seq
        return Answer(fake.answer(method, params), asOfSeq)
    }

    override suspend fun send(frame: Frame) {
        if (mutableState.value != SessionState.Open) throw CallException.Disconnected(frame.type, null)
        sent += frame
    }

    override fun close() {
        mutableState.value = SessionState.Closed(null)
        queue.close()
    }
}

/** A host's connection the test drives: [connect] opens a [FakeSession], [drop] loses it. */
class FakeLink(val fake: FakeHost, clock: () -> Long) : EngineLink {
    override val engineId: String get() = fake.engineId
    override val continuity = SessionContinuity(clock = clock)
    override val state = MutableStateFlow<ConnectionState>(ConnectionState.Connecting(ConnectionRoute.Host("host-${fake.engineId}")))
    override val session = MutableStateFlow<ProtocolSession?>(null)
    override val opened = MutableSharedFlow<ProtocolSession>(replay = 1, extraBufferCapacity = Int.MAX_VALUE)

    val current: FakeSession get() = session.value as FakeSession

    fun connect(): FakeSession {
        val opened = FakeSession(fake, continuity, fake.connectionInfo())
        session.value = opened
        this.opened.tryEmit(opened)
        state.value = ConnectionState.Connected(ConnectionRoute.Host("host-${fake.engineId}"), opened.host)
        return opened
    }

    fun drop() {
        session.value?.close()
        session.value = null
        state.value = ConnectionState.Unreachable(ai.koecode.connection.ConnectionError.ConnectionLost("dropped"), retryInMs = 1_000)
    }
}

/** A chat page of [items]. */
fun page(vararg items: ChatItem, hasMore: Boolean = false, cursor: String? = items.lastOrNull()?.id) =
    ChatHistoryResult(items = items.toList(), hasMore = hasMore, cursor = cursor)

/** A store against [host] on the test's clock, with a [dispatcher] over it. */
class StoreRig(val host: FakeHost, val link: FakeLink, val store: EngineStore, val dispatcher: ClientDispatcher) {
    val session: FakeSession get() = link.current
}

/**
 * The [StoreRig] of [host], connected unless [connect] is false, and the calls of its start forgotten.
 * [dispatcher] makes the dispatcher (the default one, unless a test needs its clock or message ids).
 */
fun TestScope.storeRig(
    host: FakeHost,
    connect: Boolean = true,
    /** The store's limit of terminal output not yet taken (null: its own). */
    terminalMaxBytes: Long? = null,
    dispatcher: (ClientStore) -> ClientDispatcher = { ClientDispatcher(it, backgroundScope) },
): StoreRig {
    val link = FakeLink(host) { testScheduler.currentTime }
    val store = terminalMaxBytes?.let { EngineStore(link, backgroundScope, terminalMaxBytes = it) } ?: EngineStore(link, backgroundScope)
    if (connect) link.connect()
    val rig = StoreRig(host, link, store, dispatcher(clientOf(store)))
    runCurrent()
    host.calls.clear()
    return rig
}
