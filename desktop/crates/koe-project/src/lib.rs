//! `koe-project`: what `@koe/project` needs of the system.
//!
//! The Files tab's menu, for the files of the own engine (they are on this computer; a remote engine's are not, and
//! the interface does not offer these actions for them):
//!
//! - [`open_path`]: opens a file or folder with its default app: `xdg-open` on Linux (and the BSDs), `open` on
//!   macOS, `explorer` on Windows.
//! - [`reveal`]: shows it in the file manager, selected where the system can: the freedesktop `FileManager1`
//!   service over D-Bus (`ShowItems`) on Linux, and the folder that holds it with `xdg-open` when there is no such
//!   service; `open -R` on macOS; `explorer /select,` on Windows.
//!
//! Both check the path first (absolute, something there). The programs run apart and are waited for on their own
//! thread, so the app never blocks on them nor leaves zombies; a program that fails hands over to the next one of
//! its list ([`reveal_launches`]).
//!
//! The Web tab's page webview: [`web`] has what needs no Tauri (labels, addresses, the
//! events, the console script); with the feature `tauri`, the plugin's `web_*` commands make a child webview of the
//! main window (Tauri's multiwebview, its feature `unstable`), place, show, hide, navigate, move in the history,
//! capture and close it, and `native` reaches the system's webview for the screenshot, the history and the load
//! failures.
//!
//! The Files tab's previews ([`preview`]): the folder of the copies of a remote engine's files, written chunk by
//! chunk, and the files the viewer has open, which the window reads by ranges or through the `koe-preview` scheme.
//!
//! The Tauri plugin ([`init`], feature `tauri`): the commands are listed in `plugin.rs`.

use std::ffi::OsString;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};

use serde::Serialize;

pub mod preview;
pub mod tunnel;
pub mod web;

/// Public for the real page webview's test (`tests/page_webview.rs`); the app reaches it through the plugin.
#[cfg(feature = "tauri")]
pub mod native;
#[cfg(feature = "tauri")]
mod plugin;

#[cfg(feature = "tauri")]
pub use plugin::{init, PLUGIN_NAME};

/// Why a path was not opened or shown: `{ kind, message }` for the interface.
#[derive(Debug, thiserror::Error, Serialize, PartialEq, Eq)]
#[serde(tag = "kind", content = "message", rename_all = "snake_case")]
pub enum LaunchError {
    /// The path is not absolute.
    #[error("not an absolute path: {0}")]
    NotAbsolute(String),
    /// Nothing there.
    #[error("nothing at {0}")]
    NotFound(String),
    /// No program of the list could be started.
    #[error("cannot start {0}")]
    Opener(String),
}

/// A program to run and its arguments.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Launch {
    pub program: String,
    pub args: Vec<OsString>,
}

impl Launch {
    pub fn new(program: &str, args: impl IntoIterator<Item = impl Into<OsString>>) -> Self {
        Launch {
            program: program.to_owned(),
            args: args.into_iter().map(Into::into).collect(),
        }
    }

    fn spawn(&self) -> std::io::Result<Child> {
        Command::new(&self.program)
            .args(&self.args)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
    }
}

/// The path, checked: absolute, and a file or folder there.
pub fn checked_path(path: &str) -> Result<PathBuf, LaunchError> {
    let target = Path::new(path);
    if !target.is_absolute() {
        return Err(LaunchError::NotAbsolute(path.to_owned()));
    }
    if !target.exists() {
        return Err(LaunchError::NotFound(path.to_owned()));
    }
    Ok(target.to_path_buf())
}

/// What opens `path` with its default app on `os` (`std::env::consts::OS`).
pub fn open_launch(os: &str, path: &Path) -> Launch {
    let program = match os {
        "macos" => "open",
        "windows" => "explorer",
        _ => "xdg-open",
    };
    Launch::new(program, [path.as_os_str()])
}

/// What shows `path` in the file manager on `os`, in order: each one runs when the one before could not start or
/// failed.
pub fn reveal_launches(os: &str, path: &Path) -> Vec<Launch> {
    match os {
        "macos" => vec![Launch::new("open", [OsString::from("-R"), path.into()])],
        "windows" => vec![Launch::new(
            "explorer",
            [OsString::from("/select,"), path.into()],
        )],
        _ => {
            // The freedesktop file manager interface (Nautilus, Dolphin, Nemo, Thunar…): the item selected in its
            // folder. `--print-reply` waits for the answer, so a missing service is a failed exit.
            let show_items = Launch::new(
                "dbus-send",
                [
                    "--session".to_owned(),
                    "--print-reply".to_owned(),
                    "--dest=org.freedesktop.FileManager1".to_owned(),
                    "--type=method_call".to_owned(),
                    "/org/freedesktop/FileManager1".to_owned(),
                    "org.freedesktop.FileManager1.ShowItems".to_owned(),
                    format!("array:string:{}", file_uri(path)),
                    "string:".to_owned(),
                ],
            );
            let folder = path.parent().unwrap_or(path);
            vec![show_items, Launch::new("xdg-open", [folder.as_os_str()])]
        }
    }
}

/// The `file://` URI of an absolute path, every byte but the unreserved ones and `/` percent-encoded (a comma too:
/// dbus-send would split the array there).
pub fn file_uri(path: &Path) -> String {
    let bytes = path_bytes(path);
    let mut uri = String::from("file://");
    for byte in bytes.iter().copied() {
        if byte.is_ascii_alphanumeric() || matches!(byte, b'-' | b'.' | b'_' | b'~' | b'/') {
            uri.push(byte as char);
        } else {
            uri.push_str(&format!("%{byte:02X}"));
        }
    }
    uri
}

#[cfg(unix)]
fn path_bytes(path: &Path) -> Vec<u8> {
    use std::os::unix::ffi::OsStrExt;
    path.as_os_str().as_bytes().to_vec()
}

#[cfg(not(unix))]
fn path_bytes(path: &Path) -> Vec<u8> {
    path.to_string_lossy().replace('\\', "/").into_bytes()
}

/// Opens the file or folder at `path` with its default app on this system.
pub fn open_path(path: &str) -> Result<(), LaunchError> {
    let target = checked_path(path)?;
    launch(vec![open_launch(std::env::consts::OS, &target)])
}

/// Shows the file or folder at `path` in this system's file manager.
pub fn reveal(path: &str) -> Result<(), LaunchError> {
    let target = checked_path(path)?;
    launch(reveal_launches(std::env::consts::OS, &target))
}

/// Starts the first program of `launches` that starts, and hands over to the next ones if it fails; an error only
/// when none could start. What happens after the start is not waited for here.
pub fn launch(launches: Vec<Launch>) -> Result<(), LaunchError> {
    let mut rest = launches.into_iter();
    let mut problem = String::from("nothing to run");
    while let Some(next) = rest.next() {
        match next.spawn() {
            Ok(child) => {
                let rest: Vec<Launch> = rest.collect();
                std::thread::spawn(move || wait_then(child, rest));
                return Ok(());
            }
            Err(e) => problem = format!("{}: {e}", next.program),
        }
    }
    Err(LaunchError::Opener(problem))
}

fn wait_then(mut child: Child, rest: Vec<Launch>) {
    let succeeded = child.wait().map(|status| status.success()).unwrap_or(false);
    if !succeeded && !rest.is_empty() {
        let _ = launch(rest);
    }
}
