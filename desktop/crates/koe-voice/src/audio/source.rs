//! One input of the voice pipeline (`core:voice` `audio/AudioFrameSource` and `WavFileSource`): 16 kHz mono PCM
//! 16-bit in frames of [`pcm::FRAME_SAMPLES`]. The microphone and a WAV file feed exactly the same
//! pipeline.

use std::fmt;
use std::path::PathBuf;

use super::pcm;
use super::wav::{self, WavError};

/// Facts worth logging (buffer sizes, routed device, the file…): Kotlin's `Map<String, Any?>`.
pub type Facts = serde_json::Map<String, serde_json::Value>;

/// Why a source could not deliver audio.
#[derive(Debug)]
pub enum SourceError {
    /// A WAV file that cannot be read, or not at 16 kHz.
    Wav(WavError),
    /// The microphone could not start, or stopped delivering: a code the route machine tells apart.
    Capture(CaptureError),
    /// Any other failure of the input, with its detail.
    Failed(String),
}

/// Why the microphone could not start or stopped delivering (Android's `CaptureException.Kind`, plus the desktop's
/// own codes). Codes only: `@koe/voice` turns them into localized texts.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum CaptureErrorKind {
    /// There is no input device (Linux without a microphone, ALSA without a card).
    NoDevice,
    /// The system denies the microphone (macOS privacy settings; on Linux, a device the user may not open).
    PermissionDenied,
    /// Another app holds the microphone, or another capture run of this app does: `StartFailed(micHeld)`, no retries.
    Busy,
    /// The input went away while capturing (unplugged, its stream invalidated).
    DeviceLost,
    /// The audio server went away under the capture (Android's `DeadObject`): `MediaServicesReset`.
    ServerLost,
    /// Any other failure.
    Failed,
}

impl CaptureErrorKind {
    /// The code, for the logs and for `@koe/voice` (`no_device`, `permission_denied`, `busy`…).
    pub fn code(self) -> &'static str {
        match self {
            CaptureErrorKind::NoDevice => "no_device",
            CaptureErrorKind::PermissionDenied => "permission_denied",
            CaptureErrorKind::Busy => "busy",
            CaptureErrorKind::DeviceLost => "device_lost",
            CaptureErrorKind::ServerLost => "server_lost",
            CaptureErrorKind::Failed => "failed",
        }
    }

    /// What the route machine hears (Android's `AudioCapture.run`): before the first frame, `StartFailed(micHeld)`
    /// (held only for [`CaptureErrorKind::Busy`]); after it, `MediaServicesReset` for a lost server and
    /// `InputDeviceDied` otherwise.
    pub fn route_event(self, started: bool) -> crate::routes::RouteEvent {
        use crate::routes::RouteEvent;
        match (started, self) {
            (false, kind) => RouteEvent::StartFailed {
                mic_held: kind == CaptureErrorKind::Busy,
            },
            (true, CaptureErrorKind::ServerLost) => RouteEvent::MediaServicesReset,
            (true, _) => RouteEvent::InputDeviceDied,
        }
    }
}

/// A failure of the microphone: its code and a detail for the logs.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CaptureError {
    pub kind: CaptureErrorKind,
    pub detail: String,
}

impl CaptureError {
    pub fn new(kind: CaptureErrorKind, detail: impl Into<String>) -> Self {
        Self {
            kind,
            detail: detail.into(),
        }
    }
}

impl fmt::Display for CaptureError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}: {}", self.kind.code(), self.detail)
    }
}

impl From<CaptureError> for SourceError {
    fn from(e: CaptureError) -> Self {
        SourceError::Capture(e)
    }
}

impl fmt::Display for SourceError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            SourceError::Wav(e) => write!(f, "{e}"),
            SourceError::Capture(e) => write!(f, "{e}"),
            SourceError::Failed(detail) => f.write_str(detail),
        }
    }
}

impl std::error::Error for SourceError {}

impl From<WavError> for SourceError {
    fn from(e: WavError) -> Self {
        SourceError::Wav(e)
    }
}

