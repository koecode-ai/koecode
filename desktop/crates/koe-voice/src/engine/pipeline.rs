//! `core:voice` `adapter/UtterancePipeline`: the capture thread's work for one capture run. It lives in Rust, not
//! next to the adapter in TypeScript, because it goes frame by frame: the adapter only hears its events.

use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use crate::audio::{
    AudioFrameSource, Facts, GateTransition, PlaybackGate, SegmenterEvent, SourceError,
    SpeechDetector, SpeechState, Utterance, UtteranceSegmenter, VadConfig,
};
use crate::recognition::{
    RecognitionCallback, RecognitionRequest, RecognitionResult, RecognitionSession, SpeechToText,
};
use crate::time::MonotonicClock;

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// Where an utterance is transcribed while it is spoken.
#[derive(Clone)]
pub struct RecognitionTarget {
    pub recognizer: Arc<dyn SpeechToText>,
    pub request: RecognitionRequest,
}

/// What a pipeline tells (Kotlin's `UtterancePipeline.Listener`). Called on the capture thread, and on the
/// recognizer's threads for [`PipelineListener::on_partial`] and [`PipelineListener::on_result`].
pub trait PipelineListener: Send + Sync {
    /// Speech started: utterance `id` is open (and streaming, when there was a recognizer).
    fn on_speech_started(&self, _id: u64) {}

    /// The user talked over our own audio for [`UtterancePipeline::BARGE_IN_SPEECH_MS`] (barge-in): utterance `id`
    /// is open since its real start, as after [`PipelineListener::on_speech_started`], which it replaces.
    fn on_barged_in(&self, _id: u64) {}

    /// The VAD confirmed the end of `id`; `streamed` when a recognizer has it and will give its result.
    fn on_utterance(&self, id: u64, utterance: &Utterance, streamed: bool);

    /// `id` was dropped (too short, VAD paused, our own audio, capture stopped): no result will come.
    fn on_discarded(&self, _id: u64, _reason: &str) {}

    /// The recognizer's text so far for `id`.
    fn on_partial(&self, _id: u64, _text: &str) {}

    /// The recognizer's final result for `id`, once.
    fn on_result(&self, _id: u64, _result: RecognitionResult) {}

    /// The gate paused or resumed listening.
    fn on_gate(&self, _transition: &GateTransition) {}
}

/// Whether to listen and whether to discard the previous utterance, sampled together per frame.
pub type Listening = Box<dyn Fn() -> (bool, bool) + Send + Sync>;
/// The tuning of the segmenter now, read once per frame.
pub type ConfigOf = Box<dyn Fn() -> VadConfig + Send + Sync>;
/// Where an utterance that starts now is streamed, if anywhere.
pub type RecognitionOf = Box<dyn Fn() -> Option<RecognitionTarget> + Send + Sync>;
/// Whether the user may talk over our own audio now (it plays, ungated, and the echo canceller is ready), read once
/// per frame.
pub type BargeInOf = Box<dyn Fn() -> bool + Send + Sync>;

/// How a frame is heard.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Hearing {
    /// Dropped (the VoiceFSM paused the VAD, or our own audio sounds).
    Deaf,
    /// Heard, and every utterance told.
    Listening,
    /// Our own audio plays and the VAD is paused, but the user may talk over it: heard, and an utterance told only
    /// once it is the user's ([`UtterancePipeline::BARGE_IN_SPEECH_MS`] of speech).
    Watching,
}

/// The detector a pipeline runs over: shared with the engine, which keeps it loaded across capture runs.
pub type SharedDetector = Arc<Mutex<Box<dyn SpeechDetector>>>;

struct Core {
    listener: Arc<dyn PipelineListener>,
    recognition: RecognitionOf,
    ids: Arc<AtomicU64>,
    current: u64,
    session: Option<Box<dyn RecognitionSession>>,
    /// Watching for a barge-in: a speech start opens the utterance but is not told yet.
    holding: bool,
    /// The utterance opened while holding, not told yet.
    held: Option<u64>,
}

impl Core {
    fn on_event(&mut self, event: SegmenterEvent) {
        match event {
            SegmenterEvent::SpeechStart { .. } => {
                self.current = self.ids.fetch_add(1, Ordering::SeqCst) + 1;
                self.session = self.open_session(self.current);
                if self.holding {
                    self.held = Some(self.current);
                } else {
                    self.listener.on_speech_started(self.current);
                }
            }
            SegmenterEvent::Confirmed(utterance) => {
                self.held = None;
                let streamed = match self.session.take() {
                    Some(mut session) => catch(|| session.finish()),
                    None => false,
                };
                self.listener
                    .on_utterance(self.current, &utterance, streamed);
            }
            SegmenterEvent::Discarded { reason, .. } => {
                let told = self.held.take().is_none();
                if let Some(mut session) = self.session.take() {
                    catch(|| session.cancel());
                }
                // One held and never told stays untold.
                if told {
                    self.listener.on_discarded(self.current, &reason);
                }
            }
            SegmenterEvent::SpeechEnd { .. } | SegmenterEvent::SpeechResumed { .. } => {}
        }
    }

