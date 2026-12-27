//! `TtsQueueTest`.

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use crate::audio::{AudioOutput, PcmClip, PlaybackEnd, PlaybackListener};
use crate::locale::Locale;
use crate::speech::{Message, Outcome, SpeechSettings, TtsListener, TtsQueue};
use crate::testing::{FakeTtsEngine, ManualExecutor};
use crate::time::{Executor, ThreadExecutor};

const MESSAGES: u64 = 60;

/// A bound on the waits of the threaded tests, never reached when they pass.
const BOUND: Duration = Duration::from_secs(10);

fn es() -> Locale {
    Locale::for_language_tag("es-ES")
}

struct RecordingListener {
    events: Arc<Mutex<Vec<String>>>,
}

impl TtsListener for RecordingListener {
    fn on_started(&self, message: &Message) {
        self.events
            .lock()
            .unwrap()
            .push(format!("start:{}", message.id));
    }

    fn on_finished(&self, message: &Message, outcome: Outcome, idle: bool) {
        let idle = if idle { "idle" } else { "busy" };
        self.events
            .lock()
            .unwrap()
            .push(format!("end:{}:{outcome}:{idle}", message.id));
    }
}

struct Play {
    clip: PcmClip,
    kind: String,
    listener: Box<dyn PlaybackListener>,
}

#[derive(Default)]
struct FakeOutput {
    plays: Mutex<Vec<Arc<Play>>>,
    stops: AtomicUsize,
}

impl FakeOutput {
    fn texts(&self) -> Vec<String> {
        self.plays
            .lock()
            .unwrap()
            .iter()
            .map(|p| FakeTtsEngine::text_of(&p.clip))
            .collect()
    }

    fn play_at(&self, index: usize) -> Arc<Play> {
        self.plays.lock().unwrap()[index].clone()
    }

    fn start(&self, index: usize) {
        self.play_at(index).listener.on_started();
    }

    fn end(&self, index: usize) {
        self.end_with(index, true);
    }

    fn end_with(&self, index: usize, completed: bool) {
        self.play_at(index).listener.on_ended(PlaybackEnd {
            completed,
            ended_at_ms: 1_000 * index as i64,
            output_latency_ms: 40,
        });
    }

    fn len(&self) -> usize {
        self.plays.lock().unwrap().len()
    }
}

impl AudioOutput for FakeOutput {
    fn pause(&self) {}

    fn resume(&self) {}

    fn play(&self, clip: PcmClip, kind: &str, listener: Box<dyn PlaybackListener>) {
        self.plays.lock().unwrap().push(Arc::new(Play {
            clip,
            kind: kind.to_string(),
            listener,
        }));
    }

    fn stop(&self) {
        self.stops.fetch_add(1, Ordering::SeqCst);
    }
}

struct Rig {
    engine: Arc<FakeTtsEngine>,
    output: Arc<FakeOutput>,
    worker: Arc<ManualExecutor>,
    events: Arc<Mutex<Vec<String>>>,
    queue: TtsQueue,
}

impl Rig {
    fn new() -> Self {
        let engine = Arc::new(FakeTtsEngine::new());
        let output = Arc::new(FakeOutput::default());
        let worker = Arc::new(ManualExecutor::new());
        let events = Arc::new(Mutex::new(Vec::new()));
        let queue = TtsQueue::new(
            engine.clone(),
            output.clone(),
            worker.clone(),
            SpeechSettings::new(es()),
            Arc::new(RecordingListener {
                events: events.clone(),
            }),
        );
        Self {
            engine,
            output,
            worker,
            events,
            queue,
        }
    }

    fn events(&self) -> Vec<String> {
        self.events.lock().unwrap().clone()
    }
}

fn strings(items: &[&str]) -> Vec<String> {
    items.iter().map(|s| s.to_string()).collect()
}

