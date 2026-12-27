//! The test doubles the crate's tests share (`core:voice` `testFixtures`: `TestDoubles.kt` and `FakeClock`). Built
//! for the crate's own tests and, with the feature `testing`, for other crates'.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicI64, AtomicUsize, Ordering};
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use crate::audio::PcmClip;
use crate::locale::Locale;
use crate::recognition::{
    RecognitionCallback, RecognitionRequest, RecognitionResult, RecognitionSession,
    RecognizerAvailability, RecognizerChoice, RecognizerUnavailable, SpeechToText,
};
use crate::speech::{SpeechSettings, TextToSpeechEngine, TtsError, TtsVoice};
use crate::time::{Executor, MonotonicClock};

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// A clock the test moves by hand (`FakeClock`).
#[derive(Debug, Default)]
pub struct FakeClock {
    now_ms: AtomicI64,
}

impl FakeClock {
    pub fn new(now_ms: i64) -> Self {
        Self {
            now_ms: AtomicI64::new(now_ms),
        }
    }

    pub fn set(&self, now_ms: i64) {
        self.now_ms.store(now_ms, Ordering::SeqCst);
    }

    pub fn advance(&self, ms: i64) {
        self.now_ms.fetch_add(ms, Ordering::SeqCst);
    }
}

impl MonotonicClock for FakeClock {
    fn now_ms(&self) -> i64 {
        self.now_ms.load(Ordering::SeqCst)
    }
}

type Task = Box<dyn FnOnce() + Send>;

/// An [`Executor`] that queues; the test runs the queue on its own thread. Thread-safe for posting
/// (`ManualExecutor`).
#[derive(Default)]
pub struct ManualExecutor {
    tasks: Mutex<VecDeque<Task>>,
    posted: Condvar,
}

impl ManualExecutor {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn pending(&self) -> usize {
        lock(&self.tasks).len()
    }

    fn next(&self) -> Option<Task> {
        lock(&self.tasks).pop_front()
    }

    /// Runs the oldest task; panics when nothing is queued.
    pub fn run_next(&self) {
        let task = self.next().expect("nothing queued");
        task();
    }

    /// Runs the queue, and what it queues meanwhile, until nothing is left.
    pub fn drain(&self) {
        while let Some(task) = self.next() {
            task();
        }
    }

    /// Waits up to `ms` for something to be posted, and runs it.
    pub fn await_work(&self, ms: u64) {
        let task = {
            let tasks = lock(&self.tasks);
            let (mut tasks, _) = self
                .posted
                .wait_timeout_while(tasks, Duration::from_millis(ms), |t| t.is_empty())
                .unwrap_or_else(PoisonError::into_inner);
            tasks.pop_front()
        };
        if let Some(task) = task {
            task();
        }
    }
}

impl Executor for ManualExecutor {
    fn execute(&self, task: Box<dyn FnOnce() + Send>) {
        lock(&self.tasks).push_back(task);
        self.posted.notify_all();
    }
}

/// How a [`FakeTtsEngine`] renders a sentence.
pub type Render = Box<dyn Fn(&str) -> PcmClip + Send + Sync>;

/// Records what it is asked to synthesize. By default a sentence is one sample per character (its code), so a clip
/// tells which sentence it was ([`FakeTtsEngine::text_of`]); [`FakeTtsEngine::with_render`] changes that.
pub struct FakeTtsEngine {
    render: Render,
    synthesized: Mutex<Vec<String>>,
    settings: Mutex<Vec<SpeechSettings>>,
    /// The settings of each [`TextToSpeechEngine::prepare`].
    prepared: Mutex<Vec<SpeechSettings>>,
    /// The sentence whose synthesis fails, with «boom: <sentence>».
    fail_on: Mutex<Option<String>>,
    /// Why [`TextToSpeechEngine::prepare`] fails, when it does.
    prepare_fails: Mutex<Option<String>>,
    cancels: AtomicUsize,
}

impl Default for FakeTtsEngine {
    fn default() -> Self {
        Self::with_render(Box::new(|text| {
            PcmClip::new(text.chars().map(|c| c as u32 as i16).collect(), 16_000)
        }))
    }
}

impl FakeTtsEngine {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn with_render(render: Render) -> Self {
        Self {
            render,
            synthesized: Mutex::new(Vec::new()),
            settings: Mutex::new(Vec::new()),
            prepared: Mutex::new(Vec::new()),
            fail_on: Mutex::new(None),
            prepare_fails: Mutex::new(None),
            cancels: AtomicUsize::new(0),
        }
    }

