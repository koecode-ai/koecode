// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import ai.koecode.testing.fixtures.KoeWireFixtures
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The phase and the attention from the engine's one state (`state`, `waiting_for`), and the fallback for an
 * engine that does not send it.
 */
class SessionEngineStateTest {
    private fun session(
        state: SessionState?,
        kind: SessionWaitKind? = null,
        signal: WaitSignal = WaitSignal.Hook,
        activity: SessionActivity = SessionActivity.Idle,
        status: SessionStatus = SessionStatus.Running,
    ): Session = KoeWire.session(status = status, activity = activity).copy(
        state = state,
        waitingFor = kind?.let { SessionWait(kind = it, signal = signal) },
    )

    @Test
    fun everyStateAndWaitHasItsPhaseAndAttention() {
        data class Case(val session: Session, val phase: SessionPhase, val attention: Attention?)
        val cases = listOf(
            Case(session(SessionState.Idle), SessionPhase.Idle, null),
            Case(session(SessionState.Working), SessionPhase.Working, null),
            // The turn is over and its work in the background goes on: not a reply to read yet.
            Case(session(SessionState.WaitingForBackground).copy(awaitingReplySince = 1L), SessionPhase.WaitingForBackground, null),
            Case(session(SessionState.Compacting), SessionPhase.Compacting, null),
            Case(session(SessionState.Starting, status = SessionStatus.Starting), SessionPhase.Starting, null),
            Case(session(SessionState.Stopped, status = SessionStatus.Stopped), SessionPhase.Stopped, null),
            Case(session(SessionState.WaitingForUser, SessionWaitKind.Question), SessionPhase.HasQuestion, Attention.Question),
            Case(session(SessionState.WaitingForUser, SessionWaitKind.Question, WaitSignal.Protocol), SessionPhase.HasQuestion, Attention.Question),
            Case(session(SessionState.WaitingForUser, SessionWaitKind.Permission), SessionPhase.NeedsPermission, Attention.Permission),
            // A dialog in the agent's terminal.
            Case(
                session(SessionState.WaitingForUser, SessionWaitKind.Blocked, WaitSignal.Protocol, SessionActivity.WaitingFolderTrust),
                SessionPhase.Blocked,
                Attention.Blocked,
            ),
            Case(
                session(SessionState.WaitingForUser, SessionWaitKind.Blocked, WaitSignal.Protocol, SessionActivity.WaitingDialog),
                SessionPhase.Blocked,
                Attention.Blocked,
            ),
            Case(session(SessionState.WaitingForUser, SessionWaitKind.Blocked, WaitSignal.Hook), SessionPhase.Blocked, Attention.Blocked),
            // Read from the agent's screen: it seems to wait, and it does not call for the user.
            Case(session(SessionState.WaitingForUser, SessionWaitKind.Blocked, WaitSignal.Terminal), SessionPhase.SeemsWaiting, null),
            Case(
                session(SessionState.WaitingForUser, SessionWaitKind.Permission, WaitSignal.Protocol),
                SessionPhase.NeedsPermission,
                Attention.Permission,
            ),
            Case(session(SessionState.WaitingForUser, SessionWaitKind.Permission, WaitSignal.Terminal), SessionPhase.SeemsWaiting, null),
        )
        for (case in cases) {
            val label = "${case.session.state} ${case.session.waitingFor}"
            assertEquals(case.phase, case.session.phase, label)
            assertEquals(case.attention, case.session.attention, label)
        }
    }

    @Test
    fun aWaitReadFromTheScreenIsNeverFirm() {
        for (kind in listOf(SessionWaitKind.Question, SessionWaitKind.Permission, SessionWaitKind.Blocked)) {
            val session = session(SessionState.WaitingForUser, kind, WaitSignal.Terminal, SessionActivity.WaitingFolderTrust)
            assertEquals(SessionPhase.SeemsWaiting, session.phase, "$kind")
        }
    }

