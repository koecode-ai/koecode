// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.ChatUpsert
import ai.koecode.koewire.Frame
import ai.koecode.koewire.ProjectRemoved
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.SessionPatch
import ai.koecode.koewire.SessionQueueChanged
import ai.koecode.koewire.SessionRemoved
import ai.koecode.koewire.SessionTurnEnded
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.TaskScope
import ai.koecode.koewire.TaskUpsert
import ai.koecode.koewire.result
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.HistoryDirection
import ai.koecode.state.tasks.TaskScopeRef
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Every fixture of `protocol/schema/koewire/fixtures` that touches the state reduces without error. */
class StateFixturesTest {
    private val dir = File(System.getProperty("koecode.koewire.fixturesDir") ?: error("koecode.koewire.fixturesDir not set"))

    private fun frame(name: String): Frame {
        val frame = Frame.decode(File(dir, "$name.msgpack").readBytes())
        assertNull(frame.decodeError, "$name decodes")
        return frame
    }

    private fun rpcResult(name: String): RpcResult = frame("rpc_result@$name").message as RpcResult

    /** The engine as `session.list` and `project.list` leave it, before the events. */
    private fun loaded(): EngineState {
        val sessions = rpcResult("session.list").result(RpcMethods.SessionList)
        val projects = rpcResult("project.list").result(RpcMethods.ProjectList)
        return EngineState("engine-1").withSessionList(sessions, 0).withProjectList(projects, 0)
    }

    private fun stateFixtures(): List<String> = dir.listFiles()!!
        .map { it.name }
        .filter { it.endsWith(".msgpack") }
        .map { it.removeSuffix(".msgpack") }
        .filter { name ->
            val type = name.substringBefore("@")
            type.startsWith("session.") || type.startsWith("project.") || type == "chat.upsert"
        }
        .sorted()

    @Test
    fun theListsLoad() {
        val state = loaded()
        assertEquals(2, state.sessions.size)
        assertTrue(state.sessionsLoaded)
        assertTrue(state.projects.isNotEmpty())
        val session = state.sessions.getValue(KoeWire.S1)
        assertEquals(42, session.rev)
        assertEquals(SessionPhase.NeedsPermission, session.phase)
        assertEquals(Attention.Permission, session.attention)
    }

    @Test
    fun everyStateEventFixtureReduces() {
        val names = stateFixtures()
        assertTrue(names.size >= 20, "found ${names.size} state fixtures: $names")
        for (name in names) {
            val frame = frame(name)
            val before = loaded()
            val after = before.reduce(frame)
            when (val message = frame.message) {
                is SessionUpsert -> {
                    val held = before.sessions[message.session.id]
                    val expected = if (held == null || message.session.rev > held.rev) message.session else held
                    assertEquals(expected, after.sessions[message.session.id], name)
                }
                is SessionRemoved -> assertFalse(message.sessionId in after.sessions, name)
                is SessionPatch -> {
                    val held = before.sessions[message.sessionId]
                    if (held != null && message.rev == held.rev + 1) {
                        assertEquals(message.rev, after.sessions.getValue(message.sessionId).rev, name)
                    } else {
                        // Not the next revision of the copy held: the list is reloaded instead.
                        assertTrue(after.needsSessionList || (held != null && message.rev <= held.rev), name)
                    }
                }
                is ProjectUpsert -> assertEquals(message.project.rev, after.projects[message.project.id]?.rev, name)
                is ProjectRemoved -> assertFalse(message.projectId in after.projects, name)
                is ChatUpsert -> {
                    // Every kind is kept, the work thread's plan and thought too.
                    val entry = after.chat(message.item.sessionId)[message.item.id]
                    assertNotNull(entry, name)
                    assertEquals(message.item.rev, entry.rev, name)
                }
                // The app draws the end of a turn from the session's own state: the event changes nothing.
                is SessionTurnEnded -> assertEquals(before, after, name)
                // A queue no chat read is not kept; a held one becomes the event's whole queue.
                is SessionQueueChanged -> {
                    assertEquals(before, after, name)
                    val held = before.withQueue(message.sessionId, emptyList()).reduce(frame)
                    assertEquals(message.entries, held.queues[message.sessionId], name)
                }
                else -> error("$name: not a state event")
            }
        }
    }

