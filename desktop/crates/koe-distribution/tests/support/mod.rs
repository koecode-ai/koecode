//! A machine's double for the tests: a home folder in a temporary directory, and a [`FakeSystem`] that answers
//! `systemctl --user`, `loginctl` and the engine's own `koecode version` / `service install` / `service status` as
//! Linux or Windows would, keeping the service's definition in the home folder (as a unit's file, also for
//! Windows' task) and its state (active, pid) in memory; on Windows the engine's pid is the pipe server's.

#![allow(dead_code)]

use std::collections::VecDeque;
use std::io;
use std::os::unix::net::UnixListener;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use koe_distribution::{Host, Invocation, Package, RunOutput, Runner};
use koe_engine_supervisor::EngineConfig;

/// A fake engine binary: a file whose text says its version (`koecode version` reads it).
pub fn fake_engine(path: &Path, version: &str) {
    std::fs::create_dir_all(path.parent().unwrap()).unwrap();
    std::fs::write(path, format!("fake-engine {version}\n")).unwrap();
    use std::os::unix::fs::PermissionsExt as _;
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o755)).unwrap();
}

#[derive(Debug, Clone, Default)]
pub struct UnitState {
    pub active_state: String,
    pub pid: u32,
}

/// How the fake `service install` ends.
#[derive(Debug, Clone)]
pub enum InstallOutcome {
    /// As the engine does: the same unit, active, is left alone; anything else is written and restarted.
    Normal,
    /// It fails with this message, leaving the unit in this state (`activating`: systemd restarts it).
    Fails {
        message: String,
        after: &'static str,
    },
}

pub struct FakeSystem {
    pub home: PathBuf,
    pub systemd: bool,
    pub loginctl: bool,
    pub linger: Mutex<bool>,
    /// `loginctl enable-/disable-linger` refused (polkit's policy): it fails with this message.
    pub linger_refused: Option<String>,
    pub unit: Mutex<UnitState>,
    pub install: Mutex<InstallOutcome>,
    pub calls: Mutex<Vec<Invocation>>,
    next_pid: Mutex<u32>,
    /// What `koecode version` says for binaries whose text does not.
    pub versions: Mutex<VecDeque<String>>,
}

impl FakeSystem {
    pub fn new(home: &Path) -> Arc<FakeSystem> {
        Arc::new(FakeSystem {
            home: home.to_path_buf(),
            systemd: true,
            loginctl: true,
            linger: Mutex::new(false),
            linger_refused: None,
            unit: Mutex::new(UnitState {
                active_state: "inactive".to_owned(),
                pid: 0,
            }),
            install: Mutex::new(InstallOutcome::Normal),
            calls: Mutex::new(Vec::new()),
            next_pid: Mutex::new(4000),
            versions: Mutex::new(VecDeque::new()),
        })
    }

    pub fn with(home: &Path, change: impl FnOnce(&mut FakeSystem)) -> Arc<FakeSystem> {
        let mut system = Arc::try_unwrap(FakeSystem::new(home)).ok().unwrap();
        change(&mut system);
        Arc::new(system)
    }

    pub fn unit_path(&self) -> PathBuf {
        self.home.join(".config/systemd/user/koecode.service")
    }

    /// The unit as the engine writes it.
    pub fn unit_text(exe: &Path, embedded: bool) -> String {
        format!(
            "[Service]\nExecStart={} serve{}\nRestart=on-failure\n",
            exe.display(),
            if embedded { " --embedded" } else { "" }
        )
    }

    /// A unit already there, in this state.
    pub fn install_unit(&self, exe: &Path, embedded: bool, active: bool) {
        std::fs::create_dir_all(self.unit_path().parent().unwrap()).unwrap();
        std::fs::write(self.unit_path(), FakeSystem::unit_text(exe, embedded)).unwrap();
        let mut unit = self.unit.lock().unwrap();
        if active {
            unit.active_state = "active".to_owned();
            unit.pid = self.new_pid();
        }
    }

