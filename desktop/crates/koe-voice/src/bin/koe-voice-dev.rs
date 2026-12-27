//! The development commands of the voice (feature `dev`, never in the app): `listen`, `speak`, `tone`,
//! `stop`, `routes`, `voices` and `recognizer` over the app's own services, without an interface. Each event goes to
//! the voice log of the app's data folder and to stdout, one JSON per line (`{"ev":…,"mono":…}`).
//!
//!     koe-voice-dev [--data DIR] [--models DIR] [--log FILE] [--silent] COMMAND [key=value]…
//!     koe-voice-dev [--data DIR] [--models DIR] [--log FILE] [--silent]      (commands from stdin, one per line)
//!
//! With a command, it runs it to its end and exits (1 when it failed). Without one, it reads commands from stdin: each
//! starts at once (a `listen` runs in the background, and a second `listen` is refused while it runs; `stop` ends
//! it), and at the end of the input it waits for what still runs. The options of each command are in
//! `USAGE`.
//!
//! `--data`: the app's data folder (the models in `voice-models/`, the log in `logs/voice.jsonl`), by default the
//! app's own. `--models`: a folder of development copies of the models (`<dir_name>/` each), or
//! `KOE_VOICE_LOCAL_MODELS`. `--log`: the log's file instead of the app's. `--silent`: no output device (each clip is
//! consumed in real time and its end reported).

use std::io::BufRead;
use std::path::PathBuf;
use std::sync::Arc;

use koe_voice::dev::{
    app_data_dir, split_line, DevCommands, DevSetup, Running, DEV_COMMANDS_MARKER,
};
use koe_voice::engine::services::Outputs;
use koe_voice::facts;
use koe_voice::log::{voice_log_path, JsonLinesLog, TeeLog, VoiceLog};

const USAGE: &str = "usage: koe-voice-dev [--data DIR] [--models DIR] [--log FILE] [--silent] [COMMAND [key=value]…]
commands: listen wav=FILE [recognizer=auto|parakeet|none] [locale=es-ES] [preset=default|fast|dictation|relaxed|permission] [silence=0.5-3.0] [speed=fast|realtime|FACTOR]
          speak text=TEXT [locale=es-ES] [voice=ID] [speed=0.5-2.0]
          tone name=ready|sent|tool|processing|reconnect|session_done|listening_closed
          stop | routes | voices [locale=TAG] | recognizer [choice=parakeet] [locale=es-ES] [install=true]";

fn main() {
    let mut data: Option<PathBuf> = None;
    let mut models: Option<PathBuf> = std::env::var_os("KOE_VOICE_LOCAL_MODELS").map(Into::into);
    let mut log_file: Option<PathBuf> = None;
    let mut outputs = Outputs::Device;
    let mut words: Vec<String> = Vec::new();
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        if !words.is_empty() {
            words.push(arg);
            continue;
        }
        let mut value = || {
            args.next()
                .unwrap_or_else(|| usage(&format!("{arg} needs a value")))
        };
        match arg.as_str() {
            "--data" => data = Some(PathBuf::from(value())),
            "--models" => models = Some(PathBuf::from(value())),
            "--log" => log_file = Some(PathBuf::from(value())),
            "--silent" => outputs = Outputs::Silent,
            "-h" | "--help" => {
                println!("{USAGE}");
                return;
            }
            other if other.starts_with("--") => usage(&format!("unknown option {other}")),
            _ => words.push(arg),
        }
    }
    let data = data
        .or_else(app_data_dir)
        .unwrap_or_else(|| usage("no app data folder: give --data"));
    let file = log_file.unwrap_or_else(|| voice_log_path(&data));
    let file_log =
        JsonLinesLog::open(&file).unwrap_or_else(|e| fail(&format!("{}: {e}", file.display())));
    let log: Arc<dyn VoiceLog> = Arc::new(TeeLog(vec![
        Arc::new(file_log),
        Arc::new(JsonLinesLog::stdout()),
    ]));
    log.log(
        "dev_commands",
        facts![
            ("marker", DEV_COMMANDS_MARKER),
            ("data", data.to_string_lossy().into_owned()),
            ("log", file.to_string_lossy().into_owned())
        ],
    );
    let commands = DevCommands::new(DevSetup {
        data,
        local_models: models,
        outputs,
        log,
    })
    .unwrap_or_else(|e| fail(&e));

    let mut failed = false;
    if words.is_empty() {
        let mut running: Vec<Running> = Vec::new();
        for line in std::io::stdin().lock().lines() {
            let Ok(line) = line else { break };
            let words = match split_line(&line) {
                Ok(words) if words.is_empty() => continue,
                Ok(words) => words,
                Err(e) => {
                    eprintln!("koe-voice-dev: {e}: {line}");
                    continue;
                }
            };
            // Failures are in the log (`command_error`).
            if let Ok(started) = commands.run_words(&words) {
                running.push(started);
            }
        }
        for started in running {
            failed |= started.wait().is_err();
        }
    } else {
        failed = commands.run_words(&words).and_then(Running::wait).is_err();
    }
    commands.shutdown();
    std::process::exit(i32::from(failed));
}

fn usage(message: &str) -> ! {
    eprintln!("koe-voice-dev: {message}\n{USAGE}");
    std::process::exit(2);
}

fn fail(message: &str) -> ! {
    eprintln!("koe-voice-dev: {message}");
    std::process::exit(1);
}
