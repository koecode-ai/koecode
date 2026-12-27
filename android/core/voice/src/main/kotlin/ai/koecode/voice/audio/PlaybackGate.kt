// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import ai.koecode.voice.time.MonotonicClock

/**
 * Pauses the VAD while our own audio plays (TTS, tones), so the app never hears itself. Listening resumes
 * only after the real end of playback + the output latency of the route (what is still in the speaker or
 * Bluetooth pipeline) + a margin that depends on the route, closing the ways the iPhone was found to hear
 * itself:
 *
 * - **A stale end** (a stale «playback ended» re-arms the VAD while a newer playback sounds): the gate
 *   stays paused while any playback is active, and the last end wins: an end never moves the resume earlier.
 * - **An early end** (the end measured at the engine, not the speaker): the player reports the real end
 *   and the route's output latency, and on Bluetooth the margin is larger ([bluetoothMarginMs]).
 * - **A false end** (a playback stopped by a capture restart taken as a legitimate end): each playback has
 *   its own token, reported once; a second end of the same token (a drained completion) is ignored.
 *
 * A watchdog anchored at schedule time instead of the real end belongs to the player, which measures the
 * end at its `AudioTrack`.
 *
 * Thread-safe: players report from their threads, the capture thread polls once per frame.
 */
class PlaybackGate(
    private val clock: MonotonicClock,
    speakerMarginMs: Long = SPEAKER_MARGIN_MS,
    bluetoothMarginMs: Long = BLUETOOTH_MARGIN_MS,
) {
    sealed interface Transition {
        data class Paused(val reasons: List<String>) : Transition

        /** [waitedMs]: from the last real end of playback to the moment listening resumed. */
        data class Resumed(val waitedMs: Long, val outputLatencyMs: Long, val marginMs: Long) : Transition
    }

    /** Margin after the end of playback plus latency on the speaker, wired or USB outputs. */
    @Volatile
    var speakerMarginMs: Long = speakerMarginMs.coerceAtLeast(0)
        set(value) {
            field = value.coerceAtLeast(0)
        }

    /** Margin on a Bluetooth output, whose real latency is longer and less certain than it reports. */
    @Volatile
    var bluetoothMarginMs: Long = bluetoothMarginMs.coerceAtLeast(0)
        set(value) {
            field = value.coerceAtLeast(0)
        }

    /** Whether the output is Bluetooth now; the route service keeps it current. */
    @Volatile
    var onBluetooth: Boolean = false

    /** The margin of the current route. */
    val marginMs: Long get() = if (onBluetooth) bluetoothMarginMs else speakerMarginMs

    private val active = mutableMapOf<Long, String>()
    private var nextId = 1L
    private var resumeAtMs: Long? = null
    private var lastEndMs = 0L
    private var lastLatencyMs = 0L
    private var lastMarginMs = 0L
    private var reportedPaused = false

    /** A playback that started and ended between two polls still pauses the VAD once. */
    private var startedSincePoll = false

    /** Call right before writing audio to the output. Returns a token for [playbackFinished]. */
    @Synchronized
    fun playbackStarted(kind: String): Long {
        val id = nextId++
        active[id] = kind
        startedSincePoll = true
        return id
    }

    /**
     * Call when playback really ended (the `AudioTrack` played its last frame), or was stopped, with the
     * output latency of the current route. Only the first end of a token counts.
     */
    @Synchronized
    fun playbackFinished(token: Long, outputLatencyMs: Long, endedAtMs: Long = clock.nowMs()) {
        if (active.remove(token) == null) return
        val latency = outputLatencyMs.coerceAtLeast(0)
        val margin = marginMs
        val resumeAt = endedAtMs + latency + margin
        // The last end wins: an earlier one (another token, a late report) never brings the resume forward.
        if (resumeAt >= (resumeAtMs ?: Long.MIN_VALUE)) {
            resumeAtMs = resumeAt
            lastEndMs = endedAtMs
            lastLatencyMs = latency
            lastMarginMs = margin
        }
    }

    /** Whether the VAD must stay deaf now: something plays, or the last end has not drained yet. */
    @Synchronized
    fun isPaused(nowMs: Long = clock.nowMs()): Boolean = active.isNotEmpty() || resumeAtMs?.let { nowMs < it } == true

    /** Whether something is playing right now (not counting the drain after the end). */
    @get:Synchronized
    val isPlaying: Boolean get() = active.isNotEmpty()

    /**
     * A listener (a capture run) starts polling: playbacks that already ended before it do not pause it.
     * Returns whether it starts paused (something is playing or still draining).
     */
    @Synchronized
    fun attach(nowMs: Long = clock.nowMs()): Boolean {
        startedSincePoll = false
        reportedPaused = isPaused(nowMs)
        return reportedPaused
    }

    /** Reports a change since the last poll (pause starts, listening resumes), or null. */
    @Synchronized
    fun poll(nowMs: Long = clock.nowMs()): Transition? {
        val paused = isPaused(nowMs) || (startedSincePoll && !reportedPaused)
        startedSincePoll = false
        if (paused == reportedPaused) return null
        reportedPaused = paused
        return if (paused) {
            Transition.Paused(active.values.toList())
        } else {
            resumeAtMs = null
            Transition.Resumed(nowMs - lastEndMs, lastLatencyMs, lastMarginMs)
        }
    }

    companion object {
        /** The iPhone's fixed margin (`VoiceServicesAdapter`: output latency + 150 ms). */
        const val SPEAKER_MARGIN_MS = 150L

        /**
         * 150 ms plus 400–500 ms more on Bluetooth, whose real latency is longer than it reports. To be
         * measured with real Bluetooth headphones.
         */
        const val BLUETOOTH_MARGIN_MS = 600L
    }
}
