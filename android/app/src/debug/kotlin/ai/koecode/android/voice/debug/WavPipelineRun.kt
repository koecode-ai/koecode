// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice.debug

import ai.koecode.android.voice.VoiceLogger
import ai.koecode.connection.log
import ai.koecode.voice.adapter.CaptureRun
import ai.koecode.voice.adapter.RecognitionTarget
import ai.koecode.voice.adapter.UtterancePipeline
import ai.koecode.voice.audio.AudioFrameSource
import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.audio.Utterance
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.time.MonotonicClock
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

/** One utterance an input gave: where the VAD put it (audio time) and what the recognizer heard. */
data class HeardUtterance(
    val id: Long,
    val startMs: Long,
    val speechStartMs: Long,
    val speechEndMs: Long,
    val durationMs: Long,
    val voicedMs: Long,
    /** Why the VAD closed it: "silence", "max_length" or "end_of_stream". */
    val reason: String,
    /** The recognizer's result; null when the run had no recognizer. */
    val result: RecognitionResult?,
)

/**
 * An input through the whole voice pipeline, as voice mode runs it (VAD → segmenter → streaming recognition,
 * [UtterancePipeline]), with every step logged as a `KoeVoice` event: the debug `listen` command and the
 * instrumented `VoicePipelineDeviceTest` share it.
 *
 * [run] blocks the calling thread (never the main one) until the input ends and every streamed utterance has
 * its result.
 */
class WavPipelineRun(
    private val detector: SpeechDetector,
    private val clock: MonotonicClock,
    private val logger: VoiceLogger,
    /** The playback gate: the VAD stays deaf while our own audio sounds (null: always hears). */
    private val gate: PlaybackGate? = null,
) {
    /**
     * Feeds [source] to the pipeline with [config], transcribing each utterance with [target] (null: VAD
     * only), until the input ends or [isActive] turns false. A result that takes longer than [resultTimeoutMs]
     * after the input ended is a `Failed("timeout")`.
     */
    fun run(
        source: AudioFrameSource,
        config: VadConfig,
        target: RecognitionTarget?,
        isActive: () -> Boolean = { true },
        resultTimeoutMs: Long = DEFAULT_RESULT_TIMEOUT_MS,
    ): List<HeardUtterance> {
        val results = ConcurrentHashMap<Long, CompletableFuture<RecognitionResult>>()
        val heard = ArrayList<Pair<Long, Utterance>>()
        val streamedIds = HashSet<Long>()
        val listener = object : UtterancePipeline.Listener {
            override fun onSpeechStarted(id: Long) {
                // Before any result can come: the session only answers after finish().
                results[id] = CompletableFuture()
                logger.log("speech_started", "id" to id)
            }

            override fun onUtterance(id: Long, utterance: Utterance, streamed: Boolean) {
                heard += id to utterance
                if (streamed) streamedIds += id else results.remove(id)
                logger.log("utterance", utterance.facts(id) + ("streamed" to streamed))
            }

            override fun onDiscarded(id: Long, reason: String) {
                results.remove(id)
                logger.log("utterance_discarded", "id" to id, "reason" to reason)
            }

            override fun onPartial(id: Long, text: String) {
                logger.log("partial", "id" to id, "text" to text)
            }

            override fun onResult(id: Long, result: RecognitionResult) {
                results[id]?.complete(result)
                logger.log("transcript", result.facts(id))
            }

            override fun onGate(transition: PlaybackGate.Transition) {
                logger.log("gate", "transition" to transition.toString())
            }
        }
        val pipeline = UtterancePipeline(
            detector = detector,
            gate = gate,
            clock = clock,
            listener = listener,
            config = { config },
            recognition = { target },
        )
        val started = clock.nowMs()
        val end = CaptureRun(pipeline, clock).run(
            open = { source },
            isActive = isActive,
            onStarted = { facts -> logger.log("listen_source", linkedMapOf<String, Any?>("source" to source.label) + facts) },
        )
        if (end is CaptureRun.End.Failed) throw end.error
        val inputEnded = clock.nowMs()

        val deadline = inputEnded + resultTimeoutMs
        val out = heard.map { (id, utterance) ->
            val result = if (id in streamedIds) await(results.getValue(id), deadline) else null
            HeardUtterance(
                id = id,
                startMs = Pcm.samplesToMs(utterance.startSample),
                speechStartMs = Pcm.samplesToMs(utterance.speechStartSample),
                speechEndMs = Pcm.samplesToMs(utterance.speechEndSample),
                durationMs = utterance.durationMs,
                voicedMs = utterance.voicedMs,
                reason = utterance.reason,
                result = result,
            )
        }
        logger.log(
            "listen_done",
            "source" to source.label,
            "utterances" to out.size,
            "transcribed" to out.count { it.result is RecognitionResult.Transcribed },
            "input_ms" to inputEnded - started,
            "results_ms" to clock.nowMs() - inputEnded,
            "stopped" to !isActive(),
        )
        return out
    }

    private fun await(result: CompletableFuture<RecognitionResult>, deadline: Long): RecognitionResult = try {
        result.get((deadline - clock.nowMs()).coerceAtLeast(0), TimeUnit.MILLISECONDS)
    } catch (_: TimeoutException) {
        RecognitionResult.Failed(TIMEOUT)
    }

    private fun Utterance.facts(id: Long): Map<String, Any?> = linkedMapOf(
        "id" to id,
        "index" to index,
        "start_ms" to Pcm.samplesToMs(startSample),
        "speech_start_ms" to Pcm.samplesToMs(speechStartSample),
        "speech_end_ms" to Pcm.samplesToMs(speechEndSample),
        "duration_ms" to durationMs,
        "voiced_ms" to voicedMs,
        "pre_roll_ms" to preRollMs,
        "reason" to reason,
    )

    private fun RecognitionResult.facts(id: Long): Map<String, Any?> = when (this) {
        is RecognitionResult.Transcribed -> linkedMapOf<String, Any?>("id" to id, "text" to text)
        is RecognitionResult.Failed -> linkedMapOf<String, Any?>("id" to id, "error" to error)
    } + facts

    companion object {
        const val DEFAULT_RESULT_TIMEOUT_MS = 30_000L

        /** The error of a result that never came. */
        const val TIMEOUT = "timeout"
    }
}
