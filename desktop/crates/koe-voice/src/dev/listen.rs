//! Android's `WavPipelineRun`: a WAV through the whole pipeline of voice mode (Silero → segmenter → the recognizer,
//! streaming) on the app's gate, with each step's event in the voice log.

use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Condvar, Mutex, PoisonError};
use std::time::{Duration, Instant};

use serde_json::Value;

use super::command::{ListenOptions, ListenRecognizer};
use crate::audio::{
    wav, AudioFrameSource, Facts, FrameConverter, GateTransition, PlaybackGate, SourceError,
    SpeechDetector, Utterance,
};
use crate::engine::{
    log_event, Event, PipelineListener, RecognitionTarget, SharedDetector, UtterancePipeline,
};
use crate::facts;
use crate::locale::Locale;
use crate::log::VoiceLog;
use crate::recognition::{
    select_and_prepare, RecognitionRequest, RecognitionResult, RecognizerChoice, SpeechToText,
};
use crate::time::MonotonicClock;

/// How long `listen` waits for the transcripts still running when the WAV ends (Parakeet's own deadline is 20 s).
pub const RESULTS_DEADLINE: Duration = Duration::from_secs(25);

/// What a `listen` produced, for its caller (the tests).
#[derive(Clone, Debug, Default, PartialEq)]
pub struct ListenSummary {
    pub utterances: usize,
    pub discarded: usize,
    /// The transcripts, in the order of their utterances (`None` for a failed one).
    pub transcripts: Vec<Option<String>>,
    pub stopped: bool,
}

/// What a `listen` uses of the app's services.
pub struct ListenServices {
    pub silero: PathBuf,
    pub recognizer: Arc<dyn SpeechToText>,
    pub gate: Arc<PlaybackGate>,
    pub clock: Arc<dyn MonotonicClock>,
    pub log: Arc<dyn VoiceLog>,
}

/// Runs one `listen` to its end, on the calling thread, while `active` holds (`stop` clears it).
pub fn run_listen(
    options: &ListenOptions,
    services: &ListenServices,
    active: Arc<AtomicBool>,
) -> Result<ListenSummary, String> {
    let log = services.log.clone();
    let data = wav::read_file(&options.wav)
        .map_err(|e| format!("no readable WAV {}: {e}", options.wav.display()))?;
    log.log(
        "listen_source",
        facts![
            ("wav", options.wav.to_string_lossy().into_owned()),
            ("sampleRate", data.sample_rate),
            ("ms", data.duration_ms()),
            ("speed", options.speed)
        ],
    );
    let detector =
        crate::sherpa::SileroVad::load(&services.silero).map_err(|e| format!("vad_failed: {e}"))?;
    let detector: SharedDetector =
        Arc::new(Mutex::new(Box::new(detector) as Box<dyn SpeechDetector>));
    let locale = Locale::for_language_tag(&options.locale);

    let target = match options.recognizer {
        ListenRecognizer::None => None,
        ListenRecognizer::Parakeet => {
            let recognizers = [services.recognizer.clone()];
            let selection =
                select_and_prepare(RecognizerChoice::DEFAULT, &locale, &recognizers, |_| {})
                    .map_err(|e| format!("recognizer_failed: {e}"))?;
            log.log(
                "recognizer_selection",
                match crate::engine::protocol::selection_json(&selection) {
                    Value::Object(map) => map,
                    _ => Facts::new(),
                },
            );
            // Without a recognizer it goes on with the VAD alone, as Android's `auto` with nothing installed.
            selection.recognizer.map(|recognizer| RecognitionTarget {
                recognizer,
                request: RecognitionRequest::new(locale.clone()),
            })
        }
    };

    let mut config = options.preset.config();
    if let Some(silence) = options.user_silence_sec {
        config = config.with_user_silence(silence);
    }
    let tracker = Arc::new(Tracker {
        log: log.clone(),
        state: Mutex::new(ListenSummary::default()),
        changed: Condvar::new(),
        pending: Mutex::new(Vec::new()),
    });
    let mut pipeline = UtterancePipeline::new(
        detector,
        Some(services.gate.clone()),
        services.clock.clone(),
        tracker.clone(),
        Box::new(|| (true, false)),
        Box::new(move || config),
        Box::new(move || target.clone()),
        Arc::new(AtomicU64::new(0)),
    );
    let source = WavSource {
        label: format!("wav:{}", options.wav.display()),
        rate: data.sample_rate,
        samples: data.samples,
        speed: options.speed,
    };
    let is_active = || active.load(Ordering::SeqCst);
    let outcome = pipeline.run(&source, &is_active, &mut |_| {}, &mut |_| {});
    if let Err(e) = outcome {
        return Err(format!("source failed: {e}"));
    }
    let complete = tracker.wait_results(RESULTS_DEADLINE, &is_active);
    let mut summary = tracker.summary();
    summary.stopped = !is_active();
    log.log(
        "listen_done",
        facts![
            ("utterances", summary.utterances),
            ("transcripts", summary.transcripts.iter().flatten().count()),
            ("discarded", summary.discarded),
            ("stopped", summary.stopped),
            ("complete", complete)
        ],
    );
    Ok(summary)
}

