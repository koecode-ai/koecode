//! The development commands, with the feature `dev`: `cargo test -p koe-voice --features dev dev_`.
//! Desktop's own tests: Android's commands run over adb and have none. Silero is the crate's own and the WAVs are
//! Android's; nothing here needs a microphone, a speaker or the network. Parakeet only in the ignored one.

use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use serde_json::Value;

use crate::audio::{Facts, VadPreset};
use crate::dev::{
    split_line, DevCommand, DevCommands, DevSetup, ListenOptions, ListenRecognizer, Running,
    APP_IDENTIFIER,
};
use crate::engine::services::Outputs;
use crate::log::VoiceLog;
use crate::tone::Tone;

/// Keeps every event, in order.
#[derive(Default)]
struct RecordingLog(Mutex<Vec<(String, Facts)>>);

impl VoiceLog for RecordingLog {
    fn log(&self, event: &str, facts: Facts) {
        self.0.lock().unwrap().push((event.to_string(), facts));
    }
}

impl RecordingLog {
    fn named(&self, name: &str) -> Vec<Facts> {
        self.0
            .lock()
            .unwrap()
            .iter()
            .filter(|(n, _)| n == name)
            .map(|(_, f)| f.clone())
            .collect()
    }

    fn names(&self) -> Vec<String> {
        self.0
            .lock()
            .unwrap()
            .iter()
            .map(|(n, _)| n.clone())
            .collect()
    }
}

fn wav(name: &str) -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../../android/app/src/androidTest/assets/voice")
        .join(name)
}

fn commands(data: &Path, local_models: Option<PathBuf>) -> (DevCommands, Arc<RecordingLog>) {
    let log = Arc::new(RecordingLog::default());
    let commands = DevCommands::new(DevSetup {
        data: data.to_path_buf(),
        local_models,
        outputs: Outputs::Silent,
        log: log.clone(),
    })
    .unwrap();
    (commands, log)
}

#[test]
fn dev_commands_parse_with_their_options_and_defaults() {
    assert_eq!(
        DevCommand::parse(&["listen", "wav=a.wav"]).unwrap(),
        DevCommand::Listen(ListenOptions {
            wav: "a.wav".into(),
            recognizer: ListenRecognizer::Parakeet,
            locale: "es-ES".into(),
            preset: VadPreset::Default,
            user_silence_sec: None,
            speed: 0.0,
        })
    );
    assert_eq!(
        DevCommand::parse(&[
            "listen",
            "wav=b.wav",
            "recognizer=none",
            "locale=en-US",
            "preset=dictation",
            "silence=1.5",
            "speed=realtime"
        ])
        .unwrap(),
        DevCommand::Listen(ListenOptions {
            wav: "b.wav".into(),
            recognizer: ListenRecognizer::None,
            locale: "en-US".into(),
            preset: VadPreset::Dictation,
            user_silence_sec: Some(1.5),
            speed: 1.0,
        })
    );
    assert_eq!(
        DevCommand::parse(&[
            "speak",
            "text=Hola. Adiós.",
            "voice=kokoro-ef_dora",
            "speed=1.5"
        ])
        .unwrap(),
        DevCommand::Speak {
            text: "Hola. Adiós.".into(),
            locale: "es-ES".into(),
            voice: Some("kokoro-ef_dora".into()),
            speed: 1.5,
        }
    );
    assert_eq!(
        DevCommand::parse(&["tone", "name=session_done"]).unwrap(),
        DevCommand::Tone(Tone::SessionDone)
    );
    assert_eq!(
        DevCommand::parse(&["tone", "name=listening_closed"]).unwrap(),
        DevCommand::Tone(Tone::ListeningClosed)
    );
    assert_eq!(DevCommand::parse(&["stop"]).unwrap(), DevCommand::Stop);
    assert_eq!(DevCommand::parse(&["routes"]).unwrap(), DevCommand::Routes);
    assert_eq!(
        DevCommand::parse(&["voices"]).unwrap(),
        DevCommand::Voices { locale: None }
    );
    assert_eq!(
        DevCommand::parse(&["recognizer", "choice=parakeet", "install=true"]).unwrap(),
        DevCommand::Recognizer {
            locale: "es-ES".into(),
            install: true,
        }
    );
}

