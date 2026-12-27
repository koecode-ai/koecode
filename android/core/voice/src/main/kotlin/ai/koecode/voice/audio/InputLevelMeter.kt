// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import kotlin.math.log10
import kotlin.math.sqrt

/**
 * The microphone's level for a meter (voice mode's bar, the voice test): the loudest frame since the last
 * one told, told to [onLevel] at most every [INTERVAL_MS]. One thread (the capture thread) calls [note].
 */
class InputLevelMeter(private val onLevel: (Float) -> Unit) {
    private var peak = 0f
    private var toldAtMs = 0L

    /** Takes [frame], read at [nowMs]. */
    fun note(frame: ShortArray, nowMs: Long) {
        peak = maxOf(peak, level(rms(frame)))
        if (nowMs - toldAtMs < INTERVAL_MS) return
        val level = peak
        peak = 0f
        toldAtMs = nowMs
        onLevel(level)
    }

    companion object {
        /** How often the level is told. */
        const val INTERVAL_MS = 100L

        private const val FLOOR_DB = -50.0

        /** The RMS of [frame], 0–1 of full scale. */
        fun rms(frame: ShortArray): Double {
            if (frame.isEmpty()) return 0.0
            var sum = 0.0
            for (sample in frame) sum += sample.toDouble() * sample
            return sqrt(sum / frame.size) / Short.MAX_VALUE
        }

        /**
         * The meter's level of an RMS (0–1 of full scale): decibels from [FLOOR_DB] (0) to 0 dBFS (1), so
         * speech moves the meter and room noise barely does.
         */
        fun level(rms: Double): Float {
            if (rms <= 0.0) return 0f
            val db = 20 * log10(rms)
            return ((db - FLOOR_DB) / -FLOOR_DB).toFloat().coerceIn(0f, 1f)
        }
    }
}
