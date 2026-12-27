// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice.session

import ai.koecode.android.TestFixtures
import ai.koecode.android.text.AppStrings
import ai.koecode.connection.ASK_USER_QUESTION_TOOL
import ai.koecode.koewire.ChatStatus
import ai.koecode.koewire.ChatStatusCode
import ai.koecode.koewire.ChatThought
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.Text
import ai.koecode.koewire.TurnOrigin
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import ai.koecode.voice.fsm.VoiceEffect
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.fsm.VoiceFsmRig
import ai.koecode.voice.fsm.VoiceSessionSnapshot
import ai.koecode.voice.fsm.VoiceState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** What voice reads from a session's KoeWire state: the snapshot and the events of each change. */
class VoiceSessionReaderTest {
    private val ref = SessionRef("e1", "s1")
    private val reader = VoiceSessionReader(ref) { AppStrings.spanish.render(it) }

    // --- Builders ------------------------------------------------------------------------------------

    private var ts = 1_000L

    private fun session(
        activity: SessionActivity = SessionActivity.Idle,
        status: SessionStatus = SessionStatus.Running,
        pending: PendingPermission? = null,
        origin: TurnOrigin? = null,
    ): Session = TestFixtures.session("s1", status = status, activity = activity, pending = pending).copy(turnOrigin = origin)

    private fun state(session: Session?, chat: SessionChat = SessionChat(loaded = true)) = ClientState(
        listOf(
            TestFixtures.engine(
                "e1",
                sessions = listOfNotNull(session),
                chats = mapOf("s1" to chat),
            ),
        ),
    )

    private fun assistant(id: String, text: String, at: Long = ++ts, rev: Long = 1) = ChatEntry.Assistant(id, "s1", rev, at, text)

    private fun user(id: String, delivery: ChatEntry.Delivery, voice: Boolean = false, at: Long = ++ts, rev: Long = 1) =
        ChatEntry.User(id, "s1", rev, at, "haz algo", voice, delivery, deviceName = null)

    private fun tool(id: String, name: String, state: ChatToolState, agentId: String? = null, at: Long = ++ts, rev: Long = 1) =
        ChatEntry.Tool(id, "s1", rev, at, ChatTool(toolUseId = id, name = name, agentId = agentId, state = state))

    private fun status(id: String, code: ChatStatusCode, at: Long = ++ts) = ChatEntry.Status(id, "s1", 1, at, ChatStatus(code = code))

    private fun chat(vararg entries: ChatEntry, loaded: Boolean = true) = SessionChat(loaded = true).upsertAll(entries.toList()).copy(loaded = loaded)

    private fun next(session: Session?, chat: SessionChat = SessionChat(loaded = true)) = reader.next(state(session, chat))

    private val questionPrompt = TestFixtures.question(
        toolUseId = "toolu_q",
        items = listOf(
            QuestionItem("¿Qué base de datos?", options = listOf(QuestionOption("Postgres"), QuestionOption("SQLite"))),
            QuestionItem("¿Con migraciones?", options = listOf(QuestionOption("Sí"), QuestionOption("No"))),
        ),
    )

    // --- Snapshot ------------------------------------------------------------------------------------

    @Test
    fun `the snapshot of an idle session is not processing, with the app's mutes`() {
        val snapshot = VoiceSessionReader.snapshot(state(session()), ref, micMuted = true, speakerMuted = false)
        assertEquals(VoiceSessionSnapshot(isMicMuted = true), snapshot)
    }

    @Test
    fun `the snapshot of a working or compacting session is processing`() {
        assertTrue(VoiceSessionReader.snapshot(state(session(SessionActivity.Working)), ref, false, false).isProcessing)
        assertTrue(VoiceSessionReader.snapshot(state(session(SessionActivity.Compacting)), ref, false, false).isProcessing)
        assertFalse(VoiceSessionReader.snapshot(state(session(status = SessionStatus.Stopped)), ref, false, false).isProcessing)
    }

