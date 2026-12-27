// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

/**
 * The per-frame speech/no-speech decision the [UtteranceSegmenter] is fed with. In
 * `:app`, `SileroVad` (sherpa-onnx, `assets/silero_vad.onnx`). Used from the capture thread only, closed on
 * it too.
 */
interface SpeechDetector : AutoCloseable {
    /** [frame]: exactly [Pcm.FRAME_SAMPLES] samples. True while the detector hears speech. */
    fun isSpeech(frame: ShortArray): Boolean

    /** Forgets the audio heard so far (its recurrent state): listening starts again from silence. */
    fun reset()

    override fun close() {}
}