    @Test
    fun theStateWinsOverTheActivity() {
        // A compaction is never working or idle, whatever the activity says.
        assertEquals(SessionPhase.Compacting, session(SessionState.Compacting, activity = SessionActivity.Working).phase)
        // A question with its card: the card's content does not change the engine's word.
        val pending = KoeWireFixtures.permission(tool = "Bash", toolUseId = "toolu_1", words = "ls", allowAlways = true)
        val asking = session(SessionState.WaitingForUser, SessionWaitKind.Question, activity = SessionActivity.WaitingPermission)
            .copy(pendingPermission = pending)
        assertEquals(SessionPhase.HasQuestion, asking.phase)
        assertEquals(Attention.Question, asking.attention)
        // Idle with an unread answer, and stopped with one, as before.
        assertEquals(SessionPhase.AwaitingReply, session(SessionState.Idle).copy(awaitingReplySince = 1L).phase)
        assertEquals(Attention.Reply, session(SessionState.Stopped, status = SessionStatus.Stopped).copy(awaitingReplySince = 1L).attention)
    }

    @Test
    fun processingFollowsTheState() {
        assertTrue(session(SessionState.Working, activity = SessionActivity.Idle).isProcessing)
        assertTrue(session(SessionState.Compacting).isProcessing)
        assertFalse(session(SessionState.Idle, activity = SessionActivity.Working).isProcessing)
        assertFalse(session(SessionState.WaitingForUser, SessionWaitKind.Question).isProcessing)
        assertTrue(session(SessionState.WaitingForUser, SessionWaitKind.Question).isInTurn)
    }

    @Test
    fun withoutTheStateThePhaseIsTheActivitys() {
        // No `state` in the session: a dialog in the terminal is a block without its reason.
        val dialog = session(null, activity = SessionActivity.WaitingDialog)
        assertEquals(SessionPhase.Blocked, dialog.phase)
        assertEquals(Attention.Blocked, dialog.attention)
        assertNull(dialog.block)
        assertEquals(SessionPhase.Working, session(null, activity = SessionActivity.Working).phase)
    }

    @Test
    fun anUnknownStateOrWaitFallsBackToTheActivity() {
        val pending = KoeWireFixtures.permission(tool = "Bash", toolUseId = "toolu_1", words = "ls", allowAlways = true)
        val unknownState = session(SessionState.Unknown("napping"), activity = SessionActivity.WaitingPermission).copy(pendingPermission = pending)
        assertEquals(SessionPhase.NeedsPermission, unknownState.phase)
        assertEquals(Attention.Permission, unknownState.attention)

        val unknownKind = session(SessionState.WaitingForUser, SessionWaitKind.Unknown("telepathy"), activity = SessionActivity.Working)
        assertEquals(SessionPhase.Working, unknownKind.phase)
        assertNull(unknownKind.attention)

        // Waiting with no `waiting_for` at all: as before too.
        val noWait = session(SessionState.WaitingForUser, activity = SessionActivity.WaitingFolderTrust)
        assertEquals(SessionPhase.Blocked, noWait.phase)
    }

    @Test
    fun everyFirmWaitCallsForTheUserAndOneReadFromTheScreenDoesNot() {
        val sessions = listOf(
            session(SessionState.WaitingForUser, SessionWaitKind.Blocked, WaitSignal.Protocol, SessionActivity.WaitingDialog).copy(id = "dialog"),
            session(SessionState.WaitingForUser, SessionWaitKind.Permission, WaitSignal.Protocol).copy(id = "peer"),
            session(SessionState.WaitingForUser, SessionWaitKind.Blocked, WaitSignal.Terminal).copy(id = "screen"),
            session(SessionState.WaitingForUser, SessionWaitKind.Question).copy(id = "question"),
            session(SessionState.Working).copy(id = "busy"),
        )
        val needing = sessions.filter { it.attention != null }.map { it.id }
        assertEquals(listOf("dialog", "peer", "question"), needing)
    }
}
