// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.koewire.ChatHistoryResult
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPermissionOutcome
import ai.koecode.koewire.ChatStatusCode
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Message
import ai.koecode.koewire.ProjectListResult
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.Question
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.SessionListResult
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.ToolDetail
import ai.koecode.koewire.TurnOrigin
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.HistoryDirection
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

/** Chained scenarios through the reducers. */
class EngineStateScenariosTest {
    private fun loaded(vararg sessions: ai.koecode.koewire.Session = arrayOf(KoeWire.session())): EngineState =
        EngineState("engine-1")
            .withSessionList(SessionListResult(sessions.toList()), 10)
            .withProjectList(ProjectListResult(listOf(KoeWire.project())), 10)

    private val EngineState.s1 get() = sessions.getValue(KoeWire.S1)

    @Test
    fun aFullTurnWithToolsAndAnAnswer() {
        val state = loaded().reduceAll(
            listOf(
                KoeWire.chat(KoeWire.userItem("m-1", ts = 100, text = "Ejecuta los tests")),
                KoeWire.patch(2, SessionChanges(activity = SessionActivity.Working, turnOrigin = TurnOrigin.User)),
                KoeWire.chat(KoeWire.userItem("m-1", ts = 100, text = "Ejecuta los tests", ChatUserDelivery.Delivered, rev = 2)),
                KoeWire.patch(3, SessionChanges(currentTool = "Bash")),
                KoeWire.chat(KoeWire.toolItem("toolu_1", ts = 200, ChatToolState.Running, rev = 1)),
            ),
        )
        assertTrue(state.s1.isProcessing)
        assertEquals(SessionPhase.Working, state.s1.phase)
        assertEquals(ChatToolState.Running, (state.chat(KoeWire.S1)["toolu_1"] as ChatEntry.Tool).tool.state)

        val done = state.reduceAll(
            listOf(
                KoeWire.chat(KoeWire.toolItem("toolu_1", ts = 200, ChatToolState.Succeeded, rev = 2, ToolDetail("go test", resultInfo = "ok"))),
                KoeWire.chat(KoeWire.assistantItem("a-1", ts = 300, text = "Todos los tests **pasan**.")),
                KoeWire.patch(
                    4,
                    SessionChanges(activity = SessionActivity.Idle, awaitingReplySince = 300),
                    unset = listOf("current_tool", "turn_origin"),
                ),
            ),
        )
        val chat = done.chat(KoeWire.S1)
        assertEquals(listOf("m-1", "toolu_1", "a-1"), chat.entries.map { it.id })
        assertEquals(ChatEntry.Delivery.Delivered, (chat["m-1"] as ChatEntry.User).delivery)
        val tool = (chat["toolu_1"] as ChatEntry.Tool).tool
        assertEquals(ChatToolState.Succeeded, tool.state)
        assertEquals("ok", tool.detail?.resultInfo)
        assertEquals("Todos los tests **pasan**.", chat.lastMessage?.messageText)
        assertFalse(done.s1.isProcessing)
        assertNull(done.s1.currentTool)
        assertNull(done.s1.turnOrigin)
        assertEquals(SessionPhase.AwaitingReply, done.s1.phase)
        assertEquals(Attention.Reply, done.s1.attention)

        // Read («dismiss»): awaiting_reply_since goes away.
        val read = done.reduce(KoeWire.patch(5, SessionChanges(), unset = listOf("awaiting_reply_since")))
        assertEquals(SessionPhase.Idle, read.s1.phase)
        assertNull(read.s1.attention)
    }

    @Test
    fun aPermissionAskedAndAnswered() {
        val asked = loaded(KoeWire.session(activity = SessionActivity.Working)).reduceAll(
            listOf(
                KoeWire.patch(2, SessionChanges(activity = SessionActivity.WaitingPermission, pendingPermission = KoeWire.permission())),
                KoeWire.chat(KoeWire.permissionItem("toolu_01ABC", ts = 100, rev = 1)),
            ),
        )
        assertEquals(SessionPhase.NeedsPermission, asked.s1.phase)
        assertEquals(Attention.Permission, asked.s1.attention)
        assertEquals("r-toolu_01ABC", asked.s1.pendingPermission?.requestId)

        val answered = asked.reduceAll(
            listOf(
                KoeWire.patch(3, SessionChanges(activity = SessionActivity.Working), unset = listOf("pending_permission")),
                KoeWire.chat(KoeWire.permissionItem("toolu_01ABC", ts = 100, rev = 2, outcome = ChatPermissionOutcome.AllowedAlways)),
            ),
        )
        assertNull(answered.s1.attention)
        assertEquals(SessionPhase.Working, answered.s1.phase)
        val entry = answered.chat(KoeWire.S1)["perm-toolu_01ABC"] as ChatEntry.Permission
        assertEquals(ChatPermissionOutcome.AllowedAlways, entry.permission.outcome)
        assertEquals(1, answered.chat(KoeWire.S1).entries.size)
    }

