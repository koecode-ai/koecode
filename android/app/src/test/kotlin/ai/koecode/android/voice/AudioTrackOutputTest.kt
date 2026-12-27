// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackListener
import ai.koecode.voice.time.FakeClock
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** [AudioTrackOutput] on a fake sink: the turns of its playback thread driven by hand ([AudioTrackOutput.step]). */
class AudioTrackOutputTest {
    private val clock = FakeClock(1_000)
    private var nanos = 5_000_000_000L
    private val sinks = mutableListOf<FakeSink>()
    private val activity = mutableListOf<Boolean>()
    private var staleAfterDrain = false

    private val output = AudioTrackOutput(
        threadName = "test-out",
        openSink = { rate -> FakeSink(rate).also { sinks += it } },
        clock = clock,
        onActiveChanged = { activity += it },
        nanoTime = { nanos },
        startThread = false,
    )

    private class FakeSink(override val sampleRate: Int, val capacity: Int = 1_000) : PcmSink {
        val written = mutableListOf<Short>()
        var head = 0L
        var playCalls = 0
        var flushes = 0
        var released = false
        var stale = false
        var stamp: PresentedFrame? = null

        override fun play() {
            playCalls++
        }

        @Synchronized
        override fun write(samples: ShortArray, offset: Int, count: Int): Int {
            val room = (capacity - (written.size - head)).toInt().coerceAtLeast(0)
            val n = minOf(room, count)
            for (i in offset until offset + n) written += samples[i]
            return n
        }

        @Synchronized
        override fun headPosition(): Long = head

        override fun timestamp(): PresentedFrame? = stamp

        @Synchronized
        override fun pauseAndFlush() {
            flushes++
            written.clear()
            head = 0
        }

        override fun isStale(): Boolean = stale

        override fun release() {
            released = true
        }

        @Synchronized
        fun writtenFrames(): Int = written.size

        /** The mixer consumes everything written. */
        @Synchronized
        fun drain() {
            head = written.size.toLong()
        }
    }

    private class Recorder : PlaybackListener {
        var starts = 0
        val ends = mutableListOf<PlaybackEnd>()

        override fun onStarted() {
            starts++
        }

        override fun onEnded(end: PlaybackEnd) {
            ends += end
        }
    }

    private fun clip(frames: Int, rate: Int = 1_000) = PcmClip(ShortArray(frames) { (it + 1).toShort() }, rate)

    @Test
    fun clipsPlayBackToBackAndEachEndsOnceWhenTheHeadPassesItsLastFrame() {
        val first = Recorder()
        val second = Recorder()
        output.play(clip(300), "tts", first)
        output.play(clip(200), "tts", second)

        assertEquals(AudioTrackOutput.POLL_MS, output.step())
        val sink = sinks.single()
        assertEquals(500, sink.written.size)
        assertEquals(1, sink.playCalls)
        assertEquals(0, first.starts)

        sink.head = 299
        output.step()
        assertEquals(1, first.starts)
        assertTrue(first.ends.isEmpty())

        sink.head = 300
        output.step()
        assertEquals(1, first.ends.size)
        assertTrue(first.ends.single().completed)
        assertEquals(0, second.starts)

        sink.drain()
        output.step()
        output.step()
        assertEquals(1, second.starts)
        assertEquals(1, second.ends.size)
        assertTrue(second.ends.single().completed)
        assertEquals(1, first.ends.size)
        assertEquals(1, sinks.size)
    }

    @Test
    fun theOutputLatencyComesFromTheTimestampOfThePresentedFrames() {
        val listener = Recorder()
        output.play(clip(500), "tone.ready", listener)
        output.step()
        val sink = sinks.single()
        sink.drain()
        nanos += 500_000_000
        // Frame 400 left the speaker 10 ms ago: the last one (500) leaves 100 ms after it, 90 ms from now.
        sink.stamp = PresentedFrame(framePosition = 400, nanoTime = nanos - 10_000_000)
        clock.nowMs = 2_000
        output.step()

        val end = listener.ends.single()
        assertEquals(2_000, end.endedAtMs)
        assertEquals(90, end.outputLatencyMs)
        assertEquals(2_090, end.audibleEndMs)
    }

    @Test
    fun aTimestampFromBeforeThePlaybackStartedIsIgnored() {
        val listener = Recorder()
        output.play(clip(100), "tts", listener)
        output.step()
        // Left over from the stream before the last flush.
        sinks.single().stamp = PresentedFrame(framePosition = 0, nanoTime = nanos - 1)
        sinks.single().drain()
        output.step()
        assertEquals(0, listener.ends.single().outputLatencyMs)
    }

    @Test
    fun whatDoesNotFitIsWrittenInLaterTurns() {
        val listener = Recorder()
        output.play(clip(2_500), "tts", listener)
        output.step()
        val sink = sinks.single()
        assertEquals(1_000, sink.written.size)
        sink.drain()
        output.step()
        assertEquals(2_000, sink.written.size)
        sink.drain()
        output.step()
        sink.drain()
        output.step()
        assertEquals(2_500, sink.written.size)
        assertTrue(listener.ends.single().completed)
    }

