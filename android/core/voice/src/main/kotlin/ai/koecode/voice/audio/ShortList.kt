// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

/** Growable ShortArray. */
internal class ShortList(initial: Int = 16_000) {
    private var data = ShortArray(initial)
    var size = 0
        private set

    operator fun get(index: Int): Short = data[index]

    fun add(values: ShortArray) {
        if (size + values.size > data.size) data = data.copyOf(maxOf(data.size * 2, size + values.size))
        System.arraycopy(values, 0, data, size, values.size)
        size += values.size
    }

    fun toArray(): ShortArray = data.copyOf(size)

    /** The first [count] samples, taken out: the rest moves to the front. */
    fun takeFirst(count: Int): ShortArray {
        val taken = data.copyOf(count)
        System.arraycopy(data, count, data, 0, size - count)
        size -= count
        return taken
    }

    fun clear() {
        size = 0
    }
}
