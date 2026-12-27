//! `core:voice` `audio/UtteranceSegmenter`: the iOS speech state machine (`SharedAudioCapture`), driven by a
//! per-frame speech flag from Silero VAD.

use super::pcm::{self, PcmClip};
use super::ring::PcmRingBuffer;
use super::vad::VadConfig;

/// iOS `SpeechState`: idle → speaking → grace period; confirmation returns to idle.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum SpeechState {
    Idle,
    Speaking,
    Grace,
}

/// Why an utterance was confirmed.
pub mod reason {
    /// The grace period expired.
    pub const SILENCE: &str = "silence";
    /// The safety cap ([`super::VadConfig::max_utterance_sec`]).
    pub const MAX_LENGTH: &str = "max_length";
    /// The input ended ([`super::UtteranceSegmenter::finish`]).
    pub const END_OF_STREAM: &str = "end_of_stream";
    /// Discarded: shorter than [`super::VadConfig::min_speech_sec`].
    pub const TOO_SHORT: &str = "too_short";
}

/// One confirmed utterance. `samples` = pre-roll + speech (+ pauses) + post padding; positions are sample indices in
/// the source stream (audio time, so they are exact for WAV files read fast).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Utterance {
    pub index: u32,
    pub samples: Vec<i16>,
    pub pre_roll_samples: usize,
    /// Stream position of `samples[0]`.
    pub start_sample: i64,
    pub speech_start_sample: i64,
    /// End of the last voiced frame (where the final grace period started).
    pub speech_end_sample: i64,
    pub confirmed_at_sample: i64,
    pub voiced_samples: i64,
    /// [`reason::SILENCE`], [`reason::MAX_LENGTH`] or [`reason::END_OF_STREAM`].
    pub reason: &'static str,
}

impl Utterance {
    pub fn duration_ms(&self) -> i64 {
        pcm::samples_to_ms(self.samples.len() as i64)
    }

    pub fn voiced_ms(&self) -> i64 {
        pcm::samples_to_ms(self.voiced_samples)
    }

    pub fn pre_roll_ms(&self) -> i64 {
        pcm::samples_to_ms(self.pre_roll_samples as i64)
    }

    /// The samples as the voice machine's `SpeechEnded` carries them.
    pub fn to_clip(&self) -> PcmClip {
        PcmClip::at_16k(self.samples.clone())
    }
}

/// What the segmenter tells, in the order iOS does.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum SegmenterEvent {
    SpeechStart {
        at_sample: i64,
        pre_roll_samples: usize,
    },
    /// Speech came back during the grace period: same utterance, timer cancelled.
    SpeechResumed {
        at_sample: i64,
        grace_samples: i64,
    },
    /// The VAD heard the speech end: grace period starts.
    SpeechEnd {
        at_sample: i64,
    },
    Confirmed(Utterance),
    Discarded {
        reason: String,
        voiced_samples: i64,
        at_sample: i64,
    },
}

impl SegmenterEvent {
    /// Its name (Kotlin's class name), for logs and tests.
    pub fn name(&self) -> &'static str {
        match self {
            SegmenterEvent::SpeechStart { .. } => "SpeechStart",
            SegmenterEvent::SpeechResumed { .. } => "SpeechResumed",
            SegmenterEvent::SpeechEnd { .. } => "SpeechEnd",
            SegmenterEvent::Confirmed(_) => "Confirmed",
            SegmenterEvent::Discarded { .. } => "Discarded",
        }
    }
}

/// Hears the segmenter's events.
type OnEvent = Box<dyn FnMut(SegmenterEvent) + Send>;
/// Hears the utterance's audio as it grows.
type OnAudio = Box<dyn FnMut(&[i16]) + Send>;

/// The iOS speech state machine. Not thread-safe: the capture thread feeds it.
///
/// Difference from iOS, on purpose (Android's): the grace timer counts audio time (samples), not wall time, so a WAV
/// read faster than real time segments exactly like the microphone. The minimum duration is measured as in iOS, from
/// speech start to confirmation (grace included).
///
/// `on_audio` streams the utterance as it grows (pre-roll on start, then live frames; the grace frames are held back
/// and released on resume, or trimmed to the post padding on confirmation).
pub struct UtteranceSegmenter {
    config: VadConfig,
    on_event: OnEvent,
    on_audio: OnAudio,
    state: SpeechState,
    position: i64,
    next_index: u32,

