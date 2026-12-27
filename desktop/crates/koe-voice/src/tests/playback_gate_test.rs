//! `PlaybackGateTest`: the gate's pause and resume, the route margin and the ways the app could hear itself.
//! Also [`GatedAudioOutput`], which Android tests through the adapter.

use std::sync::{Arc, Mutex};

use crate::audio::{
    AudioOutput, GateTransition, GatedAudioOutput, PcmClip, PlaybackEnd, PlaybackGate,
    PlaybackListener,
};
use crate::testing::FakeClock;

struct Rig {
    clock: Arc<FakeClock>,
    gate: PlaybackGate,
}

impl Rig {
    fn new() -> Self {
        let clock = Arc::new(FakeClock::default());
        let gate = PlaybackGate::new(clock.clone());
        Self { clock, gate }
    }

    fn now(&self, ms: i64) {
        self.clock.set(ms);
    }
}

fn resumed(waited_ms: i64, output_latency_ms: i64, margin_ms: i64) -> Option<GateTransition> {
    Some(GateTransition::Resumed {
        waited_ms,
        output_latency_ms,
        margin_ms,
    })
}

fn is_resumed(t: Option<GateTransition>) -> bool {
    matches!(t, Some(GateTransition::Resumed { .. }))
}

fn is_paused(t: Option<GateTransition>) -> bool {
    matches!(t, Some(GateTransition::Paused { .. }))
}

#[test]
fn pauses_while_playing_and_resumes_after_end_plus_latency_plus_margin() {
    let r = Rig::new();
    let gate = &r.gate;
    assert_eq!(None, gate.poll());
    r.now(1_000);
    let tts = gate.playback_started("tts");
    assert_eq!(
        Some(GateTransition::Paused {
            reasons: vec!["tts".into()]
        }),
        gate.poll()
    );
    r.now(4_000);
    assert_eq!(None, gate.poll());
    // Real end at 4000.
    gate.playback_finished(tts, 80);
    r.now(4_229);
    assert!(gate.is_paused());
    assert_eq!(None, gate.poll());
    r.now(4_230);
    assert_eq!(resumed(230, 80, 150), gate.poll());
    assert!(!gate.is_paused());
    assert_eq!(None, gate.poll());
}

#[test]
fn margins_are_configurable_and_never_negative() {
    let r = Rig::new();
    let gate = &r.gate;
    gate.set_speaker_margin_ms(500);
    let t = gate.playback_started("tone");
    gate.poll();
    gate.playback_finished_at(t, 200, 0);
    r.now(699);
    assert!(gate.is_paused());
    r.now(700);
    assert!(is_resumed(gate.poll()));
    gate.set_speaker_margin_ms(-5);
    gate.set_bluetooth_margin_ms(-5);
    assert_eq!(0, gate.speaker_margin_ms());
    assert_eq!(0, gate.bluetooth_margin_ms());
    let clamped = PlaybackGate::with_margins(r.clock.clone(), -1, -1);
    assert_eq!(
        (0, 0),
        (clamped.speaker_margin_ms(), clamped.bluetooth_margin_ms())
    );
}

#[test]
fn bluetooth_waits_longer() {
    // Leak 3: the speaker's 150 ms margin left the tail of the TTS audible on Bluetooth.
    let r = Rig::new();
    let gate = &r.gate;
    gate.set_on_bluetooth(true);
    assert_eq!(PlaybackGate::BLUETOOTH_MARGIN_MS, gate.margin_ms());
    assert!(gate.margin_ms() >= PlaybackGate::SPEAKER_MARGIN_MS + 400);
    let tts = gate.playback_started("tts");
    gate.poll();
    gate.playback_finished_at(tts, 200, 1_000);
    r.now(1_000 + 200 + PlaybackGate::SPEAKER_MARGIN_MS);
    assert!(
        gate.is_paused(),
        "the speaker's margin is not enough on Bluetooth"
    );
    r.now(1_000 + 200 + PlaybackGate::BLUETOOTH_MARGIN_MS);
    assert_eq!(
        resumed(200 + PlaybackGate::BLUETOOTH_MARGIN_MS, 200, 600),
        gate.poll()
    );
    // Back on the speaker.
    gate.set_on_bluetooth(false);
    assert_eq!(PlaybackGate::SPEAKER_MARGIN_MS, gate.margin_ms());
}

