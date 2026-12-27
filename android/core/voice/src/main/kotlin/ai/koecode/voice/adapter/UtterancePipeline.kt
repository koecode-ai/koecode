// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.audio.SegmenterEvent
import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.audio.SpeechState
import ai.koecode.voice.audio.Utterance
import ai.koecode.voice.audio.UtteranceSegmenter
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognitionCallback
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognitionSession
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.time.MonotonicClock
import java.util.concurrent.atomic.AtomicLong

/** Where an utterance is transcribed while it is spoken. */
data class RecognitionTarget(val recognizer: SpeechToText, val request: RecognitionRequest)

/**
 * The capture thread's work for one capture run (iPhone: `SharedAudioCapture.processAudioBuffer` and its
 * speech state machine): each frame goes to the [detector] and the [UtteranceSegmenter], and the utterance
 * is streamed to a [RecognitionSession] from the moment speech starts (pre-roll first) until the VAD
 * confirms its end. The same pipeline serves voice mode and the debug commands that pass a WAV through.
 *
 * Deaf, with the utterance in progress dropped and the pre-roll emptied, while [listening] is false (the
 * VoiceFSM paused the VAD) or the [gate] is paused (our own audio sounds or is still draining). When it
 * hears again, the detector starts from silence.
 *
 * Not thread-safe: one capture thread drives it, through a [CaptureRun] ([start], [process], [finish] and [stop]).
 * [listening], [config] and [recognition] are read from it, once per frame or utterance; [listener] is
 * called on it, and on the recognizer's threads for [Listener.onPartial] and [Listener.onResult].
 *
 * @param ids where utterance ids come from: shared across runs, so a late result never matches a newer one.
 */
class UtterancePipeline(
    private val detector: SpeechDetector,
    private val gate: PlaybackGate?,
    private val clock: MonotonicClock,
    private val listener: Listener,
    private val listening: () -> Boolean = { true },
    private val config: () -> VadConfig = { VadConfig.normal() },
    private val recognition: () -> RecognitionTarget? = { null },
    private val ids: AtomicLong = AtomicLong(),
    private val takeDiscard: () -> Boolean = { false },
) {
    interface Listener {
        /** Speech started: utterance [id] is open (and streaming, when there was a recognizer). */
        fun onSpeechStarted(id: Long) {}

        /** The VAD confirmed the end of [id]; [streamed] when a recognizer has it and will give its result. */
        fun onUtterance(id: Long, utterance: Utterance, streamed: Boolean)

        /** [id] was dropped (too short, VAD paused, our own audio, capture stopped): no result will come. */
        fun onDiscarded(id: Long, reason: String) {}

        /** The recognizer's text so far for [id]. Recognizer thread. */
        fun onPartial(id: Long, text: String) {}

        /** The recognizer's final result for [id], once. Recognizer thread. */
        fun onResult(id: Long, result: RecognitionResult) {}

        /** The gate paused or resumed listening. */
        fun onGate(transition: PlaybackGate.Transition) {}
    }

    private val segmenter = UtteranceSegmenter(config(), ::onSegmenterEvent, ::onSegmenterAudio)
    private var current = 0L
    private var session: RecognitionSession? = null
    private var deaf = true

    /** The utterance in progress, if any. */
    val isInUtterance: Boolean get() = segmenter.state != SpeechState.Idle

    /** A new run: playbacks that ended before it do not pause it, and the detector starts from silence. */
    fun start() {
        gate?.attach()
        segmenter.reset()
        detector.reset()
        deaf = true
    }

    fun process(frame: ShortArray) {
        val now = clock.nowMs()
        val transition = gate?.poll(now)
        transition?.let(listener::onGate)
        val vadOn = listening()
        // A pause and its resume can both arrive between frames. Drop the old speech before processing this frame.
        if (takeDiscard() && !deaf) {
            segmenter.abort("vad_paused")
            deaf = true
        }
        val gated = gate != null && (gate.isPaused(now) || transition is PlaybackGate.Transition.Paused)
        if (!vadOn || gated) {
            if (!deaf) {
                deaf = true
                // Drops the utterance in progress and the pre-roll: nothing heard now is reused later.
                segmenter.abort(if (!vadOn) "vad_paused" else "playback")
            }
            segmenter.skip(frame.size.toLong())
            return
        }
        if (deaf) {
            deaf = false
            detector.reset()
        }
        segmenter.config = config()
        segmenter.process(frame, detector.isSpeech(frame))
    }

    /** The input ended (a WAV file): an utterance in progress is confirmed now. */
    fun finish() = segmenter.finish()

    /** The capture stopped: the utterance in progress is dropped. */
    fun stop() = segmenter.abort("stopped")

    private fun onSegmenterEvent(event: SegmenterEvent) {
        when (event) {
            is SegmenterEvent.SpeechStart -> {
                current = ids.incrementAndGet()
                session = openSession(current)
                listener.onSpeechStarted(current)
            }
            is SegmenterEvent.Confirmed -> {
                val streaming = session
                session = null
                val streamed = streaming != null && runCatching { streaming.finish() }.isSuccess
                listener.onUtterance(current, event.utterance, streamed)
            }
            is SegmenterEvent.Discarded -> {
                session?.let { runCatching { it.cancel() } }
                session = null
                listener.onDiscarded(current, event.reason)
            }
            is SegmenterEvent.SpeechEnd, is SegmenterEvent.SpeechResumed -> Unit
        }
    }

    private fun onSegmenterAudio(samples: ShortArray) {
        val streaming = session ?: return
        try {
            streaming.write(samples)
        } catch (e: Exception) {
            // The utterance is transcribed whole when it ends instead.
            runCatching { streaming.cancel() }
            session = null
        }
    }

    private fun openSession(id: Long): RecognitionSession? {
        val target = recognition() ?: return null
        val callback = object : RecognitionCallback {
            override fun onPartial(text: String) = listener.onPartial(id, text)

            override fun onResult(result: RecognitionResult) = listener.onResult(id, result)
        }
        return runCatching { target.recognizer.open(target.request, callback) }.getOrNull()
    }
}
