//! [`VoiceEngine`]: the Rust half of `core:voice`'s `VoiceAudioAdapter`. The adapter itself (the effect handler of the
//! machines, its single voice loop, the transcription matcher, the processing pulses, the watchdog's decisions) lives
//! in TypeScript (`@koe/voice`, `adapter/`); this engine runs what goes frame by frame or holds a model, and answers
//! with events:
//!
//! - the models: the VAD and the recognizer, loaded on the work thread when voice starts ([`Command::Load`]) and freed
//!   when it stops ([`Command::Stop`]), with Kotlin's generations so a load overtaken by a stop frees what it took;
//! - the capture runs, one at a time on the capture thread, each with its [`UtterancePipeline`] over the gate;
//! - the whole transcription of an utterance nothing streamed ([`Command::Transcribe`]);
//! - the speaker filter ([`super::speaker`]): the user records their voice ([`Command::SpeakerEnrol`]…), the voice
//!   print stays in the engine's file, and with the filter on each result carries whose voice it is;
//! - the TTS queue and the tones, both on gated outputs so the VAD never hears them;
//! - the route platform: the capture's source, the preferred input and the facts the route machine reads.
//!
//! Commands come as JSON from the Tauri plugin or the test bridge ([`super::protocol`]); events leave through the
//! sink, from whatever thread produced them. Only events, levels and finished utterances leave: never frames.

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use serde_json::Value;

use super::pipeline::{PipelineListener, RecognitionTarget, SharedDetector, UtterancePipeline};
use super::protocol::{Command, Event, RouteSnapshot, ToneSettingsJson};
use super::recordings::Recordings;
use super::speaker::{
    self, Pairing, PrintError, SpeakerEmbedder, SpeakerFailure, SpeakerServices, SpeakerVerdict,
    VoicePrint,
};
use crate::audio::{
    AudioFrameSource, AudioOutput, CaptureError, GateTransition, GatedAudioOutput, InputLevelMeter,
    PlaybackGate, SpeechDetector, Utterance, VadConfig, VadPreset,
};
use crate::locale::Locale;
use crate::log::VoiceLog;
use crate::recognition::{
    select_and_prepare, transcribe, RecognitionCallback, RecognitionRequest, RecognitionResult,
    RecognizerChoice, RecognizerSelection, SpeechToText,
};
use crate::speech::{Message, Outcome, SpeechSettings, TextToSpeechEngine, TtsListener, TtsQueue};
use crate::time::{Executor, MonotonicClock};
use crate::tone::{Tone, ToneSynth};