    /// The sentence a clip of the default render was.
    pub fn text_of(clip: &PcmClip) -> String {
        clip.samples()
            .iter()
            .map(|&s| char::from_u32(s as u16 as u32).unwrap_or('\u{fffd}'))
            .collect()
    }

    pub fn synthesized(&self) -> Vec<String> {
        lock(&self.synthesized).clone()
    }

    pub fn settings(&self) -> Vec<SpeechSettings> {
        lock(&self.settings).clone()
    }

    pub fn fail_on(&self, sentence: &str) {
        *lock(&self.fail_on) = Some(sentence.to_string());
    }

    pub fn prepared(&self) -> Vec<SpeechSettings> {
        lock(&self.prepared).clone()
    }

    /// Makes every [`TextToSpeechEngine::prepare`] fail with `error`.
    pub fn fail_prepare(&self, error: &str) {
        *lock(&self.prepare_fails) = Some(error.to_string());
    }

    pub fn cancels(&self) -> usize {
        self.cancels.load(Ordering::SeqCst)
    }
}

impl TextToSpeechEngine for FakeTtsEngine {
    fn voices(&self) -> Vec<TtsVoice> {
        Vec::new()
    }

    fn synthesize(&self, text: &str, settings: &SpeechSettings) -> Result<PcmClip, TtsError> {
        lock(&self.synthesized).push(text.to_string());
        lock(&self.settings).push(settings.clone());
        if lock(&self.fail_on).as_deref() == Some(text) {
            return Err(TtsError(format!("boom: {text}")));
        }
        Ok((self.render)(text))
    }

    fn prepare(&self, settings: &SpeechSettings) -> Result<(), TtsError> {
        lock(&self.prepared).push(settings.clone());
        match lock(&self.prepare_fails).clone() {
            Some(error) => Err(TtsError(error)),
            None => Ok(()),
        }
    }

    fn cancel(&self) {
        self.cancels.fetch_add(1, Ordering::SeqCst);
    }
}

/// A gate a test opens: [`FakeRecognizer::prepare`] waits for it (a model that takes long to load).
#[derive(Default)]
pub struct Gate {
    open: Mutex<bool>,
    opened: Condvar,
}

impl Gate {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn open(&self) {
        *lock(&self.open) = true;
        self.opened.notify_all();
    }

    /// Waits until it is open.
    pub fn wait(&self) {
        let open = lock(&self.open);
        let _open = self
            .opened
            .wait_while(open, |open| !*open)
            .unwrap_or_else(PoisonError::into_inner);
    }
}

/// What one session of a [`FakeRecognizer`] got.
pub struct FakeSession {
    pub request: RecognitionRequest,
    callback: Arc<dyn RecognitionCallback>,
    chunks: Mutex<Vec<Vec<i16>>>,
    finished: Mutex<bool>,
    cancelled: Mutex<bool>,
}

impl FakeSession {
    pub fn samples(&self) -> usize {
        lock(&self.chunks).iter().map(Vec::len).sum()
    }

    pub fn written(&self) -> Vec<i16> {
        lock(&self.chunks).concat()
    }

    pub fn finished(&self) -> bool {
        *lock(&self.finished)
    }

    pub fn cancelled(&self) -> bool {
        *lock(&self.cancelled)
    }

    /// The recognizer answers (from the test's thread, as from the recognizer's).
    pub fn answer(&self, text: &str) {
        self.callback
            .on_result(RecognitionResult::of(Some(text), Default::default()));
    }
}

struct FakeSessionHandle {
    session: Arc<FakeSession>,
    answer_on_finish: Arc<Mutex<Option<String>>>,
}

impl RecognitionSession for FakeSessionHandle {
    fn write(&mut self, samples: &[i16]) {
        lock(&self.session.chunks).push(samples.to_vec());
    }

    fn finish(&mut self) {
        *lock(&self.session.finished) = true;
        let answer = lock(&self.answer_on_finish).clone();
        if let Some(text) = answer {
            self.session.answer(&text);
        }
    }

    fn cancel(&mut self) {
        *lock(&self.session.cancelled) = true;
    }
}

/// How a [`FakeRecognizer`] answers the availability question.
pub type Answer = Box<dyn Fn() -> Result<RecognizerAvailability, String> + Send + Sync>;

