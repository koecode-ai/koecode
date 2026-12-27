//! The feedback tones (`core:voice` `tone/ToneSynth`), with the iPhone's notes, note lengths and levels
//! (`FeedbackToneConfig` in `VoiceDetectionConfig.swift`).

use std::collections::HashMap;
use std::f64::consts::PI;
use std::sync::Mutex;

use crate::audio::{AudioOutput, PcmClip, PlaybackEnd, PlaybackListener};

/// Which of the user's three volumes a tone follows (iPhone: `CloudSettingsService`).
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum ToneVolume {
    Feedback,
    Tool,
    Processing,
}

/// One feedback tone. [`Tone::kind`] names it on the [`AudioOutput`].
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub enum Tone {
    /// The microphone is listening: up, A4 → A5.
    Ready,
    /// The message went to the agent: down, A5 → A4.
    Sent,
    /// A tool runs: a short click.
    Tool,
    /// The agent is still working after a long silence: soft low pulses.
    Processing,
    /// Waiting for the connection: A4 → E4.
    Reconnect,
    /// A session in the background finished: A5 → D6.
    SessionDone,
    /// The agent turned voice mode off: down, E5 → B4 → E4.
    ListeningClosed,
}

impl Tone {
    /// Every tone, in Kotlin's order.
    pub const ALL: [Tone; 7] = [
        Tone::Ready,
        Tone::Sent,
        Tone::Tool,
        Tone::Processing,
        Tone::Reconnect,
        Tone::SessionDone,
        Tone::ListeningClosed,
    ];

    /// Silence before the processing tone sounds (iPhone: `processingSilenceThreshold`).
    pub const PROCESSING_SILENCE_MS: i64 = 10_000;

    /// Between two reconnect tones (iPhone: `reconnectToneInterval`).
    pub const RECONNECT_INTERVAL_MS: i64 = 10_000;

    /// One note per frequency, in Hz, one after another.
    pub fn frequencies(self) -> &'static [f64] {
        match self {
            Tone::Ready => &[440.0, 880.0],
            Tone::Sent => &[880.0, 440.0],
            Tone::Tool => &[1200.0],
            Tone::Processing => &[220.0, 200.0, 220.0, 200.0],
            Tone::Reconnect => &[440.0, 330.0],
            Tone::SessionDone => &[880.0, 1175.0],
            Tone::ListeningClosed => &[659.0, 494.0, 330.0],
        }
    }

    /// Length of each note, in seconds.
    pub fn note_sec(self) -> f64 {
        match self {
            Tone::Ready | Tone::Sent | Tone::ListeningClosed => 0.12,
            Tone::Tool => 0.05,
            Tone::Processing => 0.08,
            Tone::Reconnect | Tone::SessionDone => 0.1,
        }
    }

    /// The level baked into the tone, before the user's volume.
    pub fn level(self) -> f32 {
        match self {
            Tone::Ready | Tone::Sent | Tone::Tool => 0.8,
            Tone::Processing => 0.4,
            Tone::Reconnect | Tone::SessionDone | Tone::ListeningClosed => 0.5,
        }
    }

    pub fn volume(self) -> ToneVolume {
        match self {
            Tone::Tool => ToneVolume::Tool,
            Tone::Processing => ToneVolume::Processing,
            _ => ToneVolume::Feedback,
        }
    }

    /// iPhone `FeedbackSounds`: only «ready» and «sent» still sound when the user muted the speaker.
    pub fn silenced_when_speaker_muted(self) -> bool {
        !matches!(self, Tone::Ready | Tone::Sent)
    }

    /// Its kind on the output: `tone.ready`, `tone.sessiondone`…
    pub fn kind(self) -> &'static str {
        match self {
            Tone::Ready => "tone.ready",
            Tone::Sent => "tone.sent",
            Tone::Tool => "tone.tool",
            Tone::Processing => "tone.processing",
            Tone::Reconnect => "tone.reconnect",
            Tone::SessionDone => "tone.sessiondone",
            Tone::ListeningClosed => "tone.listeningclosed",
        }
    }
}

/// The user's tone settings: a master switch and three volumes, 0–1, with the iPhone's defaults.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct ToneSettings {
    enabled: bool,
    feedback_volume: f32,
    tool_volume: f32,
    processing_volume: f32,
}

impl Default for ToneSettings {
    fn default() -> Self {
        Self::new(
            true,
            Self::DEFAULT_FEEDBACK_VOLUME,
            Self::DEFAULT_TOOL_VOLUME,
            Self::DEFAULT_PROCESSING_VOLUME,
        )
    }
}

impl ToneSettings {
    pub const DEFAULT_FEEDBACK_VOLUME: f32 = 0.8;
    pub const DEFAULT_TOOL_VOLUME: f32 = 0.7;
    pub const DEFAULT_PROCESSING_VOLUME: f32 = 0.7;

    /// The volumes are clamped to 0–1 (NaN is 0).
    pub fn new(
        enabled: bool,
        feedback_volume: f32,
        tool_volume: f32,
        processing_volume: f32,
    ) -> Self {
        Self {
            enabled,
            feedback_volume: Self::clamp(feedback_volume),
            tool_volume: Self::clamp(tool_volume),
            processing_volume: Self::clamp(processing_volume),
        }
    }

