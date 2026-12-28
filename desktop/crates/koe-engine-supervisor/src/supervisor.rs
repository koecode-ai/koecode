//! The supervisor: adopt the engine that answers on the socket, or start one and wait for it.

use std::path::Path;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use koe_platform::local::Reach;
use serde::Serialize;

use crate::config::{ConfigError, EngineConfig, ENV_DATA_DIR};
use crate::launcher::EngineLauncher;

/// The state of the app's own engine, as the interface shows it (Settings › Advanced, the sidebar).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "state", rename_all = "snake_case")]
pub enum EngineState {
    /// Being looked for or started; also before the first [`Supervisor::ensure`].
    Starting,
    /// An engine was already answering on the socket: the app did not start it.
    Adopted,
    /// The app started it.
    Started {
        #[serde(skip_serializing_if = "Option::is_none")]
        pid: Option<u32>,
    },
    /// There is no engine, with the reason.
    Error { reason: ErrorReason },
}

/// Why there is no engine. The interface shows a localized text by `kind`; `message` is in English, for the log
/// and as the detail.
///
/// Kinds: `socket_too_long`, `no_data_dir`, `unsupported_system` (the configuration); `not_running` (a debug
/// build that only adopts, and nothing answers); `binary_missing`, `launch_failed` (the launcher); `exited` (the
/// engine ended before listening); `timeout` (it did not listen in time, or one holds the socket and does not
/// answer).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct ErrorReason {
    pub kind: &'static str,
    pub message: String,
}

impl ErrorReason {
    fn new(kind: &'static str, message: impl Into<String>) -> ErrorReason {
        ErrorReason {
            kind,
            message: message.into(),
        }
    }
}

/// The supervisor's state and the socket the interface connects to (absent when the configuration is wrong).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Status {
    #[serde(flatten)]
    pub state: EngineState,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub socket: Option<String>,
}

/// The supervisor's times.
#[derive(Debug, Clone, Copy)]
pub struct SupervisorOptions {
    /// How long an engine just started may take to listen on its socket.
    pub start_timeout: Duration,
    /// How often its socket is tried meanwhile.
    pub poll_interval: Duration,
}

impl Default for SupervisorOptions {
    fn default() -> Self {
        SupervisorOptions {
            start_timeout: Duration::from_secs(30),
            poll_interval: Duration::from_millis(50),
        }
    }
}

type Observer = Arc<dyn Fn(&Status) + Send + Sync>;

/// The app's own engine: [`ensure`](Supervisor::ensure) adopts or starts it, [`status`](Supervisor::status) says
/// how it went. It never stops an engine, neither one it adopted nor one it started.
pub struct Supervisor {
    config: Result<EngineConfig, ConfigError>,
    launcher: Arc<dyn EngineLauncher>,
    options: SupervisorOptions,
    status: Mutex<Status>,
    observers: Mutex<Vec<Observer>>,
    /// One `ensure` at a time: two would start two engines.
    ensuring: Mutex<()>,
}

impl Supervisor {
    pub fn new(
        config: Result<EngineConfig, ConfigError>,
        launcher: Arc<dyn EngineLauncher>,
    ) -> Supervisor {
        Supervisor::with_options(config, launcher, SupervisorOptions::default())
    }

    pub fn with_options(
        config: Result<EngineConfig, ConfigError>,
        launcher: Arc<dyn EngineLauncher>,
        options: SupervisorOptions,
    ) -> Supervisor {
        let status = match &config {
            Ok(config) => Status {
                state: EngineState::Starting,
                socket: Some(config.socket.display().to_string()),
            },
            Err(error) => Status {
                state: EngineState::Error {
                    reason: ErrorReason::new(error.kind(), error.to_string()),
                },
                socket: None,
            },
        };
        Supervisor {
            config,
            launcher,
            options,
            status: Mutex::new(status),
            observers: Mutex::new(Vec::new()),
            ensuring: Mutex::new(()),
        }
    }

    /// The configuration, when it is right.
    pub fn config(&self) -> Option<&EngineConfig> {
        self.config.as_ref().ok()
    }

