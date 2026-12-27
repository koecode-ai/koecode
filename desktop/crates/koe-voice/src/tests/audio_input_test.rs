//! `AudioInputTest`: the WAV reader, the pre-roll ring and the WAV source.

use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;

use crate::audio::pcm::{self, FRAME_SAMPLES, SAMPLE_RATE};
use crate::audio::{
    wav, AudioFrameSource, InputLevelMeter, PcmRingBuffer, SourceError, WavError, WavFileSource,
};

/// A WAV in a temporary folder of its own, removed with it.
struct TempWav {
    _dir: tempdir::TempDir,
    path: PathBuf,
}

mod tempdir {
    use std::path::{Path, PathBuf};
    use std::sync::atomic::{AtomicUsize, Ordering};

    /// A folder under the system's temporary one, removed on drop.
    pub struct TempDir(PathBuf);

    impl TempDir {
        pub fn new() -> Self {
            static NEXT: AtomicUsize = AtomicUsize::new(0);
            let path = std::env::temp_dir().join(format!(
                "koe-voice-{}-{}",
                std::process::id(),
                NEXT.fetch_add(1, Ordering::SeqCst)
            ));
            std::fs::create_dir_all(&path).unwrap();
            Self(path)
        }

        pub fn path(&self) -> &Path {
            &self.0
        }
    }

    impl Drop for TempDir {
        fn drop(&mut self) {
            let _ = std::fs::remove_dir_all(&self.0);
        }
    }
}

fn temp_wav(samples: &[i16], rate: u32) -> TempWav {
    let dir = tempdir::TempDir::new();
    let path = dir.path().join("koe.wav");
    wav::write_file(&path, samples, rate).unwrap();
    TempWav { _dir: dir, path }
}

fn run_source(
    source: &WavFileSource,
    is_active: &dyn Fn() -> bool,
    on_frame: &mut dyn FnMut(&[i16]),
) -> Result<(), SourceError> {
    source.run(is_active, &mut |_| {}, on_frame)
}

#[test]
fn wav_round_trip() {
    let samples: Vec<i16> = (0..1000).map(|i| (i * 7 - 3000) as i16).collect();
    let data = wav::read(&wav::encode(&samples, SAMPLE_RATE)).unwrap();
    assert_eq!(16_000, data.sample_rate);
    assert_eq!(1, data.channels);
    assert_eq!(samples, data.samples);
}

#[test]
fn wav_stereo_is_downmixed_and_extra_chunks_skipped() {
    let frames = 4u32;
    let capacity = 12 + 8 + 16 + 8 + 3 + 1 + 8 + frames * 4;
    let mut data = Vec::new();
    data.extend_from_slice(b"RIFF");
    data.extend_from_slice(&(capacity - 8).to_le_bytes());
    data.extend_from_slice(b"WAVE");
    data.extend_from_slice(b"fmt ");
    data.extend_from_slice(&16u32.to_le_bytes());
    data.extend_from_slice(&1u16.to_le_bytes());
    data.extend_from_slice(&2u16.to_le_bytes());
    data.extend_from_slice(&16_000u32.to_le_bytes());
    data.extend_from_slice(&64_000u32.to_le_bytes());
    data.extend_from_slice(&4u16.to_le_bytes());
    data.extend_from_slice(&16u16.to_le_bytes());
    // An odd chunk and its pad byte.
    data.extend_from_slice(b"LIST");
    data.extend_from_slice(&3u32.to_le_bytes());
    data.extend_from_slice(&[1, 2, 3, 0]);
    data.extend_from_slice(b"data");
    data.extend_from_slice(&(frames * 4).to_le_bytes());
    for _ in 0..frames {
        data.extend_from_slice(&100i16.to_le_bytes());
        data.extend_from_slice(&300i16.to_le_bytes());
    }
    assert_eq!(capacity as usize, data.len());
    let wav = wav::read(&data).unwrap();
    assert_eq!(vec![200i16; frames as usize], wav.samples);
}

#[test]
fn wav_rejects_non_pcm16() {
    let mut bytes = wav::encode(&[0; 10], SAMPLE_RATE);
    // Bits per sample.
    bytes[34..36].copy_from_slice(&8u16.to_le_bytes());
    assert!(matches!(wav::read(&bytes), Err(WavError::Format(_))));
}

#[test]
fn ring_buffer_keeps_the_newest_samples_in_order() {
    let mut ring = PcmRingBuffer::new(5);
    ring.write(&[1, 2, 3]);
    assert_eq!(vec![1, 2, 3], ring.snapshot());
    ring.write(&[4, 5, 6, 7]);
    assert_eq!(vec![3, 4, 5, 6, 7], ring.snapshot());
    ring.write(&[8, 9, 10, 11, 12, 13, 14]);
    assert_eq!(vec![10, 11, 12, 13, 14], ring.snapshot());
    ring.clear();
    assert_eq!(0, ring.snapshot().len());
}

