//! `core:voice` `speech/TextToSpeechEngine`: the synthesizer's contract, its voices and how to speak.

use std::cmp::Ordering;
use std::fmt;

use crate::audio::PcmClip;
use crate::locale::Locale;

/// Why a sentence could not be synthesized.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TtsError(pub String);

impl fmt::Display for TtsError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for TtsError {}

/// A speech synthesizer that renders text to PCM and never plays it: [`super::TtsQueue`] plays the result on our
/// [`crate::audio::AudioOutput`], so the app knows when speech really ends (iPhone: `TTSProvider`). The
/// `sherpa-onnx` one is [`crate::sherpa::SherpaTts`].
pub trait TextToSpeechEngine: Send + Sync {
    /// The voices installed or offered, in any order: [`TtsVoice::ordered`] sorts them for the settings.
    fn voices(&self) -> Vec<TtsVoice>;

    /// Renders one sentence. Blocking, on a worker thread, one at a time. Fails when the engine fails or
    /// [`TextToSpeechEngine::cancel`] interrupts it.
    fn synthesize(&self, text: &str, settings: &SpeechSettings) -> Result<PcmClip, TtsError>;

    /// Gets the voice of `settings` ready, so the first sentence does not wait for it to load. Blocking, on the
    /// synthesis thread. Fails when the voice cannot load, as [`TextToSpeechEngine::synthesize`] would.
    fn prepare(&self, settings: &SpeechSettings) -> Result<(), TtsError>;

    /// Interrupts the synthesis in progress, if any («skip»).
    fn cancel(&self);
}

/// One voice of the engine.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct TtsVoice {
    pub id: String,
    pub name: String,
    pub locale: Locale,
    /// The engine's quality: higher is better (Android's `Voice.QUALITY_*`, 100–500).
    pub quality: i32,
    pub requires_network: bool,
    /// The id of the model it needs ([`crate::catalog::ModelArchive::id`]), when it is downloaded.
    pub model: Option<String>,
}

impl TtsVoice {
    /// The settings' order, as on the iPhone (by quality) plus our rule of no cloud: offline voices first, then the
    /// best quality, then by name.
    pub fn order(a: &TtsVoice, b: &TtsVoice) -> Ordering {
        a.requires_network
            .cmp(&b.requires_network)
            .then(b.quality.cmp(&a.quality))
            .then_with(|| a.name.cmp(&b.name))
    }

    /// `voices` of `language` (all when `None`; a language without region matches every region), ordered.
    pub fn ordered<'a>(
        voices: impl IntoIterator<Item = &'a TtsVoice>,
        language: Option<&Locale>,
    ) -> Vec<TtsVoice> {
        let mut out: Vec<TtsVoice> = voices
            .into_iter()
            .filter(|v| language.is_none_or(|l| Self::matches(&v.locale, l)))
            .cloned()
            .collect();
        out.sort_by(Self::order);
        out
    }

    fn matches(voice: &Locale, language: &Locale) -> bool {
        voice.language() == language.language()
            && (language.country().is_empty() || voice.country() == language.country())
    }
}

/// How to speak: the language shared with the recognizer, the chosen voice and the speed.
#[derive(Clone, Debug, PartialEq)]
pub struct SpeechSettings {
    locale: Locale,
    voice_id: Option<String>,
    speed: f32,
}

impl SpeechSettings {
    pub const MIN_SPEED: f32 = 0.5;
    pub const MAX_SPEED: f32 = 2.0;
    pub const DEFAULT_SPEED: f32 = 1.0;

    /// The engine's default voice of `locale`, at the normal speed.
    pub fn new(locale: Locale) -> Self {
        Self {
            locale,
            voice_id: None,
            speed: Self::DEFAULT_SPEED,
        }
    }

    /// `voice_id`: the [`TtsVoice::id`] chosen, or `None` for the engine's default voice of `locale`. `speed`: 1.0
    /// is the engine's normal speed; always kept within [`SpeechSettings::MIN_SPEED`]–[`SpeechSettings::MAX_SPEED`],
    /// as on the iPhone.
    pub fn with(locale: Locale, voice_id: Option<String>, speed: f32) -> Self {
        Self::new(locale).with_voice(voice_id).with_speed(speed)
    }

    /// These settings with `voice_id`.
    pub fn with_voice(self, voice_id: Option<String>) -> Self {
        Self { voice_id, ..self }
    }

    /// These settings at `speed`, clamped (NaN is the default speed).
    pub fn with_speed(self, speed: f32) -> Self {
        let speed = if speed.is_nan() {
            Self::DEFAULT_SPEED
        } else {
            speed.clamp(Self::MIN_SPEED, Self::MAX_SPEED)
        };
        Self { speed, ..self }
    }

    pub fn locale(&self) -> &Locale {
        &self.locale
    }

    pub fn voice_id(&self) -> Option<&str> {
        self.voice_id.as_deref()
    }

    pub fn speed(&self) -> f32 {
        self.speed
    }
}
