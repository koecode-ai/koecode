// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import java.io.File
import java.io.IOException
import java.nio.ByteBuffer
import java.nio.ByteOrder

class WavFormatException(message: String) : IOException(message)

data class WavData(val sampleRate: Int, val channels: Int, val samples: ShortArray) {
    val durationMs: Long get() = samples.size.toLong() * 1000 / sampleRate
}

/**
 * Minimal RIFF/WAVE reader and writer for PCM 16-bit. Stereo is downmixed to mono; any other
 * encoding or sample rate is rejected (scripts/voice/generate_audio.py writes the test WAVs at 16 kHz mono).
 */
object Wav {
    fun read(file: File): WavData = read(file.readBytes())

    fun read(bytes: ByteArray): WavData {
        val buf = ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN)
        if (bytes.size < 12 || tag(buf, 0) != "RIFF" || tag(buf, 8) != "WAVE") throw WavFormatException("not a RIFF/WAVE file")
        var pos = 12
        var format = -1
        var channels = 0
        var rate = 0
        var bits = 0
        while (pos + 8 <= bytes.size) {
            val id = tag(buf, pos)
            val size = buf.getInt(pos + 4).toLong() and 0xffffffffL
            val body = pos + 8
            when (id) {
                "fmt " -> {
                    format = buf.getShort(body).toInt() and 0xffff
                    channels = buf.getShort(body + 2).toInt()
                    rate = buf.getInt(body + 4)
                    bits = buf.getShort(body + 14).toInt()
                    // WAVE_FORMAT_EXTENSIBLE: the real format is the first 2 bytes of the sub-format GUID.
                    if (format == 0xFFFE && size >= 26) format = buf.getShort(body + 24).toInt() and 0xffff
                }
                "data" -> {
                    if (format != 1 || bits != 16) throw WavFormatException("need PCM 16-bit (format=$format bits=$bits)")
                    if (channels !in 1..2) throw WavFormatException("need mono or stereo (channels=$channels)")
                    // Some writers put 0 or 0xFFFFFFFF in a streamed data chunk: read to the end of the file.
                    val available = bytes.size - body
                    val length = if (size == 0L || size > available) available else size.toInt()
                    val frames = length / (2 * channels)
                    val out = ShortArray(frames)
                    for (i in 0 until frames) {
                        out[i] = if (channels == 1) {
                            buf.getShort(body + i * 2)
                        } else {
                            ((buf.getShort(body + i * 4) + buf.getShort(body + i * 4 + 2)) / 2).toShort()
                        }
                    }
                    return WavData(rate, 1, out)
                }
            }
            pos = body + size.toInt() + (size.toInt() and 1) // chunks are word-aligned
        }
        throw WavFormatException("no data chunk")
    }

    fun write(file: File, samples: ShortArray, sampleRate: Int = Pcm.SAMPLE_RATE) {
        file.parentFile?.mkdirs()
        file.writeBytes(encode(samples, sampleRate))
    }

    fun encode(samples: ShortArray, sampleRate: Int = Pcm.SAMPLE_RATE): ByteArray {
        val dataSize = samples.size * 2
        val buf = ByteBuffer.allocate(44 + dataSize).order(ByteOrder.LITTLE_ENDIAN)
        buf.put("RIFF".toByteArray()).putInt(36 + dataSize).put("WAVE".toByteArray())
        buf.put("fmt ".toByteArray()).putInt(16).putShort(1).putShort(1)
            .putInt(sampleRate).putInt(sampleRate * 2).putShort(2).putShort(16)
        buf.put("data".toByteArray()).putInt(dataSize)
        buf.put(Pcm.toLittleEndian(samples))
        return buf.array()
    }

    private fun tag(buf: ByteBuffer, at: Int): String =
        String(CharArray(4) { (buf.get(at + it).toInt() and 0xff).toChar() })
}
