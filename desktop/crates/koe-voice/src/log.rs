//! The voice log (Android's `VoiceLogger` and its `LogcatVoiceLogger`): one JSON object per line,
//! `{"ev": <event>, "mono": <ms of the monotonic clock>, …facts}`, with the event names from Android.
//! The services write it in every build: the app to
//! `<app data>/logs/voice.jsonl` ([`voice_log_path`]), the development commands to the same file and to stdout.

use std::fs::OpenOptions;
use std::io::{self, LineWriter, Write};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, PoisonError};

use serde_json::{Map, Value};

use crate::audio::Facts;
use crate::time::{MonotonicClock, SystemClock};

/// The voice log of the services. Called from any thread; must not block for long.
pub trait VoiceLog: Send + Sync {
    fn log(&self, event: &str, facts: Facts);
}

/// A log that drops everything (Android's `VoiceLogger.NONE`).
#[derive(Clone, Copy, Debug, Default)]
pub struct NoLog;

impl VoiceLog for NoLog {
    fn log(&self, _event: &str, _facts: Facts) {}
}

/// Builds the facts of one event: `facts![("output", name), ("kind", kind)]`.
#[macro_export]
macro_rules! facts {
    ($(($key:expr, $value:expr)),* $(,)?) => {{
        #[allow(unused_mut)]
        let mut facts = $crate::audio::Facts::new();
        $(facts.insert(String::from($key), serde_json::Value::from($value));)*
        facts
    }};
}

/// The voice log's file in the app's data folder.
pub fn voice_log_path(app_data: &Path) -> PathBuf {
    app_data.join("logs").join(VOICE_LOG_FILE)
}

/// The log's file name.
pub const VOICE_LOG_FILE: &str = "voice.jsonl";

/// A log bigger than this when it is opened is moved to `voice.1.jsonl` (the previous one goes), so it never grows
/// without end.
pub const ROTATE_BYTES: u64 = 4 * 1024 * 1024;

/// One line of the log, without its newline: `ev`, `mono` and the facts, keys in alphabetical order (a fact named
/// `ev` or `mono` is dropped: those two are the log's).
pub fn line(event: &str, mono_ms: i64, facts: Facts) -> String {
    let mut object = Map::new();
    object.insert("ev".into(), Value::from(event));
    object.insert("mono".into(), Value::from(mono_ms));
    for (key, value) in facts {
        if key != "ev" && key != "mono" {
            object.insert(key, value);
        }
    }
    Value::Object(object).to_string()
}

/// Writes each event as one line of `out`, whole, and flushed at once (the log of a crash keeps its last line).
pub struct JsonLinesLog {
    out: Mutex<Box<dyn Write + Send>>,
    clock: Arc<dyn MonotonicClock>,
}

impl JsonLinesLog {
    /// Appends to `path` (its folder is created), after moving away a file bigger than [`ROTATE_BYTES`].
    pub fn open(path: &Path) -> io::Result<Self> {
        if let Some(dir) = path.parent() {
            std::fs::create_dir_all(dir)?;
        }
        if path.metadata().is_ok_and(|m| m.len() > ROTATE_BYTES) {
            std::fs::rename(path, path.with_extension("1.jsonl"))?;
        }
        let file = OpenOptions::new().create(true).append(true).open(path)?;
        Ok(Self::to_writer(
            LineWriter::new(file),
            Arc::new(SystemClock),
        ))
    }

    /// The same log over any writer (stdout for the development commands, a buffer in the tests).
    pub fn to_writer(out: impl Write + Send + 'static, clock: Arc<dyn MonotonicClock>) -> Self {
        Self {
            out: Mutex::new(Box::new(out)),
            clock,
        }
    }

    /// Stdout, a line at a time.
    pub fn stdout() -> Self {
        Self::to_writer(LineWriter::new(io::stdout()), Arc::new(SystemClock))
    }
}

impl VoiceLog for JsonLinesLog {
    fn log(&self, event: &str, facts: Facts) {
        let mut text = line(event, self.clock.now_ms(), facts);
        text.push('\n');
        let mut out = self.out.lock().unwrap_or_else(PoisonError::into_inner);
        // A log that cannot be written must never stop the voice.
        let _ = out.write_all(text.as_bytes()).and_then(|()| out.flush());
    }
}

/// Every event to each of several logs (the file and stdout).
pub struct TeeLog(pub Vec<Arc<dyn VoiceLog>>);

impl VoiceLog for TeeLog {
    fn log(&self, event: &str, facts: Facts) {
        if let Some((last, rest)) = self.0.split_last() {
            for log in rest {
                log.log(event, facts.clone());
            }
            last.log(event, facts);
        }
    }
}

/// The app's voice log: the file of [`voice_log_path`], or [`NoLog`] (with the reason on stderr) when it cannot be
/// opened.
pub fn app_voice_log(app_data: &Path) -> Arc<dyn VoiceLog> {
    match JsonLinesLog::open(&voice_log_path(app_data)) {
        Ok(log) => Arc::new(log),
        Err(e) => {
            eprintln!("koe-voice: no voice log: {e}");
            Arc::new(NoLog)
        }
    }
}
