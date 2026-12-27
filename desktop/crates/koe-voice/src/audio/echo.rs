//! Echo cancellation: the microphone without what the app's own outputs play (Koe's voice, the tones), so Koe can
//! keep listening while it speaks.
//!
//! Two halves meet on the monotonic clock ([`crate::time::monotonic_nanos`]):
//! - [`EchoReference`]: every output stream adds the exact samples it hands the device, stamped with when they will
//!   sound (`cpal`'s playback instant), into 16 kHz bins; two outputs playing at once add up.
//! - [`EchoCanceller`]: every capture frame, stamped with when it was heard (`cpal`'s capture instant), goes through
//!   WebRTC's AEC3 (the `sonora` crate, pure Rust) with the reference of the same instants. The canceller only has to
//!   learn the room (the path from the speakers to the mic); the devices' latencies are already in the stamps.
//!
//! While nothing has played for [`EchoCanceller::TAIL_MS`] the frames pass untouched (no high-pass, no suppression):
//! dictation without Koe speaking sounds exactly as before. Either way every frame comes out
//! [`EchoCanceller::DELAY_SAMPLES`] later, since AEC3 works in 10 ms chunks and a frame is 32 ms.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{LazyLock, Mutex, MutexGuard, PoisonError};

use sonora::config::EchoCanceller as Aec3;
use sonora::{AudioProcessing, Config, StreamConfig};

use super::pcm;

/// Nanoseconds per sample at 16 kHz.
const NANOS_PER_SAMPLE: i64 = 1_000_000_000 / pcm::SAMPLE_RATE as i64;
/// The reference kept: 2.048 s of 16 kHz bins, far more than any output runs ahead or any capture lags.
const SLOTS: usize = 1 << 15;

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// What the app's outputs play, by when it sounds. See the module.
pub struct EchoReference {
    /// Bin `i % SLOTS` holds `(i, sum)`: the bin of 16 kHz sample `i` of the monotonic clock. A slot whose tag is
    /// another sample is silence.
    bins: Mutex<Vec<(i64, f32)>>,
}

impl Default for EchoReference {
    fn default() -> Self {
        Self::new()
    }
}

impl EchoReference {
    pub fn new() -> Self {
        Self {
            bins: Mutex::new(vec![(i64::MIN, 0.0); SLOTS]),
        }
    }

    /// The reference of the app's outputs and its microphone.
    pub fn shared() -> &'static EchoReference {
        static SHARED: LazyLock<EchoReference> = LazyLock::new(EchoReference::new);
        &SHARED
    }

    /// `samples` (mono, `rate` Hz, in [-1, 1]) sound from `first_nanos` on. Each 16 kHz bin gets the mean of the
    /// samples that fall in it (a box filter, so a 48 kHz output does not fold above 8 kHz).
    pub fn add(&self, first_nanos: i64, rate: u32, samples: impl IntoIterator<Item = f32>) {
        if rate == 0 {
            return;
        }
        let weight = pcm::SAMPLE_RATE as f32 / rate as f32;
        let mut bins = lock(&self.bins);
        for (k, value) in samples.into_iter().enumerate() {
            let nanos = first_nanos + (k as i64 * 1_000_000_000) / rate as i64;
            let index = nanos.div_euclid(NANOS_PER_SAMPLE);
            let slot = &mut bins[index.rem_euclid(SLOTS as i64) as usize];
            if slot.0 != index {
                *slot = (index, 0.0);
            }
            slot.1 += value * weight;
        }
    }

    /// The reference of the `out.len()` samples that end at `end_nanos` (exclusive). True when any of it sounded.
    pub fn read(&self, end_nanos: i64, out: &mut [f32]) -> bool {
        let end = end_nanos.div_euclid(NANOS_PER_SAMPLE);
        let start = end - out.len() as i64;
        let bins = lock(&self.bins);
        let mut sounded = false;
        for (k, value) in out.iter_mut().enumerate() {
            let index = start + k as i64;
            let slot = bins[index.rem_euclid(SLOTS as i64) as usize];
            *value = if slot.0 == index { slot.1 } else { 0.0 };
            sounded |= *value != 0.0;
        }
        sounded
    }
}

/// What the canceller did over a run, for the voice log.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct EchoStats {
    /// Frames that went through AEC3 (something had played in the last [`EchoCanceller::TAIL_MS`]).
    pub cancelled_frames: u64,
    /// Frames that passed untouched.
    pub passed_frames: u64,
    /// AEC3's echo return loss enhancement, in dB, when it has one.
    pub erle_db: Option<f64>,
    /// AEC3's estimate of the delay it still had to find, in ms (the stamps should leave it near
    /// [`EchoCanceller::REFERENCE_AHEAD_MS`] plus the room).
    pub delay_ms: Option<i32>,
}

