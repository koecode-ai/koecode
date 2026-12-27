//! Our own [`AudioOutput`] (Android's `AudioTrackOutput`): every clip goes into
//! one streaming sink, back to back, and its end is the real one: the device consumed its last frame
//! ([`PcmSink::head_position`]), and [`PcmSink::timestamp`] says how long that frame still takes to leave the speaker
//! or the headphones ([`PlaybackEnd::output_latency_ms`]). Not the clip's duration, which would open the VAD while
//! the end still sounds.
//!
//! One playback thread owns the sink: it writes without blocking, polls the head every [`StreamOutput::POLL_MS`]
//! while something plays, and calls the listeners (never from inside [`AudioOutput::play`]). A clip at another rate,
//! or a sink that no longer follows the route ([`PcmSink::is_stale`]), waits until what plays drained and then gets
//! a new sink. [`StreamOutput::IDLE_RELEASE_MS`] after everything drained the sink is paused and flushed;
//! `on_active_changed` hears the output become busy and idle. The TTS and the tones have one each, so a tone never
//! waits behind a long answer.
//!
//! The sink is a `cpal` stream on the desktop ([`super::CpalSink`]) and a fake in the tests, which drive the
//! thread's turns by hand ([`StreamOutput::step`]).

use std::collections::VecDeque;
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use super::output::{AudioOutput, PlaybackEnd, PlaybackListener};
use super::pcm::PcmClip;
use crate::facts;
use crate::log::{NoLog, VoiceLog};
use crate::time::MonotonicClock;

/// Where [`StreamOutput`] writes: a `cpal` stream on the desktop, a fake in the tests. Used from the output's
/// playback thread only.
pub trait PcmSink: Send {
    /// The rate of the clips it takes.
    fn sample_rate(&self) -> u32;

    /// Starts consuming what is written (idempotent).
    fn play(&mut self);

    /// Writes without blocking: the frames accepted (0 when the buffer is full), negative on error.
    fn write(&mut self, samples: &[i16]) -> isize;

    /// Frames the device consumed since the last [`PcmSink::pause_and_flush`].
    fn head_position(&self) -> u64;

    /// A frame recently presented at the output and when ([`crate::time::monotonic_nanos`]), or `None` when unknown.
    fn timestamp(&self) -> Option<PresentedFrame>;

    /// Stops consuming at once and drops what was not consumed; [`PcmSink::head_position`] starts again at 0.
    fn pause_and_flush(&mut self);

    /// Stops consuming at once and keeps what was written: [`PcmSink::resume`] plays on from the same frame, and the
    /// head stays where it was meanwhile.
    fn pause(&mut self);

    /// Consumes again after [`PcmSink::pause`].
    fn resume(&mut self);

    /// The route it was built for is no longer the system's: rebuild it before the next clip.
    fn is_stale(&self) -> bool {
        false
    }

    /// The device it plays on, for the logs.
    fn describe_route(&self) -> Option<String> {
        None
    }

    fn release(&mut self);
}

/// [`PcmSink::timestamp`]: `frame_position` left the speaker at `nano_time`.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct PresentedFrame {
    pub frame_position: u64,
    pub nano_time: i64,
}

/// Opens the sink of one rate; an error when the platform refuses it.
pub type OpenSink = Box<dyn Fn(u32) -> Result<Box<dyn PcmSink>, String> + Send + Sync>;

struct Entry {
    clip: PcmClip,
    kind: String,
    listener: Box<dyn PlaybackListener>,
    start_frame: u64,
    end_frame: u64,
    started: bool,
}

/// What callers hand to the playback thread, under its lock.
#[derive(Default)]
struct Inbox {
    clips: VecDeque<Entry>,
    to_cancel: Vec<Entry>,
    stop_requested: bool,
    closed: bool,
    /// [`AudioOutput::pause`] asked, until a resume or a stop.
    paused: bool,
}

/// The playback thread's own state.
struct Player {
    sink: Option<Box<dyn PcmSink>>,
    /// Written or being written, in order; `write_index` is the first one not fully written.
    in_flight: VecDeque<Entry>,
    write_index: usize,
    write_offset: usize,
    frames_queued: u64,
    last_head: u64,
    last_progress_at_ms: i64,
    active: bool,
    sink_playing: bool,
    /// When the sink last started to play: a timestamp older than that is from before a flush.
    playing_since_nanos: i64,
    /// When the stream drained, while it waits [`StreamOutput::IDLE_RELEASE_MS`] for another clip.
    idle_since_ms: Option<i64>,
    /// Clips taken from the inbox that wait for the sink (another rate, or a stale sink, while one drains).
    pending: VecDeque<Entry>,
    /// Held by [`AudioOutput::pause`]: nothing written or started, and a still head is no stall.
    paused: bool,
}

