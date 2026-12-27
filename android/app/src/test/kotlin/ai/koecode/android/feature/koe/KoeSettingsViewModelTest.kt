// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.TestFixtures.withKoe
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.held
import ai.koecode.connection.CallException
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.KoeAgentOption
import ai.koecode.koewire.KoeAgentState
import ai.koecode.koewire.KoeUpdateAgentParams
import ai.koecode.koewire.KoeUpdateAgentResult
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.state.koe.KoeAgentChoice
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * Koe's agent against fake engines. Every confirmed change sends one
 * `koe.update_agent`. The picker follows what the engine answered or announced, and a
 * refusal leaves the engine's value with its reason.
 */
class KoeSettingsViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val store = ViewModelStore()
    private val calls = FakeEngineCalls()

    @After fun clear() = store.clear()

    private val agents = listOf(
        KoeAgentOption("claude_code", "Claude Code", AgentProvider.ClaudeCode, KoeAgentState.Available),
        KoeAgentOption("codex", "Codex", AgentProvider.Codex, KoeAgentState.Available),
        KoeAgentOption("opencode", "OpenCode", AgentProvider.Opencode, KoeAgentState.NotInstalled),
    )
    private val onClaude = KoeAgentChoice("claude_code", KoeAgentState.Available, agents)

    private fun engine(
        id: String = "e1",
        agent: KoeAgentChoice? = onClaude,
        status: EngineStatus = EngineStatus.Connected,
    ): EngineView {
        val engine = TestFixtures.engine(id, status = status)
            .withKoe(agent = agent, seq = 10)
        return engine
    }

    private val client = MutableStateFlow(ClientState(listOf(engine())))

    private fun viewModel(engineId: String? = null) = store.held { KoeSettingsViewModel(client, calls, engineId) }

    private fun page(vm: KoeSettingsViewModel) = vm.state.value

    private fun agent(vm: KoeSettingsViewModel) = page(vm).agent as KoeAgentSection.Ready

    /** `koe.agent` read again after Koe's session changed agent. */
    private fun agentRead(to: KoeAgentChoice) {
        client.value = ClientState(client.value.engines.map { e -> e.copy(state = e.state.withKoe { it.copy(agent = to) }) })
    }

    private fun refused(method: String, detail: String) =
        ActionResult.Failed(CallException.Remote(method, RpcError(RpcErrorCode.InvalidParams, detail, detail = Text(code = "x", text = detail))))

    @Test
    fun `the default field shows the agent Koe uses`() {
        val vm = viewModel()
        assertEquals("claude_code", agent(vm).field.current?.id)
    }

    @Test
    fun `offline the agent is read only`() {
        client.value = ClientState(listOf(engine(status = EngineStatus.Disconnected)))
        val vm = viewModel()
        assertFalse(page(vm).online)
        vm.pickAgent("codex")
        assertTrue(calls.calls.isEmpty())
    }

    @Test
    fun `the agent not read yet is loading, and offline while the engine is away`() {
        client.value = ClientState(listOf(engine(agent = null)))
        val vm = viewModel()
        assertEquals(KoeAgentSection.Loading, page(vm).agent)
        client.value = ClientState(listOf(engine(agent = null, status = EngineStatus.Disconnected)))
        assertEquals(KoeAgentSection.Offline, page(vm).agent)
    }

    @Test
    fun `the agent changes only once confirmed, and shows the engine's answer`() {
        calls.answer(RpcMethods.KoeUpdateAgent, KoeUpdateAgentResult("codex", changed = true))
        val vm = viewModel()
        // Not installed, or Koe's agent already: nothing to confirm.
        vm.pickAgent("opencode")
        vm.pickAgent("claude_code")
        assertNull(vm.confirming.value)

        vm.pickAgent("codex")
        assertEquals("Codex", vm.confirming.value?.name)
        vm.cancelAgent()
        assertNull(vm.confirming.value)
        assertTrue(calls.calls.isEmpty())

        vm.pickAgent("codex")
        vm.confirmAgent()
        assertEquals(listOf(RpcMethods.KoeUpdateAgent.name to KoeUpdateAgentParams("codex")), calls.calls)
        assertEquals("codex", agent(vm).field.current?.id)
        // The engine's read after Koe's session moved stands from then on.
        agentRead(KoeAgentChoice("codex", KoeAgentState.Available, agents))
        assertEquals("codex", agent(vm).field.current?.id)
    }

    @Test
    fun `a refused agent goes back to the previous one, with the engine's reason`() {
        calls.answers[RpcMethods.KoeUpdateAgent.name] = { refused(RpcMethods.KoeUpdateAgent.name, "Koe is working") }
        val vm = viewModel()
        vm.pickAgent("codex")
        vm.confirmAgent()
        assertEquals("claude_code", agent(vm).field.current?.id)
        assertTrue(vm.problem.value is ActionProblem.Failed)
    }

    @Test
    fun `a saved agent that is no longer available shows with its state`() {
        agentRead(KoeAgentChoice("codex", KoeAgentState.SignedOut, agents))
        val field = agent(viewModel()).field
        assertEquals(KoeAgentState.SignedOut, field.current?.state)
        assertTrue(field.blocked)
        // None yet: no Koe was created on this engine.
        agentRead(KoeAgentChoice(null, null, agents))
        assertNull(KoeAgentField.of(client.value.engines.single().state.koe.agent!!).current)
    }

    @Test
    fun `switching engines drops a pending confirmation and uses the selected agent`() {
        client.value = ClientState(listOf(engine(), engine(id = "e2", agent = onClaude.copy(agent = "codex"))))
        val vm = viewModel()
        assertEquals("e1", vm.state.value.engineId)
        vm.pickAgent("codex")
        vm.selectEngine("e2")
        vm.confirmAgent()
        assertTrue(calls.calls.isEmpty())
        assertEquals("codex", agent(vm).field.current?.id)
    }
}
