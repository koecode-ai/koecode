// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.koewire.EngineColor
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionChanges
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

/** `ClientState` over two engines; one drops and the other keeps its sessions. */
@OptIn(ExperimentalCoroutinesApi::class)
class ClientStoreTest {
    @Test
    fun `two engines, one drops and the other keeps its sessions`() = runTest {
        val hostA = FakeHost("engine-a").apply {
            sessions = listOf(KoeWire.session(id = KoeWire.S1, name = "a-1"))
            seq = 10
        }
        val hostB = FakeHost("engine-b").apply {
            sessions = listOf(KoeWire.session(id = KoeWire.S2, name = "b-1"))
            seq = 20
        }
        val linkA = FakeLink(hostA) { testScheduler.currentTime }
        val linkB = FakeLink(hostB) { testScheduler.currentTime }
        val entries = MutableStateFlow(
            listOf(
                EngineEntry("engine-a", "Mac Studio", linkA),
                EngineEntry("engine-b", "Portátil", linkB),
            ),
        )
        val client = ClientStore(entries, backgroundScope)
        linkA.connect()
        val sessionB = linkB.connect()
        runCurrent()

        val both = client.state.value
        assertEquals(listOf("engine-a", "engine-b"), both.engines.map { it.engineId })
        assertEquals(listOf("Mac Studio", "Portátil"), both.engines.map { it.name })
        assertEquals(listOf(EngineStatus.Connected, EngineStatus.Connected), both.engines.map { it.status })
        assertEquals("a-1", both.session(SessionRef("engine-a", KoeWire.S1))?.name)
        assertEquals("b-1", both.session(SessionRef("engine-b", KoeWire.S2))?.name)
        // Same session id on another engine is another session.
        val ref = SessionRef("engine-a", KoeWire.S1)
        assertEquals(ref, SessionRef("engine-a", KoeWire.S1))
        assertTrue(ref != SessionRef("engine-b", KoeWire.S1))
        assertNull(both.session(SessionRef("engine-b", KoeWire.S1)))
        val engineB = both.engine("engine-b")!!.state

        linkA.drop()
        runCurrent()
        val dropped = client.state.value
        val focused = SessionRef("engine-b", KoeWire.S2)
        assertEquals(ConnectionNotice.Connected, dropped.engine(focused.engineId)?.notice)
        assertEquals(ConnectionNotice.Failed(ConnectionReason.Unreachable), dropped.engine("engine-a")?.notice)
        assertEquals(EngineStatus.Unreachable, dropped.engine("engine-a")!!.status)
        assertEquals(EngineStatus.Connected, dropped.engine("engine-b")!!.status)
        assertSame(engineB, dropped.engine("engine-b")!!.state)
        // The dropped engine's sessions stay, shown with its status.
        assertEquals("a-1", dropped.session(SessionRef("engine-a", KoeWire.S1))?.name)

        // The other engine goes on.
        sessionB.emit(KoeWire.patch(rev = 2, changes = SessionChanges(activity = SessionActivity.Working), sessionId = KoeWire.S2))
        runCurrent()
        assertEquals(SessionActivity.Working, client.state.value.session(SessionRef("engine-b", KoeWire.S2))?.activity)
        assertEquals(EngineStatus.Unreachable, client.state.value.engine("engine-a")!!.status)
    }

    @Test
    fun `each engine's session tells why it calls for the user`() = runTest {
        val hostA = FakeHost("engine-a").apply {
            sessions = listOf(
                KoeWire.session(id = KoeWire.S1).copy(
                    activity = SessionActivity.WaitingPermission,
                    pendingPermission = KoeWire.permission(),
                ),
                KoeWire.session(id = KoeWire.S2),
            )
        }
        val hostB = FakeHost("engine-b").apply {
            sessions = listOf(KoeWire.session(id = KoeWire.S1).copy(awaitingReplySince = 1_000))
        }
        val linkA = FakeLink(hostA) { testScheduler.currentTime }
        val linkB = FakeLink(hostB) { testScheduler.currentTime }
        val client = ClientStore(
            MutableStateFlow(listOf(EngineEntry("engine-a", "A", linkA), EngineEntry("engine-b", "B", linkB))),
            backgroundScope,
        )
        linkA.connect()
        linkB.connect()
        runCurrent()
        val state = client.state.value
        assertEquals(Attention.Permission, state.session(SessionRef("engine-a", KoeWire.S1))?.attention)
        assertNull(state.session(SessionRef("engine-a", KoeWire.S2))?.attention)
        assertEquals(Attention.Reply, state.session(SessionRef("engine-b", KoeWire.S1))?.attention)
    }

    @Test
    fun `an engine paired later gets its store and an unpaired one loses it`() = runTest {
        val hostA = FakeHost("engine-a").apply { sessions = listOf(KoeWire.session()) }
        val hostB = FakeHost("engine-b").apply { sessions = listOf(KoeWire.session(id = KoeWire.S2)) }
        val linkA = FakeLink(hostA) { testScheduler.currentTime }
        val linkB = FakeLink(hostB) { testScheduler.currentTime }
        val entries = MutableStateFlow(listOf(EngineEntry("engine-a", "A", linkA)))
        val client = ClientStore(entries, backgroundScope)
        runCurrent()
        assertTrue(client.state.value.engines.size == 1)
        val storeA = client.store("engine-a")

        entries.value = entries.value + EngineEntry("engine-b", "B", linkB)
        linkB.connect()
        runCurrent()
        assertEquals(listOf("engine-a", "engine-b"), client.state.value.engines.map { it.engineId })
        assertSame(storeA, client.store("engine-a"))

        // Renamed: the same store.
        entries.value = listOf(EngineEntry("engine-a", "A renamed", linkA), entries.value[1])
        runCurrent()
        assertSame(storeA, client.store("engine-a"))
        assertEquals("A renamed", client.state.value.engine("engine-a")!!.name)
        assertNull(client.state.value.engine("engine-a")!!.color)

        // A new colour: the same store, and the view carries it.
        entries.value = listOf(EngineEntry("engine-a", "A renamed", linkA, EngineColor.Teal), entries.value[1])
        runCurrent()
        assertSame(storeA, client.store("engine-a"))
        assertEquals(EngineColor.Teal, client.state.value.engine("engine-a")!!.color)

        entries.value = listOf(entries.value[1])
        runCurrent()
        assertNull(client.store("engine-a"))
        assertEquals(listOf("engine-b"), client.state.value.engines.map { it.engineId })

        entries.value = emptyList()
        runCurrent()
        assertTrue(client.state.value.isEmpty)
    }
}
