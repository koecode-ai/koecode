//! `AudioTrackOutputTest` (Android's `app`): [`StreamOutput`] on a fake sink, the turns of its playback thread
//! driven by hand ([`StreamOutput::step`]). Every case applies to `cpal`: the sink is the part that changes.

use std::sync::mpsc;
use std::sync::{Arc, Mutex, MutexGuard};
use std::time::{Duration, Instant};

use crate::audio::{
    AudioOutput, PcmClip, PcmSink, PlaybackEnd, PlaybackListener, PresentedFrame, StreamOutput,
};
use crate::testing::FakeClock;
use crate::time::SystemClock;

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap()
}

#[derive(Default)]
struct SinkState {
    written: Vec<i16>,
    head: u64,
    play_calls: usize,
    flushes: usize,
    paused: bool,
    released: bool,
    stale: bool,
    stamp: Option<PresentedFrame>,
}

/// The fake sink: the test keeps a handle and moves the head by hand.
#[derive(Clone)]
struct FakeSink {
    rate: u32,
    capacity: usize,
    state: Arc<Mutex<SinkState>>,
}

impl FakeSink {
    fn new(rate: u32) -> Self {
        Self {
            rate,
            capacity: 1_000,
            state: Arc::default(),
        }
    }

    fn s(&self) -> MutexGuard<'_, SinkState> {
        lock(&self.state)
    }

    fn written(&self) -> usize {
        self.s().written.len()
    }

    fn set_head(&self, head: u64) {
        self.s().head = head;
    }

    /// The device consumes everything written.
    fn drain(&self) {
        let mut s = self.s();
        s.head = s.written.len() as u64;
    }
}

impl PcmSink for FakeSink {
    fn sample_rate(&self) -> u32 {
        self.rate
    }

    fn play(&mut self) {
        self.s().play_calls += 1;
    }

    fn write(&mut self, samples: &[i16]) -> isize {
        let mut s = self.s();
        let room =
            (self.capacity as i64 - (s.written.len() as i64 - s.head as i64)).max(0) as usize;
        let n = room.min(samples.len());
        s.written.extend_from_slice(&samples[..n]);
        n as isize
    }

    fn head_position(&self) -> u64 {
        self.s().head
    }

    fn timestamp(&self) -> Option<PresentedFrame> {
        self.s().stamp
    }

    fn pause(&mut self) {
        self.s().paused = true;
    }

    fn resume(&mut self) {
        self.s().paused = false;
    }

    fn pause_and_flush(&mut self) {
        let mut s = self.s();
        s.flushes += 1;
        s.written.clear();
        s.head = 0;
    }

    fn is_stale(&self) -> bool {
        self.s().stale
    }

    fn release(&mut self) {
        self.s().released = true;
    }
}

#[derive(Default)]
struct Record {
    starts: usize,
    ends: Vec<PlaybackEnd>,
}

/// A listener the test keeps a handle of.
#[derive(Clone, Default)]
struct Recorder(Arc<Mutex<Record>>);

impl Recorder {
    fn boxed(&self) -> Box<dyn PlaybackListener> {
        Box::new(self.clone())
    }

    fn starts(&self) -> usize {
        lock(&self.0).starts
    }

    fn ends(&self) -> Vec<PlaybackEnd> {
        lock(&self.0).ends.clone()
    }

    fn single_end(&self) -> PlaybackEnd {
        let ends = self.ends();
        assert_eq!(1, ends.len(), "{ends:?}");
        ends[0]
    }
}

impl PlaybackListener for Recorder {
    fn on_started(&self) {
        lock(&self.0).starts += 1;
    }

    fn on_ended(&self, end: PlaybackEnd) {
        lock(&self.0).ends.push(end);
    }
}

struct Rig {
    clock: Arc<FakeClock>,
    nanos: Arc<Mutex<i64>>,
    sinks: Arc<Mutex<Vec<FakeSink>>>,
    activity: Arc<Mutex<Vec<bool>>>,
    output: StreamOutput,
}

impl Rig {
    fn new() -> Self {
        let clock = Arc::new(FakeClock::new(1_000));
        let nanos = Arc::new(Mutex::new(5_000_000_000i64));
        let sinks: Arc<Mutex<Vec<FakeSink>>> = Arc::default();
        let activity: Arc<Mutex<Vec<bool>>> = Arc::default();
        let opened = sinks.clone();
        let active = activity.clone();
        let now = nanos.clone();
        let output = StreamOutput::builder(
            "test-out",
            move |rate| {
                let sink = FakeSink::new(rate);
                lock(&opened).push(sink.clone());
                Ok(Box::new(sink) as Box<dyn PcmSink>)
            },
            clock.clone(),
        )
        .on_active_changed(move |a| lock(&active).push(a))
        .nano_time(move || *lock(&now))
        .build();
        Self {
            clock,
            nanos,
            sinks,
            activity,
            output,
        }
    }