    pre_roll: PcmRingBuffer,
    silence_samples: i64,
    dictation_silence_samples: i64,
    long_speech: i64,
    min_duration: i64,
    post_padding: usize,
    max_samples: usize,

    utterance: Vec<i16>,
    grace: Vec<i16>,
    pre_roll_samples: usize,
    utterance_start: i64,
    speech_start: i64,
    speech_end: i64,
    voiced: i64,
}

impl UtteranceSegmenter {
    pub fn new(
        config: VadConfig,
        on_event: impl FnMut(SegmenterEvent) + Send + 'static,
        on_audio: impl FnMut(&[i16]) + Send + 'static,
    ) -> Self {
        let mut segmenter = Self {
            config,
            on_event: Box::new(on_event),
            on_audio: Box::new(on_audio),
            state: SpeechState::Idle,
            position: 0,
            next_index: 1,
            pre_roll: PcmRingBuffer::new(0),
            silence_samples: 0,
            dictation_silence_samples: 0,
            long_speech: 0,
            min_duration: 0,
            post_padding: 0,
            max_samples: 0,
            utterance: Vec::with_capacity(pcm::SAMPLE_RATE as usize),
            grace: Vec::with_capacity(pcm::SAMPLE_RATE as usize),
            pre_roll_samples: 0,
            utterance_start: 0,
            speech_start: 0,
            speech_end: 0,
            voiced: 0,
        };
        segmenter.apply_config(config);
        segmenter
    }

    /// The tuning in use.
    pub fn config(&self) -> VadConfig {
        self.config
    }

    /// Changes the tuning between frames (the permission preset, the user's silence): the thresholds apply from the
    /// next frame, and the pre-roll keeps its newest samples.
    pub fn set_config(&mut self, config: VadConfig) {
        if config == self.config {
            return;
        }
        self.config = config;
        self.apply_config(config);
    }

    pub fn state(&self) -> SpeechState {
        self.state
    }

    /// Samples consumed so far (stream position).
    pub fn position(&self) -> i64 {
        self.position
    }

    fn apply_config(&mut self, config: VadConfig) {
        let kept = self.pre_roll.snapshot();
        self.pre_roll = PcmRingBuffer::new(pcm::seconds_to_samples(config.pre_speech_padding_sec));
        self.pre_roll.write(&kept);
        self.silence_samples = pcm::seconds_to_samples(config.post_speech_silence_sec) as i64;
        self.dictation_silence_samples =
            pcm::seconds_to_samples(config.dictation_silence_sec()) as i64;
        self.long_speech = pcm::seconds_to_samples(config.long_speech_sec) as i64;
        self.min_duration = pcm::seconds_to_samples(config.min_speech_sec) as i64;
        self.post_padding = pcm::seconds_to_samples(config.post_speech_padding_sec);
        self.max_samples = pcm::seconds_to_samples(config.max_utterance_sec);
    }

