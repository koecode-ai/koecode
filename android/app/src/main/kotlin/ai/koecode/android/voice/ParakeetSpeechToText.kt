// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.log
import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.recognition.ChainedDecode
import ai.koecode.voice.recognition.RecognitionCallback
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognitionSession
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerUnavailableException
import ai.koecode.voice.recognition.SpeechToText
import android.os.SystemClock
import com.k2fsa.sherpa.onnx.FeatureConfig
import com.k2fsa.sherpa.onnx.OfflineModelConfig
import com.k2fsa.sherpa.onnx.OfflineRecognizer
import com.k2fsa.sherpa.onnx.OfflineRecognizerConfig
import com.k2fsa.sherpa.onnx.OfflineTransducerModelConfig
import java.io.File
import java.util.Locale
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * The alternative recognizer: sherpa-onnx with NVIDIA Parakeet TDT 0.6B v3 int8,
 * offline. An utterance (pre-roll and speech) is decoded once the VAD confirms its end; a dictation longer than
 * 25 s in pieces as it comes ([ChainedDecode]), joined at the end. No partials, no contextual phrases: the model
 * takes neither.
 *
 * The model comes from [models] (downloaded on demand, or the debug copy). Without it, [availability] says
 * [RecognizerAvailability.NeedsModel] and [prepare] throws. Loaded takes ~1 GB of RAM (RSS
 * 246 → 946 MB measured on a Pixel, 2 s to load), so [prepare] loads it when voice starts and [release] frees it
 * when voice ends.
 *
 * Decodes run in order on one `koe-parakeet` thread; [release] waits for the one in progress.
 */
class ParakeetSpeechToText(
    private val models: ParakeetModelStore,
    private val logger: VoiceLogger = VoiceLogger.NONE,
    private val numThreads: Int = DEFAULT_THREADS,
) : SpeechToText {
    override val kind = RecognizerChoice.Parakeet

    private val lock = Any()

    // Guarded by lock.
    private var recognizer: OfflineRecognizer? = null
    private var loadedFrom: File? = null

    private val decoder: ExecutorService = Executors.newSingleThreadExecutor { Thread(it, DECODER_THREAD) }

    override suspend fun availability(locale: Locale): RecognizerAvailability = when {
        locale.language !in LANGUAGES -> RecognizerAvailability.Unsupported("Parakeet v3 does not transcribe ${locale.language}")
        models.installedDir() == null -> RecognizerAvailability.NeedsModel
        else -> RecognizerAvailability.Ready
    }

    override suspend fun prepare(locale: Locale): Unit = withContext(Dispatchers.IO) {
        val availability = availability(locale)
        if (availability != RecognizerAvailability.Ready) throw RecognizerUnavailableException(availability)
        val dir = models.installedDir() ?: throw RecognizerUnavailableException(RecognizerAvailability.NeedsModel)
        synchronized(lock) {
            if (recognizer != null && loadedFrom == dir) return@withContext
            recognizer?.release()
            recognizer = null
            val started = SystemClock.elapsedRealtime()
            recognizer = try {
                OfflineRecognizer(assetManager = null, config = config(dir))
            } catch (e: Throwable) {
                throw RecognizerUnavailableException(RecognizerAvailability.Unsupported("Parakeet failed to load: $e"), cause = e)
            }
            loadedFrom = dir
            logger.log(
                "parakeet_loaded",
                "dir" to dir.absolutePath,
                "ms" to SystemClock.elapsedRealtime() - started,
                "threads" to numThreads,
                "model_mb" to models.archive.files.sumOf { File(dir, it.name).length() } / 1_000_000,
            )
        }
    }

    override fun open(request: RecognitionRequest, callback: RecognitionCallback): RecognitionSession = Session(callback)

    /** Frees the model (~1 GB); [prepare] loads it again. A decode in progress finishes first. */
    override fun release() {
        synchronized(lock) {
            if (recognizer == null) return
            recognizer?.release()
            recognizer = null
            loadedFrom = null
        }
        logger.log("parakeet_released", emptyMap())
    }

    override fun close() {
        release()
        decoder.shutdown()
    }

    /**
     * One utterance: its audio cut into pieces of at most 25 s as it comes ([ChainedDecode]), each decoded on the
     * decoder thread while the user keeps talking, and the texts joined once it finishes.
     */
    private inner class Session(private val callback: RecognitionCallback) : RecognitionSession {
        // Guarded by itself.
        private val chain = ChainedDecode()
        private var finished = false

        // Decoder thread only.
        private val results = mutableListOf<RecognitionResult>()

        @Volatile private var cancelled = false

        override fun write(samples: ShortArray) {
            if (cancelled) return
            val pieces = synchronized(chain) { if (finished) return else chain.write(samples) }
            for (piece in pieces) decoder.execute { if (!cancelled) results += decode(piece) }
        }

        override fun finish() {
            val rest = synchronized(chain) {
                if (finished) return
                finished = true
                chain.rest()
            }
            decoder.execute {
                if (cancelled) return@execute
                if (rest.isNotEmpty() || results.isEmpty()) results += decode(rest)
                callback.onResult(RecognitionResult.join(results))
            }
        }

        override fun cancel() {
            cancelled = true
        }
    }

    private fun decode(samples: ShortArray): RecognitionResult = synchronized(lock) {
        val r = recognizer ?: return RecognitionResult.Failed(NOT_LOADED)
        try {
            val started = SystemClock.elapsedRealtime()
            val stream = r.createStream()
            try {
                stream.acceptWaveform(Pcm.toFloats(samples), Pcm.SAMPLE_RATE)
                r.decode(stream)
                val text = r.getResult(stream).text
                val decodeMs = SystemClock.elapsedRealtime() - started
                val audioMs = Pcm.samplesToMs(samples.size.toLong())
                RecognitionResult.of(text, mapOf("recognizer" to "parakeet", "decode_ms" to decodeMs, "audio_ms" to audioMs))
            } finally {
                stream.release()
            }
        } catch (e: Exception) {
            RecognitionResult.Failed("decode failed: $e")
        }
    }

    private fun config(dir: File) = OfflineRecognizerConfig(
        featConfig = FeatureConfig(sampleRate = Pcm.SAMPLE_RATE, featureDim = 80),
        modelConfig = OfflineModelConfig(
            transducer = OfflineTransducerModelConfig(
                encoder = File(dir, "encoder.int8.onnx").absolutePath,
                decoder = File(dir, "decoder.int8.onnx").absolutePath,
                joiner = File(dir, "joiner.int8.onnx").absolutePath,
            ),
            tokens = File(dir, "tokens.txt").absolutePath,
            numThreads = numThreads,
            debug = false,
            provider = "cpu",
            modelType = "nemo_transducer",
        ),
        decodingMethod = "greedy_search",
    )

    companion object {
        const val DEFAULT_THREADS = 4

        /** The failure of a session finished after [release]. */
        const val NOT_LOADED = "model not loaded"

        private const val DECODER_THREAD = "koe-parakeet"

        /** The 25 European languages Parakeet TDT 0.6B v3 transcribes (its model card). */
        val LANGUAGES = setOf(
            "bg", "hr", "cs", "da", "nl", "en", "et", "fi", "fr", "de", "el", "hu", "it",
            "lv", "lt", "mt", "pl", "pt", "ro", "sk", "sl", "es", "sv", "ru", "uk",
        )
    }
}
