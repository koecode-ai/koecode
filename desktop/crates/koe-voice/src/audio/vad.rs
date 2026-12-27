//! `core:voice` `audio/VadConfig` and `audio/SpeechDetector`.

/// The per-frame speech/no-speech decision the [`super::UtteranceSegmenter`] is fed with: Silero through
/// `sherpa-onnx`. Used from the capture thread only.
pub trait SpeechDetector: Send {
    /// `frame`: exactly [`super::pcm::FRAME_SAMPLES`] samples. True while the detector hears speech.
    fn is_speech(&mut self, frame: &[i16]) -> bool;

    /// Forgets the audio heard so far (its recurrent state): listening starts again from silence.
    fn reset(&mut self);
}

/// How the [`super::UtteranceSegmenter`] cuts speech into utterances: the iPhone's `VoiceDetectionConfig`
/// (`apple/Shared/VoiceDetectionConfig.swift`), same fields and defaults, plus [`VadConfig::max_utterance_sec`] and the
/// pause of a long dictation ([`VadConfig::long_speech_sec`], [`VadConfig::thinking_pause_sec`]).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct VadConfig {
    /// Silence after the VAD's speech end before the utterance is confirmed (the grace period).
    pub post_speech_silence_sec: f64,
    /// Speech start → confirmation (grace included, as iOS) below which an utterance is discarded as noise.
    pub min_speech_sec: f64,
    /// Pre-roll: audio kept from before the detected speech start.
    pub pre_speech_padding_sec: f64,
    /// Trailing audio kept after the speech end.
    pub post_speech_padding_sec: f64,
    /// Safety cap, Android's: an utterance this long is confirmed even if the VAD still hears speech (iOS has none).
    /// Minutes, so a long dictation is never cut: it only stops a VAD that hears noise as speech forever.
    pub max_utterance_sec: f64,
    /// Speech after which the utterance is a dictation, whose pauses to think last longer
    /// ([`VadConfig::thinking_pause_sec`]).
    pub long_speech_sec: f64,
    /// The silence that ends a dictation ([`VadConfig::long_speech_sec`] of speech): this or
    /// [`VadConfig::post_speech_silence_sec`], the longer ([`VadConfig::dictation_silence_sec`]). A short phrase still
    /// goes after the user's silence; a long one waits while they think.
    pub thinking_pause_sec: f64,
}

impl Default for VadConfig {
    fn default() -> Self {
        Self {
            post_speech_silence_sec: 1.5,
            min_speech_sec: 0.3,
            pre_speech_padding_sec: 0.4,
            post_speech_padding_sec: 0.3,
            max_utterance_sec: Self::MAX_UTTERANCE_SEC,
            long_speech_sec: 10.0,
            thinking_pause_sec: 3.0,
        }
    }
}

impl VadConfig {
    /// The iPhone's «Duración del silencio» slider: 0.5–3.0 s, 1.5 s by default.
    pub const USER_SILENCE_MIN_SEC: f64 = 0.5;
    pub const USER_SILENCE_MAX_SEC: f64 = 3.0;
    pub const USER_SILENCE_DEFAULT_SEC: f64 = 1.5;

    /// [`VadConfig::max_utterance_sec`]'s default: three minutes.
    pub const MAX_UTTERANCE_SEC: f64 = 180.0;

    /// The silence that ends a dictation (past [`VadConfig::long_speech_sec`] of speech); a shorter utterance ends
    /// after [`VadConfig::post_speech_silence_sec`].
    pub fn dictation_silence_sec(&self) -> f64 {
        self.post_speech_silence_sec.max(self.thinking_pause_sec)
    }

    /// This config with the user's silence setting as its grace period, clamped to the range of the iPhone's slider.
    /// The iPhone applies it on top of the default preset.
    pub fn with_user_silence(self, seconds: f64) -> Self {
        let seconds = if seconds.is_nan() {
            Self::USER_SILENCE_DEFAULT_SEC
        } else {
            seconds
        };
        Self {
            post_speech_silence_sec: seconds
                .clamp(Self::USER_SILENCE_MIN_SEC, Self::USER_SILENCE_MAX_SEC),
            ..self
        }
    }

    /// The config of normal listening: the default preset with the user's silence. While a permission waits for an
    /// answer the iPhone uses [`VadPreset::Permission`] instead.
    pub fn normal(user_silence_sec: f64) -> Self {
        VadPreset::Default
            .config()
            .with_user_silence(user_silence_sec)
    }
}

/// The iPhone's presets of `VoiceDetectionConfig`, with the same values.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum VadPreset {
    /// `.default`.
    Default,
    /// `.fast`: short commands, less latency.
    Fast,
    /// `.dictation`: long dictation with natural pauses.
    Dictation,
    /// `.relaxed`: users who speak slowly.
    Relaxed,
    /// `.permission`: very short answers («sí», «permitir», «siempre»).
    Permission,
}

impl VadPreset {
    pub const ALL: [VadPreset; 5] = [
        VadPreset::Default,
        VadPreset::Fast,
        VadPreset::Dictation,
        VadPreset::Relaxed,
        VadPreset::Permission,
    ];

    pub fn config(self) -> VadConfig {
        let preset = |silence, min, pre, post| VadConfig {
            post_speech_silence_sec: silence,
            min_speech_sec: min,
            pre_speech_padding_sec: pre,
            post_speech_padding_sec: post,
            ..VadConfig::default()
        };
        match self {
            VadPreset::Default => VadConfig::default(),
            VadPreset::Fast => preset(0.8, 0.2, 0.3, 0.2),
            VadPreset::Dictation => preset(1.8, 0.5, 0.6, 0.5),
            VadPreset::Relaxed => preset(2.5, 0.4, 0.4, 0.5),
            VadPreset::Permission => preset(0.5, 0.1, 0.1, 0.1),
        }
    }
}
