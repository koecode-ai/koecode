// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice.debug

import ai.koecode.android.voice.VoiceAudioGraph
import ai.koecode.android.voice.debug.VoiceDebugCommand.RecognizerSpec
import ai.koecode.connection.log
import ai.koecode.voice.adapter.RecognitionTarget
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.WavFileSource
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.recognition.availability
import ai.koecode.voice.recognition.availabilityOrUnsupported
import ai.koecode.voice.recognition.effectiveRecognizer
import ai.koecode.voice.recognition.ofKind
import ai.koecode.voice.recognition.selectAndPrepare
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TtsQueue
import ai.koecode.voice.speech.TtsVoice
import ai.koecode.voice.tone.ToneSettings
import java.io.File
import java.util.Locale
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.runInterruptible

/**
 * Runs the [VoiceDebugCommand]s on the app's own [VoiceAudioGraph], off the main thread, and logs what happens as
 * `KoeVoice` JSON events. One `listen` at a time; the other commands run as they arrive.
 *
 * @param externalFiles where a relative `wav` path is looked for (the app's external files folder, where
 *   `adb push` can write).
 */
class VoiceDebugCommands(
    private val graph: VoiceAudioGraph,
    private val externalFiles: File?,
) {
    private val logger = graph.logger
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val listening = AtomicReference<Job?>(null)

    private val ttsListener = object : TtsQueue.Listener {
        override fun onStarted(message: TtsQueue.Message) {
            logger.log("tts_started", "message" to message.id)
        }

        override fun onFinished(message: TtsQueue.Message, outcome: TtsQueue.Outcome, idle: Boolean) {
            logger.log("tts_finished", "message" to message.id, "outcome" to outcome.toString(), "idle" to idle)
        }
    }

    /** The commands' client of voice's one TTS queue: `stop` drops only what they queued. */
    private val tts: TtsQueue.Client by lazy {
        graph.output.tts.client(SpeechSettings(VoiceDebugCommand.DEFAULT_LOCALE), ttsListener)
    }

    /** Runs [command] in the background; its events, and its failure if any, go to logcat. */
    fun submit(command: VoiceDebugCommand) {
        logger.log("command", "command" to command.toString())
        when (command) {
            is VoiceDebugCommand.Listen -> {
                val job = scope.launch(start = CoroutineStart.LAZY) { guarded(command) { listen(command) } }
                if (!listening.compareAndSet(null, job)) {
                    job.cancel()
                    return logger.log("command_error", "command" to "listen", "error" to "a listen is already running: stop it first")
                }
                job.invokeOnCompletion { listening.compareAndSet(job, null) }
                job.start()
            }
            VoiceDebugCommand.Stop -> {
                listening.getAndSet(null)?.cancel()
                tts.stop()
                logger.log("stopped", emptyMap())
            }
            else -> scope.launch { guarded(command) { run(command) } }
        }
    }

    private suspend fun guarded(command: VoiceDebugCommand, block: suspend () -> Unit) {
        try {
            block()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            logger.log("command_error", "command" to command.toString(), "error" to e.toString())
        }
    }

    private suspend fun run(command: VoiceDebugCommand) {
        when (command) {
            is VoiceDebugCommand.Speak -> speak(command)
            is VoiceDebugCommand.PlayTone -> {
                val asked = graph.clock.nowMs()
                graph.output.playTone(command.tone, ToneSettings(), speakerMuted = false) { end -> logToneEnd(command, asked, end) }
            }
            VoiceDebugCommand.Routes -> logger.log("routes", graph.routes.dump())
            is VoiceDebugCommand.Voices -> voices(command.locale)
            is VoiceDebugCommand.Recognizer -> recognizer(command)
            is VoiceDebugCommand.Listen, VoiceDebugCommand.Stop -> error("handled by submit")
        }
    }

    private suspend fun listen(command: VoiceDebugCommand.Listen) {
        val file = File(command.wav).let { if (it.isAbsolute || externalFiles == null) it else File(externalFiles, command.wav) }
        require(file.isFile) {
            // A folder adb creates under Android/data is the shell's, closed to the app.
            "no readable WAV at ${file.absolutePath} (a folder made by adb needs `adb shell chmod -R a+rwX <folder>`)"
        }
        val recognizer = recognizerFor(command.recognizer, command.locale)
        try {
            val detector = graph.loadDetector()
            detector.use {
                val coroutine = currentCoroutineContext()
                runInterruptible {
                    WavPipelineRun(detector, graph.clock, logger, graph.gate).run(
                        source = WavFileSource(file, speed = command.speed),
                        config = command.preset.config,
                        target = recognizer?.let { RecognitionTarget(it, RecognitionRequest(command.locale)) },
                        isActive = { coroutine.isActive },
                    )
                }
            }
        } finally {
            // Parakeet holds ~1 GB while loaded: freed as voice mode does when it ends.
            recognizer?.release()
        }
    }

    /** The recognizer [spec] asks for, ready for [locale]. */
    private suspend fun recognizerFor(spec: RecognizerSpec, locale: Locale): SpeechToText? = when (spec) {
        RecognizerSpec.VadOnly -> null
        RecognizerSpec.Effective -> {
            val selection = selectAndPrepare(RecognizerChoice.DEFAULT, locale, graph.recognizers) {
                logger.log("recognizer_selection", "locale" to locale.toLanguageTag(), "resolution" to it.resolution.toString())
            }
            selection.recognizer ?: throw IllegalStateException("no recognizer: ${selection.resolution}")
        }
        is RecognizerSpec.Only -> {
            val stt = graph.recognizers.ofKind(spec.choice)
            val availability = stt.availabilityOrUnsupported(locale)
            check(availability == RecognizerAvailability.Ready) { "${spec.choice} is not ready: $availability" }
            stt.prepare(locale)
            stt
        }
    }

    private fun speak(command: VoiceDebugCommand.Speak) {
        tts.settings = SpeechSettings(command.locale, command.voiceId, command.speed)
        val message = tts.speak(command.text)
        logger.log("tts_queued", "message" to message.id, "settings" to tts.settings.toString(), "chars" to command.text.length)
    }

    private fun logToneEnd(command: VoiceDebugCommand.PlayTone, askedAtMs: Long, end: PlaybackEnd?) {
        val name = VoiceDebugCommand.toneName(command.tone)
        if (end == null) return logger.log("tone_end", "tone" to name, "silenced" to true)
        logger.log(
            "tone_end",
            "tone" to name,
            "completed" to end.completed,
            "played_ms" to end.endedAtMs - askedAtMs,
            "output_latency_ms" to end.outputLatencyMs,
        )
    }

    private fun voices(locale: Locale?) {
        val voices = TtsVoice.ordered(graph.ttsEngine.voices(), locale)
        // One line each: logcat cuts a line at ~4 KB.
        voices.forEachIndexed { index, voice ->
            logger.log(
                "voice",
                "rank" to index + 1,
                "id" to voice.id,
                "name" to voice.name,
                "locale" to voice.locale.toLanguageTag(),
                "quality" to voice.quality,
                "requires_network" to voice.requiresNetwork,
            )
        }
        logger.log("voices", "locale" to locale?.toLanguageTag(), "count" to voices.size)
    }

    private suspend fun recognizer(command: VoiceDebugCommand.Recognizer) {
        val availability = graph.recognizers.availability(command.locale)
        availability.forEach { (kind, available) ->
            logger.log("recognizer", "recognizer" to kind, "locale" to command.locale.toLanguageTag(), "availability" to available.toString())
        }
        logger.log(
            "parakeet_model",
            "state" to graph.parakeetModels.state.value.toString(), "dir" to graph.parakeetModels.installedDir()?.absolutePath,
        )
        logger.log(
            "recognizer_selection",
            "choice" to command.choice, "resolution" to effectiveRecognizer(command.choice, availability).toString(),
        )
        if (command.install) {
            val system = graph.recognizers.ofKind(RecognizerChoice.System)
            logger.log("recognizer_install", "locale" to command.locale.toLanguageTag(), "requested" to system.requestInstall(command.locale))
        }
    }
}
