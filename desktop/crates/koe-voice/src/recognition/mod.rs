//! Recognition (`core:voice` `recognition/*`): the recognizer's contract and the rule that picks one.

pub mod chained;
pub mod choice;
pub mod stt;

pub use chained::ChainedDecode;
pub use choice::{
    availability, effective_recognizer, of_kind, select_and_prepare, select_recognizer,
    RecognizerAvailability, RecognizerChoice, RecognizerResolution, RecognizerSelection,
};
pub use stt::{
    availability_or_unsupported, transcribe, RecognitionCallback, RecognitionRequest,
    RecognitionResult, RecognitionSession, RecognizerUnavailable, SpeechToText,
};
