// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionAnswerParams
import ai.koecode.koewire.DecisionKind
import ai.koecode.koewire.DecisionListResult
import ai.koecode.koewire.DecisionPauseParams
import ai.koecode.koewire.DecisionPaused
import ai.koecode.koewire.DecisionRemoved
import ai.koecode.koewire.DecisionStatus
import ai.koecode.koewire.DecisionUpsert
import ai.koecode.koewire.DecisionUrgency
import ai.koecode.koewire.KoeAgentOption
import ai.koecode.koewire.KoeAgentResult
import ai.koecode.koewire.KoeAgentState
import ai.koecode.koewire.KoeUpdateAgentParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.SessionListResult
import ai.koecode.koewire.SessionRole
import ai.koecode.state.koe.DecisionInbox
import ai.koecode.state.koe.DecisionInboxRef
import ai.koecode.state.koe.KoeAgentChoice
import ai.koecode.state.koe.KoeAgentRef
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/** Koe's state per engine: its agent, its open escalations and «Pause Koe», loaded with the sessions and kept by events. */
@OptIn(ExperimentalCoroutinesApi::class)
class KoeStateTest {
    private val claude = KoeAgentOption("claude_code", "Claude Code", AgentProvider.ClaudeCode, KoeAgentState.Available)
    private val codex = KoeAgentOption("codex", "Codex", AgentProvider.Codex, KoeAgentState.Available)

    private fun decision(
        id: String,
        createdAt: Long,
        urgency: DecisionUrgency = DecisionUrgency.Normal,
        status: DecisionStatus = DecisionStatus.Open,
    ) = Decision(
        id = id, kind = DecisionKind.Decision, title = "Item $id", context = "", options = emptyList(), urgency = urgency,
        status = status, createdAt = createdAt,
    )

    private fun koeSession(rev: Long = 1, provider: AgentProvider? = AgentProvider.ClaudeCode, agent: String? = null) =
        KoeWire.session(id = KOE, rev = rev, name = "Koe", projectId = null).copy(role = SessionRole.Orchestrator, provider = provider, agent = agent)

    private fun TestScope.rig(): StoreRig {
        val host = FakeHost("engine-1").apply {
            seq = 10
            sessions = listOf(koeSession())
            koeAgent = KoeAgentResult(agent = "claude_code", state = KoeAgentState.Available, agents = listOf(claude, codex))
            decisions = DecisionListResult(
                listOf(decision("late", 20), decision("closed", 1, status = DecisionStatus.Answered), decision("block", 30, DecisionUrgency.Blocking)),
                koePaused = false,
            )
        }
        return storeRig(host)
    }

    private val StoreRig.koe get() = store.state.value.koe

    @Test
    fun `an engine that offers koe gets its inbox, pause and agent with the sessions, without a screen asking`() = runTest {
        val r = rig()
        assertEquals(listOf("block", "late"), r.koe.inbox?.decisions?.map { it.id }, "open only, blocking first, then the oldest")
        assertEquals(false, r.koe.inbox?.paused)
        assertEquals("claude_code", r.koe.agent?.agent)
        assertEquals(listOf("claude_code", "codex"), r.koe.agent?.agents?.map { it.agent })

        // Loaded again on the next connection.
        r.link.drop()
        r.host.decisions = r.host.decisions!!.copy(koePaused = true)
        r.link.connect()
        runCurrent()
        assertEquals(true, r.koe.inbox?.paused)
        assertTrue(r.host.calls(RpcMethods.DecisionList.name).isNotEmpty())
        assertTrue(r.host.calls(RpcMethods.KoeAgent.name).isNotEmpty())
    }

    @Test
    fun `decision paused applies by seq, from any side`() {
        val held = DecisionInboxRef.applyTo(EngineState("e"), DecisionListResult(emptyList(), koePaused = false), 5)
        assertEquals(held, held.reduce(KoeWire.event(DecisionPaused(koePaused = true), seq = 5)), "already in the read")
        val paused = held.reduce(KoeWire.event(DecisionPaused(koePaused = true), seq = 6))
        assertTrue(paused.koe.inbox!!.paused)
        assertFalse(paused.reduce(KoeWire.event(DecisionPaused(koePaused = false), seq = 7)).koe.inbox!!.paused)

        val none = EngineState("e")
        assertEquals(none, none.reduce(KoeWire.event(DecisionPaused(koePaused = true), seq = 9)), "not held: nothing kept")
    }