    fn on_audio(&mut self, samples: &[i16]) {
        let Some(session) = self.session.as_mut() else {
            return;
        };
        if !catch(|| session.write(samples)) {
            // The utterance is transcribed whole when it ends instead.
            if let Some(mut session) = self.session.take() {
                catch(|| session.cancel());
            }
        }
    }

    fn open_session(&self, id: u64) -> Option<Box<dyn RecognitionSession>> {
        let target = (self.recognition)()?;
        let callback = Arc::new(SessionCallback {
            id,
            listener: self.listener.clone(),
        });
        target.recognizer.open(target.request, callback).ok()
    }
}

/// Runs `f`, telling whether it returned (a panic of a recognizer is Kotlin's exception: caught, never fatal).
fn catch(f: impl FnOnce()) -> bool {
    std::panic::catch_unwind(std::panic::AssertUnwindSafe(f)).is_ok()
}

struct SessionCallback {
    id: u64,
    listener: Arc<dyn PipelineListener>,
}

impl RecognitionCallback for SessionCallback {
    fn on_partial(&self, text: &str) {
        self.listener.on_partial(self.id, text);
    }

    fn on_result(&self, result: RecognitionResult) {
        self.listener.on_result(self.id, result);
    }
}

/// The capture thread's work for one capture run (iPhone: `SharedAudioCapture.processAudioBuffer` and its speech
/// state machine): each frame goes to the detector and the [`UtteranceSegmenter`], and the utterance is streamed to a
/// [`RecognitionSession`] from the moment speech starts (pre-roll first) until the VAD confirms its end. The same
/// pipeline serves voice mode and the development commands that pass a WAV through.
///
/// Deaf, with the utterance in progress dropped and the pre-roll emptied, while `listening` is false (the VoiceFSM
/// paused the VAD) or the gate is paused (our own audio sounds or is still draining). When it hears again, the
/// detector starts from silence. The exception is barge-in ([`UtterancePipeline::watch_for_barge_in`]): while our
/// own audio plays ungated through the echo canceller, the pipeline watches for the user talking over it.
///
/// Not thread-safe: one capture thread calls [`UtterancePipeline::run`] (or `start`, `process`, `finish`, `stop`).
pub struct UtterancePipeline {
    detector: SharedDetector,
    gate: Option<Arc<PlaybackGate>>,
    clock: Arc<dyn MonotonicClock>,
    listener: Arc<dyn PipelineListener>,
    listening: Listening,
    config: ConfigOf,
    barge_in: BargeInOf,
    core: Arc<Mutex<Core>>,
    segmenter: UtteranceSegmenter,
    hearing: Hearing,
    /// Speech heard so far by the held utterance, in samples.
    held_speech: i64,
    /// The utterance in progress started as a barge-in: it is heard to its end even with the VAD paused.
    barged_in: bool,
}

impl UtterancePipeline {
    /// `ids`: where utterance ids come from, shared across runs so a late result never matches a newer one.
    #[allow(clippy::too_many_arguments)]
    pub fn new(
        detector: SharedDetector,
        gate: Option<Arc<PlaybackGate>>,
        clock: Arc<dyn MonotonicClock>,
        listener: Arc<dyn PipelineListener>,
        listening: Listening,
        config: ConfigOf,
        recognition: RecognitionOf,
        ids: Arc<AtomicU64>,
    ) -> Self {
        let core = Arc::new(Mutex::new(Core {
            listener: listener.clone(),
            recognition,
            ids,
            current: 0,
            session: None,
            holding: false,
            held: None,
        }));
        let on_event = core.clone();
        let on_audio = core.clone();
        let segmenter = UtteranceSegmenter::new(
            config(),
            move |event| lock(&on_event).on_event(event),
            move |samples| lock(&on_audio).on_audio(samples),
        );
        Self {
            detector,
            gate,
            clock,
            listener,
            listening,
            config,
            barge_in: Box::new(|| false),
            core,
            segmenter,
            hearing: Hearing::Deaf,
            held_speech: 0,
            barged_in: false,
        }
    }

    /// The speech that makes a barge-in: the user talking over our own audio this long, without a pause, is the
    /// user, not what the echo canceller left of our audio.
    pub const BARGE_IN_SPEECH_MS: i64 = 300;

    /// While `barge_in` says so and the VAD is paused, the pipeline watches for the user talking over our own audio
    /// ([`PipelineListener::on_barged_in`]). Never, by default.
    pub fn watch_for_barge_in(mut self, barge_in: BargeInOf) -> Self {
        self.barge_in = barge_in;
        self
    }

