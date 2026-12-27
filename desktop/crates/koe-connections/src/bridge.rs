//! The test bridge's protocol (`koe-conn-bridge`): the same [`Connections`] API as the
//! Tauri plugin, over stdin/stdout, so that tests in Node go through the real Rust core without a window.
//!
//! Candidate commands and frames carry the handle in `engineId` (including the raw send header).
//! The logical engine is in the open target and in `tunnel_forward`, alongside its selected handle.
//!
//! Every message, both ways, is `u32` big-endian length of the rest, then one byte of kind, then its payload:
//!
//! - kind `0`, **frame**: `u16` big-endian length of the `engineId`, the `engineId` (UTF-8), then the frame as it is.
//!   In: send it to that engine. Out: a frame from that engine.
//! - kind `1`, **control**: JSON (UTF-8).
//!   - In, requests: `{id, op:'open', engineId, target, headers?}`, `{id, op:'close', engineId}`,
//!     `{id, op:'peer_certificates', engineId}`, `{id, op:'client_identity_spki'}`,
//!     `{id, op:'client_certificate_sha256'}`,
//!     `{id, op:'tunnel_forward', engineId, handle?, port}`. Any other `op` goes to the bridge's [`Extension`], which crates
//!     above this one give (the binary's, in `koe-tunnel-proxy`, adds the pages' proxies).
//!   - Out, replies: `{id, ok:true, result}` or `{id, ok:false, error:{kind, message}}` (as the plugin's).
//!   - Out, events: `{event:'opened', engineId, transport, host?}`,
//!     `{event:'forward_refused', engineId}`, `{event:'closed', engineId, reason}` (the same
//!     notices as the plugin's `Channel`), and `{event:'send_failed', engineId, error}` for a frame that could not be
//!     sent.
//!
//! A connection's frames and its `opened`/`closed` come out in order. An event may come out before the reply to the
//! request that caused it (`opened` before `open`'s reply); `close`'s `closed` always comes before its reply.

use std::collections::BTreeMap;
use std::future::Future;
use std::pin::Pin;

use serde::{Deserialize, Serialize};
use tokio::io::{AsyncRead, AsyncReadExt as _, AsyncWrite, AsyncWriteExt as _};
use tokio::sync::mpsc;

use crate::api::{ApiError, PeerCertificatesJson};
use crate::connection::{Connections, EngineId, Event, Notice, Target};

pub const KIND_FRAME: u8 = 0;
pub const KIND_CONTROL: u8 = 1;

/// The largest message the bridge reads (a frame over the engine's limit is the engine's to refuse).
pub const MAX_MESSAGE_BYTES: usize = 128 << 20;

/// One message of the bridge.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Message {
    Frame { engine_id: EngineId, frame: Vec<u8> },
    Control(serde_json::Value),
}

impl Message {
    pub fn encode(&self) -> Vec<u8> {
        let (kind, payload) = match self {
            Message::Frame { engine_id, frame } => {
                let id = engine_id.as_bytes();
                let mut payload = Vec::with_capacity(2 + id.len() + frame.len());
                payload.extend_from_slice(&(id.len() as u16).to_be_bytes());
                payload.extend_from_slice(id);
                payload.extend_from_slice(frame);
                (KIND_FRAME, payload)
            }
            Message::Control(value) => {
                (KIND_CONTROL, serde_json::to_vec(value).unwrap_or_default())
            }
        };
        let mut out = Vec::with_capacity(5 + payload.len());
        out.extend_from_slice(&((payload.len() + 1) as u32).to_be_bytes());
        out.push(kind);
        out.extend_from_slice(&payload);
        out
    }

    /// Reads one message; `Ok(None)` at the end of the stream.
    pub async fn read(input: &mut (impl AsyncRead + Unpin)) -> std::io::Result<Option<Message>> {
        let mut len = [0u8; 4];
        match input.read_exact(&mut len).await {
            Ok(_) => {}
            Err(e) if e.kind() == std::io::ErrorKind::UnexpectedEof => return Ok(None),
            Err(e) => return Err(e),
        }
        let len = u32::from_be_bytes(len) as usize;
        if len == 0 || len > MAX_MESSAGE_BYTES {
            return Err(invalid(format!("message length {len}")));
        }
        let mut body = vec![0u8; len];
        input.read_exact(&mut body).await?;
        let payload = &body[1..];
        match body[0] {
            KIND_FRAME => {
                if payload.len() < 2 {
                    return Err(invalid("frame without engineId"));
                }
                let id_len = u16::from_be_bytes([payload[0], payload[1]]) as usize;
                let id = payload
                    .get(2..2 + id_len)
                    .ok_or_else(|| invalid("short engineId"))?;
                let engine_id =
                    String::from_utf8(id.to_vec()).map_err(|_| invalid("engineId is not UTF-8"))?;
                Ok(Some(Message::Frame {
                    engine_id,
                    frame: payload[2 + id_len..].to_vec(),
                }))
            }
            KIND_CONTROL => serde_json::from_slice(payload)
                .map(|v| Some(Message::Control(v)))
                .map_err(|e| invalid(e.to_string())),
            kind => Err(invalid(format!("unknown kind {kind}"))),
        }
    }
}

fn invalid(message: impl Into<String>) -> std::io::Error {
    std::io::Error::new(std::io::ErrorKind::InvalidData, message.into())
}

#[derive(Deserialize)]
#[serde(tag = "op", rename_all = "snake_case", rename_all_fields = "camelCase")]
enum Request {
    Open {
        engine_id: EngineId,
        target: Target,
        #[serde(default)]
        headers: BTreeMap<String, String>,
    },
    Close {
        engine_id: EngineId,
    },
    PeerCertificates {
        engine_id: EngineId,
    },
    ClientIdentitySpki,
    ClientCertificateSha256,
    TunnelForward {
        handle: Option<String>,
        engine_id: EngineId,
        port: Option<u16>,
    },
}

