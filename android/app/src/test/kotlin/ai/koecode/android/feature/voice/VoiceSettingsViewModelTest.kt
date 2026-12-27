// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.settings.VoicePreferences
import ai.koecode.android.settings.VoiceSettingsEditor
import ai.koecode.android.voice.ModelState
import ai.koecode.android.voice.RecognizerSetup
import ai.koecode.android.voice.VoiceSpeech
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerAvailability.NeedsLanguagePack
import ai.koecode.voice.recognition.RecognizerAvailability.NeedsModel
import ai.koecode.voice.recognition.RecognizerAvailability.Ready
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TtsVoice
import ai.koecode.voice.tone.ToneSettings
import ai.koecode.voice.tone.ToneVolume
import java.io.File
import java.util.Locale
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Settings › Conversation's model: the choices stored, the voices of the language, «Probar voz» and the recognizer. */
@OptIn(ExperimentalCoroutinesApi::class)
class VoiceSettingsViewModelTest {
    @get:Rule
    val mainDispatcher = MainDispatcherRule()

    private val es = Locale.forLanguageTag("es-ES")
    private val mx = Locale.forLanguageTag("es-MX")
    private val us = Locale.US

    private val esNetwork = TtsVoice("es-net", "es-net", es, quality = 500, requiresNetwork = true)
    private val esLow = TtsVoice("es-low", "es-low", es, quality = 200, requiresNetwork = false)
    private val esHigh = TtsVoice("es-high", "es-high", es, quality = 400, requiresNetwork = false)
    private val mxVoice = TtsVoice("mx", "mx", mx, quality = 300, requiresNetwork = false)
    private val usVoice = TtsVoice("us", "us", us, quality = 300, requiresNetwork = false)

    private val preferences = MutableStateFlow(VoicePreferences())
    private val editor = FakeEditor(preferences)
    private val speech = FakeSpeech(listOf(esNetwork, esLow, usVoice, esHigh, mxVoice))
    private val recognizers = FakeRecognizers()

    private val viewModel by lazy { VoiceSettingsViewModel(preferences, editor, speech, recognizers, defaultLocale = { us }) }

    @Test
    fun `the language is the device's until one is chosen, and a new language starts with its default voice`() {
        assertEquals(us, viewModel.state.value.locale)
        preferences.value = VoicePreferences(voiceId = "us")
        viewModel.setLanguage(es)
        assertEquals("es-ES", preferences.value.languageTag)
        assertNull(preferences.value.voiceId)
        assertEquals(es, viewModel.state.value.locale)
    }

    @Test
    fun `the languages are those with a voice, and the voices of the language come best first`() {
        preferences.value = VoicePreferences(languageTag = "es-ES")
        val state = viewModel.state.value
        assertEquals(setOf(es, mx, us), state.languages.toSet())
        // Offline first, then quality: the iPhone's order plus our «no cloud» rule.
        assertEquals(listOf(esHigh, esLow, esNetwork), state.voices)
        assertNull(state.voice)
        viewModel.setVoice(esLow)
        assertEquals(esLow, viewModel.state.value.voice)
        viewModel.setVoice(null)
        assertNull(preferences.value.voiceId)
    }

    @Test
    fun `a language with no voice installed is still listed when it is the current one`() {
        preferences.value = VoicePreferences(languageTag = "de-DE")
        assertTrue(Locale.GERMANY in viewModel.state.value.languages)
        assertEquals(emptyList<TtsVoice>(), viewModel.state.value.voices)
    }

    @Test
    fun `every choice is stored`() {
        viewModel.setSpeed(1.3f)
        viewModel.setTonesEnabled(false)
        viewModel.setVolume(ToneVolume.Tool, 0.4f)
        viewModel.setSilence(2.5)
        viewModel.setStopOnHeadphonesLost(false)
        viewModel.setRecognizer(RecognizerChoice.Parakeet)
        viewModel.setAutoActivate(true)
        viewModel.setHandoff(false)
        viewModel.setReadOnEnter(false)
        viewModel.setShowLiveTranscript(false)
        viewModel.setSessionDoneTone(false)
        viewModel.setKoeVoice(esLow)
        assertEquals(
            VoicePreferences(
                speed = 1.3f,
                tones = ToneSettings(enabled = false, toolVolume = 0.4f),
                silenceSec = 2.5,
                stopOnHeadphonesLost = false,
                recognizer = RecognizerChoice.Parakeet,
                autoActivate = true,
                handoff = false,
                readOnEnter = false,
                showLiveTranscript = false,
                sessionDoneTone = false,
                koeVoiceId = "es-low",
            ),
            preferences.value,
        )
    }

