//! The development commands: `listen`, `speak`, `tone`, `stop`, `routes`,
//! `voices` and `recognizer`, without an interface, over the app's own services, each writing its events to the voice
//! log. Only with the feature `dev`, which the app never enables: its release binary does not carry them
//! (`scripts/check-voice-release.sh`). The binary `koe-voice-dev` runs them; its usage says how.
//!
//! - [`command`]: Android's `VoiceDebugCommand`, the parser.
//! - [`runner`]: Android's `VoiceDebugCommands`, the commands over the services.
//! - [`listen`]: Android's `WavPipelineRun`, a WAV through the whole pipeline on the gate.

use std::path::PathBuf;

pub mod command;
pub mod listen;
pub mod runner;

pub use command::{split_line, DevCommand, ListenOptions, ListenRecognizer};
pub use listen::ListenSummary;
pub use runner::{DevCommands, DevSetup, Running};

/// A text that is only in a binary that carries the development commands: the release check looks for it in the
/// app's binary (where it must not be) and in `koe-voice-dev`'s (where it must, so the search is known to work).
pub const DEV_COMMANDS_MARKER: &str = "koe-voice:dev-commands:4c1f";

/// The app's identifier (`src-tauri/tauri.conf.json`), whose data folder the commands share with the app.
pub const APP_IDENTIFIER: &str = "ai.koecode.desktop";

/// The app's data folder, as Tauri's `app_data_dir`: `~/Library/Application Support/<id>` on macOS,
/// `$XDG_DATA_HOME/<id>` (or `~/.local/share/<id>`) on Linux.
pub fn app_data_dir() -> Option<PathBuf> {
    let home = std::env::var_os("HOME").map(PathBuf::from);
    let base = if cfg!(target_os = "macos") {
        home?.join("Library").join("Application Support")
    } else {
        match std::env::var_os("XDG_DATA_HOME").filter(|v| !v.is_empty()) {
            Some(dir) => PathBuf::from(dir),
            None => home?.join(".local").join("share"),
        }
    };
    Some(base.join(APP_IDENTIFIER))
}
