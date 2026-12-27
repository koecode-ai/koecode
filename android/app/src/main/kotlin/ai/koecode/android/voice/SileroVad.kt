// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.audio.VadConfig
import android.content.res.AssetManager
import com.k2fsa.sherpa.onnx.SileroVadModelConfig
import com.k2fsa.sherpa.onnx.Vad
import com.k2fsa.sherpa.onnx.VadModelConfig

/**
 * Silero VAD run by sherpa-onnx, with the official `silero_vad.onnx` (MIT) packaged in the app's assets.
 * sherpa-onnx applies Silero's own hysteresis
 * ([threshold], [minSilenceSec], [minSpeechSec]); the `UtteranceSegmenter` of `core:voice` adds the
 * iPhone's grace period, minimum duration and pre-roll on top, so the presets live there, not here.
 * sherpa-onnx's segment queue is not used and is drained every frame.
 *
 * Built, used and closed on the capture thread (`SpeechDetector`'s contract); loading takes a few tens of
 * milliseconds and happens when voice starts.
 *
 * @param assets the app's assets; [modelPath] is the model's path inside them.
 */
class SileroVad(
    assets: AssetManager,
    modelPath: String = MODEL_ASSET,
    val threshold: Float = 0.5f,
    val minSilenceSec: Float = 0.25f,
    val minSpeechSec: Float = 0.1f,
) : SpeechDetector {
    private val vad = Vad(
        assetManager = assets,
        config = VadModelConfig(
            sileroVadModelConfig = SileroVadModelConfig(
                model = modelPath,
                threshold = threshold,
                minSilenceDuration = minSilenceSec,
                minSpeechDuration = minSpeechSec,
                windowSize = Pcm.FRAME_SAMPLES,
                // Longer than the segmenter's maxUtteranceSec: the segmenter decides where an utterance ends.
                maxSpeechDuration = (VadConfig.MAX_UTTERANCE_SEC + 30).toFloat(),
            ),
            sampleRate = Pcm.SAMPLE_RATE,
            numThreads = 1,
            provider = "cpu",
            debug = false,
        ),
    )

    override fun isSpeech(frame: ShortArray): Boolean {
        vad.acceptWaveform(Pcm.toFloats(frame))
        if (!vad.empty()) vad.clear()
        return vad.isSpeechDetected()
    }

    override fun reset() = vad.reset()

    override fun close() = vad.release()

    companion object {
        /** The model in `src/main/assets` (~628 KB, MIT, from sherpa-onnx's `asr-models` release). */
        const val MODEL_ASSET = "silero_vad.onnx"
    }
}
