// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import kotlin.math.ceil
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** [UtteranceSegmenter], plus the config changing while it runs. */
class UtteranceSegmenterTest {
    private val frame = Pcm.FRAME_SAMPLES

    /** Feeds frames whose samples all equal the frame number, so audio can be traced back. */
    private class Harness(config: VadConfig = VadConfig()) {
        val events = mutableListOf<SegmenterEvent>()
        val streamed = mutableListOf<Short>()
        val states = mutableListOf<SpeechState>()
        val seg = UtteranceSegmenter(config, onEvent = { events += it }, onAudio = { streamed += it.toList() })
        var n = 0

        fun feed(frames: Int, speech: Boolean) = repeat(frames) {
            n++
            seg.process(ShortArray(Pcm.FRAME_SAMPLES) { n.toShort() }, speech)
            if (states.lastOrNull() != seg.state) states += seg.state
        }

        fun silence(seconds: Double) = feed(framesFor(seconds), false)

        fun speech(seconds: Double) = feed(framesFor(seconds), true)

        val confirmed get() = events.filterIsInstance<SegmenterEvent.Confirmed>().map { it.utterance }
        val discarded get() = events.filterIsInstance<SegmenterEvent.Discarded>()
    }

    private companion object {
        fun framesFor(seconds: Double) = ceil(seconds * Pcm.SAMPLE_RATE / Pcm.FRAME_SAMPLES).toInt()
    }

    @Test
    fun idleSpeakingGraceConfirmedWithPreRoll() {
        val h = Harness()
        h.silence(1.0)
        val startFrame = h.n + 1
        h.speech(1.0)
        assertEquals(SpeechState.Speaking, h.seg.state)
        h.silence(1.0)
        assertEquals(SpeechState.Grace, h.seg.state, "still in the grace period after 1 s")
        assertTrue(h.confirmed.isEmpty())
        h.silence(0.6)
        assertEquals(SpeechState.Idle, h.seg.state)
        assertEquals(listOf(SpeechState.Idle, SpeechState.Speaking, SpeechState.Grace, SpeechState.Idle), h.states)

        val u = h.confirmed.single()
        assertEquals("silence", u.reason)
        val preRoll = Pcm.secondsToSamples(0.4)
        assertEquals(preRoll, u.preRollSamples)
        // The pre-roll is the most recent 0.4 s before the start, oldest first.
        assertEquals((startFrame - 1).toShort(), u.samples[preRoll - 1])
        assertEquals(startFrame.toShort(), u.samples[preRoll])
        val speechFrames = framesFor(1.0)
        assertEquals(speechFrames.toLong() * frame, u.voicedSamples)
        assertEquals(preRoll + speechFrames * frame + Pcm.secondsToSamples(0.3), u.samples.size)
        assertEquals(u.speechStartSample - preRoll, u.startSample)
        assertEquals(u.speechStartSample + speechFrames * frame, u.speechEndSample)
        // Confirmed once 1.5 s of audio time passed since the speech end.
        assertTrue(u.confirmedAtSample - u.speechEndSample >= Pcm.secondsToSamples(1.5))
        assertTrue(u.confirmedAtSample - u.speechEndSample < Pcm.secondsToSamples(1.5) + frame)
        // What was streamed is exactly the utterance.
        assertContentEquals(u.samples, h.streamed.toShortArray())
        assertEquals(PcmClip(u.samples, Pcm.SAMPLE_RATE), u.toClip())
    }

    @Test
    fun eventsComeInIosOrder() {
        val h = Harness()
        h.silence(0.5)
        h.speech(0.6)
        h.silence(2.0)
        assertEquals(listOf("SpeechStart", "SpeechEnd", "Confirmed"), h.events.map { it::class.simpleName })
    }

    @Test
    fun preRollIsShorterWhenSpeechStartsRightAway() {
        val h = Harness()
        h.silence(0.1)
        h.speech(0.5)
        h.silence(2.0)
        assertEquals(framesFor(0.1) * frame, h.confirmed.single().preRollSamples)
    }

    @Test
    fun speechDuringGraceResumesTheSameUtterance() {
        val h = Harness()
        h.silence(0.5)
        h.speech(0.8)
        h.silence(1.0)
        h.speech(0.8)
        h.silence(2.0)
        val u = h.confirmed.single()
        assertEquals(1, h.events.count { it is SegmenterEvent.SpeechResumed })
        assertEquals(2L * framesFor(0.8) * frame, u.voicedSamples)
        // The pause stays inside the utterance (held back, then released on resume).
        val expected = u.preRollSamples + (2 * framesFor(0.8) + framesFor(1.0)) * frame + Pcm.secondsToSamples(0.3)
        assertEquals(expected, u.samples.size)
        assertContentEquals(u.samples, h.streamed.toShortArray())
    }

    @Test
    fun silenceLongerThanGraceSplitsInTwo() {
        val h = Harness()
        h.silence(0.5)
        h.speech(0.8)
        h.silence(1.7)
        h.speech(0.8)
        h.silence(2.0)
        assertEquals(2, h.confirmed.size)
        assertEquals(listOf(1, 2), h.confirmed.map { it.index })
        // The second pre-roll comes from the silence after the first utterance.
        assertEquals(Pcm.secondsToSamples(0.4), h.confirmed[1].preRollSamples)
    }