    @Test
    fun `probar voz says the test phrase with the voice and speed chosen, and a second tap stops it`() {
        preferences.value = VoicePreferences(languageTag = "es-ES", voiceId = "es-high", speed = 1.5f)
        viewModel.testVoice()
        assertTrue(viewModel.state.value.speaking)
        assertEquals("test es-ES" to SpeechSettings(es, "es-high", 1.5f), speech.said.single())
        viewModel.testVoice()
        assertFalse(viewModel.state.value.speaking)
        assertTrue(speech.cancelled)

        viewModel.testVoice()
        speech.finish()
        assertFalse(viewModel.state.value.speaking)
        assertEquals(2, speech.said.size)
    }

    @Test
    fun `koe's voice is the general one until one is chosen, and its test speaks with it`() {
        preferences.value = VoicePreferences(languageTag = "es-ES", voiceId = "es-high", speed = 1.5f)
        assertNull(viewModel.state.value.koeVoice)
        viewModel.testKoeVoice()
        assertTrue(viewModel.state.value.koeSpeaking)
        assertFalse(viewModel.state.value.speaking)
        assertEquals("test es-ES" to SpeechSettings(es, "es-high", 1.5f), speech.said.last())
        speech.finish()
        assertFalse(viewModel.state.value.koeSpeaking)

        preferences.value = preferences.value.copy(koeVoiceId = "es-low")
        assertEquals("es-low", viewModel.state.value.koeVoice?.id)
        viewModel.testKoeVoice()
        assertEquals("test es-ES" to SpeechSettings(es, "es-low", 1.5f), speech.said.last())
        // The general test while Koe's speaks: Koe's stops, the general one speaks.
        viewModel.testVoice()
        assertTrue(speech.cancelled)
        assertTrue(viewModel.state.value.speaking)
        assertFalse(viewModel.state.value.koeSpeaking)
        assertEquals("test es-ES" to SpeechSettings(es, "es-high", 1.5f), speech.said.last())
    }

    @Test
    fun `the system recognizer is the default, and Parakeet without its model falls back to it with a note`() {
        recognizers.answer = mapOf(RecognizerChoice.System to Ready, RecognizerChoice.Parakeet to NeedsModel)
        assertEquals(RecognizerResolution.Use(RecognizerChoice.System, isFallback = false), viewModel.state.value.resolution)
        viewModel.setRecognizer(RecognizerChoice.Parakeet)
        assertEquals(RecognizerResolution.Use(RecognizerChoice.System, isFallback = true), viewModel.state.value.resolution)
    }

    @Test
    fun `the language pack is asked for in the language, and the recognizers are asked again on return`() {
        preferences.value = VoicePreferences(languageTag = "es-ES")
        recognizers.answer = mapOf(RecognizerChoice.System to NeedsLanguagePack, RecognizerChoice.Parakeet to NeedsModel)
        assertTrue(viewModel.state.value.resolution is RecognizerResolution.NoRecognizer)
        viewModel.downloadLanguagePack()
        assertEquals(listOf(es), recognizers.packs)

        recognizers.answer = mapOf(RecognizerChoice.System to Ready, RecognizerChoice.Parakeet to NeedsModel)
        val asked = recognizers.asked.size
        viewModel.refresh()
        assertEquals(asked + 1, recognizers.asked.size)
        assertEquals(RecognizerResolution.Use(RecognizerChoice.System, isFallback = false), viewModel.state.value.resolution)
    }

    @Test
    fun `parakeet's download, cancel and delete go to its store, and its model ready makes it usable`() {
        preferences.value = VoicePreferences(languageTag = "es-ES", recognizer = RecognizerChoice.Parakeet)
        recognizers.answer = mapOf(RecognizerChoice.System to Ready, RecognizerChoice.Parakeet to NeedsModel)
        assertEquals(RecognizerResolution.Use(RecognizerChoice.System, isFallback = true), viewModel.state.value.resolution)

        viewModel.downloadParakeet(allowMetered = false)
        recognizers.model.value = ModelState.Downloading(bytes = 10, totalBytes = 100)
        assertEquals(ModelState.Downloading(10, 100), viewModel.state.value.parakeet)
        viewModel.cancelParakeet()
        viewModel.downloadParakeet(allowMetered = true)

        recognizers.answer = mapOf(RecognizerChoice.System to Ready, RecognizerChoice.Parakeet to Ready)
        recognizers.model.value = ModelState.Installed(File("model"))
        assertEquals(RecognizerResolution.Use(RecognizerChoice.Parakeet, isFallback = false), viewModel.state.value.resolution)

        viewModel.deleteParakeet()
        assertEquals(listOf("download", "cancel", "download_metered", "delete"), recognizers.calls)
        assertEquals(670L, viewModel.parakeetSizeBytes)
    }