#[test]
fn overlapping_playbacks_resume_after_the_last_one() {
    let r = Rig::new();
    let gate = &r.gate;
    let tts = gate.playback_started("tts");
    let tone = gate.playback_started("tone");
    gate.poll();
    r.now(100);
    gate.playback_finished(tone, 0);
    r.now(1_000);
    assert!(gate.is_paused(), "tts still playing");
    gate.playback_finished(tts, 50);
    r.now(1_199);
    assert_eq!(None, gate.poll());
    r.now(1_200);
    assert!(is_resumed(gate.poll()));
}

#[test]
fn a_stale_end_never_reopens_the_gate_while_a_newer_playback_sounds() {
    // Leak 1: the ready tone of message N ends while the TTS of message N+1 already plays.
    let r = Rig::new();
    let gate = &r.gate;
    let tone = gate.playback_started("tone");
    gate.poll();
    r.now(100);
    let tts = gate.playback_started("tts");
    r.now(200);
    gate.playback_finished(tone, 0);
    r.now(2_000);
    assert!(gate.is_paused());
    assert_eq!(None, gate.poll());
    gate.playback_finished(tts, 0);
    r.now(2_149);
    assert!(gate.is_paused());
    r.now(2_150);
    assert!(is_resumed(gate.poll()));
}

#[test]
fn the_last_end_wins_even_when_reported_first() {
    let r = Rig::new();
    let gate = &r.gate;
    let a = gate.playback_started("tts");
    let b = gate.playback_started("tone");
    gate.poll();
    gate.playback_finished_at(a, 0, 1_000);
    // Reported late, ended earlier.
    gate.playback_finished_at(b, 0, 500);
    r.now(1_149);
    assert!(gate.is_paused());
    r.now(1_150);
    assert_eq!(resumed(150, 0, 150), gate.poll());
}

#[test]
fn a_second_end_of_the_same_token_is_ignored() {
    // Leak 5: a playback stopped by a capture restart ends at the stop; its drained completion, reported later,
    // must not count as another end.
    let r = Rig::new();
    let gate = &r.gate;
    let tts = gate.playback_started("tts");
    gate.poll();
    gate.playback_finished_at(tts, 0, 100);
    let next = gate.playback_started("tts");
    gate.playback_finished_at(tts, 0, 300);
    r.now(5_000);
    assert!(gate.is_paused(), "the next playback still holds the gate");
    gate.playback_finished_at(next, 0, 5_000);
    r.now(5_150);
    assert!(is_resumed(gate.poll()));
}

#[test]
fn a_playback_between_two_polls_still_pauses_once() {
    let r = Rig::new();
    let gate = &r.gate;
    let tone = gate.playback_started("tone");
    gate.playback_finished_at(tone, 0, 0);
    // The next frame comes long after the resume deadline.
    r.now(10_000);
    assert!(is_paused(gate.poll()));
    assert!(is_resumed(gate.poll()));
}

#[test]
fn unknown_token_is_ignored() {
    let r = Rig::new();
    r.gate.playback_finished(42, 0);
    assert!(!r.gate.is_paused());
    assert!(!r.gate.is_playing());
}

#[test]
fn a_new_listener_ignores_playbacks_that_ended_before_it() {
    let r = Rig::new();
    let gate = &r.gate;
    let tts = gate.playback_started("tts");
    gate.playback_finished_at(tts, 50, 0);
    // Listening starts long after.
    r.now(10_000);
    assert!(!gate.attach());
    assert_eq!(None, gate.poll());
}

#[test]
fn a_new_listener_starts_paused_while_something_plays() {
    let r = Rig::new();
    let gate = &r.gate;
    let tts = gate.playback_started("tts");
    assert!(gate.is_playing());
    assert!(gate.attach());
    // Already paused: no new transition.
    assert_eq!(None, gate.poll());
    gate.playback_finished_at(tts, 0, 100);
    assert!(!gate.is_playing());
    r.now(250);
    assert!(is_resumed(gate.poll()));
}

