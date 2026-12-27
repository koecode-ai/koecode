// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.log
import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.recognition.RecognitionCallback
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognitionSession
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerUnavailableException
import ai.koecode.voice.recognition.ResumingSession
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.recognition.UnavailableSpeechToText
import ai.koecode.voice.recognition.availabilityOrUnsupported
import android.content.Context
import android.content.Intent
import android.media.AudioFormat
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.speech.ModelDownloadListener
import android.speech.RecognitionListener
import android.speech.RecognitionSupport
import android.speech.RecognitionSupportCallback
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import androidx.annotation.RequiresApi
import java.io.IOException
import java.io.OutputStream
import java.util.Locale
import java.util.concurrent.Executors
import java.util.concurrent.LinkedBlockingQueue
import kotlin.coroutines.resume
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/**
 * The system recognizer where it can exist (API 33+: `EXTRA_AUDIO_SOURCE`, `checkRecognitionSupport`,
 * `triggerModelDownload`); below, a stand-in that says why, so voice falls back to Parakeet or reports that
 * there is no recognizer.
 */
fun systemSpeechToText(context: Context, logger: VoiceLogger = VoiceLogger.NONE): SpeechToText =
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        SystemSpeechToText(context, logger)
    } else {
        UnavailableSpeechToText(RecognizerChoice.System, RecognizerAvailability.Unsupported(SYSTEM_STT_BELOW_API_33))
    }

/** Why the system recognizer cannot exist below API 33. */
const val SYSTEM_STT_BELOW_API_33 = "the system recognizer needs API 33 (EXTRA_AUDIO_SOURCE)"

/**
 * The system's on-device recognizer fed with our own audio:
 * `createOnDeviceSpeechRecognizer`, and each utterance (pre-roll, then the live speech) written into a pipe
 * whose read end goes in `EXTRA_AUDIO_SOURCE` (PCM 16-bit, mono, 16 kHz). The write end closes when the VAD
 * confirms the end of the utterance. Partials are requested; the permission mode's phrases go in
 * `EXTRA_BIASING_STRINGS`.
 *
 * [mode] is [Mode.Segmented] (see [Mode]): measured on devices, it is the one that never loses the final.
 * An empty result or `NO_MATCH` is a failed transcription, as on the iPhone.
 *
 * [availability] asks `isOnDeviceRecognitionAvailable` and `checkRecognitionSupport`: the language installed
 * is [RecognizerAvailability.Ready], offered but not installed [RecognizerAvailability.NeedsLanguagePack].
 * [requestInstall] calls `triggerModelDownload`, which opens a system dialog the user has to accept
 * (Settings › Conversation and the voice test lead there).
 *
 * `SpeechRecognizer` lives on the main thread; sessions run one at a time, in order (the next starts when the
 * previous gives its result). Each session writes its audio from its own thread, so the capture thread never
 * blocks on the pipe. Callbacks come on one `koe-sys-stt` thread, partials before the result.
 */
