//! The Rust half of `core:voice`'s adapter: what goes frame by frame or holds a model, which cannot cross to
//! TypeScript. The adapter itself (`VoiceAudioAdapter` and its parts) is in `@koe/voice`, `adapter/`.
//!
//! - [`pipeline`]: `UtterancePipeline`, the capture thread's work for one capture run.
//! - [`engine`]: [`VoiceEngine`], what the adapter's commands run: models, capture runs, transcription, TTS, tones.
//! - [`protocol`]: the JSON of those commands and of the engine's events.
//! - [`recordings`]: the utterances the user chose to keep, with their transcripts.
//! - [`speaker`]: the speaker filter's verdicts (whether an utterance is the user's voice).
//! - [`services`]: the real services (Silero, Parakeet, the TTS, the outputs) and the routes: the microphone, or a WAV.

#[allow(clippy::module_inception)]
pub mod engine;
pub mod pipeline;
pub mod protocol;
pub mod recordings;
pub mod services;
pub mod speaker;

pub use engine::{
    log_event, CaptureRoutes, EngineServices, EngineThreads, EventSink, LoadDetector, VoiceEngine,
};
pub use pipeline::{PipelineListener, RecognitionTarget, SharedDetector, UtterancePipeline};
pub use protocol::{Command, Event, RouteSnapshot};
pub use recordings::Recordings;
pub use speaker::{
    LoadSpeaker, SpeakerEmbedder, SpeakerFailure, SpeakerServices, SpeakerVerdict, Verdict,
    VoicePrint, VoicePrints,
};
