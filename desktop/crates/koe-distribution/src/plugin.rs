//! The Tauri adapter: the plugin `koe-distribution`.
//!
//! | Command (`plugin:koe-distribution\|…`) | Answer |
//! |---|---|
//! | `engine_service` | the [`EngineService`]: `{ mode: 'unknown' \| 'service' \| 'process', reason?, change?, detail?, exe? }` |
//! | `bundled_engine_version` | the version of the engine the app carries (`koecode version`), or `null` |
//! | `linger` | the [`Linger`]: `{ enabled, unavailable?: 'no_systemd' \| 'unsupported_system' }` |
//! | `set_linger { enabled }` | the [`LingerChange`]: `{ linger, error? }`, the state read back after the change |
//! | `autostart` | the [`Autostart`]: `{ enabled, available }` |
//! | `set_autostart { enabled }` | the [`AutostartChange`]: `{ autostart, error? }` |
//! | `update_status` | the [`UpdatesStatus`]: `{ enabled, off?, detail?, version, build, installed }` |
//! | `update_check` | the [`CheckOutcome`]: `{ outcome: 'up_to_date' \| 'available' \| 'off' \| 'error', … }` |
//! | `update_download` | the [`InstallOutcome`]: `'downloaded'`, or any of the next one's but `'restarting'` |
//! | `update_install` | the [`InstallOutcome`]: `{ outcome: 'restarting' \| 'nothing_to_install' \| 'busy' \| 'error', … }` |
//!
//! Every change of the engine's service is also the event [`ENGINE_SERVICE_EVENT`], with the same payload as
//! `engine_service`. When the plugin starts it rewrites an autostart entry that opens another path. A download's
//! progress is the event [`UPDATE_PROGRESS_EVENT`] ([`crate::updates::UpdateProgress`]).

use std::sync::OnceLock;

use koe_engine_supervisor::EngineConfig;
use tauri::plugin::{Builder, TauriPlugin};
use tauri::{AppHandle, Emitter, Manager, Runtime, State};

use crate::autostart::{Autostart, AutostartChange, AutostartControl};
use crate::engine_copy::engine_version;
use crate::linger::{Linger, LingerChange, LingerControl};
use crate::service::{EngineService, ServiceLauncher};
use crate::service_launcher;
use crate::update_plugin::Updates;
pub use crate::updates::UPDATE_PROGRESS_EVENT;
use crate::updates::{CheckOutcome, InstallOutcome, UpdatesStatus};

/// The plugin's name: its commands are `plugin:koe-distribution|…` and its permission `koe-distribution:default`.
pub const PLUGIN_NAME: &str = "koe-distribution";

/// The event of every change of how the engine runs.
pub const ENGINE_SERVICE_EVENT: &str = "koe-distribution:engine-service";

/// The plugin, over the app's [`service_launcher`].
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new(PLUGIN_NAME)
        .invoke_handler(tauri::generate_handler![
            engine_service,
            bundled_engine_version,
            linger,
            set_linger,
            autostart,
            set_autostart,
            update_status,
            update_check,
            update_download,
            update_install
        ])
        .setup(|app, _api| {
            app.manage(Updates::new(app));
            let launcher = service_launcher();
            let handle = app.clone();
            launcher.on_change(move |status| {
                let _ = handle.emit(ENGINE_SERVICE_EVENT, status);
            });
            std::thread::spawn(move || {
                if let Err(error) = (AutostartControl {
                    host: launcher.host(),
                })
                .refresh()
                {
                    eprintln!(
                        "koe-distribution: the autostart entry could not be rewritten: {error}"
                    );
                }
            });
            Ok(())
        })
        .build()
}

async fn blocking<T: Send + 'static>(
    work: impl FnOnce(&ServiceLauncher) -> T + Send + 'static,
) -> Result<T, String> {
    let launcher = service_launcher();
    // They run the system's commands: not on the IPC's thread.
    tauri::async_runtime::spawn_blocking(move || work(&launcher))
        .await
        .map_err(|e| e.to_string())
}

fn linger_control(launcher: &ServiceLauncher) -> LingerControl<'_> {
    LingerControl {
        host: launcher.host(),
        runner: launcher.runner(),
        systemd: launcher.systemd_available(),
    }
}

#[tauri::command]
fn engine_service() -> EngineService {
    service_launcher().status()
}

#[tauri::command]
async fn bundled_engine_version() -> Result<Option<crate::EngineVersion>, String> {
    static VERSION: OnceLock<Option<crate::EngineVersion>> = OnceLock::new();
    if let Some(version) = VERSION.get() {
        return Ok(version.clone());
    }
    let version = blocking(|launcher| {
        let binary = EngineConfig::from_env().ok()?.binary;
        engine_version(launcher.runner(), &binary)
    })
    .await?;
    Ok(VERSION.get_or_init(|| version).clone())
}

#[tauri::command]
async fn linger() -> Result<Linger, String> {
    blocking(|launcher| linger_control(launcher).read()).await
}

#[tauri::command]
async fn set_linger(enabled: bool) -> Result<LingerChange, String> {
    blocking(move |launcher| linger_control(launcher).set(enabled)).await
}

#[tauri::command]
async fn autostart() -> Result<Autostart, String> {
    blocking(|launcher| {
        AutostartControl {
            host: launcher.host(),
        }
        .read()
    })
    .await
}

#[tauri::command]
async fn set_autostart(enabled: bool) -> Result<AutostartChange, String> {
    blocking(move |launcher| {
        AutostartControl {
            host: launcher.host(),
        }
        .set(enabled)
    })
    .await
}

#[tauri::command]
fn update_status(updates: State<'_, Updates>) -> UpdatesStatus {
    updates.status()
}

#[tauri::command]
async fn update_check<R: Runtime>(
    app: AppHandle<R>,
    updates: State<'_, Updates>,
) -> Result<CheckOutcome, String> {
    Ok(updates.check(&app).await)
}

#[tauri::command]
async fn update_download<R: Runtime>(
    app: AppHandle<R>,
    updates: State<'_, Updates>,
) -> Result<InstallOutcome, String> {
    Ok(updates.download(&app).await)
}

#[tauri::command]
async fn update_install<R: Runtime>(
    app: AppHandle<R>,
    updates: State<'_, Updates>,
) -> Result<InstallOutcome, String> {
    Ok(updates.install(&app).await)
}
