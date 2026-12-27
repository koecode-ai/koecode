// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.R
import ai.koecode.android.settings.VoicePreferences
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.receiveAsFlow
import ai.koecode.android.settings.VoiceSettingsEditor
import ai.koecode.android.voice.ModelState
import ai.koecode.android.voice.RecognizerSetup
import ai.koecode.android.voice.VoiceSpeech
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import ai.koecode.voice.recognition.effectiveRecognizer
import ai.koecode.voice.speech.TtsVoice
import ai.koecode.voice.tone.ToneVolume
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.transformLatest
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** What Settings › Conversation shows ([VoiceSettingsViewModel.state]). */
data class VoiceSettingsState(
    val preferences: VoicePreferences = VoicePreferences(),
    /** The language of the recognizer and the TTS: the one chosen, or the device's. */
    val locale: Locale = Locale.getDefault(),
    /** Every installed voice, or null while the engine lists them («Cargando voces…»). */
    val allVoices: List<TtsVoice>? = null,
    /** «Probar voz» is speaking. */
    val speaking: Boolean = false,
    /** «Probar la voz de Koe» is speaking. */
    val koeSpeaking: Boolean = false,
    /** What each recognizer lacks for [locale], or null while it is checked. */
    val availability: Map<RecognizerChoice, RecognizerAvailability>? = null,
    val parakeet: ModelState = ModelState.Absent(),
) {
    /** The languages to choose from: those with a voice installed, and the current one, by name. */
    val languages: List<Locale>
        get() = ((allVoices.orEmpty().map { it.locale }) + locale)
            .distinctBy { it.toLanguageTag() }
            .sortedBy { it.getDisplayName(Locale.getDefault()).lowercase(Locale.getDefault()) }

    /** The voices of [locale] (or of its language, when its country has none), best first (offline, then quality, as on the iPhone). */
    val voices: List<TtsVoice> get() = TtsVoice.of(allVoices.orEmpty(), locale)

    /** «Por defecto» speaks without the network: there is a local voice for [locale] ([TtsVoice.speaking]). */
    val defaultIsLocal: Boolean get() = voices.any { !it.requiresNetwork }

    /** The letters that tell [voices] apart («Voz A»), the same for a voice's local and network delivery. */
    val voiceLetters: Map<String, String> get() = TtsVoice.letters(voices)

    /** The voice in use: the one chosen if it is still installed for [locale], or the engine's default (null). */
    val voice: TtsVoice? get() = voices.firstOrNull { it.id == preferences.voiceId }

    /** Koe's own voice if it is still installed for [locale]; null: «the same as the general one». */
    val koeVoice: TtsVoice? get() = voices.firstOrNull { it.id == preferences.koeVoiceId }

    val canRecognize: Boolean get() = resolution is RecognizerResolution.Use

    /** The recognizer voice mode would use, and whether it is not the chosen one; null while checking. */
    val resolution: RecognizerResolution?
        get() = availability?.let { effectiveRecognizer(preferences.recognizer, it) }
}

/** Which «Probar voz» speaks. */
private enum class VoiceTest { General, Koe }

