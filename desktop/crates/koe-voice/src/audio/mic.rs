//! The microphone through `cpal` (Android's `MicAudioSource`, the iPhone's `SharedAudioCapture`): the single owner
//! of the microphone in the app, delivering 16 kHz mono PCM 16-bit in frames of [`pcm::FRAME_SAMPLES`] to the thread
//! that calls [`AudioFrameSource::run`] (the capture thread). Whatever the device gives (44.1 or 48 kHz, stereo,
//! floats) is converted by [`FrameConverter`]; every frame is stamped with when it was heard (`cpal`'s capture
//! instant) and goes through the app's [`EchoCanceller`] before the pipeline sees it, so what the app's outputs play
//! is taken out (and the frames come [`EchoCanceller::DELAY_SAMPLES`] later). No gain is added.
//!
//! The pre-roll is not kept here: every frame goes to the pipeline, whose [`super::UtteranceSegmenter`] keeps the
//! last [`super::VadConfig::pre_speech_padding_sec`] in its ring, as on Android.
//!
//! Its failures are [`CaptureError`] codes: no device, permission denied, busy (another app, or another run of this
//! app: one owner), and after the start a lost device or a lost audio server. The route machine gets them through
//! [`CaptureErrorKind::route_event`].

use std::collections::VecDeque;
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use cpal::traits::{DeviceTrait, HostTrait, StreamTrait};

use super::convert::FrameConverter;
use super::echo::{note_shared_warm, shared_canceller, EchoCanceller, EchoReference};
use super::pcm;
use super::source::{AudioFrameSource, CaptureError, CaptureErrorKind, Facts, SourceError};
use crate::facts;
use crate::log::VoiceLog;
use crate::platform::{self, MicPermission};
use crate::time::monotonic_nanos;

/// What the microphone learns while it runs, from the capture thread.
pub trait MicListener: Send + Sync {
    /// The stream of the default input followed a new default device (`cpal`'s `DeviceChanged`): the route machine
    /// hears `InputDeviceChanged` from the device monitor; this is for the log.
    fn on_rerouted(&self) {}
}

struct NoListener;
impl MicListener for NoListener {}

/// Frames waiting for the capture thread; about one second. Older ones are dropped when the thread falls behind.
const QUEUE_FRAMES: usize = 32;
/// How often a waiting `run` looks at `is_active` when no frame comes.
const POLL: Duration = Duration::from_millis(100);
/// How often, in frames (about 30 s), a run logs what the echo canceller did, when it did anything.
const ECHO_LOG_FRAMES: u64 = 940;

static OWNER: Mutex<bool> = Mutex::new(false);

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The microphone held by one run; released when dropped.
struct Ownership;

impl Ownership {
    fn take() -> Result<Self, CaptureError> {
        let mut held = lock(&OWNER);
        if *held {
            return Err(CaptureError::new(
                CaptureErrorKind::Busy,
                "another capture run of this app holds the microphone",
            ));
        }
        *held = true;
        Ok(Ownership)
    }
}

impl Drop for Ownership {
    fn drop(&mut self) {
        *lock(&OWNER) = false;
    }
}

/// What the stream's callback hands to the capture thread.
#[derive(Default)]
struct Inbox {
    /// Each frame with when its last sample ends (monotonic nanoseconds, exclusive).
    frames: VecDeque<(Vec<i16>, i64)>,
    dropped: u64,
    error: Option<cpal::Error>,
    stopped: bool,
}

struct Shared {
    inbox: Mutex<Inbox>,
    arrived: Condvar,
}

impl Shared {
    /// The frames one callback completed; the last one ends `pending` samples (those of the next frame) before
    /// `heard_end`, the end of what the callback brought.
    fn push(&self, ready: &mut Vec<Vec<i16>>, heard_end: i64, pending: usize) {
        if ready.is_empty() {
            return;
        }
        let frame_nanos = (pcm::FRAME_SAMPLES as i64 * 1_000_000_000) / pcm::SAMPLE_RATE as i64;
        let last_end = heard_end - (pending as i64 * 1_000_000_000) / pcm::SAMPLE_RATE as i64;
        let count = ready.len() as i64;
        let mut inbox = lock(&self.inbox);
        for (i, frame) in ready.drain(..).enumerate() {
            if inbox.frames.len() == QUEUE_FRAMES {
                inbox.frames.pop_front();
                inbox.dropped += 1;
            }
            let end = last_end - (count - 1 - i as i64) * frame_nanos;
            inbox.frames.push_back((frame, end));
        }
        drop(inbox);
        self.arrived.notify_one();
    }

