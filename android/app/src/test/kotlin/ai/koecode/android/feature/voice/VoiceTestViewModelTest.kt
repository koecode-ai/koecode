// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.held
import ai.koecode.android.voice.MicUnavailableException
import ai.koecode.android.voice.ModelState
import ai.koecode.android.voice.RecognizerSetup
import ai.koecode.android.voice.VoiceTrial
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import androidx.lifecycle.ViewModelStore
import java.io.File
import java.util.Locale
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The voice test's model: the permission, the recognizer offered when missing, one phrase heard, shown, read back. */
@OptIn(ExperimentalCoroutinesApi::class)
class VoiceTestViewModelTest {
    @get:Rule
    val mainDispatcher = MainDispatcherRule()

    private val trial = FakeTrial()
    private val recognizers = FakeSetup()
    private val store = ViewModelStore()
    private val viewModel by lazy { store.held { VoiceTestViewModel(trial, recognizers) } }

    private val noRecognizer = RecognizerResolution.NoRecognizer(
        mapOf(RecognizerChoice.System to RecognizerAvailability.NeedsLanguagePack, RecognizerChoice.Parakeet to RecognizerAvailability.NeedsModel),
    )

    @Test
    fun `with the permission it gets ready step by step, voice mode stopped first`() {
        viewModel.start()
        assertEquals(VoiceTestPhase.Ready, viewModel.phase.value)
        assertEquals(listOf("stop voice mode", "detector", "recognizer", "speech"), trial.calls)
    }

    @Test
    fun `without the permission Android is asked, and a denial is said`() {
        trial.permission = false
        viewModel.start()
        assertEquals(VoiceTestPhase.NeedsMic, viewModel.phase.value)
        viewModel.micAnswered(false)
        viewModel.resumeAfterSettings()
        assertEquals(VoiceTestPhase.MicDenied, viewModel.phase.value)
        trial.permission = true
        viewModel.resumeAfterSettings()
        assertEquals(VoiceTestPhase.Ready, viewModel.phase.value)
    }

    @Test
    fun `no recognizer offers the language pack or Parakeet, and Parakeet downloaded goes on`() {
        trial.resolution = noRecognizer
        viewModel.start()
        assertEquals(VoiceTestPhase.NeedsRecognizer(noRecognizer.availability), viewModel.phase.value)

        viewModel.downloadLanguagePack()
        assertEquals(listOf(Locale.forLanguageTag("es-ES")), recognizers.packs)
        viewModel.downloadParakeet(allowMetered = false)
        recognizers.model.value = ModelState.Downloading(1, 2)
        assertTrue(viewModel.phase.value is VoiceTestPhase.NeedsRecognizer)

        trial.resolution = RecognizerResolution.Use(RecognizerChoice.Parakeet, isFallback = true)
        recognizers.model.value = ModelState.Installed(File("model"))
        assertEquals(VoiceTestPhase.Ready, viewModel.phase.value)
    }

    @Test
    fun `back from the language pack dialog it checks again`() {
        trial.resolution = noRecognizer
        viewModel.start()
        trial.resolution = RecognizerResolution.Use(RecognizerChoice.System, isFallback = false)
        viewModel.recheck()
        assertEquals(VoiceTestPhase.Ready, viewModel.phase.value)
    }

    @Test
    fun `the test says speak now, listens, shows what it heard and reads it back`() {
        viewModel.start()
        viewModel.startTest()
        assertEquals(VoiceTestPhase.Listening(), viewModel.phase.value)
        assertEquals("habla ahora", trial.said.single())
        trial.speech.complete(Unit)

        trial.partial("hola")
        trial.level(0.6f)
        assertEquals(VoiceTestPhase.Listening("hola"), viewModel.phase.value)
        assertEquals(0.6f, viewModel.level.value)

        trial.speech = CompletableDeferred()
        trial.heard.complete(RecognitionResult.Transcribed("hola mundo"))
        assertEquals(VoiceTestPhase.Speaking("hola mundo"), viewModel.phase.value)
        assertEquals("has dicho: hola mundo", trial.said.last())
        assertFalse(viewModel.completed)

        trial.speech.complete(Unit)
        assertEquals(VoiceTestPhase.Completed("hola mundo"), viewModel.phase.value)
        assertTrue(viewModel.completed)
        assertEquals(0f, viewModel.level.value)
    }