    fn sink(&self, i: usize) -> FakeSink {
        lock(&self.sinks)[i].clone()
    }

    fn single_sink(&self) -> FakeSink {
        let sinks = lock(&self.sinks);
        assert_eq!(1, sinks.len());
        sinks[0].clone()
    }

    fn sink_count(&self) -> usize {
        lock(&self.sinks).len()
    }

    fn activity(&self) -> Vec<bool> {
        lock(&self.activity).clone()
    }

    fn nanos(&self) -> i64 {
        *lock(&self.nanos)
    }

    fn play(&self, c: PcmClip, kind: &str, listener: &Recorder) {
        self.output.play(c, kind, listener.boxed());
    }
}

fn clip(frames: usize) -> PcmClip {
    clip_at(frames, 1_000)
}

fn clip_at(frames: usize, rate: u32) -> PcmClip {
    PcmClip::new((0..frames).map(|i| (i + 1) as i16).collect(), rate)
}

#[test]
fn clips_play_back_to_back_and_each_ends_once_when_the_head_passes_its_last_frame() {
    let rig = Rig::new();
    let first = Recorder::default();
    let second = Recorder::default();
    rig.play(clip(300), "tts", &first);
    rig.play(clip(200), "tts", &second);

    assert_eq!(Some(StreamOutput::POLL_MS), rig.output.step());
    let sink = rig.single_sink();
    assert_eq!(500, sink.written());
    assert_eq!(1, sink.s().play_calls);
    assert_eq!(0, first.starts());

    sink.set_head(299);
    rig.output.step();
    assert_eq!(1, first.starts());
    assert!(first.ends().is_empty());

    sink.set_head(300);
    rig.output.step();
    assert!(first.single_end().completed);
    assert_eq!(0, second.starts());

    sink.drain();
    rig.output.step();
    rig.output.step();
    assert_eq!(1, second.starts());
    assert!(second.single_end().completed);
    assert_eq!(1, first.ends().len());
    assert_eq!(1, rig.sink_count());
}

#[test]
fn the_output_latency_comes_from_the_timestamp_of_the_presented_frames() {
    let rig = Rig::new();
    let listener = Recorder::default();
    rig.play(clip(500), "tone.ready", &listener);
    rig.output.step();
    let sink = rig.single_sink();
    sink.drain();
    *lock(&rig.nanos) += 500_000_000;
    // Frame 400 left the speaker 10 ms ago: the last one (500) leaves 100 ms after it, 90 ms from now.
    sink.s().stamp = Some(PresentedFrame {
        frame_position: 400,
        nano_time: rig.nanos() - 10_000_000,
    });
    rig.clock.set(2_000);
    rig.output.step();

    let end = listener.single_end();
    assert_eq!(2_000, end.ended_at_ms);
    assert_eq!(90, end.output_latency_ms);
    assert_eq!(2_090, end.audible_end_ms());
}

#[test]
fn a_timestamp_from_before_the_playback_started_is_ignored() {
    let rig = Rig::new();
    let listener = Recorder::default();
    rig.play(clip(100), "tts", &listener);
    rig.output.step();
    // Left over from the stream before the last flush.
    rig.single_sink().s().stamp = Some(PresentedFrame {
        frame_position: 0,
        nano_time: rig.nanos() - 1,
    });
    rig.single_sink().drain();
    rig.output.step();
    assert_eq!(0, listener.single_end().output_latency_ms);
}

#[test]
fn what_does_not_fit_is_written_in_later_turns() {
    let rig = Rig::new();
    let listener = Recorder::default();
    rig.play(clip(2_500), "tts", &listener);
    rig.output.step();
    let sink = rig.single_sink();
    assert_eq!(1_000, sink.written());
    sink.drain();
    rig.output.step();
    assert_eq!(2_000, sink.written());
    sink.drain();
    rig.output.step();
    sink.drain();
    rig.output.step();
    assert_eq!(2_500, sink.written());
    assert!(listener.single_end().completed);
}

