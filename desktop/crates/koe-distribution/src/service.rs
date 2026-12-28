//! The app's engine as a service of the user's session: [`ServiceLauncher`], the launcher the app gives the
//! supervisor.
//!
//! Every start of the app runs the engine's own `koecode service install --embedded --exe <stable path>`: it writes
//! the service the first time, rewrites it when it runs another binary (the other package, a binary that is gone,
//! the headless engine's service) and leaves it alone when it is the same and running, so the engine is adopted
//! without a restart. The app knows nothing of how the engine writes its service:
//!
//! - on Linux with a systemd user manager, a user unit. The stable path is the `.deb`'s fixed engine, or the
//!   AppImage's copy in `~/.local/lib/koecode/` ([`crate::engine_copy`]). The unit's file and `systemctl --user
//!   show` say what changed and whether the engine was kept;
//! - on Windows, a scheduled task at logon, whose `koecode service run` starts the engine again when it fails. The
//!   stable path is always the copy in `%LOCALAPPDATA%\KoeCode\engine\bin\`. `koecode service status` says whether
//!   the task runs, and the process that serves the engine's pipe whether the engine was kept.
//!
//! Without a service manager (a container without systemd, another init), with a data folder of its own (a
//! developer's engine, never the user's service) or when the service cannot be installed, the engine runs as a
//! separate process as before ([`ChildProcessLauncher`]), and [`EngineService`] says why, so that Settings can
//! say nobody restarts it if it stops.

use std::ffi::OsString;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use koe_engine_supervisor::{
    ChildProcessLauncher, EngineConfig, EngineLauncher, LaunchError, LaunchedEngine, SOCKET_NAME,
};
use serde::Serialize;

use crate::engine_copy::{ensure_stable_copy, CopyError};
use crate::host::{Host, UNIT_NAME};
use crate::runner::{Invocation, RunOutput, Runner};
use crate::unit::read_unit;

/// How the app's engine runs.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum EngineMode {
    /// Not known yet: the engine was not looked for.
    Unknown,
    /// The service of the user's session (the systemd user unit, the scheduled task on Windows): it is started
    /// again if it fails.
    Service,
    /// A separate process: nobody restarts it if it stops.
    Process,
}

/// Why the engine runs as a separate process.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum ProcessReason {
    /// There is no systemd user manager to talk to.
    NoSystemd,
    /// The system has no service of the user's session the engine installs (it is neither Linux nor Windows).
    UnsupportedSystem,
    /// A data folder of its own (`KOE_ENGINE_DATA_DIR`): a developer's engine, never the user's unit.
    OwnDataDir,
    /// `koecode service install` failed; `detail` says how.
    ServiceFailed,
}

/// Which service of the user's session runs the engine.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum ServiceManager {
    /// A systemd user unit (Linux).
    Systemd,
    /// A scheduled task at logon (Windows).
    ScheduledTask,
}

/// What changed in the unit on this start, for the app to say.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum UnitChange {
    /// The unit was the headless engine's service: it is the app's now.
    ReplacedHeadless,
    /// The unit ran the engine of the other package (the `.deb`'s, or an AppImage's): it runs this app's now, and
    /// the engine restarted with its sessions.
    Switched,
    /// The unit ran a binary that is no longer there: it was written again.
    Repaired,
}

/// How the app's engine runs now, as Settings shows it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct EngineService {
    pub mode: EngineMode,
    /// With [`EngineMode::Service`], which one.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub manager: Option<ServiceManager>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reason: Option<ProcessReason>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub change: Option<UnitChange>,
    /// In English, for the log and as the detail: what failed.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
    /// The binary the engine runs from.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub exe: Option<String>,
}

impl EngineService {
    fn unknown() -> EngineService {
        EngineService {
            mode: EngineMode::Unknown,
            manager: None,
            reason: None,
            change: None,
            detail: None,
            exe: None,
        }
    }

    fn process(reason: ProcessReason, detail: Option<String>) -> EngineService {
        EngineService {
            mode: EngineMode::Process,
            manager: None,
            reason: Some(reason),
            change: None,
            detail,
            exe: None,
        }
    }
}

