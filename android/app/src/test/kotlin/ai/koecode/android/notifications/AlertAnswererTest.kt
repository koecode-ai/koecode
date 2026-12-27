// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.TestFixtures
import ai.koecode.android.TestFixtures.permission
import ai.koecode.connection.CallException
import ai.koecode.connection.engine.EngineReach
import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.PermissionDecision
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A button pressed on an alert's notification: when its answer is sent, what is sent, and how it ends. */
@OptIn(ExperimentalCoroutinesApi::class)
class AlertAnswererTest {
    private val allowAnswer = AlertAnswer.Permission("s1", "r-toolu_1", PermissionDecision.Allow)
    private val allow = AlertAction("e1", "alert-1", allowAnswer)
    private val question = AlertAction("e1", "alert-2", AlertAnswer.Question("s1", "q1", 2))
    private val escalation = AlertAction("e1", "alert-3", AlertAnswer.Decision("d1", 1))

    private fun session(pending: PendingPermission?): Session = TestFixtures.session(
        "s1",
        name = "api",
        activity = if (pending != null) SessionActivity.WaitingPermission else SessionActivity.Idle,
        pending = pending,
    )

    private fun state(pending: PendingPermission? = permission(), status: EngineStatus = EngineStatus.Connected, loaded: Boolean = true) =
        ClientState(listOf(TestFixtures.engine("e1", name = "estudio", sessions = listOf(session(pending)), loaded = loaded, status = status)))

    private class Rig(
        initial: ClientState,
        val result: ActionResult<Unit> = ActionResult.Done(Unit),
        /** How the host answers `permission.answer` (by default, with [result] at once). */
        val reply: suspend () -> ActionResult<Unit> = { result },
        /** How the connection is held (by default, at once). */
        val connect: suspend () -> Unit = {},
    ) {
        val state = MutableStateFlow(initial)
        val reach = MutableStateFlow(EngineReach.Shown)
        val sent = mutableListOf<Pair<String, AlertAnswer>>()
        val opened = mutableListOf<String>()
        var held = false
        val answerer = AlertAnswerer(
            state = state,
            reach = { reach },
            connection = { id, block ->
                opened += id
                connect()
                held = true
                try {
                    block()
                } finally {
                    held = false
                }
            },
            send = { engineId, answer ->
                check(held) { "answered without holding the connection" }
                sent += engineId to answer
                reply()
            },
        )
    }

    @Test
    fun `connected, it answers at once through the held connection`() = runTest {
        val rig = Rig(state())
        assertEquals(AnswerOutcome.Answered(allowAnswer), rig.answerer.answer(allow))
        assertEquals(listOf("e1" to allowAnswer), rig.sent)
        assertEquals(listOf("e1"), rig.opened)
        assertFalse(rig.held)
    }

    @Test
    fun `it waits for the connection and the sessions, then answers`() = runTest {
        val rig = Rig(state(status = EngineStatus.Reconnecting, loaded = false))
        val deny = AlertAnswer.Permission("s1", "r-toolu_1", PermissionDecision.Deny)
        val outcome = async { rig.answerer.answer(AlertAction("e1", "alert-1", deny)) }
        advanceTimeBy(10_000)
        assertTrue(rig.sent.isEmpty())
        rig.state.value = state(status = EngineStatus.Connected, loaded = true)
        runCurrent()
        assertEquals(AnswerOutcome.Answered(deny), outcome.await())
        assertEquals(listOf("e1" to deny), rig.sent)
    }

    @Test
    fun `without a connection within the limit nothing is sent`() = runTest {
        val rig = Rig(state(status = EngineStatus.Unreachable))
        assertEquals(AnswerOutcome.NotConnected, rig.answerer.answer(allow))
        assertTrue(rig.sent.isEmpty())
        assertFalse(rig.held)
    }

    @Test
    fun `a prompt answered elsewhere, or replaced by another, is not answered`() = runTest {
        assertEquals(AnswerOutcome.AlreadyAnswered, Rig(state(pending = null)).answerer.answer(allow))
        val replaced = Rig(state(pending = permission(toolUseId = "toolu_2")))
        assertEquals(AnswerOutcome.AlreadyAnswered, replaced.answerer.answer(allow))
        assertTrue(replaced.sent.isEmpty())
    }

    @Test
    fun `an AskUserQuestion is never allowed or denied, even before its question arrives`() = runTest {
        val rig = Rig(state(pending = TestFixtures.question(toolUseId = "toolu_1").copy(question = null)))
        assertEquals(AnswerOutcome.AlreadyAnswered, rig.answerer.answer(allow))
        assertTrue(rig.sent.isEmpty())
    }

    @Test
    fun `after a reconnection it waits for the sessions of the new connection`() = runTest {
        // Connected again, but the list is still the one from before the drop: the prompt may be gone.
        val stale = state()
        val rig = Rig(stale.copy(engines = stale.engines.map { it.copy(state = it.state.copy(sessionsCurrent = false)) }))
        val outcome = async { rig.answerer.answer(allow) }
        runCurrent()
        assertTrue(rig.sent.isEmpty())
        rig.state.value = state(pending = permission(toolUseId = "toolu_2"))
        assertEquals(AnswerOutcome.AlreadyAnswered, outcome.await())
        assertTrue(rig.sent.isEmpty())
    }

    @Test
    fun `an engine unpaired, before or meanwhile, is not waited for`() = runTest {
        val rig = Rig(ClientState())
        val outcome = async { rig.answerer.answer(allow) }
        runCurrent()
        rig.reach.value = EngineReach.Unpaired
        assertEquals(AnswerOutcome.AlreadyAnswered, outcome.await())
        assertEquals(AnswerOutcome.AlreadyAnswered, rig.answerer.answer(allow))
        assertEquals("not even opened the second time", listOf("e1"), rig.opened)
    }

