//! The one format of the whole voice pipeline (`core:voice` `audio/Pcm`): 16 kHz, mono, PCM 16-bit, in frames of
//! one Silero window. The microphone, a WAV file and the recognizer all speak it.

use std::fmt;

/// The rate of the VAD and the recognizer.
pub const SAMPLE_RATE: u32 = 16_000;

/// Silero VAD window at 16 kHz (32 ms). Every [`super::AudioFrameSource`] delivers frames of this size.
pub const FRAME_SAMPLES: usize = 512;

/// `samples` at [`SAMPLE_RATE`], in milliseconds (rounded down).
pub fn samples_to_ms(samples: i64) -> i64 {
    samples * 1000 / SAMPLE_RATE as i64
}

/// `seconds` at [`SAMPLE_RATE`], in samples (rounded to the nearest).
pub fn seconds_to_samples(seconds: f64) -> usize {
    (seconds * SAMPLE_RATE as f64).round().max(0.0) as usize
}

/// PCM 16-bit to floats in [-1, 1), the input of Silero and of the recognizer.
pub fn to_floats(samples: &[i16]) -> Vec<f32> {
    samples.iter().map(|&s| s as f32 / 32768.0).collect()
}

/// PCM 16-bit as little-endian bytes: a WAV's data.
pub fn to_little_endian(samples: &[i16]) -> Vec<u8> {
    samples.iter().flat_map(|s| s.to_le_bytes()).collect()
}

/// `samples` in frames of [`FRAME_SAMPLES`], covering `total_samples` (more than `samples` pads with silence); the
/// last frame is zero-padded.
pub fn frames(samples: &[i16], total_samples: usize) -> impl Iterator<Item = Vec<i16>> + '_ {
    (0..total_samples).step_by(FRAME_SAMPLES).map(move |from| {
        let mut frame = vec![0i16; FRAME_SAMPLES];
        if from < samples.len() {
            let count = (samples.len() - from).min(FRAME_SAMPLES);
            frame[..count].copy_from_slice(&samples[from..from + count]);
        }
        frame
    })
}

/// Mono PCM 16-bit at `sample_rate`: an utterance the voice machine carries (at [`SAMPLE_RATE`]), or audio we play
/// ourselves (a TTS sentence at the engine's 22.05 or 24 kHz, a tone at the device's native rate). Equal by content.
#[derive(Clone, PartialEq, Eq, Hash)]
pub struct PcmClip {
    samples: Vec<i16>,
    sample_rate: u32,
}

impl PcmClip {
    /// Panics on a `sample_rate` of 0 (Kotlin's `require`).
    pub fn new(samples: Vec<i16>, sample_rate: u32) -> Self {
        assert!(sample_rate > 0, "sampleRate {sample_rate}");
        Self {
            samples,
            sample_rate,
        }
    }

    /// A clip at [`SAMPLE_RATE`].
    pub fn at_16k(samples: Vec<i16>) -> Self {
        Self::new(samples, SAMPLE_RATE)
    }

    pub fn samples(&self) -> &[i16] {
        &self.samples
    }

    pub fn into_samples(self) -> Vec<i16> {
        self.samples
    }

    pub fn sample_rate(&self) -> u32 {
        self.sample_rate
    }

    pub fn duration_ms(&self) -> i64 {
        self.samples.len() as i64 * 1000 / self.sample_rate as i64
    }
}

impl fmt::Debug for PcmClip {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "PcmClip({} samples @ {} Hz)",
            self.samples.len(),
            self.sample_rate
        )
    }
}