#[test]
fn stop_ends_what_plays_and_what_waits_as_not_completed_and_flushes() {
    let rig = Rig::new();
    let playing = Recorder::default();
    let queued = Recorder::default();
    rig.play(clip(300), "tts", &playing);
    rig.output.step();
    rig.single_sink().set_head(100);
    rig.output.step();
    rig.play(clip(300), "tts", &queued);
    rig.output.stop();
    rig.output.step();

    assert!(!playing.single_end().completed);
    assert!(!queued.single_end().completed);
    assert_eq!(1, rig.single_sink().s().flushes);

    // A clip played after the stop plays normally, from frame 0.
    let after = Recorder::default();
    rig.play(clip(100), "tts", &after);
    rig.output.step();
    rig.single_sink().drain();
    rig.output.step();
    assert!(after.single_end().completed);
    assert_eq!(1, playing.ends().len());
}

#[test]
fn a_clip_at_another_rate_waits_for_the_drain_and_gets_a_new_sink() {
    let rig = Rig::new();
    let tts = Recorder::default();
    let other = Recorder::default();
    rig.play(clip_at(100, 22_050), "tts", &tts);
    rig.play(clip_at(100, 48_000), "tts", &other);
    rig.output.step();
    assert_eq!(1, rig.sink_count());
    rig.sink(0).drain();
    rig.output.step();
    assert!(tts.single_end().completed);
    assert_eq!(2, rig.sink_count());
    assert!(rig.sink(0).s().released);
    assert_eq!(48_000, rig.sink(1).rate);
    rig.sink(1).drain();
    rig.output.step();
    assert!(other.single_end().completed);
}

#[test]
fn a_stale_sink_is_rebuilt_before_the_next_clip_only_when_nothing_plays() {
    let rig = Rig::new();
    let first = Recorder::default();
    rig.play(clip(100), "tts", &first);
    rig.output.step();
    rig.sink(0).s().stale = true;
    let second = Recorder::default();
    rig.play(clip(100), "tts", &second);
    rig.output.step();
    assert_eq!(1, rig.sink_count()); // The first clip still plays on it.
    rig.sink(0).drain();
    rig.output.step();
    assert_eq!(2, rig.sink_count());
    rig.sink(1).drain();
    rig.output.step();
    assert!(first.single_end().completed);
    assert!(second.single_end().completed);
}

#[test]
fn a_head_that_stops_moving_fails_the_playback_and_the_sink_is_replaced() {
    let rig = Rig::new();
    let listener = Recorder::default();
    rig.play(clip(100), "tts", &listener);
    rig.output.step();
    rig.clock.advance(StreamOutput::STALL_MS + 1);
    rig.output.step();
    assert!(!listener.single_end().completed);
    assert!(rig.sink(0).s().released);

    let next = Recorder::default();
    rig.play(clip(100), "tts", &next);
    rig.output.step();
    assert_eq!(2, rig.sink_count());
}

#[test]
fn a_sink_the_platform_refuses_ends_the_clip_as_not_completed() {
    let refusing = StreamOutput::builder(
        "test-out",
        |_| Err("no device".to_string()),
        Arc::new(FakeClock::new(1_000)),
    )
    .build();
    let listener = Recorder::default();
    refusing.play(clip(100), "tts", listener.boxed());
    refusing.step();
    assert!(!listener.single_end().completed);
}

#[test]
fn the_output_is_active_until_it_stayed_drained_for_a_while() {
    let rig = Rig::new();
    rig.play(clip(100), "tts", &Recorder::default());
    rig.output.step();
    assert_eq!(vec![true], rig.activity());
    rig.sink(0).drain();
    let wait = rig.output.step();
    assert_eq!(Some(StreamOutput::IDLE_RELEASE_MS), wait);
    assert_eq!(vec![true], rig.activity());
    assert_eq!(0, rig.sink(0).s().flushes);

    rig.clock.advance(StreamOutput::IDLE_RELEASE_MS);
    assert_eq!(None, rig.output.step());
    assert_eq!(vec![true, false], rig.activity());
    assert_eq!(1, rig.sink(0).s().flushes);
}

#[test]
fn a_clip_that_arrives_while_drained_follows_on_the_same_stream() {
    let rig = Rig::new();
    let first = Recorder::default();
    rig.play(clip(100), "tts", &first);
    rig.output.step();
    rig.sink(0).drain();
    rig.output.step();
    let second = Recorder::default();
    rig.play(clip(100), "tts", &second);
    rig.output.step();
    assert_eq!(200, rig.sink(0).written());
    rig.sink(0).drain();
    rig.output.step();
    assert!(second.single_end().completed);
    assert_eq!(vec![true], rig.activity());
}

