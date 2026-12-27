//! `core:voice` `audio/InputLevelMeter`.

/// The microphone's level for a meter (voice mode's bar, the voice test): the loudest frame since the last one told,
/// told to `on_level` at most every [`InputLevelMeter::INTERVAL_MS`]. One thread (the capture thread) calls
/// [`InputLevelMeter::note`].
pub struct InputLevelMeter {
    on_level: Box<dyn FnMut(f32) + Send>,
    peak: f32,
    told_at_ms: i64,
}

impl InputLevelMeter {
    /// How often the level is told.
    pub const INTERVAL_MS: i64 = 100;

    const FLOOR_DB: f64 = -50.0;

    pub fn new(on_level: impl FnMut(f32) + Send + 'static) -> Self {
        Self {
            on_level: Box::new(on_level),
            peak: 0.0,
            told_at_ms: 0,
        }
    }

    /// Takes `frame`, read at `now_ms`.
    pub fn note(&mut self, frame: &[i16], now_ms: i64) {
        self.peak = self.peak.max(Self::level(Self::rms(frame)));
        if now_ms - self.told_at_ms < Self::INTERVAL_MS {
            return;
        }
        let level = self.peak;
        self.peak = 0.0;
        self.told_at_ms = now_ms;
        (self.on_level)(level);
    }

    /// The RMS of `frame`, 0–1 of full scale.
    pub fn rms(frame: &[i16]) -> f64 {
        if frame.is_empty() {
            return 0.0;
        }
        let sum: f64 = frame.iter().map(|&s| s as f64 * s as f64).sum();
        (sum / frame.len() as f64).sqrt() / i16::MAX as f64
    }

    /// The meter's level of an RMS (0–1 of full scale): decibels from -50 dBFS (0) to 0 dBFS (1), so speech moves the
    /// meter and room noise barely does.
    pub fn level(rms: f64) -> f32 {
        if rms <= 0.0 {
            return 0.0;
        }
        let db = 20.0 * rms.log10();
        (((db - Self::FLOOR_DB) / -Self::FLOOR_DB) as f32).clamp(0.0, 1.0)
    }
}
