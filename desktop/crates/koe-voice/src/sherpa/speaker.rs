//! [`CamPlusEmbedder`]: the speaker filter's [`SpeakerEmbedder`] over sherpa-onnx's speaker embedding extractor, with
//! CAM++ ([`crate::catalog::CAMPPLUS_SV_EN_VOXCELEB`]). 29 ms per 3 s of speech on two threads of an Apple Silicon Mac
//! (the voice study).

use std::path::Path;

use sherpa_onnx::{SpeakerEmbeddingExtractor, SpeakerEmbeddingExtractorConfig};

use crate::audio::pcm;
use crate::engine::SpeakerEmbedder;

pub struct CamPlusEmbedder {
    extractor: SpeakerEmbeddingExtractor,
}

impl CamPlusEmbedder {
    /// The study's threads.
    pub const THREADS: i32 = 2;

    /// Loads the model file at `path`.
    pub fn load(path: &Path) -> Result<Self, String> {
        if !path.is_file() {
            return Err(format!("{} is not installed", path.display()));
        }
        let config = SpeakerEmbeddingExtractorConfig {
            model: Some(path.to_string_lossy().into_owned()),
            num_threads: Self::THREADS,
            debug: false,
            provider: Some("cpu".into()),
        };
        let extractor = SpeakerEmbeddingExtractor::create(&config)
            .ok_or_else(|| format!("{} did not load", path.display()))?;
        Ok(Self { extractor })
    }

    /// The size of its embeddings.
    pub fn dim(&self) -> usize {
        usize::try_from(self.extractor.dim()).unwrap_or(0)
    }
}

impl SpeakerEmbedder for CamPlusEmbedder {
    fn embed(&self, samples: &[i16]) -> Result<Vec<f32>, String> {
        let stream = self
            .extractor
            .create_stream()
            .ok_or("no embedding stream")?;
        let floats: Vec<f32> = samples.iter().map(|&s| f32::from(s) / 32_768.0).collect();
        stream.accept_waveform(pcm::SAMPLE_RATE as i32, &floats);
        stream.input_finished();
        if !self.extractor.is_ready(&stream) {
            return Err("too_short".into());
        }
        self.extractor
            .compute(&stream)
            .ok_or_else(|| "no embedding".into())
    }
}
