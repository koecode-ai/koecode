//! What the microphone gives, turned into what the pipeline takes: a device runs at 44.1 or 48 kHz, often
//! in stereo and in floats; the VAD and the recognizer take 16 kHz mono PCM 16-bit in frames of
//! [`pcm::FRAME_SAMPLES`]. Android asks `AudioRecord` for 16 kHz and the platform converts; `cpal` gives the
//! device's format, so the capture converts here. Pure: the tests feed it buffers.

use super::pcm;

/// Interleaved samples of any rate and channel count → 16 kHz mono PCM 16-bit, cut in frames of
/// [`pcm::FRAME_SAMPLES`]. The channels are averaged. A faster device (the usual case) is decimated by averaging each
/// output sample's window of input, which also keeps what is above 8 kHz from folding into the speech band; a slower
/// one is interpolated linearly. The phase is carried from one buffer to the next, so a buffer edge never clicks. No
/// echo cancellation, no gain: what the mic hears, as the iPhone's capture.
#[derive(Debug)]
pub struct FrameConverter {
    channels: usize,
    /// Input frames per output sample.
    step: f64,
    /// Upsampling: where the next output sample falls, in input frames from `previous`. Decimating: how much of the
    /// current output window `sum` already covers, in input frames.
    position: f64,
    /// Decimating: the weighted input of the current output window.
    sum: f64,
    /// The last mono input frame of the previous buffer, the left point of the interpolation.
    previous: Option<f32>,
    /// Output samples not yet a whole frame.
    pending: Vec<i16>,
}

impl FrameConverter {
    /// A converter of `sample_rate` Hz with `channels` interleaved channels. Panics on 0 for either.
    pub fn new(sample_rate: u32, channels: u16) -> Self {
        assert!(
            sample_rate > 0 && channels > 0,
            "{sample_rate} Hz, {channels} channels"
        );
        Self {
            channels: channels as usize,
            step: sample_rate as f64 / pcm::SAMPLE_RATE as f64,
            position: 0.0,
            sum: 0.0,
            previous: None,
            pending: Vec::with_capacity(pcm::FRAME_SAMPLES * 2),
        }
    }

    /// Converts `interleaved` floats in [-1, 1] and calls `on_frame` with each whole frame it completes.
    pub fn push_f32(&mut self, interleaved: &[f32], on_frame: &mut dyn FnMut(&[i16])) {
        let channels = self.channels;
        let mono = interleaved
            .chunks_exact(channels)
            .map(|frame| frame.iter().sum::<f32>() / channels as f32);
        self.push_mono(mono, on_frame);
    }

    /// Converts `interleaved` PCM 16-bit and calls `on_frame` with each whole frame it completes.
    pub fn push_i16(&mut self, interleaved: &[i16], on_frame: &mut dyn FnMut(&[i16])) {
        let channels = self.channels;
        let mono = interleaved
            .chunks_exact(channels)
            .map(|frame| frame.iter().map(|&s| s as f32 / 32768.0).sum::<f32>() / channels as f32);
        self.push_mono(mono, on_frame);
    }

    /// Output samples waiting for the rest of their frame.
    pub fn pending_samples(&self) -> usize {
        self.pending.len()
    }

    /// Forgets the partial frame and the interpolation's state (a new capture run).
    pub fn reset(&mut self) {
        self.position = 0.0;
        self.sum = 0.0;
        self.previous = None;
        self.pending.clear();
    }

    fn push_mono(&mut self, mono: impl Iterator<Item = f32>, on_frame: &mut dyn FnMut(&[i16])) {
        if self.step >= 1.0 {
            self.decimate(mono, on_frame);
        } else {
            self.interpolate(mono, on_frame);
        }
    }

    /// Each output sample is the mean of the `step` input frames of its window; a frame across two windows is split.
    fn decimate(&mut self, mono: impl Iterator<Item = f32>, on_frame: &mut dyn FnMut(&[i16])) {
        for x in mono {
            let mut left = 1.0;
            while self.position + left >= self.step {
                let take = self.step - self.position;
                self.sum += x as f64 * take;
                let mean = (self.sum / self.step) as f32;
                self.emit(mean, on_frame);
                self.sum = 0.0;
                self.position = 0.0;
                left -= take;
            }
            self.sum += x as f64 * left;
            self.position += left;
        }
    }

    fn interpolate(&mut self, mono: impl Iterator<Item = f32>, on_frame: &mut dyn FnMut(&[i16])) {
        for current in mono {
            let Some(previous) = self.previous else {
                // The first input frame of the run: the first output sample is exactly it.
                self.previous = Some(current);
                self.emit(current, on_frame);
                self.position = self.step;
                continue;
            };
            // Output samples that fall between `previous` (0) and `current` (1).
            while self.position <= 1.0 {
                let t = self.position as f32;
                self.emit(previous + (current - previous) * t, on_frame);
                self.position += self.step;
            }
            self.position -= 1.0;
            self.previous = Some(current);
        }
    }