struct Shared {
    name: String,
    open_sink: OpenSink,
    clock: Arc<dyn MonotonicClock>,
    log: Arc<dyn VoiceLog>,
    on_active_changed: Box<dyn Fn(bool) + Send + Sync>,
    nano_time: Box<dyn Fn() -> i64 + Send + Sync>,
    inbox: Mutex<Inbox>,
    wake: Condvar,
    player: Mutex<Player>,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The builder of a [`StreamOutput`].
pub struct StreamOutputBuilder {
    name: String,
    open_sink: OpenSink,
    clock: Arc<dyn MonotonicClock>,
    log: Arc<dyn VoiceLog>,
    on_active_changed: Box<dyn Fn(bool) + Send + Sync>,
    nano_time: Box<dyn Fn() -> i64 + Send + Sync>,
}

impl StreamOutputBuilder {
    pub fn log(mut self, log: Arc<dyn VoiceLog>) -> Self {
        self.log = log;
        self
    }

    pub fn on_active_changed(mut self, f: impl Fn(bool) + Send + Sync + 'static) -> Self {
        self.on_active_changed = Box::new(f);
        self
    }

    /// The clock of [`PresentedFrame::nano_time`] ([`crate::time::monotonic_nanos`] by default).
    pub fn nano_time(mut self, f: impl Fn() -> i64 + Send + Sync + 'static) -> Self {
        self.nano_time = Box::new(f);
        self
    }

    /// Starts the playback thread, named after the output.
    pub fn start(self) -> std::io::Result<StreamOutput> {
        let mut output = self.build();
        output.threaded = true;
        let shared = output.shared.clone();
        std::thread::Builder::new()
            .name(shared.name.clone())
            .spawn(move || run_loop(&shared))?;
        Ok(output)
    }

    /// Without a thread: the tests call [`StreamOutput::step`].
    pub fn build(self) -> StreamOutput {
        StreamOutput {
            threaded: false,
            shared: Arc::new(Shared {
                name: self.name,
                open_sink: self.open_sink,
                clock: self.clock,
                log: self.log,
                on_active_changed: self.on_active_changed,
                nano_time: self.nano_time,
                inbox: Mutex::new(Inbox::default()),
                wake: Condvar::new(),
                player: Mutex::new(Player {
                    sink: None,
                    in_flight: VecDeque::new(),
                    write_index: 0,
                    write_offset: 0,
                    frames_queued: 0,
                    last_head: 0,
                    last_progress_at_ms: 0,
                    active: false,
                    sink_playing: false,
                    playing_since_nanos: 0,
                    idle_since_ms: None,
                    pending: VecDeque::new(),
                    paused: false,
                }),
            }),
        }
    }
}

/// See the module. Cheap to share: the playback thread holds the same state.
pub struct StreamOutput {
    shared: Arc<Shared>,
    /// Whether a playback thread runs the turns (else the tests do).
    threaded: bool,
}

impl StreamOutput {
    /// The head is checked this often while something plays: the end is known within this.
    pub const POLL_MS: i64 = 5;
    /// A head that does not move for this long with frames to play means the output is gone.
    pub const STALL_MS: i64 = 3_000;
    /// A drained stream waits this long for another clip before it pauses.
    pub const IDLE_RELEASE_MS: i64 = 1_000;
    /// A timestamp that puts the end further than this is wrong (a stale one): ignored past it.
    pub const MAX_LATENCY_MS: i64 = 1_000;

    /// The output `name` (`koe-out-tts`, `koe-out-tone`), opening its sinks with `open_sink`.
    pub fn builder(
        name: &str,
        open_sink: impl Fn(u32) -> Result<Box<dyn PcmSink>, String> + Send + Sync + 'static,
        clock: Arc<dyn MonotonicClock>,
    ) -> StreamOutputBuilder {
        StreamOutputBuilder {
            name: name.to_string(),
            open_sink: Box::new(open_sink),
            clock,
            log: Arc::new(NoLog),
            on_active_changed: Box::new(|_| {}),
            nano_time: Box::new(crate::time::monotonic_nanos),
        }
    }