    fn fail(&self, error: cpal::Error) {
        lock(&self.inbox).error.get_or_insert(error);
        self.arrived.notify_one();
    }
}

/// The microphone: the system's default input, or the one chosen by its `cpal` id.
pub struct MicSource {
    preferred_input: Option<String>,
    log: Arc<dyn VoiceLog>,
    listener: Arc<dyn MicListener>,
    running: Mutex<Option<Arc<Shared>>>,
}

impl MicSource {
    /// `preferred_input`: a `cpal` device id (`DeviceSnapshot`'s), or `None` for the system's default input, which
    /// the stream then follows when it changes.
    pub fn new(preferred_input: Option<String>, log: Arc<dyn VoiceLog>) -> Self {
        Self {
            preferred_input,
            log,
            listener: Arc::new(NoListener),
            running: Mutex::new(None),
        }
    }

    pub fn with_listener(mut self, listener: Arc<dyn MicListener>) -> Self {
        self.listener = listener;
        self
    }

    fn device(&self, host: &cpal::Host) -> Result<cpal::Device, CaptureError> {
        let no_device = |detail: String| CaptureError::new(CaptureErrorKind::NoDevice, detail);
        match &self.preferred_input {
            Some(id) => {
                let parsed: cpal::DeviceId = id
                    .parse()
                    .map_err(|e: cpal::Error| no_device(format!("{id}: {e}")))?;
                host.device_by_id(&parsed)
                    .ok_or_else(|| no_device(format!("{id} is not connected")))
            }
            None => host
                .default_input_device()
                .ok_or_else(|| no_device("no input device".into())),
        }
    }

    fn open(&self, shared: &Arc<Shared>) -> Result<(cpal::Stream, Facts), CaptureError> {
        match platform::mic_permission() {
            MicPermission::Denied => {
                return Err(CaptureError::new(
                    CaptureErrorKind::PermissionDenied,
                    "the system denies the microphone",
                ))
            }
            MicPermission::Granted | MicPermission::Undetermined => {}
        }
        let host = cpal::default_host();
        let device = self.device(&host)?;
        let config = device.default_input_config().map_err(|e| start_error(&e))?;
        let rate = config.sample_rate();
        let channels = config.channels();
        let format = config.sample_format();
        let stream_config = config.config();
        let mut converter = FrameConverter::new(rate, channels);
        let errors = shared.clone();
        let on_error = move |e: cpal::Error| errors.fail(e);
        let frames = shared.clone();
        let mut ready: Vec<Vec<i16>> = Vec::new();
        // When the end of a callback's buffer was heard: its first frame at the capture instant, `cpal`'s stamp.
        let heard_end = move |info: &cpal::InputCallbackInfo, samples: usize| {
            let t = info.timestamp();
            let waited = t.callback.duration_since(t.capture).as_nanos() as i64;
            let span = (samples / channels as usize) as i64 * 1_000_000_000 / rate as i64;
            monotonic_nanos() - waited + span
        };
        let stream = match format {
            cpal::SampleFormat::F32 => device.build_input_stream::<f32, _, _>(
                stream_config,
                move |data, info| {
                    let end = heard_end(info, data.len());
                    converter.push_f32(data, &mut |f| ready.push(f.to_vec()));
                    frames.push(&mut ready, end, converter.pending_samples());
                },
                on_error,
                None,
            ),
            cpal::SampleFormat::I16 => device.build_input_stream::<i16, _, _>(
                stream_config,
                move |data, info| {
                    let end = heard_end(info, data.len());
                    converter.push_i16(data, &mut |f| ready.push(f.to_vec()));
                    frames.push(&mut ready, end, converter.pending_samples());
                },
                on_error,
                None,
            ),
            cpal::SampleFormat::I32 => {
                let mut floats = Vec::new();
                device.build_input_stream::<i32, _, _>(
                    stream_config,
                    move |data, info| {
                        let end = heard_end(info, data.len());
                        floats.clear();
                        floats.extend(data.iter().map(|&s| s as f32 / 2_147_483_648.0));
                        converter.push_f32(&floats, &mut |f| ready.push(f.to_vec()));
                        frames.push(&mut ready, end, converter.pending_samples());
                    },
                    on_error,
                    None,
                )
            }
            other => {
                return Err(CaptureError::new(
                    CaptureErrorKind::Failed,
                    format!("unsupported sample format {other:?}"),
                ))
            }
        }
        .map_err(|e| start_error(&e))?;
        stream.play().map_err(|e| start_error(&e))?;
        let id = device.id().map(|id| id.to_string()).unwrap_or_default();
        let name = device
            .description()
            .map(|d| d.name().to_string())
            .unwrap_or_default();
        let facts = facts![
            ("source", "cpal"),
            ("host", host.id().name()),
            ("device", id),
            ("device_name", name),
            ("preferred_input", self.preferred_input.clone()),
            ("device_sample_rate", rate),
            ("device_channels", channels),
            ("device_format", format!("{format:?}")),
            ("sample_rate", pcm::SAMPLE_RATE),
            ("frame_samples", pcm::FRAME_SAMPLES),
        ];
        Ok((stream, facts))
    }
}