    @Test
    fun thePatchFixturesApplyInTheirOrder() {
        // session.upsert (rev 42) → patch 43 → patch@unset 44 → patch@question 45.
        val state = loaded().reduceAll(
            listOf("session.upsert", "session.patch", "session.patch@unset", "session.patch@question").map(::frame),
        )
        val session = state.sessions.getValue(KoeWire.S1)
        assertFalse(state.needsSessionList)
        assertEquals(45, session.rev)
        assertEquals(SessionPhase.HasQuestion, session.phase)
        assertNull(session.currentTool)
        assertNull(session.awaitingReplySince)
        assertEquals(listOf("¿Qué base de datos?"), session.pendingPermission?.question?.questions?.map { it.question })
    }

    @Test
    fun theHistoryFixtureLoadsAsTheNewestPage() {
        val page = rpcResult("chat.history").result(RpcMethods.ChatHistory)
        val chat = loaded().withHistory(KoeWire.S1, HistoryDirection.Newest, page).chat(KoeWire.S1)
        assertTrue(chat.loaded)
        assertTrue(chat.hasMoreBefore)
        assertEquals("c:0037", chat.backCursor)
        assertEquals(listOf("st-0001", "toolu_01SUB", "toolu_01EDIT", "a-0001", "pm-1"), chat.entries.map { it.id })
        assertIs<ChatEntry.Subagent>(chat["toolu_01SUB"])
        assertEquals("¿Puedes revisar el esquema?", chat.lastMessage?.messageText)
    }

    @Test
    fun theTaskFixturesApplyToTheFixtureList() {
        // task.list (seq 210: two tasks) → upsert 211 (a third) → upsert@session 212 (another scope, not
        // held) → removed 213 (the first two) → reordered 214: the third task alone.
        val scope = TaskScopeRef(TaskScope.Project, KoeWire.P1)
        val loaded = EngineState("engine-1").withTaskList(scope, rpcResult("task.list").result(RpcMethods.TaskList), 210)
        val names = dir.listFiles()!!.map { it.name.removeSuffix(".msgpack") }.filter { it.startsWith("task.") && !it.endsWith(".json") }
        val frames = names.map(::frame).sortedBy { it.seq }
        assertTrue(frames.size >= 4, "found $names")
        val state = loaded.reduceAll(frames)
        val list = state.taskLists.getValue(scope)
        assertEquals(listOf((frame("task.upsert").message as TaskUpsert).task), list.tasks)
        // «Web» went with its tasks; «app» is the listed session default (and the third task's area).
        assertEquals(listOf("app"), list.areas())
        assertEquals(setOf(scope), state.taskLists.keys, "only the loaded scope is held")
    }

    @Test
    fun theQueueFixturesReadAndFollow() {
        val read = rpcResult("session.queue").result(RpcMethods.SessionQueue)
        val changed = frame("session.queue_changed").message as SessionQueueChanged
        val ref = SessionQueueRef(changed.sessionId)
        val held = ref.applyTo(loaded(), read, 0)
        assertEquals(read.entries, held.queues[changed.sessionId])
        assertTrue(ref in held.heldLists, "read again with the lists after a reconnection")
        val after = held.reduce(frame("session.queue_changed"))
        assertEquals(changed.entries, after.queues[changed.sessionId])
    }

    @Test
    fun everyChatFixtureBecomesAnEntry() {
        for (name in stateFixtures().filter { it.startsWith("chat.upsert") }) {
            val item = (frame(name).message as ChatUpsert).item
            assertNotNull(ChatEntry.from(item), name)
        }
    }

    /** The work thread's plan and thought are entries of their own, no longer left out as an unknown kind. */
    @Test
    fun thePlanAndTheThoughtAreEntries() {
        val plan = assertIs<ChatEntry.Plan>(ChatEntry.from((frame("chat.upsert@plan").message as ChatUpsert).item))
        assertTrue(plan.plan.entries.isNotEmpty())
        val thought = assertIs<ChatEntry.Thought>(ChatEntry.from((frame("chat.upsert@thought").message as ChatUpsert).item))
        assertEquals(6000L, thought.thought.durationMs)
    }
}
