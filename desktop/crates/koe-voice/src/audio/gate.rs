//! `core:voice` `audio/PlaybackGate` and `audio/GatedAudioOutput`.

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard};

use super::output::{AudioOutput, PlaybackEnd, PlaybackListener};
use super::pcm::PcmClip;
use crate::time::MonotonicClock;

/// A change of the gate since the last poll.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum GateTransition {
    /// The VAD goes deaf: what is playing (the kinds, in the order they started).
    Paused { reasons: Vec<String> },
    /// Listening resumes. `waited_ms`: from the last real end of playback to the moment listening resumed.
    Resumed {
        waited_ms: i64,
        output_latency_ms: i64,
        margin_ms: i64,
    },
}

#[derive(Default)]
struct GateState {
    active: BTreeMap<u64, String>,
    next_id: u64,
    resume_at_ms: Option<i64>,
    last_end_ms: i64,
    last_latency_ms: i64,
    last_margin_ms: i64,
    reported_paused: bool,
    /// A playback that started and ended between two polls still pauses the VAD once.
    started_since_poll: bool,
}

impl GateState {
    fn is_paused(&self, now_ms: i64) -> bool {
        !self.active.is_empty() || self.resume_at_ms.is_some_and(|at| now_ms < at)
    }
}

/// Pauses the VAD while our own audio plays (TTS, tones), so the app never hears itself. Listening resumes only after
/// the real end of playback + the output latency of the route + a margin that depends on the route. With the fixes of
/// the iPhone's self-hearing review:
///
/// - **Leak 1** (a stale «playback ended» re-arms the VAD while a newer playback sounds): the gate stays paused while
///   any playback is active, and the last end wins: an end never moves the resume earlier.
/// - **Leak 3** (the end measured at the engine, not the speaker): the player reports the real end and the route's
///   output latency, and on Bluetooth the margin is larger.
/// - **Leak 5** (a playback stopped by a capture restart taken as a legitimate end): each playback has its own token,
///   reported once; a second end of the same token is ignored.
///
/// Thread-safe: players report from their threads, the capture thread polls once per frame.
pub struct PlaybackGate {
    clock: Arc<dyn MonotonicClock>,
    speaker_margin_ms: AtomicI64,
    bluetooth_margin_ms: AtomicI64,
    on_bluetooth: AtomicBool,
    state: Mutex<GateState>,
}

impl PlaybackGate {
    /// The iPhone's fixed margin (`VoiceServicesAdapter`: output latency + 150 ms).
    pub const SPEAKER_MARGIN_MS: i64 = 150;

    /// 150 ms plus the +400–500 ms the review asks for on Bluetooth (leak 3).
    pub const BLUETOOTH_MARGIN_MS: i64 = 600;

    /// A gate with the default margins.
    pub fn new(clock: Arc<dyn MonotonicClock>) -> Self {
        Self::with_margins(clock, Self::SPEAKER_MARGIN_MS, Self::BLUETOOTH_MARGIN_MS)
    }

    pub fn with_margins(
        clock: Arc<dyn MonotonicClock>,
        speaker_margin_ms: i64,
        bluetooth_margin_ms: i64,
    ) -> Self {
        Self {
            clock,
            speaker_margin_ms: AtomicI64::new(speaker_margin_ms.max(0)),
            bluetooth_margin_ms: AtomicI64::new(bluetooth_margin_ms.max(0)),
            on_bluetooth: AtomicBool::new(false),
            state: Mutex::new(GateState {
                next_id: 1,
                ..GateState::default()
            }),
        }
    }

    fn state(&self) -> MutexGuard<'_, GateState> {
        self.state.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// Margin after the end of playback plus latency on the speaker, wired or USB outputs.
    pub fn speaker_margin_ms(&self) -> i64 {
        self.speaker_margin_ms.load(Ordering::SeqCst)
    }

    /// Never negative.
    pub fn set_speaker_margin_ms(&self, value: i64) {
        self.speaker_margin_ms.store(value.max(0), Ordering::SeqCst);
    }

    /// Margin on a Bluetooth output, whose real latency is longer and less certain than it reports.
    pub fn bluetooth_margin_ms(&self) -> i64 {
        self.bluetooth_margin_ms.load(Ordering::SeqCst)
    }

    /// Never negative.
    pub fn set_bluetooth_margin_ms(&self, value: i64) {
        self.bluetooth_margin_ms
            .store(value.max(0), Ordering::SeqCst);
    }

    /// Whether the output is Bluetooth now.
    pub fn on_bluetooth(&self) -> bool {
        self.on_bluetooth.load(Ordering::SeqCst)
    }

    /// The route service keeps it current.
    pub fn set_on_bluetooth(&self, value: bool) {
        self.on_bluetooth.store(value, Ordering::SeqCst);
    }

    /// The margin of the current route.
    pub fn margin_ms(&self) -> i64 {
        if self.on_bluetooth() {
            self.bluetooth_margin_ms()
        } else {
            self.speaker_margin_ms()
        }
    }

    /// Call right before writing audio to the output. Returns a token for
    /// [`PlaybackGate::playback_finished`].
    pub fn playback_started(&self, kind: &str) -> u64 {
        let mut state = self.state();
        let id = state.next_id;
        state.next_id += 1;
        state.active.insert(id, kind.to_string());
        state.started_since_poll = true;
        id
    }

