// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.R
import ai.koecode.android.RecordingActions
import ai.koecode.android.TestFixtures
import ai.koecode.android.TestFixtures.withKoe
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.feature.common.*
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.android.settings.SessionListPrefs
import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.engine.NetworkKind
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionAnswerParams
import ai.koecode.koewire.DecisionKind
import ai.koecode.koewire.DecisionOption
import ai.koecode.koewire.DecisionPauseParams
import ai.koecode.koewire.DecisionStatus
import ai.koecode.koewire.DecisionUrgency
import ai.koecode.koewire.KoeEnsureParams
import ai.koecode.koewire.KoeEnsureResult
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.ProjectMainSession
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import ai.koecode.state.EngineStatus
import ai.koecode.state.HeldList
import ai.koecode.state.SessionRef
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.agents.AgentSettingsRef
import ai.koecode.state.agents.StartingAgentsRef
import ai.koecode.state.plans.PlanScopeRef
import ai.koecode.state.processes.ProcessScopeRef
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SessionsViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private class FakeActions : RecordingActions(), SessionActions {
        var created: ActionResult<SessionRef> = ActionResult.Done(SessionRef("e1", "new"))

        override suspend fun start(ref: SessionRef) = record("start", ref)
        override suspend fun close(ref: SessionRef) = record("close", ref)
        override suspend fun setKoeFootprint(ref: SessionRef, koe: Boolean) = record("footprint $koe", ref)
        override suspend fun clear(ref: SessionRef) = record("clear", ref)
        override suspend fun dismiss(ref: SessionRef) = record("dismiss", ref)
        override suspend fun delete(ref: SessionRef) = record("delete", ref)
        val sessionIds = mutableListOf<String>()
        override suspend fun create(engineId: String, id: String, projectId: String, name: String?, agent: String?, cwd: String?): ActionResult<SessionRef> {
            sessionIds += id
            calls += "create $engineId $projectId $name" + (agent?.let { " agent=$it" } ?: "") + (cwd?.let { " cwd=$it" } ?: "")
            return created
        }
        /** `project.create` as the engine answers it: the project made with its main session, whose address this is. */
        var projectCreated: ActionResult<SessionRef> = ActionResult.Done(SessionRef("e1", "main"))
        val mainSessions = mutableListOf<ProjectMainSession>()
        val projectIds = mutableListOf<String>()
        override suspend fun createProject(engineId: String, id: String, name: String, root: String, mainSession: ProjectMainSession): ActionResult<SessionRef> {
            calls += "project $engineId $name $root"
            projectIds += id
            mainSessions += mainSession
            return projectCreated
        }
        val lists = mutableListOf<Pair<String, HeldList<*, *>>>()
        override suspend fun loadList(engineId: String, list: HeldList<*, *>): ActionResult<Unit> {
            lists += engineId to list
            return ActionResult.Done(Unit)
        }
        val requests = mutableListOf<Triple<String, String, KoeValueConvertible>>()
        var gate: CompletableDeferred<Unit>? = null
        var requestResult: ActionResult<*> = ActionResult.NotConnected

        @Suppress("UNCHECKED_CAST")
        override suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(engineId: String, method: RpcMethod<P, R>, params: P): ActionResult<R> {
            requests += Triple(engineId, method.name, params)
            gate?.await()
            return requestResult as ActionResult<R>
        }
        val refreshed = mutableListOf<String>()
        var refreshAnswer = CompletableDeferred<ActionResult<Unit>>(ActionResult.Done(Unit))
        override suspend fun refresh(engineId: String): ActionResult<Unit> {
            refreshed += engineId
            return refreshAnswer.await()
        }
        val loaded = mutableListOf<SessionRef>()
        var chat: suspend () -> ActionResult<Unit> = { ActionResult.Done(Unit) }
        override suspend fun loadChat(ref: SessionRef): ActionResult<Unit> {
            loaded += ref
            return chat()
        }
    }

    private class FakePrefs : SessionListPrefs {
        override val sessionListFilter = MutableStateFlow(SessionListFilter.Projects)
        override suspend fun setSessionListFilter(filter: SessionListFilter) {
            sessionListFilter.value = filter
        }
    }

    private val client = MutableStateFlow(ClientState())
    private val actions = FakeActions()
    private val prefs = FakePrefs()

    @Test
    fun `one preview read per client change across all list consumers`() {
        val vm = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        var reads = 0
        val entries = object : AbstractList<ChatEntry>() {
            override val size = 1
            override fun get(index: Int): ChatEntry {
                reads++
                return ChatEntry.User("m", "s", 1, 1, "hello", false, ChatEntry.Delivery.Delivered, null)
            }
        }
        val engine = TestFixtures.engine(
            "e1", sessions = listOf(TestFixtures.session("s")),
            chats = mapOf("s" to SessionChat(entries = entries, loaded = true)),
        )
        client.value = ClientState(listOf(engine))
        reads = 0
        client.value = ClientState(listOf(engine.copy(name = "changed")))
        assertEquals("changed", vm.model.value.engines.single().name)
        assertEquals(1, reads)
    }

    @Test
    fun `the model joins every engine, filtered for this run only, and the view is remembered`() {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        assertEquals(true, viewModel.model.value.noEngines)
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
                TestFixtures.engine("e2", sessions = listOf(TestFixtures.session("t"))),
            ),
        )
        assertEquals("both engines, «Todos» at start", setOf(SessionRef("e1", "s"), SessionRef("e2", "t")), viewModel.model.value.visible)
        viewModel.openProject(ProjectKey("e2", TestFixtures.P1))
        assertEquals(ProjectKey("e2", TestFixtures.P1), viewModel.openProject.value)
        viewModel.toggleEngineFilter("e2")
        assertEquals("e2", viewModel.engineFilter.value)
        assertEquals(setOf(SessionRef("e2", "t")), viewModel.model.value.visible)
        viewModel.toggleEngineFilter("e2")
        assertEquals("tapped again: «Todos»", null, viewModel.engineFilter.value)
        viewModel.toggleEngineFilter("e1")
        viewModel.showEngines()
        assertEquals(2, viewModel.model.value.visible.size)
        assertEquals("a new view model (a new run) starts with «Todos»", null, SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher).engineFilter.value)
        viewModel.selectFilter(SessionListFilter.Inbox)
        assertEquals(SessionListFilter.Inbox, viewModel.filter.value)
    }

    @Test
    fun `the strip shows with an engine offline that keeps its sessions, not with one that never connected`() {
        val connected = TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))
        client.value = ClientState(listOf(connected, TestFixtures.engine("e2", status = EngineStatus.Unreachable, sessions = listOf(TestFixtures.session("t")))))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        assertTrue(viewModel.model.value.showsEngineStrip)
        assertEquals(listOf("e1", "e2"), viewModel.model.value.engines.map { it.engineId })

        client.value = ClientState(listOf(connected, TestFixtures.engine("e2", status = EngineStatus.Disconnected, projects = emptyList())))
        assertFalse(viewModel.model.value.showsEngineStrip)
        viewModel.toggleEngineFilter("e2")
        assertEquals("a filter without the strip filters nothing", setOf(SessionRef("e1", "s")), viewModel.model.value.visible)
    }

    @Test
    fun `retry connects that engine alone, also when its connection had stopped`() = runTest(dispatcher) {
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
                TestFixtures.engine("e2", status = EngineStatus.Disconnected, host = ConnectionState.Disconnected()),
            ),
        )
        val woken = mutableListOf<String>()
        val retried = mutableListOf<String>()
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher, wakeUp = { woken += it }, retryEngine = { retried += it })

        viewModel.retry("e2")
        assertEquals("EngineConnections.retry, which keeps the chosen engine", listOf("e2"), retried)
        assertEquals("waking up would leave a stopped connection as it is", emptyList<String>(), woken)
    }

    @Test
    fun `the connection screen follows the network and an engine with no address has to be paired again`() = runTest(dispatcher) {
        val engine = TestFixtures.engine("e1", projects = emptyList(), loaded = false, status = EngineStatus.Connecting)
        client.value = ClientState(listOf(engine))
        val network = MutableStateFlow(NetworkKind.Wifi)
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher, network = network)
        assertEquals(ConnectingState.Trying("e1"), viewModel.connecting.value?.state)
        network.value = NetworkKind.None
        assertEquals(ConnectingState.NoNetwork, viewModel.connecting.value?.state)
        network.value = NetworkKind.Cellular
        client.value = ClientState(listOf(TestFixtures.engine("e1", projects = emptyList())))
        assertNull(viewModel.connecting.value)

        client.value = ClientState(listOf(engine.copy(host = ConnectionState.Disconnected(), notice = null)))
        val unreachable = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher, hasRoute = { false })
        assertEquals(ConnectingState.Failed("e1", ConnectionReason.PairAgain), unreachable.connecting.value?.state)
    }

    @Test
    fun `the filtered engine's card follows its connection`() = runTest(dispatcher) {
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
                TestFixtures.engine("e2", status = EngineStatus.Unreachable, sessions = listOf(TestFixtures.session("t"))),
            ),
        )
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        viewModel.toggleEngineFilter("e2")
        assertTrue(viewModel.model.value.offlineHeaders.isNotEmpty())
        assertEquals("e2", viewModel.model.value.engineId)

        client.value = client.value.copy(engines = client.value.engines.map { if (it.engineId == "e2") it.copy(status = EngineStatus.Connected, notice = ConnectionNotice.Connected) else it })
        assertFalse("it goes once the engine connects", viewModel.model.value.offlineHeaders.isNotEmpty())
        assertEquals("the filter stays", "e2", viewModel.model.value.engineFilter)
    }

    @Test
    fun `new session on the filtered engine down offers nothing to choose, explains it and cannot create`() = runTest(dispatcher) {
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
                TestFixtures.engine(
                    "e2",
                    status = EngineStatus.Unreachable,
                    host = ConnectionState.Unreachable(ConnectionError.Unreachable(), 2_000),
                    sessions = listOf(TestFixtures.session("t")),
                ),
            ),
        )
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        assertEquals("«Todos»: the first connected", "e1", viewModel.model.value.newSessionEngine)
        viewModel.toggleEngineFilter("e2")
        val model = viewModel.model.value
        assertTrue(model.showsNewSession)
        assertEquals("e2", model.newSessionEngine)
        val down = model.createTargets.single { it.engineId == model.newSessionEngine }
        assertTrue("no project, folder, agent nor name: «Crear» off", down.offline)
        assertTrue(down.projects.isEmpty())
        assertEquals(AgentOptions.Loading, down.agents)
        val explanation = checkNotNull(down.explanation)
        assertEquals(R.string.host_status_unreachable, explanation.title)
        assertEquals(R.string.engine_remedy_unreachable, explanation.advice)
        assertEquals(NoticeAction.Retry, explanation.primary)

        // It connects with the dialog open: the same engine, now with its projects.
        client.value = client.value.copy(engines = client.value.engines.map { if (it.engineId == "e2") it.copy(status = EngineStatus.Connected, notice = ConnectionNotice.Connected) else it })
        val up = viewModel.model.value.createTargets.single { it.engineId == "e2" }
        assertFalse(up.offline)
        assertEquals(listOf(TestFixtures.P1), up.projects.map { it.projectId })
    }

    @Test
    fun `pulled down, the engines not connected try now and the connected ones load their lists again`() = runTest(dispatcher) {
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
                TestFixtures.engine("e2", status = EngineStatus.Unreachable,
                    host = ConnectionState.Unreachable(ConnectionError.Unreachable(), 2000)),
            ),
        )
        val attempt = CompletableDeferred<Unit>()
        val woken = mutableListOf<String>()
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher, wakeUp = { woken += it; attempt.await() })
        actions.refreshAnswer = CompletableDeferred()

        viewModel.refresh()
        assertEquals(listOf("e2"), woken)
        assertEquals(listOf("e1"), actions.refreshed)
        assertEquals(true, viewModel.refreshing.value)

        viewModel.refresh()
        assertEquals("one refresh at a time", listOf("e1"), actions.refreshed)

        actions.refreshAnswer.complete(ActionResult.Done(Unit))
        assertEquals("e2 is still trying", true, viewModel.refreshing.value)
        attempt.complete(Unit)
        assertTrue(client.value.engine("e2")?.notice is ConnectionNotice.Failed)
        assertEquals("it failed again: the indicator goes, the note keeps its error", false, viewModel.refreshing.value)
    }

    @Test
    fun `a refresh that fails comes out as a problem, and an engine that never tries ends it after a while`() = runTest(dispatcher) {
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
                TestFixtures.engine("e2", status = EngineStatus.Incompatible),
            ),
        )
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher, wakeUp = { kotlinx.coroutines.awaitCancellation() })
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        actions.refreshAnswer = CompletableDeferred(ActionResult.Failed(CallException.Disconnected("session.list", null)))

        viewModel.refresh()
        assertEquals(1, problems.size)
        assertEquals("e2 still waited for", true, viewModel.refreshing.value)
        testScheduler.advanceTimeBy(SessionsViewModel.RECONNECT_WAIT.inWholeMilliseconds + 1)
        assertEquals(false, viewModel.refreshing.value)
        job.cancel()
    }

    private fun decision(id: String, kind: DecisionKind = DecisionKind.Decision, options: List<String> = emptyList()) = Decision(
        id = id, kind = kind, title = "Which one?", context = "", options = options.map { DecisionOption(label = it) },
        urgency = DecisionUrgency.Blocking, status = DecisionStatus.Open, createdAt = 10,
    )

    /** An escalation in «Lo que te espera», as the engine lists it. */
    private fun escalation(decision: Decision) = Alert(
        id = "a-${decision.id}", family = AlertFamily.Escalation, reason = AlertReason.Escalation,
        title = Text(code = "x", text = decision.title), body = Text(code = "x", text = decision.title), since = 10, decisionId = decision.id,
    )

    /** e1 with Koe, [decisions] open in its inbox and each one in «Lo que te espera». */
    private fun koeEngine(vararg decisions: Decision) = TestFixtures.engine(
        "e1",
        sessions = listOf(TestFixtures.koeSession()),
    ).withKoe(decisions = decisions.toList()).let { engine ->
        engine.copy(state = engine.state.withAlerts { it.copy(waiting = decisions.map(::escalation)) })
    }

    @Test
    fun `an escalation's notification opens its sheet, once its engine's list has it`() {
        val decision = decision("d1", options = listOf("A", "B"))
        val engine = koeEngine(decision)
        // Tapped before the engine's «Lo que te espera» came: nothing yet.
        client.value = ClientState(listOf(engine.copy(state = engine.state.withAlerts { it.copy(waiting = emptyList()) })))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        viewModel.openEscalation("e1", "d1")
        assertEquals(null, viewModel.openDecision.value)

        // The list arrives: the sheet opens on that escalation, the same item a tap in the list opens.
        client.value = ClientState(listOf(engine))
        val item = (viewModel.model.value.waiting.items.single().target as WaitingTarget.Escalation).item
        assertEquals(item, viewModel.openDecision.value)

        // Another engine's escalation with the same id does not open it.
        viewModel.openEscalation("e2", "d1")
        assertEquals(null, viewModel.openDecision.value)
    }

    @Test
    fun `Koe's menu pauses and resumes Koe with one decision pause`() {
        client.value = ClientState(listOf(koeEngine()))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        assertEquals(false, viewModel.model.value.koe.single().paused)
        viewModel.setKoePaused("e1", paused = true)
        viewModel.setKoePaused("e1", paused = false)
        assertEquals(
            listOf(DecisionPauseParams(paused = true), DecisionPauseParams(paused = false)),
            actions.requests.map { it.third },
        )
        assertEquals(RpcMethods.DecisionPause.name, actions.requests.last().second)
        viewModel.setKoePaused("e2", paused = true)
        assertEquals("an engine not paired: nothing", 2, actions.requests.size)
    }

    @Test
    fun `an escalation's answer is one decision answer, and its sheet closes when the engine closes it`() {
        val decision = decision("d1", options = listOf("A", "B"))
        val engine = koeEngine(decision)
        client.value = ClientState(listOf(engine))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val item = (viewModel.model.value.waiting.items.single().target as WaitingTarget.Escalation).item
        viewModel.openDecision(item)
        assertEquals("d1", viewModel.openDecision.value?.id)

        actions.requestResult = ActionResult.Done(Unit)
        actions.gate = CompletableDeferred()
        viewModel.answer(item, optionIndex = 1)
        viewModel.answer(item, optionIndex = 0)
        assertEquals(AnswerAttempt(1), viewModel.openDecision.value?.attempt)
        actions.gate!!.complete(Unit)
        assertEquals(listOf(Triple("e1", RpcMethods.DecisionAnswer.name, DecisionAnswerParams(decisionId = "d1", optionIndex = 1) as KoeValueConvertible)), actions.requests)
        assertEquals("the sheet closes once sent", null, viewModel.openDecision.value)

        // Opened again, then the engine closes it: it leaves «Lo que te espera» and the sheet.
        viewModel.openDecision(item)
        assertEquals("d1", viewModel.openDecision.value?.id)
        val closed = engine.state.withKoe { it.copy(inbox = it.inbox!!.upsert(decision.copy(status = DecisionStatus.Answered))) }.withAlerts { it.copy(waiting = emptyList()) }
        client.value = ClientState(listOf(engine.copy(state = closed)))
        assertEquals(null, viewModel.openDecision.value)
        assertEquals(0, viewModel.model.value.waiting.count)
    }

    @Test
    fun `closing and reopening shares one send and reports a late failure after dismissal`() = runTest(dispatcher) {
        client.value = ClientState(listOf(koeEngine(decision("d1", options = listOf("A", "B")))))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        val item = viewModel.model.value.decision("e1", "d1")!!
        actions.gate = CompletableDeferred()
        actions.requestResult = ActionResult.NotConnected
        viewModel.openDecision(item)
        viewModel.answer(item, optionIndex = 0)
        viewModel.openDecision(null)
        assertEquals(null, viewModel.openDecision.value)
        viewModel.openDecision(item)
        assertEquals(AnswerAttempt(0), viewModel.openDecision.value?.attempt)
        viewModel.answer(item, optionIndex = 1)
        assertEquals(1, actions.requests.size)
        viewModel.openDecision(null)
        actions.gate!!.complete(Unit)
        assertEquals(listOf(ActionProblem.NotConnected), problems)
        assertEquals(item, viewModel.model.value.decision("e1", "d1"))
        viewModel.openEscalation("e1", "d1")
        assertEquals(item, viewModel.openDecision.value)
        job.cancel()
    }

    @Test
    fun `a dropped answer stays on its option until a fresh list closes the decision`() {
        val engine = koeEngine(decision("d1", options = listOf("A", "B")))
        client.value = ClientState(listOf(engine))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val item = viewModel.model.value.decision("e1", "d1")!!
        viewModel.openDecision(item)
        actions.gate = CompletableDeferred()
        viewModel.answer(item, optionIndex = 0)
        client.value = ClientState(emptyList())
        actions.gate!!.complete(Unit)
        assertEquals(AnswerAttempt(0, failed = true), viewModel.openDecision.value?.attempt)
        client.value = ClientState(listOf(engine.copy(state = engine.state.withAlerts { it.copy(waiting = null) })))
        assertEquals(false, viewModel.openDecision.value?.canAnswer)
        client.value = ClientState(listOf(koeEngine()))
        assertEquals(null, viewModel.openDecision.value)
    }

    @Test
    fun `Done and trimmed words can be retried after failure`() {
        for (done in listOf(true, false)) {
            val decision = if (done) decision("b1", kind = DecisionKind.Action) else decision("b1", options = listOf("A"))
            client.value = ClientState(listOf(koeEngine(decision)))
            val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
            val item = viewModel.model.value.decision("e1", "b1")!!
            viewModel.openDecision(item)
            val text = if (done) null else " use the other API "
            actions.requestResult = ActionResult.NotConnected
            viewModel.answer(item, text = text)
            assertEquals(AnswerAttempt(null, failed = true, text = text?.trim()), viewModel.openDecision.value?.attempt)
            actions.requestResult = ActionResult.Done(Unit)
            viewModel.answer(item, text = text)
            assertEquals(DecisionAnswerParams(decisionId = "b1", text = text?.trim()), actions.requests.last().third)
            assertEquals(null, viewModel.openDecision.value)
        }
    }

    @Test
    fun `the open project's processes are asked for with no processes screen, once per connection`() {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val engine = TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))
        val other = TestFixtures.engine("e2")
        fun processes() = actions.lists.filter { it.second is ProcessScopeRef }
        client.value = ClientState(listOf(engine, other))
        assertEquals("not before a project opens", emptyList<Pair<String, HeldList<*, *>>>(), processes())
        viewModel.openProject(ProjectKey("e2", TestFixtures.P1))
        assertEquals("the open project's engine only", listOf("e2" to ProcessScopeRef(TestFixtures.P1)), processes())
        client.value = ClientState(listOf(engine.copy(name = "again"), other))
        assertEquals(1, processes().size)
        viewModel.openProject(null)
        viewModel.openProject(ProjectKey("e1", TestFixtures.P1))
        assertEquals(listOf("e2" to ProcessScopeRef(TestFixtures.P1), "e1" to ProcessScopeRef(TestFixtures.P1)), processes())
        client.value = ClientState(listOf(engine.copy(status = EngineStatus.Reconnecting), other))
        client.value = ClientState(listOf(engine, other))
        assertEquals("asked again after the engine came back", 3, processes().size)
    }

    @Test
    fun `the plans of the engine's projects are asked for once per connection`() {
        SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val engine = TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))
        client.value = ClientState(listOf(engine))
        client.value = ClientState(listOf(engine.copy(name = "again")))
        assertEquals(listOf("e1" to PlanScopeRef(TestFixtures.P1)), actions.lists)
        client.value = ClientState(listOf(engine.copy(status = EngineStatus.Reconnecting)))
        client.value = ClientState(listOf(engine))
        assertEquals("asked again after the engine came back", 2, actions.lists.size)
    }

    @Test
    fun `each action goes to its session's engine`() {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val ref = SessionRef("e2", "s9")
        SessionAction.entries.forEach { viewModel.perform(ref, it) }
        assertEquals(
            listOf("start e2/s9", "close e2/s9", "clear e2/s9", "dismiss e2/s9", "delete e2/s9", "footprint true e2/s9", "footprint false e2/s9"),
            actions.calls,
        )
    }

    @Test
    fun `what went wrong comes out as a problem`() = runTest(dispatcher) {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        val ref = SessionRef("e1", "s")
        actions.result = ActionResult.Unavailable
        viewModel.perform(ref, SessionAction.Close)
        actions.result = ActionResult.NotConnected
        viewModel.perform(ref, SessionAction.Clear)
        actions.result = ActionResult.Failed(CallException.Disconnected("session.delete", null))
        viewModel.perform(ref, SessionAction.Delete)
        actions.result = ActionResult.Done(Unit)
        viewModel.perform(ref, SessionAction.Start)
        val detail = Text(code = "session_busy", text = "The session is busy")
        actions.result = ActionResult.Failed(CallException.Remote("session.dismiss", RpcError(RpcErrorCode.Conflict, "busy", detail = detail)))
        viewModel.perform(ref, SessionAction.Dismiss)
        assertEquals(
            listOf(ActionProblem.Unavailable, ActionProblem.NotConnected, ActionProblem.Failed(), ActionProblem.Failed(EngineRefusal.Detail(detail))),
            problems,
        )
        job.cancel()
    }

    @Test
    fun `a created session comes out to be opened, a blank name lets the host choose`() = runTest(dispatcher) {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val created = mutableListOf<SessionRef>()
        val job = launch { viewModel.created.collect { created += it } }
        viewModel.create("e1", "p1", "  ")
        viewModel.create("e1", "p1", " api ")
        assertEquals(listOf("create e1 p1 null", "create e1 p1 api"), actions.calls)
        assertEquals(listOf(SessionRef("e1", "new"), SessionRef("e1", "new")), created)
        job.cancel()
    }

    @Test
    fun `a session of the catalogue's agent is created with its id, Fake ACP included`() = runTest(dispatcher) {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val created = mutableListOf<SessionRef>()
        val job = launch { viewModel.created.collect { created += it } }
        viewModel.create("e1", "p1", "", agent = "fake-acp")
        viewModel.create("e1", "p1", "default")
        assertEquals(listOf("create e1 p1 null agent=fake-acp", "create e1 p1 default"), actions.calls)
        assertEquals(2, created.size)
        job.cancel()
    }

    @Test
    fun `a session in a subfolder sends it`() = runTest(dispatcher) {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val created = mutableListOf<SessionRef>()
        val job = launch { viewModel.created.collect { created += it } }
        viewModel.create("e1", "p1", "", subfolder = " api/v2 ")
        assertEquals(listOf("create e1 p1 null cwd=api/v2"), actions.calls)
        assertEquals(listOf(SessionRef("e1", "new")), created)
        job.cancel()
    }

    @Test
    fun `a session in the project drafted is made with it by one project create, as its main session, started and opened`() = runTest(dispatcher) {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val created = mutableListOf<SessionRef>()
        val problems = mutableListOf<ActionProblem>()
        val jobs = listOf(launch { viewModel.created.collect { created += it } }, launch { viewModel.problems.collect { problems += it } })
        val draft = NewProjectDraft(" web ", " /home/me/web/ ")
        val result = viewModel.createInNewProject("e1", draft, " api ", agent = "fake-acp", subfolder = " server ")
        assertEquals(ActionResult.Done(SessionRef("e1", "main")), result)
        // One `project.create`, trimmed, carrying the session: no `session.create`, no `project.update`.
        assertEquals(listOf("project e1 web /home/me/web"), actions.calls)
        assertEquals(listOf(ProjectMainSession(name = "api", agent = "fake-acp", cwd = "server", start = true)), actions.mainSessions)
        assertEquals("opened as a session made by session.create", listOf(SessionRef("e1", "main")), created)

        // No name typed and the root: the session carries the project's name, at the root.
        actions.calls.clear()
        viewModel.createInNewProject("e1", draft, "  ", agent = "claude_code")
        assertEquals(listOf("project e1 web /home/me/web"), actions.calls)
        assertEquals(ProjectMainSession(agent = "claude_code", start = true), actions.mainSessions.last())
        assertEquals(2, created.size)
        assertEquals(emptyList<ActionProblem>(), problems)
        jobs.forEach { it.cancel() }
    }

    @Test
    fun `a project the engine refuses with its session opens nothing, and the form says why`() = runTest(dispatcher) {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val created = mutableListOf<SessionRef>()
        val problems = mutableListOf<ActionProblem>()
        val jobs = listOf(launch { viewModel.created.collect { created += it } }, launch { viewModel.problems.collect { problems += it } })
        val refused = ActionResult.Failed(CallException.Remote("project.create", RpcError(RpcErrorCode.InvalidParams, "bad folder")))
        actions.projectCreated = refused
        assertEquals(refused, viewModel.createInNewProject("e1", NewProjectDraft("web", "/home/me/web"), "", agent = null))
        assertEquals(listOf("project e1 web /home/me/web"), actions.calls)
        assertEquals(emptyList<SessionRef>(), created)
        assertEquals("the form shows it, not the snackbar", emptyList<ActionProblem>(), problems)

        // «Crear» again asks for the same project, so one whose answer was lost is not made twice.
        actions.projectCreated = ActionResult.Done(SessionRef("e1", "main"))
        repeat(2) { viewModel.createInNewProject("e1", NewProjectDraft("web", "/home/me/web"), "", agent = null) }
        assertEquals(actions.projectIds[0], actions.projectIds[1])
        assertNotEquals("made: the next one is another", actions.projectIds[1], actions.projectIds[2])
        jobs.forEach { it.cancel() }
    }

    @Test
    fun `asking again for a session whose answer was lost gives the same id, and changed or made, another`() {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        actions.created = ActionResult.Failed(CallException.Disconnected("session.create", null))
        viewModel.create("e1", "p1", "api")
        viewModel.create("e1", "p1", "api", agent = "codex")
        actions.created = ActionResult.Done(SessionRef("e1", "new"))
        repeat(2) { viewModel.create("e1", "p1", "api", agent = "codex") }
        val (first, changed, again, next) = actions.sessionIds
        assertNotEquals(first, changed)
        assertEquals(changed, again)
        assertNotEquals(again, next)
    }

    @Test
    fun `what the form needs of the agents is asked for each time it shows a connected engine`() {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1"),
                TestFixtures.engine("down", status = EngineStatus.Unreachable),
            ),
        )
        viewModel.loadAgents("e1")
        viewModel.loadAgents("down")
        viewModel.loadAgents("e1")
        // With what decides which agents it lists and the one it starts on.
        val asked = listOf(AgentCatalogRef, AgentSettingsRef, StartingAgentsRef).map { "e1" to it }
        assertEquals(asked + asked, actions.lists.filter { it.second !is PlanScopeRef })
    }

    @Test
    fun `each connected session without a chat held gets its newest page once, for its last message`() {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val chat = ai.koecode.state.chat.SessionChat().upsert(ai.koecode.state.chat.ChatEntry.Assistant("a", "held", 1, 1, "hi"))
        client.value = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"), TestFixtures.session("held")), chats = mapOf("held" to chat)),
                TestFixtures.engine("down", status = ai.koecode.state.EngineStatus.Unreachable, sessions = listOf(TestFixtures.session("d"))),
            ),
        )
        // The same state again (a later change): nothing is asked twice.
        client.value = client.value.copy(engines = client.value.engines.reversed())
        assertEquals(listOf(SessionRef("e1", "s")), actions.loaded)
    }

    @Test
    fun `a last message in flight does not hold up the plans`() {
        val held = CompletableDeferred<ActionResult<Unit>>()
        actions.chat = { held.await() }
        SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        client.value = ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))))
        assertEquals(listOf(SessionRef("e1", "s")), actions.loaded)
        // The chat has not answered: the plans of the host that now offers them are asked anyway.
        client.value = ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))))
        assertEquals(listOf("e1" to PlanScopeRef(TestFixtures.P1)), actions.lists)
        held.complete(ActionResult.Done(Unit))
    }

    @Test
    fun `a last message that did not load is asked again on the next change`() {
        actions.chat = { ActionResult.Failed(CallException.Timeout("chat.history", 1)) }
        SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val engine = TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))
        client.value = ClientState(listOf(engine))
        actions.chat = { ActionResult.Done(Unit) }
        client.value = ClientState(listOf(engine.copy(name = "again")))
        client.value = ClientState(listOf(engine.copy(name = "once more")))
        assertEquals("asked again once after it failed", listOf(SessionRef("e1", "s"), SessionRef("e1", "s")), actions.loaded)
    }

    @Test
    fun `the sessions on screen are watched`() {
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val visible = setOf(SessionRef("e1", "a"), SessionRef("e2", "b"))
        viewModel.watch(visible)
        assertEquals(visible, actions.watched)
    }

    @Test
    fun `the tapped band ensures Koe on its engine only until listed and opens the returned chat`() = runTest(dispatcher) {
        val opened = mutableListOf<SessionRef>()
        client.value = ClientState(listOf(koeEngine(), TestFixtures.engine("e2", projects = emptyList())))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        val job = launch { viewModel.created.collect { opened += it } }
        actions.requestResult = ActionResult.Done(KoeEnsureResult(session = TestFixtures.koeSession("k2"), created = true))
        viewModel.openKoe("e2")
        viewModel.openKoe("e1")
        assertEquals(listOf(Triple("e2", RpcMethods.KoeEnsure.name, KoeEnsureParams() as KoeValueConvertible)), actions.requests)
        assertEquals(listOf(SessionRef("e2", "k2"), SessionRef("e1", "koe")), opened)
        job.cancel()
    }

    @Test
    fun `when the engine gives no Koe, the alert says why, as the iPhone's`() {
        client.value = ClientState(listOf(TestFixtures.engine("e1", projects = emptyList())))
        val viewModel = SessionsViewModel(client, actions, prefs, modelDispatcher = dispatcher)
        actions.requestResult = ActionResult.Failed(CallException.Remote("koe.ensure", RpcError(RpcErrorCode.Unavailable, "no agent")))
        viewModel.openKoe("e1")
        assertEquals(R.string.engine_koe_unavailable, viewModel.koeFailure.value)
        viewModel.dismissKoeFailure()
        assertEquals(null, viewModel.koeFailure.value)

        client.value = ClientState(listOf(TestFixtures.engine("e1", projects = emptyList(), status = EngineStatus.Reconnecting)))
        viewModel.openKoe("e1")
        assertEquals("no engine connected: nothing sent", R.string.engine_koe_no_connection, viewModel.koeFailure.value)
        assertEquals(1, actions.requests.size)
    }

    @Test
    fun `koe ensure's failures read as the iPhone's KoeEnsureFailure`() {
        fun remote(code: RpcErrorCode) = ActionResult.Failed(CallException.Remote("koe.ensure", RpcError(code, "no")))
        assertEquals(R.string.engine_koe_unavailable, SessionsViewModel.koeEnsureFailure(remote(RpcErrorCode.Unavailable)))
        assertEquals(R.string.engine_koe_failed, SessionsViewModel.koeEnsureFailure(remote(RpcErrorCode.Internal)))
        assertEquals(R.string.engine_koe_no_connection, SessionsViewModel.koeEnsureFailure(ActionResult.NotConnected))
        assertEquals(R.string.engine_koe_no_connection, SessionsViewModel.koeEnsureFailure(ActionResult.Failed(CallException.Timeout("koe.ensure", 1000))))
        assertEquals(
            R.string.engine_koe_no_connection,
            SessionsViewModel.koeEnsureFailure(ActionResult.Failed(CallException.Disconnected("koe.ensure", reason = null))),
        )
    }
}
