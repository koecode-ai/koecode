// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionKoeFootprint
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** A block with its reason and Koe's footprint, read only from the engine's fields. */
class SessionBlockTest {
    private fun blocked(reason: SessionBlockReason?, signal: WaitSignal = WaitSignal.Engine) = KoeWire.session().copy(
        state = SessionState.WaitingForUser,
        waitingFor = SessionWait(kind = SessionWaitKind.Blocked, signal = signal, reason = reason, retryAt = 9_000, since = 100),
    )

    @Test
    fun `a blocked session says its reason, when it can be used again and since when`() {
        val session = blocked(SessionBlockReason.UsageLimit)
        assertEquals(SessionPhase.Blocked, session.phase)
        assertEquals(SessionBlock(SessionBlockReason.UsageLimit, retryAt = 9_000, since = 100), session.block)
    }

    @Test
    fun `a block of a reason this app does not know is a block without reason`() {
        val session = blocked(SessionBlockReason.of("new_reason"))
        assertEquals(SessionPhase.Blocked, session.phase)
        assertNull(session.block!!.reason)
        assertNull(blocked(null).block!!.reason)
    }

    @Test
    fun `no block for a session that is not blocked`() {
        assertNull(KoeWire.session().block)
        assertNull(blocked(SessionBlockReason.Service, signal = WaitSignal.Terminal).block, "read from the screen: not firm")
    }

    @Test
    fun `koe's footprint is only koe, not a session the user took`() {
        assertTrue(KoeWire.session().copy(koeFootprint = SessionKoeFootprint.Koe).hasKoeFootprint)
        assertFalse(KoeWire.session().copy(koeFootprint = SessionKoeFootprint.TakenByUser).hasKoeFootprint)
        assertFalse(KoeWire.session().hasKoeFootprint)
    }
}
