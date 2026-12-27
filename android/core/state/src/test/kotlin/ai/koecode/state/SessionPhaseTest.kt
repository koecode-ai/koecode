// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionStatus
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class SessionPhaseTest {
    @Test
    fun aStartingSessionWaitingForTheFoldersTrustIsBlocked() {
        val session = KoeWire.session(status = SessionStatus.Starting, activity = SessionActivity.WaitingFolderTrust)
        assertEquals(SessionPhase.Blocked, session.phase)
        assertEquals(Attention.Blocked, session.attention)
    }

    @Test
    fun anotherDialogInTheTerminalIsABlockWithoutReason() {
        for (status in listOf(SessionStatus.Starting, SessionStatus.Running)) {
            val session = KoeWire.session(status = status, activity = SessionActivity.WaitingDialog)
            assertEquals(SessionPhase.Blocked, session.phase, "$status")
        }
    }

    @Test
    fun aStartingSessionOtherwiseIsStarting() {
        assertEquals(SessionPhase.Starting, KoeWire.session(status = SessionStatus.Starting).phase)
    }

    @Test
    fun anAskUserQuestionWithoutItsQuestionYetIsAQuestionNotAPermission() {
        val pending = KoeWireFixtures.permission(tool = "AskUserQuestion", toolUseId = "toolu_q", words = "", allowAlways = false)
        val session = KoeWire.session(activity = SessionActivity.WaitingPermission).copy(pendingPermission = pending)
        assertEquals(SessionPhase.HasQuestion, session.phase)
        assertEquals(Attention.Question, session.attention)
    }

    @Test
    fun anyOtherPendingToolIsAPermission() {
        val pending = KoeWireFixtures.permission(tool = "Bash", toolUseId = "toolu_1", words = "ls", allowAlways = true)
        val session = KoeWire.session(activity = SessionActivity.WaitingPermission).copy(pendingPermission = pending)
        assertEquals(SessionPhase.NeedsPermission, session.phase)
        assertEquals(Attention.Permission, session.attention)
    }

    @Test
    fun aTurnGoesOnWhileItWaitsForTheUserButIsNotProcessingThen() {
        val pending = KoeWireFixtures.permission(tool = "Bash", toolUseId = "toolu_1", words = "ls", allowAlways = true)
        val waiting = KoeWire.session(activity = SessionActivity.WaitingPermission).copy(pendingPermission = pending)
        assertTrue(waiting.isInTurn)
        assertFalse(waiting.isProcessing)

        val working = KoeWire.session(activity = SessionActivity.Working)
        assertTrue(working.isInTurn)
        assertTrue(working.isProcessing)

        assertFalse(KoeWire.session(activity = SessionActivity.Idle).isInTurn)
        assertFalse(KoeWire.session(status = SessionStatus.Stopped).isInTurn)
    }
}