/// The service's state before and after an install.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
struct ServiceState {
    /// It runs its engine.
    active: bool,
    /// Running or about to (systemd's restart after a failure is `activating`).
    running: bool,
    /// The engine's process, 0 when unknown.
    pid: u32,
}

/// The `koecode service status` exit codes (the engine's, as systemctl's).
const STATUS_RUNNING: i32 = 0;
const STATUS_STOPPED: i32 = 3;

type Observer = Arc<dyn Fn(&EngineService) + Send + Sync>;

/// The launcher of the app's engine on Linux: the systemd user unit, or a separate process when there is none.
pub struct ServiceLauncher {
    host: Host,
    runner: Arc<dyn Runner>,
    state: Mutex<EngineService>,
    observers: Mutex<Vec<Observer>>,
}

impl ServiceLauncher {
    pub fn new(host: Host, runner: Arc<dyn Runner>) -> ServiceLauncher {
        ServiceLauncher {
            host,
            runner,
            state: Mutex::new(EngineService::unknown()),
            observers: Mutex::new(Vec::new()),
        }
    }

    /// The machine it works on.
    pub fn host(&self) -> &Host {
        &self.host
    }

    /// The commands it runs with.
    pub fn runner(&self) -> &dyn Runner {
        self.runner.as_ref()
    }

    /// How the engine runs, as the last start found it.
    pub fn status(&self) -> EngineService {
        self.state.lock().unwrap().clone()
    }

    /// Hears every change of [`status`](ServiceLauncher::status).
    pub fn on_change(&self, observer: impl Fn(&EngineService) + Send + Sync + 'static) {
        self.observers.lock().unwrap().push(Arc::new(observer));
    }

    /// Whether this machine has a systemd user manager to talk to (the engine's `systemd.Available`): `systemctl`,
    /// and `systemctl --user show-environment` answering (it fails without the user's bus). Linux only: Windows'
    /// Task Scheduler is always there, and the engine says so if it is not.
    pub fn systemd_available(&self) -> bool {
        self.host.linux
            && self.runner.exists("systemctl")
            && self
                .runner
                .run(&Invocation::new("systemctl").args(["--user", "show-environment"]))
                .is_ok_and(|output| output.success)
    }

    fn set(&self, state: EngineService) {
        {
            let mut current = self.state.lock().unwrap();
            if *current == state {
                return;
            }
            *current = state.clone();
        }
        let observers = self.observers.lock().unwrap().clone();
        for observer in observers {
            observer(&state);
        }
    }

    /// The service's state: `systemctl --user show` of the unit on Linux; on Windows `koecode service status`'s
    /// exit code and the process that serves the engine's pipe.
    fn service_state(&self, exe: &Path, config: &EngineConfig) -> ServiceState {
        if self.host.windows {
            let active = task_status(self.runner.as_ref(), exe) == Some(STATUS_RUNNING);
            return ServiceState {
                active,
                running: active,
                pid: self.runner.engine_pid(&config.socket).unwrap_or(0),
            };
        }
        let output = self.runner.run(&Invocation::new("systemctl").args([
            "--user",
            "show",
            UNIT_NAME,
            "-p",
            "ActiveState",
            "-p",
            "MainPID",
        ]));
        let mut state = ServiceState::default();
        if let Ok(output) = output {
            for line in output.stdout.lines() {
                match line.trim().split_once('=') {
                    Some(("ActiveState", value)) => {
                        state.active = value == "active";
                        state.running = matches!(value, "active" | "activating" | "reloading");
                    }
                    Some(("MainPID", value)) => state.pid = value.parse().unwrap_or(0),
                    _ => {}
                }
            }
        }
        state
    }

    /// The binary the service runs: the stable copy (made or renewed now) on Windows and with the AppImage, else
    /// the app's engine, which the `.deb` puts at a fixed path.
    fn stable_exe(&self, config: &EngineConfig) -> Result<PathBuf, LaunchError> {
        if self.host.copies_engine() {
            let target = self.host.stable_engine().ok_or_else(|| {
                LaunchError::Failed("no home or local data folder for the engine's copy".to_owned())
            })?;
            ensure_stable_copy(self.runner.as_ref(), &config.binary, &target).map_err(|error| {
                match error {
                    CopyError::SourceMissing(path) => LaunchError::BinaryMissing(path),
                    other => LaunchError::Failed(other.to_string()),
                }
            })?;
            return Ok(target);
        }
        if !config.binary.is_file() {
            return Err(LaunchError::BinaryMissing(config.binary.clone()));
        }
        Ok(std::fs::canonicalize(&config.binary).unwrap_or_else(|_| config.binary.clone()))
    }

