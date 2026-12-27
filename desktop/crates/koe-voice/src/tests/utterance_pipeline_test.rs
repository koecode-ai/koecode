//! `UtterancePipelineTest`. The pipeline goes frame by frame, so it lives in Rust, and so does its test.

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

use crate::audio::{
    AudioOutput, GateTransition, GatedAudioOutput, PcmClip, PlaybackEnd, PlaybackGate,
    PlaybackListener, Utterance, VadConfig,
};
use crate::engine::{PipelineListener, RecognitionTarget, UtterancePipeline};
use crate::locale::Locale;
use crate::recognition::{
    RecognitionRequest, RecognitionResult, RecognizerAvailability, RecognizerChoice, SpeechToText,
};
use crate::testing::{
    quiet_frame, speech_frame, FakeClock, FakeDetector, FakeDetectorHandle, FakeRecognizer,
};
use crate::time::MonotonicClock;

#[derive(Default)]
struct Recorder {
    events: Mutex<Vec<String>>,
    utterances: Mutex<Vec<Utterance>>,
}

impl PipelineListener for Recorder {
    fn on_speech_started(&self, id: u64) {
        self.events.lock().unwrap().push(format!("start:{id}"));
    }

    fn on_barged_in(&self, id: u64) {
        self.events.lock().unwrap().push(format!("barged_in:{id}"));
    }

    fn on_utterance(&self, id: u64, utterance: &Utterance, streamed: bool) {
        self.events
            .lock()
            .unwrap()
            .push(format!("utterance:{id}:{streamed}"));
        self.utterances.lock().unwrap().push(utterance.clone());
    }

    fn on_discarded(&self, id: u64, reason: &str) {
        self.events
            .lock()
            .unwrap()
            .push(format!("discarded:{id}:{reason}"));
    }

    fn on_result(&self, id: u64, result: RecognitionResult) {
        let text = match result {
            RecognitionResult::Transcribed { text, .. } => format!("Transcribed({text})"),
            RecognitionResult::Failed { error, .. } => format!("Failed({error})"),
        };
        self.events
            .lock()
            .unwrap()
            .push(format!("result:{id}:{text}"));
    }

    fn on_gate(&self, transition: &GateTransition) {
        let name = match transition {
            GateTransition::Paused { .. } => "Paused",
            GateTransition::Resumed { .. } => "Resumed",
        };
        self.events.lock().unwrap().push(format!("gate:{name}"));
    }
}

struct Rig {
    clock: Arc<FakeClock>,
    gate: Arc<PlaybackGate>,
    detector: FakeDetector,
    recognizer: Arc<FakeRecognizer>,
    recorder: Arc<Recorder>,
    listening: Arc<AtomicBool>,
    discard: Arc<AtomicBool>,
    with_recognizer: Arc<AtomicBool>,
    barge_in: Arc<AtomicBool>,
    pipeline: UtterancePipeline,
}

impl Rig {
    fn new() -> Self {
        let clock = Arc::new(FakeClock::new(1_000));
        let gate = Arc::new(PlaybackGate::new(clock.clone()));
        let detector = FakeDetector::default();
        let recognizer = Arc::new(FakeRecognizer::answering(
            RecognizerChoice::Parakeet,
            RecognizerAvailability::Ready,
        ));
        let recorder = Arc::new(Recorder::default());
        let listening = Arc::new(AtomicBool::new(true));
        let with_recognizer = Arc::new(AtomicBool::new(true));
        let barge_in = Arc::new(AtomicBool::new(false));
        let (l, w, r, b) = (
            listening.clone(),
            with_recognizer.clone(),
            recognizer.clone(),
            barge_in.clone(),
        );
        let discard = Arc::new(AtomicBool::new(false));
        let pending = discard.clone();
        let mut pipeline = UtterancePipeline::new(
            Arc::new(Mutex::new(Box::new(FakeDetectorHandle(detector.clone())))),
            Some(gate.clone()),
            clock.clone(),
            recorder.clone(),
            Box::new(move || {
                (
                    l.load(Ordering::SeqCst),
                    pending.swap(false, Ordering::SeqCst),
                )
            }),
            Box::new(|| VadConfig::normal(VadConfig::USER_SILENCE_DEFAULT_SEC)),
            Box::new(move || {
                w.load(Ordering::SeqCst).then(|| RecognitionTarget {
                    recognizer: r.clone() as Arc<dyn SpeechToText>,
                    request: RecognitionRequest::new(Locale::for_language_tag("")),
                })
            }),
            Arc::new(AtomicU64::new(0)),
        )
        .watch_for_barge_in(Box::new(move || b.load(Ordering::SeqCst)));
        pipeline.start();
        Self {
            clock,
            gate,
            detector,
            recognizer,
            recorder,
            listening,
            discard,
            with_recognizer,
            barge_in,
            pipeline,
        }
    }

    fn feed(&mut self, frames: Vec<Vec<i16>>) {
        for frame in frames {
            self.pipeline.process(&frame);
        }
    }

    fn speech(n: usize) -> Vec<Vec<i16>> {
        vec![speech_frame(); n]
    }