/**
 * Settings › Conversation (iPhone: `SharedConversationSettingsView`): the language shared by the
 * recognizer and the TTS, the voice ordered by quality, the speed and «Probar voz», Koe's voice and its own
 * test, the tones and their three volumes, the silence, the behaviour switches (stopping when the headphones go, auto-activation, handoff, reading on return, the tone of another session),
 * and the recognizer (Android only): the system's with its language pack, or Parakeet with its download. Every change is stored at once and voice reads it at once.
 *
 * Nothing here builds voice until the screen asks for it: [speech] and [recognizers] reach voice lazily.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class VoiceSettingsViewModel(
    preferences: StateFlow<VoicePreferences>,
    private val editor: VoiceSettingsEditor,
    private val speech: VoiceSpeech,
    private val recognizers: RecognizerSetup,
    private val defaultLocale: () -> Locale = Locale::getDefault,
) : ViewModel() {
    private val errors = Channel<Int>(Channel.CONFLATED)
    val failures = errors.receiveAsFlow()

    private val voices = MutableStateFlow<List<TtsVoice>?>(null)
    private val speaking = MutableStateFlow<VoiceTest?>(null)
    private val refreshes = MutableStateFlow(0)
    private var testJob: Job? = null

    private val locale: StateFlow<Locale> = preferences
        .map { it.locale(defaultLocale()) }
        .distinctUntilChanged()
        .stateIn(viewModelScope, SharingStarted.Eagerly, preferences.value.locale(defaultLocale()))

    /** Parakeet's model, followed as it downloads. */
    private val parakeet: StateFlow<ModelState> get() = recognizers.parakeetModel

    /**
     * What each recognizer lacks, asked again when the language changes, when Parakeet's model comes or goes,
     * and on [refresh] (back from the system's language pack dialog).
     */
    private val availability: StateFlow<Map<RecognizerChoice, RecognizerAvailability>?> =
        combine(locale, parakeet.map { it is ModelState.Installed }.distinctUntilChanged(), refreshes) { locale, _, _ -> locale }
            .transformLatest { language ->
                emit(null)
                emit(recognizers.availability(language))
            }
            .stateIn(viewModelScope, SharingStarted.Eagerly, null)

    val state: StateFlow<VoiceSettingsState> = combine(
        combine(preferences, locale, voices) { prefs, locale, voices -> Triple(prefs, locale, voices) },
        speaking,
        availability,
        parakeet,
    ) { (prefs, locale, voices), speaking, availability, parakeet ->
        VoiceSettingsState(
            preferences = prefs,
            locale = locale,
            allVoices = voices,
            speaking = speaking == VoiceTest.General,
            koeSpeaking = speaking == VoiceTest.Koe,
            availability = availability,
            parakeet = parakeet,
        )
    }.stateIn(viewModelScope, SharingStarted.Eagerly, VoiceSettingsState(preferences.value, locale.value))

    init {
        viewModelScope.launch {
            // An engine that cannot list them shows none: the default voice still speaks.
            voices.value = try {
                speech.voices()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                emptyList()
            }
        }
    }

    /** The space Parakeet's model takes once installed. */
    val parakeetSizeBytes: Long get() = recognizers.parakeetSizeBytes

    /** Asks the recognizers again (the screen is back, maybe from the system's language pack dialog). */
    fun refresh() {
        refreshes.value++
    }

    fun setLanguage(locale: Locale) = edit { setVoiceLanguage(locale.toLanguageTag()) }

    /** [voice] null: the engine's default for the language. */
    fun setVoice(voice: TtsVoice?) = edit { setVoiceId(voice?.id) }

    fun setSpeed(speed: Float) = edit { setVoiceSpeed(speed) }

    fun setTonesEnabled(enabled: Boolean) = edit { setTonesEnabled(enabled) }

    fun setVolume(kind: ToneVolume, volume: Float) = edit { setToneVolume(kind, volume) }

    fun setSilence(seconds: Double) = edit { setSilence(seconds) }

    fun setStopOnHeadphonesLost(stop: Boolean) = edit { setStopOnHeadphonesLost(stop) }

    fun setRecognizer(choice: RecognizerChoice) = edit { setRecognizer(choice) }

    /** [voice] null: the same as the general one. */
    fun setKoeVoice(voice: TtsVoice?) = edit { setKoeVoiceId(voice?.id) }

    fun setAutoActivate(on: Boolean) = edit { setAutoActivate(on) }

    fun setHandoff(on: Boolean) = edit { setHandoff(on) }

    fun setReadOnEnter(on: Boolean) = edit { setReadOnEnter(on) }

    fun setShowLiveTranscript(on: Boolean) = edit { setShowLiveTranscript(on) }

    fun setSessionDoneTone(on: Boolean) = edit { setSessionDoneTone(on) }

    /**
     * «Probar voz»: the test phrase of the language with the voice and speed chosen; tapped while it speaks,
     * it stops (the iPhone's button turns into «Detener»).
     */
    fun testVoice() = test(VoiceTest.General)

    /** «Probar la voz de Koe»: as [testVoice], with the voice Koe's session speaks with. */
    fun testKoeVoice() = test(VoiceTest.Koe)

    /** Speaks [which] test; a tap while a test speaks stops it (and starts the other one, if it was the other's button). */
    private fun test(which: VoiceTest) {
        val running = testJob?.takeIf { it.isActive }
        if (running != null) {
            val was = speaking.value
            running.cancel()
            if (was == which) return
        }
        val current = state.value
        val settings = when (which) {
            VoiceTest.General -> current.preferences.speech(current.locale)
            VoiceTest.Koe -> current.preferences.koeSpeech(current.locale)
        }
        testJob = viewModelScope.launch {
            speaking.value = which
            try {
                speech.say(speech.testPhrase(current.locale), settings)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                errors.trySend(R.string.voice_error)
            } finally {
                if (speaking.value == which) speaking.value = null
            }
        }
    }

    /** Opens the system's download of the language's pack (its own dialog). */
    fun downloadLanguagePack() {
        viewModelScope.launch {
            if (!recognizers.requestLanguagePack(locale.value)) errors.trySend(R.string.voice_recognizer_pack_failed)
            refresh()
        }
    }

    fun downloadParakeet(allowMetered: Boolean) = recognizers.downloadParakeet(allowMetered)

    fun cancelParakeet() = recognizers.cancelParakeet()

    fun deleteParakeet() {
        viewModelScope.launch {
            recognizers.deleteParakeet()
            if (parakeet.value is ModelState.Installed) errors.trySend(R.string.parakeet_delete_failed)
        }
    }

    private fun edit(change: suspend VoiceSettingsEditor.() -> Unit) {
        viewModelScope.launch {
            try {
                editor.change()
            } catch (_: java.io.IOException) {
                errors.trySend(R.string.voice_settings_save_failed)
            }
        }
    }
}
