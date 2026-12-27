//! `koe-distribution`: how the installed app lives on Linux and Windows.
//!
//! - [`service`]: the app's engine as a service of the user's session, a systemd user unit or Windows' scheduled
//!   task ([`ServiceLauncher`], the launcher the app gives the supervisor), or a separate process when there is
//!   none, saying why ([`EngineService`]).
//! - [`engine_copy`]: the engine's version, and the stable copy of the engine the service runs (the AppImage's in
//!   `~/.local/lib/koecode/`, Windows' in `%LOCALAPPDATA%\KoeCode\engine\bin\`).
//! - [`linger`]: keeping the engine running with the user's session closed (`loginctl enable-linger`).
//! - [`autostart`]: the app's entry in `~/.config/autostart/`.
//! - [`updates`]: whether the app offers updates (its build, its configuration, how it was installed) and what an
//!   update tells the user; Tauri's updater does the rest (`src/update_plugin.rs`).
//! - The Tauri plugin ([`init`], feature `tauri`), whose commands are in `src/plugin.rs`.

pub mod autostart;
pub mod engine_copy;
pub mod host;
pub mod linger;
pub mod runner;
pub mod service;
pub mod unit;
pub mod updates;

#[cfg(feature = "tauri")]
mod plugin;
#[cfg(feature = "tauri")]
mod update_plugin;

use std::sync::{Arc, OnceLock};

pub use autostart::{Autostart, AutostartChange, AutostartControl};
pub use engine_copy::{engine_version, ensure_stable_copy, parse_version_output, CopyOutcome};
pub use host::{Host, Package};
pub use linger::{Linger, LingerChange, LingerControl, LingerUnavailable};
pub use runner::{Invocation, RunOutput, Runner, SystemRunner};
pub use service::{
    EngineMode, EngineService, ProcessReason, ServiceLauncher, ServiceManager, UnitChange,
};

#[cfg(feature = "tauri")]
pub use plugin::{init, ENGINE_SERVICE_EVENT, PLUGIN_NAME, UPDATE_PROGRESS_EVENT};

/// The app's one [`ServiceLauncher`], over this process's [`Host`]: the supervisor starts the engine with it
/// ([`engine_launcher`]) and the plugin tells its state.
pub fn service_launcher() -> Arc<ServiceLauncher> {
    static LAUNCHER: OnceLock<Arc<ServiceLauncher>> = OnceLock::new();
    Arc::clone(LAUNCHER.get_or_init(|| {
        Arc::new(ServiceLauncher::new(
            Host::current(),
            Arc::new(SystemRunner),
        ))
    }))
}

/// The launcher the app gives the supervisor: `koe_engine_supervisor::init_with(koe_distribution::engine_launcher())`.
pub fn engine_launcher() -> Arc<dyn koe_engine_supervisor::EngineLauncher> {
    service_launcher()
}