/// One input of the voice pipeline.
pub trait AudioFrameSource: Send + Sync {
    /// Short label for the event log (`mic:default`, `wav:p02_davefx.wav`).
    fn label(&self) -> String;

    /// Blocks the calling thread (the capture thread), delivering frames until the input ends or `is_active` turns
    /// false. `on_started` receives facts worth logging.
    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError>;

    /// Called from another thread once `run`'s `is_active` turned false: unblocks a `run` stuck waiting for input,
    /// so the capture thread is free for the next run. A source that never blocks for long does nothing.
    fn stop(&self) {}
}

/// The clock of a [`WavFileSource`]: monotonic nanoseconds.
pub type NanoTime = Box<dyn Fn() -> u64 + Send + Sync>;
/// How a [`WavFileSource`] sleeps, in nanoseconds.
pub type SleepNanos = Box<dyn Fn(u64) + Send + Sync>;

/// Reads a WAV file. `speed`: 0 = as fast as possible, 1 = real time, 2 = twice real time. `trailing_silence_sec` of
/// zeros are appended so the last grace period can expire naturally. Clock and sleep are injectable for tests.
pub struct WavFileSource {
    file: PathBuf,
    speed: f64,
    trailing_silence_sec: f64,
    nano_time: NanoTime,
    sleep_nanos: SleepNanos,
}

impl WavFileSource {
    /// `file` read as fast as possible, without trailing silence, on the real clock.
    pub fn new(file: impl Into<PathBuf>) -> Self {
        let origin = std::time::Instant::now();
        Self {
            file: file.into(),
            speed: 0.0,
            trailing_silence_sec: 0.0,
            nano_time: Box::new(move || origin.elapsed().as_nanos() as u64),
            sleep_nanos: Box::new(|nanos| {
                std::thread::sleep(std::time::Duration::from_nanos(nanos))
            }),
        }
    }

    pub fn speed(mut self, speed: f64) -> Self {
        self.speed = speed;
        self
    }

    pub fn trailing_silence_sec(mut self, seconds: f64) -> Self {
        self.trailing_silence_sec = seconds;
        self
    }

    /// Replaces the clock and the sleep (the tests).
    pub fn with_clock(mut self, nano_time: NanoTime, sleep_nanos: SleepNanos) -> Self {
        self.nano_time = nano_time;
        self.sleep_nanos = sleep_nanos;
        self
    }

    fn file_name(&self) -> String {
        self.file
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_default()
    }
}

impl AudioFrameSource for WavFileSource {
    fn label(&self) -> String {
        format!("wav:{}", self.file_name())
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        let wav = wav::read_file(&self.file)?;
        if wav.sample_rate != pcm::SAMPLE_RATE {
            return Err(WavError::Format(format!(
                "need {} Hz, got {} Hz ({})",
                pcm::SAMPLE_RATE,
                wav.sample_rate,
                self.file_name()
            ))
            .into());
        }
        let silence = pcm::seconds_to_samples(self.trailing_silence_sec);
        let total = wav.samples.len() + silence;
        let mut facts = Facts::new();
        let path = std::path::absolute(&self.file).unwrap_or_else(|_| self.file.clone());
        facts.insert("file".into(), path.to_string_lossy().into_owned().into());
        facts.insert("audio_ms".into(), wav.duration_ms().into());
        facts.insert("speed".into(), self.speed.into());
        facts.insert(
            "trailing_silence_ms".into(),
            pcm::samples_to_ms(silence as i64).into(),
        );
        on_started(facts);
        let frame_nanos = pcm::FRAME_SAMPLES as u64 * 1_000_000_000 / pcm::SAMPLE_RATE as u64;
        let t0 = (self.nano_time)();
        let mut frames = 0u64;
        for frame in pcm::frames(&wav.samples, total) {
            if !is_active() {
                break;
            }
            frames += 1;
            if self.speed > 0.0 {
                let due = t0 + ((frames * frame_nanos) as f64 / self.speed) as u64;
                let now = (self.nano_time)();
                if due > now {
                    (self.sleep_nanos)(due - now);
                }
            }
            on_frame(&frame);
        }
        Ok(())
    }
}
