//! `core:voice` `audio/AudioOutput`: our own playback path, so we know when the audio really stopped sounding.

use super::pcm::PcmClip;

/// Our own playback path (iPhone: the player nodes in `SharedAudioCapture`'s engine), so we know when the audio
/// really stopped sounding: the VAD stays deaf until then ([`super::PlaybackGate`]) and the voice machine hears
/// `TtsFinishedSpeaking` and `ReadyToneCompleted` at the right moment.
///
/// Clips play one after another in the order given, without gaps (a TTS message is several sentences). One output per
/// voice (TTS, tones), so a tone never waits behind a long answer. The `cpal` one is in `playback`.
pub trait AudioOutput: Send + Sync {
    /// Queues `clip` after the clips already given. `kind` names it for the logs and the gate (`tts`, `tone.ready`).
    /// `listener` hears it start and end, each at most once, from any thread, but never before `play` returns: whoever
    /// calls `play` may hold a lock the listener takes ([`crate::speech::TtsQueue`] does).
    fn play(&self, clip: PcmClip, kind: &str, listener: Box<dyn PlaybackListener>);

    /// Stops now: the clip that plays and the queued ones end with [`PlaybackEnd::completed`] false.
    fn stop(&self);

    /// Holds what plays where it is, without dropping anything: [`AudioOutput::resume`] goes on from the same sample
    /// (the user talked over Koe; if it was not the user, Koe goes on). Clips given meanwhile wait. A
    /// [`AudioOutput::stop`] ends the pause too.
    fn pause(&self);

    /// Plays again from where [`AudioOutput::pause`] held it.
    fn resume(&self);
}

/// The life of one clip on an [`AudioOutput`].
pub trait PlaybackListener: Send + Sync {
    /// Its first sample is about to sound.
    fn on_started(&self) {}

    /// It ended: played to its last sample, or stopped.
    fn on_ended(&self, end: PlaybackEnd);
}

/// How a clip ended.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub struct PlaybackEnd {
    /// It played to its last sample (false when stopped or failed).
    pub completed: bool,
    /// When the output consumed its last frame, on the voice clock ([`crate::time::MonotonicClock`]).
    pub ended_at_ms: i64,
    /// What was still in the route's pipeline then (speaker, Bluetooth): it stopped sounding that much later.
    pub output_latency_ms: i64,
}

impl PlaybackEnd {
    /// When the last sample really left the speaker.
    pub fn audible_end_ms(&self) -> i64 {
        self.ended_at_ms + self.output_latency_ms
    }
}
