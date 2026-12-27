// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.SessionView
import ai.koecode.state.KoeWire.S1
import ai.koecode.state.KoeWire.S2
import ai.koecode.state.terminals.TerminalKey
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/**
 * What a session's agent view shows on this device ([EngineState.showsAgentTerminal]): the terminal of the sessions
 * whose terminal is this device's (`Session.agent_terminal_open_on` = `welcome.terminal_device`), the chat of the
 * others; the user's Chat/Terminal button shows at once until the engine says the same or the connection changes.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class AgentTerminalViewStateTest {
    private val me = "device-pixel"
    private val ipad = "device-ipad"

    /** An engine that names this device [me], with S1 open on [s1On] and S2 on [s2On]. */
    private fun engine(s1On: String? = null, s2On: String? = null, device: String = me) = EngineState("e1")
        .withTerminalDevice(device)
        .withSessionList(
            ai.koecode.koewire.SessionListResult(
                listOf(KoeWire.session(S1).copy(agentTerminalOpenOn = s1On), KoeWire.session(S2, name = "docs").copy(agentTerminalOpenOn = s2On)),
            ),
            asOfSeq = 1,
        )

    /** S1's agent terminal now open on [device] (null: on none), as the engine patches it. */
    private fun EngineState.openOn(device: String?): EngineState {
        val rev = sessions.getValue(S1).rev + 1
        return if (device != null) {
            reduce(KoeWire.patch(rev, SessionChanges(agentTerminalOpenOn = device)))
        } else {
            reduce(KoeWire.patch(rev, SessionChanges(), unset = listOf("agent_terminal_open_on")))
        }
    }

    @Test
    fun `the same engine state shows the same, whatever was shown before`() {
        val state = engine(s1On = me, s2On = ipad)
        assertTrue(state.showsAgentTerminal(S1), "its terminal is this device's")
        assertFalse(state.showsAgentTerminal(S2), "another device's: its chat")
        assertFalse(engine().showsAgentTerminal(S1), "nobody's: its chat")
        // A session switch or another view asks again and gets the same; nothing local was kept.
        assertEquals(state, engine(s1On = me, s2On = ipad))
        assertEquals(listOf(true, false), listOf(S1, S2).map { state.showsAgentTerminal(it) })
        // What the device opens sessions in does not change an engine's word.
        assertFalse(state.showsAgentTerminal(S2, opensInTerminal = true))
    }

    @Test
    fun `Terminal shows at once, and once the engine agrees another device's take goes to the chat`() {
        val pressed = engine().withAgentTerminalChoice(S1, terminal = true)
        assertTrue(pressed.showsAgentTerminal(S1), "shown before the engine answers")
        val agreed = pressed.openOn(me)
        assertTrue(agreed.agentTerminalChoices.isEmpty(), "the engine said the same: the choice is over")
        assertTrue(agreed.showsAgentTerminal(S1))
        assertFalse(agreed.openOn(ipad).showsAgentTerminal(S1), "another device took it")
    }

    @Test
    fun `Chat shows at once, and the release leaves the terminal nobody's`() {
        val pressed = engine(s1On = me).withAgentTerminalChoice(S1, terminal = false)
        assertFalse(pressed.showsAgentTerminal(S1))
        val released = pressed.openOn(null)
        assertTrue(released.agentTerminalChoices.isEmpty())
        assertFalse(released.showsAgentTerminal(S1))
    }

    @Test
    fun `a choice the engine did not confirm goes with the connection`() {
        val pressed = engine(s1On = ipad).withAgentTerminalChoice(S1, terminal = true)
        assertTrue(pressed.showsAgentTerminal(S1))
        val reconnected = pressed.withTerminalDevice(me)
        assertFalse(reconnected.showsAgentTerminal(S1), "the engine's word again: the iPad's")
        // Dropped too when the terminal could not start, or a session that is gone.
        assertFalse(pressed.withAgentTerminalChoice(S1, null).showsAgentTerminal(S1))
        assertTrue(pressed.reduce(KoeWire.removed(S1)).agentTerminalChoices.isEmpty())
    }

    private fun TestScope.rig(): StoreRig {
        val host = FakeHost("engine-1").apply {
            terminalDevice = me
            sessions = listOf(KoeWire.session(S1).copy(agentTerminalOpenOn = me))
        }
        return storeRig(host)
    }

    @Test
    fun `the store takes this device's name from the connection, and Chat releases the agent's terminal`() = runTest {
        val r = rig()
        val ref = SessionRef("engine-1", S1)
        assertEquals(me, r.store.state.value.terminalDevice)
        assertTrue(r.store.state.value.showsAgentTerminal(S1))

        r.dispatcher.chooseAgentTerminal(ref, terminal = false)
        runCurrent()
        assertFalse(r.store.state.value.showsAgentTerminal(S1), "the chat at once")
        val release = r.host.calls(RpcMethods.TerminalRelease.name).single().params(RpcMethods.TerminalRelease)
        assertEquals(S1 to TerminalKey.AGENT, release.sessionId to release.slot)

        // The engine had not answered yet when the connection changed: its word again.
        r.link.drop()
        r.link.connect()
        runCurrent()
        assertTrue(r.store.state.value.showsAgentTerminal(S1))
    }

    @Test
    fun `open_view tells the engine what this device opens sessions in`() = runTest {
        val r = rig()
        r.dispatcher.openView(SessionRef("engine-1", S1), SessionView.Terminal)
        val params = r.host.calls(RpcMethods.SessionOpenView.name).single().params(RpcMethods.SessionOpenView)
        assertEquals(S1 to SessionView.Terminal, params.sessionId to params.view)
    }

    @Test
    fun `a session just opened waits for the engine to say which view it shows, and does not show its chat meanwhile`() = runTest {
        val r = rig()
        val ref = SessionRef("engine-1", S1)
        val state = { r.store.state.value }
        r.dispatcher.chooseAgentTerminal(ref, terminal = false)
        r.host.sessions = listOf(KoeWire.session(S1))
        r.link.drop()
        r.link.connect()
        runCurrent()
        assertFalse(state().showsAgentTerminal(S1, opensInTerminal = true), "nobody's: the chat")

        fun open(): CompletableDeferred<Unit> {
            val gate = CompletableDeferred<Unit>()
            r.host.gates[RpcMethods.SessionOpenView.name] = gate
            backgroundScope.launch { r.dispatcher.openView(ref, SessionView.Terminal) }
            runCurrent()
            assertTrue(state().isDecidingAgentView(S1), "the chat flashes before the terminal")
            assertTrue(state().showsAgentTerminal(S1, opensInTerminal = true), "the switch is this device's own view's")
            return gate
        }

        // The chat: the engine's answer.
        r.host.opensIn = SessionView.Chat
        open().complete(Unit)
        runCurrent()
        assertFalse(state().isDecidingAgentView(S1))
        assertFalse(state().showsAgentTerminal(S1, opensInTerminal = true))

        // The terminal: once the session says it is here, also when the answer is read first.
        r.host.opensIn = SessionView.Terminal
        open().complete(Unit)
        runCurrent()
        assertTrue(state().isDecidingAgentView(S1), "its patch is on its way: still not the chat")
        val here = state().reduce(KoeWire.patch(2, SessionChanges(agentTerminalOpenOn = me)))
        assertFalse(here.isDecidingAgentView(S1))
        assertTrue(here.showsAgentTerminal(S1))
        r.store.update { it.withoutOpeningView(S1) }

        // The user's own choice goes first, and the connection's end leaves what the engine last said.
        open()
        assertFalse(state().withAgentTerminalChoice(S1, terminal = false).isDecidingAgentView(S1))
        r.link.drop()
        runCurrent()
        assertFalse(state().isDecidingAgentView(S1))
        assertFalse(state().showsAgentTerminal(S1, opensInTerminal = true))
    }
}