    @Test
    fun `the snapshot carries the pending permission with its tool, id and always`() {
        val pending = TestFixtures.permission(tool = "Bash", toolUseId = "toolu_1", allowAlways = false)
        val snapshot = VoiceSessionReader.snapshot(state(session(SessionActivity.WaitingPermission, pending = pending)), ref, false, true)
        assertEquals(
            VoiceSessionSnapshot(
                isProcessing = true,
                isWaitingPermission = true,
                hasPendingRequest = true,
                pendingPermissionTool = "Bash",
                pendingPermissionRequestId = "r-toolu_1",
                pendingPermissionToolUseId = "toolu_1",
                pendingPermissionAllowAlways = false,
                isSpeakerMuted = true,
            ),
            snapshot,
        )
    }

    @Test
    fun `the snapshot of a question names AskUserQuestion and never offers always`() {
        val snapshot = VoiceSessionReader.snapshot(state(session(SessionActivity.WaitingPermission, pending = questionPrompt)), ref, false, false)
        assertEquals(ASK_USER_QUESTION_TOOL, snapshot.pendingPermissionTool)
        assertEquals("toolu_q", snapshot.pendingPermissionToolUseId)
        assertFalse(snapshot.pendingPermissionAllowAlways)
    }

    @Test
    fun `the snapshot of an unknown session is only the mutes`() {
        val snapshot = VoiceSessionReader.snapshot(state(null), SessionRef("e1", "other"), micMuted = false, speakerMuted = true)
        assertEquals(VoiceSessionSnapshot(isSpeakerMuted = true), snapshot)
        assertEquals(VoiceSessionSnapshot.None, VoiceSessionReader.snapshot(state(session()), null, false, false))
    }

    // --- The turn ------------------------------------------------------------------------------------

    @Test
    fun `the first state is only remembered, even mid-turn`() {
        assertEquals(emptyList<VoiceEvent>(), next(session(SessionActivity.Working), chat(assistant("a1", "Hola"))))
    }

    @Test
    fun `a turn the user opened starts and ends`() {
        next(session())
        assertEquals(listOf(VoiceEvent.AgentProcessingStarted), next(session(SessionActivity.Working, origin = TurnOrigin.User)))
        assertEquals(listOf(VoiceEvent.AgentProcessingFinished), next(session()))
    }

    @Test
    fun `a background turn says so before it starts`() {
        next(session())
        assertEquals(
            listOf(VoiceEvent.BackgroundTurnStarted, VoiceEvent.AgentProcessingStarted),
            next(session(SessionActivity.Working, origin = TurnOrigin.Background)),
        )
    }

    @Test
    fun `a delivered prompt is submitted once, and the reply comes before the turn's end`() {
        next(session())
        val sending = user("u1", ChatEntry.Delivery.Sending, voice = true)
        assertEquals(emptyList<VoiceEvent>(), next(session(), chat(sending)))
        val received = sending.copy(rev = 2, delivery = ChatEntry.Delivery.Received)
        assertEquals(emptyList<VoiceEvent>(), next(session(), chat(received)))
        val delivered = received.copy(rev = 3, delivery = ChatEntry.Delivery.Delivered)
        assertEquals(
            listOf(VoiceEvent.AgentProcessingStarted, VoiceEvent.UserPromptSubmitted),
            next(session(SessionActivity.Working, origin = TurnOrigin.User), chat(delivered)),
        )
        assertEquals(
            listOf(VoiceEvent.AgentResponseReceived("Hecho.", "a1"), VoiceEvent.AgentProcessingFinished),
            next(session(), chat(delivered, assistant("a1", "Hecho."))),
        )
    }

    /** The agent's thought is never read aloud: only its text after it is the reply. */
    @Test
    fun `a thought is never spoken, and the reply stays the agent's text`() {
        next(session())
        val delivered = user("u1", ChatEntry.Delivery.Delivered, voice = true)
        next(session(SessionActivity.Working, origin = TurnOrigin.User), chat(delivered))
        val thought = ChatEntry.Thought("t1", "s1", 1, ++ts, ChatThought("Primero miro la consulta del API.", 6000))
        assertEquals(emptyList<VoiceEvent>(), next(session(SessionActivity.Working, origin = TurnOrigin.User), chat(delivered, thought)))
        assertEquals(
            listOf(VoiceEvent.AgentResponseReceived("Hecho.", "a1"), VoiceEvent.AgentProcessingFinished),
            next(session(), chat(delivered, thought, assistant("a1", "Hecho."))),
        )
    }