/// A failure while opening: the codes the route machine tells apart.
fn start_error(e: &cpal::Error) -> CaptureError {
    use cpal::ErrorKind as K;
    let kind = match e.kind() {
        K::PermissionDenied => CaptureErrorKind::PermissionDenied,
        K::DeviceBusy => CaptureErrorKind::Busy,
        K::DeviceNotAvailable | K::HostUnavailable => CaptureErrorKind::NoDevice,
        _ => CaptureErrorKind::Failed,
    };
    CaptureError::new(kind, e.to_string())
}

/// A failure while running, or `None` when the stream goes on (an overrun, a reroute).
fn run_error(e: &cpal::Error) -> Option<CaptureError> {
    use cpal::ErrorKind as K;
    let kind = match e.kind() {
        K::DeviceChanged | K::Xrun | K::RealtimeDenied => return None,
        K::HostUnavailable => CaptureErrorKind::ServerLost,
        K::PermissionDenied => CaptureErrorKind::PermissionDenied,
        _ => CaptureErrorKind::DeviceLost,
    };
    Some(CaptureError::new(kind, e.to_string()))
}

impl AudioFrameSource for MicSource {
    fn label(&self) -> String {
        format!(
            "mic:{}",
            self.preferred_input.as_deref().unwrap_or("default")
        )
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        let _owner = Ownership::take()?;
        let shared = Arc::new(Shared {
            inbox: Mutex::new(Inbox::default()),
            arrived: Condvar::new(),
        });
        // A stop before this point is seen through `is_active`, which the loop checks before the first wait.
        *lock(&self.running) = Some(shared.clone());
        let result = self.read(&shared, is_active, on_started, on_frame);
        *lock(&self.running) = None;
        result
    }

    fn stop(&self) {
        if let Some(shared) = lock(&self.running).as_ref() {
            lock(&shared.inbox).stopped = true;
            shared.arrived.notify_all();
        }
    }
}

impl MicSource {
    fn read(
        &self,
        shared: &Arc<Shared>,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        let (stream, facts) = self.open(shared).inspect_err(|e| {
            self.log.log(
                "capture_error",
                facts![
                    ("code", e.kind.code()),
                    ("error", e.detail.clone()),
                    ("started", false)
                ],
            );
        })?;
        on_started(facts);
        let mut batch = Vec::new();
        let mut reported_drops = 0;
        let mut cleaned = vec![0i16; pcm::FRAME_SAMPLES];
        let mut frames_since_log = 0u64;
        loop {
            let error = {
                let mut inbox = lock(&shared.inbox);
                while inbox.frames.is_empty()
                    && inbox.error.is_none()
                    && !inbox.stopped
                    && is_active()
                {
                    inbox = shared
                        .arrived
                        .wait_timeout(inbox, POLL)
                        .unwrap_or_else(PoisonError::into_inner)
                        .0;
                }
                if inbox.stopped || !is_active() {
                    break;
                }
                if inbox.dropped > reported_drops {
                    self.log
                        .log("capture_overrun", facts![("dropped_frames", inbox.dropped)]);
                    reported_drops = inbox.dropped;
                }
                batch.extend(inbox.frames.drain(..));
                inbox.error.take()
            };
            if !batch.is_empty() {
                let mut canceller = lock(shared_canceller());
                for (frame, end) in batch.drain(..) {
                    canceller.process(&frame, end, EchoReference::shared(), &mut cleaned);
                    note_shared_warm(canceller.is_warm());
                    on_frame(&cleaned);
                    frames_since_log += 1;
                }
                if frames_since_log >= ECHO_LOG_FRAMES {
                    frames_since_log = 0;
                    self.log_echo(&mut canceller);
                }
            }
            if let Some(e) = error {
                match run_error(&e) {
                    None => {
                        if e.kind() == cpal::ErrorKind::DeviceChanged {
                            self.listener.on_rerouted();
                        }
                        self.log
                            .log("capture_notice", facts![("error", e.to_string())]);
                    }
                    Some(failure) => {
                        self.log.log(
                            "capture_error",
                            facts![
                                ("code", failure.kind.code()),
                                ("error", failure.detail.clone()),
                                ("started", true),
                            ],
                        );
                        drop(stream);
                        self.log_echo(&mut lock(shared_canceller()));
                        return Err(failure.into());
                    }
                }
            }
        }
        drop(stream);
        self.log_echo(&mut lock(shared_canceller()));
        Ok(())
    }