/// A recognizer with the availability `answer` gives; it records questions, sessions and their audio
/// (`FakeRecognizer`).
pub struct FakeRecognizer {
    kind: RecognizerChoice,
    answer: Answer,
    asked: Mutex<Vec<Locale>>,
    prepared: Mutex<Vec<Locale>>,
    releases: AtomicUsize,
    sessions: Mutex<Vec<Arc<FakeSession>>>,
    /// When set, `prepare` waits for it: a model that takes long to load.
    pub prepare_gate: Mutex<Option<Arc<Gate>>>,
    /// When set, every session answers it as soon as it is finished, on the thread that finished it.
    pub answer_on_finish: Arc<Mutex<Option<String>>>,
}

impl FakeRecognizer {
    pub fn new(kind: RecognizerChoice, answer: Answer) -> Self {
        Self {
            kind,
            answer,
            asked: Mutex::new(Vec::new()),
            prepared: Mutex::new(Vec::new()),
            releases: AtomicUsize::new(0),
            sessions: Mutex::new(Vec::new()),
            prepare_gate: Mutex::new(None),
            answer_on_finish: Arc::new(Mutex::new(None)),
        }
    }

    /// One that always answers `availability`.
    pub fn answering(kind: RecognizerChoice, availability: RecognizerAvailability) -> Self {
        Self::new(kind, Box::new(move || Ok(availability.clone())))
    }

    pub fn asked(&self) -> Vec<Locale> {
        lock(&self.asked).clone()
    }

    pub fn prepared(&self) -> Vec<Locale> {
        lock(&self.prepared).clone()
    }

    pub fn releases(&self) -> usize {
        self.releases.load(Ordering::SeqCst)
    }

    pub fn sessions(&self) -> Vec<Arc<FakeSession>> {
        lock(&self.sessions).clone()
    }
}

impl SpeechToText for FakeRecognizer {
    fn kind(&self) -> RecognizerChoice {
        self.kind
    }

    fn availability(&self, locale: &Locale) -> Result<RecognizerAvailability, String> {
        lock(&self.asked).push(locale.clone());
        (self.answer)()
    }

    fn prepare(&self, locale: &Locale) -> Result<(), RecognizerUnavailable> {
        let gate = lock(&self.prepare_gate).clone();
        if let Some(gate) = gate {
            gate.wait();
        }
        lock(&self.prepared).push(locale.clone());
        Ok(())
    }

    fn open(
        &self,
        request: RecognitionRequest,
        callback: Arc<dyn RecognitionCallback>,
    ) -> Result<Box<dyn RecognitionSession>, RecognizerUnavailable> {
        let session = Arc::new(FakeSession {
            request,
            callback,
            chunks: Mutex::new(Vec::new()),
            finished: Mutex::new(false),
            cancelled: Mutex::new(false),
        });
        lock(&self.sessions).push(session.clone());
        Ok(Box::new(FakeSessionHandle {
            session,
            answer_on_finish: self.answer_on_finish.clone(),
        }))
    }

    fn release(&self) {
        self.releases.fetch_add(1, Ordering::SeqCst);
    }
}

/// Hears speech in frames whose first sample is loud (`FakeDetector` of `AudioFakes.kt`). Its counters are shared,
/// so the test still reads them once the detector is boxed into a pipeline or an engine; dropping it is Kotlin's
/// `close`.
#[derive(Clone, Default)]
pub struct FakeDetector {
    pub resets: Arc<AtomicUsize>,
    pub closed: Arc<std::sync::atomic::AtomicBool>,
}

impl FakeDetector {
    pub fn resets(&self) -> usize {
        self.resets.load(Ordering::SeqCst)
    }

    pub fn closed(&self) -> bool {
        self.closed.load(Ordering::SeqCst)
    }
}

/// The boxed detector of a [`FakeDetector`]: it shares its counters, and marks it closed when dropped.
pub struct FakeDetectorHandle(pub FakeDetector);

impl crate::audio::SpeechDetector for FakeDetectorHandle {
    fn is_speech(&mut self, frame: &[i16]) -> bool {
        frame[0] > 100
    }

    fn reset(&mut self) {
        self.0.resets.fetch_add(1, Ordering::SeqCst);
    }
}

impl Drop for FakeDetectorHandle {
    fn drop(&mut self) {
        self.0.closed.store(true, Ordering::SeqCst);
    }
}

/// Frames the [`FakeDetector`] hears as speech, as quiet (audible noise) and as dead silence (`FakeVoiceAudio`).
pub fn speech_frame() -> Vec<i16> {
    vec![1_000; crate::audio::pcm::FRAME_SAMPLES]
}

pub fn quiet_frame() -> Vec<i16> {
    vec![3; crate::audio::pcm::FRAME_SAMPLES]
}

pub fn zeros_frame() -> Vec<i16> {
    vec![0; crate::audio::pcm::FRAME_SAMPLES]
}