fn pcm_rate() -> u32 {
    crate::audio::pcm::SAMPLE_RATE
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// Where the engine's events go: the plugin's channel, the bridge's stdout, a test's recorder. Called from any thread.
pub type EventSink = Arc<dyn Fn(Event) + Send + Sync>;

/// What the engine needs from the platform's audio routes (Kotlin's `AudioRoutePlatform`): the microphone, or a WAV
/// in the tests and the development commands.
pub trait CaptureRoutes: Send + Sync {
    /// Gets the route ready for a capture and returns its source. Called on the capture thread. A source that cannot
    /// start fails here or from its `run` before `on_started`, with a [`CaptureError`] when it knows why.
    fn begin_capture(
        &self,
        allow_bluetooth: bool,
    ) -> Result<Box<dyn AudioFrameSource>, CaptureError>;

    /// `DeactivateSession`: give the route back.
    fn deactivate_session(&self) {}

    /// `SetPreferredInput`: which input the next capture prefers (the TypeScript `AudioInputSelection` as JSON).
    fn set_preferred_input(&self, _selection: &Value) {}

    /// The facts the route machine reads synchronously, cached on the TypeScript side.
    fn snapshot(&self) -> RouteSnapshot;
}

/// Loads the VAD (Silero) on the work thread.
pub type LoadDetector = Box<dyn Fn() -> Result<Box<dyn SpeechDetector>, String> + Send + Sync>;

/// The audio services the engine drives (Kotlin's `VoiceAudioServices`): real ones in the app, fakes in the tests.
pub struct EngineServices {
    pub routes: Arc<dyn CaptureRoutes>,
    pub load_detector: LoadDetector,
    /// The recognizers the user can choose from (on the desktop, Parakeet only).
    pub recognizers: Vec<Arc<dyn SpeechToText>>,
    pub tts_engine: Arc<dyn TextToSpeechEngine>,
    /// The TTS's output, raw: the engine gates it.
    pub tts_output: Arc<dyn AudioOutput>,
    /// The tones' output, separate so a tone never waits behind an answer. Gated by the engine too.
    pub tone_output: Arc<dyn AudioOutput>,
    /// Renders the tones at the tone output's rate.
    pub tone_synth: ToneSynth,
    pub gate: Arc<PlaybackGate>,
    pub clock: Arc<dyn MonotonicClock>,
    /// The voice log: every event the engine sends also goes there ([`Event::log_entry`]).
    pub log: Arc<dyn VoiceLog>,
    /// Where the utterances go when the user keeps them (`Command::Pipeline`'s `keep_audio`); `None` keeps none.
    pub recordings: Option<Arc<Recordings>>,
    /// The speaker filter's model and voice print; `None` has no filter (with it on, every turn fails closed).
    pub speaker: Option<SpeakerServices>,
    /// Whether the microphone's echo canceller can take the TTS out of what it hears, so the user may talk over it
    /// (barge-in): it heard enough of our own audio to learn the room ([`crate::audio::shared_is_warm`]), or there is
    /// no speaker to echo.
    pub echo_ready: Arc<dyn Fn() -> bool + Send + Sync>,
}

/// The engine's threads, all but the voice loop, which is TypeScript's.
pub struct EngineThreads {
    /// One thread for the capture runs: the source, the VAD and the segmenter.
    pub capture: Arc<dyn Executor>,
    /// Loading and freeing models.
    pub work: Arc<dyn Executor>,
    /// The TTS's synthesis.
    pub synthesis: Arc<dyn Executor>,
}

/// What the capture thread reads once per frame or utterance, set by [`Command::Pipeline`].
#[derive(Clone)]
struct PipelineSettings {
    discard_pending: bool,
    listening: bool,
    config: VadConfig,
    request: RecognitionRequest,
    /// The user may talk over the TTS ([`Command::Pipeline`]'s `barge_in`).
    barge_in: bool,
    /// Keep each utterance ([`Command::Pipeline`]'s `keep_audio`).
    keep_audio: bool,
    /// Judge each utterance against the voice print ([`Command::Pipeline`]'s `speaker_filter`).
    speaker_filter: bool,
}

#[derive(Default)]
struct Models {
    /// Bumped by every load and every stop: a load that finds another generation is stale.
    generation: u64,
    loading: bool,
    detector: Option<SharedDetector>,
    recognizer: Option<Arc<dyn SpeechToText>>,
}

struct Inner {
    services: EngineServices,
    threads: EngineThreads,
    sink: EventSink,
    models: Mutex<Models>,
    settings: Mutex<PipelineSettings>,
    /// Each capture run has its own; a run keeps reading while it is the current one.
    capture_run: AtomicU64,
    running_source: Mutex<Option<Arc<dyn AudioFrameSource>>>,
    utterance_ids: Arc<AtomicU64>,
    tts: Mutex<Option<TtsQueue>>,
    /// The TypeScript id of each message the queue holds, by the queue's own id.
    tts_ids: Mutex<HashMap<u64, u64>>,
    /// The queue's last message id.
    tts_next: AtomicU64,
    tones: GatedAudioOutput,
    /// A message of the TTS is under way (from its start to an idle end).
    tts_speaking: AtomicBool,
    /// [`Command::PauseTts`] holds the TTS (the user talked over it): nothing to watch for until it goes on.
    tts_paused: AtomicBool,
    shut_down: AtomicBool,
    /// The speaker filter's embedder, loaded on the work thread when first needed and freed with the models.
    embedder: Mutex<Option<Arc<dyn SpeakerEmbedder>>>,
    /// The stored voice print as last read (`None`: not read yet).
    print: Mutex<Option<Result<Arc<VoicePrint>, PrintError>>>,
    /// The embeddings of the phrases the user is recording their voice with.
    enrolment: Mutex<Vec<Vec<f32>>>,
    pairing: Mutex<Pairing>,
}

/// The Rust half of the voice adapter. Cheap to clone; every method may be called from any thread.
#[derive(Clone)]
pub struct VoiceEngine {
    inner: Arc<Inner>,
}

impl VoiceEngine {
    pub fn new(services: EngineServices, threads: EngineThreads, sink: EventSink) -> Self {
        // Every event goes to the voice log too, whichever path sends it.
        let log = services.log.clone();
        let sink: EventSink = Arc::new(move |event: Event| {
            log_event(log.as_ref(), &event);
            sink(event)
        });
        let tones = GatedAudioOutput::new(services.tone_output.clone(), services.gate.clone());
        let inner = Arc::new(Inner {
            settings: Mutex::new(PipelineSettings {
                discard_pending: false,
                listening: false,
                config: VadConfig::normal(VadConfig::USER_SILENCE_DEFAULT_SEC),
                request: RecognitionRequest::new(Locale::for_language_tag("en-US")),
                barge_in: false,
                keep_audio: false,
                speaker_filter: false,
            }),
            services,
            threads,
            sink,
            models: Mutex::new(Models::default()),
            capture_run: AtomicU64::new(0),
            running_source: Mutex::new(None),
            utterance_ids: Arc::new(AtomicU64::new(0)),
            tts: Mutex::new(None),
            tts_ids: Mutex::new(HashMap::new()),
            tts_next: AtomicU64::new(0),
            tones,
            tts_speaking: AtomicBool::new(false),
            tts_paused: AtomicBool::new(false),
            shut_down: AtomicBool::new(false),
            embedder: Mutex::new(None),
            print: Mutex::new(None),
            enrolment: Mutex::new(Vec::new()),
            pairing: Mutex::new(Pairing::default()),
        });
        let armed = Arc::downgrade(&inner);
        let queue = TtsQueue::new(
            inner.services.tts_engine.clone(),
            Arc::new(
                GatedAudioOutput::new(
                    inner.services.tts_output.clone(),
                    inner.services.gate.clone(),
                )
                // Armed, the TTS plays with the microphone open: the echo canceller takes it out.
                .heard_through(move || armed.upgrade().is_some_and(|inner| inner.barge_in_armed())),
            ),
            inner.threads.synthesis.clone(),
            SpeechSettings::new(Locale::for_language_tag("en-US")),
            Arc::new(TtsEvents(Arc::downgrade(&inner))),
        );
        *lock(&inner.tts) = Some(queue);
        Self { inner }
    }

    /// Runs one command of the adapter.
    pub fn handle(&self, command: Command) {
        let inner = &self.inner;
        if inner.shut_down.load(Ordering::SeqCst) {
            return;
        }
        match command {
            Command::Load {
                generation,
                recognizer,
                locale,
            } => inner.load(generation, recognizer, locale),
            Command::Stop { unload } => inner.stop(unload),
            Command::Pipeline {
                listening,
                permission,
                user_silence_sec,
                locale,
                phrases,
                boosted,
                barge_in,
                keep_audio,
                speaker_filter,
            } => {
                let config = if permission {
                    VadPreset::Permission.config()
                } else {
                    VadConfig::normal(user_silence_sec)
                };
                let mut settings = lock(&inner.settings);
                // Even if listening resumes before the next frame, the old utterance is over.
                let discard_pending = settings.discard_pending
                    || (settings.listening && !listening)
                    || (settings.barge_in && !barge_in && !listening);
                *settings = PipelineSettings {
                    discard_pending,
                    listening,
                    config,
                    request: RecognitionRequest {
                        locale: Locale::for_language_tag(&locale),
                        contextual_phrases: phrases,
                        boosted_phrases: boosted,
                    },
                    barge_in,
                    keep_audio,
                    speaker_filter,
                };
            }
            Command::DropUtterance => lock(&inner.settings).discard_pending = true,
            Command::CaptureStart {
                run,
                allow_bluetooth,
            } => inner.capture_start(run, allow_bluetooth),
            Command::CaptureTeardown { run } => inner.capture_teardown(run),
            Command::Transcribe {
                id,
                utterance,
                samples,
                locale,
                phrases,
                boosted,
            } => inner.transcribe(
                WholeUtterance { id, utterance },
                samples,
                locale,
                phrases,
                boosted,
            ),
            Command::SpeakerEnrolStart => inner.on_work(|inner| {
                lock(&inner.enrolment).clear();
                inner.speaker_status(None);
            }),
            Command::SpeakerEnrol { id, samples } => {
                inner.on_work(move |inner| inner.enrol(id, &samples))
            }
            Command::SpeakerSave => inner.on_work(Inner::save_print),
            Command::SpeakerForget => inner.on_work(Inner::forget_print),
            Command::SpeakerStatus => inner.on_work(|inner| inner.speaker_status(None)),
            Command::Speak {
                message,
                text,
                locale,
                voice,
                speed,
            } => inner.speak(message, &text, &locale, voice, speed),
            Command::PrepareSpeech {
                token,
                locale,
                voice,
            } => inner.prepare_speech(token, &locale, voice),
            Command::StopTts => inner.stop_tts(),
            Command::PauseTts => {
                inner.tts_paused.store(true, Ordering::SeqCst);
                inner.with_tts(TtsQueue::pause);
            }
            Command::ResumeTts => {
                inner.tts_paused.store(false, Ordering::SeqCst);
                inner.with_tts(TtsQueue::resume);
            }
            Command::Tone {
                token,
                tone,
                settings,
                speaker_muted,
            } => inner.tone(token, tone, settings, speaker_muted),
            Command::DeactivateSession => inner.services.routes.deactivate_session(),
            Command::SetPreferredInput { selection } => {
                inner.services.routes.set_preferred_input(&selection)
            }
            Command::Routes => inner.emit(Event::Routes(inner.services.routes.snapshot())),
            Command::Shutdown => self.shutdown(),
        }
    }

    /// Voice goes away for good: stops and frees everything.
    pub fn shutdown(&self) {
        let inner = &self.inner;
        inner.stop(true);
        inner.capture_run.fetch_add(1, Ordering::SeqCst);
        if let Some(source) = lock(&inner.running_source).take() {
            source.stop();
        }
        inner.shut_down.store(true, Ordering::SeqCst);
    }

    /// Whether the TTS queue holds or plays a message (the development commands wait on it).
    pub fn tts_busy(&self) -> bool {
        lock(&self.inner.tts)
            .as_ref()
            .is_some_and(TtsQueue::is_busy)
    }
}

impl Inner {
    fn emit(&self, event: Event) {
        (self.sink)(event);
    }

    // Models

    /// Loads the VAD (unless loaded), picks and prepares the recognizer, then [`Event::Loaded`] or nothing if a stop
    /// or a newer load overtook it, freeing what it took.
    fn load(self: &Arc<Self>, tag: u64, recognizer: Option<String>, locale: String) {
        let (generation, existing) = {
            let mut models = lock(&self.models);
            models.generation += 1;
            models.loading = true;
            (models.generation, models.detector.clone())
        };
        let inner = self.clone();
        self.threads.work.execute(Box::new(move || {
            let locale = Locale::for_language_tag(&locale);
            let choice = recognizer
                .as_deref()
                .and_then(|id| RecognizerChoice::ALL.into_iter().find(|c| c.id() == id))
                .unwrap_or(RecognizerChoice::DEFAULT);
            let mut fresh: Option<SharedDetector> = None;
            let mut selected: Option<RecognizerSelection> = None;
            let failure = (|| {
                if existing.is_none() {
                    let loaded = (inner.services.load_detector)()
                        .map_err(|detail| ("vad_failed", detail))?;
                    fresh = Some(Arc::new(Mutex::new(loaded)));
                }
                let picked =
                    select_and_prepare(choice, &locale, &inner.services.recognizers, |s| {
                        selected = Some(s.clone())
                    })
                    .map_err(|e| ("recognizer_failed", e.to_string()))?;
                if picked.recognizer.is_none() {
                    return Err(("no_recognizer", String::new()));
                }
                Ok(())
            })()
            .err();
            inner.loaded(tag, generation, existing, fresh, selected, failure);
        }));
    }

    #[allow(clippy::too_many_arguments)]
    fn loaded(
        &self,
        tag: u64,
        generation: u64,
        existing: Option<SharedDetector>,
        fresh: Option<SharedDetector>,
        selection: Option<RecognizerSelection>,
        failure: Option<(&'static str, String)>,
    ) {
        let stt = selection.as_ref().and_then(|s| s.recognizer.clone());
        let mut models = lock(&self.models);
        if generation != models.generation {
            // Voice stopped (or started again) while loading: what this run loaded is not used. The recognizer is
            // kept if it is the one in use or a newer load is running (it reuses it).
            drop(fresh);
            let in_use = |s: &Arc<dyn SpeechToText>| {
                models
                    .recognizer
                    .as_ref()
                    .is_some_and(|r| Arc::ptr_eq(r, s))
            };
            if let Some(stt) = stt.filter(|s| !in_use(s) && !models.loading) {
                self.threads.work.execute(Box::new(move || stt.release()));
            }
            return;
        }
        models.loading = false;
        models.detector = fresh.or(existing);
        if failure.is_none() {
            let previous = models.recognizer.take();
            if let Some(previous) =
                previous.filter(|p| !stt.as_ref().is_some_and(|s| Arc::ptr_eq(p, s)))
            {
                self.threads
                    .work
                    .execute(Box::new(move || previous.release()));
            }
            models.recognizer = stt.clone();
        }
        drop(models);
        self.emit(Event::Loaded {
            generation: tag,
            selection: selection.as_ref().map(super::protocol::selection_json),
            failure: failure.map(|(code, detail)| (code.to_string(), detail)),
        });
    }

    /// Stops speech and the load in progress; with `unload`, frees the VAD (after the capture run that may still
    /// use it) and the recognizer (Swift's `stopAll(unloadModels:)`).
    fn stop(&self, unload: bool) {
        let (detector, recognizer) = {
            let mut models = lock(&self.models);
            models.generation += 1;
            models.loading = false;
            if unload {
                (models.detector.take(), models.recognizer.take())
            } else {
                (None, None)
            }
        };
        self.stop_tts();
        lock(&self.settings).listening = false;
        lock(&self.pairing).clear();
        if unload {
            lock(&self.enrolment).clear();
            if let Some(embedder) = lock(&self.embedder).take() {
                self.threads.work.execute(Box::new(move || drop(embedder)));
            }
        }
        if let Some(detector) = detector {
            self.threads
                .capture
                .execute(Box::new(move || drop(detector)));
        }
        if let Some(stt) = recognizer {
            self.threads.work.execute(Box::new(move || stt.release()));
        }
    }

    // Capture

    fn capture_start(self: &Arc<Self>, run: u64, allow_bluetooth: bool) {
        self.capture_run.store(run, Ordering::SeqCst);
        let detector = lock(&self.models).detector.clone();
        let inner = self.clone();
        self.threads.capture.execute(Box::new(move || {
            inner.capture(run, allow_bluetooth, detector)
        }));
    }

    fn capture_teardown(self: &Arc<Self>, run: u64) {
        // `run` ends (0 is no run); a newer start already moved it on.
        let _ = self
            .capture_run
            .compare_exchange(run, 0, Ordering::SeqCst, Ordering::SeqCst);
        if let Some(source) = lock(&self.running_source).clone() {
            // A source stuck in a read (the stale tap the watchdog caught) would hold the capture thread forever.
            source.stop();
        }
        let inner = self.clone();
        self.threads.capture.execute(Box::new(move || {
            inner.emit(Event::TeardownCompleted { run })
        }));
    }

    /// One capture run, on the capture thread, until it is torn down or its source fails.
    fn capture(
        self: &Arc<Self>,
        run: u64,
        allow_bluetooth: bool,
        detector: Option<SharedDetector>,
    ) {
        let is_active = || self.capture_run.load(Ordering::SeqCst) == run;
        if !is_active() {
            return;
        }
        let Some(detector) = detector else {
            self.emit(Event::CaptureFailed {
                run,
                started: false,
                code: "no_vad".into(),
                mic_held: false,
                server_lost: false,
            });
            return;
        };
        let source: Arc<dyn AudioFrameSource> =
            match self.services.routes.begin_capture(allow_bluetooth) {
                Ok(source) => Arc::from(source),
                Err(e) => {
                    self.capture_failed(run, false, &e);
                    return;
                }
            };
        *lock(&self.running_source) = Some(source.clone());
        if !is_active() {
            // Torn down meanwhile: its stop may have missed the source, and a stop's DeactivateSession may have run
            // before begin_capture took the route. The adapter gives it back unless a new run holds it.
            *lock(&self.running_source) = None;
            self.emit(Event::CaptureAbandoned { run });
            return;
        }
        let settings = self.clone();
        let config = self.clone();
        let target = self.clone();
        let watcher = Arc::downgrade(self);
        let mut pipeline = UtterancePipeline::new(
            detector,
            Some(self.services.gate.clone()),
            self.services.clock.clone(),
            Arc::new(RunEvents {
                run,
                inner: Arc::downgrade(self),
            }),
            Box::new(move || {
                let mut state = lock(&settings.settings);
                (state.listening, std::mem::take(&mut state.discard_pending))
            }),
            Box::new(move || lock(&config.settings).config),
            Box::new(move || target.recognition_target()),
            self.utterance_ids.clone(),
        )
        .watch_for_barge_in(Box::new(move || {
            watcher.upgrade().is_some_and(|inner| {
                inner.tts_speaking.load(Ordering::SeqCst)
                    && !inner.tts_paused.load(Ordering::SeqCst)
                    && inner.barge_in_armed()
            })
        }));
        let mut started = false;
        let level = Arc::new(Mutex::new(LevelState::default()));
        let meter_level = level.clone();
        let meter_sink = self.sink.clone();
        let mut meter = InputLevelMeter::new(move |value| {
            let audible = std::mem::take(&mut lock(&meter_level).audible);
            meter_sink(Event::Level {
                level: value,
                audible,
            });
        });
        let clock = self.services.clock.clone();
        let snapshot_once = AtomicBool::new(false);
        let outcome = pipeline.run(
            source.as_ref(),
            &is_active,
            &mut |_facts| {
                started = true;
                let route = self.services.routes.snapshot();
                self.emit(Event::Routes(route.clone()));
                self.emit(Event::CaptureStarted {
                    run,
                    route_has_bluetooth: route.route_has_bluetooth,
                });
            },
            &mut |frame| {
                let now = clock.now_ms();
                let audible = frame.iter().any(|&s| s != 0);
                {
                    let mut state = lock(&level);
                    if audible {
                        state.audible = true;
                        state.zeros_since_ms = None;
                        snapshot_once.store(false, Ordering::SeqCst);
                    } else {
                        let since = *state.zeros_since_ms.get_or_insert(now);
                        // Long silence: the adapter's watchdog will ask whether the permission is still there.
                        if now - since >= ZEROS_SNAPSHOT_MS
                            && !snapshot_once.swap(true, Ordering::SeqCst)
                        {
                            self.emit(Event::Routes(self.services.routes.snapshot()));
                        }
                    }
                }
                meter.note(frame, now);
            },
        );
        *lock(&self.running_source) = None;
        match outcome {
            Ok(()) if !started && is_active() => self.emit(Event::CaptureFailed {
                run,
                started: false,
                code: "failed".into(),
                mic_held: false,
                server_lost: false,
            }),
            Ok(()) => {
                if is_active() {
                    // The input ended (a WAV): the route machine hears the device go.
                    self.emit(Event::CaptureEnded { run });
                }
            }
            Err(e) => {
                let error = match e {
                    crate::audio::SourceError::Capture(error) => error,
                    other => {
                        CaptureError::new(crate::audio::CaptureErrorKind::Failed, other.to_string())
                    }
                };
                if is_active() {
                    self.capture_failed(run, started, &error);
                }
            }
        }
    }

    fn capture_failed(&self, run: u64, started: bool, error: &CaptureError) {
        use crate::audio::CaptureErrorKind as K;
        self.emit(Event::CaptureFailed {
            run,
            started,
            code: error.kind.code().into(),
            mic_held: error.kind == K::Busy,
            server_lost: error.kind == K::ServerLost,
        });
    }

    fn recognition_target(&self) -> Option<RecognitionTarget> {
        let recognizer = lock(&self.models).recognizer.clone()?;
        let request = lock(&self.settings).request.clone();
        Some(RecognitionTarget {
            recognizer,
            request,
        })
    }

    // Transcription

    fn transcribe(
        self: &Arc<Self>,
        whole: WholeUtterance,
        samples: Vec<i16>,
        locale: String,
        phrases: Vec<String>,
        boosted: Vec<String>,
    ) {
        let Some(stt) = lock(&self.models).recognizer.clone() else {
            let result = RecognitionResult::Failed {
                error: "no recognizer ready".into(),
                facts: Default::default(),
            };
            self.whole_result(whole, result, None);
            return;
        };
        let request = RecognitionRequest {
            locale: Locale::for_language_tag(&locale),
            contextual_phrases: phrases,
            boosted_phrases: boosted,
        };
        let inner = self.clone();
        self.threads.work.execute(Box::new(move || {
            // Its speech is not known here: the whole clip counts.
            let speaker = lock(&inner.settings)
                .speaker_filter
                .then(|| inner.judge(whole.id, &samples, samples.len()));
            let callback: Arc<dyn RecognitionCallback> = Arc::new(WholeCallback {
                whole,
                speaker,
                inner: inner.clone(),
            });
            if let Err(e) = transcribe(stt.as_ref(), request, &samples, callback) {
                let result = RecognitionResult::Failed {
                    error: e.to_string(),
                    facts: Default::default(),
                };
                inner.whole_result(whole, result, speaker);
            }
        }));
    }

    /// The result of a whole transcription, which is also its kept utterance's.
    fn whole_result(
        &self,
        whole: WholeUtterance,
        result: RecognitionResult,
        speaker: Option<SpeakerVerdict>,
    ) {
        if let Some(utterance) = whole.utterance {
            self.transcribed(utterance, &result);
        }
        self.emit(Event::Result {
            id: whole.id,
            result,
            speaker,
        });
    }

    // Speaker filter

    fn on_work(self: &Arc<Self>, task: impl FnOnce(&Arc<Self>) + Send + 'static) {
        let inner = self.clone();
        self.threads.work.execute(Box::new(move || task(&inner)));
    }

    /// The embedder, loaded now if it is not (its model's SHA-256 checked first, by the loader). On the work thread.
    fn embedder(&self) -> Result<Arc<dyn SpeakerEmbedder>, SpeakerFailure> {
        let mut embedder = lock(&self.embedder);
        if let Some(loaded) = embedder.as_ref() {
            return Ok(loaded.clone());
        }
        let Some(services) = self.services.speaker.as_ref() else {
            return Err(SpeakerFailure::new(
                SpeakerFailure::NO_MODEL,
                "no speaker filter here",
            ));
        };
        let started = self.services.clock.now_ms();
        match (services.load)() {
            Ok(loaded) => {
                self.services.log.log(
                    "speaker_loaded",
                    crate::facts![("ms", self.services.clock.now_ms() - started)],
                );
                *embedder = Some(loaded.clone());
                Ok(loaded)
            }
            Err(failure) => {
                self.services.log.log(
                    "speaker_failed",
                    crate::facts![("error", failure.code), ("detail", failure.detail.clone())],
                );
                Err(failure)
            }
        }
    }

    /// The stored voice print, read once and kept until it changes. On the work thread.
    fn print(&self) -> Result<Arc<VoicePrint>, PrintError> {
        let mut cached = lock(&self.print);
        if let Some(print) = cached.as_ref() {
            return print.clone();
        }
        let read = match self.services.speaker.as_ref() {
            Some(services) => services.prints.load().map(Arc::new),
            None => Err(PrintError::None),
        };
        *cached = Some(read.clone());
        read
    }

    /// The verdict of utterance `id` with the filter on. Fails closed: no print, a print that does not read, a model
    /// that does not load are [`speaker::Verdict::Failed`], even for an utterance too short to judge. On the work
    /// thread.
    fn judge(&self, id: i64, samples: &[i16], speech_samples: usize) -> SpeakerVerdict {
        let started = self.services.clock.now_ms();
        let (verdict, detail) = match self.print() {
            Err(e) => (SpeakerVerdict::failed(e.code()), None),
            Ok(print) => match self.embedder() {
                Err(failure) => (SpeakerVerdict::failed(failure.code), Some(failure.detail)),
                Ok(embedder) => speaker::judge(embedder.as_ref(), &print, samples, speech_samples),
            },
        };
        let mut facts = crate::facts![("id", id), ("ms", self.services.clock.now_ms() - started)];
        if let serde_json::Value::Object(json) = verdict.to_json() {
            facts.extend(json);
        }
        if let Some(detail) = detail {
            facts.insert("detail".into(), detail.into());
        }
        self.services.log.log("speaker_verdict", facts);
        verdict
    }

    /// One phrase of the user's voice recording: embedded (its first [`speaker::MAX_EMBED_SEC`]) and held here.
    fn enrol(&self, id: i64, samples: &[i16]) {
        let taken = (|| {
            let held = lock(&self.enrolment).len();
            if held >= speaker::MAX_ENROL_PHRASES {
                return Err("too_many".to_string());
            }
            if (samples.len() as f64) < speaker::MIN_SPEECH_SEC * f64::from(pcm_rate()) {
                return Err("too_short".to_string());
            }
            let embedder = self.embedder().map_err(|f| f.code.to_string())?;
            let embedding = speaker::embed(embedder.as_ref(), samples)
                .map_err(|_| speaker::EMBEDDING_FAILED.to_string())?;
            if VoicePrint::new(&embedding).is_none() {
                return Err(speaker::EMBEDDING_FAILED.to_string());
            }
            let mut enrolment = lock(&self.enrolment);
            enrolment.push(embedding);
            Ok(enrolment.len())
        })();
        let (phrases, error) = match taken {
            Ok(phrases) => (phrases, None),
            Err(e) => (lock(&self.enrolment).len(), Some(e)),
        };
        self.emit(Event::SpeakerEnrolled { id, phrases, error });
    }

    /// The phrases held become the stored voice print.
    fn save_print(self: &Arc<Self>) {
        let phrases = std::mem::take(&mut *lock(&self.enrolment));
        let saved = match (self.services.speaker.as_ref(), VoicePrint::mean(&phrases)) {
            (None, _) => Err("unavailable".to_string()),
            (_, None) => Err("no_phrases".to_string()),
            (Some(services), Some(print)) => services
                .prints
                .save(&print)
                .map_err(|e| format!("save_failed: {e}")),
        };
        *lock(&self.print) = None;
        self.speaker_status(saved.err());
    }

    /// «Borrar mi voz»: the stored print and the phrases held are deleted.
    fn forget_print(self: &Arc<Self>) {
        lock(&self.enrolment).clear();
        let forgotten = match self.services.speaker.as_ref() {
            Some(services) => services
                .prints
                .forget()
                .map_err(|e| format!("delete_failed: {e}")),
            None => Ok(()),
        };
        *lock(&self.print) = None;
        self.speaker_status(forgotten.err());
    }

    /// [`Event::SpeakerProfile`]: whether a usable print is stored, with `error` or why the stored one is not usable.
    fn speaker_status(&self, error: Option<String>) {
        let print = self.print();
        let error = error.or_else(|| match print {
            Err(PrintError::Corrupt) => Some(PrintError::Corrupt.code().to_string()),
            _ => None,
        });
        self.emit(Event::SpeakerProfile {
            enrolled: print.is_ok(),
            error,
        });
    }

    /// The transcript of an utterance kept, after its audio on the same thread.
    fn transcribed(&self, id: u64, result: &RecognitionResult) {
        let Some(recordings) = self.services.recordings.clone() else {
            return;
        };
        let heard = match result {
            RecognitionResult::Transcribed { text, .. } => Some(text.clone()),
            RecognitionResult::Failed { .. } => None,
        };
        let lang = lock(&self.settings).request.locale.language().to_string();
        let log = self.services.log.clone();
        self.threads.work.execute(Box::new(move || {
            match recordings.transcribed(id, heard.as_deref(), &lang) {
                Some(Ok(path)) => {
                    let file = path.file_name().map(|f| f.to_string_lossy().into_owned());
                    log.log("recording_kept", crate::facts![("id", id), ("file", file)]);
                }
                Some(Err(e)) => {
                    log.log(
                        "recording_failed",
                        crate::facts![("id", id), ("error", e.to_string())],
                    );
                }
                None => {}
            }
        }));
    }

    /// Sends a result of the capture's utterances once its verdict is here, if it waits for one.
    fn result(&self, id: i64, result: RecognitionResult) {
        let on = lock(&self.settings).speaker_filter;
        let ready = lock(&self.pairing).result(id, result, on);
        if let Some((result, speaker)) = ready {
            self.emit(Event::Result {
                id,
                result,
                speaker,
            });
        }
    }

    // Speech

    fn speak(&self, message: u64, text: &str, locale: &str, voice: Option<String>, speed: f32) {
        let tts = lock(&self.tts);
        let Some(queue) = tts.as_ref() else { return };
        queue.set_settings(SpeechSettings::with(
            Locale::for_language_tag(locale),
            voice,
            speed,
        ));
        // The id is mapped before the queue can tell anything of it: the queue numbers its messages 1, 2, 3…
        let predicted = {
            let mut ids = lock(&self.tts_ids);
            let next = self.tts_next.fetch_add(1, Ordering::SeqCst) + 1;
            ids.insert(next, message);
            next
        };
        // Its tags stripped, as Swift's TTS does.
        let queued = queue.speak(&crate::speech::speech_text::strip_tags(text));
        debug_assert_eq!(predicted, queued.id);
        self.services.log.log(
            "tts_queued",
            crate::facts![
                ("message", message),
                ("chars", text.chars().count()),
                ("locale", locale),
                ("speed", speed)
            ],
        );
    }

    fn with_tts(&self, f: impl FnOnce(&TtsQueue)) {
        if let Some(queue) = lock(&self.tts).as_ref() {
            f(queue);
        }
    }

    /// Whether the user may talk over the TTS now: the adapter allows it, the VoiceFSM paused the VAD (Koe's turn: a
    /// clip that sounds while the VAD listens, as an auto-read, keeps the gate as always) and the echo canceller is
    /// ready.
    fn barge_in_armed(&self) -> bool {
        let settings = lock(&self.settings);
        settings.barge_in && !settings.listening && (self.services.echo_ready)()
    }

    /// Loads the voice on the synthesis thread, behind any sentence being rendered, then [`Event::SpeechPrepared`].
    fn prepare_speech(self: &Arc<Self>, token: u64, locale: &str, voice: Option<String>) {
        let settings = SpeechSettings::new(Locale::for_language_tag(locale)).with_voice(voice);
        let inner = self.clone();
        self.threads.synthesis.execute(Box::new(move || {
            let error = inner.services.tts_engine.prepare(&settings).err();
            inner.emit(Event::SpeechPrepared {
                token,
                error: error.map(|e| e.0),
            });
        }));
    }

    fn stop_tts(&self) {
        self.tts_paused.store(false, Ordering::SeqCst);
        if let Some(queue) = lock(&self.tts).as_ref() {
            queue.stop();
        }
    }

    // Tones

    fn tone(&self, token: u64, tone: String, settings: ToneSettingsJson, speaker_muted: bool) {
        let Some(tone) = Tone::ALL
            .into_iter()
            .find(|t| t.kind() == format!("tone.{tone}"))
        else {
            self.emit(Event::ToneEnded { token });
            return;
        };
        self.services.log.log(
            "tone",
            crate::facts![("token", token), ("name", tone.kind())],
        );
        let sink = self.sink.clone();
        self.services.tone_synth.play(
            &self.tones,
            tone,
            &settings.into(),
            speaker_muted,
            move |_end| sink(Event::ToneEnded { token }),
        );
    }
}

/// Writes `event` to the voice log, if it is logged ([`Event::log_entry`]).
pub fn log_event(log: &dyn VoiceLog, event: &Event) {
    if let Some((name, facts)) = event.log_entry() {
        log.log(name, facts);
    }
}

/// After this long of zeros the capture asks the routes again, so the watchdog reads a fresh permission at 10 s.
const ZEROS_SNAPSHOT_MS: i64 = 8_000;

#[derive(Default)]
struct LevelState {
    audible: bool,
    zeros_since_ms: Option<i64>,
}

struct RunEvents {
    run: u64,
    inner: std::sync::Weak<Inner>,
}

impl RunEvents {
    fn emit(&self, event: Event) {
        if let Some(inner) = self.inner.upgrade() {
            inner.emit(event);
        }
    }

    /// Keeps the utterance's audio when the user asked to, on the work thread (never the capture thread's time).
    fn keep(&self, id: u64, utterance: &Utterance) {
        let Some(inner) = self.inner.upgrade() else {
            return;
        };
        let Some(recordings) = inner.services.recordings.clone() else {
            return;
        };
        if !lock(&inner.settings).keep_audio {
            return;
        }
        let samples = utterance.samples.clone();
        let stamp = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map_or(0, |d| d.as_millis());
        let log = inner.services.log.clone();
        inner.threads.work.execute(Box::new(move || {
            if let Err(e) = recordings.keep(id, stamp, &samples) {
                log.log(
                    "recording_failed",
                    crate::facts![("id", id), ("error", e.to_string())],
                );
            }
        }));
    }

    /// Judges a streamed utterance on the work thread while it is decoded, when the filter is on; its result waits
    /// for the verdict. One nothing streamed is judged with its whole transcription ([`Command::Transcribe`]).
    fn judge(&self, id: u64, utterance: &Utterance, streamed: bool) {
        let Some(inner) = self.inner.upgrade() else {
            return;
        };
        let id = id as i64;
        let judging = streamed && lock(&inner.settings).speaker_filter;
        let unjudged = lock(&inner.pairing).ended(id, judging);
        if let Some(result) = unjudged {
            inner.emit(Event::Result {
                id,
                result,
                speaker: None,
            });
        }
        if !judging {
            return;
        }
        let samples = utterance.samples.clone();
        let speech = usize::try_from(utterance.voiced_samples).unwrap_or(0);
        let worker = inner.clone();
        inner.threads.work.execute(Box::new(move || {
            let verdict = worker.judge(id, &samples, speech);
            let paired = lock(&worker.pairing).verdict(id, verdict);
            if let Some((result, speaker)) = paired {
                worker.emit(Event::Result {
                    id,
                    result,
                    speaker: Some(speaker),
                });
            }
        }));
    }
}

impl PipelineListener for RunEvents {
    fn on_speech_started(&self, id: u64) {
        self.emit(Event::SpeechStarted { run: self.run, id });
    }

    fn on_barged_in(&self, id: u64) {
        self.emit(Event::BargedIn { run: self.run, id });
    }

    fn on_utterance(&self, id: u64, utterance: &Utterance, streamed: bool) {
        self.keep(id, utterance);
        self.emit(Event::Utterance {
            run: self.run,
            id,
            streamed,
            samples: utterance.samples.clone(),
        });
        self.judge(id, utterance, streamed);
    }

    fn on_discarded(&self, id: u64, reason: &str) {
        self.emit(Event::Discarded {
            run: self.run,
            id,
            reason: reason.to_string(),
        });
    }

    fn on_partial(&self, id: u64, text: &str) {
        self.emit(Event::Partial {
            id: id as i64,
            text: text.to_string(),
        });
    }

    fn on_result(&self, id: u64, result: RecognitionResult) {
        if let Some(inner) = self.inner.upgrade() {
            inner.transcribed(id, &result);
            inner.result(id as i64, result);
        }
    }

    fn on_gate(&self, transition: &GateTransition) {
        self.emit(Event::Gate(transition.clone()));
    }
}

/// What a whole transcription answers with, and the capture's utterance it is of.
#[derive(Clone, Copy)]
struct WholeUtterance {
    id: i64,
    utterance: Option<u64>,
}

struct WholeCallback {
    whole: WholeUtterance,
    speaker: Option<SpeakerVerdict>,
    inner: Arc<Inner>,
}

impl RecognitionCallback for WholeCallback {
    fn on_partial(&self, text: &str) {
        self.inner.emit(Event::Partial {
            id: self.whole.id,
            text: text.to_string(),
        });
    }

    fn on_result(&self, result: RecognitionResult) {
        self.inner.whole_result(self.whole, result, self.speaker);
    }
}

struct TtsEvents(std::sync::Weak<Inner>);

impl TtsEvents {
    fn message_id(inner: &Inner, message: &Message, forget: bool) -> Option<u64> {
        let mut ids = lock(&inner.tts_ids);
        if forget {
            ids.remove(&message.id)
        } else {
            ids.get(&message.id).copied()
        }
    }
}

impl TtsListener for TtsEvents {
    fn on_started(&self, message: &Message) {
        let Some(inner) = self.0.upgrade() else {
            return;
        };
        inner.tts_speaking.store(true, Ordering::SeqCst);
        if let Some(id) = Self::message_id(&inner, message, false) {
            inner.emit(Event::TtsStarted { message: id });
        }
    }

    fn on_finished(&self, message: &Message, outcome: Outcome, idle: bool) {
        let Some(inner) = self.0.upgrade() else {
            return;
        };
        if idle {
            inner.tts_speaking.store(false, Ordering::SeqCst);
        }
        if let Some(id) = Self::message_id(&inner, message, true) {
            inner.emit(Event::TtsFinished {
                message: id,
                outcome,
                idle,
            });
        }
    }
}
