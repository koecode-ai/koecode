// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import kotlinx.coroutines.CancellationException
import java.util.Locale

/**
 * One recognizer of utterances (the system's or Parakeet), behind one interface, with
 * its availability. One [RecognitionSession] per utterance: it opens when the VAD
 * hears speech, gets the pre-roll and then the live audio, and finishes when the VAD confirms the end
 * (iPhone: `SharedASRService`). Partials are optional: Parakeet, offline, gives none.
 *
 * Implementations live in `:app` (`SystemSpeechToText`, `ParakeetSpeechToText`); this module only has the
 * contract and the rule that picks one ([effectiveRecognizer]).
 */
interface SpeechToText : AutoCloseable {
    val kind: RecognizerChoice

    /**
     * Whether this recognizer can transcribe [locale] here and now; never downloads anything. It may throw
     * when it cannot ask: callers use [availabilityOrUnsupported], which counts that as unsupported.
     */
    suspend fun availability(locale: Locale): RecognizerAvailability

    /**
     * Starts what would make it [RecognizerAvailability.Ready] when it is not: the system's language pack
     * download, a dialog the user has to accept. Returns whether a request was made; `false` when there is
     * nothing this recognizer can ask for (Parakeet downloads its model through its own store).
     */
    suspend fun requestInstall(locale: Locale): Boolean = false

    /**
     * Gets ready to open sessions in [locale]: binds the service, loads the model (Parakeet takes ~1 GB of
     * RAM, so it loads when voice mode starts). Idempotent, never on the main thread. Throws
     * [RecognizerUnavailableException] when it cannot.
     */
    suspend fun prepare(locale: Locale)

    /** Opens the session of one utterance. [prepare] must have succeeded for [request]'s locale. */
    fun open(request: RecognitionRequest, callback: RecognitionCallback): RecognitionSession

    /** Frees what [prepare] took (Parakeet's model) when voice mode ends; [prepare] can take it again. */
    fun release() {}

    /** Shuts it down for good. By default, [release]. */
    override fun close() = release()
}

/** What a session transcribes. */
data class RecognitionRequest(
    /** The language, shared with the TTS (iPhone: `SpeechLocaleResolver`). */
    val locale: Locale,
    /**
     * Words to bias the recognizer towards, in permission mode («sí», «no», «siempre»… of the language;
     * iPhone: `AnalysisContext.contextualStrings`). Ignored by recognizers that cannot take them.
     */
    val contextualPhrases: List<String> = emptyList(),
)

/** One utterance given to a recognizer. */
interface RecognitionSession {
    /**
     * The utterance's audio in order (16 kHz mono PCM 16-bit, [ai.koecode.voice.audio.Pcm]): the pre-roll
     * first, then the speech as it grows. Called on the capture thread: must not block.
     */
    fun write(samples: ShortArray)

    /** All the audio was written (the VAD confirmed the end): the recognizer gives its final result. */
    fun finish()

    /** The utterance was discarded (too short, VAD paused, voice stopped): no result is delivered. */
    fun cancel()
}

/** What a session reports, from any thread: the adapter posts it to the voice thread. */
interface RecognitionCallback {
    /** The text so far, for the interface. Only before the result. */
    fun onPartial(text: String) {}

    /** Exactly once per session, unless the session was cancelled. */
    fun onResult(result: RecognitionResult)
}

/** The end of one utterance: its text, or why there is none (the VoiceFSM's transcription failure). */
sealed interface RecognitionResult {
    /** Recognizer facts for the debug log: decode time, error code, confidence… */
    val facts: Map<String, Any?>

    data class Transcribed(val text: String, override val facts: Map<String, Any?> = emptyMap()) : RecognitionResult

    data class Failed(val error: String, override val facts: Map<String, Any?> = emptyMap()) : RecognitionResult

    /** This result with [more] facts. */
    fun withFacts(more: Map<String, Any?>): RecognitionResult = when (this) {
        is Transcribed -> copy(facts = facts + more)
        is Failed -> copy(facts = facts + more)
    }

    companion object {
        /** The error of an empty result. */
        const val EMPTY = "empty transcription"

        /** The texts of an utterance's pieces (a recognizer's segments, a long decode's pieces), as one. */
        fun joined(texts: List<String>): String = texts.filter(String::isNotBlank).joinToString(" ") { it.trim() }

        /**
         * The results of an utterance's pieces, in order, as one: their texts joined. A piece that failed is left
         * out (its words are lost, the others kept); only with nothing recognized is it a failure (the last piece's).
         */
        fun join(results: List<RecognitionResult>): RecognitionResult {
            results.singleOrNull()?.let { return it }
            val texts = transcribed(results)
            val facts = mapOf("pieces" to results.size, "pieces_failed" to results.size - texts.size)
            return if (texts.isEmpty()) {
                Failed((results.lastOrNull() as? Failed)?.error ?: EMPTY, facts)
            } else {
                of(joined(texts.map { it.text }), texts.last().facts + facts)
            }
        }

        /** The results of [results] that have a text. */
        fun transcribed(results: List<RecognitionResult>): List<Transcribed> = results.filterIsInstance<Transcribed>()

        /**
         * The result for a recognizer's [text]: trimmed, and an empty one is a failure, as on the iPhone
         * (`SharedASRService.transcribe` returns nil and the adapter sends `transcriptionFailed`).
         */
        fun of(text: String?, facts: Map<String, Any?> = emptyMap()): RecognitionResult {
            val trimmed = text?.trim().orEmpty()
            return if (trimmed.isEmpty()) Failed(EMPTY, facts) else Transcribed(trimmed, facts)
        }
    }
}

/** The recognizer cannot run here (no on-device service, no language pack, no model…). */
class RecognizerUnavailableException(
    val availability: RecognizerAvailability,
    message: String = availability.toString(),
    cause: Throwable? = null,
) : Exception(message, cause)

/**
 * [SpeechToText.availability], with a question that throws counted as [RecognizerAvailability.Unsupported]:
 * whoever asks never fails on it.
 */
suspend fun SpeechToText.availabilityOrUnsupported(locale: Locale): RecognizerAvailability = try {
    availability(locale)
} catch (e: CancellationException) {
    throw e
} catch (e: Exception) {
    RecognizerAvailability.Unsupported("availability failed: $e")
}

/**
 * Transcribes a whole utterance at once (a WAV in the debug commands, the VoiceFSM's `TranscribeAudio`
 * when nothing streamed it): one session, all the samples, finished.
 */
fun SpeechToText.transcribe(
    request: RecognitionRequest,
    samples: ShortArray,
    callback: RecognitionCallback,
): RecognitionSession = open(request, callback).also {
    it.write(samples)
    it.finish()
}
