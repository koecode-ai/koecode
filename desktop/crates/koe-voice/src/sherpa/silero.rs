//! Silero VAD through `sherpa-onnx` (Android's `SileroVad`), with the official `silero_vad.onnx` (MIT). sherpa-onnx
//! applies Silero's own hysteresis ([`SileroVad::THRESHOLD`], [`SileroVad::MIN_SILENCE_SEC`],
//! [`SileroVad::MIN_SPEECH_SEC`]); the [`crate::audio::UtteranceSegmenter`] adds the iPhone's grace period, minimum
//! duration and pre-roll on top, so the presets live there, not here. sherpa-onnx's segment queue is not
//! used and is drained every frame.

use std::path::Path;

use sherpa_onnx::{SileroVadModelConfig, VadModelConfig, VoiceActivityDetector};

use crate::audio::{pcm, SpeechDetector, VadConfig};

/// See the module. Loaded, used and dropped on the capture thread; loading takes a few tens of milliseconds and
/// happens when voice starts.
pub struct SileroVad {
    vad: VoiceActivityDetector,
}

impl SileroVad {
    pub const THRESHOLD: f32 = 0.5;
    pub const MIN_SILENCE_SEC: f32 = 0.25;
    pub const MIN_SPEECH_SEC: f32 = 0.1;
    /// Longer than the segmenter's cap ([`VadConfig::MAX_UTTERANCE_SEC`]): the segmenter decides where an utterance
    /// ends.
    pub const MAX_SPEECH_SEC: f32 = (VadConfig::MAX_UTTERANCE_SEC + 30.0) as f32;

    /// Silero from `model` (`silero_vad.onnx`).
    pub fn load(model: &Path) -> Result<Self, String> {
        if !model.is_file() {
            return Err(format!("{}: no such file", model.display()));
        }
        let config = VadModelConfig {
            silero_vad: SileroVadModelConfig {
                model: Some(model.to_string_lossy().into_owned()),
                threshold: Self::THRESHOLD,
                min_silence_duration: Self::MIN_SILENCE_SEC,
                min_speech_duration: Self::MIN_SPEECH_SEC,
                window_size: pcm::FRAME_SAMPLES as i32,
                max_speech_duration: Self::MAX_SPEECH_SEC,
            },
            sample_rate: pcm::SAMPLE_RATE as i32,
            num_threads: 1,
            provider: Some("cpu".into()),
            debug: false,
            ..Default::default()
        };
        let vad = VoiceActivityDetector::create(&config, Self::MAX_SPEECH_SEC + 1.0)
            .ok_or_else(|| format!("sherpa-onnx could not load Silero from {}", model.display()))?;
        Ok(Self { vad })
    }
}

impl SpeechDetector for SileroVad {
    fn is_speech(&mut self, frame: &[i16]) -> bool {
        self.vad.accept_waveform(&pcm::to_floats(frame));
        if !self.vad.is_empty() {
            self.vad.clear();
        }
        self.vad.detected()
    }

    fn reset(&mut self) {
        self.vad.reset();
    }
}
