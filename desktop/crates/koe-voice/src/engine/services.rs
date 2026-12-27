//! The real services of the [`super::VoiceEngine`] (Android's `VoiceGraph`): Silero, Parakeet and the TTS over
//! `sherpa-onnx`, the outputs, and the routes: the microphone in the app, a WAV in the contract test and the
//! development commands.

use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use serde_json::Value;

use super::engine::{CaptureRoutes, EngineServices, EngineThreads};
use super::protocol::RouteSnapshot;
use crate::audio::{
    pcm, wav, AudioFrameSource, AudioOutput, CaptureError, CaptureErrorKind, Facts, MicSource,
    PcmSink, PlaybackGate, PresentedFrame, SourceError, SpeechDetector, StreamOutput,
};
use crate::log::VoiceLog;
use crate::recognition::SpeechToText;
use crate::routes::DeviceSnapshot;
use crate::sherpa::parakeet::InstalledDir;
use crate::sherpa::{ModelDir, ParakeetSpeechToText, SherpaTts, SileroVad};
use crate::time::{MonotonicClock, SystemClock, ThreadExecutor};
use crate::tone::ToneSynth;

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// Where the models are, for [`real_services`].
pub struct ModelPaths {
    /// Silero's file.
    pub silero: PathBuf,
    /// Parakeet's installed folder, `None` while it is not downloaded (the recognizer then says `NeedsModel`).
    pub parakeet: InstalledDir,
    /// Each TTS model's installed folder.
    pub tts: ModelDir,
}

/// The outputs of the TTS and the tones.
pub enum Outputs {
    /// The system's default output device, through `cpal` (the app).
    Device,
    /// No device: each clip is consumed in real time and its end reported as a device's (the contract test, and
    /// machines with no output).
    Silent,
}

/// The real services over `routes`: Silero (loaded when voice starts), Parakeet, the TTS and two outputs.
pub fn real_services(
    routes: Arc<dyn CaptureRoutes>,
    models: ModelPaths,
    outputs: Outputs,
    log: Arc<dyn VoiceLog>,
) -> std::io::Result<EngineServices> {
    let clock: Arc<dyn MonotonicClock> = Arc::new(SystemClock);
    let output = |name: &str| -> std::io::Result<Arc<dyn AudioOutput>> {
        Ok(match outputs {
            Outputs::Device => Arc::new(StreamOutput::cpal(name, clock.clone(), log.clone())?),
            Outputs::Silent => Arc::new(
                StreamOutput::builder(
                    name,
                    |rate| Ok(Box::new(SilentSink::new(rate)) as Box<dyn PcmSink>),
                    clock.clone(),
                )
                .log(log.clone())
                .start()?,
            ),
        })
    };
    let silero = models.silero;
    let recognizer: Arc<dyn SpeechToText> =
        Arc::new(ParakeetSpeechToText::new(models.parakeet, log.clone())?);
    Ok(EngineServices {
        routes,
        load_detector: Box::new(move || {
            SileroVad::load(&silero).map(|vad| Box::new(vad) as Box<dyn SpeechDetector>)
        }),
        recognizers: vec![recognizer],
        tts_engine: Arc::new(SherpaTts::new(models.tts, log.clone())),
        tts_output: output("koe-out-tts")?,
        tone_output: output("koe-out-tone")?,
        tone_synth: ToneSynth::new(pcm::SAMPLE_RATE),
        gate: Arc::new(PlaybackGate::new(clock.clone())),
        clock,
        log,
        recordings: None,
        speaker: None,
        echo_ready: match outputs {
            Outputs::Device => Arc::new(crate::audio::shared_is_warm),
            // Nothing sounds, so nothing echoes.
            Outputs::Silent => Arc::new(|| true),
        },
    })
}

/// The engine's threads: `koe-voice-capture`, `koe-voice-work` and `koe-voice-synthesis`.
pub fn real_threads() -> std::io::Result<EngineThreads> {
    Ok(EngineThreads {
        capture: Arc::new(ThreadExecutor::new("koe-voice-capture")?),
        work: Arc::new(ThreadExecutor::new("koe-voice-work")?),
        synthesis: Arc::new(ThreadExecutor::new("koe-voice-synthesis")?),
    })
}

/// The routes of the app: the microphone (the preferred input when it is connected, else the system's default),
/// the device list, and the microphone's permission.
pub struct MicRoutes {
    log: Arc<dyn VoiceLog>,
    preferred: Mutex<Option<String>>,
}

impl MicRoutes {
    pub fn new(log: Arc<dyn VoiceLog>) -> Self {
        Self {
            log,
            preferred: Mutex::new(None),
        }
    }
}

impl CaptureRoutes for MicRoutes {
    fn begin_capture(
        &self,
        _allow_bluetooth: bool,
    ) -> Result<Box<dyn AudioFrameSource>, CaptureError> {
        let preferred = lock(&self.preferred).clone();
        Ok(Box::new(MicSource::new(preferred, self.log.clone())))
    }

    fn set_preferred_input(&self, selection: &Value) {
        // `{kind: "Port", id}` picks a device; `None` and `FirstAvailableBluetooth` leave the default (on the desktop
        // the system's default input follows the headset already).
        let id = (selection.get("kind").and_then(Value::as_str) == Some("Port"))
            .then(|| {
                selection
                    .get("id")
                    .and_then(Value::as_str)
                    .map(str::to_string)
            })
            .flatten();
        *lock(&self.preferred) = id;
    }