    /// `PATH` without the folders of this or any AppImage: the unit keeps the `PATH` of whoever installs it, and a
    /// folder that changes with every run (or version) is gone by the engine's next start.
    pub fn service_path(&self, path: Option<OsString>) -> Option<OsString> {
        let path = path?;
        let kept: Vec<PathBuf> = std::env::split_paths(&path)
            .filter(|dir| !self.host.inside_any_mount(dir))
            .collect();
        std::env::join_paths(kept).ok()
    }

    /// `koecode service install --embedded --exe <exe>` with the configuration's socket, and its address when it gives
    /// one (developing, tests): without it the engine listens on its default address, and only while the user has
    /// connections from the local network on.
    pub fn install_invocation(&self, exe: &Path, config: &EngineConfig) -> Invocation {
        let mut invocation = Invocation::new(exe)
            .args(["service", "install", "--embedded", "--exe"])
            .arg(exe);
        if let Some(listen) = &config.listen {
            invocation = invocation.args(["--listen", listen.as_str()]);
        }
        if config.socket != config.state_dir.join(SOCKET_NAME) {
            invocation = invocation.arg("--socket").arg(&config.socket);
        }
        if let Some(path) = self.service_path(std::env::var_os("PATH")) {
            invocation = invocation.env("PATH", path);
        }
        invocation
    }

    /// The engine as a separate process: the one that answers is kept, else one is started (from the stable copy
    /// on Windows and with the AppImage, so that it does not run from a mount that goes away with the app, nor
    /// hold a file the next install writes over).
    fn as_process(
        &self,
        config: &EngineConfig,
        state: EngineService,
    ) -> Result<Box<dyn LaunchedEngine>, LaunchError> {
        let mut state = state;
        // An adopted engine may restart into this path as soon as the app connects.
        let mut config = config.clone();
        if self.host.copies_engine() && config.data_dir.is_none() {
            if let Ok(stable) = self.stable_exe(&config) {
                config.binary = stable;
            }
        }
        if answers(&config.socket) {
            self.set(state);
            return Ok(Box::new(Kept));
        }
        state.exe = Some(config.binary.display().to_string());
        self.set(state);
        ChildProcessLauncher.launch(&config)
    }
}

