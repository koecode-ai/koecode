// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.time.MonotonicClock
import ai.koecode.voice.time.TimerScheduler
import ai.koecode.voice.tone.Tone

/**
 * The processing pulses while the agent works (Swift's processing feedback timer): every
 * [VoiceAudioAdapter.PROCESSING_CHECK_MS], a [pulse] if nothing sounded for [Tone.PROCESSING_SILENCE_MS].
 * Speech, tones and the start of processing count as sound ([noteSound]). Voice thread.
 *
 * @param canSound whether a pulse may sound now (voice enabled, speaker not muted).
 * @param speaking whether speech is queued or sounding (it counts as sound).
 */
internal class ProcessingPulses(
    private val clock: MonotonicClock,
    private val timers: TimerScheduler,
    private val canSound: () -> Boolean,
    private val speaking: () -> Boolean,
    private val pulse: () -> Unit,
) {
    private var lastSoundAtMs = 0L
    private var on = false

    /** Something sounded now. */
    fun noteSound() {
        lastSoundAtMs = clock.nowMs()
    }

    fun start() {
        stop()
        noteSound()
        on = true
        arm()
    }

    fun stop() {
        on = false
        timers.cancel(VoiceAudioAdapter.PROCESSING_FEEDBACK_KEY)
    }

    private fun arm() = timers.schedule(VoiceAudioAdapter.PROCESSING_FEEDBACK_KEY, VoiceAudioAdapter.PROCESSING_CHECK_MS) { check() }

    private fun check() {
        if (!on) return
        arm()
        if (!canSound()) return
        val now = clock.nowMs()
        if (speaking()) {
            lastSoundAtMs = now
            return
        }
        if (now - lastSoundAtMs >= Tone.PROCESSING_SILENCE_MS) {
            pulse()
            lastSoundAtMs = now
        }
    }
}
