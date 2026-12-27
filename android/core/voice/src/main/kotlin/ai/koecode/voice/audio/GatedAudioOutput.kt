// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

/**
 * An [AudioOutput] that keeps the [PlaybackGate] informed: every clip pauses the VAD from the moment it is
 * queued until its real end plus the route's latency and margin. Every playback of our own (TTS, tones)
 * goes through one, so the app never hears itself.
 *
 * The gate is told before [output] gets the clip (earlier than the first sample, never later) and before
 * [PlaybackListener.onEnded] reaches the caller, so whoever reacts to the end already finds the gate
 * draining.
 */
class GatedAudioOutput(private val output: AudioOutput, private val gate: PlaybackGate) : AudioOutput {
    override fun play(clip: PcmClip, kind: String, listener: PlaybackListener) {
        val token = gate.playbackStarted(kind)
        output.play(
            clip,
            kind,
            object : PlaybackListener {
                override fun onStarted() = listener.onStarted()

                override fun onEnded(end: PlaybackEnd) {
                    gate.playbackFinished(token, end.outputLatencyMs, end.endedAtMs)
                    listener.onEnded(end)
                }
            },
        )
    }

    override fun stop() = output.stop()
}
