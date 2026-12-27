// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.agents

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.feature.agents.AgentFixtures.catalog
import ai.koecode.android.feature.agents.AgentFixtures.settings
import ai.koecode.android.held
import ai.koecode.connection.CallException
import ai.koecode.koewire.AgentConfigUpdate
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentSettingsField
import ai.koecode.koewire.AgentsAddParams
import ai.koecode.koewire.AgentsAddResult
import ai.koecode.koewire.AgentsRemoveParams
import ai.koecode.koewire.AgentsRemoveResult
import ai.koecode.koewire.AgentsUpdateSettingsParams
import ai.koecode.koewire.AgentsUpdateSettingsResult
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.agents.AgentSettingsRef
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * Settings › Agentes against a fake engine: every change is one call, and what the page shows after it is what the
 * engine answered. Only the engine selection is a local preference.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class AgentSettingsViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val store = ViewModelStore()
    private val calls = FakeEngineCalls()

    @After fun clear() = store.clear()

    private fun engine(
        id: String = "e1",
        agents: List<CatalogAgent>? = catalog,
        with: AgentSettings? = settings,
        status: EngineStatus = EngineStatus.Connected,
    ): EngineView {
        val base = TestFixtures.engine(id, status = status)
        return base.copy(state = base.state.copy(agentCatalog = agents, agentSettings = with))
    }

    private val client = MutableStateFlow(ClientState(listOf(engine())))

    private fun viewModel(engineId: String? = null) = store.held { AgentSettingsViewModel(client, calls, engineId) }

    private fun row(vm: AgentSettingsViewModel, id: String) = ready(vm).page.run { (detected + more).single { it.id == id } }

    private fun ready(vm: AgentSettingsViewModel) = vm.state.value.content as AgentsContent.Ready

    /** The engine takes every write and answers the settings with it applied, as the real one. */
    private fun engineApplies() {
        calls.answers[RpcMethods.AgentsUpdateSettings.name] = { params ->
            val p = params as AgentsUpdateSettingsParams
            var next = client.value.engine("e1")!!.state.agentSettings!!
            p.sessionAgent?.let { next = next.copy(sessionAgent = it, sessionAgentSaved = true) }
            p.planAgent?.let { next = next.copy(planAgent = it) }
            p.coAuthorship?.let { next = next.copy(coAuthorship = it) }
            p.agents.orEmpty().forEach { update -> next = next.copy(agents = next.agents.map { if (it.id == update.id) apply(it, update) else it }) }
            ActionResult.Done(AgentsUpdateSettingsResult(next, changed = true))
        }
    }

    private fun apply(config: ai.koecode.koewire.AgentConfig, u: AgentConfigUpdate) = config.copy(
        permissionMode = u.permissionMode ?: config.permissionMode,
        model = if (u.reset?.contains(AgentSettingsField.Model) == true) null else u.model ?: config.model,
        effort = if (u.reset?.contains(AgentSettingsField.Effort) == true) null else u.effort ?: config.effort,
        newSession = u.newSession ?: config.newSession,
        plans = u.plans ?: config.plans,
    )

    /** The engine's event of its new settings, as `agents.settings_changed` leaves them in the state. */
    private fun settingsChanged(to: AgentSettings) {
        client.value = ClientState(client.value.engines.map { if (it.engineId == "e1") it.copy(state = it.state.withAgentSettings(to)) else it })
    }

    private fun refused(method: String, detail: String) =
        ActionResult.Failed(CallException.Remote(method, RpcError(RpcErrorCode.InvalidParams, detail, detail = Text(code = "x", text = detail))))

    private fun writes() = calls.calls.toList()

    private fun sent(): KoeValueConvertible = writes().last().second

    /** Holds each answer of [method] until the test completes its gate, in order. */
    private fun gated(method: String): MutableList<CompletableDeferred<Unit>> {
        val gates = mutableListOf<CompletableDeferred<Unit>>()
        calls.before = { called, _ -> if (called == method) CompletableDeferred<Unit>().also { gates += it }.await() }
        return gates
    }

    @Test
    fun `the accordion loads both lists and keeps catalogue order`() {
        client.value = ClientState(listOf(engine(agents = null, with = null)))
        val vm = viewModel()
        assertEquals(AgentsContent.Loading, vm.state.value.content)
        assertEquals(listOf(AgentCatalogRef, AgentSettingsRef), calls.loaded.distinct())
        client.value = ClientState(listOf(engine()))
        val page = ready(vm).page
        assertEquals("claude_code", page.detected.single { it.sessionDefault }.id)
        assertEquals(listOf("claude_code", "codex", "opencode", "fake-acp"), page.detected.map { it.id })
        assertFalse(vm.state.value.showsEnginePicker)
    }

    @Test
    fun `an unknown agent opens and saves its mode, and the page shows it after`() {
        engineApplies()
        val vm = viewModel()
        assertEquals("Fake ACP", row(vm, "fake-acp").agent.name)
        vm.change("fake-acp", AgentChange.Mode(PermissionMode.Unknown("yolo")))
        assertEquals(AgentsUpdateSettingsParams(agents = listOf(AgentConfigUpdate("fake-acp", permissionMode = PermissionMode.Unknown("yolo")))), sent())
        assertEquals(PermissionMode.Unknown("yolo"), row(vm, "fake-acp").chosenMode())
    }

    @Test
    fun `every setting is one call and reads back the engine's answer`() {
        engineApplies()
        val vm = viewModel()
        fun entry(id: String) = AgentEntry.of(ready(vm).catalog, ready(vm).settings, id)!!

        vm.change("codex", AgentChange.Mode(PermissionMode.Plan))
        assertEquals(PermissionMode.Plan, entry("codex").chosenMode())
        vm.change("codex", AgentChange.Model("gpt-5"))
        assertEquals("gpt-5", entry("codex").chosenModel())
        vm.change("codex", AgentChange.Model(null))
        assertEquals(AgentsUpdateSettingsParams(agents = listOf(AgentConfigUpdate("codex", reset = listOf(AgentSettingsField.Model)))), sent())
        // Each answer stands over the settings held when it was sent: the engine's event replaces it.
        settingsChanged(ready(vm).settings)
        assertNull(entry("codex").chosenModel())
        vm.change("codex", AgentChange.NewSession(false))
        assertFalse(entry("codex").shownInNewSession)
        settingsChanged(ready(vm).settings)
        vm.change("codex", AgentChange.Plans(false))
        assertEquals(false, entry("codex").config?.plans)
        settingsChanged(ready(vm).settings)

        vm.change(CommonChange.SessionAgent("codex"))
        assertEquals(AgentsUpdateSettingsParams(sessionAgent = "codex"), sent())
        assertEquals("codex", ready(vm).settings.sessionAgent)
        settingsChanged(ready(vm).settings)
        vm.change(CommonChange.PlanAgent("opencode"))
        assertEquals("opencode", ready(vm).settings.planAgent)
        settingsChanged(ready(vm).settings)
        vm.change(CommonChange.CoAuthorship(false))
        assertEquals(AgentsUpdateSettingsParams(coAuthorship = false), sent())
        assertFalse(ready(vm).settings.coAuthorship)
        assertEquals(8, calls.names().count { it == RpcMethods.AgentsUpdateSettings.name })
        assertEquals("claude_code", ready(vm).page.detected.first().id)
    }

    @Test
    fun `the effort saves through agents_update_settings and follows the engine's events`() {
        engineApplies()
        val vm = viewModel()
        fun codex() = row(vm, "codex")
        assertEquals(listOf(null, "low", "medium", "high"), codex().effortChoices().map { it.value })
        assertNull(codex().chosenEffort())

        vm.change("codex", AgentChange.Effort("high"))
        assertEquals(AgentsUpdateSettingsParams(agents = listOf(AgentConfigUpdate("codex", effort = "high"))), sent())
        assertEquals("high", codex().chosenEffort())
        settingsChanged(ready(vm).settings)
        vm.change("codex", AgentChange.Effort(null))
        assertEquals(AgentsUpdateSettingsParams(agents = listOf(AgentConfigUpdate("codex", reset = listOf(AgentSettingsField.Effort)))), sent())
        assertNull(codex().chosenEffort())
        settingsChanged(ready(vm).settings)

        // Another client saves «Low» (agents.settings_changed): the open page shows it.
        val held = client.value.engine("e1")!!.state.agentSettings!!
        settingsChanged(held.copy(agents = held.agents.map { if (it.id == "codex") it.copy(effort = "low", effectiveEffort = "low") else it }))
        assertEquals("low", codex().chosenEffort())

        // The catalogue changes (agents.changed): the field follows its levels, and goes when the agent lists none.
        fun catalogChanged(to: List<CatalogAgent>) {
            client.value = ClientState(client.value.engines.map { it.copy(state = it.state.copy(agentCatalog = to)) })
        }
        catalogChanged(catalog.map { if (it.id == "codex") it.copy(efforts = it.efforts!! + ai.koecode.koewire.PlanModelOption("xhigh", "Extra high")) else it })
        assertEquals("xhigh", codex().effortChoices().last().value)
        catalogChanged(catalog.map { if (it.id == "codex") it.copy(efforts = null) else it })
        assertTrue(codex().effortChoices().isEmpty())
    }

    @Test
    fun `a refused write goes back to the engine's value and says why, the last write of a control wins`() {
        val gates = gated(RpcMethods.AgentsUpdateSettings.name)
        calls.answers[RpcMethods.AgentsUpdateSettings.name] = { refused(RpcMethods.AgentsUpdateSettings.name, "Codex does not offer that mode") }
        val vm = viewModel()
        fun codexMode() = AgentEntry.of(ready(vm).catalog, ready(vm).settings, "codex")!!.chosenMode()

        vm.change("codex", AgentChange.Mode(PermissionMode.Plan))
        vm.change("codex", AgentChange.Mode(PermissionMode.BypassPermissions))
        assertEquals("in flight: the new value", PermissionMode.BypassPermissions, codexMode())
        gates[0].complete(Unit)
        assertEquals("an older write's answer changes nothing", PermissionMode.BypassPermissions, codexMode())
        assertNull(vm.problem.value)
        gates[1].complete(Unit)
        assertEquals(PermissionMode.AutoMode, codexMode())
        assertEquals(ActionProblem.Failed(EngineRefusal.Detail(Text(code = "x", text = "Codex does not offer that mode"))), vm.problem.value)
        vm.dismissProblem()
        assertNull(vm.problem.value)
    }

    @Test
    fun `adding an agent sends the command split, keeps the form with the engine's reason, never twice`() {
        val gates = gated(RpcMethods.AgentsAdd.name)
        calls.answers[RpcMethods.AgentsAdd.name] = { refused(RpcMethods.AgentsAdd.name, "npx is a package launcher") }
        val vm = viewModel()
        vm.openAddAgent()
        vm.addAgent("", "qwen --acp")
        assertTrue("nothing sent with an empty name", writes().isEmpty())
        vm.addAgent("Qwen", "npx qwen")
        vm.addAgent("Qwen", "npx qwen")
        assertEquals(1, writes().size)
        assertEquals(AgentsAddParams("Qwen", "npx", listOf("qwen")), sent())
        assertTrue(vm.addForm.value!!.sending)
        gates.single().complete(Unit)
        calls.before = { _, _ -> }
        assertEquals(ActionProblem.Failed(EngineRefusal.Detail(Text(code = "x", text = "npx is a package launcher"))), vm.addForm.value?.problem)

        calls.answers[RpcMethods.AgentsAdd.name] = { ActionResult.Done(AgentsAddResult(AgentFixtures.agent("user-qwen-code", "Qwen Code"))) }
        vm.addAgent("Qwen Code", "qwen --acp")
        assertEquals(AgentsAddParams("Qwen Code", "qwen", listOf("--acp")), sent())
        assertNull("taken: the form closes", vm.addForm.value)
        assertEquals("Qwen Code", vm.added.value)
        vm.dismissAdded()
        assertNull(vm.added.value)
    }

    /** The engine's catalogue with no [agentId] in it, as `agents.changed` leaves it. */
    private fun removed(agentId: String, status: EngineStatus = EngineStatus.Connected) {
        client.value = ClientState(listOf(engine(agents = catalog.filter { it.id != agentId }, status = status)))
    }

    @Test
    fun `a refusal leaves the user agent in the list with the reason`() {
        calls.answers[RpcMethods.AgentsRemove.name] = { refused(RpcMethods.AgentsRemove.name, "in use") }
        val vm = viewModel()
        assertTrue(row(vm, "user-grok").userAdded)
        vm.removeAgent("user-grok")
        assertTrue(row(vm, "user-grok").userAdded)
        assertEquals(ActionProblem.Failed(EngineRefusal.Detail(Text(code = "x", text = "in use"))), vm.problem.value)

        calls.answers[RpcMethods.AgentsRemove.name] = { ActionResult.Done(AgentsRemoveResult()) }
        vm.removeAgent("user-grok")
        assertEquals(AgentsRemoveParams("user-grok"), sent())
        removed("user-grok")
        assertTrue(ready(vm).page.more.none { it.id == "user-grok" })
    }

    @Test
    fun `removal from another client drops the row until the agent comes back`() {
        val vm = viewModel()
        removed("fake-acp")
        assertTrue(ready(vm).page.detected.none { it.id == "fake-acp" })
        client.value = ClientState(listOf(engine()))
        assertTrue(row(vm, "fake-acp").choice.canCreate)
    }

    @Test
    fun `removal leaves no stale row regardless of event order`() {
        calls.answers[RpcMethods.AgentsRemove.name] = { ActionResult.Done(AgentsRemoveResult()) }
        for (eventFirst in listOf(true, false)) {
            client.value = ClientState(listOf(engine()))
            store.clear()
            val gates = gated(RpcMethods.AgentsRemove.name)
            val vm = viewModel()
            vm.removeAgent("user-grok")
            if (eventFirst) removed("user-grok")
            gates.single().complete(Unit)
            if (!eventFirst) removed("user-grok")
            assertTrue(ready(vm).catalog.none { it.id == "user-grok" })
        }
    }

    @Test
    fun `unpairing falls back to the remaining engine`() {
        client.value = ClientState(listOf(engine(), engine("e2")))
        val vm = viewModel("e2")
        assertEquals("e2", vm.state.value.engineId)
        client.value = ClientState(listOf(engine()))
        assertEquals("e1", vm.state.value.engineId)
    }

    @Test
    fun `the list waits while the app starts and handles read errors and going offline`() {
        // The app starting again on the page: paired, with no engine in the state yet.
        client.value = ClientState()
        val vm = viewModel("e1")
        assertEquals(AgentsContent.NoEngine, vm.state.value.content)

        client.value = ClientState(listOf(engine(agents = null, with = null, status = EngineStatus.Disconnected)))
        assertEquals(AgentsContent.Offline, vm.state.value.content)

        calls.listResult = ActionResult.NotConnected
        client.value = ClientState(listOf(engine(agents = null, with = null)))
        assertEquals(AgentsContent.Failed, vm.state.value.content)

        // The last read, offline, has no such agent: only the engine, connected, says it is gone.
        removed("codex", status = EngineStatus.Disconnected)
        assertFalse(ready(vm).online)

        client.value = ClientState(listOf(engine()))
        assertEquals("codex", row(vm, "codex").id)
        removed("codex")
        assertTrue(ready(vm).catalog.none { it.id == "codex" })
    }

    @Test
    fun `search reads the catalogue again and reports no new agents or a failure`() {
        val vm = viewModel()
        calls.loaded.clear()
        vm.recheck()
        assertEquals(listOf(AgentCatalogRef), calls.loaded)
        assertTrue(vm.unchanged.value)
        calls.listResult = ActionResult.NotConnected
        vm.recheck()
        assertEquals(ActionProblem.NotConnected, vm.problem.value)
        assertFalse(vm.unchanged.value)
    }

    @Test
    fun `an offline engine shows the last read read only`() {
        client.value = ClientState(listOf(engine(agents = null, with = null, status = EngineStatus.Disconnected)))
        assertEquals(AgentsContent.Offline, viewModel().state.value.content)
        store.clear()

        client.value = ClientState(listOf(engine(status = EngineStatus.Disconnected)))
        val offline = ready(viewModel())
        assertFalse(offline.online)
        assertEquals("claude_code", offline.settings.sessionAgent)
    }

    @Test
    fun `the saved engine stays selected while offline and another can still be chosen`() {
        client.value = ClientState(listOf(engine(), engine("e2", status = EngineStatus.Disconnected)))
        var saved = "e2"
        val vm = store.held { AgentSettingsViewModel(client, calls, savedEngine = { saved }, rememberEngine = { saved = it }) }
        assertEquals("e2", vm.state.value.engineId)
        assertFalse(ready(vm).online)
        vm.selectEngine("e1")
        assertEquals("e1", saved)
        assertTrue(ready(vm).online)
    }

    @Test
    fun `with two engines, the picker shows and another engine shows its own agents and default`() {
        val other = settings.copy(sessionAgent = "codex")
        client.value = ClientState(listOf(engine(), engine("e2", with = other).copy(name = "Linux")))
        val vm = viewModel()
        assertTrue(vm.state.value.showsEnginePicker)
        assertEquals("e1", vm.state.value.engineId)
        vm.selectEngine("e2")
        assertEquals("e2", vm.state.value.engineId)
        assertTrue(row(vm, "codex").sessionDefault)
    }

    @Test
    fun `with two engines each expanded row only sends changes to the chosen one`() {
        val other = settings.copy(agents = settings.agents.map { if (it.id == "codex") it.copy(permissionMode = PermissionMode.Plan) else it })
        client.value = ClientState(listOf(engine(), engine("e2", with = other)))
        val list = viewModel()
        list.selectEngine("e2")
        val page = list
        assertEquals("e2", page.state.value.engineId)
        assertEquals(PermissionMode.Plan, row(page, "codex").chosenMode())

        calls.answers[RpcMethods.AgentsUpdateSettings.name] = { refused(RpcMethods.AgentsUpdateSettings.name, "no") }
        page.change("codex", AgentChange.Mode(PermissionMode.BypassPermissions))
        assertEquals("e2", calls.callEngines.last())
        assertEquals("refused: the engine's value again", PermissionMode.Plan, row(page, "codex").chosenMode())
        assertEquals(ActionProblem.Failed(EngineRefusal.Detail(Text(code = "x", text = "no"))), page.problem.value)
        assertEquals("e2", list.state.value.engineId)
    }
}
