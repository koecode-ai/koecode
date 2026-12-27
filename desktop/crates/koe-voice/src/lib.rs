//! `koe-voice`: the local voice of the desktop app, everything that goes frame by frame.
//!
//! Capture and playback with `cpal`, Silero VAD, Parakeet (the only recognizer) and the TTS, all through
//! `sherpa-onnx`, plus the models they need. The voice and audio-route machines live in TypeScript (`@koe/voice`):
//! only events, levels and finished utterances cross to that side.
//!
//! - [`audio`]: the format, WAV files, the sources, the VAD's tuning and the segmenter, the outputs' contract and
//!   the gate that keeps the app from hearing itself.
//! - [`speech`]: the sentences, the synthesizer's contract and the TTS queue; [`tone`]: the feedback tones.
//! - [`recognition`]: the recognizer's contract and the rule that picks one.
//! - [`sherpa`]: the real services over `sherpa-onnx`: Silero, Parakeet and the TTS.
//! - [`routes`] and [`platform`]: the producers of the route machine's events (devices, sleep) and the
//!   microphone's permission. [`log`]: where the services write their events.
//! - [`time`] and [`locale`]: the voice clock, the executors and the language.
//! - [`catalog`]: the models and voices, each with its URL, size and SHA-256 pinned, and its license; [`models`]:
//!   their download, check, install and state on disk, the catalog the settings show, and Silero inside the app.
//! - [`phonemes`]: text to phonemes with espeak-ng, for the TTS.
//! - [`text`]: the normalization the checks compare transcripts with.
//! - [`engine`]: the Rust half of the voice adapter (the pipeline, models, capture runs, TTS and tones), driven by
//!   `@koe/voice`'s `VoiceAudioAdapter` through its JSON commands and events; [`plugin`] (feature `tauri`) carries them.
//! - [`testing`] (tests, or feature `testing`): the test doubles (`TestDoubles.kt`).
//!
//! The pure pieces are translated from Android's `core:voice`.
//! - [`feasibility`] (feature `dev`): the feasibility check (`scripts/voice-feasibility.sh`).
//! - [`spoken`] (feature `dev`, and the tests): the test phrase of each language of the voice, which `build.rs`
//!   generates from the common catalog (`assets/texts`, area `spoken`).
//! - [`dev`] (feature `dev`): the development commands (`listen`, `speak`, `tone`…) of the binary `koe-voice-dev`.

pub mod audio;
pub mod catalog;
pub mod engine;
pub mod locale;
pub mod log;
pub mod models;
pub mod phonemes;
pub mod platform;
#[cfg(feature = "tauri")]
pub mod plugin;
pub mod recognition;
pub mod routes;
pub mod sherpa;
pub mod speech;
pub mod text;
pub mod time;
pub mod tone;

#[cfg(any(test, feature = "testing"))]
pub mod testing;

#[cfg(test)]
mod tests;

#[cfg(feature = "dev")]
pub mod dev;
#[cfg(feature = "dev")]
pub mod feasibility;
#[cfg(any(test, feature = "dev"))]
pub mod spoken;

#[cfg(feature = "tauri")]
pub use plugin::init;

/// The third-party components of the voice (`third-party.json`): each library, model and voice the voice puts in the
/// app or downloads, with its version, license, attribution and the source of that license. For the
/// Licenses view.
pub const THIRD_PARTY_JSON: &str = include_str!("../third-party.json");
