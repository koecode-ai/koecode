// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.R
import ai.koecode.android.settings.VoicePreferences
import ai.koecode.android.voice.VoiceModeControls
import ai.koecode.android.voice.VoiceUiState
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionRef
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import ai.koecode.voice.recognition.RecognizerSelection
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * The chat bar's voice model: the microphone permission before voice, voice mode built only when used, and what the
 * user is saying for their provisional message.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class VoiceViewModelTest {
    @get:Rule
    val mainDispatcher = MainDispatcherRule()

    private val s1 = SessionRef("e1", "s1")

    private val voiceUi = MutableStateFlow(VoiceUiState())
    private val micAsked = MutableStateFlow(false)
    private val controls = FakeControls()

    /** How many times voice mode was asked for (built, the first time). */
    private var built = 0

    /** Made in the test, once Dispatchers.Main is the test's. */
    private val viewModel by lazy {
        VoiceViewModel(
            voiceUi = voiceUi,
            controls = {
                built++
                controls
            },
            micAsked = micAsked,
            setMicAsked = { micAsked.value = true },
        )
    }

    @Test
    fun `showing the bar does not build voice mode`() {
        voiceUi.value = VoiceUiState(level = 0.5f)
        assertEquals(VoiceState.Inactive, viewModel.ui.value.state)
        assertEquals(0, built)
    }

    @Test
    fun `with the permission, the wave button turns voice on in its session`() {
        assertEquals(MicStep.Activate, viewModel.wave(s1, granted = true))
        assertEquals(listOf("activate s1"), controls.calls)
        assertFalse(viewModel.explaining.value)
    }

    @Test
    fun `the first time, the explanation comes before Android asks, and voice starts once granted`() {
        assertEquals(MicStep.Explain, viewModel.wave(s1, granted = false))
        assertTrue(viewModel.explaining.value)
        assertTrue(micAsked.value)
        assertTrue(controls.calls.isEmpty())

        viewModel.explained(proceed = true)
        assertFalse(viewModel.explaining.value)
        viewModel.micAnswered(granted = true)
        assertEquals(listOf("activate s1"), controls.calls)
        assertFalse(viewModel.micDenied.value)
    }

    @Test
    fun `«not now» to the explanation leaves voice off`() {
        viewModel.wave(s1, granted = false)
        viewModel.explained(proceed = false)
        // A late answer of a request never launched turns nothing on.
        viewModel.micAnswered(granted = true)
        assertTrue(controls.calls.isEmpty())
    }

    @Test
    fun `asked before, Android asks at once, and denied the bar says so until the permission is given`() {
        micAsked.value = true
        assertEquals(MicStep.Request, viewModel.wave(s1, granted = false))
        assertFalse(viewModel.explaining.value)

        viewModel.micAnswered(granted = false)
        assertTrue(viewModel.micDenied.value)
        assertTrue(controls.calls.isEmpty())

        // Allowed in the system settings, then back.
        viewModel.micGranted()
        assertFalse(viewModel.micDenied.value)
        assertEquals(MicStep.Activate, viewModel.wave(s1, granted = true))
        assertEquals(listOf("activate s1"), controls.calls)
    }

    @Test
    fun `the meter's level comes apart from the bar's state`() {
        voiceUi.value = VoiceUiState(state = VoiceState.Capturing, level = 0.7f)
        assertEquals(0.7f, viewModel.level.value)
        assertEquals(0f, viewModel.ui.value.level)
        assertEquals(VoiceState.Capturing, viewModel.ui.value.state)
    }

    private val taken = CompletableDeferred(true)

    @Test
    fun `a card tapped without voice does not build voice mode`() {
        viewModel.permissionTapped(s1, "r1", PermissionDecision.Allow, taken)
        viewModel.questionTapped(s1, "q1", 0, taken)
        assertEquals(0, built)
    }

    @Test
    fun `a card tapped with voice running tells voice mode which prompt it answered`() {
        voiceUi.value = VoiceUiState(session = s1, state = VoiceState.AwaitingPermission, running = true)
        viewModel.permissionTapped(s1, "r1", PermissionDecision.AllowAlways, taken)
        viewModel.permissionTapped(s1, "r2", PermissionDecision.Deny, taken)
        viewModel.questionTapped(s1, "q1", 1, taken)
        assertEquals(listOf("permission s1 r1 true", "permission s1 r2 false", "question s1 q1 1"), controls.calls)
    }

    @Test
    fun `the bar's actions reach voice mode`() {
        viewModel.toggleMic()
        viewModel.toggleSpeaker()
        viewModel.skip()
        viewModel.cancel()
        viewModel.dismissError()
        viewModel.finish()
        assertEquals(listOf("mic", "speaker", "skip", "cancel", "dismiss", "deactivate"), controls.calls)
    }

    @Test
    fun `the controls show once voice is past its start`() {
        assertFalse(VoiceUiState(state = VoiceState.Initializing).showsControls)
        assertFalse(VoiceUiState(state = VoiceState.Error).showsControls)
        assertTrue(VoiceUiState(state = VoiceState.ListeningReady).showsControls)
        assertTrue(VoiceUiState(state = VoiceState.Speaking).showsControls)
    }

    @Test
    fun `«Terminar» takes the iPhone's colours`() {
        assertEquals(VoiceTone.Ready, VoiceUiState(state = VoiceState.ListeningReady).tone)
        assertEquals(VoiceTone.Hearing, VoiceUiState(state = VoiceState.Capturing).tone)
        assertEquals(VoiceTone.Busy, VoiceUiState(state = VoiceState.Speaking).tone)
        assertEquals(VoiceTone.Off, VoiceUiState(state = VoiceState.Capturing, micMuted = true).tone)
        assertTrue(VoiceUiState(state = VoiceState.AwaitingPermission).canSpeak)
        assertFalse(VoiceUiState(state = VoiceState.ListeningReady, micMuted = true).canSpeak)
        assertFalse(VoiceUiState(state = VoiceState.Speaking).canSpeak)
    }

    @Test
    fun `what the user says shows while they speak in the bar's session`() {
        val speaking = VoiceUiState(session = s1, state = VoiceState.Capturing, partial = "Ahora añade")
        assertEquals(Spoken(text = "Ahora añade", wave = false, transcribing = false), speaking.spoken(s1, showLiveTranscript = true))
        assertNull("another session's", speaking.spoken(SessionRef("e1", "s2"), showLiveTranscript = true))
        assertNull("waiting for speech", speaking.copy(state = VoiceState.ListeningReady).spoken(s1, showLiveTranscript = true))
        assertNull("the agent at work", speaking.copy(state = VoiceState.WaitingForAgent).spoken(s1, showLiveTranscript = true))
        // Before the first word, the waveform answers the voice.
        assertEquals(Spoken(text = null, wave = true, transcribing = false), speaking.copy(partial = " ").spoken(s1, showLiveTranscript = true))
    }

    @Test
    fun `without partial text the waveform shows, frozen while the utterance is decoded`() {
        val parakeet = RecognizerSelection(recognizer = null, resolution = RecognizerResolution.Use(RecognizerChoice.Parakeet, isFallback = false))
        val speaking = VoiceUiState(session = s1, state = VoiceState.Capturing, recognizer = parakeet)
        assertEquals(Spoken(text = null, wave = true, transcribing = false), speaking.spoken(s1, showLiveTranscript = true))
        assertEquals(Spoken(text = null, wave = true, transcribing = true), speaking.copy(state = VoiceState.Transcribing).spoken(s1, showLiveTranscript = true))
        assertTrue(speaking.copy(state = VoiceState.Transcribing).spoken(s1, showLiveTranscript = true)!!.decoding)
    }

    @Test
    fun `with partial text the words stay while the utterance is finished, with no waveform`() {
        val heard = VoiceUiState(session = s1, state = VoiceState.Transcribing, partial = "Ahora añade un test")
        assertEquals(Spoken(text = "Ahora añade un test", wave = false, transcribing = true), heard.spoken(s1, showLiveTranscript = true))
        assertFalse("no waveform to freeze", heard.spoken(s1, showLiveTranscript = true)!!.decoding)
    }

    @Test
    fun liveTranscriptShowsOnlyWhenTheSettingIsOn() {
        // On by default: the setting's, and the bar's until the setting is read.
        assertTrue(VoicePreferences().showLiveTranscript)
        assertTrue(viewModel.showLiveTranscript.value)
        // On, what the user says shows as before; off, nothing shows while they speak (the chat's provisional message
        // and the floating one alike), with words or only the waveform, until the message is sent.
        val speaking = VoiceUiState(session = s1, state = VoiceState.Capturing, partial = "Ahora añade")
        assertEquals(Spoken(text = "Ahora añade", wave = false, transcribing = false), speaking.spoken(s1, showLiveTranscript = true))
        assertNull(speaking.spoken(s1, showLiveTranscript = false))
        assertNull("only the waveform", speaking.copy(partial = null).spoken(s1, showLiveTranscript = false))
        assertNull("being finished", speaking.copy(state = VoiceState.Transcribing).spoken(s1, showLiveTranscript = false))
        // The bar follows the setting as it changes.
        val setting = MutableStateFlow(false)
        val bar = VoiceViewModel(voiceUi, controls = { controls }, micAsked = micAsked, setMicAsked = {}, showLiveTranscript = setting)
        assertFalse(bar.showLiveTranscript.value)
        setting.value = true
        assertTrue(bar.showLiveTranscript.value)
    }

    private class FakeControls : VoiceModeControls {
        val calls = mutableListOf<String>()

        override fun activate(ref: SessionRef) {
            calls += "activate ${ref.sessionId}"
        }

        override fun deactivate() {
            calls += "deactivate"
        }

        override fun toggleMicMute() {
            calls += "mic"
        }

        override fun toggleSpeakerMute() {
            calls += "speaker"
        }

        override fun skip() {
            calls += "skip"
        }

        override fun cancel() {
            calls += "cancel"
        }

        override fun permissionTapped(ref: SessionRef, requestId: String, granted: Boolean, taken: Deferred<Boolean>) {
            calls += "permission ${ref.sessionId} $requestId $granted"
        }

        override fun questionTapped(ref: SessionRef, requestId: String, questionIndex: Long, taken: Deferred<Boolean>) {
            calls += "question ${ref.sessionId} $requestId $questionIndex"
        }

        override fun dismissError() {
            calls += "dismiss"
        }
    }
}
