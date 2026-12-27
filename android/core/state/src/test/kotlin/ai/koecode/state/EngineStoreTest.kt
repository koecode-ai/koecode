// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.FilesChanged
import ai.koecode.koewire.Frame
import ai.koecode.koewire.GitChanged
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.TerminalOut
import ai.koecode.state.chat.ChatEntry
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** `EngineStore` over a fake `ProtocolSession`. */
@OptIn(ExperimentalCoroutinesApi::class)
class EngineStoreTest {
    private fun TestScope.setUp(): Triple<FakeHost, FakeLink, EngineStore> {
        val host = FakeHost("engine-1").apply {
            sessions = listOf(KoeWire.session())
            projects = listOf(KoeWire.project())
            seq = 10
        }
        val link = FakeLink(host) { testScheduler.currentTime }
        val store = EngineStore(link, backgroundScope)
        return Triple(host, link, store)
    }

    /** The calls in order without the standing lists', which HeldListsTest covers. */
    private fun FakeHost.ownCalls(): List<String> = calls.map { it.method } - STANDING_LISTS.map { it.method.name }.toSet()

    @Test
    fun `the first session loads both lists and then reduces its events`() = runTest {
        val (host, link, store) = setUp()
        runCurrent()
        assertFalse(store.state.value.sessionsLoaded)
        assertTrue(host.calls.isEmpty())

        val session = link.connect()
        runCurrent()
        assertEquals(listOf("session.list", "project.list"), host.ownCalls())
        val loaded = host.calls.size
        assertEquals(setOf(KoeWire.S1), store.state.value.sessions.keys)
        assertEquals(setOf(KoeWire.P1), store.state.value.projects.keys)
        assertEquals(10L, store.state.value.sessionsSeq)

        session.emit(KoeWire.patch(rev = 2, changes = SessionChanges(activity = SessionActivity.Working), seq = 11))
        runCurrent()
        assertEquals(SessionActivity.Working, store.state.value.sessions.getValue(KoeWire.S1).activity)
        assertEquals(loaded, host.calls.size)
    }

    @Test
    fun `a session that came and went while another was served still gets its events applied`() = runTest {
        // The host's position counts every event received, so none may be left unapplied. Two
        // reconnections while the store drains a session must not skip the one in between.
        val (_, link, store) = setUp()
        val first = link.connect()
        runCurrent()
        val second = link.connect()
        second.emit(KoeWire.patch(rev = 2, changes = SessionChanges(name = "from the second"), seq = 11))
        second.close()
        link.session.value = null
        runCurrent()
        assertEquals("koecode", store.state.value.sessions.getValue(KoeWire.S1).name, "the first session is still being served")

        first.close()
        runCurrent()
        assertEquals("from the second", store.state.value.sessions.getValue(KoeWire.S1).name)
    }

    @Test
    fun `events wait while a list is in flight and the old ones are ignored after it`() = runTest {
        val (host, link, store) = setUp()
        val gate = CompletableDeferred<Unit>()
        host.gates[RpcMethods.SessionList.name] = gate
        val session = link.connect()
        runCurrent()
        // Already in the list (seq 10) and newer (seq 11), both while session.list is in flight.
        session.emit(KoeWire.patch(rev = 2, changes = SessionChanges(name = "old"), seq = 9))
        session.emit(KoeWire.patch(rev = 2, changes = SessionChanges(name = "new"), seq = 11))
        runCurrent()
        assertFalse(store.state.value.sessionsLoaded)

        gate.complete(Unit)
        runCurrent()
        val s1 = store.state.value.sessions.getValue(KoeWire.S1)
        assertEquals("new", s1.name)
        assertEquals(2L, s1.rev)
    }

    @Test
    fun `a skipped rev loads session list again`() = runTest {
        val (host, link, store) = setUp()
        val session = link.connect()
        runCurrent()
        host.sessions = listOf(KoeWire.session(rev = 5, name = "reloaded"))
        host.seq = 20

        session.emit(KoeWire.patch(rev = 4, changes = SessionChanges(name = "skipped"), seq = 12))
        runCurrent()
        assertEquals(2, host.calls(RpcMethods.SessionList.name).size)
        assertEquals(1, host.calls(RpcMethods.ProjectList.name).size)
        val state = store.state.value
        assertFalse(state.needsSessionList)
        assertEquals("reloaded", state.sessions.getValue(KoeWire.S1).name)
        assertEquals(20L, state.sessionsSeq)
    }