    @Test
    fun `decision events keep the open items, closed ones leave at once`() {
        val held = DecisionInboxRef.applyTo(EngineState("e"), DecisionListResult(listOf(decision("a", 10)), koePaused = false), 5)
        val state = held.reduceAll(
            listOf(
                KoeWire.event(DecisionUpsert(decision("plan", 5)), seq = 6),
                KoeWire.event(DecisionUpsert(decision("urgent", 50, DecisionUrgency.Blocking)), seq = 7),
                KoeWire.event(DecisionUpsert(decision("a", 10, status = DecisionStatus.Answered)), seq = 8),
            ),
        )
        val inbox = state.koe.inbox!!
        assertEquals(listOf("urgent", "plan"), inbox.decisions.map { it.id })
        assertEquals(8, inbox.seq)

        val removed = state.reduce(KoeWire.event(DecisionRemoved("plan"), seq = 9)).koe.inbox!!
        assertEquals(listOf("urgent"), removed.decisions.map { it.id })
        assertEquals(state, state.reduce(KoeWire.event(DecisionRemoved("urgent"), seq = 8)), "an event already in it")
    }

    @Test
    fun `koe changing its agent reads koe agent again`() = runTest {
        val r = rig()
        r.host.calls.clear()
        r.host.koeAgent = KoeAgentResult(agent = "codex", state = KoeAgentState.Available, agents = listOf(claude, codex))

        // A change of something else in Koe reads nothing.
        r.session.emit(KoeWire.event(ai.koecode.koewire.SessionPatch(KOE, rev = 2, changes = SessionChanges(activity = SessionActivity.Working)), seq = 11))
        runCurrent()
        assertTrue(r.host.calls(RpcMethods.KoeAgent.name).isEmpty())

        r.session.emit(KoeWire.event(ai.koecode.koewire.SessionUpsert(koeSession(rev = 3, provider = AgentProvider.Codex)), seq = 12))
        runCurrent()
        assertEquals(1, r.host.calls(RpcMethods.KoeAgent.name).size)
        assertEquals("codex", r.koe.agent?.agent)
        assertFalse(r.koe.agent!!.stale)
    }

    @Test
    fun `a stale agent is not loaded twice and reloading clears it`() {
        val state = EngineState("e").withSessionList(SessionListResult(listOf(koeSession())), 1)
            .withKoe { it.copy(agent = KoeAgentChoice("claude_code", KoeAgentState.Available, listOf(claude))) }
        val moved = state.reduce(KoeWire.event(ai.koecode.koewire.SessionUpsert(koeSession(rev = 2, provider = AgentProvider.Acp, agent = "gemini")), seq = 2))
        assertEquals(listOf<HeldList<*, *>>(KoeAgentRef), moved.staleLists)
        assertTrue(moved.withReloading(KoeAgentRef).staleLists.isEmpty())
    }

    @Test
    fun `the user's changes go to the engine as decision pause, koe update agent and decision answer`() = runTest {
        val r = rig()
        r.host.calls.clear()
        r.dispatcher.request("engine-1", RpcMethods.DecisionPause, DecisionPauseParams(paused = true))
        r.dispatcher.request("engine-1", RpcMethods.DecisionPause, DecisionPauseParams(paused = false))
        r.dispatcher.request("engine-1", RpcMethods.KoeUpdateAgent, KoeUpdateAgentParams("codex"))
        r.dispatcher.request("engine-1", RpcMethods.DecisionAnswer, DecisionAnswerParams("block", optionIndex = 1))
        assertEquals(
            listOf(RpcMethods.DecisionPause.name, RpcMethods.DecisionPause.name, RpcMethods.KoeUpdateAgent.name, RpcMethods.DecisionAnswer.name),
            r.host.calls.map { it.method },
        )
        assertEquals(DecisionPauseParams(paused = true), r.host.calls[0].params(RpcMethods.DecisionPause))
        assertEquals(DecisionPauseParams(paused = false), r.host.calls[1].params(RpcMethods.DecisionPause))
        assertEquals("codex", r.host.calls[2].params(RpcMethods.KoeUpdateAgent).agent)
        assertEquals(DecisionAnswerParams("block", optionIndex = 1), r.host.calls[3].params(RpcMethods.DecisionAnswer))
    }

    @Test
    fun `the inbox order is blocking first, then the oldest`() {
        val sorted = listOf(decision("new", 9), decision("old", 1), decision("block", 50, DecisionUrgency.Blocking)).sortedWith(DecisionInbox.INBOX_ORDER)
        assertEquals(listOf("block", "old", "new"), sorted.map { it.id })
    }

    private companion object {
        const val KOE = "0c0e0d0a-0000-4000-8000-00000000000e"
    }
}
