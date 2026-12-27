//! Speech (`core:voice` `speech/*`): the text the TTS reads, its sentences, the synthesizer's contract and the queue
//! that speaks sentence by sentence with a real start and end. The `sherpa-onnx` synthesizer is [`crate::sherpa::SherpaTts`].

pub mod engine;
pub mod queue;
pub mod speech_text;
pub mod splitter;

pub use engine::{SpeechSettings, TextToSpeechEngine, TtsError, TtsVoice};
pub use queue::{Message, Outcome, TtsListener, TtsQueue};
pub use splitter::SentenceSplitter;
