// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.FakeRecognizer
import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.QUIET
import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.SPEECH
import ai.koecode.voice.audio.AudioFrameSource
import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.audio.Utterance
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.time.FakeClock
import java.util.Locale
import kotlin.math.ceil
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertTrue

class CaptureRunTest {
    private val clock = FakeClock(1_000)
    private val recognizer = FakeRecognizer(RecognizerChoice.System) { RecognizerAvailability.Ready }
    private val events = mutableListOf<String>()
    private val levels = mutableListOf<Float>()

    private val pipeline = UtterancePipeline(
        detector = FakeDetector(),
        gate = null,
        clock = clock,
        listener = object : UtterancePipeline.Listener {
            override fun onSpeechStarted(id: Long) {
                events += "start:$id"
            }

            override fun onUtterance(id: Long, utterance: Utterance, streamed: Boolean) {
                events += "utterance:$id:${utterance.reason}"
            }

            override fun onDiscarded(id: Long, reason: String) {
                events += "discarded:$id:$reason"
            }
        },
        recognition = { RecognitionTarget(recognizer, RecognitionRequest(Locale.ROOT)) },
    )

    private val capture = CaptureRun(pipeline, clock) { levels += it }

    /** Delivers [frames], a frame every 32 ms of [clock], then fails with [failure] if any. */
    private inner class ListSource(private val frames: List<ShortArray>, private val failure: Exception? = null) : AudioFrameSource {
        override val label = "list"
        var ran = false
        var stops = 0

        override fun run(isActive: () -> Boolean, onStarted: (Map<String, Any?>) -> Unit, onFrame: (ShortArray) -> Unit) {
            ran = true
            onStarted(emptyMap())
            for (frame in frames) {
                if (!isActive()) return
                clock.nowMs += 32
                onFrame(frame)
            }
            failure?.let { throw it }
        }

        override fun stop() {
            stops++
        }
    }

    @Test
    fun `an input that ends confirms the utterance in progress, with the level on the way`() {
        val seen = mutableListOf<ShortArray>()
        val end = capture.run({ ListSource(List(5) { QUIET } + List(20) { SPEECH }) }, isActive = { true }, onFrame = { seen += it })

        assertEquals(CaptureRun.End.Ended(started = true), end)
        assertEquals(25, seen.size)
        assertEquals(listOf("start:1", "utterance:1:end_of_stream"), events)
        assertTrue(recognizer.sessions.single().finished)
        assertTrue(levels.isNotEmpty())
    }

    @Test
    fun `a run stopped mid-utterance drops it`() {
        var frames = 0
        val end = capture.run({ ListSource(List(30) { SPEECH }) }, isActive = { frames < 15 }, onFrame = { frames++ })

        assertEquals(CaptureRun.End.Ended(started = true), end)
        assertEquals(listOf("start:1", "discarded:1:stopped"), events)
        assertTrue(recognizer.sessions.single().cancelled)
    }

    @Test
    fun `a source that dies mid-utterance drops it and cancels its recognition`() {
        val died = CaptureException(CaptureException.Kind.DeadObject, "dead")
        val end = capture.run({ ListSource(List(15) { SPEECH }, failure = died) }, isActive = { true })

        assertEquals(CaptureRun.End.Failed(started = true, error = died), end)
        assertEquals(CaptureException.Kind.DeadObject, (end as CaptureRun.End.Failed).kind)
        // No result is awaited for an utterance whose input died.
        assertEquals(listOf("start:1", "discarded:1:stopped"), events)
        assertTrue(recognizer.sessions.single().cancelled)
    }

    @Test
    fun `a microphone held by another app fails before the start`() {
        val end = capture.run({ throw CaptureException(CaptureException.Kind.MicHeld, "held") }, isActive = { true })

        assertIs<CaptureRun.End.Failed>(end)
        assertFalse(end.started)
        assertEquals(CaptureException.Kind.MicHeld, end.kind)
        assertTrue(events.isEmpty())
    }

    @Test
    fun `a run no longer active once its source opened never runs it`() {
        val source = ListSource(List(20) { SPEECH })
        val end = capture.run({ source }, isActive = { false })

        assertEquals(CaptureRun.End.Abandoned, end)
        assertFalse(source.ran)
    }

    @Test
    fun `stop unblocks the source of the run in progress, and only while it runs`() {
        val source = ListSource(List(3) { QUIET })
        capture.run({ source }, isActive = { true }, onFrame = { capture.stop() })
        assertEquals(3, source.stops)

        capture.stop()
        assertEquals(3, source.stops)
    }

    @Test
    fun `a long dictation with pauses of nearly 3 s to think is one utterance, ended by a longer silence`() {
        // As the user dictated on the Pixel: long phrases with pauses to think, under the 3 s of a dictation.
        val dictation = seconds(12.0, SPEECH) + seconds(2.7, QUIET) + seconds(8.0, SPEECH) + seconds(2.9, QUIET) +
            seconds(6.0, SPEECH)
        val end = capture.run({ ListSource(dictation + seconds(3.5, QUIET) + seconds(1.0, QUIET)) }, isActive = { true })

        assertEquals(CaptureRun.End.Ended(started = true), end)
        assertEquals(listOf("start:1", "utterance:1:silence"), events)
        assertTrue(recognizer.sessions.single().finished)
    }

    private fun seconds(seconds: Double, frame: ShortArray) = List(ceil(seconds * Pcm.SAMPLE_RATE / Pcm.FRAME_SAMPLES).toInt()) { frame }

    @Test
    fun `quiet input gives no utterance`() {
        val end = capture.run({ ListSource(List(40) { QUIET }) }, isActive = { true })
        assertEquals(CaptureRun.End.Ended(started = true), end)
        assertTrue(events.isEmpty())
        assertTrue(recognizer.sessions.isEmpty())
    }
}
