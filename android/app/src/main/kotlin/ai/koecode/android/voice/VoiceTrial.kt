// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.adapter.CaptureException
import ai.koecode.voice.adapter.CaptureRun
import ai.koecode.voice.adapter.RecognitionTarget
import ai.koecode.voice.adapter.UtterancePipeline
import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.audio.Utterance
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognizerResolution
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.recognition.selectAndPrepare
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * The voice test's audio (iPhone: `VoiceTestView` over `SharedAudioCapture`, `SharedASRService`
 * and `SharedTTSService`): the same VAD, recognizers and TTS as voice mode, without its machines. The steps
 * of the iPhone's test, one by one: load the VAD, get a recognizer ready, warm the TTS up, then listen to one
 * utterance and speak.
 */
interface VoiceTrial {
    /** The language the test listens and speaks in (the voice settings'). */
    fun locale(): Locale

    fun hasMicPermission(): Boolean

    /** Voice mode holds the microphone: it stops before the test listens. */
    fun stopVoiceMode()

    /** Loads the VAD (Silero). Throws when it cannot. */
    suspend fun loadDetector()

    /**
     * Picks the recognizer of the settings (or the other one, ready) and gets it ready. [RecognizerResolution.NoRecognizer]
     * when none can run: what each one lacks. Throws when the one picked fails to load.
     */
    suspend fun prepareRecognizer(): RecognizerResolution

    /** Binds the TTS engine, so the first phrase does not wait for it. */
    suspend fun warmUpSpeech()

    /** Says [text] in the test's language with the voice settings, until it ends. */
    suspend fun say(text: String)

    /**
     * Listens until one utterance ends (1 s of silence, as the iPhone's test) and returns its transcription.
     * [onLevel] gets the mic's level (0–1) about every 100 ms and [onPartial] the text so far, from any
     * thread. Throws [MicUnavailableException] when the mic cannot be opened or dies.
     */
    suspend fun listen(onLevel: (Float) -> Unit, onPartial: (String) -> Unit): RecognitionResult

    /** The phrase that asks to speak (spoken_speak_now), in the test's language. */
    fun speakNow(): String

    /** What was heard, read back (spoken_test_response), in the test's language. */
    fun response(heard: String): String

    /**
     * Frees the VAD, gives the recognizer back (freed unless voice mode holds it too; Parakeet holds ~1 GB) and
     * stops speaking.
     */
    fun release()
}

/** The test's microphone could not be opened, or died: [heldByAnotherApp] when another app holds it. */
class MicUnavailableException(val heldByAnotherApp: Boolean, cause: Throwable? = null) : Exception(cause)

/**
 * [VoiceTrial] over the app's [graph]: its VAD, recognizers, routes and [VoiceAudioGraph.speaker], with the
 * language and voice of [settings].
 */
class AndroidVoiceTrial(
    private val graph: VoiceAudioGraph,
    private val settings: VoiceSettingsReader,
    private val phrases: VoicePhrases,
    private val stopVoice: () -> Unit,
) : VoiceTrial {
    @Volatile private var detector: SpeechDetector? = null
    @Volatile private var recognizer: SpeechToText? = null

    private val capture = graph.threads.capture.asCoroutineDispatcher()

    override fun locale(): Locale = settings.locale()

    override fun hasMicPermission(): Boolean = graph.routes.hasMicPermission()

    override fun stopVoiceMode() = stopVoice()

    override suspend fun loadDetector() {
        if (detector != null) return
        detector = withContext(Dispatchers.IO) { graph.loadDetector() }
    }

    override suspend fun prepareRecognizer(): RecognizerResolution {
        val current = settings.current()
        val selection = withContext(Dispatchers.IO) { selectAndPrepare(current.recognizer, current.locale, graph.recognizers) }
        // A loan of the shared recognizer: the one of an earlier try goes back, as [release] gives this one back.
        selection.recognizer?.let { prepared -> recognizer.also { recognizer = prepared }?.release() }
        return selection.resolution
    }

    override suspend fun warmUpSpeech() {
        withContext(Dispatchers.IO) { graph.ttsEngine.voices() }
    }

    override suspend fun say(text: String) {
        graph.speaker.say(text, settings.current().speech)
    }

    override suspend fun listen(onLevel: (Float) -> Unit, onPartial: (String) -> Unit): RecognitionResult = coroutineScope {
        val vad = checkNotNull(detector) { "loadDetector first" }
        val stt = checkNotNull(recognizer) { "prepareRecognizer first" }
        val request = RecognitionRequest(settings.locale())
        val outcome = CompletableDeferred<RecognitionResult>()
        // The first utterance ends the capture; its transcription follows.
        val heard = AtomicBoolean(false)
        val pipeline = UtterancePipeline(
            detector = vad,
            gate = graph.gate,
            clock = graph.clock,
            listener = object : UtterancePipeline.Listener {
                override fun onUtterance(id: Long, utterance: Utterance, streamed: Boolean) {
                    heard.set(true)
                    if (!streamed) outcome.complete(RecognitionResult.Failed("not streamed"))
                }

                override fun onPartial(id: Long, text: String) = onPartial(text)

                override fun onResult(id: Long, result: RecognitionResult) {
                    outcome.complete(result)
                }
            },
            config = { VadConfig.normal(SILENCE_SEC) },
            recognition = { RecognitionTarget(stt, request) },
        )
        val run = launch(capture) {
            val job = coroutineContext.job
            val end = try {
                CaptureRun(pipeline, graph.clock, onLevel).run(graph.routes::beginCapture, isActive = { job.isActive && !heard.get() })
            } finally {
                graph.voiceHandler.post { graph.routes.deactivateSession() }
            }
            if (end is CaptureRun.End.Failed) {
                val error = end.error
                if (error !is CaptureException) throw error
                throw MicUnavailableException(heldByAnotherApp = error.kind == CaptureException.Kind.MicHeld, cause = error)
            }
        }
        // The mic failed to open or died: the test says so.
        run.invokeOnCompletion { error -> if (error != null) outcome.completeExceptionally(error) }
        try {
            outcome.await().also { run.join() }
        } finally {
            run.cancel()
        }
    }

    override fun speakNow(): String = phrases.speakNow()

    override fun response(heard: String): String = phrases.testResponse(heard)

    override fun release() {
        graph.speaker.stop()
        recognizer?.release()
        recognizer = null
        detector?.let { vad -> graph.threads.capture.execute { vad.close() } }
        detector = null
    }

    companion object {
        /** The silence that ends the test's utterance, as on the iPhone (`postSpeechSilenceDuration: 1.0`). */
        const val SILENCE_SEC = 1.0
    }
}
