// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

/**
 * Mono PCM 16-bit at [sampleRate]: an utterance the VoiceFSM carries (Swift's `[Float]` of `speechEnded`
 * and `transcribeAudio`, at [Pcm.SAMPLE_RATE]), or audio we play ourselves (a TTS sentence at the engine's
 * 22.05 or 24 kHz, a tone at the device's native rate). Equal by content, so events and effects that carry
 * one compare like Swift's (a bare array compares by reference).
 */
class PcmClip(val samples: ShortArray, val sampleRate: Int = Pcm.SAMPLE_RATE) {
    init {
        require(sampleRate > 0) { "sampleRate $sampleRate" }
    }

    val durationMs: Long get() = samples.size.toLong() * 1000 / sampleRate

    override fun equals(other: Any?): Boolean =
        other is PcmClip && sampleRate == other.sampleRate && samples.contentEquals(other.samples)

    override fun hashCode(): Int = 31 * samples.contentHashCode() + sampleRate

    override fun toString(): String = "PcmClip(${samples.size} samples @ $sampleRate Hz)"
}

/**
 * Our own playback path (iPhone: the player nodes in `SharedAudioCapture`'s engine), so we know when the
 * audio really stopped sounding: the VAD stays deaf until then ([PlaybackGate]) and the VoiceFSM hears
 * `TtsFinishedSpeaking` and `ReadyToneCompleted` at the right moment.
 *
 * Clips play one after another in the order given, without gaps (a TTS message is several sentences). One
 * output per voice (TTS, tones), so a tone never waits behind a long answer. In `:app`, `AudioTrackOutput`.
 */
interface AudioOutput {
    /**
     * Queues [clip] after the clips already given. [kind] names it for the logs and the gate («tts»,
     * «tone.ready»). [listener] hears it start and end, each at most once, from any thread.
     */
    fun play(clip: PcmClip, kind: String, listener: PlaybackListener)

    /** Stops now: the clip that plays and the queued ones end with [PlaybackEnd.completed] false. */
    fun stop()
}

/** The life of one clip on an [AudioOutput]. */
interface PlaybackListener {
    /** Its first sample is about to sound. */
    fun onStarted() {}

    /** It ended: played to its last sample, or stopped. */
    fun onEnded(end: PlaybackEnd)
}

/** How a clip ended. */
data class PlaybackEnd(
    /** It played to its last sample (false when stopped or failed). */
    val completed: Boolean,
    /** When the output consumed its last frame, on the voice clock ([ai.koecode.voice.time.MonotonicClock]). */
    val endedAtMs: Long,
    /** What was still in the route's pipeline then (speaker, Bluetooth): it stopped sounding that much later. */
    val outputLatencyMs: Long,
) {
    /** When the last sample really left the speaker. */
    val audibleEndMs: Long get() = endedAtMs + outputLatencyMs
}