    pub fn process(&mut self, frame: &[i16], is_speech: bool) {
        let start = self.position;
        self.position += frame.len() as i64;
        match self.state {
            SpeechState::Idle => {
                if is_speech {
                    let pre = self.pre_roll.snapshot();
                    self.pre_roll.clear();
                    self.utterance.clear();
                    self.utterance.extend_from_slice(&pre);
                    self.utterance.extend_from_slice(frame);
                    self.pre_roll_samples = pre.len();
                    self.utterance_start = start - pre.len() as i64;
                    self.speech_start = start;
                    self.voiced = frame.len() as i64;
                    self.state = SpeechState::Speaking;
                    (self.on_event)(SegmenterEvent::SpeechStart {
                        at_sample: start,
                        pre_roll_samples: pre.len(),
                    });
                    if !pre.is_empty() {
                        (self.on_audio)(&pre);
                    }
                    (self.on_audio)(frame);
                } else {
                    self.pre_roll.write(frame);
                }
            }
            SpeechState::Speaking => {
                if is_speech {
                    self.utterance.extend_from_slice(frame);
                    self.voiced += frame.len() as i64;
                    (self.on_audio)(frame);
                } else {
                    self.speech_end = start;
                    self.grace.clear();
                    self.grace.extend_from_slice(frame);
                    self.state = SpeechState::Grace;
                    (self.on_event)(SegmenterEvent::SpeechEnd { at_sample: start });
                }
            }
            SpeechState::Grace => {
                if is_speech {
                    let held = std::mem::take(&mut self.grace);
                    self.utterance.extend_from_slice(&held);
                    self.utterance.extend_from_slice(frame);
                    self.voiced += frame.len() as i64;
                    self.state = SpeechState::Speaking;
                    (self.on_event)(SegmenterEvent::SpeechResumed {
                        at_sample: start,
                        grace_samples: held.len() as i64,
                    });
                    if !held.is_empty() {
                        (self.on_audio)(&held);
                    }
                    (self.on_audio)(frame);
                } else {
                    self.grace.extend_from_slice(frame);
                    // Past `long_speech_sec` of speech it is a dictation: its pauses to think last longer.
                    let silence = if self.voiced >= self.long_speech {
                        self.dictation_silence_samples
                    } else {
                        self.silence_samples
                    };
                    if self.position - self.speech_end >= silence {
                        self.confirm(reason::SILENCE);
                    }
                }
            }
        }
        if self.state == SpeechState::Speaking && self.utterance.len() >= self.max_samples {
            self.speech_end = self.position;
            self.grace.clear();
            self.confirm(reason::MAX_LENGTH);
        }
    }

    /// End of input (end of a WAV file): an utterance in progress is confirmed now.
    pub fn finish(&mut self) {
        match self.state {
            SpeechState::Idle => {}
            SpeechState::Speaking => {
                self.speech_end = self.position;
                self.grace.clear();
                self.confirm(reason::END_OF_STREAM);
            }
            SpeechState::Grace => self.confirm(reason::END_OF_STREAM),
        }
    }

    /// Drops any utterance in progress (VAD paused for our own audio, listening stopped).
    pub fn abort(&mut self, reason: &str) {
        if self.state != SpeechState::Idle {
            (self.on_event)(SegmenterEvent::Discarded {
                reason: reason.to_string(),
                voiced_samples: self.voiced,
                at_sample: self.position,
            });
        }
        self.reset();
    }

    /// Back to idle with an empty pre-roll: nothing heard before this point is reused (a
    /// kept pre-roll amplifies self-hearing).
    pub fn reset(&mut self) {
        self.state = SpeechState::Idle;
        self.utterance.clear();
        self.grace.clear();
        self.pre_roll.clear();
        self.voiced = 0;
    }

    /// Skips `samples` of stream time that were not fed (paused input), keeping positions exact.
    pub fn skip(&mut self, samples: i64) {
        self.position += samples;
    }

    fn confirm(&mut self, reason: &'static str) {
        let long_enough = self.position - self.speech_start >= self.min_duration;
        let held_grace = std::mem::take(&mut self.grace);
        let tail = self.post_padding.min(held_grace.len());
        if tail > 0 {
            self.utterance.extend_from_slice(&held_grace[..tail]);
            if long_enough {
                (self.on_audio)(&held_grace[..tail]);
            }
        }
        let voiced_now = self.voiced;
        let samples = std::mem::replace(
            &mut self.utterance,
            Vec::with_capacity(pcm::SAMPLE_RATE as usize),
        );
        self.state = SpeechState::Idle;
        self.voiced = 0;
        // The silence just heard becomes the pre-roll of the next utterance.
        self.pre_roll.clear();
        self.pre_roll.write(&held_grace);
        self.grace = held_grace;
        self.grace.clear();
        if !long_enough {
            (self.on_event)(SegmenterEvent::Discarded {
                reason: reason::TOO_SHORT.to_string(),
                voiced_samples: voiced_now,
                at_sample: self.position,
            });
            return;
        }
        let index = self.next_index;
        self.next_index += 1;
        (self.on_event)(SegmenterEvent::Confirmed(Utterance {
            index,
            samples,
            pre_roll_samples: self.pre_roll_samples,
            start_sample: self.utterance_start,
            speech_start_sample: self.speech_start,
            speech_end_sample: self.speech_end,
            confirmed_at_sample: self.position,
            voiced_samples: voiced_now,
            reason,
        }));
    }
}
