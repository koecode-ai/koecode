// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.engine.ConnectionState
import ai.koecode.koewire.SessionActivity
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals

/** The sessions that finished unseen, from the changes of their activity. */
@OptIn(ExperimentalCoroutinesApi::class)
class UnseenFinishesTest {
    private val ref = SessionRef("engine-a", KoeWire.S1)
    private val other = SessionRef("engine-a", KoeWire.S2)

    private inner class Rig(scope: TestScope, first: SessionActivity) {
        val seen = MutableStateFlow<SessionRef?>(null)
        private val client = MutableStateFlow(state(first))
        private val finishes = UnseenFinishes(client, seen, scope.backgroundScope)
        private val scheduler = scope.testScheduler

        init {
            scheduler.runCurrent()
        }

        private fun state(activity: SessionActivity): ClientState {
            val session = KoeWire.session(id = KoeWire.S1, name = "a").copy(activity = activity)
            val state = EngineState("engine-a", sessions = mapOf(session.id to session))
            return ClientState(listOf(EngineView("engine-a", "a", EngineStatus.Connected, ConnectionState.Disconnected(), state)))
        }

        fun after(activity: SessionActivity): Set<SessionRef> {
            client.value = state(activity)
            scheduler.runCurrent()
            return finishes.refs.value
        }

        fun looking(at: SessionRef?): Set<SessionRef> {
            seen.value = at
            scheduler.runCurrent()
            return finishes.refs.value
        }
    }

    @Test
    fun `one that ends out of sight is unseen until it is opened`() = runTest {
        val rig = Rig(this, SessionActivity.Working)
        assertEquals(emptySet(), rig.looking(other))
        assertEquals(setOf(ref), rig.after(SessionActivity.Idle))
        assertEquals(setOf(ref), rig.looking(null))
        assertEquals(emptySet(), rig.looking(ref))
        assertEquals(emptySet(), rig.looking(null), "seen")
    }

    @Test
    fun `one that ends on screen, or that this app never saw work, is not`() = runTest {
        val rig = Rig(this, SessionActivity.Idle)
        assertEquals(emptySet(), rig.looking(null))
        assertEquals(emptySet(), rig.after(SessionActivity.Idle))
        rig.looking(ref)
        rig.after(SessionActivity.Working)
        assertEquals(emptySet(), rig.after(SessionActivity.Idle))
        assertEquals(emptySet(), rig.looking(null))
    }
}
