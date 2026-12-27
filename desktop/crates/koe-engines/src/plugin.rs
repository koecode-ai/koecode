//! The Tauri adapter: the plugin `koe-engines`, and the identity store the app gives `koe-connections`.
//!
//! | Command (`plugin:koe-engines\|…`) | Answer |
//! |---|---|
//! | `identity_status` | `{ storage: 'keyring' \| 'file', state: 'ready' \| 'none' \| 'unreadable' \| 'lost' }` |
//! | `replace_lost_identity` | nothing, once there is another identity in place of the lost one; or why not |
//! | `probe_certificate` `{ host, port }` | `{ certificate }`: base64 of the DER the engine presents; or `{ kind, message }` |

use std::sync::Arc;

use base64::Engine as _;
use serde::Serialize;

use koe_connections::ClientIdentityStore;
use tauri::plugin::{Builder, TauriPlugin};
use tauri::{AppHandle, Manager, Runtime, State};

use crate::identity::{IdentityStatus, KeyringIdentityStore};
use crate::probe::{self, ProbeError};

/// The plugin's name: its commands are `plugin:koe-engines|…` and its permission `koe-engines:default`.
pub const PLUGIN_NAME: &str = "koe-engines";

/// The store that `koe-connections` uses, kept in the app's state for the identity's commands.
struct SharedIdentity(Arc<KeyringIdentityStore>);

/// The client identity store of the app, for `koe_connections::init_with`: the system's secret store, with its files
/// in the app's data.
pub fn identity_store<R: Runtime>(
    app: &AppHandle<R>,
) -> Result<Arc<dyn ClientIdentityStore>, Box<dyn std::error::Error>> {
    let dir = app.path().app_data_dir()?;
    let store = Arc::new(KeyringIdentityStore::for_app(&dir));
    app.manage(SharedIdentity(store.clone()));
    Ok(store)
}

/// The plugin.
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new(PLUGIN_NAME)
        .invoke_handler(tauri::generate_handler![
            identity_status,
            replace_lost_identity,
            probe_certificate,
            crate::discovery::browse_engines
        ])
        .build()
}

/// Where the identity is and whether it reads. The store may prompt or wait on D-Bus, so it runs off the main thread.
#[tauri::command]
async fn identity_status(store: State<'_, SharedIdentity>) -> Result<IdentityStatus, String> {
    let store = store.0.clone();
    tauri::async_runtime::spawn_blocking(move || store.status())
        .await
        .map_err(|e| e.to_string())
}

/// The user asked for another identity: the store no longer has theirs.
#[tauri::command]
async fn replace_lost_identity(store: State<'_, SharedIdentity>) -> Result<(), String> {
    let store = store.0.clone();
    tauri::async_runtime::spawn_blocking(move || store.replace_lost())
        .await
        .map_err(|e| e.to_string())?
        .map_err(|e| e.to_string())
}

/// `probe_certificate`'s answer.
#[derive(Serialize)]
struct ProbedCertificate {
    /// Base64 (standard, padded) of the DER.
    certificate: String,
}

/// The certificate the engine at `host`:`port` presents (trust on first use, before pairing by PIN). The TLS
/// connection closes before the answer: it never carries KoeWire.
#[tauri::command]
async fn probe_certificate(host: String, port: u16) -> Result<ProbedCertificate, ProbeError> {
    let der = probe::probe_certificate(&host, port, probe::PROBE_TIMEOUT).await?;
    Ok(ProbedCertificate {
        certificate: base64::engine::general_purpose::STANDARD.encode(der),
    })
}