    fn quiet(n: usize) -> Vec<Vec<i16>> {
        vec![quiet_frame(); n]
    }

    fn phrase(&mut self) {
        self.feed([Self::speech(20), Self::quiet(60)].concat());
    }

    fn events(&self) -> Vec<String> {
        self.recorder.events.lock().unwrap().clone()
    }

    fn utterances(&self) -> Vec<Utterance> {
        self.recorder.utterances.lock().unwrap().clone()
    }
}

#[test]
fn an_utterance_streams_pre_roll_speech_and_padding_to_its_session() {
    let mut rig = Rig::new();
    rig.feed(Rig::quiet(10));
    rig.phrase();
    assert_eq!(vec!["start:1", "utterance:1:true"], rig.events());
    let sessions = rig.recognizer.sessions();
    assert_eq!(1, sessions.len());
    let session = &sessions[0];
    assert!(session.finished());
    assert!(!session.cancelled());
    // What the recognizer got is exactly the utterance: pre-roll + speech + post padding.
    let utterance = &rig.utterances()[0];
    assert_eq!(utterance.samples, session.written());
    assert!(utterance.pre_roll_samples > 0);

    session.answer("hola");
    assert_eq!("result:1:Transcribed(hola)", rig.events().last().unwrap());
}

#[test]
fn without_a_recognizer_the_utterance_is_not_streamed() {
    let mut rig = Rig::new();
    rig.with_recognizer.store(false, Ordering::SeqCst);
    rig.phrase();
    assert_eq!(vec!["start:1", "utterance:1:false"], rig.events());
}

#[test]
fn mute_between_frames_discards_the_old_session_before_the_new_phrase() {
    let mut rig = Rig::new();
    rig.feed(Rig::speech(10));
    rig.discard.store(true, Ordering::SeqCst);
    rig.phrase();
    assert!(rig.recognizer.sessions()[0].cancelled());
    assert_eq!(0, rig.utterances()[0].pre_roll_samples);
    assert_eq!(2, rig.recognizer.sessions().len());
}

#[test]
fn pausing_the_vad_mid_utterance_cancels_its_session_and_empties_the_pre_roll() {
    let mut rig = Rig::new();
    rig.feed(Rig::speech(10));
    rig.listening.store(false, Ordering::SeqCst);
    rig.feed(Rig::speech(5));
    assert_eq!(vec!["start:1", "discarded:1:vad_paused"], rig.events());
    assert!(rig.recognizer.sessions()[0].cancelled());

    rig.listening.store(true, Ordering::SeqCst);
    let resets = rig.detector.resets();
    rig.phrase();
    // Listening again starts from silence, with no pre-roll from before the pause.
    assert_eq!(resets + 1, rig.detector.resets());
    assert_eq!(0, rig.utterances()[0].pre_roll_samples);
}

#[test]
fn our_own_playback_makes_it_deaf_until_the_end_drains() {
    let mut rig = Rig::new();
    let token = rig.gate.playback_started("tts");
    rig.phrase();
    assert_eq!(vec!["gate:Paused"], rig.events());
    assert!(rig.recognizer.sessions().is_empty());

    let now = rig.clock.now_ms();
    rig.gate.playback_finished_at(token, 30, now);
    rig.phrase();
    assert_eq!(vec!["gate:Paused"], rig.events());

    rig.clock.advance(30 + PlaybackGate::SPEAKER_MARGIN_MS);
    rig.phrase();
    assert_eq!(
        vec!["gate:Paused", "gate:Resumed", "start:1", "utterance:1:true"],
        rig.events()
    );
}

#[test]
fn a_playback_between_two_frames_still_drops_the_speech_in_progress() {
    let mut rig = Rig::new();
    rig.feed(Rig::speech(10));
    let token = rig.gate.playback_started("tone.tool");
    let now = rig.clock.now_ms();
    rig.gate.playback_finished_at(token, 0, now - 1_000);
    rig.feed(Rig::speech(1));
    assert_eq!(
        vec!["start:1", "gate:Paused", "discarded:1:playback"],
        rig.events()
    );
}

#[test]
fn stop_drops_the_utterance_in_progress_finish_confirms_it() {
    let mut rig = Rig::new();
    rig.feed(Rig::speech(10));
    rig.pipeline.stop();
    assert_eq!(vec!["start:1", "discarded:1:stopped"], rig.events());
    rig.feed(Rig::speech(10));
    rig.pipeline.finish();
    assert_eq!("utterance:2:true", rig.events().last().unwrap());
}

struct RawOutput {
    listener: Mutex<Option<Box<dyn PlaybackListener>>>,
}

impl AudioOutput for RawOutput {
    fn pause(&self) {}

    fn resume(&self) {}

    fn play(&self, _clip: PcmClip, _kind: &str, listener: Box<dyn PlaybackListener>) {
        *self.listener.lock().unwrap() = Some(listener);
    }

    fn stop(&self) {}
}

struct EndCheck {
    gate: Arc<PlaybackGate>,
    ended: Arc<Mutex<Option<PlaybackEnd>>>,
}

