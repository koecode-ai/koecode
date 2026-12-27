//! The JSON of the engine: the adapter's commands and the engine's events, the same through the Tauri plugin
//! (`plugin:koe-voice|command`, and the channel of `plugin:koe-voice|subscribe`) and through the test bridge
//! (`koe-voice-bridge`, one JSON per line). `packages/voice/src/adapter/VoiceEngineProtocol.ts` is the other side.
//!
//! Utterance audio crosses only once per finished utterance, as base64 of 16-bit little-endian samples.

use base64::Engine as _;
use serde::{Deserialize, Deserializer};
use serde_json::{json, Map, Value};

use super::speaker::SpeakerVerdict;
use crate::audio::{Facts, GateTransition};
use crate::recognition::{
    RecognitionResult, RecognizerAvailability, RecognizerResolution, RecognizerSelection,
};
use crate::speech::Outcome;
use crate::tone::ToneSettings;

/// One command of the adapter (`{"cmd": …, …}`, fields in camelCase).
#[derive(Clone, Debug, Deserialize, PartialEq)]
#[serde(tag = "cmd", rename_all = "camelCase", rename_all_fields = "camelCase")]
pub enum Command {
    /// `InitializeServices`: load the VAD and pick and prepare the recognizer; `generation` comes back in
    /// [`Event::Loaded`].
    Load {
        generation: u64,
        recognizer: Option<String>,
        locale: String,
    },
    /// `StopAllServices` (`unload`) or `PauseAllServices`: stop speech and any load; with `unload`, free the models.
    Stop {
        unload: bool,
    },
    /// What the capture thread reads: whether the VAD hears, its tuning and the recognition request.
    Pipeline {
        listening: bool,
        permission: bool,
        user_silence_sec: f64,
        locale: String,
        #[serde(default)]
        phrases: Vec<String>,
        /// The phrases to favour more (names written as a term), with a higher hotword score.
        #[serde(default)]
        boosted: Vec<String>,
        /// The user may talk over the TTS (barge-in): once the echo canceller is ready, the TTS plays with the
        /// microphone open and [`Event::BargedIn`] tells when the user talks over it.
        #[serde(default)]
        barge_in: bool,
        /// Keep each utterance's audio and transcript in the app's data folder ([`super::Recordings`]), off unless
        /// the user turns it on.
        #[serde(default)]
        keep_audio: bool,
        /// The speaker filter is on: each result carries its verdict against the stored voice print, and fails closed
        /// when it cannot be judged.
        #[serde(default)]
        speaker_filter: bool,
    },
    /// Drop the utterance under way: one that talked over the TTS goes on while the pipeline does not listen.
    DropUtterance,
    /// `StartCapture`: capture run `run` (from 1).
    CaptureStart {
        run: u64,
        allow_bluetooth: bool,
    },
    /// `TeardownEngine`: end capture run `run`; [`Event::TeardownCompleted`] once the capture thread is free.
    CaptureTeardown {
        run: u64,
    },
    /// `TranscribeAudio` of an utterance nothing streamed: results come with `id`, and `utterance` is the capture's
    /// id of it, whose audio may be kept.
    Transcribe {
        id: i64,
        #[serde(default)]
        utterance: Option<u64>,
        #[serde(deserialize_with = "samples_from_base64")]
        samples: Vec<i16>,
        locale: String,
        #[serde(default)]
        phrases: Vec<String>,
        #[serde(default)]
        boosted: Vec<String>,
    },
    /// The user starts recording their voice: the phrases of an earlier start are dropped.
    /// [`Event::SpeakerProfile`].
    SpeakerEnrolStart,
    /// One phrase of the recording: embedded and held in the engine, never sent back. [`Event::SpeakerEnrolled`].
    SpeakerEnrol {
        id: i64,
        #[serde(deserialize_with = "samples_from_base64")]
        samples: Vec<i16>,
    },
    /// The phrases held become the voice print, stored in the app's data folder. [`Event::SpeakerProfile`].
    SpeakerSave,
    /// «Borrar mi voz»: the stored voice print and any phrases held are deleted. [`Event::SpeakerProfile`].
    SpeakerForget,
    /// Whether a usable voice print is stored. [`Event::SpeakerProfile`].
    SpeakerStatus,
    /// Queue `text` as message `message`.
    Speak {
        message: u64,
        text: String,
        locale: String,
        voice: Option<String>,
        speed: f32,
    },
    /// Get the voice of `locale` and `voice` ready (the voice test's «Speech» step), so the first phrase does not wait
    /// for it to load: [`Event::SpeechPrepared`] with `token` once it is.
    PrepareSpeech {
        token: u64,
        locale: String,
        voice: Option<String>,
    },
    /// Stop speech at once.
    StopTts,
    /// Hold speech where it is (the user may have talked over it): [`Command::ResumeTts`] goes on from there.
    PauseTts,
    ResumeTts,
    /// Play `tone` (`ready`, `sent`, `tool`, `processing`…); [`Event::ToneEnded`] with `token` at its real end.
    Tone {
        token: u64,
        tone: String,
        settings: ToneSettingsJson,
        speaker_muted: bool,
    },
    DeactivateSession,
    SetPreferredInput {
        selection: Value,
    },
    /// Tell the route facts again ([`Event::Routes`]).
    Routes,
    Shutdown,
}