#[test]
fn speaks_sentence_by_sentence_with_the_next_one_in_synthesis() {
    let r = Rig::new();
    r.queue.speak("Uno. Dos. Tres.");
    assert!(r.queue.is_busy());
    assert_eq!(1, r.worker.pending());
    // «Uno.»
    r.worker.run_next();
    assert_eq!(strings(&["Uno."]), r.output.texts());
    // While «Uno.» plays, «Dos.» is already being synthesized.
    assert_eq!(1, r.worker.pending());
    r.worker.run_next();
    assert_eq!(strings(&["Uno.", "Dos."]), r.output.texts());
    // Only one sentence waits in the output: «Tres.» waits for room.
    assert_eq!(0, r.worker.pending());

    r.output.start(0);
    assert_eq!(strings(&["start:1"]), r.events());
    r.output.end(0);
    assert_eq!(1, r.worker.pending());
    r.worker.run_next();
    assert_eq!(strings(&["Uno.", "Dos.", "Tres."]), r.output.texts());
    r.output.start(1);
    r.output.end(1);
    r.output.start(2);
    assert_eq!(strings(&["start:1"]), r.events());
    r.output.end(2);
    assert_eq!(strings(&["start:1", "end:1:Completed:idle"]), r.events());
    assert!(!r.queue.is_busy());
    let kinds: Vec<String> = r
        .output
        .plays
        .lock()
        .unwrap()
        .iter()
        .map(|p| p.kind.clone())
        .collect();
    assert!(kinds.iter().all(|k| k == TtsQueue::KIND));
}

#[test]
fn messages_are_spoken_in_order() {
    let r = Rig::new();
    r.queue.speak("Hola.");
    r.queue.speak("Adiós.");
    r.worker.drain();
    assert_eq!(strings(&["Hola."]), r.output.texts());
    r.output.start(0);
    r.output.end(0);
    assert_eq!(strings(&["start:1", "end:1:Completed:busy"]), r.events());
    r.worker.drain();
    assert_eq!(strings(&["Hola.", "Adiós."]), r.output.texts());
    r.output.start(1);
    r.output.end(1);
    assert_eq!(
        strings(&[
            "start:1",
            "end:1:Completed:busy",
            "start:2",
            "end:2:Completed:idle"
        ]),
        r.events()
    );
}

#[test]
fn stop_is_immediate_and_ends_every_message_once() {
    let r = Rig::new();
    r.queue.speak("Uno. Dos.");
    r.queue.speak("Otro.");
    r.worker.run_next();
    r.output.start(0);
    // «Dos.» is in synthesis when the user skips.
    r.queue.stop();
    assert_eq!(1, r.engine.cancels());
    assert_eq!(1, r.output.stops.load(Ordering::SeqCst));
    assert_eq!(
        strings(&["start:1", "end:1:Stopped:busy", "end:2:Stopped:idle"]),
        r.events()
    );
    assert!(!r.queue.is_busy());

    // What was in flight comes back late: nothing plays and nothing ends twice.
    r.worker.drain();
    r.output.end_with(0, false);
    assert_eq!(1, r.output.len());
    assert_eq!(3, r.events().len());

    // The queue works again.
    r.queue.speak("Nuevo.");
    r.worker.drain();
    r.output.start(1);
    r.output.end(1);
    let events = r.events();
    assert_eq!(
        strings(&["end:2:Stopped:idle", "start:3", "end:3:Completed:idle"]),
        events[events.len() - 3..]
    );
}

#[test]
fn a_repeated_end_of_a_clip_counts_once() {
    let r = Rig::new();
    r.queue.speak("Uno. Dos.");
    r.worker.drain();
    r.output.start(0);
    r.output.end(0);
    r.output.end(0);
    r.worker.drain();
    r.output.end(1);
    r.output.end(1);
    assert_eq!(strings(&["start:1", "end:1:Completed:idle"]), r.events());
}

#[test]
fn an_end_without_start_still_reports_the_start_first() {
    let r = Rig::new();
    r.queue.speak("Uno.");
    r.worker.drain();
    r.output.end(0);
    assert_eq!(strings(&["start:1", "end:1:Completed:idle"]), r.events());
}