    @Test
    fun aQuestionAnswered() {
        val question = Question(
            questions = listOf(
                QuestionItem("¿Qué base de datos?", options = listOf(QuestionOption("Postgres"), QuestionOption("SQLite"))),
                QuestionItem("¿Con migraciones?", options = listOf(QuestionOption("Sí"), QuestionOption("No"))),
            ),
            currentIndex = 0,
            answers = emptyList(),
        )
        val pending = KoeWire.permission("toolu_ASK").copy(tool = "AskUserQuestion", message = KoeWireFixtures.permissionMessage(""), allowAlways = false, question = question)
        val asked = loaded(KoeWire.session(activity = SessionActivity.Working))
            .reduce(KoeWire.patch(2, SessionChanges(activity = SessionActivity.WaitingPermission, pendingPermission = pending)))
        assertEquals(SessionPhase.HasQuestion, asked.s1.phase)
        assertEquals(Attention.Question, asked.s1.attention)

        // The first answer moves to the second question; the last one ends the prompt.
        val next = asked.reduce(
            KoeWire.patch(3, SessionChanges(pendingPermission = pending.copy(question = question.copy(currentIndex = 1, answers = listOf(0))))),
        )
        assertEquals(1L, next.s1.pendingPermission?.question?.currentIndex)
        assertEquals(SessionPhase.HasQuestion, next.s1.phase)

        val answered = next.reduce(KoeWire.patch(4, SessionChanges(activity = SessionActivity.Working), unset = listOf("pending_permission")))
        assertNull(answered.s1.attention)
        assertEquals(SessionPhase.Working, answered.s1.phase)
    }

    @Test
    fun aCancellation() {
        val cancelled = loaded(KoeWire.session(activity = SessionActivity.Working)).reduceAll(
            listOf(
                KoeWire.chat(KoeWire.toolItem("toolu_1", ts = 100, ChatToolState.Running, rev = 1)),
                KoeWire.chat(KoeWire.toolItem("toolu_1", ts = 100, ChatToolState.Failed, rev = 2)),
                KoeWire.chat(KoeWire.statusItem("st-1", ts = 200, ChatStatusCode.Cancelled)),
                KoeWire.patch(2, SessionChanges(activity = SessionActivity.Idle)),
            ),
        )
        assertEquals(SessionPhase.Idle, cancelled.s1.phase)
        val last = cancelled.chat(KoeWire.S1).entries.last()
        assertIs<ChatEntry.Status>(last)
        assertEquals(ChatStatusCode.Cancelled, last.status.code)
    }

    @Test
    fun oneSessionEndsAnotherClosesAndAThirdIsDeleted() {
        val s2 = KoeWire.session(id = KoeWire.S2, name = "web", sortOrder = 1)
        val s3 = KoeWire.session(id = "3a1d2c4b-0000-4000-8000-000000000003", name = "old", sortOrder = 2)
        val state = loaded(KoeWire.session(), s2, s3).reduceAll(
            listOf(
                KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Adiós")),
                KoeWire.chat(KoeWire.item("a-9", 1, 100, ChatItemKind.Assistant, sessionId = s3.id, assistant = ai.koecode.koewire.ChatAssistant("x"))),
                // The agent of S1 exits by itself.
                KoeWire.chat(KoeWire.statusItem("st-1", ts = 200, ChatStatusCode.SessionEnded)),
                KoeWire.patch(2, SessionChanges(status = SessionStatus.Stopped, activity = SessionActivity.Idle)),
                // S2 is closed by the user (`session.close`): it stays, stopped.
                KoeWire.patch(2, SessionChanges(status = SessionStatus.Stopped), sessionId = KoeWire.S2),
                // S3 is deleted (`session.delete`).
                KoeWire.removed(s3.id),
            ),
        )
        assertEquals(SessionPhase.Stopped, state.s1.phase)
        assertEquals(ChatStatusCode.SessionEnded, (state.chat(KoeWire.S1).entries.last() as ChatEntry.Status).status.code)
        assertEquals(SessionPhase.Stopped, state.sessions.getValue(KoeWire.S2).phase)
        assertFalse(s3.id in state.sessions)
        assertFalse(s3.id in state.chats)
        assertEquals(listOf(KoeWire.S1, KoeWire.S2), SessionOrder.of(state).all.map { it.id })
    }

