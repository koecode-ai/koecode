// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import java.io.File

/**
 * One input of the voice pipeline: 16 kHz mono PCM 16-bit in frames of [Pcm.FRAME_SAMPLES]. The
 * microphone (`MicAudioSource` in the app) and a WAV file ([WavFileSource], for the tests and the debug
 * commands) feed exactly the same pipeline.
 */
interface AudioFrameSource {
    /** Short label for the event log ("mic:voice_recognition", "wav:p02_davefx.wav"). */
    val label: String

    /**
     * Blocks the calling thread (the capture thread, never the main one), delivering frames until the
     * input ends or [isActive] turns false. [onStarted] receives facts worth logging (buffer sizes, routed
     * device…).
     */
    fun run(isActive: () -> Boolean, onStarted: (Map<String, Any?>) -> Unit, onFrame: (ShortArray) -> Unit)

    /**
     * Called from another thread once [run]'s `isActive` turned false: unblocks a [run] stuck waiting for
     * input (a recorder that stopped delivering), so the capture thread is free for the next run. A source
     * that never blocks for long does nothing.
     */
    fun stop() {}
}

/**
 * Reads a WAV file. [speed]: 0 = as fast as possible, 1 = real time, 2 = twice real time.
 * [trailingSilenceSec] of zeros are appended so the last grace period can expire naturally.
 * Clock and sleep are injectable for tests.
 */
class WavFileSource(
    private val file: File,
    private val speed: Double = 0.0,
    private val trailingSilenceSec: Double = 0.0,
    private val nanoTime: () -> Long = System::nanoTime,
    private val sleepNanos: (Long) -> Unit = { Thread.sleep(it / 1_000_000, (it % 1_000_000).toInt()) },
) : AudioFrameSource {
    override val label get() = "wav:${file.name}"

    override fun run(isActive: () -> Boolean, onStarted: (Map<String, Any?>) -> Unit, onFrame: (ShortArray) -> Unit) {
        val wav = Wav.read(file)
        if (wav.sampleRate != Pcm.SAMPLE_RATE) {
            throw WavFormatException("need ${Pcm.SAMPLE_RATE} Hz, got ${wav.sampleRate} Hz (${file.name})")
        }
        val silence = Pcm.secondsToSamples(trailingSilenceSec)
        val total = wav.samples.size + silence
        onStarted(
            mapOf(
                "file" to file.absolutePath,
                "audio_ms" to wav.durationMs,
                "speed" to speed,
                "trailing_silence_ms" to Pcm.samplesToMs(silence.toLong()),
            ),
        )
        val frameNanos = Pcm.FRAME_SAMPLES * 1_000_000_000L / Pcm.SAMPLE_RATE
        val t0 = nanoTime()
        var frames = 0L
        for (frame in Pcm.frames(wav.samples, total)) {
            if (!isActive()) break
            frames++
            if (speed > 0) {
                val due = t0 + (frames * frameNanos / speed).toLong()
                val wait = due - nanoTime()
                if (wait > 0) sleepNanos(wait)
            }
            onFrame(frame)
        }
    }
}