    @Test
    fun `a gap loads both lists and fills the loaded chats after their cursor`() = runTest {
        val (host, link, store) = setUp()
        host.history = { _, before, after ->
            when {
                before == null && after == null -> page(KoeWire.userItem("m1", ts = 1, text = "hola"), cursor = "c1")
                after == "c1" -> page(KoeWire.assistantItem("a1", ts = 2, text = "missed"), hasMore = true, cursor = "c2")
                after == "c2" -> page(KoeWire.assistantItem("a2", ts = 3, text = "missed too"), cursor = "c3")
                else -> page()
            }
        }
        val session = link.connect()
        runCurrent()
        val dispatcher = ClientDispatcher(clientOf(store), backgroundScope)
        dispatcher.openChat(store.state.value.ref(KoeWire.S1))
        assertEquals(listOf("m1"), store.state.value.chat(KoeWire.S1).entries.map { it.id })
        host.calls.clear()

        session.resynced(gap = true)
        runCurrent()
        assertEquals(listOf("session.list", "project.list", "chat.history", "chat.history"), host.ownCalls())
        val afters = host.calls(RpcMethods.ChatHistory.name).map { it.params(RpcMethods.ChatHistory).after }
        assertEquals(listOf("c1", "c2"), afters)
        val chat = store.state.value.chat(KoeWire.S1)
        assertEquals(listOf("m1", "a1", "a2"), chat.entries.map { it.id })
        assertEquals("c3", chat.forwardCursor)
    }

    @Test
    fun `reset during catch-up replaces earlier pages but keeps unsent prompts`() = runTest {
        val (host, link, store) = setUp()
        host.history = { _, _, after ->
            when (after) {
                null -> page(KoeWire.userItem("old", ts = 1, text = "old"), cursor = "c1")
                "c1" -> page(KoeWire.assistantItem("partial", ts = 2, text = "partial"), hasMore = true, cursor = "c2")
                else -> page(KoeWire.assistantItem("new", ts = 3, text = "new"), hasMore = true, cursor = "fresh").copy(reset = true)
            }
        }
        val session = link.connect()
        runCurrent()
        ClientDispatcher(clientOf(store), backgroundScope).openChat(store.state.value.ref(KoeWire.S1))
        val prompt = ChatEntry.User("local", KoeWire.S1, rev = 0, ts = 100, text = "pending", voice = false, delivery = ChatEntry.Delivery.Sending, deviceName = null)
        store.update { it.withLocalPrompt(prompt) }
        session.resynced(gap = true)
        runCurrent()
        assertEquals(3, host.calls(RpcMethods.ChatHistory.name).size)
        val chat = store.state.value.chat(KoeWire.S1)
        assertEquals(listOf("new", "local"), chat.entries.map { it.id })
        assertTrue(chat.hasMoreBefore)
        assertEquals("fresh", chat.forwardCursor)
        assertEquals("fresh", chat.backCursor)
    }

    @Test
    fun `events and resyncs come out of events once applied, for what is not state`() = runTest {
        val (_, link, store) = setUp()
        val seen = mutableListOf<SessionEvent>()
        backgroundScope.launch { store.events.collect { seen += it } }
        val session = link.connect()
        runCurrent()

        val changed = KoeWire.event(GitChanged(sessionId = KoeWire.S1, repoRoot = "/repo"), seq = 11)
        session.emit(KoeWire.patch(rev = 2, changes = SessionChanges(activity = SessionActivity.Working), seq = 12))
        runCurrent()
        assertEquals(SessionActivity.Working, store.state.value.sessions.getValue(KoeWire.S1).activity, "applied before it comes out")
        session.emit(changed)
        session.resynced(gap = true)
        runCurrent()
        assertEquals(listOf(12L, 11L), seen.filterIsInstance<SessionEvent.Event>().map { it.seq })
        assertEquals(changed, (seen[1] as SessionEvent.Event).frame)
        assertEquals(true, (seen.last() as SessionEvent.Resynced).gap)
    }