    @Test
    fun `nothing transcribed is a failure, and retrying listens again without loading again`() {
        trial.speech.complete(Unit)
        viewModel.start()
        viewModel.startTest()
        trial.heard.complete(RecognitionResult.Failed(RecognitionResult.EMPTY))
        assertEquals(VoiceTestPhase.Failed(VoiceTestFailure.CouldNotTranscribe), viewModel.phase.value)

        trial.heard = CompletableDeferred()
        val loads = trial.calls.count { it == "detector" }
        viewModel.retry()
        assertTrue(viewModel.phase.value is VoiceTestPhase.Listening)
        assertEquals(loads, trial.calls.count { it == "detector" })
    }

    @Test
    fun `a microphone another app holds is said`() {
        trial.speech.complete(Unit)
        viewModel.start()
        viewModel.startTest()
        trial.heard.completeExceptionally(MicUnavailableException(heldByAnotherApp = true))
        assertEquals(VoiceTestPhase.Failed(VoiceTestFailure.MicInUse), viewModel.phase.value)
    }

    @Test
    fun `a model that fails to load is said, and retrying loads again`() {
        trial.failLoad = true
        viewModel.start()
        assertEquals(VoiceTestPhase.Failed(VoiceTestFailure.ModelLoad), viewModel.phase.value)
        trial.failLoad = false
        viewModel.retry()
        assertEquals(VoiceTestPhase.Ready, viewModel.phase.value)
    }

    @Test
    fun `leaving the test frees the recognizer and the VAD`() {
        viewModel.start()
        store.clear()
        assertEquals("release", trial.calls.last())
    }

    private class FakeTrial : VoiceTrial {
        var permission = true
        var failLoad = false
        var resolution: RecognizerResolution = RecognizerResolution.Use(RecognizerChoice.System, isFallback = false)
        val calls = mutableListOf<String>()
        val said = mutableListOf<String>()
        var speech = CompletableDeferred<Unit>()
        var heard = CompletableDeferred<RecognitionResult>()
        private var onLevel: (Float) -> Unit = {}
        private var onPartial: (String) -> Unit = {}

        fun partial(text: String) = onPartial(text)
        fun level(value: Float) = onLevel(value)

        override fun locale(): Locale = Locale.forLanguageTag("es-ES")
        override fun hasMicPermission() = permission
        override fun stopVoiceMode() {
            calls += "stop voice mode"
        }

        override suspend fun loadDetector() {
            calls += "detector"
            if (failLoad) error("no vad")
        }

        override suspend fun prepareRecognizer(): RecognizerResolution {
            calls += "recognizer"
            return resolution
        }

        override suspend fun warmUpSpeech() {
            calls += "speech"
        }

        override suspend fun say(text: String) {
            said += text
            speech.await()
        }

        override suspend fun listen(onLevel: (Float) -> Unit, onPartial: (String) -> Unit): RecognitionResult {
            this.onLevel = onLevel
            this.onPartial = onPartial
            return heard.await()
        }

        override fun speakNow() = "habla ahora"
        override fun response(heard: String) = "has dicho: $heard"
        override fun release() {
            calls += "release"
        }
    }

    private class FakeSetup : RecognizerSetup {
        val packs = mutableListOf<Locale>()
        val model = MutableStateFlow<ModelState>(ModelState.Absent())
        override suspend fun availability(locale: Locale) = emptyMap<RecognizerChoice, RecognizerAvailability>()
        override suspend fun requestLanguagePack(locale: Locale): Boolean {
            packs += locale
            return true
        }

        override val parakeetModel: StateFlow<ModelState> = model
        override val parakeetSizeBytes = 670L
        override fun downloadParakeet(allowMetered: Boolean) = Unit
        override fun cancelParakeet() = Unit
        override suspend fun deleteParakeet() = Unit
    }
}
