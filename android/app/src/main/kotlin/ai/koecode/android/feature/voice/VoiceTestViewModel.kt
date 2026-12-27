// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.voice.MicUnavailableException
import ai.koecode.android.voice.ModelState
import ai.koecode.android.voice.RecognizerSetup
import ai.koecode.android.voice.VoiceTrial
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch


/** Where the voice test is (iPhone: `VoiceTestView.VoiceTestState`). */
sealed interface VoiceTestPhase {
    data object Loading : VoiceTestPhase

    /** The app may not record yet: the screen asks Android. */
    data object NeedsMic : VoiceTestPhase

    /** Android said no: the screen explains it and opens the system settings. */
    data object MicDenied : VoiceTestPhase

    /** No recognizer can run for the language: the screen offers the language pack or Parakeet. */
    data class NeedsRecognizer(val availability: Map<RecognizerChoice, RecognizerAvailability>) : VoiceTestPhase

    /** Ready: «Empezar prueba». */
    data object Ready : VoiceTestPhase

    /** «Habla ahora», then listening until the utterance ends; [partial] is the text so far. */
    data class Listening(val partial: String = "") : VoiceTestPhase

    /** Reading back what it heard. */
    data class Speaking(val heard: String) : VoiceTestPhase

    data class Completed(val heard: String) : VoiceTestPhase

    data class Failed(val failure: VoiceTestFailure) : VoiceTestPhase
}

enum class VoiceTestFailure {
    /** The VAD or the recognizer could not load. */
    ModelLoad,

    /** Another app holds the microphone. */
    MicInUse,

    /** The microphone could not be opened. */
    Microphone,

    /** Nothing was transcribed. */
    CouldNotTranscribe,
}

/**
 * The voice test (iPhone: `VoiceTestView`), in the onboarding and in Settings › Conversation: the
 * microphone permission, the VAD, a recognizer (the language pack or Parakeet offered when none can run) and
 * the TTS, then one phrase heard and shown, and read back.
 *
 * Starts when the screen calls [start]; [trial] is freed when the model is cleared.
 */
class VoiceTestViewModel(
    private val trial: VoiceTrial,
    private val recognizers: RecognizerSetup,
) : ViewModel() {
    private val _phase = MutableStateFlow<VoiceTestPhase>(VoiceTestPhase.Loading)
    val phase: StateFlow<VoiceTestPhase> = _phase.asStateFlow()

    private val _level = MutableStateFlow(0f)

    /** The mic's level while listening, for the meter. */
    val level: StateFlow<Float> = _level.asStateFlow()

    /** The test passed once (the onboarding's summary: «Prueba de voz: correcta»). */
    val completed: Boolean get() = _phase.value is VoiceTestPhase.Completed

    /** The language the test listens and speaks in. */
    val locale: Locale get() = trial.locale()

    /** Parakeet's model, for the offer when no recognizer can run. */
    val parakeet: StateFlow<ModelState> get() = recognizers.parakeetModel

    val parakeetSizeBytes: Long get() = recognizers.parakeetSizeBytes

    private var job: Job? = null
    private var prepared = false

    init {
        // Parakeet downloaded while the test waits for a recognizer: it goes on by itself.
        viewModelScope.launch {
            recognizers.parakeetModel
                .map { it is ModelState.Installed }
                .distinctUntilChanged()
                .drop(1)
                .filter { it && _phase.value is VoiceTestPhase.NeedsRecognizer }
                .collect { prepare() }
        }
    }

    /** Gets ready from the start (the screen appears, or «Reintentar» after a failure to load). */
    fun resumeAfterSettings() {
        if (_phase.value == VoiceTestPhase.MicDenied && trial.hasMicPermission()) prepare()
    }

    fun start() {
        if (!trial.hasMicPermission()) {
            _phase.value = VoiceTestPhase.NeedsMic
            return
        }
        prepare()
    }

    /** Android's answer to the microphone request. */
    fun micAnswered(granted: Boolean) {
        if (granted) prepare() else _phase.value = VoiceTestPhase.MicDenied
    }

    private fun prepare() = step {
        prepared = false
        _phase.value = VoiceTestPhase.Loading
        // The test needs the microphone that voice mode would hold.
        trial.stopVoiceMode()
        try {
            trial.loadDetector()
            val resolution = trial.prepareRecognizer()
            if (resolution is RecognizerResolution.NoRecognizer) {
                _phase.value = VoiceTestPhase.NeedsRecognizer(resolution.availability)
                return@step
            }
            trial.warmUpSpeech()
            prepared = true
            _phase.value = VoiceTestPhase.Ready
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            _phase.value = VoiceTestPhase.Failed(VoiceTestFailure.ModelLoad)
        }
    }

    /** «Empezar prueba»: «Habla ahora», one utterance heard and shown, and read back. */
    fun startTest() = step {
        _phase.value = VoiceTestPhase.Listening()
        try {
            trial.say(trial.speakNow())
            val result = trial.listen(
                onLevel = { _level.value = it },
                onPartial = { text -> _phase.value = VoiceTestPhase.Listening(text) },
            )
            _level.value = 0f
            if (result !is RecognitionResult.Transcribed) {
                _phase.value = VoiceTestPhase.Failed(VoiceTestFailure.CouldNotTranscribe)
                return@step
            }
            _phase.value = VoiceTestPhase.Speaking(result.text)
            trial.say(trial.response(result.text))
            _phase.value = VoiceTestPhase.Completed(result.text)
        } catch (e: CancellationException) {
            throw e
        } catch (e: MicUnavailableException) {
            _phase.value = VoiceTestPhase.Failed(if (e.heldByAnotherApp) VoiceTestFailure.MicInUse else VoiceTestFailure.Microphone)
        } catch (e: Exception) {
            _phase.value = VoiceTestPhase.Failed(VoiceTestFailure.Microphone)
        } finally {
            _level.value = 0f
        }
    }

    /** «Reintentar»: listens again once ready; gets ready again otherwise (iPhone: `retryTest`). */
    fun retry() = if (prepared) startTest() else start()

    /** Asks the system for the language pack (its dialog); the screen calls [start] again on return. */
    fun downloadLanguagePack() {
        viewModelScope.launch { recognizers.requestLanguagePack(trial.locale()) }
    }

    fun downloadParakeet(allowMetered: Boolean) = recognizers.downloadParakeet(allowMetered)

    fun cancelParakeet() = recognizers.cancelParakeet()

    /** Back to the screen with no recognizer yet (from the language pack dialog): checked again. */
    fun recheck() {
        if (_phase.value is VoiceTestPhase.NeedsRecognizer) prepare()
    }

    /** One step at a time: a new one cancels the one in progress. */
    private fun step(block: suspend () -> Unit) {
        job?.cancel()
        job = viewModelScope.launch { block() }
    }

    override fun onCleared() {
        job?.cancel()
        trial.release()
    }
}
