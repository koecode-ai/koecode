//! `core:voice` `speech/TtsQueue`.

use std::collections::VecDeque;
use std::fmt;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use super::engine::{SpeechSettings, TextToSpeechEngine, TtsError};
use super::splitter::SentenceSplitter;
use crate::audio::{AudioOutput, PlaybackEnd, PlaybackListener};
use crate::time::Executor;

/// One message to speak.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct Message {
    pub id: u64,
    pub text: String,
}

/// How a message ended.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub enum Outcome {
    /// All its sentences played to the end.
    Completed,
    /// Nothing to say (empty or only symbols): skipped without sound (iPhone: `onSpeakSkipped`).
    Empty,
    /// [`TtsQueue::stop`] dropped it.
    Stopped,
    /// The output stopped one of its sentences without [`TtsQueue::stop`] (the route went away).
    Interrupted,
    /// The engine could not synthesize a sentence.
    Failed { error: String },
}

impl fmt::Display for Outcome {
    /// As Kotlin prints it: `Completed`, `Failed(error=…)`.
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Outcome::Completed => f.write_str("Completed"),
            Outcome::Empty => f.write_str("Empty"),
            Outcome::Stopped => f.write_str("Stopped"),
            Outcome::Interrupted => f.write_str("Interrupted"),
            Outcome::Failed { error } => write!(f, "Failed(error={error})"),
        }
    }
}

/// What the queue tells about its messages.
pub trait TtsListener: Send + Sync {
    /// `message`'s first sentence starts to sound.
    fn on_started(&self, _message: &Message) {}

    /// `message` ended; `idle` when nothing else is queued or playing.
    fn on_finished(&self, message: &Message, outcome: Outcome, idle: bool);
}

struct Active {
    message: Message,
    sentences: Vec<String>,
    next_to_synthesize: usize,
    synthesizing: bool,
    in_output: usize,
    started: bool,
    failure: Option<Outcome>,
}

#[derive(Default)]
struct QueueState {
    waiting: VecDeque<(Message, Vec<String>)>,
    current: Option<Active>,
    next_id: u64,
}

impl QueueState {
    /// The message being spoken, when it is `id`.
    fn current(&mut self, id: u64) -> Option<&mut Active> {
        self.current.as_mut().filter(|a| a.message.id == id)
    }
}

/// What to do once the lock is released: the listener and the executor are never called under it.
type Actions = Vec<Box<dyn FnOnce()>>;

fn run(actions: Actions) {
    for action in actions {
        action();
    }
}

struct Inner {
    engine: Arc<dyn TextToSpeechEngine>,
    output: Arc<dyn AudioOutput>,
    synthesis: Arc<dyn Executor>,
    listener: Arc<dyn TtsListener>,
    splitter: SentenceSplitter,
    settings: Mutex<SpeechSettings>,
    state: Mutex<QueueState>,
}

/// The FIFO of messages to speak (iPhone: `SharedTTSService.speechQueue`), spoken sentence by sentence: the first
/// sentence plays while the next one is synthesized, and each one goes to the output as soon as it is ready, so they
/// sound back to back. At most [`TtsQueue::LOOKAHEAD`] sentences wait in the output, so a «skip» throws little work
/// away.
///
/// Every message gets exactly one [`TtsListener::on_finished`]: when its last sentence really ended on the output,
/// when synthesis or playback failed, or when [`TtsQueue::stop`] dropped it. [`TtsListener::on_started`] comes once,
/// when its first sentence starts to sound. Late callbacks of what `stop` dropped are ignored.
///
/// Thread-safe. Synthesis runs on the `synthesis` executor (one sentence at a time); the listener is called from the
/// caller's, the worker's or the output's thread, never under the queue's lock. The output's `play` is called under
/// the lock, so it must only queue the clip ([`AudioOutput::play`]).
#[derive(Clone)]
pub struct TtsQueue {
    inner: Arc<Inner>,
}

impl TtsQueue {
    /// Sentences synthesized ahead of the one that sounds.
    pub const LOOKAHEAD: usize = 1;

    /// The [`AudioOutput`] kind of the TTS.
    pub const KIND: &'static str = "tts";

