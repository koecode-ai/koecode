//! **The one place that decides how the app's engine is started**.
//!
//! The supervisor only knows [`EngineLauncher`]. [`ChildProcessLauncher`] starts the sidecar as a child process of
//! its own, detached so that it outlives the app. The crate `koe-distribution` has the other one (the engine as a
//! systemd user unit, `koecode service install --embedded --exe …`), which the app picks in `src-tauri/src/lib.rs`
//! with `koe_engine_supervisor::init_with(…)`. A launcher that keeps a service says so with
//! [`EngineLauncher::manages_running_engine`]: it is asked also when an engine already answers, so that it brings
//! its unit up to date.

use std::path::PathBuf;
use std::process::{Child, Command, Stdio};

use crate::config::EngineConfig;

/// The file, in the `logs` folder of the engine's state directory, with what the sidecar writes to its output
/// (the engine's own log is `engine.log`, next to it).
pub const SIDECAR_LOG_NAME: &str = "sidecar.log";

/// Why the engine could not be started.
#[derive(Debug, thiserror::Error)]
pub enum LaunchError {
    #[error("the engine's binary is not at {0}")]
    BinaryMissing(PathBuf),
    #[error("the engine could not be started: {0}")]
    Failed(String),
}

impl LaunchError {
    /// The reason's kind in [`crate::Status`].
    pub fn kind(&self) -> &'static str {
        match self {
            LaunchError::BinaryMissing(_) => "binary_missing",
            LaunchError::Failed(_) => "launch_failed",
        }
    }
}

/// How the app's engine is started. It must come back at once: the supervisor waits for the socket itself.
pub trait EngineLauncher: Send + Sync {
    /// Starts the engine `config` describes, as something that outlives the app.
    fn launch(&self, config: &EngineConfig) -> Result<Box<dyn LaunchedEngine>, LaunchError>;

    /// Whether [`launch`](EngineLauncher::launch) is also called when an engine already answers on the socket
    /// (and the configuration may start one): a launcher that keeps a service brings it up to date then, and
    /// its engine's [`LaunchedEngine::adopted`] says whether the running engine was kept as it was. `false` (the
    /// default): an engine that answers is adopted as it is and the launcher is not asked.
    fn manages_running_engine(&self) -> bool {
        false
    }
}

/// An engine just started, while the supervisor waits for its socket.
pub trait LaunchedEngine: Send {
    /// Its process id, when the launcher knows it.
    fn pid(&self) -> Option<u32>;
    /// How it ended, when it already did (it could not start); `None` while it runs.
    fn exited(&mut self) -> Option<String>;
    /// The supervisor is done with it: the engine goes on by itself.
    fn detach(self: Box<Self>);
    /// Nothing was started: the engine that already answered on the socket goes on as it was, and the
    /// supervisor adopts it. Only a launcher that [manages the running engine](EngineLauncher::manages_running_engine)
    /// answers `true`.
    fn adopted(&self) -> bool {
        false
    }
}

/// The engine as a separate process: `koecode serve --embedded [--listen …] [--data-dir …] --socket …`, detached from
/// the app (`koe_platform::process::detached`: its own process group, so it gets neither the app's SIGHUP nor
/// Tauri's clean-up of children; on Windows no console window, and out of the app's job when the job lets it),
/// without a terminal's input and with its output in [`SIDECAR_LOG_NAME`].
#[derive(Debug, Default, Clone, Copy)]
pub struct ChildProcessLauncher;

impl ChildProcessLauncher {
    /// The engine's arguments for `config`. No address of the app's unless the configuration gives one (developing,
    /// tests): off macOS the engine listens on its default address, and only while the user has connections from
    /// the local network on. (On macOS, only for developing, an embedded engine without `--listen` waits for the
    /// Mac app's hand-over.)
    pub fn arguments(config: &EngineConfig) -> Vec<String> {
        let mut args = vec!["serve".to_owned(), "--embedded".to_owned()];
        if let Some(listen) = &config.listen {
            args.push("--listen".to_owned());
            args.push(listen.clone());
        }
        if let Some(dir) = &config.data_dir {
            args.push("--data-dir".to_owned());
            args.push(dir.display().to_string());
        }
        args.push("--socket".to_owned());
        args.push(config.socket.display().to_string());
        args
    }

    /// Where the sidecar's output goes.
    pub fn log_path(config: &EngineConfig) -> PathBuf {
        config.state_dir.join("logs").join(SIDECAR_LOG_NAME)
    }
}

impl EngineLauncher for ChildProcessLauncher {
    fn launch(&self, config: &EngineConfig) -> Result<Box<dyn LaunchedEngine>, LaunchError> {
        if !config.binary.is_file() {
            return Err(LaunchError::BinaryMissing(config.binary.clone()));
        }
        let log_path = Self::log_path(config);
        let log = koe_platform::open_private_append(&log_path)
            .map_err(|e| LaunchError::Failed(format!("{}: {e}", log_path.display())))?;
        let errors = log
            .try_clone()
            .map_err(|e| LaunchError::Failed(format!("{}: {e}", log_path.display())))?;

        let mut command = Command::new(&config.binary);
        command
            .args(Self::arguments(config))
            .stdin(Stdio::null())
            .stdout(log)
            .stderr(errors);
        let child = koe_platform::process::detached(&mut command)
            .spawn()
            .map_err(|e| LaunchError::Failed(format!("{}: {e}", config.binary.display())))?;
        Ok(Box::new(ChildEngine { child, log_path }))
    }
}

struct ChildEngine {
    child: Child,
    log_path: PathBuf,
}

impl LaunchedEngine for ChildEngine {
    fn pid(&self) -> Option<u32> {
        Some(self.child.id())
    }

    fn exited(&mut self) -> Option<String> {
        match self.child.try_wait() {
            Ok(None) => None,
            Ok(Some(status)) => Some(format!("{status}; see {}", self.log_path.display())),
            Err(e) => Some(e.to_string()),
        }
    }

    fn detach(self: Box<Self>) {
        // Dropping a `Child` neither stops nor waits for it. Something has to collect it if it ends while the
        // app is still open, or it would stay as a zombie that still looks alive.
        let mut child = self.child;
        let _ = std::thread::Builder::new()
            .name("koe-engine-reaper".to_owned())
            .spawn(move || {
                let _ = child.wait();
            });
    }
}
