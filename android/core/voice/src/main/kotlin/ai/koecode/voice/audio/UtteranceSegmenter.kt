// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

/** iOS `SpeechState` (`SharedAudioCapture.swift`): idle → speaking → grace period; confirmation returns to idle. */
enum class SpeechState { Idle, Speaking, Grace }

/**
 * One confirmed utterance. [samples] = pre-roll + speech (+ pauses) + post padding; positions are
 * sample indices in the source stream (audio time, so they are exact for WAV files read fast).
 */
class Utterance(
    val index: Int,
    val samples: ShortArray,
    val preRollSamples: Int,
    /** Stream position of samples[0]. */
    val startSample: Long,
    val speechStartSample: Long,
    /** End of the last voiced frame (where the final grace period started). */
    val speechEndSample: Long,
    val confirmedAtSample: Long,
    val voicedSamples: Long,
    /** "silence" (grace expired), "max_length" or "end_of_stream". */
    val reason: String,
) {
    val durationMs get() = Pcm.samplesToMs(samples.size.toLong())
    val voicedMs get() = Pcm.samplesToMs(voicedSamples)
    val preRollMs get() = Pcm.samplesToMs(preRollSamples.toLong())

    /** The samples as the VoiceFSM's `SpeechEnded` carries them. */
    fun toClip(): PcmClip = PcmClip(samples)
}

sealed interface SegmenterEvent {
    data class SpeechStart(val atSample: Long, val preRollSamples: Int) : SegmenterEvent

    /** Speech came back during the grace period: same utterance, timer cancelled. */
    data class SpeechResumed(val atSample: Long, val graceSamples: Long) : SegmenterEvent

    /** The VAD heard the speech end: grace period starts. */
    data class SpeechEnd(val atSample: Long) : SegmenterEvent

    class Confirmed(val utterance: Utterance) : SegmenterEvent

    data class Discarded(val reason: String, val voicedSamples: Long, val atSample: Long) : SegmenterEvent
}

/**
 * Pure Kotlin port of the iOS speech state machine (`SharedAudioCapture`), driven by a per-frame speech
 * flag from Silero VAD. Not thread-safe: the capture thread
 * feeds it.
 *
 * Difference from iOS, on purpose: the grace timer counts audio time (samples), not wall time, so a WAV
 * read faster than real time segments exactly like the microphone. The minimum duration is measured as
 * in iOS, from speech start to confirmation (grace included): with the default preset it only rejects
 * utterances cut short by the end of the input. Counting voiced time instead dropped a synthesized «sí»
 * (288 ms voiced) in the test recordings.
 *
 * [onAudio] streams the utterance as it grows (pre-roll on start, then live frames; the grace frames are
 * held back and released on resume, or trimmed to the post padding on confirmation), for recognizers
 * that take audio while the user is still talking.
 */
