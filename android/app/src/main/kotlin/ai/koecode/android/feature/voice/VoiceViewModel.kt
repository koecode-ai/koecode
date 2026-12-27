// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.voice.VoiceModeControls
import ai.koecode.android.voice.VoiceUiState
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionRef
import ai.koecode.voice.fsm.VoiceState
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** What the wave button does about the microphone permission ([VoiceViewModel.wave]). */
enum class MicStep {
    /** The app may record: voice starts. */
    Activate,

    /** Never asked: the explanation first ([VoiceViewModel.explaining]); Android asks once it is read. */
    Explain,

    /** Asked before: Android asks at once (or, denied for good, answers «no» at once). */
    Request,
}

/**
 * Voice's model for the chat bar (the iPhone's `ChatBar` in voice mode and its `AppState`): what voice mode shows
 * ([ui], [level]) and its actions, and the microphone permission asked before voice first starts.
 *
 * Voice mode is built only when used: [ui] reads its state without building it, and [controls] builds it
 * the first time an action needs it.
 *
 * **The permission**: the first time, an explanation and then Android's request; denied, the chat bar
 * says so and opens the system settings ([micDenied]). The foreground service needs the permission, so voice
 * is turned on only once it is granted.
 *
 * @param voiceUi what voice mode publishes (`AppGraph.voice.ui`).
 * @param controls voice mode, built on first use (`AppGraph.voice.mode`).
 * @param micAsked the explanation was shown once already (`AppSettings.micAsked`).
 * @param showLiveTranscript «Show the transcript while I speak» (Settings › Conversation): what the user says shows
 *   while they speak ([spoken]).
 */
class VoiceViewModel(
    voiceUi: StateFlow<VoiceUiState>,
    private val controls: () -> VoiceModeControls,
    micAsked: Flow<Boolean>,
    private val setMicAsked: suspend () -> Unit,
    private val cancelLaunch: () -> Unit = {},
    showLiveTranscript: Flow<Boolean> = flowOf(true),
) : ViewModel() {

    /**
     * What the bar shows: the voice state without the mic's level. The meter reads [level] itself, so the bar
     * is not drawn again ten times a second (the iPhone's `ChatBarVUMeter`).
     */
    val ui: StateFlow<VoiceUiState> = voiceUi
        .map { it.copy(level = 0f) }
        .distinctUntilChanged()
        .stateIn(viewModelScope, SharingStarted.Eagerly, voiceUi.value.copy(level = 0f))

    /** The mic's level, 0–1, for the meter. */
    val level: StateFlow<Float> = voiceUi
        .map { it.level }
        .distinctUntilChanged()
        .stateIn(viewModelScope, SharingStarted.Eagerly, voiceUi.value.level)

    /** «Show the transcript while I speak», for [spoken]: on (its default) until the setting is read. */
    val showLiveTranscript: StateFlow<Boolean> = showLiveTranscript.stateIn(viewModelScope, SharingStarted.Eagerly, true)

    private val asked: StateFlow<Boolean> = micAsked.stateIn(viewModelScope, SharingStarted.Eagerly, false)

    private val _explaining = MutableStateFlow(false)

    /** The explanation shown before Android's request is on screen. */
    val explaining: StateFlow<Boolean> = _explaining.asStateFlow()

    private val _micDenied = MutableStateFlow(false)

    /** Android said no: the bar explains it and opens the system settings. */
    val micDenied: StateFlow<Boolean> = _micDenied.asStateFlow()

    /** The session voice was asked for while the permission is asked. */
    private var asking: SessionRef? = null

    /**
     * The wave button in [ref]'s bar, [granted] whether the app may record now: voice starts, or the
     * permission is asked first. [MicStep.Request] asks the bar to launch Android's request.
     */
    fun wave(ref: SessionRef, granted: Boolean): MicStep {
        cancelLaunch()
        val step = when {
            granted -> MicStep.Activate
            !asked.value -> MicStep.Explain
            else -> MicStep.Request
        }
        when (step) {
            MicStep.Activate -> {
                _micDenied.value = false
                controls().activate(ref)
            }
            MicStep.Explain -> {
                asking = ref
                _explaining.value = true
                // Explained once, whatever the user answers.
                viewModelScope.launch { setMicAsked() }
            }
            MicStep.Request -> asking = ref
        }
        return step
    }

    /** The explanation was closed: [proceed], Android asks next (the bar launches it); otherwise voice stays off. */
    fun explained(proceed: Boolean) {
        _explaining.value = false
        if (!proceed) asking = null
    }

    /** Android's answer to the request: granted, voice starts in the session it was asked for. */
    fun micAnswered(granted: Boolean) {
        val ref = asking
        asking = null
        _micDenied.value = !granted
        if (granted && ref != null) controls().activate(ref)
    }

    /** The app may record now (the user allowed it in the system settings): the note goes. */
    fun micGranted() {
        _micDenied.value = false
    }

    fun finish() {
        cancelLaunch()
        controls().deactivate()
    }

    fun toggleMic() = controls().toggleMicMute()

    fun toggleSpeaker() = controls().toggleSpeakerMute()

    fun skip() = controls().skip()

    fun cancel() = controls().cancel()

    fun dismissError() = controls().dismissError()

    /** The answer to [ref]'s prompt [requestId] was tapped on its card (it is already sent; [taken], whether the engine took it). */
    fun permissionTapped(ref: SessionRef, requestId: String, decision: PermissionDecision, taken: Deferred<Boolean>) {
        if (ui.value.running) controls().permissionTapped(ref, requestId, granted = decision != PermissionDecision.Deny, taken)
    }

    /** An option of [ref]'s question card [requestId] was tapped (its answer already sent; [taken] as above), part [questionIndex]. */
    fun questionTapped(ref: SessionRef, requestId: String, questionIndex: Long, taken: Deferred<Boolean>) {
        if (ui.value.running) controls().questionTapped(ref, requestId, questionIndex, taken)
    }
}