    @Test
    fun `a process just started, with no engine in its state yet, waits for it and answers once`() = runTest {
        val rig = Rig(ClientState())
        val outcome = async { rig.answerer.answer(allow) }
        runCurrent()
        assertFalse(outcome.isCompleted)
        rig.state.value = state(status = EngineStatus.Reconnecting, loaded = false)
        runCurrent()
        rig.state.value = state()
        assertEquals(AnswerOutcome.Answered(allowAnswer), outcome.await())
        assertEquals(listOf("e1" to allowAnswer), rig.sent)
    }

    @Test
    fun `an engine hidden until the account loads is waited for before opening it`() = runTest {
        val rig = Rig(state())
        rig.reach.value = EngineReach.Hidden
        val outcome = async { rig.answerer.answer(allow) }
        runCurrent()
        assertEquals(emptyList<String>(), rig.opened)
        rig.reach.value = EngineReach.Shown
        assertEquals(AnswerOutcome.Answered(allowAnswer), outcome.await())
    }

    @Test
    fun `an engine that stays hidden was not reached, and its answer is not lost as given`() = runTest {
        val rig = Rig(ClientState())
        rig.reach.value = EngineReach.Hidden
        assertEquals(AnswerOutcome.NotConnected, rig.answerer.answer(allow))
        assertTrue(rig.sent.isEmpty())
    }

    @Test
    fun `a refusal as resolved is already answered, any other refusal a failure`() = runTest {
        val gone = CallException.Remote("permission.answer", RpcError(code = RpcErrorCode.NotFound, message = "no such session"))
        assertEquals(AnswerOutcome.AlreadyAnswered, Rig(state(), ActionResult.Failed(gone)).answerer.answer(allow))
        val refused = CallException.Remote("permission.answer", RpcError(code = RpcErrorCode.InvalidParams, message = "bad"))
        assertTrue(Rig(state(), ActionResult.Failed(refused)).answerer.answer(allow) is AnswerOutcome.Failed)
    }

    // --- Questions and escalations ---------------------------------------------------------------------

    @Test
    fun `a question's option is sent as the alert names it, and the engine judges whether it is still open`() = runTest {
        // No question pending in the app's state: the engine, not the app, decides (by request_id).
        val rig = Rig(state(pending = null))
        assertEquals(AnswerOutcome.Answered(question.answer), rig.answerer.answer(question))
        assertEquals(listOf("e1" to question.answer), rig.sent)
    }

    @Test
    fun `a question or an escalation the engine refuses with conflict was already answered`() = runTest {
        val conflict = ActionResult.Failed(CallException.Remote("question.answer", RpcError(code = RpcErrorCode.Conflict, message = "not open")))
        assertEquals(AnswerOutcome.AlreadyAnswered, Rig(state(), conflict).answerer.answer(question))
        val closed = ActionResult.Failed(CallException.Remote("decision.answer", RpcError(code = RpcErrorCode.Conflict, message = "closed")))
        assertEquals(AnswerOutcome.AlreadyAnswered, Rig(state(), closed).answerer.answer(escalation))
    }

    @Test
    fun `an escalation waits for the connection only, not for the sessions`() = runTest {
        val rig = Rig(state(loaded = false))
        assertEquals(AnswerOutcome.Answered(escalation.answer), rig.answerer.answer(escalation))
        assertEquals(listOf("e1" to escalation.answer), rig.sent)
        val done = AlertAction("e1", "alert-4", AlertAnswer.Decision("d2", null))
        assertEquals(AnswerOutcome.Answered(done.answer), rig.answerer.answer(done))
    }

    @Test
    fun `a question waits for the sessions of the connection`() = runTest {
        val rig = Rig(state(loaded = false))
        val outcome = async { rig.answerer.answer(question) }
        runCurrent()
        assertTrue(rig.sent.isEmpty())
        rig.state.value = state()
        assertEquals(AnswerOutcome.Answered(question.answer), outcome.await())
    }

    // --- Sent, not confirmed ---------------------------------------------------------------------------

    @Test
    fun `an answer sent that the host does not confirm in time is unconfirmed, not offered again`() = runTest {
        val timedOut = ActionResult.Failed(CallException.Timeout("permission.answer", 15_000))
        assertEquals(AnswerOutcome.Unconfirmed, Rig(state(), timedOut).answerer.answer(allow))
    }

    @Test
    fun `a connection that drops after the answer left is unconfirmed, one that drops before is a failure`() = runTest {
        val after = ActionResult.Failed(CallException.Disconnected("permission.answer", null, inFlight = true))
        assertEquals(AnswerOutcome.Unconfirmed, Rig(state(), after).answerer.answer(allow))
        val before = ActionResult.Failed(CallException.Disconnected("permission.answer", null, inFlight = false))
        assertTrue(Rig(state(), before).answerer.answer(allow) is AnswerOutcome.Failed)
    }

    @Test
    fun `past the limit, an answer on its way is unconfirmed and one still waiting for the host was not sent`() = runTest {
        val onItsWay = Rig(state(), reply = { awaitCancellation() })
        assertEquals(AnswerOutcome.Unconfirmed, onItsWay.answerer.answer(allow))
        assertEquals(1, onItsWay.sent.size)
        val connecting = Rig(state(), connect = { awaitCancellation() })
        assertEquals(AnswerOutcome.NotConnected, connecting.answerer.answer(allow))
        assertTrue(connecting.sent.isEmpty())
    }
}