    @Test
    fun stopEndsWhatPlaysAndWhatWaitsAsNotCompletedAndFlushes() {
        val playing = Recorder()
        val queued = Recorder()
        output.play(clip(300), "tts", playing)
        output.step()
        sinks.single().head = 100
        output.step()
        output.play(clip(300), "tts", queued)
        output.stop()
        output.step()

        assertFalse(playing.ends.single().completed)
        assertFalse(queued.ends.single().completed)
        assertEquals(1, sinks.single().flushes)

        // A clip played after the stop plays normally, from frame 0.
        val after = Recorder()
        output.play(clip(100), "tts", after)
        output.step()
        sinks.single().drain()
        output.step()
        assertTrue(after.ends.single().completed)
        assertEquals(1, playing.ends.size)
    }

    @Test
    fun aClipAtAnotherRateWaitsForTheDrainAndGetsANewSink() {
        val tts = Recorder()
        val other = Recorder()
        output.play(clip(100, rate = 22_050), "tts", tts)
        output.play(clip(100, rate = 48_000), "tts", other)
        output.step()
        assertEquals(1, sinks.size)
        sinks[0].drain()
        output.step()
        assertTrue(tts.ends.single().completed)
        assertEquals(2, sinks.size)
        assertTrue(sinks[0].released)
        assertEquals(48_000, sinks[1].sampleRate)
        sinks[1].drain()
        output.step()
        assertTrue(other.ends.single().completed)
    }

    @Test
    fun aStaleSinkIsRebuiltBeforeTheNextClipOnlyWhenNothingPlays() {
        val first = Recorder()
        output.play(clip(100), "tts", first)
        output.step()
        sinks[0].stale = true
        val second = Recorder()
        output.play(clip(100), "tts", second)
        output.step()
        assertEquals(1, sinks.size) // The first clip still plays on it.
        sinks[0].drain()
        output.step()
        assertEquals(2, sinks.size)
        sinks[1].drain()
        output.step()
        assertTrue(first.ends.single().completed)
        assertTrue(second.ends.single().completed)
    }

    @Test
    fun aHeadThatStopsMovingFailsThePlaybackAndTheSinkIsReplaced() {
        val listener = Recorder()
        output.play(clip(100), "tts", listener)
        output.step()
        clock.nowMs += AudioTrackOutput.STALL_MS + 1
        output.step()
        assertFalse(listener.ends.single().completed)
        assertTrue(sinks[0].released)

        val next = Recorder()
        output.play(clip(100), "tts", next)
        output.step()
        assertEquals(2, sinks.size)
    }

    @Test
    fun aSinkThePlatformRefusesEndsTheClipAsNotCompleted() {
        val refusing = AudioTrackOutput("test-out", { error("no track") }, clock, startThread = false)
        val listener = Recorder()
        refusing.play(clip(100), "tts", listener)
        refusing.step()
        assertFalse(listener.ends.single().completed)
    }

    @Test
    fun theOutputIsActiveUntilItStayedDrainedForAWhile() {
        output.play(clip(100), "tts", Recorder())
        output.step()
        assertEquals(listOf(true), activity)
        sinks[0].drain()
        val wait = output.step()
        assertEquals(AudioTrackOutput.IDLE_RELEASE_MS, wait)
        assertEquals(listOf(true), activity)
        assertEquals(0, sinks[0].flushes)

        clock.nowMs += AudioTrackOutput.IDLE_RELEASE_MS
        assertNull(output.step())
        assertEquals(listOf(true, false), activity)
        assertEquals(1, sinks[0].flushes)
    }

    @Test
    fun aClipThatArrivesWhileDrainedFollowsOnTheSameStream() {
        val first = Recorder()
        output.play(clip(100), "tts", first)
        output.step()
        sinks[0].drain()
        output.step()
        val second = Recorder()
        output.play(clip(100), "tts", second)
        output.step()
        assertEquals(200, sinks[0].written.size)
        sinks[0].drain()
        output.step()
        assertTrue(second.ends.single().completed)
        assertEquals(listOf(true), activity)
    }

    @Test
    fun closeEndsWhatWaitsAndRejectsNewClips() {
        val queued = Recorder()
        output.play(clip(100), "tts", queued)
        output.close()
        assertFalse(queued.ends.single().completed)
        val late = Recorder()
        output.play(clip(100), "tts", late)
        assertFalse(late.ends.single().completed)
    }

    @Test
    fun onTheRealThreadTheEndArrivesOnce() {
        val sink = FakeSink(1_000)
        val threaded = AudioTrackOutput("test-out", { sink }, MonotonicNow)
        val ended = CountDownLatch(1)
        val ends = mutableListOf<PlaybackEnd>()
        threaded.play(
            clip(100),
            "tone.ready",
            object : PlaybackListener {
                override fun onEnded(end: PlaybackEnd) {
                    synchronized(ends) { ends += end }
                    ended.countDown()
                }
            },
        )
        // The fake mixer consumes everything once the clip is in.
        val deadline = System.currentTimeMillis() + 2_000
        while (sink.writtenFrames() < 100 && System.currentTimeMillis() < deadline) Thread.sleep(1)
        sink.drain()
        assertTrue(ended.await(2, TimeUnit.SECONDS))
        Thread.sleep(50)
        threaded.close()
        assertEquals(1, synchronized(ends) { ends.size })
        assertTrue(ends.single().completed)
    }

    private object MonotonicNow : ai.koecode.voice.time.MonotonicClock {
        override fun nowMs(): Long = System.nanoTime() / 1_000_000
    }
}