    fn clamp(volume: f32) -> f32 {
        if volume.is_nan() {
            0.0
        } else {
            volume.clamp(0.0, 1.0)
        }
    }

    pub fn enabled(&self) -> bool {
        self.enabled
    }

    pub fn feedback_volume(&self) -> f32 {
        self.feedback_volume
    }

    pub fn tool_volume(&self) -> f32 {
        self.tool_volume
    }

    pub fn processing_volume(&self) -> f32 {
        self.processing_volume
    }

    pub fn volume(&self, kind: ToneVolume) -> f32 {
        match kind {
            ToneVolume::Feedback => self.feedback_volume,
            ToneVolume::Tool => self.tool_volume,
            ToneVolume::Processing => self.processing_volume,
        }
    }

    pub fn volume_of(&self, tone: Tone) -> f32 {
        self.volume(tone.volume())
    }

    /// These settings with `kind`'s volume at `volume` (clamped).
    pub fn with(self, kind: ToneVolume, volume: f32) -> Self {
        let volume = Self::clamp(volume);
        match kind {
            ToneVolume::Feedback => Self {
                feedback_volume: volume,
                ..self
            },
            ToneVolume::Tool => Self {
                tool_volume: volume,
                ..self
            },
            ToneVolume::Processing => Self {
                processing_volume: volume,
                ..self
            },
        }
    }

    /// These settings with the master switch `enabled`.
    pub fn with_enabled(self, enabled: bool) -> Self {
        Self { enabled, ..self }
    }
}

/// Renders the tones as the iPhone does (`SharedAudioCapture.generateToneBuffer`): one sine per note, each with a
/// half-sine envelope (silent at both ends, so no clicks), at the tone's level times the user's volume.
/// `sample_rate` is the output's native rate, so nothing resamples them. Thread-safe.
pub struct ToneSynth {
    sample_rate: u32,
    /// The waveform of each tone at full user volume, computed once.
    waveforms: HashMap<Tone, Vec<f32>>,
}

struct ToneEnd<F: FnOnce(Option<PlaybackEnd>) + Send> {
    on_end: Mutex<Option<F>>,
}

impl<F: FnOnce(Option<PlaybackEnd>) + Send> PlaybackListener for ToneEnd<F> {
    fn on_ended(&self, end: PlaybackEnd) {
        let on_end = self.on_end.lock().unwrap_or_else(|e| e.into_inner()).take();
        if let Some(on_end) = on_end {
            on_end(Some(end));
        }
    }
}

impl ToneSynth {
    /// Panics on a `sample_rate` of 0 (Kotlin's `require`).
    pub fn new(sample_rate: u32) -> Self {
        assert!(sample_rate > 0, "sampleRate {sample_rate}");
        let mut synth = Self {
            sample_rate,
            waveforms: HashMap::new(),
        };
        synth.waveforms = Tone::ALL.iter().map(|&t| (t, synth.waveform(t))).collect();
        synth
    }

    pub fn sample_rate(&self) -> u32 {
        self.sample_rate
    }

    /// Samples per note of `tone`.
    pub fn samples_per_note(&self, tone: Tone) -> usize {
        (self.sample_rate as f64 * tone.note_sec()) as usize
    }

    /// `tone` at the user's `settings`, or `None` when it must not sound: the switch is off, its volume is 0, or the
    /// speaker is muted and the tone is not one of «ready» and «sent». Whoever waits for its end (the ready tone)
    /// goes on at once on `None`, as on the iPhone.
    pub fn render(
        &self,
        tone: Tone,
        settings: &ToneSettings,
        speaker_muted: bool,
    ) -> Option<PcmClip> {
        if !settings.enabled() || (speaker_muted && tone.silenced_when_speaker_muted()) {
            return None;
        }
        let volume = settings.volume_of(tone);
        if volume == 0.0 {
            return None;
        }
        let wave = &self.waveforms[&tone];
        let samples = wave
            .iter()
            .map(|&w| (w * volume * i16::MAX as f32).round() as i16)
            .collect();
        Some(PcmClip::new(samples, self.sample_rate))
    }

    /// Renders `tone` and plays it on `output`; `on_end` hears its real end, or `None` at once when it must not
    /// sound ([`ToneSynth::render`]). Returns whether it sounds.
    pub fn play(
        &self,
        output: &dyn AudioOutput,
        tone: Tone,
        settings: &ToneSettings,
        speaker_muted: bool,
        on_end: impl FnOnce(Option<PlaybackEnd>) + Send + 'static,
    ) -> bool {
        let Some(clip) = self.render(tone, settings, speaker_muted) else {
            on_end(None);
            return false;
        };
        output.play(
            clip,
            tone.kind(),
            Box::new(ToneEnd {
                on_end: Mutex::new(Some(on_end)),
            }),
        );
        true
    }

    fn waveform(&self, tone: Tone) -> Vec<f32> {
        let per_note = self.samples_per_note(tone);
        let rate = self.sample_rate as f64;
        let level = tone.level() as f64;
        tone.frequencies()
            .iter()
            .flat_map(|&frequency| {
                (0..per_note).map(move |i| {
                    let t = i as f64 / rate;
                    let envelope = (PI * i as f64 / per_note as f64).sin();
                    ((2.0 * PI * frequency * t).sin() * envelope * level) as f32
                })
            })
            .collect()
    }
}
