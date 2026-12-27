// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import ai.koecode.voice.time.FakeClock
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The gate: its pause and resume, the route margin, and the ways the app could hear itself. */
class PlaybackGateTest {
    private val clock = FakeClock()
    private val gate = PlaybackGate(clock)

    private var now: Long
        get() = clock.nowMs
        set(value) {
            clock.nowMs = value
        }

    @Test
    fun pausesWhilePlayingAndResumesAfterEndPlusLatencyPlusMargin() {
        assertNull(gate.poll())
        now = 1_000
        val tts = gate.playbackStarted("tts")
        assertEquals(PlaybackGate.Transition.Paused(listOf("tts")), gate.poll())
        now = 4_000
        assertNull(gate.poll())
        gate.playbackFinished(tts, outputLatencyMs = 80) // real end at 4000
        now = 4_229
        assertTrue(gate.isPaused())
        assertNull(gate.poll())
        now = 4_230
        assertEquals(PlaybackGate.Transition.Resumed(waitedMs = 230, outputLatencyMs = 80, marginMs = 150), gate.poll())
        assertFalse(gate.isPaused())
        assertNull(gate.poll())
    }

    @Test
    fun marginsAreConfigurableAndNeverNegative() {
        gate.speakerMarginMs = 500
        val t = gate.playbackStarted("tone")
        gate.poll()
        gate.playbackFinished(t, outputLatencyMs = 200, endedAtMs = 0)
        now = 699
        assertTrue(gate.isPaused())
        now = 700
        assertIs<PlaybackGate.Transition.Resumed>(gate.poll())
        gate.speakerMarginMs = -5
        gate.bluetoothMarginMs = -5
        assertEquals(0, gate.speakerMarginMs)
        assertEquals(0, gate.bluetoothMarginMs)
    }

    @Test
    fun bluetoothWaitsLonger() {
        // The speaker's 150 ms margin left the tail of the TTS audible on Bluetooth.
        gate.onBluetooth = true
        assertEquals(PlaybackGate.BLUETOOTH_MARGIN_MS, gate.marginMs)
        assertTrue(gate.marginMs >= PlaybackGate.SPEAKER_MARGIN_MS + 400)
        val tts = gate.playbackStarted("tts")
        gate.poll()
        gate.playbackFinished(tts, outputLatencyMs = 200, endedAtMs = 1_000)
        now = 1_000 + 200 + PlaybackGate.SPEAKER_MARGIN_MS
        assertTrue(gate.isPaused(), "the speaker's margin is not enough on Bluetooth")
        now = 1_000 + 200 + PlaybackGate.BLUETOOTH_MARGIN_MS
        assertEquals(
            PlaybackGate.Transition.Resumed(waitedMs = 200 + PlaybackGate.BLUETOOTH_MARGIN_MS, outputLatencyMs = 200, marginMs = 600),
            gate.poll(),
        )
        // Back on the speaker.
        gate.onBluetooth = false
        assertEquals(PlaybackGate.SPEAKER_MARGIN_MS, gate.marginMs)
    }

    @Test
    fun overlappingPlaybacksResumeAfterTheLastOne() {
        val tts = gate.playbackStarted("tts")
        val tone = gate.playbackStarted("tone")
        gate.poll()
        now = 100
        gate.playbackFinished(tone, outputLatencyMs = 0)
        now = 1_000
        assertTrue(gate.isPaused(), "tts still playing")
        gate.playbackFinished(tts, outputLatencyMs = 50)
        now = 1_199
        assertNull(gate.poll())
        now = 1_200
        assertIs<PlaybackGate.Transition.Resumed>(gate.poll())
    }

    @Test
    fun aStaleEndNeverReopensTheGateWhileANewerPlaybackSounds() {
        // The ready tone of message N ends while the TTS of message N+1 already plays.
        val tone = gate.playbackStarted("tone")
        gate.poll()
        now = 100
        val tts = gate.playbackStarted("tts")
        now = 200
        gate.playbackFinished(tone, outputLatencyMs = 0)
        now = 2_000
        assertTrue(gate.isPaused())
        assertNull(gate.poll())
        gate.playbackFinished(tts, outputLatencyMs = 0)
        now = 2_149
        assertTrue(gate.isPaused())
        now = 2_150
        assertIs<PlaybackGate.Transition.Resumed>(gate.poll())
    }

    @Test
    fun theLastEndWinsEvenWhenReportedFirst() {
        val a = gate.playbackStarted("tts")
        val b = gate.playbackStarted("tone")
        gate.poll()
        gate.playbackFinished(a, outputLatencyMs = 0, endedAtMs = 1_000)
        gate.playbackFinished(b, outputLatencyMs = 0, endedAtMs = 500) // reported late, ended earlier
        now = 1_149
        assertTrue(gate.isPaused())
        now = 1_150
        assertEquals(PlaybackGate.Transition.Resumed(waitedMs = 150, outputLatencyMs = 0, marginMs = 150), gate.poll())
    }

    @Test
    fun aSecondEndOfTheSameTokenIsIgnored() {
        // A playback stopped by a capture restart ends at the stop; its drained completion,
        // reported later, must not count as another end.
        val tts = gate.playbackStarted("tts")
        gate.poll()
        gate.playbackFinished(tts, outputLatencyMs = 0, endedAtMs = 100)
        val next = gate.playbackStarted("tts")
        gate.playbackFinished(tts, outputLatencyMs = 0, endedAtMs = 300)
        now = 5_000
        assertTrue(gate.isPaused(), "the next playback still holds the gate")
        gate.playbackFinished(next, outputLatencyMs = 0, endedAtMs = 5_000)
        now = 5_150
        assertIs<PlaybackGate.Transition.Resumed>(gate.poll())
    }

    @Test
    fun aPlaybackBetweenTwoPollsStillPausesOnce() {
        val tone = gate.playbackStarted("tone")
        gate.playbackFinished(tone, outputLatencyMs = 0, endedAtMs = 0)
        now = 10_000 // the next frame comes long after the resume deadline
        assertIs<PlaybackGate.Transition.Paused>(gate.poll())
        assertIs<PlaybackGate.Transition.Resumed>(gate.poll())
    }

    @Test
    fun unknownTokenIsIgnored() {
        gate.playbackFinished(42, outputLatencyMs = 0)
        assertFalse(gate.isPaused())
        assertFalse(gate.isPlaying)
    }

    @Test
    fun aNewListenerIgnoresPlaybacksThatEndedBeforeIt() {
        val tts = gate.playbackStarted("tts")
        gate.playbackFinished(tts, outputLatencyMs = 50, endedAtMs = 0)
        now = 10_000 // listening starts long after
        assertFalse(gate.attach())
        assertNull(gate.poll())
    }

    @Test
    fun aNewListenerStartsPausedWhileSomethingPlays() {
        val tts = gate.playbackStarted("tts")
        assertTrue(gate.isPlaying)
        assertTrue(gate.attach())
        assertNull(gate.poll()) // already paused: no new transition
        gate.playbackFinished(tts, outputLatencyMs = 0, endedAtMs = 100)
        assertFalse(gate.isPlaying)
        now = 250
        assertIs<PlaybackGate.Transition.Resumed>(gate.poll())
    }
}