    /// What the echo canceller did since the last time, when it cancelled anything.
    fn log_echo(&self, canceller: &mut EchoCanceller) {
        let stats = canceller.take_stats();
        if stats.cancelled_frames == 0 {
            return;
        }
        self.log.log(
            "echo_cancelled",
            facts![
                ("cancelled_frames", stats.cancelled_frames),
                ("passed_frames", stats.passed_frames),
                ("erle_db", stats.erle_db.map(|v| (v * 10.0).round() / 10.0)),
                ("delay_ms", stats.delay_ms),
                // Barge-in is armed once the canceller has heard enough of Koe to have learned the room.
                ("warm", canceller.is_warm()),
            ],
        );
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::routes::RouteEvent;

    #[test]
    fn one_owner_at_a_time() {
        let first = Ownership::take().unwrap();
        let second = Ownership::take().err().unwrap();
        assert_eq!(CaptureErrorKind::Busy, second.kind);
        drop(first);
        assert!(Ownership::take().is_ok());
    }

    #[test]
    fn open_failures_keep_their_codes() {
        use cpal::ErrorKind as K;
        let kind = |k| start_error(&cpal::Error::new(k)).kind;
        assert_eq!(
            CaptureErrorKind::PermissionDenied,
            kind(K::PermissionDenied)
        );
        assert_eq!(CaptureErrorKind::Busy, kind(K::DeviceBusy));
        assert_eq!(CaptureErrorKind::NoDevice, kind(K::DeviceNotAvailable));
        assert_eq!(CaptureErrorKind::NoDevice, kind(K::HostUnavailable));
        assert_eq!(CaptureErrorKind::Failed, kind(K::UnsupportedConfig));
    }

    #[test]
    fn running_failures_end_the_run_unless_the_stream_goes_on() {
        use cpal::ErrorKind as K;
        let kind = |k| run_error(&cpal::Error::new(k)).map(|e| e.kind);
        assert_eq!(None, kind(K::Xrun));
        assert_eq!(None, kind(K::DeviceChanged));
        assert_eq!(
            Some(CaptureErrorKind::DeviceLost),
            kind(K::DeviceNotAvailable)
        );
        assert_eq!(
            Some(CaptureErrorKind::DeviceLost),
            kind(K::StreamInvalidated)
        );
        assert_eq!(Some(CaptureErrorKind::ServerLost), kind(K::HostUnavailable));
    }

    #[test]
    fn the_codes_become_the_route_machine_events() {
        assert_eq!(
            RouteEvent::StartFailed { mic_held: true },
            CaptureErrorKind::Busy.route_event(false)
        );
        assert_eq!(
            RouteEvent::StartFailed { mic_held: false },
            CaptureErrorKind::NoDevice.route_event(false)
        );
        assert_eq!(
            RouteEvent::StartFailed { mic_held: false },
            CaptureErrorKind::PermissionDenied.route_event(false)
        );
        assert_eq!(
            RouteEvent::MediaServicesReset,
            CaptureErrorKind::ServerLost.route_event(true)
        );
        assert_eq!(
            RouteEvent::InputDeviceDied,
            CaptureErrorKind::DeviceLost.route_event(true)
        );
    }
}
