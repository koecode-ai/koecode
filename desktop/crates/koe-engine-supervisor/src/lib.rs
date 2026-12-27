//! `koe-engine-supervisor`: the app's own engine.
//!
//! When the app opens, [`Supervisor::ensure`] adopts the engine that already answers on the configured socket or,
//! when there is none, starts the sidecar as a separate process that outlives the app. It tells its [`Status`]
//! (`adopted`, `started`, `starting`, or `error` with its reason) at every change, and it never stops an engine:
//! «Salir y detener las sesiones» is the interface's `engine.shutdown` (`@koe/shell`, `quit.ts`).
//!
//! - [`config`]: where the engine lives (`KOE_ENGINE_DATA_DIR`, `KOE_ENGINE_SOCKET`, `KOE_ENGINE_LISTEN`,
//!   `KOE_ENGINE_BIN`, else the engine's own defaults) and the socket's length check. A debug build without
//!   `KOE_ENGINE_DATA_DIR` only adopts, so that developing never starts an engine over the user's data.
//! - [`launcher`]: **the one place that decides how the engine is started** ([`EngineLauncher`]):
//!   [`ChildProcessLauncher`], a detached child process, or another one the app picks in `src-tauri/src/lib.rs`
//!   with [`init_with`] (`koe-distribution`'s systemd user unit).
//! - The Tauri plugin ([`init`], feature `tauri`): commands `status` and `ensure`, event [`STATUS_EVENT`].

pub mod config;
pub mod launcher;
mod supervisor;

#[cfg(feature = "tauri")]
mod plugin;

pub use config::{
    max_socket_path, sidecar_name, ConfigError, EngineConfig, Environment, Os, ENV_BIN,
    ENV_DATA_DIR, ENV_LISTEN, ENV_SOCKET, SIDECAR_NAME, SOCKET_NAME,
};
pub use launcher::{
    ChildProcessLauncher, EngineLauncher, LaunchError, LaunchedEngine, SIDECAR_LOG_NAME,
};
pub use supervisor::{EngineState, ErrorReason, Status, Supervisor, SupervisorOptions};

#[cfg(feature = "tauri")]
pub use plugin::{init, init_with, PLUGIN_NAME, STATUS_EVENT};