    /// After transport close the engine still owns its state while stopping sessions.
    pub fn wait_for_stop(&self, timeout: Duration) -> bool {
        use std::fs::{File, TryLockError};

        let Some(config) = self.config() else {
            return false;
        };
        let Ok(lock) = File::options()
            .read(true)
            .write(true)
            .open(config.state_dir.join("engine.lock"))
        else {
            return false;
        };
        let deadline = Instant::now() + timeout;
        loop {
            match lock.try_lock() {
                Ok(()) => return true,
                Err(TryLockError::Error(_)) => return false,
                Err(TryLockError::WouldBlock) => {}
            }
            if Instant::now() >= deadline {
                return false;
            }
            std::thread::sleep(self.options.poll_interval);
        }
    }

    /// The state now.
    pub fn status(&self) -> Status {
        self.status.lock().unwrap().clone()
    }

    /// Hears every change of the state, from the thread that makes it.
    pub fn on_change(&self, observer: impl Fn(&Status) + Send + Sync + 'static) {
        self.observers.lock().unwrap().push(Arc::new(observer));
    }

    /// Makes sure the engine is there: adopts the one that answers on the socket, or starts one and waits until it
    /// listens. It blocks meanwhile (at most the start timeout). Asked again, it keeps an engine that still
    /// answers as it was (`adopted` or `started`), and looks for or starts one when it no longer does. A launcher
    /// that [manages the running engine](EngineLauncher::manages_running_engine) is asked also when one answers:
    /// it keeps it (adopted) or replaces it (started).
    pub fn ensure(&self) -> Status {
        let _one = self.ensuring.lock().unwrap();
        let config = match &self.config {
            Ok(config) => config,
            // Nothing to try: the status already says why.
            Err(_) => return self.status(),
        };

        let running = match koe_platform::local::reach(&config.socket) {
            Reach::Answers => true,
            Reach::Absent => false,
            // Another engine would find this one's lock and end: say why there is none instead.
            Reach::Stuck => {
                return self.fail(
                    "timeout",
                    format!(
                        "an engine holds {} but did not answer in {} s",
                        config.socket.display(),
                        koe_platform::local::ANSWER_LIMIT.as_secs()
                    ),
                )
            }
        };
        if running && !(config.may_start && self.launcher.manages_running_engine()) {
            return self.keep_or_adopt();
        }
        if !running {
            self.set(EngineState::Starting);
            if !config.may_start {
                return self.fail(
                    "not_running",
                    format!(
                        "no engine answers on {} and a debug build only starts one with {ENV_DATA_DIR}",
                        config.socket.display()
                    ),
                );
            }
        }

        let mut engine = match self.launcher.launch(config) {
            Ok(engine) => engine,
            // The engine that answers is still there: the launcher only failed to bring its service up to date.
            Err(_) if running => return self.keep_or_adopt(),
            Err(error) => return self.fail(error.kind(), error.to_string()),
        };
        if engine.adopted() {
            engine.detach();
            return self.keep_or_adopt();
        }
        let deadline = Instant::now() + self.options.start_timeout;
        loop {
            if answers(&config.socket) {
                let pid = engine.pid();
                engine.detach();
                return self.set(EngineState::Started { pid });
            }
            if let Some(how) = engine.exited() {
                return self.fail(
                    "exited",
                    format!("the engine ended before listening: {how}"),
                );
            }
            if Instant::now() >= deadline {
                // It stays running: it may only be slow, and the next `ensure` adopts it.
                engine.detach();
                return self.fail(
                    "timeout",
                    format!(
                        "the engine did not listen on {} in {} s",
                        config.socket.display(),
                        self.options.start_timeout.as_secs()
                    ),
                );
            }
            std::thread::sleep(self.options.poll_interval);
        }
    }

    /// An engine answers: it stays as it was (`adopted` or `started`), or it is adopted.
    fn keep_or_adopt(&self) -> Status {
        let current = self.status();
        match current.state {
            EngineState::Adopted | EngineState::Started { .. } => current,
            _ => self.set(EngineState::Adopted),
        }
    }

    fn fail(&self, kind: &'static str, message: String) -> Status {
        self.set(EngineState::Error {
            reason: ErrorReason::new(kind, message),
        })
    }

    fn set(&self, state: EngineState) -> Status {
        let status = {
            let mut current = self.status.lock().unwrap();
            if current.state == state {
                return current.clone();
            }
            current.state = state;
            current.clone()
        };
        let observers = self.observers.lock().unwrap().clone();
        for observer in observers {
            observer(&status);
        }
        status
    }
}

/// Whether an engine answers on `socket` (`koe_platform::local::answers`): something accepts connections there. A
/// socket file nobody listens on (an engine that died) refuses them.
fn answers(socket: &Path) -> bool {
    koe_platform::local::answers(socket)
}
