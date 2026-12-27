//! The [`PcmSink`] of the desktop (Android's `AudioTrackSink`): a `cpal` output stream on the system's default
//! output device. The clips come at their own rate (the TTS's 22.05 or 24 kHz, the tones'); the device runs at its
//! own (usually 48 kHz, stereo), so the stream's callback reads the sink's ring at the clip's rate and converts it
//! (linear interpolation, the same sample on every channel). The head counts clip frames, so the output knows the
//! real end in the clip's terms, and every callback leaves a [`PresentedFrame`]: when its first frame will reach the
//! device, from `cpal`'s playback instant. What each callback plays also goes to [`EchoReference::shared`], stamped
//! with that instant, for the microphone's echo canceller.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use cpal::traits::{DeviceTrait, HostTrait, StreamTrait};

use super::echo::EchoReference;
use super::playback::{PcmSink, PresentedFrame};
use crate::time::monotonic_nanos;

/// The most written ahead of what sounds (what a «skip» throws away), as Android's track buffer.
const BUFFER_MS: u64 = 200;

struct Ring {
    samples: VecDeque<i16>,
    capacity: usize,
    /// Clip frames the device moved past since the last flush: the head.
    consumed: u64,
    playing: bool,
    /// Where the device is between `samples[0]` and `samples[1]`.
    phase: f64,
    /// Clip frames per device frame.
    step: f64,
    stamp: Option<PresentedFrame>,
}

fn lock(m: &Mutex<Ring>) -> MutexGuard<'_, Ring> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

impl Ring {
    /// Fills one device buffer of `channels` interleaved channels with `put(index, value)`; `delay_nanos`: how long
    /// until its first frame reaches the device. False when paused: the buffer stays as it came (silence).
    fn fill(
        &mut self,
        frames: usize,
        channels: usize,
        delay_nanos: i64,
        mut put: impl FnMut(usize, f32),
    ) -> bool {
        if !self.playing {
            return false; // The buffer comes pre-filled with silence.
        }
        self.stamp = Some(PresentedFrame {
            frame_position: self.consumed,
            nano_time: monotonic_nanos() + delay_nanos,
        });
        for frame in 0..frames {
            let Some(&a) = self.samples.front() else {
                break; // Underrun: silence, and the head waits.
            };
            let b = self.samples.get(1).copied().unwrap_or(a);
            let value = (a as f32 + (b as f32 - a as f32) * self.phase as f32) / 32768.0;
            for channel in 0..channels {
                put(frame * channels + channel, value);
            }
            self.phase += self.step;
            while self.phase >= 1.0 && !self.samples.is_empty() {
                self.samples.pop_front();
                self.consumed += 1;
                self.phase -= 1.0;
            }
            if self.samples.is_empty() {
                self.phase = 0.0;
            }
        }
        true
    }
}

/// One callback: the ring fills `data`, and what it played becomes the echo reference (the first channel; they all
/// carry the same sample).
fn feed<T: Copy>(
    ring: &Mutex<Ring>,
    data: &mut [T],
    channels: usize,
    device_rate: u32,
    delay_nanos: i64,
    to: impl Fn(f32) -> T,
    from: impl Fn(T) -> f32,
) {
    let first = monotonic_nanos() + delay_nanos;
    let played = lock(ring).fill(data.len() / channels, channels, delay_nanos, |i, v| {
        data[i] = to(v)
    });
    if played {
        EchoReference::shared().add(
            first,
            device_rate,
            data.iter().step_by(channels).map(|&v| from(v)),
        );
    }
}

/// See the module.
pub struct CpalSink {
    rate: u32,
    ring: Arc<Mutex<Ring>>,
    failed: Arc<AtomicBool>,
    stream: Option<cpal::Stream>,
    /// The default output when it was opened: another default makes it stale.
    device_id: Option<String>,
    route: String,
}

fn default_output_id(host: &cpal::Host) -> Option<String> {
    host.default_output_device()
        .and_then(|d| d.id().ok())
        .map(|id| id.to_string())
}

impl CpalSink {
    /// A paused stream on the default output for clips at `rate`.
    pub fn open(rate: u32) -> Result<Self, String> {
        if rate == 0 {
            return Err("sample rate 0".into());
        }
        let host = cpal::default_host();
        let device = host.default_output_device().ok_or("no output device")?;
        let config = device.default_output_config().map_err(|e| e.to_string())?;
        let device_rate = config.sample_rate();
        let channels = config.channels() as usize;
        let ring = Arc::new(Mutex::new(Ring {
            samples: VecDeque::new(),
            capacity: (rate as u64 * BUFFER_MS / 1000) as usize,
            consumed: 0,
            playing: false,
            phase: 0.0,
            step: rate as f64 / device_rate as f64,
            stamp: None,
        }));
        let failed = Arc::new(AtomicBool::new(false));
        let on_error = {
            let failed = failed.clone();
            move |e: cpal::Error| {
                use cpal::ErrorKind as K;
                if !matches!(e.kind(), K::DeviceChanged | K::Xrun | K::RealtimeDenied) {
                    failed.store(true, Ordering::SeqCst);
                }
            }
        };
        let delay = |info: &cpal::OutputCallbackInfo| {
            let t = info.timestamp();
            t.playback.duration_since(t.callback).as_nanos() as i64
        };
        let stream_config = config.config();
        let feeder = ring.clone();
        let stream = match config.sample_format() {
            cpal::SampleFormat::F32 => device.build_output_stream::<f32, _, _>(
                stream_config,
                move |data, info| {
                    feed(
                        &feeder,
                        data,
                        channels,
                        device_rate,
                        delay(info),
                        |v| v,
                        |v| v,
                    )
                },
                on_error,
                None,
            ),
            cpal::SampleFormat::I16 => device.build_output_stream::<i16, _, _>(
                stream_config,
                move |data, info| {
                    feed(
                        &feeder,
                        data,
                        channels,
                        device_rate,
                        delay(info),
                        |v| (v * 32767.0) as i16,
                        |v| v as f32 / 32768.0,
                    )
                },
                on_error,
                None,
            ),
            cpal::SampleFormat::I32 => device.build_output_stream::<i32, _, _>(
                stream_config,
                move |data, info| {
                    feed(
                        &feeder,
                        data,
                        channels,
                        device_rate,
                        delay(info),
                        |v| (v as f64 * 2_147_483_647.0) as i32,
                        |v| v as f32 / 2_147_483_648.0,
                    )
                },
                on_error,
                None,
            ),
            other => return Err(format!("unsupported sample format {other:?}")),
        }
        .map_err(|e| e.to_string())?;
        let name = device
            .description()
            .map(|d| d.name().to_string())
            .unwrap_or_default();
        Ok(Self {
            rate,
            ring,
            failed,
            stream: Some(stream),
            device_id: default_output_id(&host),
            route: format!("{name} ({device_rate} Hz, {channels} ch)"),
        })
    }
}

