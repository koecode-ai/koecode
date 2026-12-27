// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.tone.ToneSettings
import ai.koecode.voice.tone.ToneVolume
import java.util.Locale

/**
 * The voice settings the user chooses (Settings › Voice; iPhone: `SharedConversationSettingsView` and the
 * `CloudSettingsService` keys it binds), as [AppSettings.voice] stores them. Every value is already in its
 * range: [AppSettings] clamps what it reads.
 */
data class VoicePreferences(
    /** The language of the recognizer and the TTS (a BCP 47 tag), or null for the device's (Koe's voice too). */
    val languageTag: String? = null,
    /** The TTS voice ([ai.koecode.voice.speech.TtsVoice.id]), or null for the engine's default for the language. */
    val voiceId: String? = null,
    /** [SpeechSettings.MIN_SPEED]–[SpeechSettings.MAX_SPEED]. */
    val speed: Float = SpeechSettings.DEFAULT_SPEED,
    /** The tones' switch and volumes. */
    val tones: ToneSettings = ToneSettings(),
    /** The silence that ends an utterance, [VadConfig.USER_SILENCE_MIN_SEC]–[VadConfig.USER_SILENCE_MAX_SEC]. */
    val silenceSec: Double = VadConfig.USER_SILENCE_DEFAULT_SEC,
    /** Stop voice when the Bluetooth headphones go with no handover (on by default, as on the iPhone). */
    val stopOnHeadphonesLost: Boolean = true,
    val recognizer: RecognizerChoice = RecognizerChoice.DEFAULT,
    /** Start voice once for the session shown at launch, on this device only. */
    val autoActivate: Boolean = false,
    /** Only one device holds voice: turning it on here turns it off in the others, and the other way round. */
    val handoff: Boolean = true,
    /** Back in a session with voice on, its last reply not heard yet is read aloud. */
    val readOnEnter: Boolean = true,
    /** What the user says shows while they speak, before it is sent ([ai.koecode.android.feature.voice.spoken]). */
    val showLiveTranscript: Boolean = true,
    /** A tone when another session ends its turn while voice is on. */
    val sessionDoneTone: Boolean = true,
    /** Koe's own TTS voice, or null for «the same as the general one» ([voiceId]). */
    val koeVoiceId: String? = null,
) {
    /** The language: the one chosen, or [default] (the device's) when none is or the tag is not a language. */
    fun locale(default: Locale = Locale.getDefault()): Locale =
        languageTag?.let(Locale::forLanguageTag)?.takeIf { it.language.isNotEmpty() } ?: default

    fun speech(default: Locale = Locale.getDefault()): SpeechSettings = SpeechSettings(locale(default), voiceId, speed)

    /** How Koe's session speaks: with [koeVoiceId], or the general voice when it is null. */
    fun koeSpeech(default: Locale = Locale.getDefault()): SpeechSettings =
        SpeechSettings(locale(default), koeVoiceId ?: voiceId, speed)
}

/** How Settings › Conversation changes the [VoicePreferences] ([AppSettings] stores them). */
interface VoiceSettingsEditor {
    /** The voice language ([tag] null: the device's); each locale remembers both voices. */
    suspend fun setVoiceLanguage(tag: String?)

    /** The TTS voice ([id] null: the engine's default for the language). */
    suspend fun setVoiceId(id: String?)

    suspend fun setVoiceSpeed(speed: Float)

    suspend fun setTonesEnabled(enabled: Boolean)

    suspend fun setToneVolume(kind: ToneVolume, volume: Float)

    suspend fun setSilence(seconds: Double)

    suspend fun setStopOnHeadphonesLost(stop: Boolean)

    suspend fun setRecognizer(choice: RecognizerChoice)

    /** Koe's TTS voice ([id] null: the same as the general one). */
    suspend fun setKoeVoiceId(id: String?)

    suspend fun setAutoActivate(on: Boolean)

    suspend fun setHandoff(on: Boolean)

    suspend fun setReadOnEnter(on: Boolean)

    suspend fun setShowLiveTranscript(on: Boolean)

    suspend fun setSessionDoneTone(on: Boolean)
}