    /// The utterance in progress, if any.
    pub fn is_in_utterance(&self) -> bool {
        self.segmenter.state() != SpeechState::Idle
    }

    /// A new run: playbacks that ended before it do not pause it, and the detector starts from silence.
    pub fn start(&mut self) {
        if let Some(gate) = &self.gate {
            gate.attach();
        }
        self.segmenter.reset();
        lock(&self.detector).reset();
        self.hearing = Hearing::Deaf;
        self.barged_in = false;
        self.held_speech = 0;
        lock(&self.core).holding = false;
    }

    pub fn process(&mut self, frame: &[i16]) {
        let now = self.clock.now_ms();
        let transition = self.gate.as_ref().and_then(|gate| gate.poll_at(now));
        if let Some(transition) = &transition {
            self.listener.on_gate(transition);
        }
        let (vad_on, discard) = (self.listening)();
        if discard {
            self.barged_in = false;
            self.enter(Hearing::Deaf, false);
        }
        let gated = self.gate.as_ref().is_some_and(|gate| {
            gate.is_paused_at(now) || matches!(transition, Some(GateTransition::Paused { .. }))
        });
        if self.barged_in && !self.is_in_utterance() {
            self.barged_in = false;
        }
        let next = if gated {
            Hearing::Deaf
        } else if vad_on || self.barged_in {
            Hearing::Listening
        } else if (self.barge_in)() {
            Hearing::Watching
        } else {
            Hearing::Deaf
        };
        self.enter(next, vad_on);
        if next == Hearing::Deaf {
            self.segmenter.skip(frame.len() as i64);
            return;
        }
        let is_speech = lock(&self.detector).is_speech(frame);
        self.segmenter.set_config((self.config)());
        self.segmenter.process(frame, is_speech);
        if next == Hearing::Watching {
            self.watch(frame.len() as i64, is_speech);
        }
    }

    /// Moves to `next`: an utterance that cannot go on as it is heard now is dropped.
    fn enter(&mut self, next: Hearing, vad_on: bool) {
        let was = self.hearing;
        if was == next {
            return;
        }
        self.hearing = next;
        lock(&self.core).holding = next == Hearing::Watching;
        match (was, next) {
            (Hearing::Deaf, _) => lock(&self.detector).reset(),
            // Drops the utterance in progress and the pre-roll: nothing heard now is reused later.
            (_, Hearing::Deaf) => {
                self.segmenter
                    .abort(if vad_on { "playback" } else { "vad_paused" })
            }
            // An utterance already told cannot go on untold.
            (Hearing::Listening, Hearing::Watching) => self.segmenter.abort("vad_paused"),
            // The VAD came back while watching: an utterance held so far is told now.
            (Hearing::Watching, Hearing::Listening) => {
                let held = lock(&self.core).held.take();
                if let Some(id) = held {
                    self.listener.on_speech_started(id);
                }
            }
            _ => {}
        }
        self.held_speech = 0;
    }

    /// Watching: a held utterance becomes a barge-in after enough speech without a pause, or is dropped as what
    /// the echo canceller left of our own audio.
    fn watch(&mut self, samples: i64, is_speech: bool) {
        let held = lock(&self.core).held;
        let Some(id) = held else {
            self.held_speech = 0;
            return;
        };
        if !is_speech {
            self.held_speech = 0;
            self.segmenter.abort("echo");
            return;
        }
        self.held_speech += samples;
        if self.held_speech * 1000
            >= Self::BARGE_IN_SPEECH_MS * crate::audio::pcm::SAMPLE_RATE as i64
        {
            {
                let mut core = lock(&self.core);
                core.held = None;
                core.holding = false;
            }
            self.barged_in = true;
            self.hearing = Hearing::Listening;
            self.held_speech = 0;
            self.listener.on_barged_in(id);
        }
    }

    /// The input ended (a WAV file): an utterance in progress is confirmed now.
    pub fn finish(&mut self) {
        self.segmenter.finish();
    }

    /// The capture stopped: the utterance in progress is dropped.
    pub fn stop(&mut self) {
        self.segmenter.abort("stopped");
    }

    /// A whole run over `source`: [`UtterancePipeline::start`], each frame to `on_frame` and then
    /// [`UtterancePipeline::process`], until the input ends or `is_active` turns false; then the utterance in
    /// progress is confirmed if the input ended, or dropped. `on_started` gets the source's facts. Blocks the calling
    /// (capture) thread. On a source's failure the utterance in progress is dropped too.
    pub fn run(
        &mut self,
        source: &dyn AudioFrameSource,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        self.start();
        let outcome = source.run(is_active, on_started, &mut |frame| {
            on_frame(frame);
            self.process(frame);
        });
        if outcome.is_ok() && is_active() {
            self.finish();
        } else {
            self.stop();
        }
        outcome
    }
}
