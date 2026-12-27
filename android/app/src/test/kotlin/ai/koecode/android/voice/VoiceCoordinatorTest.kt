// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.TestFixtures
import ai.koecode.android.text.AppStrings
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.QuestionRoute
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.VoiceOptions
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import ai.koecode.voice.adapter.FakeVoiceAudio
import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.ES
import ai.koecode.voice.adapter.VoiceAudioAdapter
import ai.koecode.voice.adapter.VoiceAudioFailure
import ai.koecode.voice.adapter.VoiceAudioSettings
import ai.koecode.voice.answer.SpokenAnswers
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.route.AudioInterruptionCause
import ai.koecode.voice.route.AudioRouteEvent
import ai.koecode.voice.route.AudioRouteState
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import ai.koecode.voice.tone.Tone
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Voice mode over the sessions: the real voice machines and adapter, fake audio services and a fake
 * agent. The test thread is the voice thread: it drains [voice] by hand, and the timers fire on it.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class VoiceCoordinatorTest {
    private val s1 = SessionRef("e1", "s1")
    private val s2 = SessionRef("e1", "s2")

    // --- The sessions --------------------------------------------------------------------------------

    private val sessions = linkedMapOf("s1" to TestFixtures.session("s1"), "s2" to TestFixtures.session("s2"))
    private val chats = mutableMapOf("s1" to SessionChat(loaded = true), "s2" to SessionChat(loaded = true))
    private var ts = 1_000L

    private fun world() = ClientState(listOf(TestFixtures.engine("e1", sessions = sessions.values.toList(), chats = chats.toMap())))

    private val client = MutableStateFlow(world())
    private val onScreen = MutableStateFlow<SessionRef?>(null)

    /** The host changes [ref]'s session; voice hears the new state. */
    private fun change(ref: SessionRef, block: (Session) -> Session) {
        sessions[ref.sessionId] = block(sessions.getValue(ref.sessionId))
        publish()
    }

    private fun reply(ref: SessionRef, text: String) {
        chats[ref.sessionId] = chats.getValue(ref.sessionId).upsertAll(listOf(ChatEntry.Assistant("a${++ts}", ref.sessionId, 1, ts, text)))
        publish()
    }

    private fun publish() {
        client.value = world()
        voice.drain()
    }

    private fun Session.working() = copy(activity = SessionActivity.Working, pendingPermission = null)

    private fun Session.idle() = copy(activity = SessionActivity.Idle, pendingPermission = null)

    private fun Session.asking(pending: PendingPermission) = copy(activity = SessionActivity.WaitingPermission, pendingPermission = pending)

    // --- Voice ---------------------------------------------------------------------------------------

    private val audio: FakeVoiceAudio = object : FakeVoiceAudio() {
        override fun describe() = "voice=${ui.state}"
    }
    private val clock = audio.clock
    private val timers = audio.timers
    private val voice = audio.voice
    private val routes = audio.routes
    private val recognizer = audio.recognizer
    private val engine = audio.engine
    private val ttsOutput = audio.ttsOutput
    private val toneOutput = audio.toneOutput
    private val agent = FakeAgent()

    /** No engine connected unless a test says so: voice starts at once, as before any handoff. */
    private val handoffLink = FakeHandoffLink(connected = false)
    private val voiceScope = CoroutineScope(voice.asCoroutineDispatcher())

    /** How many times the foreground service was asked to start. */
    private var serviceStarts = 0

    /** The behaviours switched in Settings › Conversation: the iPhone's defaults unless a test changes them. */
    private var behaviour = VoiceBehaviour()

    private val coordinator = VoiceCoordinator(
        client = client,
        agent = agent,
        services = audio.services,
        threads = audio.threads,
        clock = clock,
        timers = timers,
        settings = { SETTINGS },
        phrases = Phrases,
        engineText = { AppStrings.english.render(it) },
        scope = CoroutineScope(Dispatchers.Unconfined),
        handoffLink = handoffLink,
        service = { serviceStarts++ },
        behaviour = { behaviour },
    ).also {
        it.start(voiceScope, onScreen)
        voice.drain()
    }

    private val ui: VoiceUiState get() = coordinator.ui.value

    @After
    fun tearDown() {
        audio.close()
        voiceScope.cancel()
    }

    private fun until(what: String, condition: () -> Boolean) = audio.until(what, condition)

    /** Plays every sentence queued to its end, the ones queued meanwhile too. */
    private fun endSpeech() {
        while (ttsOutput.plays.any { !it.ended }) {
            ttsOutput.endAll()
            voice.drain()
        }
    }

    /** What was synthesized from sentence [from] on, as one text. */
    private fun spokenSince(from: Int) = engine.synthesized.drop(from).joinToString(" ")

    /** Ends every tone played so far. */
    private fun endTones() {
        toneOutput.endAll()
        voice.drain()
    }

    /** Voice on in [ref], services loaded, ready tone played: listening with the capture running. */
    private fun listenIn(ref: SessionRef) {
        onScreen.value = ref
        voice.drain()
        coordinator.activate(ref)
        voice.drain()
        assertEquals(VoiceState.Initializing, ui.state)
        endTones()
        until("capture") { coordinator.routeController.state.value == AudioRouteState.Capturing }
        assertEquals(VoiceState.ListeningReady, ui.state)
    }

    /** The user says [text]: speech then silence on the capture, and the recognizer's answer. */
    private fun say(text: String) {
        audio.passGate()
        audio.speak()
        voice.drain()
        recognizer.sessions.last().answer(text)
        voice.drain()
    }

    /** Dictates [text] in [ref]: the turn goes to the agent. */
    private fun dictate(ref: SessionRef, text: String) {
        listenIn(ref)
        say(text)
        assertEquals(VoiceState.WaitingForAgent, ui.state)
        endTones()
        change(ref) { it.working() }
    }

    // --- Tests ---------------------------------------------------------------------------------------

    @Test
    fun `a rejected session send and an abandoned offline prompt are announced together`() {
        listenIn(s1)
        say("hola")
        endTones()
        val sending = ChatEntry.User("u1", "s1", 1, ++ts, "hola", true, ChatEntry.Delivery.Sending, null)
        chats["s1"] = chats.getValue("s1").upsertAll(listOf(sending))
        publish()
        timers.advanceBy(VoiceAudioAdapter.HELD_FLUSH_QUIET_MS)
        voice.drain()
        assertTrue(engine.synthesized.isEmpty())
        val refused = sending.copy(delivery = ChatEntry.Delivery.Failed, failureCode = "session_input_in_use")
        // A fast failure can also arrive without a separate sending snapshot.
        val expired = sending.copy(id = "u2", ts = ++ts, delivery = ChatEntry.Delivery.Failed)
        chats["s1"] = chats.getValue("s1").upsertAll(listOf(refused, expired))
        publish()
        endTones()
        timers.advanceBy(VoiceAudioAdapter.HELD_FLUSH_QUIET_MS)
        voice.drain()
        assertEquals(listOf("No se ha enviado."), engine.synthesized)
        endSpeech()
        endTones()
        assertEquals(VoiceState.ListeningReady, ui.state)
        assertEquals("hola", (chats.getValue("s1")["u1"] as ChatEntry.User).text)
    }

    @Test
    fun `the phrase goes to the session on screen with the voice's language, and its chat is kept live`() {
        dictate(s1, "lee el README")
        assertEquals(listOf(Sent(s1, "lee el README", VoiceOptions("es-ES"))), agent.sent)
        assertEquals(s1, ui.session)
        assertEquals(setOf(s1), agent.kept.last())

        coordinator.deactivate()
        voice.drain()
        assertEquals(VoiceState.Inactive, ui.state)
        assertEquals(emptySet<SessionRef>(), agent.kept.last())
    }

    @Test
    fun `with the screen locked mid-turn the turn goes on, and its chat stays live`() {
        dictate(s1, "ejecuta los tests")
        // The screen locks: no chat is on screen any more (VisibleSession hides it).
        onScreen.value = null
        voice.drain()
        assertEquals(s1, ui.session)
        assertTrue(ui.running)
        assertEquals(setOf(s1), agent.kept.last())

        // The agent answers and ends its turn meanwhile: the reply is read, and voice listens again.
        reply(s1, "Todos los tests pasan.")
        change(s1) { it.idle() }
        assertEquals(listOf("Todos los tests pasan."), engine.synthesized)
        endSpeech()
        endTones()
        assertEquals(VoiceState.ListeningReady, ui.state)
        assertEquals(setOf(s1), agent.kept.last())

        // Back on the chat: the same session, nothing read twice.
        onScreen.value = s1
        voice.drain()
        timers.advanceBy(1_000)
        voice.drain()
        assertEquals(listOf("Todos los tests pasan."), engine.synthesized)
    }

    @Test
    fun `only the session voice follows runs effects, and voice is carried to the session shown`() {
        listenIn(s1)
        val s1Recognizer = recognizer.prepared.size

        // The user moves to s2: s1 is suspended and voice starts in s2.
        onScreen.value = s2
        voice.drain()
        assertEquals(s2, ui.session)
        assertEquals(VoiceState.Initializing, ui.state)
        assertTrue(recognizer.prepared.size > s1Recognizer)
        endTones()
        assertEquals(VoiceState.ListeningReady, ui.state)
        assertEquals(setOf(s2), agent.kept.last())

        // Replies in both: only s2's is read (after the 2 s of quiet listening); s1's machine holds its own.
        reply(s1, "Respuesta de la primera sesión.")
        reply(s2, "Respuesta de la segunda sesión.")
        timers.advanceBy(VoiceAudioAdapter.HELD_FLUSH_QUIET_MS)
        voice.drain()
        assertEquals(listOf("Respuesta de la segunda sesión."), engine.synthesized)
        ttsOutput.endAll()
        voice.drain()
        endTones()

        // Back to s1: resumed (not started again), and the reply it got meanwhile is read once, on return.
        onScreen.value = s1
        voice.drain()
        assertEquals(s1, ui.session)
        endTones()
        assertEquals(VoiceState.ListeningReady, ui.state)
        timers.advanceBy(500)
        voice.drain()
        assertEquals("Respuesta de la primera sesión.", engine.synthesized.last())
        endSpeech()
        endTones()

        // Leaving and coming back again reads nothing: it was heard.
        val spoken = engine.synthesized.size
        onScreen.value = s2
        voice.drain()
        onScreen.value = s1
        voice.drain()
        endTones()
        timers.advanceBy(VoiceAudioAdapter.HELD_FLUSH_QUIET_MS)
        voice.drain()
        assertEquals(spoken, engine.synthesized.size)
    }

    @Test
    fun `with reading on return switched off, coming back to a session reads nothing`() {
        behaviour = VoiceBehaviour(readOnEnter = false)
        listenIn(s1)
        onScreen.value = s2
        voice.drain()
        endTones()
        reply(s1, "Respuesta de la primera sesión.")
        val spoken = engine.synthesized.size

        onScreen.value = s1
        voice.drain()
        endTones()
        timers.advanceBy(500)
        voice.drain()
        assertEquals(spoken, engine.synthesized.size)
    }

    /** The engine's `voice.end` for [ref]: what the device answers, once the voice thread ran it. */
    private fun endByAgent(ref: SessionRef): Boolean {
        val ended = CoroutineScope(Dispatchers.Unconfined).async { coordinator.endByAgent(ref) }
        voice.drain()
        return ended.getCompleted()
    }

    @Test
    fun `the agent of the session voice follows turns it off after the closing tone`() {
        listenIn(s1)
        assertTrue(endByAgent(s1))
        assertEquals(1, toneOutput.kinds.count { it == Tone.ListeningClosed.kind })
        // Still on while the tone sounds.
        assertTrue(ui.running)
        endTones()
        assertEquals(VoiceState.Inactive, ui.state)
        assertFalse(ui.running)

        // Off now: nothing to close, and no tone.
        assertFalse(endByAgent(s1))
        assertEquals(1, toneOutput.kinds.count { it == Tone.ListeningClosed.kind })
    }

    @Test
    fun `the agent of another session than the one voice follows closes nothing`() {
        listenIn(s1)
        assertFalse(endByAgent(s2))
        assertEquals(0, toneOutput.kinds.count { it == Tone.ListeningClosed.kind })
        assertEquals(VoiceState.ListeningReady, ui.state)

        // Voice carried to the second session: the first one's agent no longer closes it.
        onScreen.value = s2
        voice.drain()
        endTones()
        assertFalse(endByAgent(s1))
        assertTrue(ui.running)
        assertTrue(endByAgent(s2))
    }

    @Test
    fun `with the speaker muted the agent turns voice off at once, without the tone`() {
        listenIn(s1)
        coordinator.toggleSpeakerMute()
        voice.drain()
        assertTrue(endByAgent(s1))
        assertEquals(0, toneOutput.kinds.count { it == Tone.ListeningClosed.kind })
        assertEquals(VoiceState.Inactive, ui.state)
    }

    @Test
    fun `another session ending its turn sounds a tone while voice is on, unless switched off`() {
        listenIn(s1)
        change(s2) { it.working() }
        change(s2) { it.idle() }
        assertEquals(1, toneOutput.kinds.count { it == Tone.SessionDone.kind })
        endTones()

        // The session voice follows ending its turn is no other session.
        change(s1) { it.working() }
        change(s1) { it.idle() }
        assertEquals(1, toneOutput.kinds.count { it == Tone.SessionDone.kind })

        behaviour = VoiceBehaviour(sessionDoneTone = false)
        change(s2) { it.working() }
        change(s2) { it.idle() }
        assertEquals(1, toneOutput.kinds.count { it == Tone.SessionDone.kind })
    }

    @Test
    fun `with the handoff switched off voice starts at once and another device does not stop it`() {
        behaviour = VoiceBehaviour(handoff = false)
        handoffLink.connected = true
        listenIn(s1)
        assertEquals(emptyList<Any>(), handoffLink.sent)
        handoffLink.receive(FakeHandoffLink.REQUEST)
        voice.drain()
        assertEquals(VoiceState.ListeningReady, ui.state)
        assertTrue(ui.running)
    }

    @Test
    fun `replies held while the user has the floor are read after 2 s of quiet listening`() {
        listenIn(s1)
        reply(s1, "Te lo guardo.")
        timers.advanceBy(VoiceAudioAdapter.HELD_FLUSH_QUIET_MS - 1)
        voice.drain()
        assertTrue(engine.synthesized.isEmpty())
        timers.advanceBy(1)
        voice.drain()
        assertEquals(listOf("Te lo guardo."), engine.synthesized)
    }

    @Test
    fun `the answer to a permission that another device answered meanwhile goes nowhere, and voice follows the agent`() {
        askPermission()
        speak()
        change(s1) { it.working() }
        recognizer.sessions.last().answer("sí")
        voice.drain()
        assertEquals(listOf("borra build"), agent.sent.map { it.text })
        assertTrue(agent.calls.isEmpty())
        assertTrue(agent.drafts.isEmpty())
        assertEquals(VoiceState.WaitingForAgent, ui.state)
        // The next thing said is the user's message.
        reply(s1, "Hecho.")
        change(s1) { it.idle() }
        endSpeech()
        endTones()
        say("y los tests")
        assertEquals("y los tests", agent.sent.last().text)
    }

    @Test
    fun `the answer to a permission answered elsewhere goes nowhere with the agent done too`() {
        askPermission()
        speak()
        change(s1) { it.idle() }
        recognizer.sessions.last().answer("sí")
        voice.drain()
        assertEquals(listOf("borra build"), agent.sent.map { it.text })
        assertTrue(agent.drafts.isEmpty())
        assertEquals(VoiceState.ListeningReady, ui.state)
    }

    @Test
    fun `the answer half said on leaving a session goes nowhere when another device answered its permission`() {
        askPermission()
        speak()
        onScreen.value = s2
        voice.drain()
        change(s1) { it.working() }
        recognizer.sessions.last().answer("sí")
        voice.drain()
        assertEquals(listOf("borra build"), agent.sent.map { it.text })
        assertTrue(agent.calls.isEmpty())
        assertTrue(agent.drafts.isEmpty())
    }

    @Test
    fun `muting the mic mid-dictation reads the permission it held back`() {
        listenIn(s1)
        speak()
        change(s1) { it.asking(BASH) }
        coordinator.toggleMicMute()
        voice.drain()
        assertEquals(VoiceState.Transcribing, ui.state)
        recognizer.sessions.last().answer("old")
        voice.drain()
        assertEquals(listOf("s1: old"), agent.drafts)
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        hearPrompt()
        coordinator.toggleMicMute()
        voice.drain()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
        assertTrue(agent.sent.isEmpty())
    }

    /** A call takes the audio. */
    private fun callBegins() {
        coordinator.routeController.send(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call))
        voice.drain()
    }

    /** The call ends, and the capture starts again. */
    private fun callEnds() {
        coordinator.routeController.send(AudioRouteEvent.InterruptionEnded(shouldResume = true, appActive = true))
        until("teardown") { timers.pendingKeys.any { it.startsWith("audioRoute.") } }
        timers.advanceBy(500)
        until("capture") { coordinator.routeController.state.value == AudioRouteState.Capturing }
        voice.drain()
    }

    @Test
    fun `a permission that arrives mid-dictation is not read during a call but after it, and a «yes» from before answers nothing`() {
        listenIn(s1)
        speak()
        change(s1) { it.asking(BASH) }
        callBegins()
        recognizer.sessions.last().answer("sí")
        voice.drain()
        endTones()
        assertTrue(engine.synthesized.isEmpty())

        callEnds()
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        assertTrue(agent.calls.isEmpty())
        assertTrue(agent.sent.isEmpty())
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `a prompt a call cut halfway is read again after it`() {
        listenIn(s1)
        change(s1) { it.asking(BASH) }
        ttsOutput.start(0)
        voice.drain()
        callBegins()
        endTones()
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        callEnds()
        assertEquals(listOf("¿Permites Bash?", "¿Permites Bash?"), engine.synthesized)
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `a prompt that did not sound whole is not answered by what is said next, which has it read again`() {
        listenIn(s1)
        change(s1) { it.asking(BASH) }
        ttsOutput.start(0)
        ttsOutput.end(0, completed = false)
        voice.drain()
        hearPrompt()
        say("sí")
        assertTrue(agent.calls.isEmpty())
        assertEquals(listOf("¿Permites Bash?", "¿Permites Bash?"), engine.synthesized)
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `a call is of every session, so one shown during it reads its permission after it, and so does the one left`() {
        listenIn(s1)
        change(s1) { it.asking(BASH) }
        ttsOutput.start(0)
        callBegins()
        change(s2) { it.asking(TestFixtures.permission(tool = "Write", toolUseId = "toolu_2", allowAlways = true)) }
        onScreen.value = s2
        voice.drain()
        endTones()
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        callEnds()
        endTones()
        assertEquals(listOf("¿Permites Bash?", "¿Permites Write?"), engine.synthesized)
        hearPrompt()
        onScreen.value = s1
        voice.drain()
        assertEquals("¿Permites Bash?", engine.synthesized.last())
        assertEquals(3, engine.synthesized.size)
    }

    @Test
    fun `a permission is read and answered by voice`() {
        askPermission()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `«always» answers allow-always when the prompt offers it`() {
        askPermission()
        say("siempre")
        assertEquals(listOf("permission:s1:r-toolu_1:AllowAlways"), agent.calls)
    }

    /** The chat sent the answer of [ref]'s card for [requestId], and tells voice. */
    private fun tap(ref: SessionRef, granted: Boolean, requestId: String = "r-toolu_1", taken: Deferred<Boolean> = CompletableDeferred(true)) {
        coordinator.permissionTapped(ref, requestId, granted, taken)
        voice.drain()
    }

    /** Another device answered Bash and the agent asks for something else: the engine's new state, not heard yet. */
    private fun askNext() {
        sessions["s1"] = sessions.getValue("s1").asking(TestFixtures.permission(tool = "Write", toolUseId = "toolu_2", allowAlways = true))
        client.value = world()
    }

    /** The user speaks and falls silent: the recognizer has the phrase and has not answered yet. */
    private fun speak() {
        audio.passGate()
        audio.speak()
        voice.drain()
    }

    @Test
    fun `a permission card tapped while voice listens for the answer moves it on, and voice sends nothing`() {
        askPermission()
        tap(s1, granted = true)
        assertTrue(agent.calls.isEmpty())
        assertEquals(VoiceState.WaitingForAgent, ui.state)
    }

    @Test
    fun `a permission denied on its card gives the user the floor, also if tapped twice`() {
        askPermission()
        tap(s1, granted = false)
        assertEquals(VoiceState.ListeningReady, ui.state)
        // The card still shows until the engine clears it.
        tap(s1, granted = true)
        assertEquals(VoiceState.ListeningReady, ui.state)
        assertTrue(agent.calls.isEmpty())
    }

    @Test
    fun `a card tapped while the user says the answer leaves one answer, the card's`() {
        askPermission()
        speak()
        tap(s1, granted = false)
        recognizer.sessions.last().answer("sí")
        voice.drain()
        assertTrue(agent.calls.isEmpty())
    }

    @Test
    fun `a card tapped as another prompt replaces it leaves voice asking the new one`() {
        askPermission()
        askNext()
        tap(s1, granted = true)
        assertTrue(agent.calls.isEmpty())
        assertEquals(VoiceState.Speaking, ui.state)
        assertEquals("¿Permites Write?", engine.synthesized.last())
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_2:Allow"), agent.calls)
    }

    @Test
    fun `an answer never goes to the prompt that replaced the one heard`() {
        askPermission()
        speak()
        // Its words arrive, and the new prompt right behind them.
        recognizer.sessions.last().answer("sí")
        askNext()
        voice.drain()
        assertTrue(agent.calls.none { "r-toolu_2" in it })
        assertEquals("¿Permites Write?", engine.synthesized.last())
    }

    @Test
    fun `an answer under way when the prompt changes is dropped and the new prompt read`() {
        askPermission()
        speak()
        askNext()
        voice.drain()
        recognizer.sessions.last().answer("sí")
        voice.drain()
        assertTrue(agent.calls.isEmpty())
        // It was no dictation either.
        assertTrue(agent.drafts.isEmpty())
        assertEquals("¿Permites Write?", engine.synthesized.last())
        hearPrompt()
        say("no")
        assertEquals(listOf("permission:s1:r-toolu_2:Deny"), agent.calls)
    }

    @Test
    fun `the same prompt asked again once it was gone is answered anew`() {
        askPermission()
        say("sí")
        // The host clears it and, starting over, asks the very same prompt (same request_id) again.
        change(s1) { it.working() }
        change(s1) { it.asking(TestFixtures.permission(tool = "Bash", toolUseId = "toolu_1", allowAlways = true)) }
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow", "permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `a permission card tapped while the prompt is read cuts it`() {
        dictate(s1, "borra build")
        change(s1) { it.asking(TestFixtures.permission(tool = "Bash", toolUseId = "toolu_1", allowAlways = true)) }
        ttsOutput.start(0)
        voice.drain()
        assertEquals(VoiceState.Speaking, ui.state)
        tap(s1, granted = false)
        assertTrue(agent.calls.isEmpty())
        assertEquals(VoiceState.ListeningReady, ui.state)
        assertTrue(ttsOutput.stops > 0)
    }

    @Test
    fun `a card voice does not hold leaves voice as it was`() {
        // Voice listens in s1; s2's card is tapped (another page).
        listenIn(s1)
        change(s2) { it.asking(TestFixtures.permission(tool = "Bash", toolUseId = "toolu_2", allowAlways = false)) }
        tap(s2, granted = true, requestId = "r-toolu_2")
        assertTrue(agent.calls.isEmpty())
        assertEquals(VoiceState.ListeningReady, ui.state)
    }

    @Test
    fun `a question's options tapped read the next part, and the last one moves voice on`() {
        dictate(s1, "configura la base de datos")
        val question = TestFixtures.question(
            toolUseId = "toolu_q",
            items = listOf(
                QuestionItem("¿Qué base de datos?", options = listOf(QuestionOption("Postgres"), QuestionOption("SQLite"))),
                QuestionItem("¿Con migraciones?", options = listOf(QuestionOption("Sí"), QuestionOption("No"))),
            ),
        )
        change(s1) { it.asking(question) }
        hearPrompt()

        // The chat sent the first part's answer; voice reads the second part.
        val read = engine.synthesized.size
        coordinator.questionTapped(s1, "r-toolu_q", 0, CompletableDeferred(true))
        voice.drain()
        hearPrompt()
        assertEquals("¿Con migraciones? 1. Sí. 2. No.", spokenSince(read))

        // The last part: the question is done and voice waits for the agent, sending nothing itself.
        change(s1) { it.asking(question.copy(question = question.question!!.copy(currentIndex = 1, answers = listOf(1)))) }
        coordinator.questionTapped(s1, "r-toolu_q", 1, CompletableDeferred(true))
        voice.drain()
        assertEquals(VoiceState.WaitingForAgent, ui.state)
        assertTrue(agent.calls.isEmpty())
    }

    @Test
    fun `an unclear answer during a call repeats the permission once after recovery`() {
        askPermission()
        speak()
        callBegins()
        recognizer.sessions.last().answer("a lo mejor")
        voice.drain()
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        callEnds()
        hearPrompt()
        assertEquals(listOf("¿Permites Bash?", "¿Permites Bash?"), engine.synthesized)
    }

    @Test
    fun `a muted repeat listens immediately for another answer`() {
        askPermission()
        coordinator.toggleSpeakerMute()
        voice.drain()
        say("a lo mejor")
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `a repeat that fails before playback listens immediately for another answer`() {
        askPermission()
        engine.failOn = "No te he entendido."
        say("a lo mejor")
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `an answer not understood asks again and sends nothing`() {
        askPermission()
        say("a lo mejor")
        assertTrue(agent.calls.isEmpty())
        assertEquals(listOf("¿Permites Bash?", "No te he entendido."), engine.synthesized)
    }

    @Test
    fun `a prompt answered elsewhere is not answered again`() {
        askPermission()
        // Allowed on the Mac: the session works again before the user speaks.
        change(s1) { it.working() }
        assertEquals(VoiceState.WaitingForAgent, ui.state)
        tap(s1, granted = true)
        assertTrue(agent.calls.isEmpty())
    }

    @Test
    fun `a question of two parts is answered by number, reading the next part itself`() {
        dictate(s1, "configura la base de datos")
        val question = TestFixtures.question(
            toolUseId = "toolu_q",
            items = listOf(
                QuestionItem("¿Qué base de datos?", options = listOf(QuestionOption("Postgres"), QuestionOption("SQLite"))),
                QuestionItem("¿Con migraciones?", options = listOf(QuestionOption("Sí"), QuestionOption("No"))),
            ),
        )
        change(s1) { it.asking(question) }
        hearPrompt()
        assertEquals("¿Qué base de datos? 1. Postgres. 2. SQLite.", spokenSince(0))

        val read = engine.synthesized.size
        say("la dos")
        assertEquals(listOf("question:s1:r-toolu_q:0:1"), agent.calls)
        hearPrompt()
        assertEquals("¿Con migraciones? 1. Sí. 2. No.", spokenSince(read))

        // The host moves to the second part; the user picks the first option: the question is answered.
        change(s1) { it.asking(question.copy(question = question.question!!.copy(currentIndex = 1, answers = listOf(1)))) }
        say("uno")
        assertEquals(listOf("question:s1:r-toolu_q:0:1", "question:s1:r-toolu_q:1:0"), agent.calls)
        assertEquals(VoiceState.WaitingForAgent, ui.state)
    }

    @Test
    fun `while A is read, reply B and the turn's end queue behind it and A is never cut`() {
        dictate(s1, "¿qué hay en el README?")
        reply(s1, "El README explica cómo compilar.")
        assertEquals(listOf("El README explica cómo compilar."), engine.synthesized)
        ttsOutput.start(0)
        voice.drain()
        assertEquals(VoiceState.Speaking, ui.state)

        // B arrives while A sounds, and the turn ends.
        chats["s1"] = chats.getValue("s1").upsertAll(listOf(ChatEntry.Assistant("b", "s1", 1, ++ts, "También tiene tests.")))
        change(s1) { it.idle() }
        assertEquals(VoiceState.Speaking, ui.state)
        assertEquals(0, ttsOutput.stops)
        assertEquals(0, engine.cancels)

        // A ends whole; B is read after it; only then the mic comes back.
        ttsOutput.end(0)
        voice.drain()
        assertEquals(VoiceState.Speaking, ui.state)
        ttsOutput.endAll()
        voice.drain()
        assertEquals(listOf("El README explica cómo compilar.", "También tiene tests."), engine.synthesized)
        assertEquals(0, ttsOutput.stops)
        assertTrue(ttsOutput.plays.all { it.ended })
        endTones()
        assertEquals(VoiceState.ListeningReady, ui.state)
    }

    @Test
    fun `cancel stops the agent of the session voice follows`() {
        dictate(s1, "haz algo largo")
        coordinator.cancel()
        voice.drain()
        assertEquals(listOf("cancel:s1"), agent.calls)
    }

    @Test
    fun `muting discards speech in progress`() {
        listenIn(s1)
        audio.passGate()
        audio.speak(silenceFrames = 0)
        voice.drain()
        assertEquals(VoiceState.Capturing, ui.state)
        coordinator.toggleMicMute()
        coordinator.toggleMicMute()
        voice.drain()
        assertEquals(VoiceState.ListeningReady, ui.state)
        say("new")
        assertEquals(VoiceState.WaitingForAgent, ui.state)
        assertEquals(listOf(Sent(s1, "new", VoiceOptions("es-ES"))), agent.sent)
    }

    @Test
    fun `muting keeps a pending transcription as a draft`() {
        listenIn(s1)
        audio.passGate()
        audio.speak()
        voice.drain()
        assertEquals(VoiceState.Transcribing, ui.state)
        coordinator.toggleMicMute()
        coordinator.toggleMicMute()
        voice.drain()
        recognizer.sessions.last().answer("old")
        voice.drain()
        assertEquals(listOf("s1: old"), agent.drafts)
        endTones()
        voice.drain()
        assertEquals(VoiceState.ListeningReady, ui.state)
        say("new")
        assertEquals(VoiceState.WaitingForAgent, ui.state)
        assertEquals(listOf(Sent(s1, "new", VoiceOptions("es-ES"))), agent.sent)
    }

    @Test
    fun `mutes are global and reach the state`() {
        listenIn(s1)
        coordinator.toggleMicMute()
        coordinator.toggleSpeakerMute()
        voice.drain()
        assertTrue(ui.micMuted)
        assertTrue(ui.speakerMuted)
        onScreen.value = s2
        voice.drain()
        assertTrue(ui.micMuted)
    }

    @Test
    fun `a session that closes takes voice with it`() {
        listenIn(s1)
        change(s1) { it.copy(status = SessionStatus.Stopped) }
        assertEquals(VoiceState.Inactive, ui.state)
        assertNull(ui.session)
        assertEquals(emptySet<SessionRef>(), agent.kept.last())
        assertFalse(coordinator.routeController.state.value == AudioRouteState.Capturing)
    }

    // --- The session being read closes, or the user comes back to one with a new reply ----------------

    /** Voice on in s1 and carried to s2, whose reply sounds with another queued. */
    private fun readInS2() {
        listenIn(s1)
        onScreen.value = s2
        voice.drain()
        endTones()
        say("hola")
        endTones()
        change(s2) { it.working() }
        reply(s2, "Primera de la segunda.")
        reply(s2, "Otra de la segunda.")
        ttsOutput.start(ttsOutput.plays.indexOfFirst { !it.ended })
        voice.drain()
        assertEquals(VoiceState.Speaking, ui.state)
    }

    private fun sounding() = ttsOutput.plays.count { !it.ended }

    @Test
    fun `closing the only session with voice while its reply is read cuts the reading and ends voice`() {
        dictate(s1, "hola")
        reply(s1, "Respuesta.")
        ttsOutput.start(0)
        voice.drain()
        assertEquals(VoiceState.Speaking, ui.state)
        change(s1) { it.copy(status = SessionStatus.Stopped) }
        assertEquals(0, sounding())
        assertEquals(VoiceState.Inactive, ui.state)
        assertFalse(ui.running)
    }

    @Test
    fun `closing the session being read cuts the reading and what waited behind it`() {
        readInS2()
        change(s2) { it.copy(status = SessionStatus.Stopped) }
        val spoken = engine.synthesized.size
        assertEquals(0, sounding())
        endSpeech()
        timers.advanceBy(3_000)
        voice.drain()
        assertEquals(spoken, engine.synthesized.size)
    }

    @Test
    fun `after the session being read closes voice is off, or listens in the session gone to`() {
        readInS2()
        change(s2) { it.copy(status = SessionStatus.Stopped) }
        onScreen.value = s1
        voice.drain()
        endTones()
        timers.advanceBy(3_000)
        voice.drain()
        endTones()
        // Off, or listening for real: the capture starts on its own thread.
        if (ui.state == VoiceState.Inactive) assertFalse(ui.running)
        else {
            assertEquals(VoiceState.ListeningReady, ui.state)
            until("the capture") { coordinator.routeController.state.value == AudioRouteState.Capturing }
        }
    }

    @Test
    fun `the same going to the other session before the engine says the close`() {
        readInS2()
        onScreen.value = s1
        voice.drain()
        endTones()
        change(s2) { it.copy(status = SessionStatus.Stopped) }
        assertEquals(0, sounding())
        assertEquals(VoiceState.ListeningReady, ui.state)
        assertTrue(coordinator.routeController.state.value == AudioRouteState.Capturing)
    }

    private fun timesSpoken(text: String) = engine.synthesized.count { it == text }

    private fun hearEverything() {
        repeat(3) {
            endSpeech()
            endTones()
            timers.advanceBy(3_000)
            voice.drain()
        }
        endSpeech()
    }

    @Test
    fun `the reply that waited while another session was read is read once`() {
        readInS2()
        reply(s1, "La que esperaba.")
        onScreen.value = s1
        voice.drain()
        endTones()
        hearEverything()
        assertEquals(1, timesSpoken("La que esperaba."))
    }

    @Test
    fun `a reply that comes just after coming back is read once`() {
        readInS2()
        reply(s1, "Antes de volver.")
        onScreen.value = s1
        voice.drain()
        endTones()
        timers.advanceBy(200)
        voice.drain()
        reply(s1, "Nada más volver.")
        hearEverything()
        assertEquals(1, timesSpoken("Nada más volver."))
    }

    @Test
    fun `a reply that comes just after coming back to a turn in course is read once`() {
        readInS2()
        change(s1) { it.working() }
        reply(s1, "Antes de volver.")
        onScreen.value = s1
        voice.drain()
        timers.advanceBy(200)
        voice.drain()
        reply(s1, "Nada más volver.")
        timers.advanceBy(300)
        voice.drain()
        change(s1) { it.idle() }
        hearEverything()
        assertEquals(1, timesSpoken("Nada más volver."))
    }

    @Test
    fun `two replies with different ids and the same text are both read`() {
        readInS2()
        reply(s1, "Vale.")
        onScreen.value = s1
        voice.drain()
        endTones()
        timers.advanceBy(600)
        voice.drain()
        hearEverything()
        assertEquals(1, timesSpoken("Vale."))
        reply(s1, "Vale.")
        hearEverything()
        assertEquals(2, timesSpoken("Vale."))
    }

    @Test
    fun `voice starts once the other device lets go of it, and tells the others it is on`() {
        handoffLink.connected = true
        onScreen.value = s1
        voice.drain()
        coordinator.activate(s1)
        voice.drain()
        assertEquals(listOf(FakeHandoffLink.REQUEST), handoffLink.sent)
        assertEquals(VoiceState.Inactive, ui.state)
        assertTrue(ui.claiming)
        assertTrue(ui.isInitializing)

        handoffLink.receive(FakeHandoffLink.RESPONSE)
        voice.drain()
        assertEquals(VoiceState.Initializing, ui.state)
        assertFalse(ui.claiming)
        assertEquals(listOf(FakeHandoffLink.REQUEST, FakeHandoffLink.ACTIVE), handoffLink.sent)
    }

    @Test
    fun `with nobody answering, voice starts after 1,5 s, and turned off before, it never does`() {
        handoffLink.connected = true
        onScreen.value = s1
        voice.drain()
        coordinator.activate(s1)
        voice.drain()
        timers.advanceBy(VoiceHandoff.WAIT_MS)
        voice.drain()
        assertEquals(VoiceState.Initializing, ui.state)

        coordinator.deactivate()
        voice.drain()
        assertEquals(VoiceState.Inactive, ui.state)
        coordinator.activate(s1)
        coordinator.deactivate()
        voice.drain()
        timers.advanceBy(VoiceHandoff.WAIT_MS)
        voice.drain()
        assertEquals(VoiceState.Inactive, ui.state)
        assertFalse(ui.claiming)
    }

    @Test
    fun `another device that takes voice stops it here, in every session, and is answered`() {
        listenIn(s1)
        onScreen.value = s2
        voice.drain()
        endTones()
        handoffLink.connected = true

        handoffLink.receive(FakeHandoffLink.REQUEST)
        voice.drain()
        assertEquals(VoiceState.Inactive, ui.state)
        assertEquals(listOf(FakeHandoffLink.RESPONSE), handoffLink.sent)
        assertEquals(emptySet<SessionRef>(), agent.kept.last())
        // s1, suspended when voice moved on, is off too: back there, voice stays off.
        onScreen.value = s1
        voice.drain()
        assertEquals(VoiceState.Inactive, ui.state)
    }

    @Test
    fun `another device's safety net turns voice off`() {
        listenIn(s1)
        handoffLink.receive(FakeHandoffLink.ACTIVE)
        voice.drain()
        assertEquals(VoiceState.Inactive, ui.state)
        assertFalse(coordinator.routeController.state.value == AudioRouteState.Capturing)
    }

    @Test
    fun `the service starts once when voice goes on, runs while it is carried, and is let go at the end`() {
        assertFalse(ui.running)
        listenIn(s1)
        assertTrue(ui.running)
        assertEquals(1, serviceStarts)

        onScreen.value = s2
        voice.drain()
        endTones()
        assertTrue(ui.running)
        assertEquals(1, serviceStarts)

        coordinator.deactivate()
        voice.drain()
        assertFalse(ui.running)
        assertEquals(1, serviceStarts)
    }

    @Test
    fun `the service starts as voice is asked for, and a claim given up lets it go`() {
        handoffLink.connected = true
        onScreen.value = s1
        voice.drain()
        coordinator.activate(s1)
        voice.drain()
        assertTrue(ui.claiming)
        assertTrue(ui.running)
        assertEquals(1, serviceStarts)

        coordinator.deactivate()
        voice.drain()
        assertFalse(ui.running)
    }

    @Test
    fun `a claim that goes on keeps the service it started`() {
        handoffLink.connected = true
        onScreen.value = s1
        voice.drain()
        val letGo: List<() -> Unit> = listOf({ handoffLink.receive(FakeHandoffLink.RESPONSE) }, { timers.advanceBy(VoiceHandoff.WAIT_MS) })
        letGo.forEachIndexed { index, go ->
            coordinator.activate(s1)
            voice.drain()
            go()
            voice.drain()
            assertEquals(VoiceState.Initializing, ui.state)
            assertEquals(index + 1, serviceStarts)
            coordinator.deactivate()
            voice.drain()
        }
    }

    @Test
    fun `another device that takes voice lets the service go`() {
        listenIn(s1)
        handoffLink.receive(FakeHandoffLink.ACTIVE)
        voice.drain()
        assertFalse(ui.running)
    }

    @Test
    fun `a dictation under way when a permission arrives stays in the field and the permission is asked`() {
        listenIn(s1)
        speak()
        change(s1) { it.asking(BASH) }
        recognizer.sessions.last().answer("sí, y borra build")
        voice.drain()
        // Neither an answer nor a prompt: an agent whose prompts are typed would take it for the dialog's answer.
        assertTrue(agent.calls.isEmpty())
        assertTrue(agent.sent.isEmpty())
        assertEquals(listOf("s1: sí, y borra build"), agent.drafts)
        assertEquals("¿Permites Bash?", engine.synthesized.last())
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `a dictation is not sent while Koe has the session's question, and voice listens again`() {
        listenIn(s1)
        speak()
        change(s1) { it.asking(twoParts.copy(route = QuestionRoute.Koe)) }
        val sentTones = toneOutput.kinds.count { it == Tone.Sent.kind }
        recognizer.sessions.last().answer("y luego los tests")
        voice.drain()
        assertTrue(agent.sent.isEmpty())
        assertTrue(agent.calls.isEmpty())
        assertEquals(listOf("s1: y luego los tests"), agent.drafts)
        assertTrue(engine.synthesized.isEmpty())
        assertEquals(sentTones, toneOutput.kinds.count { it == Tone.Sent.kind })
        assertEquals(VoiceState.ListeningReady, ui.state)
        // Still asked: the next one is kept too.
        endTones()
        say("y el lint")
        assertTrue(agent.sent.isEmpty())
        assertEquals(listOf("s1: y luego los tests", "s1: y el lint"), agent.drafts)
        // Koe answered it: what is dictated goes again.
        endTones()
        change(s1) { it.idle() }
        say("y sube la rama")
        assertEquals(listOf("y sube la rama"), agent.sent.map { it.text })
    }

    @Test
    fun `what was being said on leaving a session is kept there while Koe has its question`() {
        listenIn(s1)
        speak()
        change(s1) { it.asking(twoParts.copy(route = QuestionRoute.Koe)) }
        onScreen.value = s2
        voice.drain()
        recognizer.sessions.last().answer("y luego los tests")
        voice.drain()
        assertTrue(agent.sent.isEmpty())
        assertEquals(listOf("s1: y luego los tests"), agent.drafts)
    }

    @Test
    fun `a dictation is kept too while the answer to a permission is on its way`() {
        askPermission()
        say("no")
        endTones()
        say("y luego los tests")
        assertEquals(listOf("borra build"), agent.sent.map { it.text })
        assertEquals(listOf("s1: y luego los tests"), agent.drafts)
    }

    @Test
    fun `cancelling a dictation denies no permission the user has not heard`() {
        listenIn(s1)
        speak()
        change(s1) { it.asking(BASH) }
        coordinator.cancel()
        voice.drain()
        assertTrue(agent.calls.isEmpty())
        assertEquals("¿Permites Bash?", engine.synthesized.last())
        hearPrompt()
        say("no")
        assertEquals(listOf("permission:s1:r-toolu_1:Deny"), agent.calls)
        assertTrue(agent.drafts.isEmpty())
    }

    /** A question of two parts, the first one asked. */
    private val twoParts = TestFixtures.question(
        toolUseId = "toolu_q",
        items = listOf(
            QuestionItem("¿Qué base de datos?", options = listOf(QuestionOption("Postgres"), QuestionOption("SQLite"))),
            QuestionItem("¿Con migraciones?", options = listOf(QuestionOption("Sí"), QuestionOption("No"))),
        ),
    )

    /** [twoParts] once its first part was answered, wherever that was. */
    private val secondPart = twoParts.copy(question = twoParts.question!!.copy(currentIndex = 1, answers = listOf(0)))

    /** Voice read the first part of [twoParts] and listens for its answer. */
    private fun askTwoParts() {
        dictate(s1, "configura la base de datos")
        change(s1) { it.asking(twoParts) }
        hearPrompt()
    }

    private fun tapPart(index: Long, taken: Boolean = true) {
        coordinator.questionTapped(s1, "r-toolu_q", index, CompletableDeferred(taken))
        voice.drain()
    }

    @Test
    fun `entering a pending question tracks the part heard before another device answers`() {
        change(s2) { it.asking(twoParts) }
        listenIn(s1)
        onScreen.value = s2
        voice.drain()
        endTones()
        hearPrompt()
        val read = engine.synthesized.size
        speak()
        change(s2) { it.asking(secondPart) }
        recognizer.sessions.last().answer("uno")
        voice.drain()
        assertTrue(agent.calls.isEmpty())
        hearPrompt()
        assertEquals("¿Con migraciones? 1. Sí. 2. No.", spokenSince(read))
    }

    @Test
    fun `what the user is saying for a part never answers the next one`() {
        askTwoParts()
        val read = engine.synthesized.size
        speak()
        // Meanwhile the first part is tapped, and the engine moves on.
        tapPart(0)
        change(s1) { it.asking(secondPart) }
        recognizer.sessions.last().answer("uno")
        voice.drain()
        assertTrue(agent.calls.isEmpty())
        hearPrompt()
        assertEquals("¿Con migraciones? 1. Sí. 2. No.", spokenSince(read))
        say("la dos")
        assertEquals(listOf("question:s1:r-toolu_q:1:1"), agent.calls)
    }

    @Test
    fun `what the user is saying for a part just tapped does not answer it again`() {
        askTwoParts()
        val read = engine.synthesized.size
        speak()
        // The engine has not said yet that it moved on.
        tapPart(0)
        recognizer.sessions.last().answer("la dos")
        voice.drain()
        assertTrue(agent.calls.isEmpty())
        hearPrompt()
        assertEquals("¿Con migraciones? 1. Sí. 2. No.", spokenSince(read))
    }

    @Test
    fun `the last part tapped while the user says its answer leaves one answer, the card's`() {
        askTwoParts()
        change(s1) { it.asking(secondPart) }
        hearPrompt()
        speak()
        tapPart(1)
        recognizer.sessions.last().answer("uno")
        voice.drain()
        assertTrue(agent.calls.isEmpty())
        assertEquals(VoiceState.WaitingForAgent, ui.state)
    }

    @Test
    fun `an answer goes to the part read, also before the engine says it moved on`() {
        askTwoParts()
        say("la dos")
        hearPrompt()
        say("uno")
        assertEquals(listOf("question:s1:r-toolu_q:0:1", "question:s1:r-toolu_q:1:0"), agent.calls)
    }

    @Test
    fun `a part whose answer did not go is asked again`() {
        askTwoParts()
        val read = engine.synthesized.size
        agent.offline = true
        say("la dos")
        hearPrompt()
        assertTrue(spokenSince(read).endsWith("¿Qué base de datos? 1. Postgres. 2. SQLite."))
        agent.offline = false
        say("uno")
        assertEquals(listOf("question:s1:r-toolu_q:0:0"), agent.calls)
    }

    @Test
    fun `a tap on the card of another question does not answer the one voice asks`() {
        askTwoParts()
        val read = engine.synthesized.size
        coordinator.questionTapped(s1, "r-toolu_old", 0, CompletableDeferred(true))
        voice.drain()
        assertEquals(read, engine.synthesized.size)
        say("la dos")
        assertEquals(listOf("question:s1:r-toolu_q:0:1"), agent.calls)
    }

    @Test
    fun `a permission whose answer did not go is asked again, and the next answer goes`() {
        askPermission()
        agent.offline = true
        // Granted and denied: the machine waits for the agent, or listens.
        for (said in listOf("sí", "no")) {
            val read = engine.synthesized.size
            say(said)
            assertEquals(listOf("¿Permites Bash?"), engine.synthesized.drop(read))
            hearPrompt()
        }
        agent.offline = false
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `the last part of a question whose answer did not go is asked again`() {
        askTwoParts()
        change(s1) { it.asking(secondPart) }
        hearPrompt()
        val read = engine.synthesized.size
        agent.offline = true
        say("uno")
        hearPrompt()
        assertEquals("¿Con migraciones? 1. Sí. 2. No.", spokenSince(read))
        agent.offline = false
        say("uno")
        assertEquals(listOf("question:s1:r-toolu_q:1:0"), agent.calls)
    }

    @Test
    fun `an answer tapped that the engine did not take is asked again by voice`() {
        askPermission()
        val taken = CompletableDeferred<Boolean>()
        tap(s1, granted = true, taken = taken)
        assertEquals(VoiceState.WaitingForAgent, ui.state)
        taken.complete(false)
        voice.drain()
        assertEquals(listOf("¿Permites Bash?", "¿Permites Bash?"), engine.synthesized)
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `a part tapped that the engine did not take is asked again by voice`() {
        askTwoParts()
        val read = engine.synthesized.size
        tapPart(0, taken = false)
        hearPrompt()
        assertTrue(spokenSince(read).endsWith("¿Qué base de datos? 1. Postgres. 2. SQLite."))
        say("la dos")
        assertEquals(listOf("question:s1:r-toolu_q:0:1"), agent.calls)
    }

    @Test
    fun `an answer not taken because the prompt was answered elsewhere is not asked again`() {
        askPermission()
        val taken = CompletableDeferred<Boolean>()
        tap(s1, granted = true, taken = taken)
        change(s1) { it.working() }
        taken.complete(false)
        voice.drain()
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        assertEquals(VoiceState.WaitingForAgent, ui.state)
    }

    @Test
    fun `a part answered on another device has voice ask the next one`() {
        askTwoParts()
        val read = engine.synthesized.size
        change(s1) { it.asking(secondPart) }
        hearPrompt()
        assertEquals("¿Con migraciones? 1. Sí. 2. No.", spokenSince(read))
    }

    /** Voice on in s1, carried to s2, while s1 asks for a permission; then back to s1. */
    private fun returnToAPermission() {
        listenIn(s1)
        onScreen.value = s2
        voice.drain()
        endTones()
        change(s1) { it.asking(BASH) }
        assertTrue(engine.synthesized.isEmpty())
        onScreen.value = s1
        voice.drain()
    }

    @Test
    fun `back in a session that waits for a permission it is read, and the first answer counts`() {
        returnToAPermission()
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `with the speaker muted the first answer counts too in a session that waits for a permission`() {
        coordinator.toggleSpeakerMute()
        voice.drain()
        returnToAPermission()
        assertEquals(VoiceState.AwaitingPermission, ui.state)
        say("sí")
        assertEquals(listOf("permission:s1:r-toolu_1:Allow"), agent.calls)
    }

    @Test
    fun `voice turned on, or carried for the first time, reads the permission its session waits for`() {
        change(s2) { it.asking(BASH) }
        listenIn(s1)
        onScreen.value = s2
        voice.drain()
        endTones()
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        hearPrompt()
        say("sí")
        assertEquals(listOf("permission:s2:r-toolu_1:Allow"), agent.calls)
    }

    // --- Helpers -------------------------------------------------------------------------------------

    /** Voice waits for the answer to a Bash permission of s1, its prompt read. */
    private fun askPermission() {
        dictate(s1, "borra build")
        change(s1) { it.asking(TestFixtures.permission(tool = "Bash", toolUseId = "toolu_1", allowAlways = true)) }
        assertEquals(listOf("¿Permites Bash?"), engine.synthesized)
        hearPrompt()
    }

    /** The prompt read ends and its ready tone too: voice listens for the answer. */
    private fun hearPrompt() {
        endSpeech()
        endTones()
        assertEquals(VoiceState.AwaitingPermission, ui.state)
    }

    private data class Sent(val ref: SessionRef, val text: String, val voice: VoiceOptions)

    @Test
    fun blockedDictationGivesTheUserTheFloorAgain() {
        agent.blocked = true
        listenIn(s1)
        say("keep this")
        voice.drain()
        assertTrue(agent.sent.isEmpty())
        assertEquals(VoiceState.ListeningReady, ui.state)
    }

    private class FakeAgent : VoiceAgent {
        var blocked = false
        var offline = false
        val sent = mutableListOf<Sent>()
        val calls = mutableListOf<String>()

        /** What was left in each session's text field. */
        val drafts = mutableListOf<String>()
        val kept = mutableListOf<Set<SessionRef>>()

        override fun send(ref: SessionRef, text: String, voice: VoiceOptions): String? {
            if (blocked) return null
            sent += Sent(ref, text, voice)
            return "m${sent.size}"
        }

        override suspend fun keepDictation(ref: SessionRef, text: String) {
            drafts += "${ref.sessionId}: $text"
        }

        override suspend fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision): ActionResult<Unit> {
            if (offline) return ActionResult.NotConnected
            calls += "permission:${ref.sessionId}:$requestId:$decision"
            return ActionResult.Done(Unit)
        }

        override suspend fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Long): ActionResult<Unit> {
            if (offline) return ActionResult.NotConnected
            calls += "question:${ref.sessionId}:$requestId:$questionIndex:$optionIndex"
            return ActionResult.Done(Unit)
        }

        override suspend fun cancel(ref: SessionRef): ActionResult<Unit> {
            calls += "cancel:${ref.sessionId}"
            return ActionResult.Done(Unit)
        }

        override suspend fun keepWatched(refs: Set<SessionRef>) {
            kept += refs
        }
    }

    private object Phrases : SpokenPhrases {
        override fun permissionPrompt(tool: String, allowAlways: Boolean) = "¿Permites $tool?"
        override fun permissionNotUnderstood(allowAlways: Boolean) = "No te he entendido."
        override fun question(question: String, labels: List<String>) = SpokenAnswers.questionPrompt(question, labels)
        override fun compacting() = "Compactando la sesión."
        override fun describe(failure: VoiceAudioFailure) = failure.code
    }

    private companion object {
        val BASH = TestFixtures.permission(tool = "Bash", toolUseId = "toolu_1", allowAlways = true)
        val SETTINGS = VoiceAudioSettings(locale = ES, permissionPhrases = SpokenAnswers.vocabulary("es"))
    }
}
