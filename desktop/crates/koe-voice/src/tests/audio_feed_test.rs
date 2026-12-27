//! `AudioFeedTest`: queued audio replaces a live source's frames, one for one, and then the source is heard again.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;

use crate::audio::pcm::FRAME_SAMPLES;
use crate::audio::{AudioFeed, AudioFrameSource, Facts, SourceError};

/// A microphone of `count` frames, each filled with its number.
struct CountingSource {
    count: i16,
    stopped: AtomicBool,
}

impl AudioFrameSource for CountingSource {
    fn label(&self) -> String {
        "mic:test".into()
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        let mut facts = Facts::new();
        facts.insert("source".into(), self.label().into());
        on_started(facts);
        for i in 1..=self.count {
            if !is_active() {
                return Ok(());
            }
            on_frame(&vec![i; FRAME_SAMPLES]);
        }
        Ok(())
    }

    fn stop(&self) {
        self.stopped.store(true, Ordering::SeqCst);
    }
}

#[test]
fn queued_frames_replace_the_sources_ones_until_they_run_out() {
    let feed = AudioFeed::new();
    feed.push(&vec![500; FRAME_SAMPLES + 10]);
    assert_eq!(2, feed.pending_frames());

    let mic = Arc::new(CountingSource {
        count: 4,
        stopped: AtomicBool::new(false),
    });
    let wrapped = feed.wrap(mic.clone());
    let mut heard: Vec<Vec<i16>> = Vec::new();
    let mut started = None;
    wrapped
        .run(&|| true, &mut |f| started = Some(f), &mut |frame| {
            heard.push(frame.to_vec())
        })
        .unwrap();

    let mut expected = Facts::new();
    expected.insert("source".into(), "mic:test".into());
    assert_eq!(Some(expected), started);
    assert_eq!("mic:test+feed", wrapped.label());
    assert_eq!(4, heard.len());
    assert!(heard[0].iter().all(|&s| s == 500));
    // The last queued frame is zero-padded.
    let padded: Vec<i16> = (0..FRAME_SAMPLES)
        .map(|i| if i < 10 { 500 } else { 0 })
        .collect();
    assert_eq!(padded, heard[1]);
    assert!(heard[2].iter().all(|&s| s == 3));
    assert!(heard[3].iter().all(|&s| s == 4));
    assert_eq!(0, feed.pending_frames());

    wrapped.stop();
    assert!(mic.stopped.load(Ordering::SeqCst));
}

#[test]
fn clear_drops_what_is_queued() {
    let feed = AudioFeed::new();
    feed.push(&vec![0; FRAME_SAMPLES * 3]);
    feed.clear();
    assert_eq!(0, feed.pending_frames());
}
