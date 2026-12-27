// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import java.nio.ByteBuffer
import java.nio.ByteOrder

/**
 * The one format of the whole voice pipeline: 16 kHz, mono, PCM 16-bit, in frames of one Silero window.
 * The microphone, a WAV file and the recognizers all speak it.
 */
object Pcm {
    /** The rate of the VAD and the recognizers. */
    const val SAMPLE_RATE = 16_000

    /** Silero VAD window at 16 kHz (32 ms). Every [AudioFrameSource] delivers frames of this size. */
    const val FRAME_SAMPLES = 512

    fun samplesToMs(samples: Long): Long = samples * 1000 / SAMPLE_RATE

    fun secondsToSamples(seconds: Double): Int = Math.round(seconds * SAMPLE_RATE).toInt()

    /** PCM 16-bit to floats in [-1, 1), the input of Silero and of the recognizers. */
    fun toFloats(samples: ShortArray): FloatArray = FloatArray(samples.size) { samples[it] / 32768f }

    /** PCM 16-bit as little-endian bytes: a WAV's data, the system recognizer's pipe. */
    fun toLittleEndian(samples: ShortArray): ByteArray {
        val bytes = ByteBuffer.allocate(samples.size * 2).order(ByteOrder.LITTLE_ENDIAN)
        bytes.asShortBuffer().put(samples)
        return bytes.array()
    }

    /**
     * [samples] in frames of [FRAME_SAMPLES], covering [totalSamples] (more than [samples] pads with
     * silence); the last frame is zero-padded.
     */
    fun frames(samples: ShortArray, totalSamples: Int = samples.size): Sequence<ShortArray> = sequence {
        var from = 0
        while (from < totalSamples) {
            val frame = ShortArray(FRAME_SAMPLES)
            val count = (samples.size - from).coerceIn(0, FRAME_SAMPLES)
            if (count > 0) System.arraycopy(samples, from, frame, 0, count)
            yield(frame)
            from += FRAME_SAMPLES
        }
    }
}