impl Command {
    /// Parses one command.
    pub fn from_json(value: Value) -> Result<Self, String> {
        serde_json::from_value(value).map_err(|e| e.to_string())
    }
}

/// The user's tone settings as the adapter sends them.
#[derive(Clone, Copy, Debug, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ToneSettingsJson {
    pub enabled: bool,
    pub feedback_volume: f32,
    pub tool_volume: f32,
    pub processing_volume: f32,
}

impl From<ToneSettingsJson> for ToneSettings {
    fn from(s: ToneSettingsJson) -> Self {
        ToneSettings::new(
            s.enabled,
            s.feedback_volume,
            s.tool_volume,
            s.processing_volume,
        )
    }
}

/// The facts of the routes the route machine reads synchronously; the adapter caches the last ones.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct RouteSnapshot {
    pub bluetooth_input_ids: Vec<String>,
    pub route_has_bluetooth: bool,
    pub mic_permission: bool,
}

/// One event of the engine (`{"event": …, …}`).
#[derive(Clone, Debug, PartialEq)]
pub enum Event {
    /// The load of `generation` ended: `failure` is `(code, detail)` with codes `vad_failed`, `recognizer_failed`
    /// and `no_recognizer`.
    Loaded {
        generation: u64,
        selection: Option<Value>,
        failure: Option<(String, String)>,
    },
    CaptureStarted {
        run: u64,
        route_has_bluetooth: bool,
    },
    /// The run could not start (`started` false) or stopped delivering: `code` is the capture's
    /// ([`crate::audio::CaptureErrorKind::code`], or `no_vad`).
    CaptureFailed {
        run: u64,
        started: bool,
        code: String,
        mic_held: bool,
        server_lost: bool,
    },
    /// The input of a run ended by itself (a WAV file).
    CaptureEnded {
        run: u64,
    },
    /// The run was torn down while it took the route: give the route back unless a new run holds it.
    CaptureAbandoned {
        run: u64,
    },
    TeardownCompleted {
        run: u64,
    },
    /// About every 100 ms while capturing: the loudest level since the last one, and whether any sample was not 0.
    Level {
        level: f32,
        audible: bool,
    },
    SpeechStarted {
        run: u64,
        id: u64,
    },
    /// The user talked over the TTS: utterance `id` is open since its start, as after [`Event::SpeechStarted`].
    BargedIn {
        run: u64,
        id: u64,
    },
    Utterance {
        run: u64,
        id: u64,
        streamed: bool,
        samples: Vec<i16>,
    },
    Discarded {
        run: u64,
        id: u64,
        reason: String,
    },
    /// The text so far of utterance `id` (a whole transcription's ids are the adapter's own, negative).
    Partial {
        id: i64,
        text: String,
    },
    Result {
        id: i64,
        result: RecognitionResult,
        /// Whose voice it is, when a voice print is set ([`super::speaker`]).
        speaker: Option<SpeakerVerdict>,
    },
    /// Phrase `id` of the voice recording: how many phrases are held now, or why this one was not taken.
    SpeakerEnrolled {
        id: i64,
        phrases: usize,
        error: Option<String>,
    },
    /// Whether a usable voice print is stored, after a speaker command; `error` says why one did not work.
    SpeakerProfile {
        enrolled: bool,
        error: Option<String>,
    },
    Gate(GateTransition),
    TtsStarted {
        message: u64,
    },
    TtsFinished {
        message: u64,
        outcome: Outcome,
        idle: bool,
    },
    ToneEnded {
        token: u64,
    },
    /// The voice of [`Command::PrepareSpeech`] `token` is ready, or `error` says why it could not load.
    SpeechPrepared {
        token: u64,
        error: Option<String>,
    },
    Routes(RouteSnapshot),
    /// A route event of the platform (devices, sleep), for `postRouteEvent`.
    Route(Value),
}

