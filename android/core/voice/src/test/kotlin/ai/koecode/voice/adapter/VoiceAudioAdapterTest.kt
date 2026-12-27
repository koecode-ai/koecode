// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.ES
import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.QUIET
import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.ZEROS
import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.audio.VadPreset
import ai.koecode.voice.fsm.VoiceController
import ai.koecode.voice.fsm.VoiceEffect
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import ai.koecode.voice.recognition.selectAndPrepare
import ai.koecode.voice.route.AudioFailureReason
import ai.koecode.voice.route.AudioInputSelection
import ai.koecode.voice.route.AudioRouteEffect
import ai.koecode.voice.route.AudioRouteEvent
import ai.koecode.voice.route.AudioRouteFailureMessage
import ai.koecode.voice.route.AudioRouteState
import ai.koecode.voice.route.BluetoothSettleOutcome
import ai.koecode.voice.tone.Tone
import ai.koecode.voice.tone.ToneSettings
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.runBlocking

class VoiceAudioAdapterTest {
    private var rig = AdapterRig()

    @AfterTest
    fun tearDown() = rig.close()

    private fun use(newRig: AdapterRig): AdapterRig {
        rig.close()
        rig = newRig
        return newRig
    }

    private val controller get() = rig.controller

    private fun execute(effect: VoiceEffect) = rig.adapter.execute(controller, effect)

    private fun executeRoute(effect: AudioRouteEffect) = rig.adapter.execute(rig.routeController, effect)

    /** A whole turn up to the agent: speech, transcription, sent. */
    private fun goToWaitingForAgent(text: String = "hola") {
        rig.goToListening()
        rig.passGate()
        rig.speak()
        rig.drain()
        rig.recognizer.sessions.last().answer(text)
        rig.drain()
        check(rig.state == VoiceState.WaitingForAgent) { "not waiting: ${rig.state}" }
        // The sent tone ends: only what comes next keeps the gate closed.
        rig.toneOutput.endAll()
    }

    // ============================================================
    // The whole turn
    // ============================================================

