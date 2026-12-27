//! `core:voice` `audio/AudioFeed`.

use std::collections::VecDeque;
use std::sync::{Arc, Mutex};

use super::pcm;
use super::source::{AudioFrameSource, Facts, SourceError};

/// Audio pushed into a live capture in place of the microphone's: a test dictates a WAV into voice mode this way.
/// The microphone keeps running, and each of its frames is replaced by the next queued one while there are any, so
/// the WAV sounds in real time and the route, the capture and its release are the real ones.
#[derive(Clone, Default)]
pub struct AudioFeed {
    frames: Arc<Mutex<VecDeque<Vec<i16>>>>,
}

impl AudioFeed {
    pub fn new() -> Self {
        Self::default()
    }

    fn queue(&self) -> std::sync::MutexGuard<'_, VecDeque<Vec<i16>>> {
        self.frames.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// Frames still to be delivered.
    pub fn pending_frames(&self) -> usize {
        self.queue().len()
    }

    /// Queues `samples` (16 kHz mono) after what is still queued, in frames of [`pcm::FRAME_SAMPLES`] (the last
    /// zero-padded).
    pub fn push(&self, samples: &[i16]) {
        self.queue().extend(pcm::frames(samples, samples.len()));
    }

    /// Drops what is still queued.
    pub fn clear(&self) {
        self.queue().clear();
    }

    fn poll(&self) -> Option<Vec<i16>> {
        self.queue().pop_front()
    }

    /// `source`, its frames replaced by the queued ones while there are any.
    pub fn wrap(&self, source: Arc<dyn AudioFrameSource>) -> FedSource {
        FedSource {
            feed: self.clone(),
            source,
        }
    }
}

/// A source whose frames an [`AudioFeed`] replaces while it has any.
pub struct FedSource {
    feed: AudioFeed,
    source: Arc<dyn AudioFrameSource>,
}

impl AudioFrameSource for FedSource {
    fn label(&self) -> String {
        format!("{}+feed", self.source.label())
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        self.source
            .run(is_active, on_started, &mut |frame| match self.feed.poll() {
                Some(queued) => on_frame(&queued),
                None => on_frame(frame),
            })
    }

    fn stop(&self) {
        self.source.stop();
    }
}