    pub fn new(
        engine: Arc<dyn TextToSpeechEngine>,
        output: Arc<dyn AudioOutput>,
        synthesis: Arc<dyn Executor>,
        settings: SpeechSettings,
        listener: Arc<dyn TtsListener>,
    ) -> Self {
        Self::with_splitter(
            engine,
            output,
            synthesis,
            settings,
            listener,
            SentenceSplitter::default(),
        )
    }

    pub fn with_splitter(
        engine: Arc<dyn TextToSpeechEngine>,
        output: Arc<dyn AudioOutput>,
        synthesis: Arc<dyn Executor>,
        settings: SpeechSettings,
        listener: Arc<dyn TtsListener>,
        splitter: SentenceSplitter,
    ) -> Self {
        Self {
            inner: Arc::new(Inner {
                engine,
                output,
                synthesis,
                listener,
                splitter,
                settings: Mutex::new(settings),
                state: Mutex::new(QueueState {
                    next_id: 1,
                    ..QueueState::default()
                }),
            }),
        }
    }

    /// The settings, read for each sentence.
    pub fn settings(&self) -> SpeechSettings {
        self.inner.settings()
    }

    /// Applies from the next sentence.
    pub fn set_settings(&self, settings: SpeechSettings) {
        *self
            .inner
            .settings
            .lock()
            .unwrap_or_else(PoisonError::into_inner) = settings;
    }

    /// Whether a message is being spoken or waits to be (iPhone: `hasPendingTTS`).
    pub fn is_busy(&self) -> bool {
        let state = self.inner.state();
        state.current.is_some() || !state.waiting.is_empty()
    }

    /// Whether `message` is the one being spoken: false once [`TtsQueue::stop`] dropped it or it ended. A listener
    /// that hands [`TtsListener::on_started`] to another thread checks it there, since a `stop` may come in between.
    pub fn is_speaking(&self, message: &Message) -> bool {
        self.inner.state().current(message.id).is_some()
    }

    /// Queues `text` after the messages already queued. One with nothing to say still waits its turn and then ends
    /// as [`Outcome::Empty`], so the ends keep the order of the messages.
    pub fn speak(&self, text: &str) -> Message {
        let sentences = self.inner.splitter.split(text);
        let mut actions: Actions = Vec::new();
        let message = {
            let mut state = self.inner.state();
            let message = Message {
                id: state.next_id,
                text: text.to_string(),
            };
            state.next_id += 1;
            state.waiting.push_back((message.clone(), sentences));
            if state.current.is_none() {
                self.inner.start_next(&mut state, &mut actions);
            }
            message
        };
        run(actions);
        message
    }

    /// Holds what sounds where it is (the user may have talked over it); the synthesis goes on meanwhile.
    pub fn pause(&self) {
        self.inner.output.pause();
    }

    /// Goes on from where [`TtsQueue::pause`] held it.
    pub fn resume(&self) {
        self.inner.output.resume();
    }

    /// Stops at once («skip»): the sentence that sounds, the synthesis and every queued message.
    pub fn stop(&self) {
        let dropped: Vec<Message> = {
            let mut state = self.inner.state();
            let mut dropped: Vec<Message> = state
                .current
                .take()
                .map(|a| a.message)
                .into_iter()
                .collect();
            dropped.extend(state.waiting.drain(..).map(|(m, _)| m));
            dropped
        };
        self.inner.engine.cancel();
        self.inner.output.stop();
        let last = dropped.len().saturating_sub(1);
        for (index, message) in dropped.iter().enumerate() {
            self.inner
                .listener
                .on_finished(message, Outcome::Stopped, index == last);
        }
    }
}

impl Inner {
    fn state(&self) -> MutexGuard<'_, QueueState> {
        self.state.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn settings(&self) -> SpeechSettings {
        self.settings
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .clone()
    }

    /// Under the lock: takes the next message and starts its synthesis.
    fn start_next(self: &Arc<Self>, state: &mut QueueState, actions: &mut Actions) {
        let Some((message, sentences)) = state.waiting.pop_front() else {
            return;
        };
        state.current = Some(Active {
            message,
            sentences,
            next_to_synthesize: 0,
            synthesizing: false,
            in_output: 0,
            started: false,
            failure: None,
        });
        self.pump(state, actions);
    }

