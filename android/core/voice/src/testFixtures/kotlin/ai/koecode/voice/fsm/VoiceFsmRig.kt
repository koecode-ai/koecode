// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.audio.PcmClip

/**
 * A [VoiceController] wired as in the `setUp` of Swift's `VoiceFSMTests`: enabled, with a
 * [RecordingVoiceEffects] as its handler and a session snapshot the test changes by hand (Swift's
 * `AppState`, whose mutes the caller changes before sending the event). It also carries the helpers of
 * that file, ported once, and the event sequences its tests repeat to reach each state.
 */
class VoiceFsmRig {
    /** What the table reads from the app: no active session, the mutes as the test leaves them. */
    var session: VoiceSessionSnapshot = VoiceSessionSnapshot.None

    val recorder = RecordingVoiceEffects()

    /** What the machine reported of each event so far: from, to (null when ignored) and the event. */
    val traced = mutableListOf<Triple<VoiceState, VoiceState?, VoiceEvent>>()

    val controller = VoiceController(session = { session }, handler = recorder) { from, to, event -> traced += Triple(from, to, event) }
        .apply { isEnabled = true }

    val state: VoiceState get() = controller.state.value

    val context: VoiceContext get() = controller.context.value

    /** The effects run so far (Swift's `mockDelegate.executedEffects`); [clearEffects] empties it. */
    val effects: List<VoiceEffect> get() = recorder.executedEffects

    /** The texts read aloud so far (Swift's `spokenTexts()`). */
    val spokenTexts: List<String> get() = recorder.spokenTexts

    /** The global mic mute, changed with no event (Swift's `appState.isMicMuted`). */
    var isMicMuted: Boolean
        get() = session.isMicMuted
        set(value) { session = session.copy(isMicMuted = value) }

    /** The global speaker mute, changed with no event (Swift's `appState.isSpeakerMuted = …`). */
    var isSpeakerMuted: Boolean
        get() = session.isSpeakerMuted
        set(value) { session = session.copy(isSpeakerMuted = value) }

    /** A call takes the audio, or gives it back, as the adapter tells it: the snapshot first, then the event. */
    fun interruptAudio(): Boolean {
        session = session.copy(isAudioInterrupted = true)
        return send(VoiceEvent.AudioInterrupted)
    }

    fun recoverAudio(): Boolean {
        session = session.copy(isAudioInterrupted = false)
        return send(VoiceEvent.AudioRecovered)
    }

    fun send(event: VoiceEvent): Boolean = controller.send(event)

    fun clearEffects() = recorder.executedEffects.clear()

    /** Toggles the mic as the voice adapter does: the global mute first, then the event. */
    fun toggleMicMute(): Boolean {
        isMicMuted = !isMicMuted
        return send(VoiceEvent.UserToggledMute)
    }

    /** Sets the speaker mute as the caller does: the global mute first, then the event. */
    fun toggleSpeakerMute(muted: Boolean): Boolean {
        isSpeakerMuted = muted
        return send(VoiceEvent.UserToggledSpeakerMute(muted))
    }

    /** Activate, services ready, ready tone done. */
    fun goToListeningReady() {
        send(VoiceEvent.UserActivatedVoice)
        send(VoiceEvent.ServicesReady)
        send(VoiceEvent.ReadyToneCompleted)
    }

    /** [goToListeningReady], then the user starts speaking. */
    fun goToCapturing() {
        goToListeningReady()
        send(VoiceEvent.SpeechStarted)
    }

    /** [goToCapturing], then the user stops speaking (an empty utterance, as Swift's `audioSamples: []`). */
    fun goToTranscribing() {
        goToCapturing()
        send(speechEnded())
    }

    /** [goToTranscribing], then [transcription] comes back and is sent. */
    fun goToWaitingForAgent(transcription: String = "test") {
        goToTranscribing()
        send(VoiceEvent.TranscriptionCompleted(transcription))
    }

    /** [goToWaitingForAgent], then [response] arrives and TTS starts reading it. */
    fun goToSpeaking(response: String = "respuesta") {
        goToWaitingForAgent()
        send(VoiceEvent.AgentResponseReceived(response))
        send(VoiceEvent.TtsStartedSpeaking)
    }

    /**
     * Takes the machine to awaitingPermission through the whole flow: listeningReady → speaking (the
     * prompt) → TTS done → ready tone → awaitingPermission. Returns whether it got there.
     */
    fun goToAwaitingPermission(tool: String): Boolean {
        goToListeningReady()
        send(permission(tool))
        // speaking: TTS reading the prompt.
        send(VoiceEvent.TtsFinishedSpeaking)
        // speaking: the ready tone playing.
        send(VoiceEvent.ReadyToneCompleted)
        // awaitingPermission: VAD on.
        return state == VoiceState.AwaitingPermission
    }

    /** A background turn (a task notification) that ends with [final]. */
    fun runBackgroundTurn(intermediate: String = "Voy a mirarlo", final: String) {
        send(VoiceEvent.BackgroundTurnStarted)
        send(VoiceEvent.AgentProcessingStarted)
        send(VoiceEvent.ToolStarted("Read"))
        send(VoiceEvent.AgentResponseReceived(intermediate))
        send(VoiceEvent.AgentResponseReceived(final))
        send(VoiceEvent.AgentProcessingFinished)
    }

    companion object {
        /** The end of an utterance with [samples] (Swift's `.speechEnded(audioSamples:)`). */
        fun speechEnded(vararg samples: Short): VoiceEvent = VoiceEvent.SpeechEnded(PcmClip(samples))

        /** The agent asks permission for [tool], with no message and "always allow" offered. */
        fun permission(tool: String): VoiceEvent =
            VoiceEvent.AgentRequestedPermission(tool, message = null, allowAlways = true)
    }
}
