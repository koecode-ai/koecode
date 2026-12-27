// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.log
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.Wav
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TextToSpeechEngine
import ai.koecode.voice.speech.TtsVoice
import android.content.Context
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener
import android.speech.tts.Voice
import java.io.File
import java.io.IOException
import java.util.Locale
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong

/**
 * The system's `TextToSpeech` as a [TextToSpeechEngine] (iPhone `AppleTTSProvider`): each
 * sentence is rendered with `synthesizeToFile` and read back as PCM, never spoken by the engine, so
 * [ai.koecode.voice.speech.TtsQueue] plays it on our output and knows when it really ends.
 *
 * The engine binds on the main thread the first time it is needed; every call here blocks (the synthesis
 * worker, the debug commands), never on the main thread. One synthesis at a time.
 */
class SystemTextToSpeech(
    context: Context,
    private val logger: VoiceLogger = VoiceLogger.NONE,
    /** Where each sentence's WAV goes for the moment it takes to read it back. */
    private val workDir: File = File(context.cacheDir, WORK_DIR),
    /** The device has internet now: a network voice only speaks with it ([TtsVoice.speaking]). */
    private val isOnline: () -> Boolean = { true },
) : TextToSpeechEngine, AutoCloseable {
    private val appContext = context.applicationContext
    private val main = Handler(Looper.getMainLooper())

    private val initLock = Any()
    private var initStarted = false
    @Volatile private var initialized = CountDownLatch(1)
    @Volatile private var engine: TextToSpeech? = null
    @Volatile private var initStatus: Int? = null
    @Volatile private var closed = false

    /** One synthesis at a time: the engine settings (language, voice, speed) belong to it. */
    private val synthLock = Any()
    private val sequence = AtomicLong()
    @Volatile private var current: Pending? = null

    /** What the engine's voice was last set for, so it is only changed when that changes. */
    private data class VoiceKey(val locale: Locale, val voiceId: String?, val online: Boolean)

    private var appliedVoice: VoiceKey? = null
    /** The voice speaking: the chosen one, or the local one in its place ([TtsVoice.speaking]); null, the engine's. */
    private var speaking: TtsVoice? = null
    private var appliedSpeed: Float? = null
    private var appliedTo: TextToSpeech? = null

    /** Until when network voices are left aside (elapsed realtime): one just failed, though the device seems online. */
    private var networkVoicesBackAt = 0L

    /** Counts [cancel]s: one that comes between a failed network render and its local retry stops the retry too. */
    private val cancels = AtomicLong()

    private class Pending(val id: String) {
        val done = CountDownLatch(1)
        @Volatile var error: Int? = null
        @Volatile var cancelled = false
    }

    private val progress = object : UtteranceProgressListener() {
        override fun onStart(utteranceId: String) = Unit

        override fun onDone(utteranceId: String) {
            current?.takeIf { it.id == utteranceId }?.done?.countDown()
        }

        @Deprecated("Deprecated in Java")
        override fun onError(utteranceId: String) = onError(utteranceId, TextToSpeech.ERROR)

        override fun onError(utteranceId: String, errorCode: Int) {
            current?.takeIf { it.id == utteranceId }?.apply {
                error = errorCode
                done.countDown()
            }
        }

        override fun onStop(utteranceId: String, interrupted: Boolean) {
            current?.takeIf { it.id == utteranceId }?.apply {
                cancelled = true
                done.countDown()
            }
        }
    }

    /**
     * The engine's voices that can speak now: installed ones (offline or online), unordered. A cold engine
     * lists none for a moment after it binds (seen on the emulator): asked again for up to a second.
     */
    override fun voices(): List<TtsVoice> {
        val tts = ready() ?: return emptyList()
        var voices = installedVoices(tts)
        var retries = 0
        while (voices.isEmpty() && retries++ < VOICES_RETRIES) {
            Thread.sleep(VOICES_RETRY_MS)
            voices = installedVoices(tts)
        }
        return voices.map(::toTtsVoice)
    }

    private fun installedVoices(tts: TextToSpeech): List<Voice> =
        runCatching { tts.voices.orEmpty() }.getOrDefault(emptySet())
            .filter { TextToSpeech.Engine.KEY_FEATURE_NOT_INSTALLED !in it.features.orEmpty() }

    /**
     * Renders [text] with [settings]. A network voice that fails (the connection went, or is too slow) does not
     * cut the reading: the sentence is rendered again with the local voice in its place.
     */
    override fun synthesize(text: String, settings: SpeechSettings): PcmClip = synchronized(synthLock) {
        val tts = ready() ?: throw IOException("tts_unavailable (init status $initStatus)")
        val cancelsBefore = cancels.get()
        apply(tts, settings, isOnline() && SystemClock.elapsedRealtime() >= networkVoicesBackAt)
        try {
            render(tts, text)
        } catch (error: IOException) {
            if (speaking?.requiresNetwork != true || error is SynthesisCancelled) throw error
            // Local for a while: each sentence would wait for the network again (a captive Wi-Fi login, a weak signal).
            networkVoicesBackAt = SystemClock.elapsedRealtime() + NETWORK_PAUSE_MS
            logger.log("tts_network_fallback", "voice" to speaking?.id, "error" to error.message)
            apply(tts, settings, online = false)
            if (speaking?.requiresNetwork != false) throw error
            if (cancels.get() != cancelsBefore) throw SynthesisCancelled()
            render(tts, text)
        }
    }

    private fun render(tts: TextToSpeech, text: String): PcmClip {
        val id = "koe-tts-${sequence.incrementAndGet()}"
        workDir.mkdirs()
        val file = File(workDir, "$id.wav")
        val job = Pending(id)
        current = job
        val startedAt = SystemClock.elapsedRealtime()
        try {
            // A network voice waits little for the network: then the local one takes the sentence.
            val params = Bundle().apply {
                if (speaking?.requiresNetwork == true) putString(TextToSpeech.Engine.KEY_FEATURE_NETWORK_TIMEOUT_MS, NETWORK_TIMEOUT_MS.toString())
            }
            val rc = tts.synthesizeToFile(text, params, file, id)
            if (rc != TextToSpeech.SUCCESS) throw IOException("synthesizeToFile returned $rc")
            if (!job.done.await(SYNTH_TIMEOUT_S, TimeUnit.SECONDS)) {
                runCatching { tts.stop() }
                throw IOException("tts_timeout")
            }
            if (job.cancelled) throw SynthesisCancelled()
            job.error?.let { throw IOException("tts_error_$it") }
            val wav = Wav.read(file)
            if (wav.samples.isEmpty()) throw IOException("tts_empty")
            logger.log(
                "tts_synth",
                "chars" to text.length,
                "synth_ms" to SystemClock.elapsedRealtime() - startedAt,
                "audio_ms" to wav.durationMs,
                "sample_rate" to wav.sampleRate,
                "voice" to runCatching { tts.voice?.name }.getOrNull(),
            )
            return PcmClip(wav.samples, wav.sampleRate)
        } catch (error: IOException) {
            logger.log("tts_error", "chars" to text.length, "error" to error.message)
            throw error
        } finally {
            current = null
            file.delete()
        }
    }

    /** Interrupts the sentence being synthesized: [synthesize] throws [SynthesisCancelled]. */
    override fun cancel() {
        cancels.incrementAndGet()
        val job = current ?: return
        job.cancelled = true
        runCatching { engine?.stop() }
        job.done.countDown()
    }

    override fun close() {
        closed = true
        cancel()
        main.post {
            engine?.shutdown()
            engine = null
        }
    }

    /** The engine, bound and with our listener, or null when it cannot be used. Blocks until it binds. */
    private fun ready(): TextToSpeech? {
        check(Looper.myLooper() != Looper.getMainLooper()) { "SystemTextToSpeech blocks: not on the main thread" }
        if (closed) return null
        val latch = synchronized(initLock) {
            if (!initStarted) {
                initStarted = true
                initStatus = null
                val latch = CountDownLatch(1)
                initialized = latch
                val startedAt = SystemClock.elapsedRealtime()
                // The engine binds and calls back on the main thread; we only wait here.
                main.post {
                    engine = TextToSpeech(appContext) { status ->
                        initStatus = status
                        logger.log(
                            "tts_init",
                            "success" to (status == TextToSpeech.SUCCESS), "ms" to SystemClock.elapsedRealtime() - startedAt,
                        )
                        latch.countDown()
                    }.apply { setOnUtteranceProgressListener(progress) }
                }
            }
            initialized
        }
        if (!latch.await(INIT_TIMEOUT_S, TimeUnit.SECONDS)) {
            // Still binding: its callback may come later, and the next call waits for it again.
            logger.log("tts_error", "error" to "init_timeout")
            return null
        }
        if (initStatus == TextToSpeech.SUCCESS) return engine
        // The bind failed (the engine was updating, say): drop it, and the next call binds again.
        synchronized(initLock) {
            if (initialized === latch && initStarted) {
                initStarted = false
                val failed = engine
                engine = null
                main.post { failed?.shutdown() }
            }
        }
        return null
    }

    /**
     * Sets the language (shared with the recognizer), the voice that speaks ([TtsVoice.speaking]: local unless a
     * network one was chosen and the device is [online]) and the speed, when they changed. Under [synthLock].
     */
    private fun apply(tts: TextToSpeech, settings: SpeechSettings, online: Boolean) {
        if (tts !== appliedTo) {
            // A new engine (a failed bind was retried): nothing is set on it yet.
            appliedTo = tts
            appliedVoice = null
            appliedSpeed = null
        }
        val key = VoiceKey(settings.locale, settings.voiceId, online)
        if (key != appliedVoice) {
            val language = tts.setLanguage(settings.locale)
            if (language == TextToSpeech.LANG_MISSING_DATA || language == TextToSpeech.LANG_NOT_SUPPORTED) {
                throw IOException("tts_language_unavailable ${settings.locale.toLanguageTag()} ($language)")
            }
            // setLanguage picks the engine's default voice for it, which may need the network.
            val engineDefault = runCatching { tts.voice?.name }.getOrNull()
            val installed = installedVoices(tts).associateBy { it.name }
            val voice = TtsVoice.speaking(installed.values.map(::toTtsVoice), settings.locale, settings.voiceId, engineDefault, online)
            voice?.takeIf { it.id != engineDefault }?.let { installed[it.id] }?.let(tts::setVoice)
            logger.log(
                "tts_settings",
                "locale" to settings.locale.toLanguageTag(), "voice_id" to settings.voiceId, "online" to online,
                "engine_default" to engineDefault, "speaking" to voice?.id,
            )
            speaking = voice
            // A cold engine lists no voices for a moment: the next sentence chooses again.
            appliedVoice = key.takeIf { installed.isNotEmpty() }
        }
        if (settings.speed != appliedSpeed) {
            tts.setSpeechRate(settings.speed)
            appliedSpeed = settings.speed
        }
    }

    /** What [synthesize] throws when [cancel] interrupts it: told apart by its type, not by its message. */
    class SynthesisCancelled : IOException("tts_cancelled")

    companion object {
        const val WORK_DIR = "tts"

        const val INIT_TIMEOUT_S = 15L
        private const val VOICES_RETRIES = 5
        private const val VOICES_RETRY_MS = 200L

        /** A sentence is at most 300 characters (`SentenceSplitter`): seconds on any engine. */
        const val SYNTH_TIMEOUT_S = 30L

        /** How long a network voice waits for the network before the local one speaks instead. */
        const val NETWORK_TIMEOUT_MS = 2_500L

        /** How long network voices are left aside after one failed while the device seemed online. */
        const val NETWORK_PAUSE_MS = 60_000L

        fun toTtsVoice(voice: Voice): TtsVoice = TtsVoice(
            id = voice.name,
            name = voice.name,
            locale = voice.locale,
            quality = voice.quality,
            requiresNetwork = voice.isNetworkConnectionRequired,
        )
    }
}