    @Test
    fun `a whole turn - ready tone, speech, transcription, sent to the agent`() {
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        assertEquals(VoiceState.Initializing, rig.state)
        rig.drain()
        // Services loaded: the recognizer chosen by default is prepared in the shared language.
        assertEquals(listOf(ES), rig.recognizer.prepared)
        assertEquals(RecognizerChoice.System, rig.adapter.recognizer?.kind)
        assertEquals(listOf("tone.ready"), rig.toneOutput.kinds)

        // The ready tone ends on the output's thread: the event is posted, not sent from there.
        rig.toneOutput.end(0)
        assertEquals(VoiceState.Initializing, rig.state)
        rig.drain()
        assertEquals(VoiceState.ListeningReady, rig.state)
        rig.until("capture") { rig.routeState == AudioRouteState.Capturing }
        assertTrue(rig.adapter.isVadListening)

        rig.passGate()
        rig.speak(speechFrames = 20, silenceFrames = 60)
        // Speech start and end come from the capture thread: nothing reached the machine yet.
        assertEquals(VoiceState.ListeningReady, rig.state)
        rig.drain()
        assertEquals(VoiceState.Transcribing, rig.state)
        assertFalse(rig.adapter.isVadListening)

        val session = rig.recognizer.sessions.single()
        assertTrue(session.finished)
        assertEquals(ES, session.request.locale)
        assertEquals(emptyList(), session.request.contextualPhrases)
        assertTrue(session.samples >= 20 * Pcm.FRAME_SAMPLES, "streamed ${session.samples} samples")

        session.answer("hola mundo")
        assertEquals(VoiceState.Transcribing, rig.state)
        rig.drain()
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertEquals(listOf("send:hola mundo"), rig.agent.calls)
        assertEquals(listOf("tone.ready", "tone.sent"), rig.toneOutput.kinds)
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.SpeechStarted)
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TranscriptionCompleted("hola mundo"))
    }

    @Test
    fun `a result that comes before its TranscribeAudio is kept for it`() {
        rig.recognizer.answerOnFinish = "rápido"
        rig.goToListening()
        rig.passGate()
        rig.speak()
        rig.drain()
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertEquals(listOf("send:rápido"), rig.agent.calls)
    }

    @Test
    fun `speech cut short by our own audio listens again and reads the held reply`() {
        rig.goToListening()
        rig.passGate()
        rig.source.feed(List(10) { FakeVoiceAudio.SPEECH })
        rig.until("capturing") { rig.state == VoiceState.Capturing }
        // A reply arrives while the user speaks: held until they are quiet.
        controller.send(VoiceEvent.AgentResponseReceived("Hecho."))
        assertEquals(VoiceState.Capturing, rig.state)

        // Our own audio starts under the speech: the gate makes the VAD deaf and the utterance is dropped.
        execute(VoiceEffect.PlayToolTone)
        rig.source.feed(List(5) { FakeVoiceAudio.SPEECH })
        rig.until("listening again") { rig.state == VoiceState.ListeningReady }
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.SpeechDiscarded)
        assertTrue(rig.recognizer.sessions.single().cancelled, "The dropped utterance's recognition is cancelled")

        // Quiet: the held reply is read, without waiting for the user to speak again.
        rig.toneOutput.endAll()
        rig.timers.advanceBy(VoiceAudioAdapter.HELD_FLUSH_QUIET_MS)
        rig.drain()
        assertEquals(listOf("Hecho."), rig.engine.synthesized)
        rig.ttsOutput.start(0)
        rig.drain()
        assertEquals(VoiceState.Speaking, rig.state)
    }

    @Test
    fun `cancelling with the tones off drops the phrase, and the next one is sent alone`() {
        rig.goToListening()
        rig.passGate()
        // No ready tone sounds, so no playback makes the VAD deaf.
        rig.settings = rig.settings.copy(tones = ToneSettings(enabled = false))
        rig.source.feed(List(10) { FakeVoiceAudio.SPEECH })
        rig.until("capturing") { rig.state == VoiceState.Capturing }
        controller.send(VoiceEvent.UserCancelled)
        rig.drain()
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.adapter.isVadListening)

        rig.speak()
        rig.drain()
        assertEquals(VoiceState.Transcribing, rig.state)
        assertEquals(listOf(true, false), rig.recognizer.sessions.map { it.cancelled })
        rig.recognizer.sessions.last().answer("siguiente")
        rig.drain()
        assertEquals(listOf("send:siguiente"), rig.agent.calls)
    }

    @Test
    fun `an empty result is a transcription failure, described by the app, and the machine listens again`() {
        rig.goToListening()
        rig.passGate()
        rig.speak()
        rig.drain()
        rig.recognizer.sessions.single().answer("   ")
        rig.drain()
        // The recognizer's own words («empty transcription») never reach the user: `describe` gives the text.
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TranscriptionFailed("transcription_failed"))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertEquals("tone.ready", rig.toneOutput.kinds.last())
    }

    @Test
    fun `no result in 20 s is a transcription failure`() {
        rig.goToListening()
        rig.passGate()
        rig.speak()
        rig.drain()
        assertEquals(VoiceState.Transcribing, rig.state)
        rig.timers.advanceBy(VoiceAudioAdapter.TRANSCRIPTION_TIMEOUT_MS - 1)
        assertFalse(rig.voiceEvents().any { it is VoiceEvent.TranscriptionFailed })
        rig.timers.advanceBy(1)
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TranscriptionFailed("transcription_timeout"))
        assertEquals(VoiceState.ListeningReady, rig.state)
        // A late answer finds nobody waiting.
        rig.recognizer.sessions.single().answer("tarde")
        rig.drain()
        assertEquals(listOf("error:transcription_timeout"), rig.agent.calls)
    }

    // ============================================================
    // Initialization
    // ============================================================

    @Test
    fun `without any recognizer voice says so and fails to start`() {
        use(AdapterRig(recognizerAvailability = RecognizerAvailability.Unsupported("API 31")))
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        assertEquals(VoiceState.Error, rig.state)
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.InitializationFailed("no_recognizer"))
        val selection = rig.listener.selections.single()
        assertNull(selection.recognizer)
        val none = assertIs<RecognizerResolution.NoRecognizer>(selection.resolution)
        assertEquals(RecognizerAvailability.NeedsModel, none.availability[RecognizerChoice.Parakeet])
        assertTrue(rig.toneOutput.plays.isEmpty())
    }

    @Test
    fun `voice stopped while loading drops what was loaded`() {
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        // The load posted its result; voice stops before the voice thread runs it.
        assertEquals(1, rig.voice.pending)
        rig.controller.send(VoiceEvent.UserDeactivatedVoice)
        rig.drain()
        assertEquals(VoiceState.Inactive, rig.state)
        assertFalse(VoiceEvent.ServicesReady in rig.voiceEvents())
        assertTrue(rig.detectors.single().closed)
        assertNull(rig.adapter.recognizer)
    }

    // ============================================================
    // Each audio effect → its call
    // ============================================================

    @Test
    fun `StartVad starts the capture deaf, Pause and Resume switch the VAD, a mic muted keeps it shut`() {
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        execute(VoiceEffect.StartVad)
        assertEquals(AudioRouteState.Starting, rig.routeState)
        assertFalse(rig.adapter.isVadListening)
        rig.until("capture") { rig.routeState == AudioRouteState.Capturing }
        assertEquals(1, rig.routes.sources.size)

        // A second StartVad leaves the capture alone.
        execute(VoiceEffect.StartVad)
        assertEquals(1, rig.routes.sources.size)

        execute(VoiceEffect.ResumeVad)
        assertTrue(rig.adapter.isVadListening)
        execute(VoiceEffect.PauseVad)
        assertFalse(rig.adapter.isVadListening)

        rig.session = rig.session.copy(isMicMuted = true)
        execute(VoiceEffect.ResumeVad)
        assertFalse(rig.adapter.isVadListening)
    }

    @Test
    fun `voice turned on with the mic muted opens the capture and the VAD once unmuted`() {
        rig.session = rig.session.copy(isMicMuted = true)
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        rig.toneOutput.end(rig.toneOutput.plays.lastIndex)
        rig.drain()
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertEquals(AudioRouteState.Idle, rig.routeState)

        rig.session = rig.session.copy(isMicMuted = false)
        rig.controller.toggleMute()
        rig.drain()
        rig.until("capture") { rig.routeState == AudioRouteState.Capturing }
        assertTrue(rig.adapter.isVadListening)
    }

    @Test
    fun `the permission preset tunes the VAD and biases the recognizer, the normal one follows the user's silence`() {
        rig.settings = rig.settings.copy(userSilenceSec = 2.0)
        rig.goToListening()
        assertEquals(VadConfig.normal(2.0), rig.adapter.vadConfig)

        execute(VoiceEffect.ConfigureVadForPermission)
        assertTrue(rig.adapter.isPermissionMode)
        assertEquals(VadPreset.Permission.config, rig.adapter.vadConfig)
        rig.passGate()
        // A short «sí»: the permission preset confirms it after 0.5 s of silence.
        rig.speak(speechFrames = 5, silenceFrames = 20)
        rig.drain()
        assertEquals(listOf("sí", "no", "siempre"), rig.recognizer.sessions.single().request.contextualPhrases)
        assertTrue(rig.recognizer.sessions.single().finished)

        execute(VoiceEffect.ConfigureVadNormal)
        assertFalse(rig.adapter.isPermissionMode)
        assertEquals(VadConfig.normal(2.0), rig.adapter.vadConfig)
    }

    @Test
    fun `TranscribeAudio with nothing streamed transcribes the clip whole`() {
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        execute(VoiceEffect.TranscribeAudio(PcmClip(shortArrayOf(16_384, -16_384, 0))))
        val session = rig.recognizer.sessions.single()
        assertEquals(listOf<Short>(16_384, -16_384, 0), session.written().toList())
        assertTrue(session.finished)
        session.answer("vale")
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TranscriptionCompleted("vale"))
    }

    @Test
    fun `TranscribeAudio before any recognizer is ready fails`() {
        execute(VoiceEffect.TranscribeAudio(PcmClip(shortArrayOf(16_384))))
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TranscriptionFailed("recognizer_failed"))
    }

    @Test
    fun `speech effects queue the text, the permission and compacting texts come from the agent side`() {
        execute(VoiceEffect.SpeakResponse("Hecho."))
        execute(VoiceEffect.SpeakPermissionPrompt("Bash", allowAlways = false))
        execute(VoiceEffect.SpeakCompactingMessage)
        rig.ttsOutput.endAll()
        rig.ttsOutput.endAll()
        rig.ttsOutput.endAll()
        assertEquals(listOf("Hecho.", "¿Permites Bash?", "Compactando la sesión."), rig.engine.synthesized)
        assertEquals(listOf("prompt:Bash:false", "compacting"), rig.agent.calls)
        assertTrue(rig.ttsOutput.kinds.all { it == "tts" })
    }

    @Test
    fun `the agent's reply is read without its markdown, tags without brackets`() {
        execute(VoiceEffect.SpeakResponse("## Hecho\n**Listo**: mira `<Button>` en [main.kt](src/main.kt)."))
        rig.ttsOutput.endAll()
        rig.ttsOutput.endAll()
        assertEquals(listOf("Hecho", "Listo: mira Button en main.kt."), rig.engine.synthesized)
    }

    @Test
    fun `TTS start and end become TtsStartedSpeaking and TtsFinishedSpeaking`() {
        goToWaitingForAgent()
        controller.send(VoiceEvent.AgentResponseReceived("Ya está."))
        assertEquals(listOf("Ya está."), rig.engine.synthesized)
        rig.ttsOutput.start(0)
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        rig.drain()
        assertEquals(VoiceState.Speaking, rig.state)
        rig.ttsOutput.end(0)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TtsFinishedSpeaking)
        // Its end plays the ready tone; when it ends, listening again.
        assertEquals("tone.ready", rig.toneOutput.kinds.last())
        rig.toneOutput.end(rig.toneOutput.plays.lastIndex)
        rig.drain()
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    @Test
    fun `speech that ended before the voice thread heard of its start did sound, unless a skip came first`() {
        execute(VoiceEffect.SpeakResponse("Sí."))
        rig.ttsOutput.end(0)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TtsFinishedSpeaking)
        assertFalse(rig.voiceEvents().any { it is VoiceEvent.TtsFailed })

        val told = rig.voiceEvents().size
        execute(VoiceEffect.SpeakResponse("No."))
        rig.ttsOutput.end(1)
        execute(VoiceEffect.StopTts)
        rig.drain()
        assertEquals(told, rig.voiceEvents().size)
    }

    @Test
    fun `speech that did not sound whole ends as TtsCut`() {
        execute(VoiceEffect.SpeakResponse("Uno."))
        rig.ttsOutput.start(0)
        rig.drain()
        rig.ttsOutput.end(0, completed = false)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TtsCut)

        // The next one starts anew.
        execute(VoiceEffect.SpeakResponse("Dos."))
        rig.ttsOutput.end(1)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TtsFinishedSpeaking)
    }

    @Test
    fun `a synthesis failure before any sound is TtsFailed`() {
        goToWaitingForAgent()
        rig.engine.failOn = "Falla."
        controller.send(VoiceEvent.AgentResponseReceived("Falla."))
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TtsFailed("speak skipped: boom: Falla."))
    }

    @Test
    fun `with the speaker muted nothing is synthesized and the machine hears a skip`() {
        rig.session = rig.session.copy(isSpeakerMuted = true)
        execute(VoiceEffect.SpeakResponse("Hola"))
        rig.drain()
        assertTrue(rig.engine.synthesized.isEmpty())
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TtsFailed("speak skipped: speaker muted"))
    }

    @Test
    fun `StopTts stops synthesis and output at once and reports no end of its own`() {
        execute(VoiceEffect.SpeakResponse("Uno. Dos."))
        rig.ttsOutput.start(0)
        rig.drain()
        execute(VoiceEffect.StopTts)
        assertEquals(1, rig.engine.cancels)
        assertEquals(1, rig.ttsOutput.stops)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.TtsStartedSpeaking)
        assertFalse(rig.voiceEvents().any { it == VoiceEvent.TtsFinishedSpeaking || it is VoiceEvent.TtsFailed })
        assertFalse(rig.adapter.tts.isBusy)
    }

    @Test
    fun `a TTS start overtaken by a skip does not reach the machine`() {
        execute(VoiceEffect.SpeakResponse("Uno. Dos."))
        rig.ttsOutput.start(0) // Its TtsStartedSpeaking is posted, not yet run…
        execute(VoiceEffect.StopTts) // …when the user skips.
        rig.drain()
        assertFalse(rig.voiceEvents().any { it == VoiceEvent.TtsStartedSpeaking })
        assertFalse(rig.adapter.tts.isBusy)
    }

    @Test
    fun `tones play on the tone output with the user's settings`() {
        execute(VoiceEffect.PlaySentTone)
        execute(VoiceEffect.PlayToolTone)
        assertEquals(listOf("tone.sent", "tone.tool"), rig.toneOutput.kinds)

        // Speaker muted: only «ready» and «sent» still sound.
        rig.session = rig.session.copy(isSpeakerMuted = true)
        execute(VoiceEffect.PlayToolTone)
        execute(VoiceEffect.PlaySentTone)
        assertEquals("tone.sent", rig.toneOutput.kinds.last())
        assertEquals(3, rig.toneOutput.plays.size)
    }

    @Test
    fun `with tones off the ready tone completes at once`() {
        rig.settings = rig.settings.copy(tones = ToneSettings(enabled = false))
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        assertTrue(rig.toneOutput.plays.isEmpty())
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    @Test
    fun `processing pulses sound after 10 s of silence and stop when asked`() {
        execute(VoiceEffect.StartProcessingFeedback)
        rig.timers.advanceBy(Tone.PROCESSING_SILENCE_MS - VoiceAudioAdapter.PROCESSING_CHECK_MS)
        assertTrue(rig.toneOutput.plays.isEmpty())
        rig.timers.advanceBy(VoiceAudioAdapter.PROCESSING_CHECK_MS)
        assertEquals(listOf("tone.processing"), rig.toneOutput.kinds)

        // A sound resets the silence.
        rig.timers.advanceBy(6_000)
        execute(VoiceEffect.MarkProcessingStarted)
        rig.timers.advanceBy(6_000)
        assertEquals(1, rig.toneOutput.plays.size)

        execute(VoiceEffect.StopProcessingFeedback)
        rig.timers.advanceBy(60_000)
        assertEquals(1, rig.toneOutput.plays.size)
    }

    @Test
    fun `held replies are read after 2 s of quiet listening`() {
        rig.goToListening()
        controller.send(VoiceEvent.AgentResponseReceived("Te lo guardo."))
        assertEquals(listOf("Te lo guardo."), rig.controller.context.value.heldResponses)
        rig.timers.advanceBy(VoiceAudioAdapter.HELD_FLUSH_QUIET_MS - 1)
        assertTrue(rig.engine.synthesized.isEmpty())
        rig.timers.advanceBy(1)
        assertEquals(listOf("Te lo guardo."), rig.engine.synthesized)
    }

    @Test
    fun `StopAllServices stops capture and speech and frees the VAD and the recognizer`() {
        rig.goToListening()
        execute(VoiceEffect.SpeakResponse("Algo"))
        controller.send(VoiceEvent.UserDeactivatedVoice)
        assertEquals(AudioRouteState.Idle, rig.routeState)
        assertEquals(1, rig.routes.deactivations)
        assertFalse(rig.adapter.isVadListening)
        assertFalse(rig.adapter.tts.isBusy)
        rig.until("detector closed") { rig.detectors.single().closed }
        rig.drain()
        assertTrue(rig.routes.sources.single().ended)
        // The teardown unblocks the source, in case its read is stuck.
        assertEquals(1, rig.routes.sources.single().stops)
        assertEquals(1, rig.recognizer.releases)
        assertNull(rig.adapter.recognizer)
        assertContainsEvent(rig.routeEvents(), AudioRouteEvent.TeardownCompleted)
    }

    @Test
    fun `voice stopped while the recognizer loads frees what the load took`() {
        rig.recognizer.prepareGate = CompletableDeferred()
        controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        assertEquals(VoiceState.Initializing, rig.state)
        controller.send(VoiceEvent.UserDeactivatedVoice)
        rig.drain()
        assertTrue(rig.detectors.single().closed)
        assertEquals(1, rig.recognizer.releases)
        assertNull(rig.adapter.recognizer)
        assertFalse(rig.voiceEvents().any { it == VoiceEvent.ServicesReady })
    }

    @Test
    fun `the voice test and voice mode share the recognizer and neither frees it under the other`(): Unit = runBlocking {
        rig.goToListening()
        // The voice test prepares the recognizer voice mode uses, and leaves: voice mode keeps it.
        selectAndPrepare(RecognizerChoice.DEFAULT, ES, rig.services.recognizers).recognizer!!.release()
        assertEquals(0, rig.recognizer.releases)

        // The test again; voice mode stops meanwhile, and its release comes after the test's prepare.
        val trial = selectAndPrepare(RecognizerChoice.DEFAULT, ES, rig.services.recognizers).recognizer!!
        controller.send(VoiceEvent.UserDeactivatedVoice)
        rig.drain()
        assertNull(rig.adapter.recognizer)
        assertEquals(0, rig.recognizer.releases)

        // The last one to give it back frees it.
        trial.release()
        assertEquals(1, rig.recognizer.releases)
    }

    @Test
    fun `PauseAllServices stops the capture but keeps the models`() {
        rig.goToListening()
        execute(VoiceEffect.PauseAllServices)
        assertEquals(AudioRouteState.Idle, rig.routeState)
        rig.until("capture ended") { rig.routes.sources.single().ended }
        assertFalse(rig.detectors.single().closed)
        assertEquals(0, rig.recognizer.releases)
        assertNotNull(rig.adapter.recognizer)
    }

    // ============================================================
    // Agent effects → AgentEffects
    // ============================================================

    @Test
    fun `agent effects go to AgentEffects with their controller`() {
        execute(VoiceEffect.SendToAgent("hola"))
        execute(VoiceEffect.KeepDictation("luego"))
        execute(VoiceEffect.SendPermissionResponse(granted = true, always = true, "r1"))
        execute(VoiceEffect.ProcessPermissionTranscription("sí"))
        execute(VoiceEffect.CancelAgentOperation)
        execute(VoiceEffect.ShowError("mal"))
        assertEquals(
            listOf("send:hola", "keep:luego", "permission:true:true:r1", "processPermission:sí", "cancel", "error:mal"),
            rig.agent.calls,
        )
        assertTrue(rig.agent.controllers.all { it === controller })
    }

    @Test
    fun `a controller that is not the active one only gets its phrase sent`() {
        val other = VoiceController().apply { isEnabled = true }
        rig.adapter.attach(other)
        rig.adapter.execute(other, VoiceEffect.PlaySentTone)
        rig.adapter.execute(other, VoiceEffect.SpeakResponse("no"))
        rig.adapter.execute(other, VoiceEffect.StartVad)
        rig.adapter.execute(other, VoiceEffect.SendToAgent("rescatada"))
        rig.adapter.execute(other, VoiceEffect.KeepDictation("guardada"))
        assertTrue(rig.toneOutput.plays.isEmpty())
        assertTrue(rig.engine.synthesized.isEmpty())
        assertEquals(AudioRouteState.Idle, rig.routeState)
        assertEquals(listOf("send:rescatada", "keep:guardada"), rig.agent.calls)
        assertTrue(rig.agent.controllers.all { it === other })
    }

    // ============================================================
    // Playback gate and stale ready tone
    // ============================================================

    @Test
    fun `the VAD hears nothing while the TTS sounds nor until its end drains`() {
        goToWaitingForAgent()
        controller.send(VoiceEvent.AgentResponseReceived("Respuesta larga."))
        rig.ttsOutput.start(0)
        rig.drain()
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(rig.gate.isPlaying)

        // Even with the VAD open by mistake, the reply sounding is never heard.
        execute(VoiceEffect.ResumeVad)
        rig.speak()
        rig.drain()
        assertEquals(VoiceState.Speaking, rig.state)
        assertEquals(1, rig.recognizer.sessions.size)

        rig.ttsOutput.end(0)
        rig.drain()
        rig.toneOutput.end(rig.toneOutput.plays.lastIndex)
        rig.drain()
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.adapter.isVadListening)

        // Listening, but the end of the ready tone is still draining: deaf.
        rig.speak()
        rig.drain()
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertEquals(1, rig.recognizer.sessions.size)

        // Drained: the user is heard again.
        rig.passGate()
        rig.speak()
        rig.drain()
        assertEquals(VoiceState.Transcribing, rig.state)
        assertEquals(2, rig.recognizer.sessions.size)
    }

    @Test
    fun `a ready tone that ends with speech under way is stale and dropped`() {
        controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        assertEquals(listOf("tone.ready"), rig.toneOutput.kinds)
        // A reply arrives during the tone.
        rig.adapter.tts.speak("Una respuesta.")
        rig.toneOutput.end(0)
        rig.drain()
        assertFalse(VoiceEvent.ReadyToneCompleted in rig.voiceEvents())
        assertEquals(VoiceState.Initializing, rig.state)
    }

    // ============================================================
    // Route effects and callbacks
    // ============================================================

    @Test
    fun `route notifications become voice events, posted`() {
        rig.goToListening()
        executeRoute(AudioRouteEffect.NotifyInterrupted)
        executeRoute(AudioRouteEffect.NotifyRecovered)
        executeRoute(AudioRouteEffect.NotifyRecoveryFailed(AudioRouteFailureMessage.MicInUseByOtherApp))
        assertFalse(VoiceEvent.AudioInterrupted in rig.voiceEvents())
        rig.drain()
        val events = rig.voiceEvents()
        assertContainsEvent(events, VoiceEvent.AudioInterrupted)
        assertContainsEvent(events, VoiceEvent.AudioRecovered)
        assertContainsEvent(events, VoiceEvent.AudioRecoveryFailed("micInUseByOtherApp"))
    }

    @Test
    fun `route effects reach the platform`() {
        executeRoute(AudioRouteEffect.SetPreferredInput(AudioInputSelection.Port("car")))
        executeRoute(AudioRouteEffect.SetPreferredInput(AudioInputSelection.None))
        executeRoute(AudioRouteEffect.DeactivateSession)
        executeRoute(AudioRouteEffect.PlayReadyTone)
        rig.toneOutput.end(0)
        rig.drain()
        assertEquals(listOf(AudioInputSelection.Port("car"), AudioInputSelection.None), rig.routes.preferred)
        assertEquals(1, rig.routes.deactivations)
        // The route's ready tone tells the voice machine nothing.
        assertEquals(listOf("tone.ready"), rig.toneOutput.kinds)
        assertTrue(rig.voiceEvents().isEmpty())
        rig.routes.bluetoothIds = setOf("buds")
        assertEquals(setOf("buds"), rig.adapter.bluetoothInputIds(rig.routeController))
    }

    @Test
    fun `platform route events are posted to the route machine`() {
        rig.goToListening()
        rig.adapter.postRouteEvent(AudioRouteEvent.InterruptionBegan(ai.koecode.voice.route.AudioInterruptionCause.Call))
        assertEquals(AudioRouteState.Capturing, rig.routeState)
        rig.drain()
        assertIs<AudioRouteState.Suspended>(rig.routeState)
    }

    @Test
    fun `a stop while the capture takes the route gives the route back`() {
        rig.controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        val hold = CountDownLatch(1)
        rig.routes.holdBegin = hold
        execute(VoiceEffect.StartVad)
        assertTrue(rig.routes.beginEntered.await(5, TimeUnit.SECONDS))

        // The stop deactivates the session while the capture thread is still taking the route.
        rig.routeController.send(AudioRouteEvent.StopRequested)
        assertFalse(rig.routes.holdsRoute)
        hold.countDown()
        rig.captureThread.submit {}.get(5, TimeUnit.SECONDS) // The capture run is over.

        rig.until("route given back") { rig.routeState == AudioRouteState.Idle && !rig.routes.holdsRoute }
    }

    @Test
    fun `a mic held by another app fails the start with micHeld`() {
        rig.routes.failNextStart = CaptureException(CaptureException.Kind.MicHeld, "busy")
        controller.send(VoiceEvent.UserActivatedVoice)
        rig.drain()
        rig.toneOutput.end(0)
        rig.drain()
        rig.until("start failed") { rig.routeState is AudioRouteState.Failed }
        assertEquals(AudioRouteState.Failed(AudioFailureReason.MicHeldByOtherApp), rig.routeState)
        assertContainsEvent(rig.routeEvents(), AudioRouteEvent.StartFailed(micHeld = true))
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.AudioInterrupted)
    }

    @Test
    fun `a read error after the start is InputDeviceDied, a dead recorder MediaServicesReset`() {
        rig.goToListening()
        rig.source.fail(CaptureException(CaptureException.Kind.Failed, "read -3"))
        rig.until("device died") { AudioRouteEvent.InputDeviceDied in rig.routeEvents() }

        use(AdapterRig())
        rig.goToListening()
        rig.source.fail(CaptureException(CaptureException.Kind.DeadObject, "dead"))
        rig.until("media reset") { AudioRouteEvent.MediaServicesReset in rig.routeEvents() }
    }

    // ============================================================
    // Route timers
    // ============================================================

    @Test
    fun `the watchdog restarts a capture with no reads for more than 5 s, through the retry timer`() {
        rig.goToListening()
        // Reads keep it alive.
        rig.timers.advanceBy(4_000)
        rig.source.feed(listOf(QUIET))
        rig.timers.advanceBy(4_000)
        rig.source.feed(listOf(QUIET))
        rig.timers.advanceBy(2_000)
        assertEquals(AudioRouteState.Capturing, rig.routeState)

        // Then nothing: at the next check (15 s) it is 7 s stale.
        rig.timers.advanceBy(5_000)
        assertContainsEvent(rig.routeEvents(), AudioRouteEvent.WatchdogTapStale)
        assertEquals(AudioRouteState.Restarting, rig.routeState)
        rig.until("teardown") { AudioRouteEvent.TeardownCompleted in rig.routeEvents() }
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.AudioInterrupted)

        // The first retry comes 0.5 s after the teardown.
        assertEquals(1, rig.routes.sources.size)
        rig.timers.advanceBy(500)
        assertContainsEvent(rig.routeEvents(), AudioRouteEvent.RetryTimerFired)
        rig.until("restart") { rig.routeState == AudioRouteState.Capturing }
        assertEquals(2, rig.routes.sources.size)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.AudioRecovered)
    }

    @Test
    fun `absolute silence with the permission revoked is a terminal failure`() {
        rig.goToListening()
        rig.routes.micPermission = false
        repeat(16) {
            rig.timers.advanceBy(1_000)
            if (rig.routeState == AudioRouteState.Capturing) rig.source.feed(listOf(ZEROS))
        }
        assertEquals(AudioRouteState.Failed(AudioFailureReason.PermissionRevoked), rig.routeState)
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.AudioRecoveryFailed("micPermissionRevoked"))
    }

    @Test
    fun `absolute silence with the permission is only signalled, until the mic hears again`() {
        rig.goToListening()
        repeat(16) {
            rig.timers.advanceBy(1_000)
            rig.source.feed(listOf(ZEROS))
        }
        assertEquals(AudioRouteState.Capturing, rig.routeState)
        assertEquals(listOf(true), rig.listener.silence)
        rig.source.feed(listOf(QUIET))
        rig.drain()
        assertEquals(listOf(true, false), rig.listener.silence)
    }

    @Test
    fun `losing the Bluetooth route settles 2,5 s and a handover restarts the capture`() {
        rig.goToListening()
        rig.adapter.postRouteEvent(AudioRouteEvent.RouteDeviceLost(setOf("buds"), emptySet()))
        rig.drain()
        assertEquals(AudioRouteState.SettlingRouteLoss, rig.routeState)
        assertEquals(listOf<AudioInputSelection>(AudioInputSelection.None), rig.routes.preferred)
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.AudioInterrupted)

        // The car appears meanwhile: the outcome is read when the timer fires, not when it was armed.
        rig.routes.bluetoothIds = setOf("car")
        rig.timers.advanceBy(2_499)
        assertEquals(AudioRouteState.SettlingRouteLoss, rig.routeState)
        rig.timers.advanceBy(1)
        assertContainsEvent(
            rig.routeEvents(),
            AudioRouteEvent.SettleTimerFired(BluetoothSettleOutcome(remainingBluetooth = true, hasTakeover = true, stopVoicePreferred = true)),
        )
        assertEquals(AudioRouteState.Restarting, rig.routeState)
        rig.until("teardown") { AudioRouteEvent.TeardownCompleted in rig.routeEvents() }
        rig.timers.advanceBy(500)
        rig.until("restart") { rig.routeState == AudioRouteState.Capturing }
        rig.drain()
        assertContainsEvent(rig.voiceEvents(), VoiceEvent.AudioRecovered)
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    @Test
    fun `losing the headphones with no handover stops voice`() {
        rig.goToListening()
        rig.adapter.postRouteEvent(AudioRouteEvent.RouteDeviceLost(setOf("buds"), emptySet()))
        rig.drain()
        rig.timers.advanceBy(2_500)
        assertContainsEvent(
            rig.routeEvents(),
            AudioRouteEvent.SettleTimerFired(BluetoothSettleOutcome(remainingBluetooth = false, hasTakeover = false, stopVoicePreferred = true)),
        )
        assertEquals(AudioRouteState.Idle, rig.routeState)
        rig.drain()
        assertEquals(1, rig.listener.headphonesLost)
        assertEquals(VoiceState.Inactive, rig.state)
    }

    @Test
    fun `the handoff check reads whether an idle Bluetooth input is available when it fires`() {
        rig.goToListening()
        rig.routes.bluetoothIds = setOf("buds")
        rig.routes.onBluetooth = false
        rig.adapter.onTimerFired(rig.routeController, ai.koecode.voice.route.AudioRouteTimer.BtHandoffCheck)
        assertContainsEvent(rig.routeEvents(), AudioRouteEvent.BtHandoffCheckFired(idleBluetoothAvailable = true))
        assertEquals(listOf<AudioInputSelection>(AudioInputSelection.FirstAvailableBluetooth), rig.routes.preferred)
        assertEquals(AudioRouteState.Restarting, rig.routeState)
    }
}