    fn snapshot(&self) -> RouteSnapshot {
        let devices = DeviceSnapshot::read().unwrap_or_default();
        let preferred = lock(&self.preferred).clone();
        RouteSnapshot {
            bluetooth_input_ids: devices.bluetooth_ids().into_iter().collect(),
            route_has_bluetooth: devices.uses_bluetooth(preferred.as_deref()),
            mic_permission: crate::platform::has_mic_permission(),
        }
    }
}

/// The routes of the contract test and the development commands: each capture is a WAV file, in real time, after
/// `lead` of silence (so the ready tone has ended when the speech comes) and followed by `trail` of silence (so its
/// last grace period expires). With [`WavRoutes::once`], only the first capture is the file: the later ones are
/// silence until they are stopped, as a microphone in a quiet room (a conversation test that says one thing).
pub struct WavRoutes {
    file: PathBuf,
    lead: Duration,
    trail: Duration,
    once: bool,
    played: AtomicBool,
}

impl WavRoutes {
    pub fn new(file: impl Into<PathBuf>, lead: Duration, trail: Duration) -> Self {
        Self {
            file: file.into(),
            lead,
            trail,
            once: false,
            played: AtomicBool::new(false),
        }
    }

    /// These routes with the file in the first capture only; the later ones are silence.
    pub fn once(mut self) -> Self {
        self.once = true;
        self
    }
}

impl CaptureRoutes for WavRoutes {
    fn begin_capture(
        &self,
        _allow_bluetooth: bool,
    ) -> Result<Box<dyn AudioFrameSource>, CaptureError> {
        if self.once && self.played.swap(true, Ordering::SeqCst) {
            return Ok(Box::new(QuietSource {
                label: format!("quiet after wav:{}", self.file.display()),
            }));
        }
        let data = wav::read_file(&self.file)
            .map_err(|e| CaptureError::new(CaptureErrorKind::NoDevice, e.to_string()))?;
        let silence = |d: Duration| vec![0i16; pcm::seconds_to_samples(d.as_secs_f64())];
        let samples = [silence(self.lead), data.samples, silence(self.trail)].concat();
        Ok(Box::new(PacedSource {
            label: format!("wav:{}", self.file.display()),
            samples,
        }))
    }

    fn snapshot(&self) -> RouteSnapshot {
        RouteSnapshot {
            bluetooth_input_ids: Vec::new(),
            route_has_bluetooth: false,
            mic_permission: true,
        }
    }
}

/// Samples delivered in frames at the pace of a microphone.
struct PacedSource {
    label: String,
    samples: Vec<i16>,
}

impl AudioFrameSource for PacedSource {
    fn label(&self) -> String {
        self.label.clone()
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        let start = Instant::now();
        let mut facts = Facts::new();
        facts.insert("source".into(), Value::from(self.label.clone()));
        on_started(facts);
        let frame_ms = 1_000 * pcm::FRAME_SAMPLES as u64 / pcm::SAMPLE_RATE as u64;
        for (index, frame) in pcm::frames(&self.samples, self.samples.len()).enumerate() {
            if !is_active() {
                return Ok(());
            }
            let due = start + Duration::from_millis(index as u64 * frame_ms);
            if let Some(wait) = due.checked_duration_since(Instant::now()) {
                std::thread::sleep(wait);
            }
            on_frame(&frame);
        }
        Ok(())
    }
}

/// Silence at the pace of a microphone, until the capture stops.
struct QuietSource {
    label: String,
}

impl AudioFrameSource for QuietSource {
    fn label(&self) -> String {
        self.label.clone()
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        let start = Instant::now();
        let mut facts = Facts::new();
        facts.insert("source".into(), Value::from(self.label.clone()));
        on_started(facts);
        let frame = vec![0i16; pcm::FRAME_SAMPLES];
        let frame_ms = 1_000 * pcm::FRAME_SAMPLES as u64 / pcm::SAMPLE_RATE as u64;
        let mut index = 0u64;
        while is_active() {
            let due = start + Duration::from_millis(index * frame_ms);
            if let Some(wait) = due.checked_duration_since(Instant::now()) {
                std::thread::sleep(wait);
            }
            on_frame(&frame);
            index += 1;
        }
        Ok(())
    }
}

/// A sink with no device: it consumes what it is given at its rate, in real time, so the output reports a real end.
pub struct SilentSink {
    rate: u32,
    written: u64,
    playing_since: Option<(Instant, u64)>,
    /// Where a pause held the head.
    held: u64,
}

impl SilentSink {
    pub fn new(rate: u32) -> Self {
        Self {
            rate,
            written: 0,
            playing_since: None,
            held: 0,
        }
    }
}

impl PcmSink for SilentSink {
    fn sample_rate(&self) -> u32 {
        self.rate
    }

    fn play(&mut self) {
        if self.playing_since.is_none() {
            self.playing_since = Some((Instant::now(), self.head_position()));
        }
    }

    fn write(&mut self, samples: &[i16]) -> isize {
        self.written += samples.len() as u64;
        samples.len() as isize
    }

    fn head_position(&self) -> u64 {
        match self.playing_since {
            Some((since, from)) => {
                let played = since.elapsed().as_secs_f64() * self.rate as f64;
                (from + played as u64).min(self.written)
            }
            None => self.held,
        }
    }

    fn timestamp(&self) -> Option<PresentedFrame> {
        None
    }

    fn pause_and_flush(&mut self) {
        self.written = 0;
        self.playing_since = None;
        self.held = 0;
    }

    fn pause(&mut self) {
        self.held = self.head_position();
        self.playing_since = None;
    }

    fn resume(&mut self) {
        self.play();
    }

    fn release(&mut self) {
        self.pause_and_flush();
    }
}
