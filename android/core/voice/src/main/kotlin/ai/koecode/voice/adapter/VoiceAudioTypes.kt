// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import ai.koecode.voice.recognition.RecognizerSelection
import ai.koecode.voice.route.AudioRouteFailureMessage
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.tone.ToneSettings
import java.util.Locale

/**
 * The user's voice settings the adapter reads (iPhone: `CloudSettingsService` and
 * `VoiceServicesContainer.applyVoiceSettings`). Read again at each use, from any thread, so a change
 * applies from the next utterance, sentence or tone.
 */
data class VoiceAudioSettings(
    /** The language of the recognizer and the TTS (iPhone: `SpeechLocaleResolver`). */
    val locale: Locale = Locale.getDefault(),
    val recognizer: RecognizerChoice = RecognizerChoice.DEFAULT,
    /** The grace period of normal listening, clamped to 0.5–3.0 s ([VadConfig.normal]). */
    val userSilenceSec: Double = VadConfig.USER_SILENCE_DEFAULT_SEC,
    /** Voice, speed; its locale should be [locale]. */
    val speech: SpeechSettings = SpeechSettings(locale),
    val tones: ToneSettings = ToneSettings(),
    /** Stop voice when the Bluetooth headphones go with no handover (on by default, as on the iPhone). */
    val stopVoiceOnHeadphonesLost: Boolean = true,
    /** The words a permission answer is biased towards («sí», «no», «siempre»… of [locale]). */
    val permissionPhrases: List<String> = emptyList(),
)

/**
 * A failure the adapter reports to a voice machine. It knows no strings: the app's `describe` turns each
 * into the localized text the event carries (`InitializationFailed`, `TranscriptionFailed`,
 * `AudioRecoveryFailed`).
 */
sealed interface VoiceAudioFailure {
    /** A stable identifier for the logs and the default text. */
    val code: String

    /** Neither recognizer can run: [resolution] says what each one lacks. */
    data class NoRecognizer(val resolution: RecognizerResolution.NoRecognizer) : VoiceAudioFailure {
        override val code get() = "no_recognizer"
    }

    /** The recognizer chosen could not get ready. */
    data class RecognizerFailed(val detail: String) : VoiceAudioFailure {
        override val code get() = "recognizer_failed"
    }

    /** The VAD could not load. */
    data class VadFailed(val detail: String) : VoiceAudioFailure {
        override val code get() = "vad_failed"
    }

    /** No result came for an utterance in time (Swift's state watchdog, 20 s in transcribing). */
    data object TranscriptionTimeout : VoiceAudioFailure {
        override val code get() = "transcription_timeout"
    }

    /**
     * The recognizer gave no text for an utterance ([detail]: its own words, «empty transcription», «NO_MATCH»…,
     * for the logs only: the user sees the app's localized text, never these).
     */
    data class TranscriptionFailed(val detail: String) : VoiceAudioFailure {
        override val code get() = "transcription_failed"
    }

    /** The route machine gave up ([AudioRouteFailureMessage]). */
    data class Route(val message: AudioRouteFailureMessage) : VoiceAudioFailure {
        override val code get() = message.rawValue
    }
}

/**
 * What the adapter tells the interface, on the voice thread (the app's voice mode shows it). Every method
 * has an empty default.
 */
interface VoiceAudioListener {
    /** The recognizer picked when voice starts, or none ([RecognizerSelection.recognizer] null). */
    fun onRecognizerSelected(selection: RecognizerSelection) {}

    /** The text of the utterance being transcribed, so far. */
    fun onPartialTranscription(text: String) {}

    /** How loud the mic is now, 0–1 ([ai.koecode.voice.audio.InputLevelMeter]), about every 100 ms while capturing (the meter). */
    fun onInputLevel(level: Float) {}

    /** The mic delivers only zeros (muted at the source) with the permission granted, or hears again. */
    fun onHearingSilenceChanged(silent: Boolean) {}

    /** The headphones went with no handover and the setting stops voice: the adapter already turned the active machine off. */
    fun onHeadphonesLost() {}

    /** The playback gate made the VAD deaf or let it hear again (for the debug log). */
    fun onGate(transition: PlaybackGate.Transition) {}
}