    @Test
    fun inputRequiresEitherRecognizerAndFollowsTheInstalledModel() {
        recognizers.answer = mapOf(RecognizerChoice.System to NeedsLanguagePack, RecognizerChoice.Parakeet to NeedsModel)
        assertFalse(viewModel.state.value.canRecognize)
        recognizers.answer = mapOf(RecognizerChoice.System to NeedsLanguagePack, RecognizerChoice.Parakeet to Ready)
        recognizers.model.value = ModelState.Installed(File("model"))
        assertTrue(viewModel.state.value.canRecognize)
        assertEquals(RecognizerResolution.Use(RecognizerChoice.Parakeet, isFallback = true), viewModel.state.value.resolution)
        recognizers.answer = mapOf(RecognizerChoice.System to NeedsLanguagePack, RecognizerChoice.Parakeet to NeedsModel)
        recognizers.model.value = ModelState.Absent()
        assertFalse(viewModel.state.value.canRecognize)
    }

    @Test
    fun `the voices still loading show none yet`() {
        val slow = FakeSpeech(emptyList(), hold = true)
        val viewModel = VoiceSettingsViewModel(preferences, editor, slow, recognizers, defaultLocale = { us })
        assertNull(viewModel.state.value.allVoices)
        slow.voicesReady.complete(listOf(usVoice))
        assertEquals(listOf(usVoice), viewModel.state.value.voices)
    }

    private class FakeEditor(private val preferences: MutableStateFlow<VoicePreferences>) : VoiceSettingsEditor {
        override suspend fun setVoiceLanguage(tag: String?) = preferences.update { it.copy(languageTag = tag, voiceId = null, koeVoiceId = null) }
        override suspend fun setVoiceId(id: String?) = preferences.update { it.copy(voiceId = id) }
        override suspend fun setVoiceSpeed(speed: Float) = preferences.update { it.copy(speed = speed) }
        override suspend fun setTonesEnabled(enabled: Boolean) = preferences.update { it.copy(tones = it.tones.withEnabled(enabled)) }
        override suspend fun setToneVolume(kind: ToneVolume, volume: Float) = preferences.update { it.copy(tones = it.tones.with(kind, volume)) }
        override suspend fun setSilence(seconds: Double) = preferences.update { it.copy(silenceSec = seconds) }
        override suspend fun setStopOnHeadphonesLost(stop: Boolean) = preferences.update { it.copy(stopOnHeadphonesLost = stop) }
        override suspend fun setRecognizer(choice: RecognizerChoice) = preferences.update { it.copy(recognizer = choice) }
        override suspend fun setKoeVoiceId(id: String?) = preferences.update { it.copy(koeVoiceId = id) }
        override suspend fun setAutoActivate(on: Boolean) = preferences.update { it.copy(autoActivate = on) }
        override suspend fun setHandoff(on: Boolean) = preferences.update { it.copy(handoff = on) }
        override suspend fun setReadOnEnter(on: Boolean) = preferences.update { it.copy(readOnEnter = on) }
        override suspend fun setShowLiveTranscript(on: Boolean) = preferences.update { it.copy(showLiveTranscript = on) }
        override suspend fun setSessionDoneTone(on: Boolean) = preferences.update { it.copy(sessionDoneTone = on) }
    }

    private class FakeSpeech(voices: List<TtsVoice>, hold: Boolean = false) : VoiceSpeech {
        val voicesReady = CompletableDeferred<List<TtsVoice>>().apply { if (!hold) complete(voices) }
        val said = mutableListOf<Pair<String, SpeechSettings>>()
        var cancelled = false
        private var speaking: CompletableDeferred<Unit>? = null

        override suspend fun voices(): List<TtsVoice> = voicesReady.await()

        override suspend fun say(text: String, settings: SpeechSettings) {
            said += text to settings
            val done = CompletableDeferred<Unit>().also { speaking = it }
            try {
                done.await()
            } catch (e: kotlinx.coroutines.CancellationException) {
                cancelled = true
                throw e
            }
        }

        fun finish() {
            speaking?.complete(Unit)
        }

        override fun testPhrase(locale: Locale): String = "test ${locale.toLanguageTag()}"
    }

    private class FakeRecognizers : RecognizerSetup {
        var answer: Map<RecognizerChoice, RecognizerAvailability> = mapOf(RecognizerChoice.System to Ready, RecognizerChoice.Parakeet to NeedsModel)
        val asked = mutableListOf<Locale>()
        val packs = mutableListOf<Locale>()
        val calls = mutableListOf<String>()
        val model = MutableStateFlow<ModelState>(ModelState.Absent())

        override suspend fun availability(locale: Locale): Map<RecognizerChoice, RecognizerAvailability> {
            asked += locale
            return answer
        }

        override suspend fun requestLanguagePack(locale: Locale): Boolean {
            packs += locale
            return true
        }

        override val parakeetModel: StateFlow<ModelState> = model
        override val parakeetSizeBytes: Long = 670
        override fun downloadParakeet(allowMetered: Boolean) {
            calls += if (allowMetered) "download_metered" else "download"
        }

        override fun cancelParakeet() {
            calls += "cancel"
        }

        override suspend fun deleteParakeet() {
            calls += "delete"
            model.value = ModelState.Absent()
        }
    }
}