impl PcmSink for CpalSink {
    fn sample_rate(&self) -> u32 {
        self.rate
    }

    fn play(&mut self) {
        lock(&self.ring).playing = true;
        if let Some(stream) = &self.stream {
            if stream.play().is_err() {
                self.failed.store(true, Ordering::SeqCst);
            }
        }
    }

    fn write(&mut self, samples: &[i16]) -> isize {
        if self.failed.load(Ordering::SeqCst) || self.stream.is_none() {
            return -1;
        }
        let mut ring = lock(&self.ring);
        let room = ring.capacity.saturating_sub(ring.samples.len());
        let n = room.min(samples.len());
        ring.samples.extend(&samples[..n]);
        n as isize
    }

    fn head_position(&self) -> u64 {
        lock(&self.ring).consumed
    }

    fn timestamp(&self) -> Option<PresentedFrame> {
        lock(&self.ring).stamp
    }

    fn pause_and_flush(&mut self) {
        {
            let mut ring = lock(&self.ring);
            ring.playing = false;
            ring.samples.clear();
            ring.consumed = 0;
            ring.phase = 0.0;
            ring.stamp = None;
        }
        if let Some(stream) = &self.stream {
            let _ = stream.pause();
        }
    }

    fn pause(&mut self) {
        // The stream keeps running and plays silence; what was written stays in the ring.
        lock(&self.ring).playing = false;
    }

    fn resume(&mut self) {
        lock(&self.ring).playing = true;
    }

    fn is_stale(&self) -> bool {
        default_output_id(&cpal::default_host()) != self.device_id
    }

    fn describe_route(&self) -> Option<String> {
        Some(self.route.clone())
    }

    fn release(&mut self) {
        self.stream = None;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ring(rate: u32, device_rate: u32) -> Ring {
        Ring {
            samples: VecDeque::new(),
            capacity: 10_000,
            consumed: 0,
            playing: true,
            phase: 0.0,
            step: rate as f64 / device_rate as f64,
            stamp: None,
        }
    }

    fn fill(r: &mut Ring, frames: usize, channels: usize) -> Vec<f32> {
        let mut out = vec![0.0f32; frames * channels];
        r.fill(frames, channels, 0, |i, v| out[i] = v);
        out
    }

    #[test]
    fn the_head_counts_clip_frames_at_the_device_rate() {
        // 24 kHz on a 48 kHz device: each clip frame lasts two device frames.
        let mut r = ring(24_000, 48_000);
        r.samples.extend([1_000i16; 100]);
        fill(&mut r, 100, 2);
        assert_eq!(50, r.consumed);
        fill(&mut r, 100, 2);
        assert_eq!(100, r.consumed);
        assert!(r.samples.is_empty());
    }

    #[test]
    fn every_channel_gets_the_same_sample_and_an_underrun_is_silence() {
        let mut r = ring(48_000, 48_000);
        r.samples.extend([16_384i16; 3]);
        let out = fill(&mut r, 5, 2);
        assert_eq!(vec![0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.0, 0.0, 0.0, 0.0], out);
        assert_eq!(3, r.consumed);
    }

    #[test]
    fn a_paused_ring_plays_nothing_and_leaves_no_timestamp() {
        let mut r = ring(48_000, 48_000);
        r.playing = false;
        r.samples.extend([16_384i16; 3]);
        assert!(fill(&mut r, 3, 1).iter().all(|&v| v == 0.0));
        assert_eq!(0, r.consumed);
        assert_eq!(None, r.stamp);
    }

    #[test]
    fn each_buffer_stamps_its_first_frame() {
        let mut r = ring(16_000, 48_000);
        r.samples.extend([0i16; 300]);
        fill(&mut r, 300, 1);
        let before = monotonic_nanos();
        let mut out = [0.0f32; 30];
        r.fill(30, 1, 20_000_000, |i, v| out[i] = v);
        let stamp = r.stamp.unwrap();
        assert_eq!(100, stamp.frame_position);
        assert!(stamp.nano_time >= before + 20_000_000);
    }
}