    fn new_pid(&self) -> u32 {
        let mut pid = self.next_pid.lock().unwrap();
        *pid += 1;
        *pid
    }

    pub fn pid(&self) -> u32 {
        self.unit.lock().unwrap().pid
    }

    /// The commands run, as words, without the `systemctl --user show…` reads.
    pub fn commands(&self) -> Vec<Vec<String>> {
        self.calls
            .lock()
            .unwrap()
            .iter()
            .map(Invocation::words)
            .filter(|words| {
                let read = match words[0].as_str() {
                    "systemctl" => {
                        matches!(words[2].as_str(), "show" | "show-environment" | "is-active")
                    }
                    "loginctl" => words[1] == "show-user",
                    _ => matches!(
                        words
                            .iter()
                            .skip(1)
                            .take(2)
                            .map(String::as_str)
                            .collect::<Vec<_>>()[..],
                        ["version", ..] | ["service", "status"]
                    ),
                };
                !read
            })
            .collect()
    }

    pub fn installs(&self) -> Vec<Invocation> {
        self.calls
            .lock()
            .unwrap()
            .iter()
            .filter(|call| {
                call.words().get(1..3) == Some(&["service".to_owned(), "install".to_owned()][..])
            })
            .cloned()
            .collect()
    }

    fn ok(stdout: impl Into<String>) -> io::Result<RunOutput> {
        Ok(RunOutput {
            success: true,
            code: Some(0),
            stdout: stdout.into(),
            stderr: String::new(),
        })
    }

    fn fail(stderr: impl Into<String>) -> io::Result<RunOutput> {
        Ok(RunOutput {
            success: false,
            code: Some(1),
            stdout: String::new(),
            stderr: stderr.into(),
        })
    }

    fn service_install(&self, words: &[String]) -> io::Result<RunOutput> {
        let exe = PathBuf::from(&words[words.iter().position(|w| w == "--exe").unwrap() + 1]);
        match self.install.lock().unwrap().clone() {
            InstallOutcome::Fails { message, after } => {
                self.unit.lock().unwrap().active_state = after.to_owned();
                FakeSystem::fail(format!("error: {message}\n"))
            }
            InstallOutcome::Normal => {
                let text = FakeSystem::unit_text(&exe, true);
                let same = std::fs::read_to_string(self.unit_path()).ok() == Some(text.clone());
                let mut unit = self.unit.lock().unwrap();
                if same && unit.active_state == "active" {
                    return FakeSystem::ok("Service already installed and running, unchanged\n");
                }
                std::fs::create_dir_all(self.unit_path().parent().unwrap()).unwrap();
                std::fs::write(self.unit_path(), text).unwrap();
                unit.active_state = "active".to_owned();
                unit.pid = self.new_pid();
                FakeSystem::ok("Service installed\n")
            }
        }
    }
}