    @Test
    fun `a terminal's output does not push a file's change out of events`() = runTest {
        val (_, link, store) = setUp()
        val seen = mutableListOf<SessionEvent>()
        backgroundScope.launch { store.events.collect { seen += it } }
        val session = link.connect()
        runCurrent()
        assertEquals(1, store.state.value.connections)

        val changed = Frame(FilesChanged(sessionId = KoeWire.S1, path = "/repo/a.txt"))
        session.stream(changed)
        repeat(1_000) { session.stream(Frame(TerminalOut(KoeWire.S1, "agent", byteArrayOf(1)))) }
        runCurrent()
        assertEquals<List<SessionEvent>>(listOf(SessionEvent.Stream(changed)), seen)

        link.drop()
        link.connect()
        runCurrent()
        assertEquals(2, store.state.value.connections)
    }

    @Test
    fun `a resync without gap loads nothing`() = runTest {
        val (host, link, _) = setUp()
        val session = link.connect()
        runCurrent()
        host.calls.clear()
        session.resynced(gap = false)
        runCurrent()
        assertTrue(host.calls.isEmpty())
    }

    @Test
    fun `a reload asked by the user loads both lists`() = runTest {
        val (host, link, store) = setUp()
        link.connect()
        runCurrent()
        store.reload()
        runCurrent()
        assertEquals(2, host.calls(RpcMethods.SessionList.name).size)
        assertEquals(2, host.calls(RpcMethods.ProjectList.name).size)
    }

    @Test
    fun `a failed list is asked again with the next event`() = runTest {
        val (host, link, store) = setUp()
        host.failing[RpcMethods.SessionList.name] = ai.koecode.koewire.RpcErrorCode.NotFound
        val session = link.connect()
        runCurrent()
        assertFalse(store.state.value.sessionsLoaded)

        host.failing.clear()
        session.emit(KoeWire.chat(KoeWire.userItem("m1", ts = 1, text = "hola", delivery = ChatUserDelivery.Received)))
        runCurrent()
        assertTrue(store.state.value.sessionsLoaded)
        assertEquals(2, host.calls(RpcMethods.SessionList.name).size)
    }

    @Test
    fun `the events still queued when a session drops are applied, not lost`() = runTest {
        // The session's continuity counted them on receipt: the next session resyncs after them.
        val (host, link, store) = setUp()
        val gate = CompletableDeferred<Unit>()
        host.gates[RpcMethods.SessionList.name] = gate
        val session = link.connect()
        runCurrent()
        session.emit(KoeWire.patch(rev = 2, changes = SessionChanges(name = "queued"), seq = 11))
        runCurrent()
        link.drop()
        runCurrent()
        gate.complete(Unit)
        runCurrent()
        assertEquals("queued", store.state.value.sessions.getValue(KoeWire.S1).name)
    }

    @Test
    fun `a host that drops keeps its sessions and reloads when it comes back`() = runTest {
        val (host, link, store) = setUp()
        link.connect()
        runCurrent()
        assertEquals(EngineStatus.Connected, store.status.value)

        link.drop()
        runCurrent()
        assertEquals(EngineStatus.Unreachable, store.status.value)
        assertEquals(setOf(KoeWire.S1), store.state.value.sessions.keys)

        link.state.value = ai.koecode.connection.engine.ConnectionState.Connecting(ai.koecode.connection.engine.ConnectionRoute.Host("host-engine-1"))
        runCurrent()
        assertEquals(EngineStatus.Unreachable, store.status.value)

        host.sessions = listOf(KoeWire.session(), KoeWire.session(id = KoeWire.S2, name = "second"))
        host.seq = 30
        link.connect()
        runCurrent()
        assertEquals(EngineStatus.Connected, store.status.value)
        assertEquals(setOf(KoeWire.S1, KoeWire.S2), store.state.value.sessions.keys)
    }

    @Test
    fun `the first connection reads as connecting, not reconnecting`() = runTest {
        val (_, _, store) = setUp()
        runCurrent()
        assertEquals(EngineStatus.Connecting, store.status.value)
    }
}

/** A [ClientStore] holding [stores] as they are (for the dispatcher over one store). */
fun TestScope.clientOf(vararg stores: EngineStore): ClientStore {
    val byLink = stores.associateBy { it.link }
    val entries = kotlinx.coroutines.flow.flowOf(stores.map { EngineEntry(it.engineId, it.engineId, it.link) })
    return ClientStore(entries, backgroundScope) { link, _ -> byLink.getValue(link) }.also { runCurrent() }
}