#[test]
fn a_synthesis_failure_ends_the_message_after_what_already_sounds() {
    let r = Rig::new();
    r.engine.fail_on("Dos.");
    r.queue.speak("Uno. Dos. Tres.");
    r.queue.speak("Siguiente.");
    // «Uno.»
    r.worker.run_next();
    // «Dos.» fails.
    r.worker.run_next();
    assert_eq!(strings(&["Uno."]), r.output.texts());
    assert_eq!(0, r.worker.pending());
    assert!(r.events().iter().all(|e| !e.starts_with("end")));
    r.output.start(0);
    r.output.end(0);
    assert_eq!(
        strings(&["start:1", "end:1:Failed(error=boom: Dos.):busy"]),
        r.events()
    );
    assert_eq!(strings(&["Uno.", "Dos."]), r.engine.synthesized());
    r.worker.drain();
    assert_eq!(strings(&["Uno.", "Siguiente."]), r.output.texts());
}

#[test]
fn a_clip_stopped_by_the_output_interrupts_its_message() {
    let r = Rig::new();
    r.queue.speak("Uno. Dos. Tres.");
    r.worker.drain();
    r.output.start(0);
    r.output.end_with(0, false);
    r.worker.drain();
    r.output.end(1);
    assert_eq!(strings(&["start:1", "end:1:Interrupted:idle"]), r.events());
    assert_eq!(strings(&["Uno.", "Dos."]), r.output.texts());
}

#[test]
fn a_message_with_nothing_to_say_ends_in_its_turn() {
    let r = Rig::new();
    r.queue.speak("  ");
    assert_eq!(strings(&["end:1:Empty:idle"]), r.events());

    r.queue.speak("Hola.");
    r.queue.speak("…");
    r.worker.drain();
    assert_eq!(strings(&["end:1:Empty:idle"]), r.events());
    r.output.end(0);
    assert_eq!(
        strings(&[
            "end:1:Empty:idle",
            "start:2",
            "end:2:Completed:busy",
            "end:3:Empty:idle"
        ]),
        r.events()
    );
}

#[test]
fn settings_apply_from_the_next_sentence() {
    let r = Rig::new();
    r.queue.speak("Uno. Dos.");
    r.worker.run_next();
    r.queue
        .set_settings(SpeechSettings::with(es(), Some("es-x-eee".into()), 1.5));
    r.worker.run_next();
    let settings = r.engine.settings();
    assert_eq!(
        vec![1.0, 1.5],
        settings.iter().map(|s| s.speed()).collect::<Vec<_>>()
    );
    assert_eq!(
        vec![None, Some("es-x-eee")],
        settings.iter().map(|s| s.voice_id()).collect::<Vec<_>>()
    );
}

/// Plays each clip on a thread of its own; `stop` ends what is queued, as a real output does.
struct ThreadedOutput {
    thread: ThreadExecutor,
    epoch: Arc<AtomicUsize>,
}

impl AudioOutput for ThreadedOutput {
    fn pause(&self) {}

    fn resume(&self) {}

    fn play(&self, _clip: PcmClip, _kind: &str, listener: Box<dyn PlaybackListener>) {
        let mine = self.epoch.load(Ordering::SeqCst);
        let epoch = self.epoch.clone();
        self.thread.execute(Box::new(move || {
            let completed = mine == epoch.load(Ordering::SeqCst);
            if completed {
                listener.on_started();
                std::thread::yield_now();
            }
            listener.on_ended(PlaybackEnd {
                completed: completed && mine == epoch.load(Ordering::SeqCst),
                ended_at_ms: 0,
                output_latency_ms: 0,
            });
        }));
    }

    fn stop(&self) {
        self.epoch.fetch_add(1, Ordering::SeqCst);
    }
}

struct CountingListener {
    starts: Mutex<Vec<u64>>,
    ends: mpsc::Sender<u64>,
}

impl TtsListener for CountingListener {
    fn on_started(&self, message: &Message) {
        self.starts.lock().unwrap().push(message.id);
    }

    fn on_finished(&self, message: &Message, _outcome: Outcome, _idle: bool) {
        let _ = self.ends.send(message.id);
    }
}