/// The microphone without the echo of [`EchoReference`]. See the module.
pub struct EchoCanceller {
    aec: AudioProcessing,
    /// Capture samples not yet a whole 10 ms chunk.
    input: Vec<f32>,
    /// Cancelled (or passed) samples not yet handed out.
    output: VecDeque<i16>,
    reference: Vec<f32>,
    cleaned: Vec<f32>,
    render_out: Vec<f32>,
    /// When the reference last sounded.
    last_sound_nanos: Option<i64>,
    /// How much of our own audio it has cancelled so far, in ms: it learns the room meanwhile.
    heard_ms: u64,
    stats: EchoStats,
}

impl Default for EchoCanceller {
    fn default() -> Self {
        Self::new()
    }
}

impl EchoCanceller {
    /// AEC3's chunk: 10 ms.
    pub const CHUNK: usize = pcm::SAMPLE_RATE as usize / 100;
    /// How much later every frame comes out.
    pub const DELAY_SAMPLES: usize = Self::CHUNK;
    /// Each chunk goes with the reference of what sounds up to this much after it: AEC3 cancels only an echo whose
    /// reference came first, so a capture or an output stamped a little off must not turn the order around; it
    /// finds the rest of the delay itself. 25 ms is still written by then (an output writes its buffer before it
    /// sounds, the capture hands its frames over after they were heard). Measured with `koe-voice-study aec`: the
    /// echo goes (ERLE 25-27 dB) with the capture stamped from 20 ms too early to 10 ms too late; further off it
    /// does not.
    pub const REFERENCE_AHEAD_MS: i64 = 25;
    /// After the outputs fall silent the canceller keeps working this long: the room's tail, and the next clip.
    pub const TAIL_MS: i64 = 2_000;

    pub fn new() -> Self {
        let config = Config {
            echo_canceller: Some(Aec3::default()),
            ..Default::default()
        };
        let stream = StreamConfig::new(pcm::SAMPLE_RATE, 1);
        Self {
            aec: AudioProcessing::builder()
                .config(config)
                .capture_config(stream)
                .render_config(stream)
                .build(),
            input: Vec::with_capacity(pcm::FRAME_SAMPLES + Self::CHUNK),
            output: VecDeque::from(vec![0; Self::DELAY_SAMPLES]),
            reference: vec![0.0; Self::CHUNK],
            cleaned: vec![0.0; Self::CHUNK],
            render_out: vec![0.0; Self::CHUNK],
            last_sound_nanos: None,
            heard_ms: 0,
            stats: EchoStats::default(),
        }
    }

    /// One capture frame of [`pcm::FRAME_SAMPLES`] whose last sample ends at `end_nanos` (exclusive): writes the
    /// frame heard [`Self::DELAY_SAMPLES`] earlier, without the echo of what `reference` played, into `out`.
    pub fn process(
        &mut self,
        frame: &[i16],
        end_nanos: i64,
        reference: &EchoReference,
        out: &mut [i16],
    ) {
        debug_assert_eq!(frame.len(), out.len());
        let ahead = Self::REFERENCE_AHEAD_MS * 1_000_000;
        let mut cancelling = false;
        for (j, &sample) in frame.iter().enumerate() {
            self.input.push(sample as f32 / 32768.0);
            if self.input.len() < Self::CHUNK {
                continue;
            }
            let chunk_end = end_nanos - (frame.len() - 1 - j) as i64 * NANOS_PER_SAMPLE;
            if reference.read(chunk_end + ahead, &mut self.reference) {
                self.last_sound_nanos = Some(chunk_end);
                self.heard_ms += 10;
            }
            let active = self
                .last_sound_nanos
                .is_some_and(|t| chunk_end - t <= Self::TAIL_MS * 1_000_000);
            if active {
                cancelling = true;
                let _ = self
                    .aec
                    .process_render_f32(&[&self.reference], &mut [&mut self.render_out]);
                let _ = self.aec.set_stream_delay_ms(0);
                if self
                    .aec
                    .process_capture_f32(&[&self.input], &mut [&mut self.cleaned])
                    .is_err()
                {
                    self.cleaned.copy_from_slice(&self.input);
                }
                self.output.extend(self.cleaned.iter().map(|&s| to_i16(s)));
            } else {
                self.output.extend(self.input.iter().map(|&s| to_i16(s)));
            }
            self.input.clear();
        }
        for value in out.iter_mut() {
            *value = self.output.pop_front().unwrap_or(0);
        }
        if cancelling {
            self.stats.cancelled_frames += 1;
            let s = self.aec.statistics();
            self.stats.erle_db = s.echo_return_loss_enhancement.or(self.stats.erle_db);
            self.stats.delay_ms = s.delay_ms.or(self.stats.delay_ms);
        } else {
            self.stats.passed_frames += 1;
        }
    }