impl EngineLauncher for ServiceLauncher {
    fn launch(&self, config: &EngineConfig) -> Result<Box<dyn LaunchedEngine>, LaunchError> {
        if !self.host.linux && !self.host.windows {
            return self.as_process(
                config,
                EngineService::process(ProcessReason::UnsupportedSystem, None),
            );
        }
        if config.data_dir.is_some() {
            return self.as_process(
                config,
                EngineService::process(ProcessReason::OwnDataDir, None),
            );
        }
        if self.host.linux && !self.systemd_available() {
            return self.as_process(
                config,
                EngineService::process(ProcessReason::NoSystemd, None),
            );
        }

        let exe = self.stable_exe(config)?;
        if self.host.inside_mount(&exe) {
            return Err(LaunchError::Failed(format!(
                "{} is inside the AppImage's mount",
                exe.display()
            )));
        }
        // What the unit ran, read from its file; the engine keeps the task's to itself.
        let previous = if self.host.linux {
            self.host.unit_path().and_then(|path| read_unit(&path))
        } else {
            None
        };
        let before = self.service_state(&exe, config);
        let output = self
            .runner
            .run(&self.install_invocation(&exe, config))
            .unwrap_or_else(|error| RunOutput {
                success: false,
                code: None,
                stdout: String::new(),
                stderr: error.to_string(),
            });
        let after = self.service_state(&exe, config);
        if !output.success {
            let detail = output.detail();
            if after.running && !answers(&config.socket) {
                // The service is there and is (re)starting its engine: a process of our own would be a second
                // engine on the same data.
                self.set(EngineService {
                    exe: Some(exe.display().to_string()),
                    ..EngineService::process(ProcessReason::ServiceFailed, Some(detail.clone()))
                });
                return Err(LaunchError::Failed(detail));
            }
            return self.as_process(
                config,
                EngineService::process(ProcessReason::ServiceFailed, Some(detail)),
            );
        }

        let change = previous.and_then(|unit| {
            if !unit.embedded {
                Some(UnitChange::ReplacedHeadless)
            } else if unit.binary == exe {
                None
            } else if unit.binary.is_file() {
                Some(UnitChange::Switched)
            } else {
                Some(UnitChange::Repaired)
            }
        });
        self.set(EngineService {
            mode: EngineMode::Service,
            manager: Some(if self.host.windows {
                ServiceManager::ScheduledTask
            } else {
                ServiceManager::Systemd
            }),
            reason: None,
            change,
            detail: None,
            exe: Some(exe.display().to_string()),
        });
        let kept = before.active && before.pid != 0 && before.pid == after.pid;
        if kept && answers(&config.socket) {
            return Ok(Box::new(Kept));
        }
        Ok(Box::new(ServiceEngine {
            pid: (after.pid != 0).then_some(after.pid),
            runner: Arc::clone(&self.runner),
            // The installer can keep a supervisor whose engine already closed its
            // socket (on Windows the pipe PID is then unavailable).
            renew: (kept || (before.active && after.pid == 0))
                .then(|| self.install_invocation(&exe, config)),
            windows_exe: self.host.windows.then_some(exe),
        }))
    }

    fn manages_running_engine(&self) -> bool {
        true
    }
}

/// `koecode service status`'s exit code, when it ran.
fn task_status(runner: &dyn Runner, exe: &Path) -> Option<i32> {
    runner
        .run(&Invocation::new(exe).args(["service", "status"]))
        .ok()?
        .code
}

/// Whether an engine answers on `socket`.
fn answers(socket: &Path) -> bool {
    koe_platform::local::answers(socket)
}

/// The engine that already answered, kept as it was.
struct Kept;

impl LaunchedEngine for Kept {
    fn pid(&self) -> Option<u32> {
        None
    }
    fn exited(&mut self) -> Option<String> {
        None
    }
    fn detach(self: Box<Self>) {}
    fn adopted(&self) -> bool {
        true
    }
}

/// The engine the service just (re)started.
struct ServiceEngine {
    pid: Option<u32>,
    runner: Arc<dyn Runner>,
    /// On Windows, the engine's binary that says how its task is.
    windows_exe: Option<PathBuf>,
    renew: Option<Invocation>,
}

impl ServiceEngine {
    // The old instance satisfied the first request while shutting down. Only
    // renew it once, after a confirmed stop, within the original deadline.
    fn stopped(&mut self, reason: String) -> Option<String> {
        let Some(install) = self.renew.take() else {
            return Some(reason);
        };
        self.pid = None;
        match self.runner.run(&install) {
            Ok(output) if output.success => None,
            Ok(output) => Some(output.detail()),
            Err(error) => Some(error.to_string()),
        }
    }
}

impl LaunchedEngine for ServiceEngine {
    fn pid(&self) -> Option<u32> {
        self.pid
    }

    fn exited(&mut self) -> Option<String> {
        if let Some(exe) = &self.windows_exe {
            if task_status(self.runner.as_ref(), exe) != Some(STATUS_STOPPED) {
                return None;
            }
            return self.stopped(format!(
                "the scheduled task is stopped; see «{} service status» and the engine's logs",
                exe.display()
            ));
        }
        let output = self
            .runner
            .run(&Invocation::new("systemctl").args(["--user", "is-active", UNIT_NAME]))
            .ok()?;
        let state = output.stdout.trim().to_owned();
        match state.as_str() {
            "active" | "activating" | "reloading" | "deactivating" => None,
            "inactive" => {
                self.stopped("the unit is inactive; see «journalctl --user -u koecode»".into())
            }
            _ => Some(format!(
                "the unit is {state}; see «journalctl --user -u koecode»"
            )),
        }
    }

    fn detach(self: Box<Self>) {}
}