    @Test
    fun projectsFollowTheEnginesOrderWhenItSendsOne() {
        val a = KoeWire.project("pa", name = "A").copy(sortOrder = 2)
        val b = KoeWire.project("pb", name = "B").copy(sortOrder = 1)
        val older = KoeWire.project("pc", name = "C")
        val state = EngineState("e").withProjectList(ProjectListResult(listOf(a, older, b)), 1)
        assertEquals(listOf("pb", "pa", "pc"), SessionOrder.of(state).projects.map { it.first.id })
        // Moved elsewhere (`project.reorder`): its `project.upsert` carries the new place.
        val moved = state.reduce(Frame(ProjectUpsert(a.copy(rev = 2, sortOrder = 0)), seq = 2))
        assertEquals(listOf("pa", "pb", "pc"), SessionOrder.of(moved).projects.map { it.first.id })
    }

    @Test
    fun aPatchThatSkipsARevisionAsksForTheList() {
        val state = loaded()
        val skipped = state.reduce(KoeWire.patch(3, SessionChanges(activity = SessionActivity.Working)))
        assertTrue(skipped.needsSessionList)
        assertEquals(state.s1, skipped.s1)

        // The reload clears it.
        val reloaded = skipped.withSessionList(SessionListResult(listOf(KoeWire.session(rev = 3, activity = SessionActivity.Working))), 20)
        assertFalse(reloaded.needsSessionList)
        assertEquals(SessionPhase.Working, reloaded.s1.phase)

        // A stale patch (rev already held) is ignored without a reload.
        val stale = state.reduce(KoeWire.patch(1, SessionChanges(activity = SessionActivity.Working)))
        assertSame(state, stale)

        // A patch of a session the state does not know asks for the list too.
        assertTrue(state.reduce(KoeWire.patch(2, SessionChanges(), sessionId = KoeWire.S2)).needsSessionList)
    }

    @Test
    fun eventsAlreadyInTheListAreIgnored() {
        val state = loaded()
        val old = Frame(ai.koecode.koewire.SessionRemoved(KoeWire.S1), seq = 10)
        assertSame(state, state.reduce(old))
        val newer = Frame(ai.koecode.koewire.SessionRemoved(KoeWire.S1), seq = 11)
        assertTrue(state.reduce(newer).sessions.isEmpty())
    }

    @Test
    fun aPageOfHistoryBackAndAGapFilledForward() {
        fun page(vararg ids: Pair<String, Long>, hasMore: Boolean, cursor: String?) = ChatHistoryResult(
            items = ids.map { (id, ts) -> KoeWire.assistantItem(id, ts, id) },
            hasMore = hasMore,
            cursor = cursor,
        )
        // A live item arrives before the history.
        val live = loaded().reduce(KoeWire.chat(KoeWire.assistantItem("a-5", 500, "a-5")))
        val newest = live.withHistory(KoeWire.S1, HistoryDirection.Newest, page("a-3" to 300, "a-4" to 400, hasMore = true, cursor = "c:3"))
        var chat = newest.chat(KoeWire.S1)
        assertTrue(chat.loaded)
        assertEquals(listOf("a-3", "a-4", "a-5"), chat.entries.map { it.id })
        assertEquals("c:3", chat.backCursor)

        val older = newest.withHistory(KoeWire.S1, HistoryDirection.Before, page("a-1" to 100, "a-2" to 200, hasMore = false, cursor = "c:1"))
        chat = older.chat(KoeWire.S1)
        assertEquals(listOf("a-1", "a-2", "a-3", "a-4", "a-5"), chat.entries.map { it.id })
        assertFalse(chat.hasMoreBefore)
        assertEquals("c:1", chat.backCursor)

        // After a reconnection with a gap: what changed since, by the forward cursor.
        assertEquals("c:3", chat.forwardCursor)
        val filled = older.withHistory(
            KoeWire.S1,
            HistoryDirection.After,
            ChatHistoryResult(
                items = listOf(KoeWire.assistantItem("a-5", 500, "a-5 editado", rev = 2), KoeWire.assistantItem("a-6", 600, "a-6")),
                hasMore = false,
                cursor = "c:6",
            ),
        ).chat(KoeWire.S1)
        assertEquals(listOf("a-1", "a-2", "a-3", "a-4", "a-5", "a-6"), filled.entries.map { it.id })
        assertEquals("a-5 editado", filled["a-5"]?.messageText)
        assertEquals("c:6", filled.forwardCursor)
        assertFalse(filled.hasMoreBefore)
    }