impl PlaybackListener for EndCheck {
    fn on_ended(&self, end: PlaybackEnd) {
        // The gate already knows when the caller hears the end.
        assert!(self.gate.is_paused_at(end.audible_end_ms()));
        assert!(!self.gate.is_playing());
        *self.ended.lock().unwrap() = Some(end);
    }
}

#[test]
fn a_gated_output_pauses_the_gate_from_play_until_its_real_end() {
    let rig = Rig::new();
    let raw = Arc::new(RawOutput {
        listener: Mutex::new(None),
    });
    let output = GatedAudioOutput::new(raw.clone(), rig.gate.clone());
    let ended = Arc::new(Mutex::new(None));
    output.play(
        PcmClip::new(vec![0; 10], 16_000),
        "tts",
        Box::new(EndCheck {
            gate: rig.gate.clone(),
            ended: ended.clone(),
        }),
    );
    assert!(rig.gate.is_playing());
    let now = rig.clock.now_ms();
    raw.listener
        .lock()
        .unwrap()
        .take()
        .unwrap()
        .on_ended(PlaybackEnd {
            completed: true,
            ended_at_ms: now,
            output_latency_ms: 40,
        });
    assert!(ended.lock().unwrap().unwrap().completed);
    assert!(rig
        .gate
        .is_paused_at(now + 40 + PlaybackGate::SPEAKER_MARGIN_MS - 1));
    assert!(!rig
        .gate
        .is_paused_at(now + 40 + PlaybackGate::SPEAKER_MARGIN_MS));
}

/// Frames of speech that make a barge-in (512 samples each, 32 ms).
fn barge_in_frames() -> usize {
    (UtterancePipeline::BARGE_IN_SPEECH_MS * 16_000 / 1_000 / 512 + 1) as usize
}

/// Koe speaks: the VoiceFSM paused the VAD and the TTS plays ungated through the echo canceller.
fn koe_speaks() -> Rig {
    let rig = Rig::new();
    rig.listening.store(false, Ordering::SeqCst);
    rig.barge_in.store(true, Ordering::SeqCst);
    rig
}

#[test]
fn the_user_talking_over_koe_is_a_barge_in_told_once_with_the_utterance_from_its_start() {
    let mut rig = koe_speaks();
    rig.feed(Rig::quiet(5));
    rig.feed(Rig::speech(barge_in_frames() - 1));
    // Not yet: what the echo canceller leaves of Koe comes in short runs.
    assert!(rig.events().is_empty());
    rig.feed(Rig::speech(1));
    assert_eq!(vec!["barged_in:1"], rig.events());
    // The utterance goes on to its end with the VAD still paused, and its recognition has every sample.
    rig.feed([Rig::speech(10), Rig::quiet(60)].concat());
    assert_eq!(vec!["barged_in:1", "utterance:1:true"], rig.events());
    let utterance = &rig.utterances()[0];
    assert_eq!(utterance.samples, rig.recognizer.sessions()[0].written());
    assert!(utterance.pre_roll_samples > 0);
    // Then it watches again, while Koe has more to say.
    rig.feed(Rig::speech(3));
    rig.feed(Rig::quiet(2));
    assert_eq!(vec!["barged_in:1", "utterance:1:true"], rig.events());
}

#[test]
fn a_short_run_while_koe_speaks_is_dropped_untold_as_echo() {
    let mut rig = koe_speaks();
    for _ in 0..5 {
        rig.feed(Rig::speech(barge_in_frames() - 1));
        rig.feed(Rig::quiet(1));
    }
    assert!(rig.events().is_empty(), "{:?}", rig.events());
    // Each one's recognition was opened and cancelled.
    assert!(rig.recognizer.sessions().iter().all(|s| s.cancelled()));
}

#[test]
fn without_barge_in_koe_speaking_keeps_it_deaf() {
    let mut rig = Rig::new();
    rig.listening.store(false, Ordering::SeqCst);
    rig.feed(Rig::speech(barge_in_frames() * 3));
    assert!(rig.events().is_empty());
    assert!(rig.recognizer.sessions().is_empty());
}

#[test]
fn the_vad_back_while_holding_tells_the_utterance_as_usual() {
    let mut rig = koe_speaks();
    rig.feed(Rig::speech(3));
    rig.listening.store(true, Ordering::SeqCst);
    rig.feed([Rig::speech(10), Rig::quiet(60)].concat());
    assert_eq!(vec!["start:1", "utterance:1:true"], rig.events());
}

#[test]
fn an_utterance_told_while_listening_is_dropped_when_watching_begins() {
    let mut rig = Rig::new();
    rig.barge_in.store(true, Ordering::SeqCst);
    rig.feed(Rig::speech(5));
    rig.listening.store(false, Ordering::SeqCst);
    rig.feed(Rig::speech(1));
    assert_eq!(vec!["start:1", "discarded:1:vad_paused"], rig.events());
}

#[test]
fn the_gate_still_wins_over_watching() {
    let mut rig = koe_speaks();
    let _token = rig.gate.playback_started("tone.tool");
    rig.feed(Rig::speech(barge_in_frames() * 2));
    assert_eq!(vec!["gate:Paused"], rig.events());
}