impl Event {
    pub fn to_json(&self) -> Value {
        match self {
            Event::Loaded {
                generation,
                selection,
                failure,
            } => json!({
                "event": "loaded",
                "generation": generation,
                "selection": selection,
                "failure": failure.as_ref().map(|(code, detail)| json!({"code": code, "detail": detail})),
            }),
            Event::CaptureStarted {
                run,
                route_has_bluetooth,
            } => {
                json!({"event": "captureStarted", "run": run, "routeHasBluetooth": route_has_bluetooth})
            }
            Event::CaptureFailed {
                run,
                started,
                code,
                mic_held,
                server_lost,
            } => json!({
                "event": "captureFailed", "run": run, "started": started, "code": code,
                "micHeld": mic_held, "serverLost": server_lost,
            }),
            Event::CaptureEnded { run } => json!({"event": "captureEnded", "run": run}),
            Event::CaptureAbandoned { run } => json!({"event": "captureAbandoned", "run": run}),
            Event::TeardownCompleted { run } => json!({"event": "teardownCompleted", "run": run}),
            Event::Level { level, audible } => {
                json!({"event": "level", "level": level, "audible": audible})
            }
            Event::SpeechStarted { run, id } => {
                json!({"event": "speechStarted", "run": run, "id": id})
            }
            Event::BargedIn { run, id } => json!({"event": "bargedIn", "run": run, "id": id}),
            Event::Utterance {
                run,
                id,
                streamed,
                samples,
            } => json!({
                "event": "utterance", "run": run, "id": id, "streamed": streamed,
                "samples": samples_to_base64(samples),
            }),
            Event::Discarded { run, id, reason } => {
                json!({"event": "discarded", "run": run, "id": id, "reason": reason})
            }
            Event::Partial { id, text } => json!({"event": "partial", "id": id, "text": text}),
            Event::Result {
                id,
                result,
                speaker,
            } => {
                let (text, error, facts) = match result {
                    RecognitionResult::Transcribed { text, facts } => (Some(text), None, facts),
                    RecognitionResult::Failed { error, facts } => (None, Some(error), facts),
                };
                json!({
                    "event": "result", "id": id, "text": text, "error": error, "facts": Value::Object(facts.clone()),
                    "speaker": speaker.as_ref().map(SpeakerVerdict::to_json),
                })
            }
            Event::SpeakerEnrolled { id, phrases, error } => {
                json!({"event": "speakerEnrolled", "id": id, "phrases": phrases, "error": error})
            }
            Event::SpeakerProfile { enrolled, error } => {
                json!({"event": "speakerProfile", "enrolled": enrolled, "error": error})
            }
            Event::Gate(GateTransition::Paused { reasons }) => {
                json!({"event": "gate", "kind": "Paused", "reasons": reasons})
            }
            Event::Gate(GateTransition::Resumed {
                waited_ms,
                output_latency_ms,
                margin_ms,
            }) => json!({
                "event": "gate", "kind": "Resumed", "waitedMs": waited_ms,
                "outputLatencyMs": output_latency_ms, "marginMs": margin_ms,
            }),
            Event::TtsStarted { message } => json!({"event": "ttsStarted", "message": message}),
            Event::TtsFinished {
                message,
                outcome,
                idle,
            } => {
                let (kind, error) = match outcome {
                    Outcome::Completed => ("Completed", None),
                    Outcome::Empty => ("Empty", None),
                    Outcome::Stopped => ("Stopped", None),
                    Outcome::Interrupted => ("Interrupted", None),
                    Outcome::Failed { error } => ("Failed", Some(error)),
                };
                json!({"event": "ttsFinished", "message": message, "outcome": kind, "error": error, "idle": idle})
            }
            Event::ToneEnded { token } => json!({"event": "toneEnded", "token": token}),
            Event::SpeechPrepared { token, error } => {
                json!({"event": "speechPrepared", "token": token, "error": error})
            }
            Event::Routes(snapshot) => json!({
                "event": "routes",
                "bluetoothInputIds": snapshot.bluetooth_input_ids,
                "routeHasBluetooth": snapshot.route_has_bluetooth,
                "micPermission": snapshot.mic_permission,
            }),
            Event::Route(event) => json!({"event": "route", "route": event}),
        }
    }
}