    /// Under the lock: synthesizes the next sentence when there is room for it, or ends the message.
    fn pump(self: &Arc<Self>, state: &mut QueueState, actions: &mut Actions) {
        let Some(active) = state.current.as_mut() else {
            return;
        };
        if active.synthesizing {
            return;
        }
        let more = active.failure.is_none() && active.next_to_synthesize < active.sentences.len();
        if more && active.in_output < TtsQueue::LOOKAHEAD + 1 {
            active.synthesizing = true;
            let sentence = active.sentences[active.next_to_synthesize].clone();
            let id = active.message.id;
            let inner = self.clone();
            actions.push(Box::new(move || {
                let worker = inner.clone();
                inner
                    .synthesis
                    .execute(Box::new(move || worker.synthesize(id, sentence)));
            }));
        } else if !more && active.in_output == 0 {
            let Some(active) = state.current.take() else {
                return;
            };
            let outcome = active.failure.unwrap_or(if active.sentences.is_empty() {
                Outcome::Empty
            } else {
                Outcome::Completed
            });
            let idle = state.waiting.is_empty();
            let listener = self.listener.clone();
            let message = active.message;
            // Its end before anything of the next message.
            actions.push(Box::new(move || {
                listener.on_finished(&message, outcome, idle)
            }));
            self.start_next(state, actions);
        }
    }

    /// On the synthesis worker.
    fn synthesize(self: &Arc<Self>, id: u64, sentence: String) {
        // Stopped while it waited for the worker.
        if self.state().current(id).is_none() {
            return;
        }
        let settings = self.settings();
        let result = catch_unwind(AssertUnwindSafe(|| {
            self.engine.synthesize(&sentence, &settings)
        }))
        .unwrap_or_else(|_| Err(TtsError("the engine panicked".into())));
        let mut actions: Actions = Vec::new();
        {
            let mut state = self.state();
            // Stopped meanwhile.
            let Some(active) = state.current(id) else {
                return;
            };
            active.synthesizing = false;
            let clip = match result {
                Ok(clip) => Some(clip),
                Err(error) => {
                    if active.failure.is_none() {
                        active.failure = Some(Outcome::Failed { error: error.0 });
                    }
                    None
                }
            };
            let plays = clip.is_some() && active.failure.is_none();
            if plays {
                active.next_to_synthesize += 1;
                active.in_output += 1;
            }
            self.pump(&mut state, &mut actions);
            // Under the lock (the output only queues it): a stop() either came first and nothing plays, or comes
            // after and its output.stop() stops this sentence too.
            if let (true, Some(clip)) = (plays, clip) {
                self.output.play(
                    clip,
                    TtsQueue::KIND,
                    Box::new(SentencePlayback {
                        inner: self.clone(),
                        id,
                        ended: AtomicBool::new(false),
                    }),
                );
            }
        }
        run(actions);
    }

    /// Under the lock.
    fn mark_started(&self, state: &mut QueueState, id: u64, actions: &mut Actions) {
        let Some(active) = state.current(id) else {
            return;
        };
        if active.started {
            return;
        }
        active.started = true;
        let listener = self.listener.clone();
        let message = active.message.clone();
        actions.push(Box::new(move || listener.on_started(&message)));
    }
}

struct SentencePlayback {
    inner: Arc<Inner>,
    id: u64,
    ended: AtomicBool,
}

impl PlaybackListener for SentencePlayback {
    fn on_started(&self) {
        let mut actions: Actions = Vec::new();
        {
            let mut state = self.inner.state();
            self.inner.mark_started(&mut state, self.id, &mut actions);
        }
        run(actions);
    }

    fn on_ended(&self, end: PlaybackEnd) {
        let mut actions: Actions = Vec::new();
        {
            let mut state = self.inner.state();
            if self.ended.load(Ordering::SeqCst) || state.current(self.id).is_none() {
                return;
            }
            self.ended.store(true, Ordering::SeqCst);
            if end.completed {
                self.inner.mark_started(&mut state, self.id, &mut actions);
            }
            if let Some(active) = state.current(self.id) {
                active.in_output -= 1;
                if !end.completed && active.failure.is_none() {
                    active.failure = Some(Outcome::Interrupted);
                }
            }
            self.inner.pump(&mut state, &mut actions);
        }
        run(actions);
    }
}