/// The pipeline's listener: logs each step with the engine's names and keeps the results.
struct Tracker {
    log: Arc<dyn VoiceLog>,
    state: Mutex<ListenSummary>,
    changed: Condvar,
    /// Each streamed utterance's id and its slot in `transcripts`, until its result comes.
    pending: Mutex<Vec<(u64, usize)>>,
}

impl Tracker {
    fn event(&self, event: Event) {
        log_event(self.log.as_ref(), &event);
    }

    fn summary(&self) -> ListenSummary {
        self.state
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .clone()
    }

    /// Waits until every streamed utterance has its result, `deadline` at most; whether they all came.
    fn wait_results(&self, deadline: Duration, is_active: &dyn Fn() -> bool) -> bool {
        let until = Instant::now() + deadline;
        let mut state = self.state.lock().unwrap_or_else(PoisonError::into_inner);
        loop {
            let pending = self
                .pending
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .len();
            let now = Instant::now();
            if pending == 0 {
                return true;
            }
            if now >= until || !is_active() {
                return false;
            }
            let wait = (until - now).min(Duration::from_millis(100));
            state = self
                .changed
                .wait_timeout(state, wait)
                .unwrap_or_else(PoisonError::into_inner)
                .0;
        }
    }
}

impl PipelineListener for Tracker {
    fn on_speech_started(&self, id: u64) {
        self.event(Event::SpeechStarted { run: 0, id });
    }

    fn on_utterance(&self, id: u64, utterance: &Utterance, streamed: bool) {
        self.event(Event::Utterance {
            run: 0,
            id,
            streamed,
            samples: utterance.samples.clone(),
        });
        let mut state = self.state.lock().unwrap_or_else(PoisonError::into_inner);
        state.utterances += 1;
        if streamed {
            state.transcripts.push(None);
            let slot = state.transcripts.len() - 1;
            self.pending
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .push((id, slot));
        }
    }

    fn on_discarded(&self, id: u64, reason: &str) {
        self.event(Event::Discarded {
            run: 0,
            id,
            reason: reason.to_string(),
        });
        self.state
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .discarded += 1;
    }

    fn on_partial(&self, id: u64, text: &str) {
        self.event(Event::Partial {
            id: id as i64,
            text: text.to_string(),
        });
    }

    fn on_result(&self, id: u64, result: RecognitionResult) {
        let text = match &result {
            RecognitionResult::Transcribed { text, .. } => Some(text.clone()),
            RecognitionResult::Failed { .. } => None,
        };
        self.event(Event::Result {
            id: id as i64,
            result,
            speaker: None,
        });
        let mut state = self.state.lock().unwrap_or_else(PoisonError::into_inner);
        let slot = {
            let mut pending = self.pending.lock().unwrap_or_else(PoisonError::into_inner);
            pending
                .iter()
                .position(|(p, _)| *p == id)
                .map(|at| pending.remove(at).1)
        };
        if let Some(slot) = slot {
            state.transcripts[slot] = text;
        }
        drop(state);
        self.changed.notify_all();
    }

    fn on_gate(&self, transition: &GateTransition) {
        self.event(Event::Gate(transition.clone()));
    }
}

/// A WAV as a capture source: converted to 16 kHz mono frames of 512, fed at `speed` (0: at once).
struct WavSource {
    label: String,
    rate: u32,
    samples: Vec<i16>,
    speed: f64,
}

impl AudioFrameSource for WavSource {
    fn label(&self) -> String {
        self.label.clone()
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        on_started(facts![("source", self.label.clone())]);
        let mut frames: Vec<Vec<i16>> = Vec::new();
        let mut converter = FrameConverter::new(self.rate, 1);
        converter.push_i16(&self.samples, &mut |frame| frames.push(frame.to_vec()));
        let frame_ms = 1_000.0 * crate::audio::pcm::FRAME_SAMPLES as f64
            / crate::audio::pcm::SAMPLE_RATE as f64;
        let start = Instant::now();
        for (index, frame) in frames.iter().enumerate() {
            if !is_active() {
                return Ok(());
            }
            if self.speed > 0.0 {
                let due =
                    start + Duration::from_secs_f64(index as f64 * frame_ms / 1_000.0 / self.speed);
                if let Some(wait) = due.checked_duration_since(Instant::now()) {
                    std::thread::sleep(wait);
                }
            }
            on_frame(frame);
        }
        Ok(())
    }
}
