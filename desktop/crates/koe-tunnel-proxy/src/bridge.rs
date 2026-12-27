//! The pages' proxies in the test bridge (`koe-conn-bridge`): the requests the bridge's [`Extension`] adds to the
//! connections' (`koe_connections::bridge`), so that Node tests reach a remote engine's loopback through the same
//! [`TunnelProxy`] and tunnel dialer as a page's web view, with an HTTP client of their own in its place.
//!
//! - `{id, op:'tunnel_proxy_start', engineId}`: starts the proxy of a page of `engineId`, with the bridge's
//!   [`Connections`] as its tunnel dialer and the system's TCP as its direct one. Replies
//!   `{proxyId, port, username, password}`: the web view's part, which a test plays (the credentials only go back to
//!   the test that asked).
//! - `{id, op:'tunnel_proxy_dials', proxyId}`: what the proxy dialled, in order:
//!   `{tunnels: [{engineId, port}], direct: [{host, port}]}` (a tunnel asked of the engine, or a direct connection from
//!   this computer).
//! - `{id, op:'tunnel_proxy_refusal', proxyId, port}`: [`TunnelProxy::refusal`] (`port_not_served`,
//!   `too_many_connections`, `engine_offline` or null).
//! - `{id, op:'tunnel_proxy_stop', proxyId}`: drops the proxy (its connections close); replies whether it was there.

use std::collections::HashMap;
use std::io;
use std::sync::{Arc, Mutex};

use koe_connections::api::ApiError;
use koe_connections::bridge::{Extension, ExtensionAnswer};
use koe_connections::{Connections, TunnelError};
use serde_json::{json, Value};

use crate::dial::{BoxFuture, ByteStream, Dialed, DirectDialer, SystemDialer, TunnelDialer};
use crate::page::RefusalCause;
use crate::proxy::{ProxyOptions, TunnelProxy};

/// The bridge's pages' proxies, by the id each one's start replied.
#[derive(Default)]
pub struct ProxyExtension {
    pages: Arc<Mutex<HashMap<u64, Page>>>,
    next_id: u64,
}

struct Page {
    proxy: TunnelProxy,
    dials: Arc<Dials>,
}

/// What one proxy dialled.
#[derive(Default)]
struct Dials {
    tunnels: Mutex<Vec<(String, u16)>>,
    direct: Mutex<Vec<(String, u16)>>,
}

impl Extension for ProxyExtension {
    fn handle(
        &mut self,
        connections: &Connections,
        op: &str,
        request: &Value,
    ) -> Option<ExtensionAnswer> {
        let pages = self.pages.clone();
        let answer: Result<Value, ApiError> = match op {
            "tunnel_proxy_start" => {
                let engine = match string(request, "engineId") {
                    Ok(engine) => engine,
                    Err(e) => return Some(Box::pin(async move { Err(e) })),
                };
                self.next_id += 1;
                let id = self.next_id;
                let connections = connections.clone();
                return Some(Box::pin(async move {
                    let dials = Arc::new(Dials::default());
                    let tunnels = Arc::new(Recording {
                        inner: connections,
                        dials: dials.clone(),
                    });
                    let direct = Arc::new(Recording {
                        inner: SystemDialer,
                        dials: dials.clone(),
                    });
                    let proxy =
                        TunnelProxy::start(engine, tunnels, direct, ProxyOptions::default())
                            .await
                            .map_err(|e| ApiError::new("io", e))?;
                    let reply = json!({
                        "proxyId": id,
                        "port": proxy.address().port(),
                        "username": proxy.credentials().username(),
                        "password": proxy.credentials().password(),
                    });
                    lock(&pages).insert(id, Page { proxy, dials });
                    Ok(reply)
                }));
            }
            "tunnel_proxy_dials" => with_page(&pages, request, |page| {
                let tunnels: Vec<Value> = lock(&page.dials.tunnels)
                    .iter()
                    .map(|(engine, port)| json!({ "engineId": engine, "port": port }))
                    .collect();
                let direct: Vec<Value> = lock(&page.dials.direct)
                    .iter()
                    .map(|(host, port)| json!({ "host": host, "port": port }))
                    .collect();
                Ok(json!({ "tunnels": tunnels, "direct": direct }))
            }),
            "tunnel_proxy_refusal" => with_page(&pages, request, |page| {
                let port = request
                    .get("port")
                    .and_then(Value::as_u64)
                    .and_then(|p| u16::try_from(p).ok())
                    .ok_or_else(|| ApiError::new("bad_request", "port must be a port number"))?;
                Ok(match page.proxy.refusal(port) {
                    Some(RefusalCause::PortNotServed) => json!("port_not_served"),
                    Some(RefusalCause::TooManyConnections) => json!("too_many_connections"),
                    Some(RefusalCause::EngineOffline) => json!("engine_offline"),
                    None => Value::Null,
                })
            }),
            "tunnel_proxy_stop" => {
                proxy_id(request).map(|id| Value::Bool(lock(&pages).remove(&id).is_some()))
            }
            _ => return None,
        };
        Some(Box::pin(async move { answer }))
    }
}

fn with_page(
    pages: &Mutex<HashMap<u64, Page>>,
    request: &Value,
    work: impl FnOnce(&Page) -> Result<Value, ApiError>,
) -> Result<Value, ApiError> {
    let id = proxy_id(request)?;
    let pages = lock(pages);
    let page = pages
        .get(&id)
        .ok_or_else(|| ApiError::new("not_found", format!("no proxy {id}")))?;
    work(page)
}

fn proxy_id(request: &Value) -> Result<u64, ApiError> {
    request
        .get("proxyId")
        .and_then(Value::as_u64)
        .ok_or_else(|| ApiError::new("bad_request", "proxyId must be a number"))
}

fn string(request: &Value, name: &str) -> Result<String, ApiError> {
    request
        .get(name)
        .and_then(Value::as_str)
        .map(str::to_owned)
        .ok_or_else(|| ApiError::new("bad_request", format!("{name} must be a string")))
}

fn lock<T>(mutex: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(|e| e.into_inner())
}

/// A dialer that writes down what it is asked for before asking `inner`.
struct Recording<D> {
    inner: D,
    dials: Arc<Dials>,
}

impl<D: TunnelDialer> TunnelDialer for Recording<D> {
    fn open_tunnel(&self, engine: &str, port: u16) -> BoxFuture<Result<Dialed, TunnelError>> {
        lock(&self.dials.tunnels).push((engine.to_owned(), port));
        self.inner.open_tunnel(engine, port)
    }
}

impl<D: DirectDialer> DirectDialer for Recording<D> {
    fn open_direct(&self, host: &str, port: u16) -> BoxFuture<io::Result<Box<dyn ByteStream>>> {
        lock(&self.dials.direct).push((host.to_owned(), port));
        self.inner.open_direct(host, port)
    }
}
