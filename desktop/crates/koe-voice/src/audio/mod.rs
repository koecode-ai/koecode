//! The pure pieces of audio (`core:voice` `audio/*`): the format, WAV files, the pre-roll, the sources, the level
//! meter, the VAD's tuning and the segmenter, the outputs' contract and the gate that keeps the app from hearing
//! itself; and the real devices through `cpal`: the microphone ([`MicSource`], with its
//! [`FrameConverter`] and [`CaptureWatchdog`]) and the outputs ([`StreamOutput`] over [`CpalSink`]).

pub mod convert;
pub mod cpal_sink;
pub mod echo;
pub mod feed;
pub mod gate;
pub mod level;
pub mod mic;
pub mod output;
pub mod pcm;
pub mod playback;
pub mod ring;
pub mod segmenter;
pub mod source;
pub mod vad;
pub mod watchdog;
pub mod wav;

pub use convert::FrameConverter;
pub use cpal_sink::CpalSink;
pub use echo::{shared_is_warm, EchoCanceller, EchoReference, EchoStats};
pub use feed::{AudioFeed, FedSource};
pub use gate::{GateTransition, GatedAudioOutput, PlaybackGate};
pub use level::InputLevelMeter;
pub use mic::{MicListener, MicSource};
pub use output::{AudioOutput, PlaybackEnd, PlaybackListener};
pub use pcm::PcmClip;
pub use playback::{PcmSink, PresentedFrame, StreamOutput};
pub use ring::PcmRingBuffer;
pub use segmenter::{SegmenterEvent, SpeechState, Utterance, UtteranceSegmenter};
pub use source::{
    AudioFrameSource, CaptureError, CaptureErrorKind, Facts, SourceError, WavFileSource,
};
pub use vad::{SpeechDetector, VadConfig, VadPreset};
pub use watchdog::{CaptureWatchdog, WatchdogVerdict};
pub use wav::{WavData, WavError};
