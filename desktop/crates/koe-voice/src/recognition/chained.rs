//! `core:voice` `recognition/ChainedDecode` (and `audio/ShortList`, here a `Vec<i16>`): a long utterance for a
//! recognizer that decodes whole clips (Parakeet), in pieces that follow each other.

use crate::audio::pcm;

/// A long utterance in pieces: [`ChainedDecode::write`] gives a piece once `piece_sec` of audio came in, cut at the
/// quietest `window_sec` of its last `search_sec` (a pause between words), so the recognizer decodes it while the
/// user keeps talking; [`ChainedDecode::rest`] gives what is left at the end. A dictation of minutes then costs one
/// short decode at its end, and no decode sees more than `piece_sec`. [`super::RecognitionResult::join`] puts the
/// pieces' results back together.
///
/// Not thread-safe: one session writes, then takes the rest.
pub struct ChainedDecode {
    piece_samples: usize,
    search_samples: usize,
    window_samples: usize,
    /// Kotlin's `ShortList`: the growable array of samples not given yet.
    buffer: Vec<i16>,
}

impl ChainedDecode {
    /// Under the ~30 s the model was trained on, and a decode of a second or two.
    pub const PIECE_SEC: f64 = 25.0;
    pub const SEARCH_SEC: f64 = 5.0;
    pub const WINDOW_SEC: f64 = 0.2;

    pub fn new(piece_sec: f64, search_sec: f64, window_sec: f64) -> Self {
        let piece_samples = pcm::seconds_to_samples(piece_sec);
        Self {
            piece_samples,
            search_samples: pcm::seconds_to_samples(search_sec).min(piece_samples),
            window_samples: pcm::seconds_to_samples(window_sec).max(1),
            buffer: Vec::with_capacity(piece_samples * 2),
        }
    }

    /// Takes `samples`; returns the pieces now complete, in order (usually none).
    pub fn write(&mut self, samples: &[i16]) -> Vec<Vec<i16>> {
        self.buffer.extend_from_slice(samples);
        let mut pieces = Vec::new();
        while self.buffer.len() >= self.piece_samples {
            let cut = self.quietest(self.piece_samples - self.search_samples, self.piece_samples);
            pieces.push(self.take_first(cut));
        }
        pieces
    }

    /// What came after the last piece (maybe nothing): the last piece.
    pub fn rest(&mut self) -> Vec<i16> {
        std::mem::take(&mut self.buffer)
    }

    /// `ShortList.takeFirst`: the first `count` samples, taken out; the rest moves to the front.
    fn take_first(&mut self, count: usize) -> Vec<i16> {
        self.buffer.drain(..count).collect()
    }

    /// Where the quietest window between `from` and `to` has its middle: the cut point.
    fn quietest(&self, from: usize, to: usize) -> usize {
        let square = |s: i16| i64::from(s) * i64::from(s);
        let mut best = to;
        let mut best_energy = i64::MAX;
        let mut energy = 0i64;
        for i in from..to {
            energy += square(self.buffer[i]);
            if i - from >= self.window_samples {
                energy -= square(self.buffer[i - self.window_samples]);
            }
            if i - from + 1 >= self.window_samples && energy < best_energy {
                best_energy = energy;
                best = i + 1 - self.window_samples / 2;
            }
        }
        best
    }
}

impl Default for ChainedDecode {
    fn default() -> Self {
        Self::new(Self::PIECE_SEC, Self::SEARCH_SEC, Self::WINDOW_SEC)
    }
}
