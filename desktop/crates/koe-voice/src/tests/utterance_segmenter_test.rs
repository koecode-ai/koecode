//! `UtteranceSegmenterTest`: how frames are cut into utterances, and the config changing while it runs.

use std::sync::{Arc, Mutex};

use crate::audio::pcm::{self, FRAME_SAMPLES, SAMPLE_RATE};
use crate::audio::{
    PcmClip, SegmenterEvent, SpeechState, Utterance, UtteranceSegmenter, VadConfig, VadPreset,
};

const FRAME: usize = FRAME_SAMPLES;

fn frames_for(seconds: f64) -> usize {
    (seconds * SAMPLE_RATE as f64 / FRAME_SAMPLES as f64).ceil() as usize
}

fn samples(seconds: f64) -> usize {
    pcm::seconds_to_samples(seconds)
}

/// Feeds frames whose samples all equal the frame number, so audio can be traced back.
struct Harness {
    events: Arc<Mutex<Vec<SegmenterEvent>>>,
    streamed: Arc<Mutex<Vec<i16>>>,
    states: Vec<SpeechState>,
    seg: UtteranceSegmenter,
    n: usize,
}

impl Harness {
    fn new() -> Self {
        Self::with(VadConfig::default())
    }

    fn with(config: VadConfig) -> Self {
        let events = Arc::new(Mutex::new(Vec::new()));
        let streamed = Arc::new(Mutex::new(Vec::new()));
        let (e, s) = (events.clone(), streamed.clone());
        let seg = UtteranceSegmenter::new(
            config,
            move |event| e.lock().unwrap().push(event),
            move |audio: &[i16]| s.lock().unwrap().extend_from_slice(audio),
        );
        Self {
            events,
            streamed,
            states: Vec::new(),
            seg,
            n: 0,
        }
    }

    fn feed(&mut self, frames: usize, speech: bool) {
        for _ in 0..frames {
            self.n += 1;
            self.seg
                .process(&vec![self.n as i16; FRAME_SAMPLES], speech);
            if self.states.last() != Some(&self.seg.state()) {
                self.states.push(self.seg.state());
            }
        }
    }

    fn silence(&mut self, seconds: f64) {
        self.feed(frames_for(seconds), false);
    }

    fn speech(&mut self, seconds: f64) {
        self.feed(frames_for(seconds), true);
    }

    fn events(&self) -> Vec<SegmenterEvent> {
        self.events.lock().unwrap().clone()
    }

    fn streamed(&self) -> Vec<i16> {
        self.streamed.lock().unwrap().clone()
    }

    fn confirmed(&self) -> Vec<Utterance> {
        self.events()
            .into_iter()
            .filter_map(|e| match e {
                SegmenterEvent::Confirmed(u) => Some(u),
                _ => None,
            })
            .collect()
    }

    fn single(&self) -> Utterance {
        let confirmed = self.confirmed();
        assert_eq!(1, confirmed.len(), "{confirmed:?}");
        confirmed.into_iter().next().unwrap()
    }

    fn discarded(&self) -> Vec<String> {
        self.events()
            .into_iter()
            .filter_map(|e| match e {
                SegmenterEvent::Discarded { reason, .. } => Some(reason),
                _ => None,
            })
            .collect()
    }
}

#[test]
fn idle_speaking_grace_confirmed_with_pre_roll() {
    let mut h = Harness::new();
    h.silence(1.0);
    let start_frame = h.n + 1;
    h.speech(1.0);
    assert_eq!(SpeechState::Speaking, h.seg.state());
    h.silence(1.0);
    assert_eq!(
        SpeechState::Grace,
        h.seg.state(),
        "still in the grace period after 1 s"
    );
    assert!(h.confirmed().is_empty());
    h.silence(0.6);
    assert_eq!(SpeechState::Idle, h.seg.state());
    assert_eq!(
        vec![
            SpeechState::Idle,
            SpeechState::Speaking,
            SpeechState::Grace,
            SpeechState::Idle
        ],
        h.states
    );

    let u = h.single();
    assert_eq!("silence", u.reason);
    let pre_roll = samples(0.4);
    assert_eq!(pre_roll, u.pre_roll_samples);
    // The pre-roll is the most recent 0.4 s before the start, oldest first.
    assert_eq!((start_frame - 1) as i16, u.samples[pre_roll - 1]);
    assert_eq!(start_frame as i16, u.samples[pre_roll]);
    let speech_frames = frames_for(1.0);
    assert_eq!((speech_frames * FRAME) as i64, u.voiced_samples);
    assert_eq!(
        pre_roll + speech_frames * FRAME + samples(0.3),
        u.samples.len()
    );
    assert_eq!(u.speech_start_sample - pre_roll as i64, u.start_sample);
    assert_eq!(
        u.speech_start_sample + (speech_frames * FRAME) as i64,
        u.speech_end_sample
    );
    // Confirmed once 1.5 s of audio time passed since the speech end.
    assert!(u.confirmed_at_sample - u.speech_end_sample >= samples(1.5) as i64);
    assert!(u.confirmed_at_sample - u.speech_end_sample < (samples(1.5) + FRAME) as i64);
    // What was streamed is exactly the utterance.
    assert_eq!(u.samples, h.streamed());
    assert_eq!(PcmClip::new(u.samples.clone(), SAMPLE_RATE), u.to_clip());
}