/**
 * Voice is on and past its start (the iPhone's `isVoiceReady`): the bar shows its controls instead of the
 * wave button.
 */
val VoiceUiState.showsControls: Boolean
    get() = state.isActive && state != VoiceState.Initializing

/** The user can speak now (the iPhone's `canSpeak`): the meter moves. */
val VoiceUiState.canSpeak: Boolean
    get() = !micMuted && state.canReceiveUserInput

/** The colour of «Terminar» and its meter (the iPhone's `buttonColor`). */
enum class VoiceTone {
    /** Gray: the mic muted, or voice off. */
    Off,

    /** Blue: listening, waiting for speech. */
    Ready,

    /** Green: capturing speech. */
    Hearing,

    /** Orange: starting, transcribing, waiting for the agent, speaking, or in error. */
    Busy,
}

val VoiceUiState.tone: VoiceTone
    get() = when {
        micMuted -> VoiceTone.Off
        state == VoiceState.ListeningReady || state == VoiceState.AwaitingPermission -> VoiceTone.Ready
        state == VoiceState.Capturing -> VoiceTone.Hearing
        state == VoiceState.Inactive -> VoiceTone.Off
        else -> VoiceTone.Busy
    }

/**
 * What the user is saying, shown as their provisional message: in the chat, or floating above the bar where there is
 * no chat.
 *
 * @property text what the recognizer heard so far; null before its first word, and always with a recognizer that
 *   gives no partial text (Parakeet: the whole text comes when the utterance is decoded, and is sent).
 * @property wave the live waveform shows, while there is no text to show.
 * @property transcribing the utterance ended and the recognizer is finishing it: «Transcribiendo…» where «Hablando…»
 *   was.
 */
data class Spoken(val text: String?, val wave: Boolean, val transcribing: Boolean) {
    /** Being turned into text with no text yet: the waveform stops, dimmed, with a spinner. */
    val decoding: Boolean get() = wave && transcribing
}

/**
 * What the user is saying in [ref]'s session while they have the floor and speak; null otherwise, and always with
 * «Show the transcript while I speak» off ([showLiveTranscript]): then nothing shows until the message is sent.
 */
fun VoiceUiState.spoken(ref: SessionRef, showLiveTranscript: Boolean): Spoken? {
    if (!showLiveTranscript || !showsControls || session != ref) return null
    if (state != VoiceState.Capturing && state != VoiceState.Transcribing) return null
    val text = partial?.takeIf { it.isNotBlank() }
    return Spoken(text = text, wave = text == null, transcribing = state == VoiceState.Transcribing)
}
