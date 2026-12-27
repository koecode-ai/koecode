// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import java.util.concurrent.ConcurrentLinkedQueue

/**
 * Audio pushed into a live capture in place of the microphone's: the instrumented voice tests dictate a WAV
 * into voice mode this way (an emulator's microphone cannot be fed). The microphone keeps running, and each
 * of its frames is replaced by the next queued one while there are any, so the WAV sounds in real time and
 * the route, the recorder and its release are the real ones.
 */
class AudioFeed {
    private val frames = ConcurrentLinkedQueue<ShortArray>()

    /** Frames still to be delivered. */
    val pendingFrames: Int get() = frames.size

    /** Queues [samples] (16 kHz mono) after what is still queued, in frames of [Pcm.FRAME_SAMPLES] (the last zero-padded). */
    fun push(samples: ShortArray) {
        frames.addAll(Pcm.frames(samples))
    }

    /** Drops what is still queued. */
    fun clear() = frames.clear()

    /** [source], its frames replaced by the queued ones while there are any. */
    fun wrap(source: AudioFrameSource): AudioFrameSource = object : AudioFrameSource {
        override val label: String get() = "${source.label}+feed"

        override fun run(isActive: () -> Boolean, onStarted: (Map<String, Any?>) -> Unit, onFrame: (ShortArray) -> Unit) =
            source.run(isActive, onStarted) { frame -> onFrame(frames.poll() ?: frame) }

        override fun stop() = source.stop()
    }
}