#[test]
fn events_come_in_ios_order() {
    let mut h = Harness::new();
    h.silence(0.5);
    h.speech(0.6);
    h.silence(2.0);
    let names: Vec<&str> = h.events().iter().map(SegmenterEvent::name).collect();
    assert_eq!(vec!["SpeechStart", "SpeechEnd", "Confirmed"], names);
}

#[test]
fn pre_roll_is_shorter_when_speech_starts_right_away() {
    let mut h = Harness::new();
    h.silence(0.1);
    h.speech(0.5);
    h.silence(2.0);
    assert_eq!(frames_for(0.1) * FRAME, h.single().pre_roll_samples);
}

#[test]
fn speech_during_grace_resumes_the_same_utterance() {
    let mut h = Harness::new();
    h.silence(0.5);
    h.speech(0.8);
    h.silence(1.0);
    h.speech(0.8);
    h.silence(2.0);
    let u = h.single();
    let resumed = h
        .events()
        .iter()
        .filter(|e| matches!(e, SegmenterEvent::SpeechResumed { .. }))
        .count();
    assert_eq!(1, resumed);
    assert_eq!((2 * frames_for(0.8) * FRAME) as i64, u.voiced_samples);
    // The pause stays inside the utterance (held back, then released on resume).
    let expected =
        u.pre_roll_samples + (2 * frames_for(0.8) + frames_for(1.0)) * FRAME + samples(0.3);
    assert_eq!(expected, u.samples.len());
    assert_eq!(u.samples, h.streamed());
}

#[test]
fn silence_longer_than_grace_splits_in_two() {
    let mut h = Harness::new();
    h.silence(0.5);
    h.speech(0.8);
    h.silence(1.7);
    h.speech(0.8);
    h.silence(2.0);
    let confirmed = h.confirmed();
    assert_eq!(2, confirmed.len());
    assert_eq!(
        vec![1, 2],
        confirmed.iter().map(|u| u.index).collect::<Vec<_>>()
    );
    // The second pre-roll comes from the silence after the first utterance.
    assert_eq!(samples(0.4), confirmed[1].pre_roll_samples);
}

#[test]
fn too_short_is_discarded() {
    // As iOS, the minimum counts from speech start to confirmation: only an utterance cut by the end of the input
    // before 0.3 s is too short with the default preset.
    let mut h = Harness::new();
    h.silence(0.5);
    h.feed(frames_for(0.3) - 1, true);
    h.seg.finish();
    assert!(h.confirmed().is_empty());
    assert_eq!(vec!["too_short".to_string()], h.discarded());
    assert_eq!(SpeechState::Idle, h.seg.state());
}

#[test]
fn default_preset_keeps_a_short_si() {
    // A synthesized «sí» is ~0.29 s voiced: the grace period counts towards the minimum (iOS).
    let mut h = Harness::new();
    h.silence(0.5);
    h.speech(0.2);
    h.silence(2.0);
    assert_eq!(1, h.confirmed().len());
    assert!(h.discarded().is_empty());
}

#[test]
fn permission_preset_keeps_a_short_si_and_confirms_sooner() {
    let mut h = Harness::with(VadPreset::Permission.config());
    h.silence(0.5);
    h.speech(0.15);
    h.silence(0.6);
    let u = h.single();
    assert!(u.confirmed_at_sample - u.speech_end_sample < (samples(0.5) + FRAME) as i64);
    assert_eq!(samples(0.1), u.pre_roll_samples);
}