    @Test
    fun `a prompt that ends not sent says so once`() {
        next(session())
        val sending = user("u1", ChatEntry.Delivery.Sending, voice = true)
        assertEquals(emptyList<VoiceEvent>(), next(session(), chat(sending)))
        val failed = sending.copy(delivery = ChatEntry.Delivery.Failed)
        assertEquals(listOf(VoiceEvent.PromptNotSent), next(session(), chat(failed)))
        assertEquals(
            listOf(VoiceEvent.AgentResponseReceived("Otra cosa", "a1")),
            next(session(), chat(failed, assistant("a1", "Otra cosa"))),
        )
    }

    @Test
    fun `a reply is read once, not again with a later rev`() {
        next(session(SessionActivity.Working))
        val reply = assistant("a1", "Primera parte.")
        assertEquals(listOf(VoiceEvent.AgentResponseReceived("Primera parte.", "a1")), next(session(SessionActivity.Working), chat(reply)))
        assertEquals(emptyList<VoiceEvent>(), next(session(SessionActivity.Working), chat(reply.copy(rev = 2, text = "Primera parte, revisada."))))
    }

    @Test
    fun `replies, tools and replies keep the chat's order`() {
        next(session(SessionActivity.Working))
        val events = next(
            session(SessionActivity.Working),
            chat(assistant("a1", "Miro el fichero."), tool("t1", "Read", ChatToolState.Running), assistant("a2", "Ya está.")),
        )
        assertEquals(
            listOf(VoiceEvent.AgentResponseReceived("Miro el fichero.", "a1"), VoiceEvent.ToolStarted("Read"), VoiceEvent.AgentResponseReceived("Ya está.", "a2")),
            events,
        )
    }

    @Test
    fun `a tool starts and finishes with its tool use id, and one that arrives finished does both`() {
        next(session(SessionActivity.Working))
        val running = tool("toolu_1", "Bash", ChatToolState.Running)
        assertEquals(listOf(VoiceEvent.ToolStarted("Bash")), next(session(SessionActivity.Working), chat(running)))

        val events = next(session(SessionActivity.Working), chat(running.copy(rev = 2, tool = running.tool.copy(state = ChatToolState.Succeeded))))
        val finished = events.single() as VoiceEvent.ToolFinished
        assertEquals("Bash", finished.tool)
        assertEquals("toolu_1", finished.toolUseId)

        val quick = tool("toolu_2", "Grep", ChatToolState.Failed)
        val both = next(session(SessionActivity.Working), chat(running.copy(rev = 2, tool = running.tool.copy(state = ChatToolState.Succeeded)), quick))
        assertEquals(VoiceEvent.ToolStarted("Grep"), both[0])
        assertEquals("toolu_2", (both[1] as VoiceEvent.ToolFinished).toolUseId)
    }

    @Test
    fun `a subagent's tools make no sound`() {
        next(session(SessionActivity.Working))
        assertEquals(emptyList<VoiceEvent>(), next(session(SessionActivity.Working), chat(tool("t1", "Read", ChatToolState.Running, agentId = "sub1"))))
    }

    // --- Permissions and questions -------------------------------------------------------------------

    @Test
    fun `a permission with always is asked with its tool and message`() {
        next(session(SessionActivity.Working))
        val pending = TestFixtures.permission(tool = "Bash", message = "rm -rf build/", allowAlways = true)
        assertEquals(
            listOf(VoiceEvent.AgentRequestedPermission("Bash", "rm -rf build/", allowAlways = true)),
            next(session(SessionActivity.WaitingPermission, pending = pending)),
        )
        // The same prompt again (a resync) asks nothing.
        assertEquals(emptyList<VoiceEvent>(), next(session(SessionActivity.WaitingPermission, pending = pending)))
    }

    @Test
    fun `a permission without always says so`() {
        next(session(SessionActivity.Working))
        val pending = TestFixtures.permission(tool = "Edit", message = "main.kt", allowAlways = false)
        assertEquals(
            listOf(VoiceEvent.AgentRequestedPermission("Edit", "main.kt", allowAlways = false)),
            next(session(SessionActivity.WaitingPermission, pending = pending)),
        )
    }