    @Test
    fun aPageBackWrittenInTheSameMillisecondAsTheNewestStaysBeforeIt() {
        // A turn's 70 messages in two milliseconds, as the engine writes them; pages of 50 (B verification).
        val items = (1..70).map { KoeWire.assistantItem("a-$it", if (it <= 47) 1_000 else 1_001, "Línea $it") }
        val newest = loaded().withHistory(KoeWire.S1, HistoryDirection.Newest, page(*items.subList(20, 70).toTypedArray(), hasMore = true))
        val older = newest.withHistory(KoeWire.S1, HistoryDirection.Before, page(*items.subList(0, 20).toTypedArray()))
        assertEquals(items.map { it.id }, older.chat(KoeWire.S1).entries.map { it.id })
        // Live items of the same millisecond still go after what is held.
        val live = older.reduce(KoeWire.chat(KoeWire.assistantItem("a-71", 1_001, "Línea 71")))
        assertEquals("a-71", live.chat(KoeWire.S1).entries.last().id)
    }

    @Test
    fun aSessionUpsertReplacesTheSessionOnlyWithAHigherRev() {
        val held = loaded(KoeWire.session(rev = 5, name = "koecode"))
        // An older or the same revision, arriving late or twice, changes nothing.
        assertSame(held, held.reduce(KoeWire.upsert(KoeWire.session(rev = 4, name = "antes"))))
        assertSame(held, held.reduce(KoeWire.upsert(KoeWire.session(rev = 5, name = "igual"))))
        // A newer one replaces it.
        val newer = held.reduce(KoeWire.upsert(KoeWire.session(rev = 6, name = "después")))
        assertEquals("después", newer.sessions[KoeWire.S1]?.name)
        assertEquals(6, newer.sessions[KoeWire.S1]?.rev)
    }

    @Test
    fun aChatUpsertReplacesItsItemOnlyWithAHigherRev() {
        val first = loaded().reduce(KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Hola")))
        val second = first.reduce(KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Hola, mundo", rev = 2)))
        assertEquals("Hola, mundo", second.chat(KoeWire.S1)["a-1"]?.messageText)
        assertEquals(1, second.chat(KoeWire.S1).entries.size)
        // An older revision arriving late changes nothing.
        assertSame(second.chat(KoeWire.S1), second.reduce(KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Hola"))).chat(KoeWire.S1))
    }

    @Test
    fun aLocalPromptTravelsUntilTheHostHasIt() {
        val prompt = ChatEntry.User("m-1", KoeWire.S1, rev = 0, ts = 100, text = "Hola", voice = false, delivery = ChatEntry.Delivery.Sending, deviceName = null)
        val sending = loaded().withLocalPrompt(prompt)
        assertEquals(ChatEntry.Delivery.Sending, (sending.chat(KoeWire.S1)["m-1"] as ChatEntry.User).delivery)
        val failed = sending.withDelivery(KoeWire.S1, "m-1", ChatEntry.Delivery.Failed)
        assertEquals(ChatEntry.Delivery.Failed, (failed.chat(KoeWire.S1)["m-1"] as ChatEntry.User).delivery)

        // The host's item (id = message_id) replaces it, and the outbox can no longer move it back.
        val hosted = sending.reduce(KoeWire.chat(KoeWire.userItem("m-1", ts = 101, text = "Hola")))
        assertEquals(ChatEntry.Delivery.Received, (hosted.chat(KoeWire.S1)["m-1"] as ChatEntry.User).delivery)
        val delivered = hosted.reduce(KoeWire.chat(KoeWire.userItem("m-1", 101, "Hola", ChatUserDelivery.Delivered, rev = 2)))
        val late = delivered.withDelivery(KoeWire.S1, "m-1", ChatEntry.Delivery.Received)
        assertEquals(ChatEntry.Delivery.Delivered, (late.chat(KoeWire.S1)["m-1"] as ChatEntry.User).delivery)
        assertEquals(1, late.chat(KoeWire.S1).entries.size)

        // Cancelled before the agent answered: the agent dropped it, and the chat keeps it, marked.
        val discarded = delivered.reduce(KoeWire.chat(KoeWire.userItem("m-1", 101, "Hola", ChatUserDelivery.Discarded, rev = 3)))
        assertEquals(ChatEntry.Delivery.Discarded, (discarded.chat(KoeWire.S1)["m-1"] as ChatEntry.User).delivery)
    }

    @Test
    fun unknownKindsAndFramesAreIgnored() {
        val state = loaded()
        val unknownKind = KoeWire.item("x-1", 1, 100, ChatItemKind.Unknown("hologram"))
        assertSame(state, state.reduce(KoeWire.chat(unknownKind)))
        // A known kind without its payload.
        assertSame(state, state.reduce(KoeWire.chat(KoeWire.item("x-2", 1, 100, ChatItemKind.Tool))))
        // An unknown frame type.
        val unknownFrame = Frame(Message.Unknown("session.teleported", KoeValue.Obj(mapOf())), seq = 99)
        assertSame(state, state.reduce(unknownFrame))
        // Unknown names in unset.
        val patched = state.reduce(KoeWire.patch(2, SessionChanges(), unset = listOf("aura")))
        assertEquals(2, patched.s1.rev)
    }
}