/// The answer of an [`Extension`] to one request.
pub type ExtensionAnswer =
    Pin<Box<dyn Future<Output = Result<serde_json::Value, ApiError>> + Send>>;

/// Requests of the bridge beyond the [`Connections`] API, answered by a crate above this one with the same
/// [`Connections`] (the tunnel proxy's, which depends on this crate).
pub trait Extension: Send + 'static {
    /// Answers `request`, whose `op` is not one of the bridge's own; `None` when it is not one of the extension's
    /// either (the bridge answers `bad_request`). The bridge waits for the answer before reading on.
    fn handle(
        &mut self,
        connections: &Connections,
        op: &str,
        request: &serde_json::Value,
    ) -> Option<ExtensionAnswer>;
}

/// No requests beyond the [`Connections`] API.
pub struct NoExtension;

impl Extension for NoExtension {
    fn handle(
        &mut self,
        _: &Connections,
        _: &str,
        _: &serde_json::Value,
    ) -> Option<ExtensionAnswer> {
        None
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct EventOut<'a> {
    engine_id: &'a str,
    #[serde(flatten)]
    notice: Notice,
}

/// Serves `connections` over `input`/`output` until `input` ends (then every connection is closed). Errors of a
/// malformed message end it too.
pub async fn serve(
    connections: Connections,
    input: impl AsyncRead + Unpin,
    output: impl AsyncWrite + Unpin + Send + 'static,
) -> std::io::Result<()> {
    serve_with(connections, input, output, NoExtension).await
}

/// [`serve`], with the requests of `extension` too.
pub async fn serve_with(
    connections: Connections,
    mut input: impl AsyncRead + Unpin,
    mut output: impl AsyncWrite + Unpin + Send + 'static,
    mut extension: impl Extension,
) -> std::io::Result<()> {
    let (out, mut out_rx) = mpsc::unbounded_channel::<Message>();
    let writer = tokio::spawn(async move {
        while let Some(message) = out_rx.recv().await {
            output.write_all(&message.encode()).await?;
            // Flushes once the queue is drained, so a burst of frames goes in few writes.
            if out_rx.is_empty() {
                output.flush().await?;
            }
        }
        output.flush().await
    });

    let result = loop {
        let message = match Message::read(&mut input).await {
            Ok(Some(message)) => message,
            Ok(None) => break Ok(()),
            Err(e) => break Err(e),
        };
        match message {
            Message::Frame { engine_id, frame } => {
                if let Err(e) = connections.send(&engine_id, frame) {
                    let error = ApiError::from(e);
                    let _ = out.send(Message::Control(serde_json::json!({
                        "event": "send_failed", "engineId": engine_id, "error": error,
                    })));
                }
            }
            Message::Control(value) => {
                let id = value.get("id").cloned().unwrap_or(serde_json::Value::Null);
                let reply = match serde_json::from_value::<Request>(value.clone()) {
                    Ok(request) => handle(&connections, request, &out),
                    Err(e) => {
                        let op = value.get("op").and_then(serde_json::Value::as_str);
                        match op.and_then(|op| extension.handle(&connections, op, &value)) {
                            Some(answer) => answer.await,
                            None => Err(ApiError::new("bad_request", e)),
                        }
                    }
                };
                let reply = match reply {
                    Ok(result) => serde_json::json!({ "id": id, "ok": true, "result": result }),
                    Err(error) => serde_json::json!({ "id": id, "ok": false, "error": error }),
                };
                let _ = out.send(Message::Control(reply));
            }
        }
    };
    connections.close_all();
    drop(out);
    match writer.await {
        Ok(written) => result.and(written),
        Err(e) => Err(std::io::Error::other(e)),
    }
}

fn handle(
    connections: &Connections,
    request: Request,
    out: &mpsc::UnboundedSender<Message>,
) -> Result<serde_json::Value, ApiError> {
    match request {
        Request::Open {
            engine_id,
            target,
            headers,
        } => {
            let out = out.clone();
            let id = engine_id.clone();
            let sink = move |event: Event| {
                let message = match event {
                    Event::Frame(frame) => Message::Frame {
                        engine_id: id.clone(),
                        frame,
                    },
                    other => {
                        let Some(notice) = other.notice() else {
                            return true;
                        };
                        let value = serde_json::to_value(EventOut {
                            engine_id: &id,
                            notice,
                        })
                        .unwrap_or_default();
                        let mut value = value;
                        // `type` of the notice is `event` here, beside the replies' `id`.
                        if let Some(map) = value.as_object_mut() {
                            if let Some(kind) = map.remove("type") {
                                map.insert("event".into(), kind);
                            }
                        }
                        Message::Control(value)
                    }
                };
                out.send(message).is_ok()
            };
            connections.open(&engine_id, target, headers, sink)?;
            Ok(serde_json::Value::Null)
        }
        Request::Close { engine_id } => Ok(serde_json::Value::Bool(connections.close(&engine_id))),
        Request::PeerCertificates { engine_id } => {
            let certs = PeerCertificatesJson::from(connections.peer_certificates(&engine_id)?);
            Ok(serde_json::to_value(certs).unwrap_or_default())
        }
        Request::ClientIdentitySpki => Ok(serde_json::Value::String(
            connections.client_identity_spki()?,
        )),
        Request::ClientCertificateSha256 => Ok(serde_json::Value::String(
            connections.client_certificate_sha256()?,
        )),
        Request::TunnelForward {
            engine_id,
            handle,
            port,
        } => {
            connections.route_tunnels(&engine_id, handle.as_deref(), port)?;
            Ok(serde_json::Value::Null)
        }
    }
}
