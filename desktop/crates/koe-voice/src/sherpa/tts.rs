//! The TTS: the voices of [`crate::catalog::TTS_VOICES`] through `sherpa-onnx`, Kokoro and Piper, with the
//! phonemes of espeak-ng ([`crate::phonemes`], from `piper-phonemize`), since `sherpa-onnx` 2.x no longer phonemizes. It renders one sentence to PCM and never plays it: [`crate::speech::TtsQueue`] plays the
//! result on our output, so the app knows when speech really ends.
//!
//! One model is loaded at a time (Kokoro's serves all its voices); choosing a voice of another model frees it first.
//! A voice needs its model installed: the model store says where, through the [`ModelDir`] it is given.

use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Instant;

use sherpa_onnx::{
    GenerationConfig, OfflineTts, OfflineTtsConfig, OfflineTtsKokoroModelConfig,
    OfflineTtsModelConfig, OfflineTtsVitsModelConfig,
};

use crate::audio::PcmClip;
use crate::catalog::{
    self, ModelArchive, TtsEngine, TtsVoiceSpec, VoiceQuality, ESPEAK_NG_DATA_DIR,
};
use crate::facts;
use crate::locale::Locale;
use crate::log::VoiceLog;
use crate::phonemes;
use crate::speech::{SpeechSettings, TextToSpeechEngine, TtsError, TtsVoice};

/// Where a model is installed now, or `None` (the model store's `installed_dir`).
pub type ModelDir = Arc<dyn Fn(&'static ModelArchive) -> Option<PathBuf> + Send + Sync>;

/// The error of a synthesis interrupted by [`TextToSpeechEngine::cancel`].
pub const CANCELLED: &str = "cancelled";

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// A catalog voice as the settings list it (Android's quality scale: 200 low, 300 normal, 400 high).
pub fn tts_voice(spec: &TtsVoiceSpec) -> TtsVoice {
    TtsVoice {
        id: spec.id.to_string(),
        name: spec.id.to_string(),
        locale: Locale::for_language_tag(spec.locale),
        quality: match spec.quality {
            VoiceQuality::Low => 200,
            VoiceQuality::Normal => 300,
            VoiceQuality::High => 400,
        },
        requires_network: false,
        model: Some(spec.model.id.to_string()),
    }
}

struct Loaded {
    model: &'static str,
    engine: Arc<OfflineTts>,
}

/// See the module.
pub struct SherpaTts {
    model_dir: ModelDir,
    log: Arc<dyn VoiceLog>,
    loaded: Mutex<Option<Loaded>>,
    /// Bumped by `cancel`: a synthesis started under another value stops.
    generation: Arc<AtomicU64>,
    threads: i32,
}

impl SherpaTts {
    /// Kokoro runs at RTF 0.22 with 4 threads on an M2 Max.
    pub const DEFAULT_THREADS: i32 = 4;

    pub fn new(model_dir: ModelDir, log: Arc<dyn VoiceLog>) -> Self {
        Self {
            model_dir,
            log,
            loaded: Mutex::new(None),
            generation: Arc::new(AtomicU64::new(0)),
            threads: Self::DEFAULT_THREADS,
        }
    }

    /// The voices whose model is installed, ordered for `language` (all when `None`).
    pub fn installed_voices(&self, language: Option<&Locale>) -> Vec<TtsVoice> {
        let installed: Vec<TtsVoice> = catalog::TTS_VOICES
            .iter()
            .filter(|v| (self.model_dir)(v.model).is_some())
            .map(tts_voice)
            .collect();
        TtsVoice::ordered(&installed, language)
    }

    /// The voice `settings` speak with: the chosen one when its model is installed and it speaks the language, else
    /// the first installed voice of the language in the settings' order. An error when there is none.
    pub fn voice_for(&self, settings: &SpeechSettings) -> Result<&'static TtsVoiceSpec, TtsError> {
        let language = settings.locale().language();
        let usable = |v: &&'static TtsVoiceSpec| {
            Locale::for_language_tag(v.locale).language() == language
                && (self.model_dir)(v.model).is_some()
        };
        if let Some(chosen) = settings.voice_id().and_then(catalog::voice).filter(usable) {
            return Ok(chosen);
        }
        self.installed_voices(Some(settings.locale()))
            .first()
            .and_then(|v| catalog::voice(&v.id))
            .or_else(|| {
                // A voice of the language in another region (es-MX asked, es-ES installed).
                let language_only = Locale::for_language_tag(language);
                self.installed_voices(Some(&language_only))
                    .first()
                    .and_then(|v| catalog::voice(&v.id))
            })
            .ok_or_else(|| TtsError(format!("no voice installed for {}", settings.locale())))
    }

    /// Frees the loaded model (voice off); the next sentence loads it again.
    pub fn release(&self) {
        if let Some(loaded) = lock(&self.loaded).take() {
            self.log
                .log("tts_released", facts![("model", loaded.model)]);
        }
    }

    fn engine_for(&self, voice: &'static TtsVoiceSpec) -> Result<Arc<OfflineTts>, TtsError> {
        let mut loaded = lock(&self.loaded);
        if let Some(l) = loaded.as_ref().filter(|l| l.model == voice.model.id) {
            return Ok(l.engine.clone());
        }
        *loaded = None;
        let dir = (self.model_dir)(voice.model)
            .ok_or_else(|| TtsError(format!("{} is not installed", voice.model.id)))?;
        phonemes::initialize(&dir.join(ESPEAK_NG_DATA_DIR)).map_err(TtsError)?;
        let started = Instant::now();
        let file = |name: &str| Some(dir.join(name).to_string_lossy().into_owned());
        let onnx = voice
            .model
            .files
            .iter()
            .find(|f| f.name.ends_with(".onnx"))
            .ok_or_else(|| TtsError(format!("{}: no .onnx", voice.model.id)))?;
        let mut model = OfflineTtsModelConfig {
            num_threads: self.threads,
            provider: Some("cpu".into()),
            ..Default::default()
        };
        match voice.engine {
            TtsEngine::Kokoro => {
                model.kokoro = OfflineTtsKokoroModelConfig {
                    model: file(onnx.name),
                    voices: file("voices.bin"),
                    tokens: file("tokens.txt"),
                    ..Default::default()
                };
            }
            TtsEngine::Piper => {
                model.vits = OfflineTtsVitsModelConfig {
                    model: file(onnx.name),
                    tokens: file("tokens.txt"),
                    noise_scale: 0.667,
                    noise_scale_w: 0.8,
                    length_scale: 1.0,
                    ..Default::default()
                };
            }
        }
        let config = OfflineTtsConfig {
            model,
            ..Default::default()
        };
        let engine =
            Arc::new(OfflineTts::create(&config).ok_or_else(|| {
                TtsError(format!("sherpa-onnx could not load {}", voice.model.id))
            })?);
        self.log.log(
            "tts_loaded",
            facts![
                ("model", voice.model.id),
                ("ms", started.elapsed().as_millis() as u64),
                ("sample_rate", engine.sample_rate()),
                ("threads", self.threads),
            ],
        );
        *loaded = Some(Loaded {
            model: voice.model.id,
            engine: engine.clone(),
        });
        Ok(engine)
    }
}