    /// How much of our own audio it has heard and cancelled, in ms.
    pub fn heard_ms(&self) -> u64 {
        self.heard_ms
    }

    /// Whether it heard enough of our own audio to have learned the room: before that, much of the echo comes
    /// through (in the bench, 9.8 runs of speech per minute of Koe over its first 8 s, 0.6 after 10 s).
    pub fn is_warm(&self) -> bool {
        self.heard_ms >= Self::WARM_MS
    }

    /// See [`EchoCanceller::is_warm`].
    pub const WARM_MS: u64 = 10_000;

    /// What it did since the last call (the counters start again; the estimates stay).
    pub fn take_stats(&mut self) -> EchoStats {
        let stats = self.stats;
        self.stats.cancelled_frames = 0;
        self.stats.passed_frames = 0;
        stats
    }
}

fn to_i16(sample: f32) -> i16 {
    (sample * 32768.0)
        .round()
        .clamp(i16::MIN as f32, i16::MAX as f32) as i16
}

static SHARED_WARM: AtomicBool = AtomicBool::new(false);

/// Whether [`shared_canceller`] is warm ([`EchoCanceller::is_warm`]), without its lock: the capture thread asks it
/// for every frame while it holds that lock.
pub fn shared_is_warm() -> bool {
    SHARED_WARM.load(Ordering::Relaxed)
}

/// The microphone tells whether [`shared_canceller`] is warm, after each batch of frames.
pub(crate) fn note_shared_warm(warm: bool) {
    SHARED_WARM.store(warm, Ordering::Relaxed);
}

/// The canceller of the app's microphone, kept from one capture run to the next so it does not learn the room again
/// each time listening starts.
pub fn shared_canceller() -> &'static Mutex<EchoCanceller> {
    static SHARED: LazyLock<Mutex<EchoCanceller>> =
        LazyLock::new(|| Mutex::new(EchoCanceller::new()));
    &SHARED
}

#[cfg(test)]
mod tests {
    use super::*;

    const N: i64 = NANOS_PER_SAMPLE;

    struct Lcg(u64);
    impl Lcg {
        fn next(&mut self) -> f32 {
            self.0 = self
                .0
                .wrapping_mul(6_364_136_223_846_793_005)
                .wrapping_add(1_442_695_040_888_963_407);
            ((self.0 >> 33) as f32 / (1u64 << 31) as f32) * 2.0 - 1.0
        }
    }

    /// Speech-like test audio at 16 kHz: noise in 300 ms bursts with 100 ms pauses, at `level`.
    fn bursts(seconds: f32, level: f32, seed: u64) -> Vec<f32> {
        let mut rng = Lcg(seed);
        (0..(seconds * 16_000.0) as usize)
            .map(|i| {
                if i % 6_400 < 4_800 {
                    rng.next() * level
                } else {
                    0.0
                }
            })
            .collect()
    }

    fn rms(x: &[i16]) -> f64 {
        (x.iter().map(|&s| (s as f64).powi(2)).sum::<f64>() / x.len().max(1) as f64).sqrt()
    }

    /// Runs `mic` through a canceller frame by frame, stamped from `t0` plus `stamp_error_ms`, while `far` plays
    /// from `t0` on: each of its frames reaches the reference a frame before it sounds, as an output writes ahead.
    fn cancel(mic: &[f32], far: &[f32], t0: i64, stamp_error_ms: i64) -> Vec<i16> {
        let reference = EchoReference::new();
        let mut canceller = EchoCanceller::new();
        let mut out = Vec::new();
        let mut frame_out = vec![0i16; pcm::FRAME_SAMPLES];
        let played = |k: usize| {
            let span = (k * pcm::FRAME_SAMPLES).min(far.len())
                ..((k + 1) * pcm::FRAME_SAMPLES).min(far.len());
            reference.add(
                t0 + span.start as i64 * N,
                16_000,
                far[span].iter().copied(),
            );
        };
        played(0);
        for (k, frame) in mic
            .as_chunks::<{ pcm::FRAME_SAMPLES }>()
            .0
            .iter()
            .enumerate()
        {
            played(k + 1);
            let pcm16: Vec<i16> = frame.iter().map(|&s| to_i16(s)).collect();
            let end = t0 + ((k + 1) * pcm::FRAME_SAMPLES) as i64 * N + stamp_error_ms * 1_000_000;
            canceller.process(&pcm16, end, &reference, &mut frame_out);
            out.extend_from_slice(&frame_out);
        }
        out
    }