    /// The output `name` on the system's default output device, through `cpal`, with its thread running.
    pub fn cpal(
        name: &str,
        clock: Arc<dyn MonotonicClock>,
        log: Arc<dyn VoiceLog>,
    ) -> std::io::Result<Self> {
        Self::builder(
            name,
            |rate| super::CpalSink::open(rate).map(|s| Box::new(s) as Box<dyn PcmSink>),
            clock,
        )
        .log(log)
        .start()
    }

    /// Stops the playback thread; what was queued ends as not completed and later clips are refused.
    pub fn close(&self) {
        {
            let mut inbox = lock(&self.shared.inbox);
            if inbox.closed {
                return;
            }
            inbox.closed = true;
            inbox.stop_requested = true;
            let queued: Vec<Entry> = inbox.clips.drain(..).collect();
            inbox.to_cancel.extend(queued);
        }
        self.shared.wake.notify_all();
        if !self.threaded {
            step(&self.shared);
        }
    }

    /// One turn of the playback thread: handles a stop, takes new clips, writes, and reports the starts and ends the
    /// head passed. Returns how long to wait before the next turn, or `None` to wait for a clip. For the tests, which
    /// drive it without the thread.
    pub fn step(&self) -> Option<i64> {
        step(&self.shared)
    }
}

impl Drop for StreamOutput {
    fn drop(&mut self) {
        self.close();
    }
}

impl AudioOutput for StreamOutput {
    fn play(&self, clip: PcmClip, kind: &str, listener: Box<dyn PlaybackListener>) {
        let entry = Entry {
            clip,
            kind: kind.to_string(),
            listener,
            start_frame: 0,
            end_frame: 0,
            started: false,
        };
        let rejected = {
            let mut inbox = lock(&self.shared.inbox);
            if inbox.closed {
                Some(entry)
            } else {
                inbox.clips.push_back(entry);
                None
            }
        };
        match rejected {
            None => self.shared.wake.notify_all(),
            Some(entry) => {
                // Never from inside `play` (its caller may hold a lock the listener takes): from a thread of its own.
                let end = PlaybackEnd {
                    completed: false,
                    ended_at_ms: self.shared.clock.now_ms(),
                    output_latency_ms: 0,
                };
                std::thread::spawn(move || entry.listener.on_ended(end));
            }
        }
    }

    fn stop(&self) {
        {
            let mut inbox = lock(&self.shared.inbox);
            let queued: Vec<Entry> = inbox.clips.drain(..).collect();
            inbox.to_cancel.extend(queued);
            inbox.stop_requested = true;
            inbox.paused = false;
        }
        self.shared.wake.notify_all();
    }

    fn pause(&self) {
        lock(&self.shared.inbox).paused = true;
        self.shared.wake.notify_all();
    }