    @Test
    fun tooShortIsDiscarded() {
        // As iOS, the minimum counts from speech start to confirmation: only an utterance cut by
        // the end of the input before 0.3 s is too short with the default preset.
        val h = Harness()
        h.silence(0.5)
        h.feed(framesFor(0.3) - 1, true)
        h.seg.finish()
        assertTrue(h.confirmed.isEmpty())
        assertEquals("too_short", h.discarded.single().reason)
        assertEquals(SpeechState.Idle, h.seg.state)
    }

    @Test
    fun defaultPresetKeepsAShortSi() {
        // A synthesized «sí» is ~0.29 s voiced: the grace period counts towards the minimum (iOS).
        val h = Harness()
        h.silence(0.5)
        h.speech(0.2)
        h.silence(2.0)
        assertEquals(1, h.confirmed.size)
        assertTrue(h.discarded.isEmpty())
    }

    @Test
    fun permissionPresetKeepsAShortSiAndConfirmsSooner() {
        val h = Harness(VadPreset.Permission.config)
        h.silence(0.5)
        h.speech(0.15)
        h.silence(0.6)
        val u = h.confirmed.single()
        assertTrue(u.confirmedAtSample - u.speechEndSample < Pcm.secondsToSamples(0.5) + frame)
        assertEquals(Pcm.secondsToSamples(0.1), u.preRollSamples)
    }

    @Test
    fun finishConfirmsAtEndOfStream() {
        val h = Harness()
        h.silence(0.5)
        h.speech(0.6)
        h.silence(0.3)
        h.seg.finish()
        assertEquals("end_of_stream", h.confirmed.single().reason)
        val k = Harness()
        k.silence(0.5)
        k.speech(0.6)
        k.seg.finish()
        assertEquals("end_of_stream", k.confirmed.single().reason)
        assertEquals(SpeechState.Idle, k.seg.state)
    }

    @Test
    fun aDictationOfMinutesWithPausesToThinkIsOneUtterance() {
        val h = Harness()
        h.silence(0.5)
        // A minute and a half: phrases of 8 s with pauses of 1 s, and some of 2.5 s to think once past 10 s.
        repeat(10) { i ->
            h.speech(8.0)
            h.silence(if (i % 3 == 2) 2.5 else 1.0)
        }
        assertEquals(emptyList(), h.confirmed)
        h.silence(3.0)
        val utterance = h.confirmed.single()
        assertEquals("silence", utterance.reason)
        assertTrue(utterance.voicedMs >= 80_000)
    }

    @Test
    fun aShortPhraseStillEndsAfterTheUsersSilence() {
        val h = Harness(VadConfig.normal(1.5))
        h.silence(0.5)
        h.speech(3.0)
        h.silence(1.6)
        assertEquals("silence", h.confirmed.single().reason)
    }

    @Test
    fun maxLengthForcesConfirmation() {
        val h = Harness(VadConfig(maxUtteranceSec = 2.0))
        h.silence(0.5)
        h.speech(5.0)
        h.silence(2.0)
        assertTrue(h.confirmed.size >= 2)
        assertEquals("max_length", h.confirmed.first().reason)
        assertTrue(h.confirmed.first().samples.size <= Pcm.secondsToSamples(2.0) + frame)
    }

    @Test
    fun abortDropsTheUtteranceAndThePreRoll() {
        val h = Harness()
        h.silence(1.0)
        h.speech(0.5)
        h.seg.abort("playback")
        assertEquals("playback", h.discarded.single().reason)
        assertEquals(SpeechState.Idle, h.seg.state)
        h.speech(0.5)
        h.silence(2.0)
        assertEquals(0, h.confirmed.single().preRollSamples, "no pre-roll from before the pause")
    }

    @Test
    fun skipKeepsStreamPositions() {
        val h = Harness()
        h.silence(0.5)
        h.seg.skip(16_000)
        val before = h.seg.position
        h.speech(0.5)
        h.silence(2.0)
        assertEquals(before, h.confirmed.single().speechStartSample)
    }

    @Test
    fun aNewConfigAppliesFromTheNextFrameAndKeepsTheNewestPreRoll() {
        val h = Harness()
        h.silence(1.0)
        val startFrame = h.n + 1
        // A permission prompt starts: shorter pre-roll and grace.
        h.seg.config = VadPreset.Permission.config
        h.speech(0.5)
        h.silence(0.6)
        val u = h.confirmed.single()
        assertEquals(Pcm.secondsToSamples(0.1), u.preRollSamples)
        assertEquals((startFrame - 1).toShort(), u.samples[u.preRollSamples - 1], "the newest samples survive")
        assertTrue(u.confirmedAtSample - u.speechEndSample < Pcm.secondsToSamples(0.5) + frame)

        // Back to normal with the user's 2.5 s of silence: 1.5 s of silence no longer confirms.
        h.seg.config = VadConfig.normal(2.5)
        h.speech(0.5)
        h.silence(2.0)
        assertEquals(SpeechState.Grace, h.seg.state)
        h.silence(0.6)
        assertEquals(2, h.confirmed.size)
    }
}