#[test]
fn dev_commands_refuse_what_they_do_not_know() {
    for words in [
        &["bogus"][..],
        &["listen"],
        &["listen", "wav=a.wav", "recognizer=system"],
        &["listen", "wav=a.wav", "silence=4"],
        &["listen", "wav=a.wav", "speed=-1"],
        &["listen", "wav=a.wav", "colour=red"],
        &["listen", "wav=a.wav", "wav=b.wav"],
        &["speak", "text=hola", "speed=3"],
        &["tone", "name=bell"],
        &["recognizer", "choice=system"],
        &["stop", "now"],
    ] {
        assert!(DevCommand::parse(words).is_err(), "{words:?}");
    }
}

#[test]
fn dev_command_lines_split_like_a_shell() {
    assert_eq!(
        split_line(r#"speak text="Hola. Esto es una prueba." locale='es-ES'"#).unwrap(),
        ["speak", "text=Hola. Esto es una prueba.", "locale=es-ES"]
    );
    assert_eq!(split_line("  ").unwrap(), Vec::<String>::new());
    assert!(split_line(r#"speak text="Hola"#).is_err());
}

#[test]
fn dev_app_identifier_is_the_apps() {
    let conf: Value = serde_json::from_str(
        &std::fs::read_to_string(
            Path::new(env!("CARGO_MANIFEST_DIR")).join("../../src-tauri/tauri.conf.json"),
        )
        .unwrap(),
    )
    .unwrap();
    assert_eq!(conf["identifier"], APP_IDENTIFIER);
}

/// The three-sentence WAV through Silero and the segmenter on the gate gives three utterances, with the event
/// of each step in the log.
#[test]
fn dev_listen_cuts_the_three_sentence_wav_in_three_with_their_events() {
    let data = tempfile::tempdir().unwrap();
    let (commands, log) = commands(data.path(), None);
    let summary = commands
        .run_words(&[
            "listen".to_string(),
            format!("wav={}", wav("p02_p05_p13_davefx.wav").display()),
            "recognizer=none".to_string(),
        ])
        .unwrap()
        .wait()
        .unwrap()
        .unwrap();
    commands.shutdown();
    assert_eq!(summary.utterances, 3);
    assert_eq!(summary.discarded, 0);
    assert!(!summary.stopped);
    assert_eq!(log.named("speech_started").len(), 3);
    let utterances = log.named("utterance");
    assert_eq!(utterances.len(), 3);
    assert!(utterances.iter().all(|u| u["ms"].as_u64().unwrap() > 500));
    let names = log.names();
    let first = |n: &str| names.iter().position(|x| x == n).unwrap();
    assert!(first("command") < first("listen_source"));
    assert!(first("listen_source") < first("speech_started"));
    assert_eq!(names.last().unwrap(), "listen_done");
    assert_eq!(log.named("listen_done")[0]["utterances"], 3);
}

/// Two `listen` at once: the second is refused, and `stop` ends the first.
#[test]
fn dev_listen_runs_one_at_a_time_and_stop_ends_it() {
    let data = tempfile::tempdir().unwrap();
    let (commands, log) = commands(data.path(), None);
    let listen = |file: &str| {
        commands.run_words(&[
            "listen".to_string(),
            format!("wav={}", wav(file).display()),
            "recognizer=none".to_string(),
            "speed=realtime".to_string(),
        ])
    };
    let first = listen("p02_p05_p13_davefx.wav").unwrap();
    let second = listen("p02_davefx.wav");
    assert!(matches!(second, Err(e) if e.starts_with("listen_running")));
    assert_eq!(log.named("command_error")[0]["name"], "listen");
    assert!(matches!(
        commands.run_words(&["stop"]).unwrap(),
        Running::Done
    ));
    let summary = first.wait().unwrap().unwrap();
    assert!(summary.stopped);
    assert_eq!(log.named("stopped")[0]["listen"], true);
    // Free again: a new one runs.
    let third = listen("p02_davefx.wav").unwrap();
    commands.run_words(&["stop"]).unwrap();
    third.wait().unwrap();
    commands.shutdown();
}

#[test]
fn dev_listen_without_a_readable_wav_fails_with_its_error() {
    let data = tempfile::tempdir().unwrap();
    let (commands, log) = commands(data.path(), None);
    let outcome = commands
        .run_words(&["listen", "wav=/nonexistent/x.wav", "recognizer=none"])
        .unwrap()
        .wait();
    commands.shutdown();
    assert!(matches!(outcome, Err(e) if e.starts_with("no readable WAV")));
    assert_eq!(log.named("command_error").len(), 1);
}

#[test]
fn dev_tone_logs_its_real_end_and_voices_and_recognizer_log_their_state() {
    let data = tempfile::tempdir().unwrap();
    let (commands, log) = commands(data.path(), None);
    commands
        .run_words(&["tone", "name=ready"])
        .unwrap()
        .wait()
        .unwrap();
    assert_eq!(log.named("tone_end").len(), 1);
    commands.run_words(&["voices", "locale=en-US"]).unwrap();
    let voices = log.named("voice");
    assert!(!voices.is_empty());
    assert!(voices
        .iter()
        .all(|v| v["locale"].as_str().unwrap().starts_with("en")));
    commands.run_words(&["recognizer"]).unwrap();
    // No model in an empty data folder: Parakeet needs it, and there is no recognizer.
    assert_eq!(log.named("recognizer")[0]["availability"], "NeedsModel");
    assert_eq!(log.named("parakeet_model")[0]["kind"], "absent");
    assert_eq!(
        log.named("recognizer_selection")[0]["resolution"]["kind"],
        "NoRecognizer"
    );
    // speak without a voice installed: it ends, failed, and never hangs.
    commands
        .run_words(&["speak", "text=Hola."])
        .unwrap()
        .wait()
        .unwrap();
    assert_eq!(log.named("tts_finished")[0]["outcome"], "Failed");
    commands.shutdown();
}

/// The same with Parakeet: the three sentences and their texts. Needs Parakeet in `KOE_VOICE_LOCAL_MODELS` or in
/// `~/.cache/koecode-spike/models`: `cargo test -p koe-voice --features dev -- --ignored dev_listen_with_parakeet`.
#[test]
#[ignore = "needs Parakeet (KOE_VOICE_LOCAL_MODELS or ~/.cache/koecode-spike/models)"]
fn dev_listen_with_parakeet_gives_three_transcripts() {
    let models = std::env::var_os("KOE_VOICE_LOCAL_MODELS")
        .map(PathBuf::from)
        .or_else(|| {
            std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".cache/koecode-spike/models"))
        })
        .unwrap();
    let data = tempfile::tempdir().unwrap();
    let (commands, log) = commands(data.path(), Some(models));
    let summary = commands
        .run_words(&[
            "listen".to_string(),
            format!("wav={}", wav("p02_p05_p13_davefx.wav").display()),
        ])
        .unwrap()
        .wait()
        .unwrap()
        .unwrap();
    commands.shutdown();
    assert_eq!(summary.utterances, 3);
    let texts: Vec<String> = summary
        .transcripts
        .iter()
        .map(|t| crate::text::normalize(t.as_deref().unwrap()))
        .collect();
    // p02 comes out «al commit…»; p05 and p13 as said.
    assert!(texts[0].ends_with("commit de los cambios"), "{texts:?}");
    assert_eq!(texts[1], "siempre");
    assert_eq!(texts[2], "compila el proyecto y dime si hay errores");
    assert_eq!(log.named("transcript").len(), 3);
}
