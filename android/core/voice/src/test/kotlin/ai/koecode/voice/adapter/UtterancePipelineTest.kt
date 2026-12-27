// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.FakeRecognizer
import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.QUIET
import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.SPEECH
import ai.koecode.voice.audio.AudioOutput
import ai.koecode.voice.audio.GatedAudioOutput
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.audio.PlaybackListener
import ai.koecode.voice.audio.Utterance
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.time.FakeClock
import java.util.Locale
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class UtterancePipelineTest {
    private val clock = FakeClock(1_000)
    private val gate = PlaybackGate(clock)
    private val detector = FakeDetector()
    private val recognizer = FakeRecognizer(RecognizerChoice.System) { RecognizerAvailability.Ready }
    private val events = mutableListOf<String>()
    private val utterances = mutableListOf<Utterance>()
    private var listening = true
    private var withRecognizer = true

    private val pipeline = UtterancePipeline(
        detector = detector,
        gate = gate,
        clock = clock,
        listener = object : UtterancePipeline.Listener {
            override fun onSpeechStarted(id: Long) {
                events += "start:$id"
            }

            override fun onUtterance(id: Long, utterance: Utterance, streamed: Boolean) {
                events += "utterance:$id:$streamed"
                utterances += utterance
            }

            override fun onDiscarded(id: Long, reason: String) {
                events += "discarded:$id:$reason"
            }

            override fun onResult(id: Long, result: RecognitionResult) {
                events += "result:$id:$result"
            }

            override fun onGate(transition: PlaybackGate.Transition) {
                events += "gate:${transition::class.simpleName}"
            }
        },
        listening = { listening },
        config = { VadConfig.normal() },
        recognition = { if (withRecognizer) RecognitionTarget(recognizer, RecognitionRequest(Locale.ROOT)) else null },
    ).apply { start() }

    private fun feed(frames: List<ShortArray>) = frames.forEach(pipeline::process)

    private fun phrase(speech: Int = 20, silence: Int = 60) = feed(List(speech) { SPEECH } + List(silence) { QUIET })

    @Test
    fun `an utterance streams pre-roll, speech and padding to its session, which finishes on confirmation`() {
        feed(List(10) { QUIET })
        phrase()
        assertEquals(listOf("start:1", "utterance:1:true"), events)
        val session = recognizer.sessions.single()
        assertTrue(session.finished)
        assertFalse(session.cancelled)
        // What the recognizer got is exactly the utterance: pre-roll + speech + post padding.
        assertContentEquals(utterances.single().samples, session.written())
        assertTrue(utterances.single().preRollSamples > 0)

        session.answer("hola")
        assertEquals("result:1:Transcribed(text=hola, facts={})", events.last())
    }

    @Test
    fun `without a recognizer the utterance is not streamed`() {
        withRecognizer = false
        phrase()
        assertEquals(listOf("start:1", "utterance:1:false"), events)
    }

    @Test
    fun `pausing the VAD mid-utterance cancels its session and empties the pre-roll`() {
        feed(List(10) { SPEECH })
        listening = false
        feed(List(5) { SPEECH })
        assertEquals(listOf("start:1", "discarded:1:vad_paused"), events)
        assertTrue(recognizer.sessions.single().cancelled)

        listening = true
        val resets = detector.resets
        phrase()
        // Listening again starts from silence, with no pre-roll from before the pause.
        assertEquals(resets + 1, detector.resets)
        assertEquals(0, utterances.single().preRollSamples)
    }

    @Test
    fun `our own playback makes it deaf until the end drains`() {
        val token = gate.playbackStarted("tts")
        phrase()
        assertEquals(listOf("gate:Paused"), events)
        assertTrue(recognizer.sessions.isEmpty())

        gate.playbackFinished(token, outputLatencyMs = 30, endedAtMs = clock.nowMs)
        phrase()
        assertEquals(listOf("gate:Paused"), events)

        clock.nowMs += 30 + PlaybackGate.SPEAKER_MARGIN_MS
        phrase()
        assertEquals(listOf("gate:Paused", "gate:Resumed", "start:1", "utterance:1:true"), events)
    }

    @Test
    fun `a playback that starts and ends between two frames still drops the speech in progress`() {
        feed(List(10) { SPEECH })
        val token = gate.playbackStarted("tone.tool")
        gate.playbackFinished(token, outputLatencyMs = 0, endedAtMs = clock.nowMs - 1_000)
        feed(listOf(SPEECH))
        assertEquals(listOf("start:1", "gate:Paused", "discarded:1:playback"), events)
    }

    @Test
    fun `stop drops the utterance in progress, finish confirms it`() {
        feed(List(10) { SPEECH })
        pipeline.stop()
        assertEquals(listOf("start:1", "discarded:1:stopped"), events)
        feed(List(10) { SPEECH })
        pipeline.finish()
        assertEquals("utterance:2:true", events.last())
    }

    @Test
    fun `a gated output pauses the gate from play until its real end`() {
        val raw = object : AudioOutput {
            var listener: PlaybackListener? = null

            override fun play(clip: PcmClip, kind: String, listener: PlaybackListener) {
                this.listener = listener
            }

            override fun stop() = Unit
        }
        val output = GatedAudioOutput(raw, gate)
        var ended: PlaybackEnd? = null
        output.play(PcmClip(ShortArray(10), 16_000), "tts", object : PlaybackListener {
            override fun onEnded(end: PlaybackEnd) {
                // The gate already knows when the caller hears the end.
                assertTrue(gate.isPaused(end.audibleEndMs))
                assertFalse(gate.isPlaying)
                ended = end
            }
        })
        assertTrue(gate.isPlaying)
        raw.listener!!.onEnded(PlaybackEnd(completed = true, endedAtMs = clock.nowMs, outputLatencyMs = 40))
        assertTrue(ended!!.completed)
        assertTrue(gate.isPaused(clock.nowMs + 40 + PlaybackGate.SPEAKER_MARGIN_MS - 1))
        assertFalse(gate.isPaused(clock.nowMs + 40 + PlaybackGate.SPEAKER_MARGIN_MS))
    }
}