#[test]
fn finish_confirms_at_end_of_stream() {
    let mut h = Harness::new();
    h.silence(0.5);
    h.speech(0.6);
    h.silence(0.3);
    h.seg.finish();
    assert_eq!("end_of_stream", h.single().reason);
    let mut k = Harness::new();
    k.silence(0.5);
    k.speech(0.6);
    k.seg.finish();
    assert_eq!("end_of_stream", k.single().reason);
    assert_eq!(SpeechState::Idle, k.seg.state());
}

#[test]
fn a_dictation_of_minutes_with_pauses_to_think_is_one_utterance() {
    let mut h = Harness::new();
    h.silence(0.5);
    // A minute and a half: phrases of 8 s with pauses of 1 s, and some of 2.5 s to think once past 10 s.
    for i in 0..10 {
        h.speech(8.0);
        h.silence(if i % 3 == 2 { 2.5 } else { 1.0 });
    }
    assert!(h.confirmed().is_empty());
    h.silence(3.0);
    let utterance = h.single();
    assert_eq!("silence", utterance.reason);
    assert!(utterance.voiced_ms() >= 80_000);
}

#[test]
fn a_short_phrase_still_ends_after_the_users_silence() {
    let mut h = Harness::with(VadConfig::normal(1.5));
    h.silence(0.5);
    h.speech(3.0);
    h.silence(1.6);
    assert_eq!("silence", h.single().reason);
}

/// Not in Android's class: continuous speech of more than three minutes is cut at the default cap, three minutes.
#[test]
fn speech_past_three_minutes_is_cut_at_the_cap() {
    let mut h = Harness::new();
    h.silence(0.5);
    h.speech(179.0);
    assert!(h.confirmed().is_empty());
    h.speech(2.0);
    let confirmed = h.confirmed();
    assert_eq!("max_length", confirmed[0].reason);
    assert!(confirmed[0].samples.len() >= samples(VadConfig::MAX_UTTERANCE_SEC));
    assert!(confirmed[0].samples.len() <= samples(VadConfig::MAX_UTTERANCE_SEC) + FRAME);
}

#[test]
fn max_length_forces_confirmation() {
    let mut h = Harness::with(VadConfig {
        max_utterance_sec: 2.0,
        ..VadConfig::default()
    });
    h.silence(0.5);
    h.speech(5.0);
    h.silence(2.0);
    let confirmed = h.confirmed();
    assert!(confirmed.len() >= 2);
    assert_eq!("max_length", confirmed[0].reason);
    assert!(confirmed[0].samples.len() <= samples(2.0) + FRAME);
}

#[test]
fn abort_drops_the_utterance_and_the_pre_roll() {
    let mut h = Harness::new();
    h.silence(1.0);
    h.speech(0.5);
    h.seg.abort("playback");
    assert_eq!(vec!["playback".to_string()], h.discarded());
    assert_eq!(SpeechState::Idle, h.seg.state());
    h.speech(0.5);
    h.silence(2.0);
    assert_eq!(
        0,
        h.single().pre_roll_samples,
        "no pre-roll from before the pause"
    );
}

#[test]
fn skip_keeps_stream_positions() {
    let mut h = Harness::new();
    h.silence(0.5);
    h.seg.skip(16_000);
    let before = h.seg.position();
    h.speech(0.5);
    h.silence(2.0);
    assert_eq!(before, h.single().speech_start_sample);
}

#[test]
fn a_new_config_applies_from_the_next_frame_and_keeps_the_newest_pre_roll() {
    let mut h = Harness::new();
    h.silence(1.0);
    let start_frame = h.n + 1;
    // A permission prompt starts: shorter pre-roll and grace.
    h.seg.set_config(VadPreset::Permission.config());
    h.speech(0.5);
    h.silence(0.6);
    let u = h.single();
    assert_eq!(samples(0.1), u.pre_roll_samples);
    assert_eq!(
        (start_frame - 1) as i16,
        u.samples[u.pre_roll_samples - 1],
        "the newest samples survive"
    );
    assert!(u.confirmed_at_sample - u.speech_end_sample < (samples(0.5) + FRAME) as i64);

    // Back to normal with the user's 2.5 s of silence: 1.5 s of silence no longer confirms.
    h.seg.set_config(VadConfig::normal(2.5));
    h.speech(0.5);
    h.silence(2.0);
    assert_eq!(SpeechState::Grace, h.seg.state());
    h.silence(0.6);
    assert_eq!(2, h.confirmed().len());
}