/// Waits (bounded) for `listener` to hear its end: a refused clip ends from a thread of its own, never inside
/// `play` (the contract of [`AudioOutput::play`]).
fn await_end(listener: &Recorder) -> PlaybackEnd {
    let deadline = Instant::now() + Duration::from_secs(10);
    while Instant::now() < deadline {
        if let Some(end) = listener.ends().first() {
            return *end;
        }
        std::thread::yield_now();
    }
    panic!("no end within 10 s");
}

#[test]
fn close_ends_what_waits_and_rejects_new_clips() {
    let rig = Rig::new();
    let queued = Recorder::default();
    rig.play(clip(100), "tts", &queued);
    rig.output.close();
    assert!(!queued.single_end().completed);
    let late = Recorder::default();
    rig.play(clip(100), "tts", &late);
    assert!(!await_end(&late).completed);
    assert_eq!(1, late.ends().len());
}

/// Ends delivered to a channel, for the real thread.
struct Channel(Mutex<mpsc::Sender<PlaybackEnd>>);

impl PlaybackListener for Channel {
    fn on_ended(&self, end: PlaybackEnd) {
        let _ = lock(&self.0).send(end);
    }
}

#[test]
fn on_the_real_thread_the_end_arrives_once() {
    let sink = FakeSink::new(1_000);
    let handle = sink.clone();
    let threaded = StreamOutput::builder(
        "test-out",
        move |_| Ok(Box::new(sink.clone()) as Box<dyn PcmSink>),
        Arc::new(SystemClock),
    )
    .start()
    .unwrap();
    let (tx, rx) = mpsc::channel();
    threaded.play(clip(100), "tone.ready", Box::new(Channel(Mutex::new(tx))));
    // The fake device consumes everything once the clip is in.
    let deadline = Instant::now() + Duration::from_secs(10);
    while handle.written() < 100 && Instant::now() < deadline {
        std::thread::yield_now();
    }
    handle.drain();
    let end = rx.recv_timeout(Duration::from_secs(10)).expect("an end");
    assert!(end.completed);
    threaded.close();
    // Closing ends nothing more: the clip already ended, once (Kotlin waits 50 ms here; nothing is left to end).
    assert!(rx.try_recv().is_err());
}

/// Barge-in: the user talks over Koe, Koe holds where it is; if it was not the user, it goes on from the same sample.
#[test]
fn a_pause_holds_what_plays_without_dropping_it_and_a_resume_goes_on() {
    let rig = Rig::new();
    let playing = Recorder::default();
    let next = Recorder::default();
    rig.play(clip(300), "tts", &playing);
    rig.output.step();
    rig.single_sink().set_head(100);
    rig.output.step();

    rig.output.pause();
    rig.output.step();
    assert!(rig.single_sink().s().paused);
    // A clip given while paused waits; a still head for longer than a stall is no failure.
    rig.play(clip(100), "tts", &next);
    rig.clock.advance(StreamOutput::STALL_MS + 1);
    rig.output.step();
    assert_eq!(1, rig.single_sink().s().play_calls);
    assert!(playing.ends().is_empty() && next.ends().is_empty());
    assert_eq!(0, rig.single_sink().s().flushes);
    assert_eq!(300, rig.single_sink().s().written.len());

    rig.output.resume();
    rig.output.step();
    assert!(!rig.single_sink().s().paused);
    rig.single_sink().set_head(300);
    rig.output.step();
    assert!(playing.single_end().completed);
    assert_eq!(400, rig.single_sink().s().written.len());
    rig.single_sink().drain();
    rig.output.step();
    assert!(next.single_end().completed);
}

#[test]
fn a_stop_ends_a_pause_and_what_it_held() {
    let rig = Rig::new();
    let playing = Recorder::default();
    rig.play(clip(300), "tts", &playing);
    rig.output.step();
    rig.output.pause();
    rig.output.step();
    rig.output.stop();
    rig.output.step();
    assert!(!playing.single_end().completed);
    assert_eq!(1, rig.single_sink().s().flushes);

    // The next message plays: the stop left no pause behind.
    let after = Recorder::default();
    rig.play(clip(100), "tts", &after);
    rig.output.step();
    rig.single_sink().drain();
    rig.output.step();
    assert!(after.single_end().completed);
}