@RequiresApi(Build.VERSION_CODES.TIRAMISU)
class SystemSpeechToText(
    context: Context,
    private val logger: VoiceLogger = VoiceLogger.NONE,
    val mode: Mode = Mode.DEFAULT,
    /** A finished session with no result after this fails ("timeout"), before the adapter's own 20 s. */
    private val finalTimeoutMs: Long = 15_000,
    /** How long a `checkRecognitionSupport` answer may take. */
    private val supportTimeoutMs: Long = 15_000,
) : SpeechToText {
    /**
     * How one utterance is recognized. Measured with 60 recorded WAVs:
     * - [Single], one plain recognition: the emulator's service (`com.google.android.as`) cuts the audio into
     *   internal segments at short pauses and calls `onResults` with no text; only the last segment's partials
     *   were left («haz commit de los cambios» → «de los cambios»).
     * - [Segmented], `EXTRA_SEGMENTED_SESSION = EXTRA_AUDIO_SOURCE`: the session lasts until our pipe closes,
     *   each segment arrives in `onSegmentResults` and the final is all of them joined at
     *   `onEndOfSegmentedSession`. Same text on the Pixel as [Single], ~0.3 s later at most, and no segment can
     *   be lost: the default.
     */
    enum class Mode {
        Segmented,
        Single,
        ;

        companion object {
            val DEFAULT = Segmented
        }
    }

    override val kind = RecognizerChoice.System

    private val appContext = context.applicationContext
    private val main = Handler(Looper.getMainLooper())
    private val callbacks = Executors.newSingleThreadExecutor { Thread(it, CALLBACK_THREAD) }

    @Volatile private var preparedLocale: Locale? = null

    // Main thread only.
    private var recognizer: SpeechRecognizer? = null
    private var installer: SpeechRecognizer? = null
    private val queue = ArrayDeque<Session>()
    private var active: Session? = null
    private var nextSessionId = 1

    override suspend fun availability(locale: Locale): RecognizerAvailability {
        val availability = if (!SpeechRecognizer.isOnDeviceRecognitionAvailable(appContext)) {
            RecognizerAvailability.Unsupported(NO_ON_DEVICE_SERVICE)
        } else {
            checkSupport(locale).availability(locale)
        }
        logger.log("system_stt_availability", "locale" to locale.toLanguageTag(), "availability" to availability)
        return availability
    }

    override suspend fun requestInstall(locale: Locale): Boolean = try {
        withContext(Dispatchers.Main) {
            installer?.destroy()
            val r = SpeechRecognizer.createOnDeviceSpeechRecognizer(appContext).also { installer = it }
            val intent = recognizerIntent(locale)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                r.triggerModelDownload(intent, callbacks, DownloadLog(locale))
            } else {
                // API 33: fire and forget; availability() tells when the language is installed.
                r.triggerModelDownload(intent)
            }
        }
        logger.log("system_stt_download", "locale" to locale.toLanguageTag(), "outcome" to "requested")
        true
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        logger.log("system_stt_download", "locale" to locale.toLanguageTag(), "outcome" to "failed", "error" to e.toString())
        false
    }

    override suspend fun prepare(locale: Locale) {
        if (preparedLocale == locale) return
        val availability = availabilityOrUnsupported(locale)
        if (availability != RecognizerAvailability.Ready) throw RecognizerUnavailableException(availability)
        withContext(Dispatchers.Main) {
            if (recognizer == null) recognizer = SpeechRecognizer.createOnDeviceSpeechRecognizer(appContext)
        }
        preparedLocale = locale
        logger.log("system_stt_prepared", "locale" to locale.toLanguageTag(), "mode" to mode)
    }

    /**
     * The utterance's session: a recognition that ends before the audio does (an error, `NO_MATCH` in a pause to
     * think) keeps its text and the rest goes to a new one ([ResumingSession]), so a long dictation loses nothing.
     */
    override fun open(request: RecognitionRequest, callback: RecognitionCallback): RecognitionSession {
        check(preparedLocale != null) { "prepare() first" }
        return ResumingSession({ openOnce(request, it) }, callback)
    }

    private fun openOnce(request: RecognitionRequest, callback: RecognitionCallback): RecognitionSession {
        check(preparedLocale != null) { "released" }
        val session = Session(request, callback)
        main.post {
            session.id = nextSessionId++
            // A release() from another thread may have run between the check and here: it would never start.
            if (preparedLocale == null) return@post session.complete(RecognitionResult.Failed(RELEASED), startNext = false)
            queue.addLast(session)
            startNext()
        }
        return session
    }

    /** Ends every session with a failure and frees the recognizer; [prepare] takes it again. */
    override fun release() {
        preparedLocale = null
        main.post { releaseOnMain() }
    }

    override fun close() {
        preparedLocale = null
        main.post {
            releaseOnMain()
            callbacks.shutdown()
        }
    }

    /** Main thread. */
    private fun releaseOnMain() {
        val pending = listOfNotNull(active) + queue
        queue.clear()
        active = null
        pending.forEach { it.complete(RecognitionResult.Failed(RELEASED), startNext = false) }
        recognizer?.destroy()
        recognizer = null
        installer?.destroy()
        installer = null
    }

    /** Main thread. */
    private fun startNext() {
        if (active != null || preparedLocale == null) return
        val next = queue.removeFirstOrNull() ?: return
        if (next.done) return startNext()
        val r = recognizer ?: SpeechRecognizer.createOnDeviceSpeechRecognizer(appContext).also { recognizer = it }
        active = next
        next.startedMs = SystemClock.elapsedRealtime()
        r.setRecognitionListener(next)
        if (next.finished) next.armTimeout()
        val intent = recognizerIntent(next.request.locale).apply {
            putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE, next.readEnd)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE_ENCODING, AudioFormat.ENCODING_PCM_16BIT)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE_CHANNEL_COUNT, 1)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE_SAMPLING_RATE, Pcm.SAMPLE_RATE)
            if (mode == Mode.Segmented) putExtra(RecognizerIntent.EXTRA_SEGMENTED_SESSION, RecognizerIntent.EXTRA_AUDIO_SOURCE)
            if (next.request.contextualPhrases.isNotEmpty()) {
                putStringArrayListExtra(RecognizerIntent.EXTRA_BIASING_STRINGS, ArrayList(next.request.contextualPhrases))
            }
        }
        next.log("start", "queued_ms" to next.startedMs - next.openedMs, "mode" to mode)
        try {
            r.startListening(intent)
        } catch (e: Exception) {
            next.complete(RecognitionResult.Failed("startListening failed: $e"))
        }
    }

    private suspend fun checkSupport(locale: Locale): Support {
        val probe = withContext(Dispatchers.Main) { SpeechRecognizer.createOnDeviceSpeechRecognizer(appContext) }
        try {
            return withTimeoutOrNull(supportTimeoutMs) {
                suspendCancellableCoroutine { continuation ->
                    main.post {
                        probe.checkRecognitionSupport(recognizerIntent(locale), callbacks, object : RecognitionSupportCallback {
                            override fun onSupportResult(support: RecognitionSupport) {
                                if (continuation.isActive) continuation.resume(Support.of(support))
                            }

                            override fun onError(error: Int) {
                                if (continuation.isActive) continuation.resume(Support(error = error))
                            }
                        })
                    }
                }
            } ?: Support(error = NO_ANSWER)
        } finally {
            withContext(Dispatchers.Main + NonCancellable) { probe.destroy() }
        }
    }

    /** What `checkRecognitionSupport` answered, or the error it gave instead. */
    private data class Support(
        val installed: List<String> = emptyList(),
        val pending: List<String> = emptyList(),
        val supported: List<String> = emptyList(),
        val error: Int? = null,
    ) {
        fun availability(locale: Locale): RecognizerAvailability = when {
            error == NO_ANSWER -> RecognizerAvailability.Unsupported("the recognition service did not answer checkRecognitionSupport")
            error == SpeechRecognizer.ERROR_LANGUAGE_NOT_SUPPORTED ->
                RecognizerAvailability.Unsupported("${locale.toLanguageTag()} is not offered on device")
            error == SpeechRecognizer.ERROR_LANGUAGE_UNAVAILABLE -> RecognizerAvailability.NeedsLanguagePack
            // A service that cannot answer the question (ERROR_CANNOT_CHECK_SUPPORT…): try it anyway; the
            // recognition errors then tell.
            error != null -> RecognizerAvailability.Ready
            installed.anyMatches(locale) -> RecognizerAvailability.Ready
            pending.anyMatches(locale) || supported.anyMatches(locale) -> RecognizerAvailability.NeedsLanguagePack
            else -> RecognizerAvailability.Unsupported("${locale.toLanguageTag()} is not offered on device")
        }

        companion object {
            fun of(support: RecognitionSupport) = Support(
                installed = support.installedOnDeviceLanguages,
                pending = support.pendingOnDeviceLanguages,
                supported = support.supportedOnDeviceLanguages,
            )
        }
    }

    /** The language download's progress and outcome in the log (API 34+). */
    @RequiresApi(Build.VERSION_CODES.UPSIDE_DOWN_CAKE)
    private inner class DownloadLog(private val locale: Locale) : ModelDownloadListener {
        private fun log(outcome: String, vararg fields: Pair<String, Any?>) =
            logger.log("system_stt_download", "locale" to locale.toLanguageTag(), "outcome" to outcome, *fields)

        override fun onProgress(completedPercent: Int) = log("progress", "percent" to completedPercent)
        override fun onSuccess() = log("success")
        override fun onScheduled() = log("scheduled")
        override fun onError(error: Int) = log("error", "error" to errorName(error))
    }

    /** One utterance: its pipe, the thread that writes into it, and the listener of its recognition. */
    private inner class Session(val request: RecognitionRequest, private val callback: RecognitionCallback) :
        RecognitionSession, RecognitionListener {
        private val pipe = ParcelFileDescriptor.createPipe()
        val readEnd: ParcelFileDescriptor = pipe[0]
        private val audio = LinkedBlockingQueue<ShortArray>()
        val openedMs = SystemClock.elapsedRealtime()
        var startedMs = 0L
        var id = 0

        @Volatile var done = false

        @Volatile private var bytesWritten = 0L

        @Volatile private var writeError: String? = null
        private var lastPartial = ""

        /** The final texts of the segments already closed ([Mode.Segmented]). */
        private val segments = mutableListOf<String>()

        private fun joined(vararg tail: String) = RecognitionResult.joined(segments + tail)

        private val timeout = Runnable { if (!done) onTimeout() }

        private val writer = Thread({
            ParcelFileDescriptor.AutoCloseOutputStream(pipe[1]).use { out -> pump(out) }
        }, "koe-sys-stt-pipe").apply { start() }

        private fun pump(out: OutputStream) {
            try {
                while (true) {
                    val chunk = audio.take()
                    if (chunk === END) break
                    out.write(Pcm.toLittleEndian(chunk))
                    bytesWritten += chunk.size * 2
                }
                out.flush()
            } catch (e: IOException) {
                // EPIPE: the recognizer closed its end (it stopped listening early, or we cancelled).
                if (!done) writeError = e.toString()
            } catch (_: InterruptedException) {
            }
        }

        override fun write(samples: ShortArray) {
            if (!done) audio.offer(samples.copyOf())
        }

        /** The audio ended; set once by [finish], read on the main thread. */
        @Volatile var finished = false

        override fun finish() {
            finished = true
            audio.offer(END)
            // A session still queued behind another one gets its timeout when it starts (startNext).
            main.post { if (active === this) armTimeout() }
        }

        /** Main thread: [finalTimeoutMs] from now, for a session that is active and has all its audio. */
        fun armTimeout() {
            main.removeCallbacks(timeout)
            if (!done) main.postDelayed(timeout, finalTimeoutMs)
        }

        override fun cancel() {
            done = true
            audio.offer(END)
            main.post {
                main.removeCallbacks(timeout)
                if (active === this) {
                    recognizer?.cancel()
                    active = null
                    cleanup()
                    startNext()
                } else {
                    queue.remove(this)
                    cleanup()
                }
            }
        }

        /** Main thread. */
        private fun onTimeout() {
            if (active === this) recognizer?.cancel()
            complete(RecognitionResult.Failed("timeout: no result $finalTimeoutMs ms after the end of audio"))
        }

        /** Main thread: delivers [result] once, then starts the next session. */
        fun complete(result: RecognitionResult, startNext: Boolean = true) {
            if (done) return
            done = true
            audio.offer(END)
            main.removeCallbacks(timeout)
            val delivered = result.withFacts(mapOf(
                "recognizer" to "system",
                "mode" to mode,
                "bytes_piped" to bytesWritten,
                "pipe_error" to writeError,
                "queued_ms" to startedMs - openedMs,
            ))
            log("result", "result" to delivered::class.simpleName, "error" to (delivered as? RecognitionResult.Failed)?.error)
            callbacks.execute { callback.onResult(delivered) }
            if (active === this) active = null
            cleanup()
            if (startNext) startNext()
        }

        private fun cleanup() {
            runCatching { readEnd.close() }
            writer.interrupt()
        }

        /** Logs a callback. Never what the user said, only its length: logcat is shared with other apps. */
        fun log(cb: String, vararg fields: Pair<String, Any?>) {
            val since = if (startedMs > 0) SystemClock.elapsedRealtime() - startedMs else null
            logger.log("system_stt_cb", "n" to id, "cb" to cb, "since_start_ms" to since, *fields)
        }

        override fun onReadyForSpeech(params: Bundle?) = log("ready")
        override fun onBeginningOfSpeech() = log("beginning_of_speech")
        override fun onRmsChanged(rmsdB: Float) = Unit
        override fun onBufferReceived(buffer: ByteArray?) = Unit
        override fun onEndOfSpeech() = log("end_of_speech", "bytes_piped" to bytesWritten)

        override fun onError(error: Int) {
            if (done) return
            log("error", "code" to error, "name" to errorName(error))
            // A client, busy or disconnected error can leave the instance unusable: the next session makes a new one.
            if (error in RECREATE_ON) {
                recognizer?.destroy()
                recognizer = null
            }
            // The segments already closed are the text (the error kept for the record); without them, the
            // error is the failure (NO_MATCH included: the iPhone's empty transcription).
            if (segments.isNotEmpty()) {
                complete(RecognitionResult.of(joined(), mapOf("final_source" to "segments", "segments" to segments.size, "end_error" to errorName(error))))
            } else {
                complete(RecognitionResult.Failed(errorName(error), mapOf("error_code" to error, "last_partial_chars" to lastPartial.length)))
            }
        }

        override fun onPartialResults(partialResults: Bundle?) {
            if (done) return
            val text = partialResults?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull() ?: return
            if (text.isBlank() || text == lastPartial) return
            lastPartial = text
            val shown = joined(text)
            callbacks.execute { callback.onPartial(shown) }
        }

        override fun onResults(results: Bundle?) {
            if (done) return
            val texts = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION).orEmpty()
            val scores = results?.getFloatArray(SpeechRecognizer.CONFIDENCE_SCORES)
            log("results", "alternatives" to texts.size, "last_partial_chars" to lastPartial.length)
            // Seen on the emulator: an empty results bundle after good partials. The last partial is then the
            // text, flagged in final_source.
            val final = texts.firstOrNull()?.takeIf { it.isNotBlank() }
            complete(RecognitionResult.of(joined(final ?: lastPartial), mapOf(
                "final_source" to if (final != null) "results" else if (lastPartial.isNotEmpty()) "last_partial" else "empty",
                "segments" to segments.size,
                "confidence" to scores?.firstOrNull()?.toDouble(),
            )))
        }

        override fun onSegmentResults(segmentResults: Bundle) {
            if (done) return
            val text = segmentResults.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()
            log("segment_results", "text_chars" to text?.length, "last_partial_chars" to lastPartial.length)
            // An empty segment result after partials: keep the partial, as onResults does.
            (text?.takeIf { it.isNotBlank() } ?: lastPartial.takeIf { it.isNotBlank() })?.let { segments += it }
            lastPartial = ""
        }

        override fun onEndOfSegmentedSession() {
            if (done) return
            log("end_of_segmented_session", "segments" to segments.size, "last_partial_chars" to lastPartial.length)
            complete(RecognitionResult.of(joined(lastPartial), mapOf(
                "final_source" to if (segments.isNotEmpty() || lastPartial.isNotEmpty()) "segments" else "empty",
                "segments" to segments.size,
            )))
        }

        override fun onEvent(eventType: Int, params: Bundle?) = log("event", "type" to eventType)
    }

    companion object {
        const val NO_ON_DEVICE_SERVICE = "no on-device recognition service"

        /** The failure of the sessions still open when the recognizer is released. */
        const val RELEASED = "recognizer released"

        private const val CALLBACK_THREAD = "koe-sys-stt"
        private val END = ShortArray(0)
        private const val NO_ANSWER = -1
        private val RECREATE_ON = setOf(
            SpeechRecognizer.ERROR_CLIENT,
            SpeechRecognizer.ERROR_RECOGNIZER_BUSY,
            SpeechRecognizer.ERROR_SERVER_DISCONNECTED,
        )

        private fun recognizerIntent(locale: Locale): Intent = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
            putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            putExtra(RecognizerIntent.EXTRA_LANGUAGE, locale.toLanguageTag())
            putExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE, true)
        }

        /**
         * Whether one of the service's language tags ([languages]) is [locale]: same language, and the same
         * country when both have one («es» matches «es-ES»; «es-MX» does not).
         */
        internal fun List<String>.anyMatches(locale: Locale): Boolean = any { tag ->
            val other = Locale.forLanguageTag(tag.replace('_', '-'))
            other.language == locale.language &&
                (other.country.isEmpty() || locale.country.isEmpty() || other.country.equals(locale.country, ignoreCase = true))
        }

        fun errorName(code: Int): String = when (code) {
            NO_ANSWER -> "NO_ANSWER"
            SpeechRecognizer.ERROR_NETWORK_TIMEOUT -> "NETWORK_TIMEOUT"
            SpeechRecognizer.ERROR_NETWORK -> "NETWORK"
            SpeechRecognizer.ERROR_AUDIO -> "AUDIO"
            SpeechRecognizer.ERROR_SERVER -> "SERVER"
            SpeechRecognizer.ERROR_CLIENT -> "CLIENT"
            SpeechRecognizer.ERROR_SPEECH_TIMEOUT -> "SPEECH_TIMEOUT"
            SpeechRecognizer.ERROR_NO_MATCH -> "NO_MATCH"
            SpeechRecognizer.ERROR_RECOGNIZER_BUSY -> "RECOGNIZER_BUSY"
            SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS -> "INSUFFICIENT_PERMISSIONS"
            SpeechRecognizer.ERROR_TOO_MANY_REQUESTS -> "TOO_MANY_REQUESTS"
            SpeechRecognizer.ERROR_SERVER_DISCONNECTED -> "SERVER_DISCONNECTED"
            SpeechRecognizer.ERROR_LANGUAGE_NOT_SUPPORTED -> "LANGUAGE_NOT_SUPPORTED"
            SpeechRecognizer.ERROR_LANGUAGE_UNAVAILABLE -> "LANGUAGE_UNAVAILABLE"
            SpeechRecognizer.ERROR_CANNOT_CHECK_SUPPORT -> "CANNOT_CHECK_SUPPORT"
            SpeechRecognizer.ERROR_CANNOT_LISTEN_TO_DOWNLOAD_EVENTS -> "CANNOT_LISTEN_TO_DOWNLOAD_EVENTS"
            else -> "ERROR_$code"
        }
    }
}