class UtteranceSegmenter(
    config: VadConfig = VadConfig(),
    private val onEvent: (SegmenterEvent) -> Unit,
    private val onAudio: (ShortArray) -> Unit = {},
) {
    /**
     * The tuning in use. It can change between frames (the permission preset, the user's silence): the
     * thresholds apply from the next frame, and the pre-roll keeps its newest samples.
     */
    var config: VadConfig = config
        set(value) {
            if (value == field) return
            field = value
            applyConfig(value)
        }

    var state = SpeechState.Idle
        private set

    /** Samples consumed so far (stream position). */
    var position = 0L
        private set
    private var nextIndex = 1

    private var preRoll = PcmRingBuffer(0)
    private var silenceSamples = 0
    private var dictationSilenceSamples = 0
    private var longSpeech = 0
    private var minDuration = 0
    private var postPadding = 0
    private var maxSamples = 0

    private val utterance = ShortList()
    private val grace = ShortList()
    private var preRollSamples = 0
    private var utteranceStart = 0L
    private var speechStart = 0L
    private var speechEnd = 0L
    private var voiced = 0L

    init {
        applyConfig(config)
    }

    private fun applyConfig(config: VadConfig) {
        val kept = preRoll.snapshot()
        preRoll = PcmRingBuffer(Pcm.secondsToSamples(config.preSpeechPaddingSec)).apply { write(kept) }
        silenceSamples = Pcm.secondsToSamples(config.postSpeechSilenceSec)
        dictationSilenceSamples = Pcm.secondsToSamples(config.dictationSilenceSec)
        longSpeech = Pcm.secondsToSamples(config.longSpeechSec)
        minDuration = Pcm.secondsToSamples(config.minSpeechSec)
        postPadding = Pcm.secondsToSamples(config.postSpeechPaddingSec)
        maxSamples = Pcm.secondsToSamples(config.maxUtteranceSec)
    }

    fun process(frame: ShortArray, isSpeech: Boolean) {
        val start = position
        position += frame.size
        when (state) {
            SpeechState.Idle -> if (isSpeech) {
                val pre = preRoll.snapshot()
                preRoll.clear()
                utterance.clear()
                utterance.add(pre)
                utterance.add(frame)
                preRollSamples = pre.size
                utteranceStart = start - pre.size
                speechStart = start
                voiced = frame.size.toLong()
                state = SpeechState.Speaking
                onEvent(SegmenterEvent.SpeechStart(start, pre.size))
                if (pre.isNotEmpty()) onAudio(pre)
                onAudio(frame)
            } else {
                preRoll.write(frame)
            }
            SpeechState.Speaking -> if (isSpeech) {
                utterance.add(frame)
                voiced += frame.size
                onAudio(frame)
            } else {
                speechEnd = start
                grace.clear()
                grace.add(frame)
                state = SpeechState.Grace
                onEvent(SegmenterEvent.SpeechEnd(start))
            }
            SpeechState.Grace -> if (isSpeech) {
                val held = grace.toArray()
                grace.clear()
                utterance.add(held)
                utterance.add(frame)
                voiced += frame.size
                state = SpeechState.Speaking
                onEvent(SegmenterEvent.SpeechResumed(start, held.size.toLong()))
                if (held.isNotEmpty()) onAudio(held)
                onAudio(frame)
            } else {
                grace.add(frame)
                val silence = if (voiced >= longSpeech) dictationSilenceSamples else silenceSamples
                if (position - speechEnd >= silence) confirm("silence")
            }
        }
        if (state == SpeechState.Speaking && utterance.size >= maxSamples) {
            speechEnd = position
            grace.clear()
            confirm("max_length")
        }
    }

    /** End of input (end of a WAV file): an utterance in progress is confirmed now. */
    fun finish() {
        when (state) {
            SpeechState.Idle -> Unit
            SpeechState.Speaking -> {
                speechEnd = position
                grace.clear()
                confirm("end_of_stream")
            }
            SpeechState.Grace -> confirm("end_of_stream")
        }
    }

    /** Drops any utterance in progress (VAD paused for our own audio, listening stopped). */
    fun abort(reason: String) {
        if (state != SpeechState.Idle) onEvent(SegmenterEvent.Discarded(reason, voiced, position))
        reset()
    }

    /**
     * Back to idle with an empty pre-roll: nothing heard before this point is reused (the iPhone's
     * `pauseProcessing()` kept it, which was found to amplify self-hearing).
     */
    fun reset() {
        state = SpeechState.Idle
        utterance.clear()
        grace.clear()
        preRoll.clear()
        voiced = 0
    }

    /** Skips [samples] of stream time that were not fed (paused input), keeping positions exact. */
    fun skip(samples: Long) {
        position += samples
    }

    private fun confirm(reason: String) {
        val longEnough = position - speechStart >= minDuration
        val heldGrace = grace.toArray()
        val tail = minOf(postPadding, heldGrace.size)
        if (tail > 0) {
            val padding = heldGrace.copyOf(tail)
            utterance.add(padding)
            if (longEnough) onAudio(padding)
        }
        val voicedNow = voiced
        val samples = utterance.toArray()
        state = SpeechState.Idle
        utterance.clear()
        grace.clear()
        voiced = 0
        // The silence just heard becomes the pre-roll of the next utterance.
        preRoll.clear()
        preRoll.write(heldGrace)
        if (!longEnough) {
            onEvent(SegmenterEvent.Discarded("too_short", voicedNow, position))
            return
        }
        onEvent(
            SegmenterEvent.Confirmed(
                Utterance(
                    index = nextIndex++,
                    samples = samples,
                    preRollSamples = preRollSamples,
                    startSample = utteranceStart,
                    speechStartSample = speechStart,
                    speechEndSample = speechEnd,
                    confirmedAtSample = position,
                    voicedSamples = voicedNow,
                    reason = reason,
                ),
            ),
        )
    }
}
