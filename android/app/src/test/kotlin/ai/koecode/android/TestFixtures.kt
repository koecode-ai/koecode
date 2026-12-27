// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.connection.ASK_USER_QUESTION_TOOL
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.ConnectionPresentation
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.Capability
import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionListResult
import ai.koecode.koewire.EngineColor
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.Project
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.Question
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionRole
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.Text
import ai.koecode.koewire.TurnOrigin
import ai.koecode.state.ClientState
import ai.koecode.state.EngineState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.state.chat.SessionChat
import ai.koecode.state.knowledge.KnowledgeList
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.state.koe.DecisionInbox
import ai.koecode.state.koe.KoeAgentChoice
import ai.koecode.state.processes.ProcessList
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.state.tasks.TaskList
import ai.koecode.state.tasks.TaskScopeRef
import ai.koecode.testing.fixtures.KoeWireFixtures

/**
 * Plain builders of KoeWire state for the JVM tests: engines, projects, sessions, their prompts and processes. One
 * place, so that every test builds them the same way and a change of the model is fixed once; the KoeWire objects
 * come from [KoeWireFixtures], shared with the core modules' tests and the fake engine.
 */
internal object TestFixtures {
    const val P1 = "p1"
    const val P2 = "p2"

    /** This device as [engine] names it for terminals (`welcome.terminal_device`). */
    const val DEVICE = "device-1"

    fun project(id: String, name: String) = KoeWireFixtures.project(id, name = name, color = "blue")

    fun session(
        id: String,
        name: String = id,
        projectId: String? = P1,
        status: SessionStatus = SessionStatus.Running,
        activity: SessionActivity = SessionActivity.Idle,
        pending: PendingPermission? = null,
        awaitingSince: Long? = null,
        sortOrder: Long = 0,
        turnOrigin: TurnOrigin? = null,
    ) = KoeWireFixtures.session(
        id, name = name, projectId = projectId, status = status, activity = activity, pending = pending,
        awaitingSince = awaitingSince, sortOrder = sortOrder, turnOrigin = turnOrigin,
    )

    /** A permission prompt. */
    fun permission(
        tool: String = "Bash",
        toolUseId: String? = "toolu_1",
        message: String = "rm -rf build/",
        allowAlways: Boolean = true,
    ) = KoeWireFixtures.permission(tool = tool, toolUseId = toolUseId, words = message, allowAlways = allowAlways)

    /** An `AskUserQuestion` at question [index] of [items], the ones before it answered with their first option. */
    fun question(
        toolUseId: String = "toolu_2",
        items: List<QuestionItem> = emptyList(),
        index: Long = 0,
    ) = PendingPermission(
        requestId = KoeWireFixtures.requestId(toolUseId),
        toolUseId = toolUseId,
        tool = ASK_USER_QUESTION_TOOL,
        message = KoeWireFixtures.permissionMessage(""),
        allowAlways = false,
        question = Question(questions = items, currentIndex = index, answers = List(index.toInt()) { 0L }),
    )

    /** A process of [P1]: its command runs its [name]. */
    fun process(id: String, state: ProjectProcessState, name: String = id, url: String? = null, startedAt: Long? = null) =
        KoeWireFixtures.process(id, P1, name, state = state, url = url, startedAt = startedAt)

    /** A client of one engine, «e1» on mac.local, that holds [held] as [P1]'s processes (null: not loaded). */
    fun processesClient(
        held: List<ProjectProcess>? = null,
        status: EngineStatus = EngineStatus.Connected,
        host: ConnectionState = ConnectionState.Connecting(ConnectionRoute.Host("mac.local")),
    ): ClientState {
        val scope = ProcessScopeRef(P1)
        val lists = held?.let { mapOf(scope to ProcessList.of(scope, ProcessListResult(it))) }.orEmpty()
        return ClientState(listOf(engine("e1", status = status, host = host, processLists = lists)))
    }

    /** Koe's session: the engine's orchestrator, outside every project. */
    fun koeSession(id: String = "koe", name: String = "Koe", awaitingSince: Long? = null) =
        session(id, name = name, projectId = null, awaitingSince = awaitingSince).copy(role = SessionRole.Orchestrator)

    /**
     * [engine] with Koe's state held at [seq]: its [agent] (null: not read) and, when given, the open
     * [decisions] of its inbox.
     */
    fun EngineView.withKoe(
        agent: KoeAgentChoice? = null,
        decisions: List<Decision>? = null,
        seq: Long = 1,
    ): EngineView = copy(
        state = state.withKoe {
            it.copy(
                agent = agent,
                inbox = decisions?.let { d -> DecisionInbox.of(DecisionListResult(d, koePaused = false), seq) },
            )
        },
    )

    /** [this] engine's «Lo que te espera» as it lists [sessionIds], in that order: one permission each. */
    fun EngineView.waitingOn(vararg sessionIds: String): EngineView = copy(
        state = state.withAlerts { alerts ->
            alerts.copy(
                waiting = sessionIds.mapIndexed { i, id ->
                    Alert(
                        id = "w-$id", family = AlertFamily.NeedsYou, reason = AlertReason.Permission,
                        title = Text(code = "x", text = id), body = Text(code = "x", text = id),
                        since = (sessionIds.size - i).toLong(), sessionId = id,
                    )
                },
            )
        },
    )

    fun engine(
        id: String,
        name: String = id,
        status: EngineStatus = EngineStatus.Connected,
        host: ConnectionState = ConnectionState.Connecting(ConnectionRoute.Host("host")),
        projects: List<Project> = listOf(project(P1, "KoeCode")),
        sessions: List<Session> = emptyList(),
        chats: Map<String, SessionChat> = emptyMap(),
        loaded: Boolean = true,
        projectsLoaded: Boolean = loaded,
        capabilities: Set<Capability> = emptySet(),
        taskLists: Map<TaskScopeRef, TaskList> = emptyMap(),
        knowledgeLists: Map<KnowledgeScopeRef, KnowledgeList> = emptyMap(),
        processLists: Map<ProcessScopeRef, ProcessList> = emptyMap(),
        color: EngineColor? = null,
    ) = EngineView(
        engineId = id,
        name = name,
        status = status,
        host = host,
        notice = if (status == EngineStatus.Connected) ConnectionNotice.Connected else ConnectionPresentation().apply { accept(host) }.notice.value,
        color = color,
        state = EngineState(
            engineId = id,
            terminalDevice = DEVICE,
            projects = projects.associateBy { it.id },
            sessions = sessions.associateBy { it.id },
            chats = chats,
            sessionsSeq = if (loaded) 1 else null,
            sessionsCurrent = loaded,
            projectsSeq = if (projectsLoaded) 1 else null,
            capabilities = capabilities,
            taskLists = taskLists,
            knowledgeLists = knowledgeLists,
            processLists = processLists,
        ),
    )
}
