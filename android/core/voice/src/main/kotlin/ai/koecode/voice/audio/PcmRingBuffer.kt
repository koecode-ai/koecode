// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

/**
 * Circular buffer of the last [capacity] samples: the pre-roll that is prepended to an utterance,
 * because the VAD reports speech start a few windows after the voice really begins.
 */
class PcmRingBuffer(val capacity: Int) {
    private val data = ShortArray(capacity)
    private var writePos = 0
    var size = 0
        private set

    fun write(samples: ShortArray, offset: Int = 0, length: Int = samples.size - offset) {
        if (capacity == 0) return
        var from = offset
        var count = length
        if (count >= capacity) { // only the tail survives
            from += count - capacity
            count = capacity
        }
        val first = minOf(count, capacity - writePos)
        System.arraycopy(samples, from, data, writePos, first)
        System.arraycopy(samples, from + first, data, 0, count - first)
        writePos = (writePos + count) % capacity
        size = minOf(capacity, size + count)
    }

    /** Oldest to newest. */
    fun snapshot(): ShortArray {
        if (size == 0) return ShortArray(0) // also a capacity of 0 (no pre-roll)
        val out = ShortArray(size)
        val start = (writePos - size + capacity) % capacity
        val first = minOf(size, capacity - start)
        System.arraycopy(data, start, out, 0, first)
        System.arraycopy(data, 0, out, first, size - first)
        return out
    }

    fun clear() {
        writePos = 0
        size = 0
    }
}