    #[test]
    fn the_reference_is_found_by_when_it_sounds_and_two_outputs_add_up() {
        let reference = EchoReference::new();
        let t0 = 1_000_000_000;
        // 48 kHz: three samples per bin, averaged.
        reference.add(t0, 48_000, [0.3, 0.3, 0.3, 0.6, 0.6, 0.6]);
        // A tone at 16 kHz over the second bin.
        reference.add(t0 + N, 16_000, [0.1]);
        let mut out = [9.0f32; 4];
        assert!(reference.read(t0 + 3 * N, &mut out[..3]));
        assert!((out[0] - 0.3).abs() < 1e-6, "{out:?}");
        assert!((out[1] - 0.7).abs() < 1e-6, "{out:?}");
        assert_eq!(0.0, out[2]);
        assert!(!reference.read(t0 + 10 * N, &mut out));
        assert_eq!([0.0; 4], out);
    }

    #[test]
    fn a_reference_older_than_the_ring_is_silence() {
        let reference = EchoReference::new();
        reference.add(0, 16_000, [0.5]);
        let mut out = [0.0f32; 1];
        assert!(reference.read(N, &mut out));
        // The same slot, one turn of the ring later.
        assert!(!reference.read(N + SLOTS as i64 * N, &mut out));
    }

    #[test]
    fn with_nothing_played_the_frames_pass_untouched_a_chunk_later() {
        let mic: Vec<f32> = bursts(1.0, 0.2, 1);
        let out = cancel(&mic, &[], 5_000_000_000, 0);
        let expected: Vec<i16> = std::iter::repeat_n(0, EchoCanceller::DELAY_SAMPLES)
            .chain(mic.iter().map(|&s| to_i16(s)))
            .take(out.len())
            .collect();
        assert_eq!(expected, out);
    }

    /// Koe's voice through a room (40 ms away, with an echo of the wall) into the mic: after the first seconds the
    /// canceller takes most of it away, even with the capture stamped a little off.
    #[test]
    fn what_the_outputs_play_is_taken_out_of_the_microphone() {
        for stamp_error_ms in [0, 15, -40] {
            let t0 = 3_000_000_000;
            let far = bursts(8.0, 0.3, 7);
            let mut rng = Lcg(3);
            let (d, wall) = (640, 640 + 211);
            let mic: Vec<f32> = (0..far.len())
                .map(|i| {
                    let at = |k: usize| if i >= k { far[i - k] } else { 0.0 };
                    0.5 * at(d) + 0.2 * at(wall) + rng.next() * 0.0005
                })
                .collect();
            let out = cancel(&mic, &far, t0, stamp_error_ms);
            let late = 5 * 16_000..8 * 16_000 - pcm::FRAME_SAMPLES;
            let mic16: Vec<i16> = mic.iter().map(|&s| to_i16(s)).collect();
            let erle = 20.0 * (rms(&mic16[late.clone()]) / rms(&out[late]).max(1.0)).log10();
            assert!(
                erle > 20.0,
                "stamped {stamp_error_ms} ms off: ERLE {erle:.1} dB"
            );
        }
    }

    #[test]
    fn the_user_after_koe_falls_silent_comes_through() {
        let t0 = 3_000_000_000;
        let far = bursts(4.0, 0.3, 7);
        let user = bursts(2.0, 0.1, 11);
        // Koe for 4 s, then 2 s of quiet (the tail), then the user alone.
        let mic: Vec<f32> = (0..8 * 16_000)
            .map(|i| {
                let echo = if (640..far.len() + 640).contains(&i) {
                    0.5 * far[i - 640]
                } else {
                    0.0
                };
                let near = if i >= 6 * 16_000 {
                    user[i - 6 * 16_000]
                } else {
                    0.0
                };
                echo + near
            })
            .collect();
        let out = cancel(&mic, &far, t0, 0);
        let mic16: Vec<i16> = mic.iter().map(|&s| to_i16(s)).collect();
        let span = 6 * 16_000 + 1_000..8 * 16_000 - pcm::FRAME_SAMPLES;
        let shifted =
            span.start + EchoCanceller::DELAY_SAMPLES..span.end + EchoCanceller::DELAY_SAMPLES;
        assert_eq!(&mic16[span], &out[shifted]);
    }
}
