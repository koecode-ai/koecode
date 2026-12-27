//! The real services over `sherpa-onnx`: the implementations of the crate's traits that the adapter and
//! the development commands use.
//!
//! - [`SileroVad`]: the [`crate::audio::SpeechDetector`].
//! - [`ParakeetSpeechToText`]: the [`crate::recognition::SpeechToText`], the only recognizer.
//! - [`CamPlusEmbedder`]: the speaker filter's [`crate::engine::SpeakerEmbedder`].
//! - [`SherpaTts`]: the [`crate::speech::TextToSpeechEngine`], Kokoro and Piper voices.
//!
//! The models' folders come from outside (the model store, [`crate::models`]): each takes a function that says where its
//! model is installed now.

pub mod parakeet;
pub mod pieces;
pub mod silero;
pub mod speaker;
pub mod tts;

pub use parakeet::{Decoder, Hotwords, ParakeetSpeechToText, Search};
pub use pieces::Pieces;
pub use silero::SileroVad;
pub use speaker::CamPlusEmbedder;
pub use tts::{tts_voice, ModelDir, SherpaTts};