/// An output that keeps what it is given.
#[derive(Default)]
struct KeptOutput {
    plays: Mutex<Vec<(String, Box<dyn PlaybackListener>)>>,
    stops: Mutex<usize>,
}

impl AudioOutput for KeptOutput {
    fn pause(&self) {}

    fn resume(&self) {}

    fn play(&self, _clip: PcmClip, kind: &str, listener: Box<dyn PlaybackListener>) {
        self.plays
            .lock()
            .unwrap()
            .push((kind.to_string(), listener));
    }

    fn stop(&self) {
        *self.stops.lock().unwrap() += 1;
    }
}

struct SeesGate {
    gate: Arc<PlaybackGate>,
    seen: Arc<Mutex<Vec<String>>>,
}

impl PlaybackListener for SeesGate {
    fn on_started(&self) {
        self.seen.lock().unwrap().push("started".into());
    }

    fn on_ended(&self, end: PlaybackEnd) {
        let playing = self.gate.is_playing();
        self.seen
            .lock()
            .unwrap()
            .push(format!("ended:{}:{playing}", end.completed));
    }
}

/// Not in Android's class (`GatedAudioOutput` has no test of its own there): the gate pauses from the moment a clip
/// is queued, and whoever hears its end already finds the gate draining.
#[test]
fn a_gated_output_pauses_from_the_play_and_drains_before_the_end_is_heard() {
    let clock = Arc::new(FakeClock::default());
    let gate = Arc::new(PlaybackGate::new(clock.clone()));
    let inner = Arc::new(KeptOutput::default());
    let gated = GatedAudioOutput::new(inner.clone(), gate.clone());
    let seen = Arc::new(Mutex::new(Vec::new()));
    gated.play(
        PcmClip::at_16k(vec![0; 160]),
        "tone.ready",
        Box::new(SeesGate {
            gate: gate.clone(),
            seen: seen.clone(),
        }),
    );
    assert!(gate.is_playing());
    assert_eq!(
        Some(GateTransition::Paused {
            reasons: vec!["tone.ready".into()]
        }),
        gate.poll()
    );
    let plays = std::mem::take(&mut *inner.plays.lock().unwrap());
    assert_eq!("tone.ready", plays[0].0);
    plays[0].1.on_started();
    plays[0].1.on_ended(PlaybackEnd {
        completed: true,
        ended_at_ms: 1_000,
        output_latency_ms: 40,
    });
    assert_eq!(
        vec!["started".to_string(), "ended:true:false".to_string()],
        *seen.lock().unwrap()
    );
    clock.set(1_189);
    assert!(gate.is_paused());
    clock.set(1_190);
    assert_eq!(resumed(190, 40, 150), gate.poll());
    gated.stop();
    assert_eq!(1, *inner.stops.lock().unwrap());
}

/// Barge-in: a clip given while the echo canceller takes our audio out of the microphone leaves the gate open, so
/// the user can be heard over it; one given otherwise closes it as always.
#[test]
fn a_clip_heard_through_leaves_the_gate_open() {
    let clock = Arc::new(FakeClock::default());
    let gate = Arc::new(PlaybackGate::new(clock.clone()));
    let inner = Arc::new(KeptOutput::default());
    let through = Arc::new(std::sync::atomic::AtomicBool::new(true));
    let armed = through.clone();
    let gated = GatedAudioOutput::new(inner.clone(), gate.clone())
        .heard_through(move || armed.load(std::sync::atomic::Ordering::SeqCst));
    let seen = Arc::new(Mutex::new(Vec::new()));
    let listener = || {
        Box::new(SeesGate {
            gate: gate.clone(),
            seen: seen.clone(),
        })
    };
    gated.play(PcmClip::at_16k(vec![0; 160]), "tts", listener());
    assert!(!gate.is_playing());
    assert_eq!(None, gate.poll());
    assert_eq!(1, inner.plays.lock().unwrap().len());

    through.store(false, std::sync::atomic::Ordering::SeqCst);
    gated.play(PcmClip::at_16k(vec![0; 160]), "tts", listener());
    assert!(gate.is_playing());
}