#[test]
fn ring_buffer_without_capacity_is_always_empty() {
    let mut ring = PcmRingBuffer::new(0);
    ring.write(&[1, 2, 3]);
    assert_eq!(0, ring.snapshot().len());
}

#[test]
fn wav_source_delivers_fixed_frames_as_fast_as_possible() {
    let samples: Vec<i16> = (0..1200).map(|i| i as i16).collect();
    let file = temp_wav(&samples, SAMPLE_RATE);
    let slept = Arc::new(AtomicU64::new(0));
    let sleeps = slept.clone();
    let source = WavFileSource::new(&file.path)
        .speed(0.0)
        .trailing_silence_sec(0.064)
        .with_clock(
            Box::new(|| 0),
            Box::new(move |nanos| {
                sleeps.fetch_add(nanos, Ordering::SeqCst);
            }),
        );
    let mut frames: Vec<Vec<i16>> = Vec::new();
    run_source(&source, &|| true, &mut |f| frames.push(f.to_vec())).unwrap();
    // 1200 samples + 1024 of silence = 2224 → 5 frames of 512, the last zero-padded.
    assert_eq!(5, frames.len());
    assert!(frames.iter().all(|f| f.len() == FRAME_SAMPLES));
    assert_eq!(512, frames[1][0]);
    assert_eq!(0, frames[2][1200 - 1024]);
    assert_eq!(0, slept.load(Ordering::SeqCst));
}

#[test]
fn wav_source_paces_real_time_and_faster() {
    let one_second = vec![0i16; SAMPLE_RATE as usize];
    for speed in [1.0, 2.0] {
        let file = temp_wav(&one_second, SAMPLE_RATE);
        let clock = Arc::new(AtomicU64::new(0));
        let (read, sleep) = (clock.clone(), clock.clone());
        let source = WavFileSource::new(&file.path).speed(speed).with_clock(
            Box::new(move || read.load(Ordering::SeqCst)),
            Box::new(move |nanos| {
                sleep.fetch_add(nanos, Ordering::SeqCst);
            }),
        );
        run_source(&source, &|| true, &mut |_| {}).unwrap();
        let frames = (SAMPLE_RATE as f64 / FRAME_SAMPLES as f64).ceil();
        let expected = frames * FRAME_SAMPLES as f64 / SAMPLE_RATE as f64 / speed * 1e9;
        let got = clock.load(Ordering::SeqCst) as f64;
        assert!(
            (expected - got).abs() <= 1e6,
            "speed {speed}: {got} vs {expected}"
        );
    }
}

#[test]
fn wav_source_stops_when_inactive_and_rejects_other_rates() {
    let file = temp_wav(&[0; 16_000], SAMPLE_RATE);
    let count = std::cell::Cell::new(0);
    WavFileSource::new(&file.path)
        .run(&|| count.get() < 3, &mut |_| {}, &mut |_| {
            count.set(count.get() + 1)
        })
        .unwrap();
    assert_eq!(3, count.get());
    let wrong_rate = temp_wav(&[0; 100], 44_100);
    let result = run_source(&WavFileSource::new(&wrong_rate.path), &|| true, &mut |_| {});
    assert!(matches!(result, Err(SourceError::Wav(WavError::Format(_)))));
}

#[test]
fn samples_are_floats_in_range() {
    assert_eq!(
        vec![-1.0f32, 0.0, 0.5],
        pcm::to_floats(&[i16::MIN, 0, 16_384])
    );
}

/// Not in Android's class: the source's label and facts, and the level meter's pace and scale.
#[test]
fn the_wav_source_tells_its_facts_and_the_meter_its_level() {
    let file = temp_wav(&[0; 1600], SAMPLE_RATE);
    let source = WavFileSource::new(&file.path).trailing_silence_sec(0.5);
    assert_eq!("wav:koe.wav", source.label());
    let mut facts = None;
    source
        .run(&|| true, &mut |f| facts = Some(f), &mut |_| {})
        .unwrap();
    let facts = facts.unwrap();
    assert_eq!(Some(100), facts["audio_ms"].as_i64());
    assert_eq!(Some(500), facts["trailing_silence_ms"].as_i64());

    let levels = Arc::new(std::sync::Mutex::new(Vec::new()));
    let told = levels.clone();
    let mut meter = InputLevelMeter::new(move |level| told.lock().unwrap().push(level));
    let loud = vec![i16::MAX; FRAME_SAMPLES];
    let quiet = vec![10i16; FRAME_SAMPLES];
    meter.note(&quiet, 0);
    meter.note(&loud, 50);
    meter.note(&quiet, 100);
    meter.note(&quiet, 150);
    meter.note(&quiet, 200);
    let levels = levels.lock().unwrap().clone();
    // At 100 ms the loudest frame since 0 ms; at 200 ms the quiet ones, near the floor.
    assert_eq!(2, levels.len());
    assert!((levels[0] - 1.0).abs() < 1e-6);
    assert!(levels[1] < 0.1);
    assert_eq!(0.0, InputLevelMeter::level(0.0));
    assert_eq!(0.0, InputLevelMeter::rms(&[]));
}
