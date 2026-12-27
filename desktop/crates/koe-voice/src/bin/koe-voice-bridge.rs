//! The test bridge of the voice engine (feature `dev`, never in the app): the same [`VoiceEngine`] as the Tauri plugin,
//! with the real services, over stdin/stdout, one JSON per line both ways ([`koe_voice::engine::protocol`]): commands
//! in, events out. The contract test of `@koe/voice` drives it with the real controllers, and its conversation tests
//! with voice mode.
//!
//!     koe-voice-bridge --wav FILE [--once] [--models DIR]… [--lead-ms N] [--trail-ms N] [--log FILE]
//!
//! Each capture is `FILE` in real time (no microphone), after `--lead-ms` of silence (1500) and followed by
//! `--trail-ms` (2500); with `--once` only the first one is, and the later captures are silence until they stop. The
//! outputs have no device: they consume each clip in real time and report its real end. Models are looked up in each
//! `--models` folder (`<dir_name>/` of each archive, complete by size), Silero is the crate's own. With `--log`, the
//! voice log goes to `FILE` (JSON lines). A command that does not parse is reported on stderr.

use std::io::{BufRead, Write};
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use koe_voice::catalog::{ModelArchive, PARAKEET_V3_INT8};
use koe_voice::engine::services::{real_services, real_threads, ModelPaths, Outputs, WavRoutes};
use koe_voice::engine::{Command, Event, VoiceEngine};
use koe_voice::log::{JsonLinesLog, NoLog, VoiceLog};

fn installed(dirs: &[PathBuf], archive: &ModelArchive) -> Option<PathBuf> {
    dirs.iter().map(|d| d.join(archive.dir_name)).find(|d| {
        archive
            .all_files()
            .all(|f| d.join(f.name).metadata().is_ok_and(|m| m.len() == f.size))
    })
}

fn main() {
    let mut wav: Option<PathBuf> = None;
    let mut dirs: Vec<PathBuf> = Vec::new();
    let mut lead_ms = 1_500u64;
    let mut trail_ms = 2_500u64;
    let mut log: Option<PathBuf> = None;
    let mut once = false;
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        let mut value = || {
            args.next()
                .unwrap_or_else(|| usage(&format!("{arg} needs a value")))
        };
        match arg.as_str() {
            "--wav" => wav = Some(PathBuf::from(value())),
            "--once" => once = true,
            "--models" => dirs.push(PathBuf::from(value())),
            "--lead-ms" => lead_ms = value().parse().unwrap_or_else(|_| usage("--lead-ms")),
            "--trail-ms" => trail_ms = value().parse().unwrap_or_else(|_| usage("--trail-ms")),
            "--log" => log = Some(PathBuf::from(value())),
            other => usage(&format!("unknown argument {other}")),
        }
    }
    let wav = wav.unwrap_or_else(|| usage("--wav is required"));

    let silero_dir = std::env::temp_dir().join(format!("koe-voice-bridge-{}", std::process::id()));
    let silero =
        koe_voice::models::install_silero(&silero_dir).unwrap_or_else(|e| fail(&e.to_string()));
    let parakeet_dirs = dirs.clone();
    let tts_dirs = dirs.clone();
    let models = ModelPaths {
        silero,
        parakeet: Arc::new(move || installed(&parakeet_dirs, &PARAKEET_V3_INT8)),
        tts: Arc::new(move |archive: &'static ModelArchive| installed(&tts_dirs, archive)),
    };
    let routes = WavRoutes::new(
        wav,
        Duration::from_millis(lead_ms),
        Duration::from_millis(trail_ms),
    );
    let routes = Arc::new(if once { routes.once() } else { routes });
    let log: Arc<dyn VoiceLog> = match log {
        Some(file) => Arc::new(JsonLinesLog::open(&file).unwrap_or_else(|e| fail(&e.to_string()))),
        None => Arc::new(NoLog),
    };
    let services = real_services(routes, models, Outputs::Silent, log)
        .unwrap_or_else(|e| fail(&e.to_string()));
    let threads = real_threads().unwrap_or_else(|e| fail(&e.to_string()));
    let stdout = Arc::new(Mutex::new(std::io::stdout()));
    let out = stdout.clone();
    let engine = VoiceEngine::new(
        services,
        threads,
        Arc::new(move |event: Event| {
            let mut out = out.lock().unwrap_or_else(|e| e.into_inner());
            let _ = writeln!(out, "{}", event.to_json());
            let _ = out.flush();
        }),
    );

    for line in std::io::stdin().lock().lines() {
        let Ok(line) = line else { break };
        if line.trim().is_empty() {
            continue;
        }
        match serde_json::from_str(&line)
            .map_err(|e| e.to_string())
            .and_then(Command::from_json)
        {
            Ok(command) => engine.handle(command),
            Err(e) => eprintln!("koe-voice-bridge: bad command: {e}: {line}"),
        }
    }
    engine.shutdown();
    let _ = std::fs::remove_dir_all(silero_dir);
}

fn usage(message: &str) -> ! {
    eprintln!("koe-voice-bridge: {message}\nusage: koe-voice-bridge --wav FILE [--once] [--models DIR]… [--lead-ms N] [--trail-ms N] [--log FILE]");
    std::process::exit(2);
}

fn fail(message: &str) -> ! {
    eprintln!("koe-voice-bridge: {message}");
    std::process::exit(1);
}