impl Event {
    /// The event's line in the voice log: its name from Android (or the
    /// desktop's own) and its JSON's fields as facts. An utterance logs its length, not its samples; the levels,
    /// ten a second, are not logged.
    pub fn log_entry(&self) -> Option<(&'static str, Facts)> {
        let name = match self {
            Event::Loaded { .. } => "recognizer_selection",
            Event::CaptureStarted { .. } => "capture_started",
            Event::CaptureFailed { .. } => "capture_failed",
            Event::CaptureEnded { .. } => "capture_ended",
            Event::CaptureAbandoned { .. } => "capture_abandoned",
            Event::TeardownCompleted { .. } => "capture_teardown",
            Event::Level { .. } => return None,
            Event::SpeechStarted { .. } => "speech_started",
            Event::BargedIn { .. } => "barged_in",
            Event::Utterance { .. } => "utterance",
            Event::Discarded { .. } => "utterance_discarded",
            Event::Partial { .. } => "partial",
            Event::Result { .. } => "transcript",
            Event::SpeakerEnrolled { .. } => "speaker_enrolled",
            Event::SpeakerProfile { .. } => "speaker_profile",
            Event::Gate(_) => "gate",
            Event::TtsStarted { .. } => "tts_started",
            Event::TtsFinished { .. } => "tts_finished",
            Event::ToneEnded { .. } => "tone_end",
            Event::SpeechPrepared { .. } => "speech_prepared",
            Event::Routes(_) => "routes",
            Event::Route(_) => "route_event",
        };
        let Value::Object(mut facts) = self.to_json() else {
            return None;
        };
        facts.remove("event");
        if let Event::Utterance { samples, .. } = self {
            facts.insert("samples".into(), Value::from(samples.len()));
            facts.insert(
                "ms".into(),
                Value::from(samples.len() as u64 * 1_000 / crate::audio::pcm::SAMPLE_RATE as u64),
            );
        }
        Some((name, facts))
    }
}

/// A recognizer selection as `VoiceAudioListener.onRecognizerSelected` takes it.
pub fn selection_json(selection: &RecognizerSelection) -> Value {
    let resolution = match &selection.resolution {
        RecognizerResolution::Use {
            recognizer,
            is_fallback,
        } => json!({"kind": "Use", "recognizer": recognizer.id(), "isFallback": is_fallback}),
        RecognizerResolution::NoRecognizer { availability } => {
            let mut map = Map::new();
            for (choice, availability) in availability {
                map.insert(choice.id().to_string(), availability_json(availability));
            }
            json!({"kind": "NoRecognizer", "availability": map})
        }
    };
    json!({
        "recognizer": selection.recognizer.as_ref().map(|r| r.kind().id()),
        "resolution": resolution,
    })
}

fn availability_json(availability: &RecognizerAvailability) -> Value {
    match availability {
        RecognizerAvailability::Ready => json!({"kind": "Ready"}),
        RecognizerAvailability::NeedsLanguagePack => json!({"kind": "NeedsLanguagePack"}),
        RecognizerAvailability::NeedsModel => json!({"kind": "NeedsModel"}),
        RecognizerAvailability::Unsupported(reason) => {
            json!({"kind": "Unsupported", "reason": reason})
        }
    }
}

