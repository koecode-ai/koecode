// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.FakeRecognizer
import ai.koecode.voice.FakeTtsEngine
import ai.koecode.voice.ManualExecutor
import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.shared
import ai.koecode.voice.time.FakeClock
import ai.koecode.voice.time.FakeTimerScheduler
import ai.koecode.voice.tone.ToneSynth
import kotlinx.coroutines.Dispatchers
import java.util.Locale
import java.util.concurrent.Executor
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Fake audio services and threads for a [VoiceAudioAdapter] (alone, or inside the app's voice
 * coordinator): a voice thread the test drains by hand ([voice]; the test thread is the voice thread, as
 * the [FakeTimerScheduler] fires on it), a real capture thread fed frame by frame through [ScriptedSource],
 * and fakes for the routes, the VAD, the recognizers (the system's and Parakeet without its model), the
 * TTS and both outputs.
 */
open class FakeVoiceAudio(
    recognizerAvailability: RecognizerAvailability = RecognizerAvailability.Ready,
    voiceExecutor: Executor? = null,
) : AutoCloseable {
    val clock = FakeClock(1_000)
    val timers = FakeTimerScheduler(clock)
    val voice = ManualExecutor()
    val captureThread: ExecutorService = Executors.newSingleThreadExecutor { Thread(it, "koe-capture-test") }
    val gate = PlaybackGate(clock)
    val routes = FakeRoutes()
    val detectors = mutableListOf<FakeDetector>()
    val recognizer = FakeRecognizer(RecognizerChoice.System) { recognizerAvailability }
    val parakeet = FakeRecognizer(RecognizerChoice.Parakeet) { RecognizerAvailability.NeedsModel }
    val engine = FakeTtsEngine { PcmClip(ShortArray(160) { 100 }, 16_000) }
    val ttsOutput = FakeOutput(clock)
    val toneOutput = FakeOutput(clock)

    /** The one TTS queue and tones, as the app's `VoiceAudioGraph` builds them; synthesis runs on the caller. */
    val output = VoiceOutput(engine, ttsOutput, toneOutput, ToneSynth(16_000), gate, synthesis = Executor { it.run() })

    val services = VoiceAudioServices(
        routes = routes,
        loadDetector = { FakeDetector().also { detectors += it } },
        // Lent, as the app's VoiceAudioGraph lends them.
        recognizers = listOf(recognizer, parakeet).shared(),
        output = output,
        gate = gate,
    )

    val threads = VoiceAudioThreads(
        voice = voiceExecutor ?: voice,
        capture = captureThread,
        work = Dispatchers.Unconfined,
    )

    /** Runs what was posted to the voice thread, until nothing is left. */
    fun drain() = voice.drain()

    /** What [until] says of the state when it times out. */
    protected open fun describe(): String = ""

    /** Drains the voice thread until [condition] holds (the capture thread posts on its own time). */
    fun until(what: String = "condition", condition: () -> Boolean) {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5)
        while (true) {
            drain()
            if (condition()) return
            if (System.nanoTime() > deadline) throw AssertionError("timed out waiting for $what (${describe()})")
            voice.awaitWork(10)
        }
    }

    /** Lets the gate's drain after the last playback pass, so the VAD hears. */
    fun passGate() {
        timers.advanceBy(PlaybackGate.SPEAKER_MARGIN_MS + 50)
    }

    /** The source of the current capture run. */
    val source: ScriptedSource get() = routes.sources.last()

    /** One spoken phrase: [speechFrames] of speech, then enough silence for the grace period to end. */
    fun speak(speechFrames: Int = 20, silenceFrames: Int = 60) {
        source.feed(List(speechFrames) { SPEECH } + List(silenceFrames) { QUIET })
    }

    override fun close() {
        // A copy: the capture thread may still open a source while the test ends.
        synchronized(routes.sources) { routes.sources.toList() }.forEach { it.close() }
        captureThread.shutdownNow()
    }

    companion object {
        val ES: Locale = Locale.forLanguageTag("es-ES")

        /** Frames the [FakeDetector] hears as speech, as quiet (audible noise) and as dead silence. */
        val SPEECH = ShortArray(Pcm.FRAME_SAMPLES) { 1_000 }
        val QUIET = ShortArray(Pcm.FRAME_SAMPLES) { 3 }
        val ZEROS = ShortArray(Pcm.FRAME_SAMPLES)
    }
}