    /// Call when playback really ended (the output played its last frame), or was stopped, with the output latency
    /// of the current route, ended now. Only the first end of a token counts.
    pub fn playback_finished(&self, token: u64, output_latency_ms: i64) {
        self.playback_finished_at(token, output_latency_ms, self.clock.now_ms());
    }

    /// [`PlaybackGate::playback_finished`], ended at `ended_at_ms`.
    pub fn playback_finished_at(&self, token: u64, output_latency_ms: i64, ended_at_ms: i64) {
        let mut state = self.state();
        if state.active.remove(&token).is_none() {
            return;
        }
        let latency = output_latency_ms.max(0);
        let margin = self.margin_ms();
        let resume_at = ended_at_ms + latency + margin;
        // The last end wins: an earlier one (another token, a late report) never brings the resume forward.
        if resume_at >= state.resume_at_ms.unwrap_or(i64::MIN) {
            state.resume_at_ms = Some(resume_at);
            state.last_end_ms = ended_at_ms;
            state.last_latency_ms = latency;
            state.last_margin_ms = margin;
        }
    }

    /// Whether the VAD must stay deaf now: something plays, or the last end has not drained yet.
    pub fn is_paused(&self) -> bool {
        self.is_paused_at(self.clock.now_ms())
    }

    pub fn is_paused_at(&self, now_ms: i64) -> bool {
        self.state().is_paused(now_ms)
    }

    /// Whether something is playing right now (not counting the drain after the end).
    pub fn is_playing(&self) -> bool {
        !self.state().active.is_empty()
    }

    /// A listener (a capture run) starts polling: playbacks that already ended before it do not pause it. Returns
    /// whether it starts paused (something is playing or still draining).
    pub fn attach(&self) -> bool {
        self.attach_at(self.clock.now_ms())
    }

    pub fn attach_at(&self, now_ms: i64) -> bool {
        let mut state = self.state();
        state.started_since_poll = false;
        state.reported_paused = state.is_paused(now_ms);
        state.reported_paused
    }

    /// Reports a change since the last poll (pause starts, listening resumes), or `None`.
    pub fn poll(&self) -> Option<GateTransition> {
        self.poll_at(self.clock.now_ms())
    }

    pub fn poll_at(&self, now_ms: i64) -> Option<GateTransition> {
        let mut state = self.state();
        let paused =
            state.is_paused(now_ms) || (state.started_since_poll && !state.reported_paused);
        state.started_since_poll = false;
        if paused == state.reported_paused {
            return None;
        }
        state.reported_paused = paused;
        if paused {
            Some(GateTransition::Paused {
                reasons: state.active.values().cloned().collect(),
            })
        } else {
            state.resume_at_ms = None;
            Some(GateTransition::Resumed {
                waited_ms: now_ms - state.last_end_ms,
                output_latency_ms: state.last_latency_ms,
                margin_ms: state.last_margin_ms,
            })
        }
    }
}

/// An [`AudioOutput`] that keeps the [`PlaybackGate`] informed: every clip pauses the VAD from the moment it is
/// queued until its real end plus the route's latency and margin. Every playback of our own (TTS, tones) goes
/// through one, so the app never hears itself.
///
/// The gate is told before `output` gets the clip (earlier than the first sample, never later) and before
/// [`PlaybackListener::on_ended`] reaches the caller, so whoever reacts to the end already finds the gate draining.
///
/// [`GatedAudioOutput::heard_through`] makes an exception: a clip given while it says so plays without closing the
/// gate, because the echo canceller takes it out of the microphone and the user may talk over it (barge-in).
pub struct GatedAudioOutput {
    output: Arc<dyn AudioOutput>,
    gate: Arc<PlaybackGate>,
    heard_through: Box<dyn Fn() -> bool + Send + Sync>,
}

impl GatedAudioOutput {
    pub fn new(output: Arc<dyn AudioOutput>, gate: Arc<PlaybackGate>) -> Self {
        Self {
            output,
            gate,
            heard_through: Box::new(|| false),
        }
    }

    /// Clips given while `heard_through` is true leave the gate open.
    pub fn heard_through(
        mut self,
        heard_through: impl Fn() -> bool + Send + Sync + 'static,
    ) -> Self {
        self.heard_through = Box::new(heard_through);
        self
    }
}

struct GatedListener {
    gate: Arc<PlaybackGate>,
    token: u64,
    listener: Box<dyn PlaybackListener>,
}

impl PlaybackListener for GatedListener {
    fn on_started(&self) {
        self.listener.on_started();
    }

    fn on_ended(&self, end: PlaybackEnd) {
        self.gate
            .playback_finished_at(self.token, end.output_latency_ms, end.ended_at_ms);
        self.listener.on_ended(end);
    }
}

impl AudioOutput for GatedAudioOutput {
    fn play(&self, clip: PcmClip, kind: &str, listener: Box<dyn PlaybackListener>) {
        if (self.heard_through)() {
            self.output.play(clip, kind, listener);
            return;
        }
        let token = self.gate.playback_started(kind);
        self.output.play(
            clip,
            kind,
            Box::new(GatedListener {
                gate: self.gate.clone(),
                token,
                listener,
            }),
        );
    }

    fn stop(&self) {
        self.output.stop();
    }

    fn pause(&self) {
        self.output.pause();
    }

    fn resume(&self) {
        self.output.resume();
    }
}
