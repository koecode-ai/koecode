//! The WAV routes of the test bridge, with no Kotlin original: each capture plays the file between its silences, and
//! with `once` only the first one does; the later captures are silence until they stop.

use std::cell::Cell;
use std::path::Path;
use std::time::Duration;

use super::sherpa_services_test::test_wav;
use crate::audio::pcm;
use crate::engine::services::WavRoutes;
use crate::engine::CaptureRoutes;

const P02: &str = "p02_davefx.wav";

fn p02_path() -> std::path::PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../../android/app/src/androidTest/assets/voice")
        .join(P02)
}

/// The samples of one capture of `routes`, until it ends or `frames` frames came.
fn capture(routes: &WavRoutes, frames: usize) -> Vec<i16> {
    let source = routes.begin_capture(false).unwrap();
    let got = Cell::new(0usize);
    let mut samples = Vec::new();
    source
        .run(&|| got.get() < frames, &mut |_| {}, &mut |frame| {
            got.set(got.get() + 1);
            samples.extend_from_slice(frame);
        })
        .unwrap();
    samples
}

/// About a second of capture (the source is paced in real time): p02's speech starts within it.
const FRAMES: usize = 32;

#[test]
fn every_capture_plays_the_file_between_its_silences() {
    let wav = test_wav(P02);
    let routes = WavRoutes::new(p02_path(), Duration::ZERO, Duration::ZERO);
    for _ in 0..2 {
        let samples = capture(&routes, FRAMES);
        assert_eq!(samples.len(), FRAMES * pcm::FRAME_SAMPLES);
        assert_eq!(&samples[..], &wav[..samples.len()]);
        assert!(samples.iter().any(|&s| s != 0));
    }
}

#[test]
fn with_once_only_the_first_capture_plays_the_file_and_the_later_ones_are_silence_until_they_stop()
{
    let wav = test_wav(P02);
    let routes = WavRoutes::new(p02_path(), Duration::ZERO, Duration::ZERO).once();
    let first = capture(&routes, FRAMES);
    assert_eq!(&first[..], &wav[..first.len()]);
    assert!(first.iter().any(|&s| s != 0));

    for _ in 0..2 {
        let later = capture(&routes, FRAMES);
        assert_eq!(later.len(), FRAMES * pcm::FRAME_SAMPLES);
        assert!(later.iter().all(|&s| s == 0));
    }
}