#[test]
fn every_message_ends_exactly_once_with_real_threads() {
    let (ends_tx, ends_rx) = mpsc::channel();
    let listener = Arc::new(CountingListener {
        starts: Mutex::new(Vec::new()),
        ends: ends_tx,
    });
    let pool = Arc::new(ThreadExecutor::new("tts-synthesis").unwrap());
    let player = Arc::new(ThreadedOutput {
        thread: ThreadExecutor::new("tts-player").unwrap(),
        epoch: Arc::new(AtomicUsize::new(0)),
    });
    let threaded = TtsQueue::new(
        Arc::new(FakeTtsEngine::new()),
        player,
        pool,
        SpeechSettings::new(es()),
        listener.clone(),
    );
    for i in 0..MESSAGES {
        threaded.speak(&format!("Frase {i}. Otra frase {i}."));
        if i % 7 == 6 {
            threaded.stop();
        }
        if i % 5 == 0 {
            // Android sleeps 2 ms here to let the threads move; yielding does it without a real wait.
            std::thread::yield_now();
        }
    }
    let mut ends: Vec<u64> = (0..MESSAGES)
        .map(|n| {
            ends_rx
                .recv_timeout(BOUND)
                .unwrap_or_else(|_| panic!("ends: {n}"))
        })
        .collect();
    ends.sort_unstable();
    assert_eq!((1..=MESSAGES).collect::<Vec<_>>(), ends);
    let starts = listener.starts.lock().unwrap().clone();
    let mut distinct = starts.clone();
    distinct.sort_unstable();
    distinct.dedup();
    assert_eq!(distinct.len(), starts.len());
}

/// An output that takes a while to accept the first sentence: it signals when it got it and waits for the test.
struct SlowOutput {
    in_play: Mutex<Option<mpsc::Sender<()>>>,
    release: Mutex<mpsc::Receiver<()>>,
    calls: Arc<Mutex<Vec<String>>>,
}

impl AudioOutput for SlowOutput {
    fn pause(&self) {}

    fn resume(&self) {}

    fn play(&self, _clip: PcmClip, _kind: &str, _listener: Box<dyn PlaybackListener>) {
        if let Some(in_play) = self.in_play.lock().unwrap().take() {
            let _ = in_play.send(());
        }
        let _ = self.release.lock().unwrap().recv_timeout(BOUND);
        self.calls.lock().unwrap().push("play".into());
    }

    fn stop(&self) {
        self.calls.lock().unwrap().push("stop".into());
    }
}

#[test]
fn a_sentence_handed_to_the_output_as_the_user_skips_is_stopped_too() {
    // The output takes a while to accept the first sentence; the skip comes meanwhile.
    let (in_play_tx, in_play_rx) = mpsc::channel();
    let (release_tx, release_rx) = mpsc::channel();
    let calls = Arc::new(Mutex::new(Vec::new()));
    let slow = Arc::new(SlowOutput {
        in_play: Mutex::new(Some(in_play_tx)),
        release: Mutex::new(release_rx),
        calls: calls.clone(),
    });
    let events = Arc::new(Mutex::new(Vec::new()));
    let synthesis = Arc::new(ThreadExecutor::new("tts-synthesis").unwrap());
    let skipped = TtsQueue::new(
        Arc::new(FakeTtsEngine::new()),
        slow,
        synthesis,
        SpeechSettings::new(es()),
        Arc::new(RecordingListener { events }),
    );
    skipped.speak("Uno.");
    in_play_rx.recv_timeout(BOUND).unwrap();
    let (started_tx, started_rx) = mpsc::channel();
    let skip = {
        let skipped = skipped.clone();
        std::thread::spawn(move || {
            started_tx.send(()).unwrap();
            skipped.stop();
        })
    };
    // Android waits 200 ms for the skip to block on the queue's lock; the order holds without that wait, since the
    // play holds the lock until it returns.
    started_rx.recv_timeout(BOUND).unwrap();
    std::thread::yield_now();
    release_tx.send(()).unwrap();
    skip.join().unwrap();
    // The skip stops what the output got, however late it got it.
    assert_eq!(strings(&["play", "stop"]), *calls.lock().unwrap());
}
