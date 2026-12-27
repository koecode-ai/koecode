//! The Tauri adapter: the plugin `koe-account`.
//!
//! | Command (`plugin:koe-account\|…`) | Answer |
//! |---|---|
//! | `service` | `{ audience, keys, allow_test_key, platform }`: the build's service, without its address |
//! | `installation` | `{ spki, fingerprint }`: base64 of the key's SPKI (DER) and its id; the key is made on first use |
//! | `sign` `{ message }` | base64 of the DER signature of `message`'s UTF-8 bytes |
//! | `request` `{ path, headers, body }` | `{ status, body, retry_after }`, or `{ kind: 'refused' \| 'unreachable' }` |
//! | `record_read` / `record_write` `{ record }` / `record_delete` | the account record |
//!
//! A key error is `{ kind: 'no_store' \| 'unreadable' \| 'corrupt' \| 'generate' }`. The store may prompt or wait on
//! D-Bus, so every call to it runs off the main thread.

use std::sync::{Arc, Mutex};

use base64::Engine as _;
use serde::Serialize;
use tauri::plugin::{Builder, TauriPlugin};
use tauri::{Manager, Runtime, State};

use crate::door::{Door, DoorError, DoorResponse};
use crate::key::{InstallationKey, KeyError};
use crate::record::{AccountRecord, RecordError};
use crate::service::Service;

/// The plugin's name: its commands are `plugin:koe-account|…` and its permission `koe-account:default`.
pub const PLUGIN_NAME: &str = "koe-account";

struct Account {
    door: Result<Arc<Door>, String>,
    key: Mutex<Option<Arc<InstallationKey>>>,
    record: Arc<AccountRecord>,
}

/// The plugin.
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new(PLUGIN_NAME)
        .setup(|app, _| {
            let door = Service::of_app()
                .map_err(|e| e.to_string())
                .and_then(Door::new)
                .map(Arc::new);
            app.manage(Account {
                door,
                key: Mutex::new(None),
                record: Arc::new(AccountRecord::system()),
            });
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            service,
            installation,
            sign,
            request,
            record_read,
            record_write,
            record_delete
        ])
        .build()
}

#[derive(Debug, Serialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
enum Failure {
    NoStore,
    Unreadable,
    Corrupt,
    Generate,
    TooLarge,
    Refused,
    Unreachable,
    Unavailable { message: String },
}

impl From<KeyError> for Failure {
    fn from(e: KeyError) -> Self {
        match e {
            KeyError::NoStore => Failure::NoStore,
            KeyError::Unreadable => Failure::Unreadable,
            KeyError::Corrupt => Failure::Corrupt,
            KeyError::Generate => Failure::Generate,
        }
    }
}

impl From<RecordError> for Failure {
    fn from(e: RecordError) -> Self {
        match e {
            RecordError::NoStore => Failure::NoStore,
            RecordError::Unreadable | RecordError::NotText => Failure::Unreadable,
            RecordError::TooLarge => Failure::TooLarge,
        }
    }
}

impl From<DoorError> for Failure {
    fn from(e: DoorError) -> Self {
        match e {
            DoorError::Refused(_) => Failure::Refused,
            DoorError::Unreachable => Failure::Unreachable,
        }
    }
}

fn joined<T>(result: Result<Result<T, Failure>, tauri::Error>) -> Result<T, Failure> {
    result.map_err(|e| Failure::Unavailable {
        message: e.to_string(),
    })?
}

/// The key, loaded once and kept for the app's life.
fn key(account: &Account) -> Result<Arc<InstallationKey>, Failure> {
    let mut held = account.key.lock().unwrap_or_else(|e| e.into_inner());
    if let Some(key) = held.as_ref() {
        return Ok(key.clone());
    }
    let key = Arc::new(InstallationKey::load_or_create(
        InstallationKey::system_slot().as_ref(),
    )?);
    *held = Some(key.clone());
    Ok(key)
}

fn door(account: &Account) -> Result<Arc<Door>, Failure> {
    account
        .door
        .clone()
        .map_err(|message| Failure::Unavailable { message })
}

#[derive(Serialize)]
struct ServiceAnswer {
    audience: String,
    keys: Vec<String>,
    allow_test_key: bool,
    platform: &'static str,
}

#[tauri::command]
fn service(account: State<'_, Account>) -> Result<ServiceAnswer, Failure> {
    let service = door(&account)?.service().clone();
    Ok(ServiceAnswer {
        audience: service.audience,
        keys: service.keys,
        allow_test_key: service.allow_test_key,
        platform: crate::platform(),
    })
}

#[derive(Serialize)]
struct Installation {
    spki: String,
    fingerprint: String,
}

#[tauri::command]
async fn installation<R: Runtime>(app: tauri::AppHandle<R>) -> Result<Installation, Failure> {
    joined(
        tauri::async_runtime::spawn_blocking(move || {
            let key = key(&app.state::<Account>())?;
            Ok(Installation {
                spki: base64::engine::general_purpose::STANDARD.encode(key.spki()),
                fingerprint: key.fingerprint(),
            })
        })
        .await,
    )
}

#[tauri::command]
async fn sign<R: Runtime>(app: tauri::AppHandle<R>, message: String) -> Result<String, Failure> {
    joined(
        tauri::async_runtime::spawn_blocking(move || {
            let key = key(&app.state::<Account>())?;
            Ok(base64::engine::general_purpose::STANDARD.encode(key.sign(message.as_bytes())?))
        })
        .await,
    )
}

#[tauri::command]
async fn request(
    account: State<'_, Account>,
    path: String,
    headers: Vec<(String, String)>,
    body: String,
) -> Result<DoorResponse, Failure> {
    let door = door(&account)?;
    Ok(door.post(&path, &headers, body).await?)
}

#[tauri::command]
async fn record_read(account: State<'_, Account>) -> Result<Option<String>, Failure> {
    let record = account.record.clone();
    joined(tauri::async_runtime::spawn_blocking(move || Ok(record.read()?)).await)
}

#[tauri::command]
async fn record_write(account: State<'_, Account>, record: String) -> Result<(), Failure> {
    let store = account.record.clone();
    joined(tauri::async_runtime::spawn_blocking(move || Ok(store.write(&record)?)).await)
}

#[tauri::command]
async fn record_delete(account: State<'_, Account>) -> Result<(), Failure> {
    let record = account.record.clone();
    joined(tauri::async_runtime::spawn_blocking(move || Ok(record.delete()?)).await)
}