    @Test
    fun `a permission's message is translated, in the voice's language`() {
        next(session(SessionActivity.Working))
        val message = Text(code = "permission_run", args = mapOf("command" to KoeValue.Str("ls")), text = "Run: ls")
        val pending = TestFixtures.permission(tool = "Bash").copy(message = message)
        assertEquals(
            listOf(VoiceEvent.AgentRequestedPermission("Bash", "Ejecutar: ls", allowAlways = true)),
            next(session(SessionActivity.WaitingPermission, pending = pending)),
        )
    }

    @Test
    fun `waiting on a permission whose detail has not arrived asks nothing yet`() {
        next(session(SessionActivity.Working))
        assertEquals(emptyList<VoiceEvent>(), next(session(SessionActivity.WaitingPermission)))
        val pending = TestFixtures.permission()
        assertEquals(1, next(session(SessionActivity.WaitingPermission, pending = pending)).size)
    }

    @Test
    fun `a question is asked as AskUserQuestion with its current question`() {
        next(session(SessionActivity.Working))
        assertEquals(
            listOf(VoiceEvent.AgentRequestedPermission(ASK_USER_QUESTION_TOOL, "¿Qué base de datos?", allowAlways = false)),
            next(session(SessionActivity.WaitingPermission, pending = questionPrompt)),
        )
        // Its next question is the same prompt: the answer's effects read it, not a new request.
        val second = questionPrompt.copy(question = questionPrompt.question!!.copy(currentIndex = 1, answers = listOf(0)))
        assertEquals(emptyList<VoiceEvent>(), next(session(SessionActivity.WaitingPermission, pending = second)))
    }

    @Test
    fun `a permission answered elsewhere while the turn goes on is the agent working again`() {
        next(session(SessionActivity.Working))
        val pending = TestFixtures.permission()
        next(session(SessionActivity.WaitingPermission, pending = pending))
        val granted = tool("toolu_1", "Bash", ChatToolState.Succeeded)
        val events = next(session(SessionActivity.Working), chat(granted))
        assertEquals(VoiceEvent.ToolStarted("Bash"), events[0])
        assertEquals("toolu_1", (events[1] as VoiceEvent.ToolFinished).toolUseId)
        assertEquals(VoiceEvent.AgentProcessingStarted, events[2])
        assertEquals(3, events.size)
    }

    @Test
    fun `a permission denied that ends the turn is the turn's end`() {
        next(session(SessionActivity.Working))
        next(session(SessionActivity.WaitingPermission, pending = TestFixtures.permission()))
        assertEquals(listOf(VoiceEvent.AgentProcessingFinished), next(session()))
    }

    // --- Compacting and the session's life -----------------------------------------------------------

    @Test
    fun `compacting starts and ends inside the turn`() {
        next(session())
        assertEquals(
            listOf(VoiceEvent.AgentProcessingStarted, VoiceEvent.AgentCompactingStarted),
            next(session(SessionActivity.Compacting)),
        )
        assertEquals(listOf(VoiceEvent.AgentCompactingFinished), next(session(SessionActivity.Working)))
    }

    @Test
    fun `the process becoming ready and stopping are the session's life, once each`() {
        next(session(status = SessionStatus.Starting))
        assertEquals(listOf(VoiceEvent.SessionReady), next(session()))
        assertEquals(listOf(VoiceEvent.SessionEnded), next(session(status = SessionStatus.Stopped)))

        val restarted = chat(status("st1", ChatStatusCode.SessionStarted))
        assertEquals(listOf(VoiceEvent.SessionReady), next(session(), restarted))
    }

    @Test
    fun `the session ended and started lines of a cleared context are its life in order`() {
        next(session())
        val cleared = chat(status("st1", ChatStatusCode.SessionEnded), status("st2", ChatStatusCode.SessionStarted))
        assertEquals(listOf(VoiceEvent.SessionEnded, VoiceEvent.SessionReady), next(session(), cleared))
    }

    @Test
    fun `a session that goes away has ended`() {
        next(session())
        assertEquals(listOf(VoiceEvent.SessionEnded), next(null))
        assertEquals(emptyList<VoiceEvent>(), next(null))
    }