impl TextToSpeechEngine for SherpaTts {
    fn voices(&self) -> Vec<TtsVoice> {
        catalog::TTS_VOICES.iter().map(tts_voice).collect()
    }

    fn synthesize(&self, text: &str, settings: &SpeechSettings) -> Result<PcmClip, TtsError> {
        let generation = self.generation.load(Ordering::SeqCst);
        let voice = self.voice_for(settings)?;
        let engine = self.engine_for(voice)?;
        let rate = u32::try_from(engine.sample_rate())
            .ok()
            .filter(|&r| r > 0)
            .ok_or_else(|| TtsError(format!("{}: no sample rate", voice.model.id)))?;
        let sentences = phonemes::phonemize(text, voice.espeak_voice).map_err(TtsError)?;
        if sentences.is_empty() {
            return Ok(PcmClip::new(Vec::new(), rate));
        }
        let config = GenerationConfig {
            sid: voice.speaker,
            speed: settings.speed(),
            phoneme_codepoints: Some(sentences),
            ..Default::default()
        };
        let current = self.generation.clone();
        let go_on = move |_: &[f32], _: f32| current.load(Ordering::SeqCst) == generation;
        let audio = engine.generate_with_config("", &config, Some(go_on));
        if self.generation.load(Ordering::SeqCst) != generation {
            return Err(TtsError(CANCELLED.into()));
        }
        let audio = audio.ok_or_else(|| TtsError(format!("{} failed to speak", voice.id)))?;
        let samples = audio
            .samples()
            .iter()
            .map(|&s| (s * 32767.0).round().clamp(-32768.0, 32767.0) as i16)
            .collect();
        Ok(PcmClip::new(samples, rate))
    }

    /// Loads the model of `settings`' voice.
    fn prepare(&self, settings: &SpeechSettings) -> Result<(), TtsError> {
        let voice = self.voice_for(settings)?;
        self.engine_for(voice).map(|_| ())
    }

    fn cancel(&self) {
        self.generation.fetch_add(1, Ordering::SeqCst);
    }
}
