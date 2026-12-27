//! The Tauri adapter of [`Connections`]: the plugin `koe-connections`, with one
//! `Channel` per connection carrying its frames as raw binary bodies (`ArrayBuffer`) and its `opened`/`closed`
//! notices as JSON, in order. `@koe/koewire-client` is its only caller.
//!
//! Candidate commands and frames carry the handle in `engineId` (including the raw send header).
//! The logical engine is in the open target and in `tunnel_forward`, alongside its selected handle.
//!
//! | Command (`plugin:koe-connections\|…`) | Arguments | Answer |
//! |---|---|---|
//! | `open` | `{ engineId, target, headers?, onEvent: Channel }` | nothing; the outcome comes to `onEvent` |
//! | `send` | raw binary body (the frame), header `koe-engine-id` | nothing, or `not_open` |
//! | `close` | `{ engineId }` | whether there was a connection |
//! | `direct_network` | `{ engineId }` | selected direct interface category or null |
//! | `peer_certificates` | `{ engineId }` | `{ server, client }`: base64 of each DER |
//! | `client_identity_spki` | — | the client identity's SPKI pin, hex |
//! | `client_certificate_sha256` | — | the SHA-256 of the client identity's certificate, hex: its forwards' identity |
//! | `tunnel_forward` | `{ engineId, handle?, port }` | nothing; the local port of the engine's tunnels forward (`remote.forward` with `tunnels`), `null` to clear it |
//!
//! Errors are `{ kind, message }` ([`ApiError`]). When the page (re)loads every connection is closed: the new page
//! opens its own.

use std::collections::BTreeMap;
use std::sync::Arc;

use tauri::ipc::{Channel, InvokeBody, InvokeResponseBody, Request};
use tauri::plugin::{Builder, TauriPlugin};
use tauri::webview::PageLoadEvent;
use tauri::{AppHandle, Manager, Runtime, State};

use crate::api::{ApiError, PeerCertificatesJson};
use crate::connection::{ConnectionConfig, Connections, Event, Target};
use crate::identity::{ClientIdentityStore, FileIdentityStore};

/// The plugin's name: its commands are `plugin:koe-connections|…` and its permission `koe-connections:default`.
pub const PLUGIN_NAME: &str = "koe-connections";

/// The header of `send` with the engine's id.
pub const ENGINE_ID_HEADER: &str = "koe-engine-id";

/// The plugin with the client identity in a `0600` file in the app's data directory.
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    init_with(|app| {
        let dir = app.path().app_data_dir()?;
        Ok(Arc::new(FileIdentityStore::in_dir(&dir)) as Arc<dyn ClientIdentityStore>)
    })
}

/// The plugin with another client identity store (`koe-engines`' one), chosen by the app in `src-tauri/src/lib.rs`.
pub fn init_with<R: Runtime, F>(identity: F) -> TauriPlugin<R>
where
    F: FnOnce(&AppHandle<R>) -> Result<Arc<dyn ClientIdentityStore>, Box<dyn std::error::Error>>
        + Send
        + 'static,
{
    Builder::new(PLUGIN_NAME)
        .invoke_handler(tauri::generate_handler![
            open,
            send,
            close,
            peer_certificates,
            direct_network,
            client_identity_spki,
            client_certificate_sha256,
            tunnel_forward
        ])
        .setup(move |app, _api| {
            let store = identity(app)?;
            let tauri::async_runtime::RuntimeHandle::Tokio(runtime) =
                tauri::async_runtime::handle();
            app.manage(Connections::new(
                store,
                ConnectionConfig::default(),
                runtime,
            ));
            Ok(())
        })
        .on_page_load(|webview, payload| {
            if payload.event() == PageLoadEvent::Started {
                if let Some(connections) = webview.try_state::<Connections>() {
                    connections.close_all();
                }
            }
        })
        .on_drop(|app| {
            if let Some(connections) = app.try_state::<Connections>() {
                connections.close_all();
            }
        })
        .build()
}

#[tauri::command]
async fn open(
    connections: State<'_, Connections>,
    engine_id: String,
    target: Target,
    headers: Option<BTreeMap<String, String>>,
    on_event: Channel<InvokeResponseBody>,
) -> Result<(), ApiError> {
    let sink = move |event: Event| {
        let body = match event {
            Event::Frame(frame) => InvokeResponseBody::Raw(frame),
            other => match other.notice().and_then(|n| serde_json::to_string(&n).ok()) {
                Some(json) => InvokeResponseBody::Json(json),
                None => return true,
            },
        };
        on_event.send(body).is_ok()
    };
    connections.open(&engine_id, target, headers.unwrap_or_default(), sink)?;
    Ok(())
}

#[tauri::command]
async fn send(connections: State<'_, Connections>, request: Request<'_>) -> Result<(), ApiError> {
    let engine_id = request
        .headers()
        .get(ENGINE_ID_HEADER)
        .and_then(|v| v.to_str().ok())
        .ok_or_else(|| ApiError::new("bad_request", format!("no {ENGINE_ID_HEADER} header")))?;
    let InvokeBody::Raw(frame) = request.body() else {
        return Err(ApiError::new(
            "bad_request",
            "the frame must be a raw binary body",
        ));
    };
    connections.send(engine_id, frame.clone())?;
    Ok(())
}

#[tauri::command]
async fn close(connections: State<'_, Connections>, engine_id: String) -> Result<bool, ApiError> {
    Ok(connections.close(&engine_id))
}

#[tauri::command]
async fn peer_certificates(
    connections: State<'_, Connections>,
    engine_id: String,
) -> Result<PeerCertificatesJson, ApiError> {
    Ok(connections.peer_certificates(&engine_id)?.into())
}

#[tauri::command]
async fn tunnel_forward(
    handle: Option<String>,
    connections: State<'_, Connections>,
    engine_id: String,
    port: Option<u16>,
) -> Result<(), ApiError> {
    connections.route_tunnels(&engine_id, handle.as_deref(), port)?;
    Ok(())
}

#[tauri::command]
async fn client_certificate_sha256(
    connections: State<'_, Connections>,
) -> Result<String, ApiError> {
    Ok(connections.client_certificate_sha256()?)
}

#[tauri::command]
async fn client_identity_spki(connections: State<'_, Connections>) -> Result<String, ApiError> {
    Ok(connections.client_identity_spki()?)
}

#[tauri::command]
async fn direct_network(
    connections: State<'_, Connections>,
    engine_id: String,
) -> Result<Option<&'static str>, ApiError> {
    let connections = connections.inner().clone();
    Ok(
        tokio::task::spawn_blocking(move || connections.direct_network(&engine_id))
            .await
            .ok()
            .flatten(),
    )
}