impl Runner for FakeSystem {
    fn run(&self, invocation: &Invocation) -> io::Result<RunOutput> {
        self.calls.lock().unwrap().push(invocation.clone());
        let words = invocation.words();
        let args: Vec<&str> = words.iter().skip(1).map(String::as_str).collect();
        match (words[0].as_str(), args.as_slice()) {
            ("systemctl", ["--user", "show-environment"]) if self.systemd => {
                FakeSystem::ok("HOME=/x\n")
            }
            ("systemctl", ["--user", ..]) if !self.systemd => {
                FakeSystem::fail("Failed to connect to bus: No medium found")
            }
            ("systemctl", ["--user", "show", "koecode.service", ..]) => {
                let unit = self.unit.lock().unwrap();
                FakeSystem::ok(format!(
                    "ActiveState={}\nMainPID={}\n",
                    unit.active_state, unit.pid
                ))
            }
            ("systemctl", ["--user", "is-active", "koecode.service"]) => {
                FakeSystem::ok(format!("{}\n", self.unit.lock().unwrap().active_state))
            }
            ("loginctl", ["show-user", _, "-p", "Linger", "--value"]) => {
                FakeSystem::ok(if *self.linger.lock().unwrap() {
                    "yes\n"
                } else {
                    "no\n"
                })
            }
            ("loginctl", [verb @ ("enable-linger" | "disable-linger"), _]) => {
                if let Some(message) = &self.linger_refused {
                    return FakeSystem::fail(message.clone());
                }
                *self.linger.lock().unwrap() = *verb == "enable-linger";
                FakeSystem::ok("")
            }
            ("id", ["-un"]) => FakeSystem::ok("ana\n"),
            (binary, ["version", "--json"]) => {
                let text = std::fs::read_to_string(binary)
                    .map_err(|_| io::Error::from(io::ErrorKind::NotFound))?;
                match text.strip_prefix("fake-engine ") {
                    Some(version) => {
                        let mut parts = version.split_whitespace();
                        FakeSystem::ok(
                            serde_json::json!({
                                "version": parts.next(),
                                "build": parts.next().map(|n| n.parse::<i64>().unwrap())
                            })
                            .to_string(),
                        )
                    }
                    None => FakeSystem::ok(""),
                }
            }
            (_, ["service", "install", ..]) => self.service_install(&words),
            (_, ["service", "status"]) => {
                let running = self.unit.lock().unwrap().active_state == "active";
                Ok(RunOutput {
                    success: running,
                    code: Some(if running { 0 } else { 3 }),
                    stdout: String::new(),
                    stderr: String::new(),
                })
            }
            _ => Err(io::Error::new(
                io::ErrorKind::NotFound,
                format!("not expected: {words:?}"),
            )),
        }
    }

    fn exists(&self, program: &str) -> bool {
        match program {
            "systemctl" => self.systemd,
            "loginctl" => self.loginctl,
            _ => false,
        }
    }

    fn engine_pid(&self, _socket: &Path) -> Option<u32> {
        let unit = self.unit.lock().unwrap();
        (unit.active_state == "active" && unit.pid != 0).then_some(unit.pid)
    }
}

/// A temporary home and an engine configuration with the engine's defaults in it (the socket in a short folder:
/// macOS's temporary folder is too long for one).
pub struct Machine {
    pub home: tempfile::TempDir,
    pub sockets: tempfile::TempDir,
}

impl Machine {
    pub fn new() -> Machine {
        Machine {
            home: tempfile::tempdir().unwrap(),
            sockets: tempfile::Builder::new()
                .prefix("koe")
                .tempdir_in("/tmp")
                .unwrap(),
        }
    }

    pub fn home(&self) -> PathBuf {
        self.home.path().to_path_buf()
    }

    pub fn host(&self, package: Package, exe: &Path) -> Host {
        Host {
            linux: true,
            windows: false,
            home: Some(self.home()),
            local_app_data: None,
            config_home: None,
            user: Some("ana".to_owned()),
            package,
            exe: Some(exe.to_path_buf()),
        }
    }

    pub fn socket(&self) -> PathBuf {
        self.sockets.path().join("engine.sock")
    }

    /// The engine's default configuration: no data folder of its own, the binary `binary`.
    pub fn config(&self, binary: &Path) -> EngineConfig {
        let state_dir = self.home().join(".local/state/koecode");
        EngineConfig {
            data_dir: None,
            socket: state_dir.join("engine.sock"),
            state_dir,
            listen: None,
            binary: binary.to_path_buf(),
            may_start: true,
        }
    }

    /// The same, with the socket in the short folder (for the tests that listen on it).
    pub fn config_with_socket(&self, binary: &Path) -> EngineConfig {
        EngineConfig {
            socket: self.socket(),
            ..self.config(binary)
        }
    }

    /// An engine answering on the short socket while the listener lives.
    pub fn engine_answering(&self) -> UnixListener {
        UnixListener::bind(self.socket()).unwrap()
    }
}