    fn emit(&mut self, sample: f32, on_frame: &mut dyn FnMut(&[i16])) {
        let scaled = (sample * 32768.0)
            .round()
            .clamp(i16::MIN as f32, i16::MAX as f32);
        self.pending.push(scaled as i16);
        if self.pending.len() == pcm::FRAME_SAMPLES {
            on_frame(&self.pending);
            self.pending.clear();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn collect(converter: &mut FrameConverter, input: &[f32]) -> Vec<Vec<i16>> {
        let mut frames = Vec::new();
        converter.push_f32(input, &mut |f| frames.push(f.to_vec()));
        frames
    }

    #[test]
    fn sixteen_khz_mono_passes_through_in_frames_of_512() {
        let mut c = FrameConverter::new(16_000, 1);
        let input: Vec<f32> = (0..1_100).map(|i| (i % 100) as f32 / 1000.0).collect();
        let frames = collect(&mut c, &input);
        assert_eq!(2, frames.len());
        assert!(frames.iter().all(|f| f.len() == pcm::FRAME_SAMPLES));
        assert_eq!(1_100 - 1_024, c.pending_samples());
        let expected: Vec<i16> = input[..512]
            .iter()
            .map(|s| (s * 32768.0).round() as i16)
            .collect();
        assert_eq!(expected, frames[0]);
    }

    #[test]
    fn forty_eight_khz_stereo_becomes_a_third_of_the_samples_in_mono() {
        let mut c = FrameConverter::new(48_000, 2);
        // One second: left at 0.5, right at 0.0 → mono 0.25.
        let input: Vec<f32> = (0..48_000).flat_map(|_| [0.5f32, 0.0]).collect();
        let frames = collect(&mut c, &input);
        let total = frames.len() * pcm::FRAME_SAMPLES + c.pending_samples();
        assert_eq!(16_000, total);
        assert!(frames.iter().flatten().all(|&s| s == 8_192));
    }

    #[test]
    fn forty_four_one_khz_keeps_the_duration_across_buffers() {
        let mut c = FrameConverter::new(44_100, 1);
        let mut out = 0usize;
        // Two seconds in buffers of 441 frames (10 ms), as a device would deliver them.
        for _ in 0..200 {
            c.push_f32(&[0.1f32; 441], &mut |f| out += f.len());
        }
        let total = out + c.pending_samples();
        assert!((31_999..=32_001).contains(&total), "{total}");
    }

    #[test]
    fn a_sine_survives_the_conversion_without_clicks_at_buffer_edges() {
        let mut c = FrameConverter::new(48_000, 1);
        let tone: Vec<f32> = (0..48_000)
            .map(|i| (2.0 * std::f32::consts::PI * 440.0 * i as f32 / 48_000.0).sin() * 0.5)
            .collect();
        let mut samples = Vec::new();
        for chunk in tone.chunks(480) {
            c.push_f32(chunk, &mut |f| samples.extend_from_slice(f));
        }
        // 440 Hz at 16 kHz moves at most 2π·440/16000·0.5 ≈ 0.086 of full scale per sample.
        let max_jump = samples
            .windows(2)
            .map(|w| (w[1] as i32 - w[0] as i32).abs())
            .max()
            .unwrap();
        assert!(max_jump < 3_000, "{max_jump}");
    }

    #[test]
    fn eight_khz_is_interpolated_to_twice_the_samples() {
        let mut c = FrameConverter::new(8_000, 1);
        let mut out = Vec::new();
        let ramp: Vec<f32> = (0..1_024).map(|i| i as f32 / 4_096.0).collect();
        c.push_f32(&ramp, &mut |f| out.extend_from_slice(f));
        let total = out.len() + c.pending_samples();
        assert!((2_046..=2_048).contains(&total), "{total}");
        // Halfway between two input samples.
        assert_eq!(((0.5f32 / 4_096.0) * 32768.0).round() as i16, out[1]);
    }

    #[test]
    fn pcm16_input_and_clipping() {
        let mut c = FrameConverter::new(16_000, 2);
        let mut frames = Vec::new();
        let input: Vec<i16> = (0..512).flat_map(|_| [i16::MAX, i16::MAX]).collect();
        c.push_i16(&input, &mut |f| frames.push(f.to_vec()));
        assert_eq!(1, frames.len());
        assert!(frames[0].iter().all(|&s| s == i16::MAX));
        let mut loud = FrameConverter::new(16_000, 1);
        let mut out = Vec::new();
        loud.push_f32(&[2.0f32; 512], &mut |f| out.extend_from_slice(f));
        assert!(out.iter().all(|&s| s == i16::MAX));
    }

    #[test]
    fn reset_drops_the_partial_frame() {
        let mut c = FrameConverter::new(16_000, 1);
        collect(&mut c, &[0.1; 100]);
        assert_eq!(100, c.pending_samples());
        c.reset();
        assert_eq!(0, c.pending_samples());
    }
}