/// 16-bit little-endian samples as base64.
pub fn samples_to_base64(samples: &[i16]) -> String {
    base64::engine::general_purpose::STANDARD.encode(crate::audio::pcm::to_little_endian(samples))
}

/// The inverse of [`samples_to_base64`].
pub fn samples_from_base64_str(text: &str) -> Result<Vec<i16>, String> {
    let bytes = base64::engine::general_purpose::STANDARD
        .decode(text)
        .map_err(|e| e.to_string())?;
    Ok(bytes
        .as_chunks::<2>()
        .0
        .iter()
        .map(|b| i16::from_le_bytes(*b))
        .collect())
}

fn samples_from_base64<'de, D: Deserializer<'de>>(d: D) -> Result<Vec<i16>, D::Error> {
    let text = String::deserialize(d)?;
    samples_from_base64_str(&text).map_err(serde::de::Error::custom)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn commands_parse_from_the_adapter_json() {
        assert_eq!(
            Command::CaptureStart {
                run: 3,
                allow_bluetooth: true
            },
            Command::from_json(json!({"cmd": "captureStart", "run": 3, "allowBluetooth": true}))
                .unwrap()
        );
        assert_eq!(
            Command::Transcribe {
                id: -1,
                utterance: None,
                samples: vec![16_384, -16_384, 0],
                locale: "es-ES".into(),
                phrases: vec![],
                boosted: vec![],
            },
            Command::from_json(json!({
                "cmd": "transcribe", "id": -1, "samples": samples_to_base64(&[16_384, -16_384, 0]), "locale": "es-ES"
            }))
            .unwrap()
        );
        assert_eq!(
            Command::StopTts,
            Command::from_json(json!({"cmd": "stopTts"})).unwrap()
        );
        assert_eq!(
            Command::DropUtterance,
            Command::from_json(json!({"cmd": "dropUtterance"})).unwrap()
        );
        assert_eq!(
            Command::PauseTts,
            Command::from_json(json!({"cmd": "pauseTts"})).unwrap()
        );
        assert_eq!(
            Command::ResumeTts,
            Command::from_json(json!({"cmd": "resumeTts"})).unwrap()
        );
        assert_eq!(
            Command::Pipeline {
                listening: false,
                permission: false,
                user_silence_sec: 1.2,
                locale: "es-ES".into(),
                phrases: vec!["KoeCode".into(), "Tauri".into()],
                boosted: vec!["KoeCode".into()],
                barge_in: true,
                keep_audio: true,
                speaker_filter: true,
            },
            Command::from_json(json!({
                "cmd": "pipeline", "listening": false, "permission": false, "userSilenceSec": 1.2,
                "locale": "es-ES", "phrases": ["KoeCode", "Tauri"], "boosted": ["KoeCode"], "bargeIn": true,
                "keepAudio": true, "speakerFilter": true
            }))
            .unwrap()
        );
        assert_eq!(
            Command::SpeakerEnrol {
                id: 7,
                samples: vec![1, -1],
            },
            Command::from_json(
                json!({"cmd": "speakerEnrol", "id": 7, "samples": samples_to_base64(&[1, -1])})
            )
            .unwrap()
        );
        for (cmd, command) in [
            ("speakerEnrolStart", Command::SpeakerEnrolStart),
            ("speakerSave", Command::SpeakerSave),
            ("speakerForget", Command::SpeakerForget),
            ("speakerStatus", Command::SpeakerStatus),
        ] {
            assert_eq!(command, Command::from_json(json!({ "cmd": cmd })).unwrap());
        }
        // The engine takes no voice print from outside.
        assert!(Command::from_json(json!({"cmd": "speakerProfile", "print": [0.5]})).is_err());
        assert!(Command::from_json(json!({"cmd": "nope"})).is_err());
    }

    #[test]
    fn samples_round_trip_through_base64() {
        let samples = vec![i16::MIN, -1, 0, 1, i16::MAX];
        assert_eq!(
            samples,
            samples_from_base64_str(&samples_to_base64(&samples)).unwrap()
        );
    }
}
