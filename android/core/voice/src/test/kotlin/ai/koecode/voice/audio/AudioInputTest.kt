// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import kotlin.math.ceil
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

/** The WAV reader, the pre-roll ring and the WAV source. */
class AudioInputTest {
    private fun tempWav(samples: ShortArray, rate: Int = Pcm.SAMPLE_RATE): File =
        File.createTempFile("koe", ".wav").apply {
            deleteOnExit()
            Wav.write(this, samples, rate)
        }

    @Test
    fun wavRoundTrip() {
        val samples = ShortArray(1000) { (it * 7 - 3000).toShort() }
        val data = Wav.read(Wav.encode(samples))
        assertEquals(16_000, data.sampleRate)
        assertEquals(1, data.channels)
        assertContentEquals(samples, data.samples)
    }

    @Test
    fun wavStereoIsDownmixedAndExtraChunksSkipped() {
        val frames = 4
        val data = ByteBuffer.allocate(12 + 8 + 16 + 8 + 3 + 1 + 8 + frames * 4).order(ByteOrder.LITTLE_ENDIAN)
        data.put("RIFF".toByteArray()).putInt(data.capacity() - 8).put("WAVE".toByteArray())
        data.put("fmt ".toByteArray()).putInt(16).putShort(1).putShort(2).putInt(16_000).putInt(64_000).putShort(4).putShort(16)
        data.put("LIST".toByteArray()).putInt(3).put(byteArrayOf(1, 2, 3)).put(0) // odd chunk + pad byte
        data.put("data".toByteArray()).putInt(frames * 4)
        repeat(frames) { data.putShort(100).putShort(300) }
        val wav = Wav.read(data.array())
        assertContentEquals(ShortArray(frames) { 200 }, wav.samples)
    }

    @Test
    fun wavRejectsNonPcm16() {
        val bytes = Wav.encode(ShortArray(10))
        ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).putShort(34, 8) // bits per sample
        assertFailsWith<WavFormatException> { Wav.read(bytes) }
    }

    @Test
    fun ringBufferKeepsTheNewestSamplesInOrder() {
        val ring = PcmRingBuffer(5)
        ring.write(shortArrayOf(1, 2, 3))
        assertContentEquals(shortArrayOf(1, 2, 3), ring.snapshot())
        ring.write(shortArrayOf(4, 5, 6, 7))
        assertContentEquals(shortArrayOf(3, 4, 5, 6, 7), ring.snapshot())
        ring.write(shortArrayOf(8, 9, 10, 11, 12, 13, 14))
        assertContentEquals(shortArrayOf(10, 11, 12, 13, 14), ring.snapshot())
        ring.clear()
        assertEquals(0, ring.snapshot().size)
    }

    @Test
    fun ringBufferWithoutCapacityIsAlwaysEmpty() {
        val ring = PcmRingBuffer(0)
        ring.write(shortArrayOf(1, 2, 3))
        assertEquals(0, ring.snapshot().size)
    }

    @Test
    fun wavSourceDeliversFixedFramesAsFastAsPossible() {
        val samples = ShortArray(1200) { it.toShort() }
        var slept = 0L
        val frames = mutableListOf<ShortArray>()
        WavFileSource(tempWav(samples), speed = 0.0, trailingSilenceSec = 0.064, sleepNanos = { slept += it })
            .run({ true }, {}, { frames += it })
        // 1200 samples + 1024 of silence = 2224 → 5 frames of 512, the last zero-padded.
        assertEquals(5, frames.size)
        assertTrue(frames.all { it.size == Pcm.FRAME_SAMPLES })
        assertEquals(512.toShort(), frames[1][0])
        assertEquals(0.toShort(), frames[2][1200 - 1024])
        assertEquals(0L, slept)
    }

    @Test
    fun wavSourcePacesRealTimeAndFaster() {
        val oneSecond = ShortArray(Pcm.SAMPLE_RATE)
        for (speed in listOf(1.0, 2.0)) {
            var clock = 0L
            WavFileSource(tempWav(oneSecond), speed = speed, nanoTime = { clock }, sleepNanos = { clock += it })
                .run({ true }, {}, {})
            val frames = ceil(Pcm.SAMPLE_RATE / Pcm.FRAME_SAMPLES.toDouble())
            val expected = frames * Pcm.FRAME_SAMPLES / Pcm.SAMPLE_RATE / speed * 1e9
            assertEquals(expected, clock.toDouble(), 1e6, "speed $speed")
        }
    }

    @Test
    fun wavSourceStopsWhenInactiveAndRejectsOtherRates() {
        var count = 0
        WavFileSource(tempWav(ShortArray(16_000))).run({ count < 3 }, {}, { count++ })
        assertEquals(3, count)
        val wrongRate = tempWav(ShortArray(100), rate = 44_100)
        assertFailsWith<WavFormatException> { WavFileSource(wrongRate).run({ true }, {}, {}) }
    }

    @Test
    fun samplesAreFloatsInRange() {
        assertContentEquals(floatArrayOf(-1f, 0f, 0.5f), Pcm.toFloats(shortArrayOf(Short.MIN_VALUE, 0, 16_384)))
    }
}