    // --- History -------------------------------------------------------------------------------------

    @Test
    fun `the chat's first page is history, not replies`() {
        next(session(), SessionChat())
        val page = chat(user("u1", ChatEntry.Delivery.Delivered), assistant("a1", "Respuesta antigua."), tool("t1", "Read", ChatToolState.Succeeded))
        assertEquals(emptyList<VoiceEvent>(), next(session(), page))
    }

    @Test
    fun `a page back is history`() {
        next(session(), chat(assistant("a5", "Reciente.", at = 5_000)))
        val older = SessionChat(loaded = true).upsertAll(listOf(assistant("a1", "Vieja.", at = 100), assistant("a5", "Reciente.", at = 5_000)))
            .copy(hasMoreBefore = true, backCursor = "c1")
        assertEquals(emptyList<VoiceEvent>(), next(session(), older))
    }

    @Test
    fun `live items before the chat is opened are read`() {
        next(session(SessionActivity.Working), SessionChat())
        assertEquals(
            listOf(VoiceEvent.AgentResponseReceived("En vivo.", "a1")),
            next(session(SessionActivity.Working), chat(assistant("a1", "En vivo."), loaded = false)),
        )
    }

    // --- Nothing the user did not open cuts a reply that sounds (iPhone fault EF4EE6FB) ---------------

    @Test
    fun `while A is read, B, a background turn and a turn's end queue behind it and A is never cut`() {
        val rig = VoiceFsmRig()
        fun feed(events: List<VoiceEvent>) = events.forEach(rig::send)

        // The user dictates; the agent works and its reply A starts sounding.
        next(session())
        rig.goToWaitingForAgent("¿Qué hay en el README?")
        val prompt = user("u1", ChatEntry.Delivery.Delivered, voice = true)
        feed(next(session(SessionActivity.Working, origin = TurnOrigin.User), chat(prompt)))
        val a = assistant("a1", "El README explica cómo compilar.")
        feed(next(session(SessionActivity.Working, origin = TurnOrigin.User), chat(prompt, a)))
        rig.send(VoiceEvent.TtsStartedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        rig.clearEffects()

        // While A sounds: reply B, the turn's end, then a background turn ([KoeCode] notice) with reply C.
        val b = assistant("a2", "También tiene una sección de tests.")
        val afterB = next(session(), chat(prompt, a, b))
        assertEquals(listOf(VoiceEvent.AgentResponseReceived(b.text, b.id), VoiceEvent.AgentProcessingFinished), afterB)
        feed(afterB)
        val notice = next(session(SessionActivity.Working, origin = TurnOrigin.Background), chat(prompt, a, b))
        assertEquals(listOf(VoiceEvent.BackgroundTurnStarted, VoiceEvent.AgentProcessingStarted), notice)
        feed(notice)
        val c = assistant("a3", "La tarea en segundo plano terminó.")
        feed(next(session(), chat(prompt, a, b, c)))

        // Nothing cut A: B and C are queued behind it, in order.
        assertFalse(VoiceEvent.UserPromptSubmitted in afterB + notice)
        assertFalse(VoiceEffect.StopTts in rig.effects)
        assertEquals(listOf(b.text, c.text), rig.spokenTexts)
        assertEquals(VoiceState.Speaking, rig.state)

        // The TTS queue reads B and C after A (TtsQueueTest: FIFO), and tells the machine only when it is
        // idle (VoiceAudioAdapter): that one end gives the mic back, with nothing cut on the way.
        rig.send(VoiceEvent.TtsFinishedSpeaking)
        assertTrue(VoiceEffect.PlayReadyTone in rig.effects)
        assertFalse(VoiceEffect.StopTts in rig.effects)
    }

    @Test
    fun `only the user cuts a reply, by skipping it`() {
        val rig = VoiceFsmRig()
        rig.goToWaitingForAgent()
        rig.send(VoiceEvent.AgentResponseReceived("Una respuesta larga."))
        rig.send(VoiceEvent.TtsStartedSpeaking)
        rig.clearEffects()
        rig.send(VoiceEvent.UserSkippedTts)
        assertTrue(VoiceEffect.StopTts in rig.effects)
    }
}