    fn resume(&self) {
        lock(&self.shared.inbox).paused = false;
        self.shared.wake.notify_all();
    }
}

fn run_loop(shared: &Shared) {
    loop {
        let wait = step(shared);
        let inbox = lock(&shared.inbox);
        if inbox.closed && !inbox.stop_requested {
            return;
        }
        if inbox.clips.is_empty() && !inbox.stop_requested && !inbox.closed {
            match wait {
                None => drop(
                    shared
                        .wake
                        .wait(inbox)
                        .unwrap_or_else(PoisonError::into_inner),
                ),
                Some(ms) => drop(
                    shared
                        .wake
                        .wait_timeout(inbox, Duration::from_millis(ms.max(1) as u64))
                        .unwrap_or_else(PoisonError::into_inner),
                ),
            }
        }
    }
}

fn step(shared: &Shared) -> Option<i64> {
    let mut player = lock(&shared.player);
    let (cancelled, stopping, closing, arrived, paused) = {
        let mut inbox = lock(&shared.inbox);
        let cancelled: Vec<Entry> = std::mem::take(&mut inbox.to_cancel);
        let stopping = std::mem::take(&mut inbox.stop_requested);
        let arrived: Vec<Entry> = if inbox.closed {
            Vec::new()
        } else {
            inbox.clips.drain(..).collect()
        };
        (cancelled, stopping, inbox.closed, arrived, inbox.paused)
    };
    let p = &mut *player;
    if stopping {
        let mut dropped: Vec<Entry> = p.in_flight.drain(..).collect();
        dropped.extend(p.pending.drain(..));
        dropped.extend(cancelled);
        reset_stream(shared, p, true);
        end_all(shared, dropped, "stopped");
    }
    if closing {
        if let Some(mut sink) = p.sink.take() {
            sink.release();
        }
        set_active(shared, p, false);
        return None;
    }
    p.pending.extend(arrived);
    if paused != p.paused {
        set_paused(shared, p, paused);
    }
    if p.paused {
        // Held: nothing moves, and a still head is no stall.
        p.last_progress_at_ms = shared.clock.now_ms();
        return Some(StreamOutput::POLL_MS);
    }
    // The ends first, so a clip waiting for the stream to drain gets its sink in the same turn.
    progress(shared, p);
    admit(shared, p);
    write(shared, p);
    if !p.in_flight.is_empty() || !p.pending.is_empty() {
        p.idle_since_ms = None;
        return Some(StreamOutput::POLL_MS);
    }
    // Drained. The sink keeps running a while, so the next sentence follows without a restart and the last frames,
    // already in the route's pipeline, are not cut; then it pauses.
    let now = shared.clock.now_ms();
    let idle_since = *p.idle_since_ms.get_or_insert(now);
    if p.active && now - idle_since < StreamOutput::IDLE_RELEASE_MS {
        return Some(StreamOutput::IDLE_RELEASE_MS - (now - idle_since));
    }
    p.idle_since_ms = None;
    if p.frames_queued > 0 {
        reset_stream(shared, p, true);
    }
    set_active(shared, p, false);
    None
}

/// Holds or releases the sink where it is ([`AudioOutput::pause`]).
fn set_paused(shared: &Shared, p: &mut Player, paused: bool) {
    p.paused = paused;
    if p.sink_playing {
        if let Some(sink) = p.sink.as_mut() {
            if paused {
                sink.pause();
            } else {
                sink.resume();
            }
        }
    }
    shared.log.log(
        if paused {
            "playback_paused"
        } else {
            "playback_resumed"
        },
        facts![
            ("output", shared.name.clone()),
            ("clips", p.in_flight.len() + p.pending.len())
        ],
    );
}

/// Moves pending clips into the stream while they fit the current sink.
fn admit(shared: &Shared, p: &mut Player) {
    while let Some(next) = p.pending.front() {
        let fits = p
            .sink
            .as_ref()
            .is_some_and(|s| s.sample_rate() == next.clip.sample_rate() && !s.is_stale());
        if !fits {
            if !p.in_flight.is_empty() {
                return; // Let what plays drain first.
            }
            let rate = next.clip.sample_rate();
            let kind = next.kind.clone();
            if !open_for(shared, p, rate, &kind) {
                let next = p.pending.pop_front().expect("front");
                end(shared, next, false, 0, "sink_failed");
                continue;
            }
        }
        let mut next = p.pending.pop_front().expect("front");
        next.start_frame = p.frames_queued;
        next.end_frame = p.frames_queued + next.clip.samples().len() as u64;
        p.frames_queued = next.end_frame;
        if p.in_flight.is_empty() {
            p.last_progress_at_ms = shared.clock.now_ms();
        }
        p.in_flight.push_back(next);
        set_active(shared, p, true);
    }
}

/// A new sink for `rate`. False when the platform refused it.
fn open_for(shared: &Shared, p: &mut Player, rate: u32, kind: &str) -> bool {
    if let Some(mut sink) = p.sink.take() {
        sink.release();
    }
    reset_counters(shared, p);
    match (shared.open_sink)(rate) {
        Ok(sink) => {
            shared.log.log(
                "playback_sink",
                facts![
                    ("output", shared.name.clone()),
                    ("sample_rate", rate),
                    ("route", sink.describe_route()),
                ],
            );
            p.sink = Some(sink);
            p.last_progress_at_ms = shared.clock.now_ms();
            true
        }
        Err(error) => {
            shared.log.log(
                "playback_error",
                facts![
                    ("output", shared.name.clone()),
                    ("kind", kind),
                    ("error", error)
                ],
            );
            false
        }
    }
}

/// Writes what fits of the clips not fully written, in order.
fn write(shared: &Shared, p: &mut Player) {
    let Some(sink) = p.sink.as_mut() else {
        return;
    };
    while p.write_index < p.in_flight.len() {
        let samples = p.in_flight[p.write_index].clip.samples();
        if p.write_offset >= samples.len() {
            p.write_index += 1;
            p.write_offset = 0;
            continue;
        }
        let written = sink.write(&samples[p.write_offset..]);
        if written < 0 {
            fail(shared, p, &format!("write_error_{written}"));
            return;
        }
        if written == 0 {
            break; // Full: the next turn.
        }
        p.write_offset += written as usize;
        if !p.sink_playing {
            p.sink_playing = true;
            p.playing_since_nanos = (shared.nano_time)();
            sink.play();
        }
    }
}

/// Reports the starts and the ends the head passed; a head that stopped moving fails what plays.
fn progress(shared: &Shared, p: &mut Player) {
    if p.in_flight.is_empty() {
        return;
    }
    let Some(sink) = p.sink.as_ref() else {
        return;
    };
    let head = sink.head_position();
    let route = sink.describe_route();
    let now = shared.clock.now_ms();
    if head != p.last_head {
        p.last_head = head;
        p.last_progress_at_ms = now;
    }
    while let Some(entry) = p.in_flight.front_mut() {
        if !entry.started && (head > entry.start_frame || entry.end_frame == entry.start_frame) {
            entry.started = true;
            shared.log.log(
                "playback_start",
                facts![
                    ("output", shared.name.clone()),
                    ("kind", entry.kind.clone()),
                    ("audio_ms", entry.clip.duration_ms()),
                    ("route", route.clone()),
                ],
            );
            entry.listener.on_started();
        }
        if head < entry.end_frame {
            break;
        }
        let entry = p.in_flight.pop_front().expect("front");
        p.write_index = p.write_index.saturating_sub(1);
        let latency = latency_of(shared, p, entry.end_frame);
        end(shared, entry, true, latency, "completed");
    }
    if !p.in_flight.is_empty() && now - p.last_progress_at_ms > StreamOutput::STALL_MS {
        fail(shared, p, "stalled");
    }
}

/// How long after now the frame `end_frame` leaves the output, from the sink's timestamp; 0 when unknown.
fn latency_of(shared: &Shared, p: &Player, end_frame: u64) -> i64 {
    let Some(sink) = p.sink.as_ref() else {
        return 0;
    };
    let Some(stamp) = sink
        .timestamp()
        .filter(|s| s.nano_time >= p.playing_since_nanos)
    else {
        return 0;
    };
    let frames = end_frame as i64 - stamp.frame_position as i64;
    let presented_nanos = stamp.nano_time + frames * 1_000_000_000 / sink.sample_rate() as i64;
    ((presented_nanos - (shared.nano_time)()) / 1_000_000).clamp(0, StreamOutput::MAX_LATENCY_MS)
}

/// The sink failed: what plays and what waits end as not completed, and the next clip gets a new sink.
fn fail(shared: &Shared, p: &mut Player, reason: &str) {
    let mut dropped: Vec<Entry> = p.in_flight.drain(..).collect();
    dropped.extend(p.pending.drain(..));
    shared.log.log(
        "playback_error",
        facts![
            ("output", shared.name.clone()),
            ("error", reason),
            ("clips", dropped.len())
        ],
    );
    reset_stream(shared, p, true);
    if let Some(mut sink) = p.sink.take() {
        sink.release();
    }
    end_all(shared, dropped, reason);
}

fn reset_stream(shared: &Shared, p: &mut Player, paused: bool) {
    if paused && p.sink_playing {
        if let Some(sink) = p.sink.as_mut() {
            sink.pause_and_flush();
        }
    }
    p.in_flight.clear();
    reset_counters(shared, p);
}

fn reset_counters(shared: &Shared, p: &mut Player) {
    p.sink_playing = false;
    p.write_index = 0;
    p.write_offset = 0;
    p.frames_queued = 0;
    p.last_head = 0;
    p.last_progress_at_ms = shared.clock.now_ms();
}

fn end_all(shared: &Shared, entries: Vec<Entry>, reason: &str) {
    for entry in entries {
        end(shared, entry, false, 0, reason);
    }
}

fn end(shared: &Shared, entry: Entry, completed: bool, latency_ms: i64, reason: &str) {
    let end = PlaybackEnd {
        completed,
        ended_at_ms: shared.clock.now_ms(),
        output_latency_ms: latency_ms,
    };
    shared.log.log(
        "playback_end",
        facts![
            ("output", shared.name.clone()),
            ("kind", entry.kind.clone()),
            ("reason", reason),
            ("audio_ms", entry.clip.duration_ms()),
            ("output_latency_ms", latency_ms),
        ],
    );
    entry.listener.on_ended(end);
}

fn set_active(shared: &Shared, p: &mut Player, value: bool) {
    if p.active == value {
        return;
    }
    p.active = value;
    let _ = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
        (shared.on_active_changed)(value)
    }));
}
