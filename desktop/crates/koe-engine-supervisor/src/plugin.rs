//! The Tauri adapter of [`Supervisor`]: the plugin `koe-engine-supervisor`.
//!
//! | Command (`plugin:koe-engine-supervisor\|…`) | Answer |
//! |---|---|
//! | `status` | the [`Status`]: `{ state: 'adopted' \| 'started' \| 'starting' \| 'error', reason?: { kind, message }, pid?, socket? }` |
//! | `wait_for_stop` | whether the engine released its state after shutdown |
//! | `ensure` | adopts or starts the engine, and answers the [`Status`] it ends with |
//!
//! Every change of the status is also the event [`STATUS_EVENT`], with the same payload.

use std::sync::Arc;

use tauri::plugin::{Builder, TauriPlugin};
use tauri::{Emitter, Manager, Runtime, State};

use crate::config::EngineConfig;
use crate::launcher::{ChildProcessLauncher, EngineLauncher};
use crate::supervisor::{Status, Supervisor};

/// The plugin's name: its commands are `plugin:koe-engine-supervisor|…` and its permission
/// `koe-engine-supervisor:default`.
pub const PLUGIN_NAME: &str = "koe-engine-supervisor";

/// The event of every change of the status.
pub const STATUS_EVENT: &str = "koe-engine-supervisor:status";

/// The plugin with the plain way of starting the engine: a detached child process ([`ChildProcessLauncher`]).
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    init_with(Arc::new(ChildProcessLauncher))
}

/// The plugin with another way of starting the engine (`koe-distribution`'s service), chosen by the app in
/// `src-tauri/src/lib.rs`.
pub fn init_with<R: Runtime>(launcher: Arc<dyn EngineLauncher>) -> TauriPlugin<R> {
    Builder::new(PLUGIN_NAME)
        .invoke_handler(tauri::generate_handler![status, ensure, wait_for_stop])
        .setup(move |app, _api| {
            let supervisor = Arc::new(Supervisor::new(EngineConfig::from_env(), launcher));
            let handle = app.clone();
            supervisor.on_change(move |status| {
                let _ = handle.emit(STATUS_EVENT, status);
            });
            app.manage(supervisor);
            Ok(())
        })
        .build()
}

#[tauri::command]
fn status(supervisor: State<'_, Arc<Supervisor>>) -> Status {
    supervisor.status()
}

#[tauri::command]
async fn wait_for_stop(supervisor: State<'_, Arc<Supervisor>>) -> Result<bool, String> {
    let supervisor = Arc::clone(&supervisor);
    tauri::async_runtime::spawn_blocking(move || {
        supervisor.wait_for_stop(std::time::Duration::from_secs(15))
    })
    .await
    .map_err(|e| e.to_string())
}

#[tauri::command]
async fn ensure(supervisor: State<'_, Arc<Supervisor>>) -> Result<Status, String> {
    let supervisor = Arc::clone(&supervisor);
    // It waits for the engine's socket: not on the IPC's thread.
    tauri::async_runtime::spawn_blocking(move || supervisor.ensure())
        .await
        .map_err(|e| e.to_string())
}
