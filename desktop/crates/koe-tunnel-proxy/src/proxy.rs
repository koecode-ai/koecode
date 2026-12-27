//! One proxy: a listener on `127.0.0.1:<a port the system picks>`, the credentials of its one page, and the
//! decision for each connection.
//!
//! Each connection, in order:
//!
//! 1. a [free place](MAX_CONNECTIONS), or `503`;
//! 2. one head, within [the time](HEAD_TIMEOUT) and [the size](crate::MAX_HEAD_BYTES), or the close;
//! 3. a proxy request (`CONNECT host:port` or the absolute form), or `400`;
//! 4. the page's credentials, or `407` (before anything is dialled, so a challenge costs nothing beyond this
//!    computer);
//! 5. the decision on the literal host ([`is_loopback_host`], never DNS): loopback → the tunnel of the page's engine
//!    as `CONNECT localhost:<port>`, never this computer's own loopback; any other host → dialled directly from this
//!    computer, as a browser;
//! 6. the bytes: a `CONNECT` passes through both ways; absolute-form requests pass in origin form, one exchange at a
//!    time ([`relay`]), each checked as the first one, until a `101` makes it a pass-through.
//!
//! A tunnel closes with its connection when the engine's KoeWire connection ends, or when the proxy is dropped (the page
//! closed); the dialer refuses new ones while that connection is down. Each refusal of a loopback port is
//! recorded with its [cause](RefusalCause) for the page's error.
//!
//! Nothing is logged, and the credentials never leave the proxy and its page's web view.

use std::future::Future;
use std::io;
use std::net::{Ipv4Addr, SocketAddr};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use base64::Engine as _;
use koe_connections::{EngineId, TunnelError};
use tokio::io::{AsyncReadExt as _, AsyncWrite, AsyncWriteExt as _, ReadHalf, WriteHalf};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::{watch, OwnedSemaphorePermit, Semaphore};
use tokio::task::JoinHandle;

use crate::dial::{BoxFuture, ByteStream, DirectDialer, TunnelDialer};
use crate::loopback::is_loopback_host;
use crate::page::{RefusalCause, Refusals};
use crate::relay::{self, Exchanged, Reader};
use crate::request::{self, Body, Form, Request, MAX_HEAD_BYTES};

/// The most connections one proxy serves at once; the next one gets `503`.
pub const MAX_CONNECTIONS: usize = 64;

/// The longest the proxy waits for a whole request head.
pub const HEAD_TIMEOUT: Duration = Duration::from_secs(10);

/// The realm of the proxy's `407`.
const REALM: &str = "KoeCode";

/// How long a refused connection is kept to let its answer reach the peer before the close.
const REFUSAL_LINGER: Duration = Duration::from_secs(1);

/// What a proxy may be given besides its engine and dialers.
#[derive(Clone, Debug)]
pub struct ProxyOptions {
    /// The time for a request head ([`HEAD_TIMEOUT`]); tests give a shorter one.
    pub head_timeout: Duration,
}

impl Default for ProxyOptions {
    fn default() -> Self {
        Self {
            head_timeout: HEAD_TIMEOUT,
        }
    }
}

/// The proxy's user name and password, random for each proxy and kept in memory only. Their `Debug` hides them.
#[derive(Clone, PartialEq, Eq)]
pub struct Credentials {
    username: String,
    password: String,
}

impl Credentials {
    /// New random ones, from the system's generator.
    pub fn random() -> io::Result<Self> {
        Ok(Self {
            username: random_token(12)?,
            password: random_token(24)?,
        })
    }

    pub fn username(&self) -> &str {
        &self.username
    }

    pub fn password(&self) -> &str {
        &self.password
    }

    /// Whether a `Proxy-Authorization` value is `Basic` with these credentials.
    fn admit(&self, value: &[u8]) -> bool {
        let Ok(value) = std::str::from_utf8(value) else {
            return false;
        };
        let mut parts = value.trim().splitn(2, ' ');
        let scheme = parts.next().unwrap_or("");
        let token = parts.next().unwrap_or("").trim();
        if !scheme.eq_ignore_ascii_case("basic") {
            return false;
        }
        let Ok(given) = base64::engine::general_purpose::STANDARD.decode(token) else {
            return false;
        };
        let expected = format!("{}:{}", self.username, self.password);
        constant_time_eq(&given, expected.as_bytes())
    }
}

impl std::fmt::Debug for Credentials {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("Credentials { .. }")
    }
}

fn random_token(bytes: usize) -> io::Result<String> {
    let mut raw = vec![0u8; bytes];
    getrandom::fill(&mut raw).map_err(|e| io::Error::other(e.to_string()))?;
    Ok(base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(raw))
}

fn constant_time_eq(a: &[u8], b: &[u8]) -> bool {
    a.len() == b.len() && a.iter().zip(b).fold(0u8, |acc, (x, y)| acc | (x ^ y)) == 0
}

/// One page's proxy. Dropping it stops the listener and closes every connection it serves.
pub struct TunnelProxy {
    address: SocketAddr,
    credentials: Credentials,
    refusals: Arc<Mutex<Refusals>>,
    accept: JoinHandle<()>,
    /// Dropped with the proxy: every connection task waits on it.
    _stop: watch::Sender<()>,
}

impl std::fmt::Debug for TunnelProxy {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("TunnelProxy")
            .field("address", &self.address)
            .finish_non_exhaustive()
    }
}

impl Drop for TunnelProxy {
    fn drop(&mut self) {
        self.accept.abort();
    }
}

/// What every connection of a proxy shares.
struct Shared {
    engine: EngineId,
    tunnels: Arc<dyn TunnelDialer>,
    direct: Arc<dyn DirectDialer>,
    credentials: Credentials,
    head_timeout: Duration,
    refusals: Arc<Mutex<Refusals>>,
}

impl Shared {
    fn refusals(&self) -> std::sync::MutexGuard<'_, Refusals> {
        // The record holds no invariant a panic elsewhere could break.
        self.refusals.lock().unwrap_or_else(|e| e.into_inner())
    }
}

impl TunnelProxy {
    /// Starts the proxy of a page of `engine`: listens on `127.0.0.1` on a port the system picks, with new random
    /// credentials. Every loopback target of the page goes into the engine's tunnel while the proxy lives, whatever
    /// its main frame shows. Needs a Tokio runtime.
    pub async fn start(
        engine: impl Into<EngineId>,
        tunnels: Arc<dyn TunnelDialer>,
        direct: Arc<dyn DirectDialer>,
        options: ProxyOptions,
    ) -> io::Result<Self> {
        let listener = TcpListener::bind((Ipv4Addr::LOCALHOST, 0)).await?;
        let address = listener.local_addr()?;
        let credentials = Credentials::random()?;
        let refusals = Arc::new(Mutex::new(Refusals::default()));
        let (stop, _) = watch::channel(());
        let shared = Arc::new(Shared {
            engine: engine.into(),
            tunnels,
            direct,
            credentials: credentials.clone(),
            head_timeout: options.head_timeout,
            refusals: refusals.clone(),
        });
        let accept = tokio::spawn(accept_loop(listener, shared, stop.subscribe()));
        Ok(Self {
            address,
            credentials,
            refusals,
            accept,
            _stop: stop,
        })
    }

    /// Where the proxy listens: always `127.0.0.1`.
    pub fn address(&self) -> SocketAddr {
        self.address
    }

    /// The credentials the page's web view must answer the proxy's `407` with.
    pub fn credentials(&self) -> &Credentials {
        &self.credentials
    }

    /// Why the page's last loopback target on `port` was refused (by the engine, or for want of a place in this
    /// proxy), for the cause shown when the main frame on that port does not load. `None` when nothing was refused
    /// since its last tunnel opened.
    pub fn refusal(&self, port: u16) -> Option<RefusalCause> {
        self.refusals
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .cause(port)
    }
}

async fn accept_loop(listener: TcpListener, shared: Arc<Shared>, stop: watch::Receiver<()>) {
    let places = Arc::new(Semaphore::new(MAX_CONNECTIONS));
    loop {
        let stream = match listener.accept().await {
            Ok((stream, _)) => stream,
            // Out of descriptors and the like: the next accept may work.
            Err(_) => {
                tokio::time::sleep(Duration::from_millis(50)).await;
                continue;
            }
        };
        let _ = stream.set_nodelay(true);
        match places.clone().try_acquire_owned() {
            Ok(place) => {
                let shared = shared.clone();
                let mut stop = stop.clone();
                tokio::spawn(async move {
                    tokio::select! {
                        _ = serve(&shared, stream, place) => {}
                        _ = stop.changed() => {}
                    }
                });
            }
            Err(_) => {
                shared.refusals().full();
                tokio::spawn(refuse(stream, 503));
            }
        }
    }
}

/// Answers `status` to a connection that gets no place, and closes it once the peer has had time to read it.
async fn refuse(mut stream: TcpStream, status: u16) {
    if answer(&mut stream, status, true).await.is_err() {
        return;
    }
    let _ = stream.shutdown().await;
    // Reading what the peer sent keeps the close from being a reset that could drop the answer on its way.
    let mut sink = [0u8; 1024];
    let _ = tokio::time::timeout(REFUSAL_LINGER, async {
        while matches!(stream.read(&mut sink).await, Ok(n) if n > 0) {}
    })
    .await;
}

/// Where a connection's stream goes: a port of the engine's loopback, whatever loopback form named it, or a host
/// dialled directly.
#[derive(Clone, Debug, PartialEq, Eq)]
enum Target {
    Tunnel(u16),
    Direct(String, u16),
}

impl Target {
    fn of(request: &Request) -> Self {
        if is_loopback_host(&request.host) {
            Target::Tunnel(request.port)
        } else {
            Target::Direct(request.host.to_ascii_lowercase(), request.port)
        }
    }
}

/// The stream a connection passes its requests to.
struct Upstream {
    target: Target,
    reader: Reader<ReadHalf<Box<dyn ByteStream>>>,
    writer: WriteHalf<Box<dyn ByteStream>>,
}

impl Upstream {
    fn new(target: Target, stream: Box<dyn ByteStream>) -> Self {
        let (reader, writer) = tokio::io::split(stream);
        Self {
            target,
            reader: Reader::new(reader),
            writer,
        }
    }
}

/// What closes a tunnel under its connection: the end of the engine's KoeWire connection it was opened beside.
struct Guard {
    engine_gone: BoxFuture<()>,
}

impl Guard {
    /// Ends when the tunnel must close. Once it has ended the connection is dropped, never awaited again.
    async fn closed(&mut self) {
        (&mut self.engine_gone).await;
    }
}

/// Runs `work` unless the connection's tunnel must close first (`None`).
async fn unless_closed<T>(guard: &mut Option<Guard>, work: impl Future<Output = T>) -> Option<T> {
    match guard {
        None => Some(work.await),
        Some(guard) => tokio::select! {
            value = work => Some(value),
            _ = guard.closed() => None,
        },
    }
}

/// One connection, from its first head to its close. `_place` is its place among [`MAX_CONNECTIONS`].
///
/// A `CONNECT` is answered `200` and passed through both ways. Absolute-form requests are passed on one at a time
/// in origin form, each with its body and its answer, on the same stream while they name the same target, and on a
/// new one (the old one closed) when they name another; after a `101` the connection is passed through as it is.
/// Every request is checked as the first one is: its form, its credentials and the decision. A tunnel whose engine
/// connection ended closes the connection with it.
async fn serve(shared: &Shared, stream: TcpStream, _place: OwnedSemaphorePermit) {
    let (read, mut to_client) = stream.into_split();
    let mut client = Reader::new(read);
    let mut upstream: Option<Upstream> = None;
    let mut guard: Option<Guard> = None;
    loop {
        let head = unless_closed(
            &mut guard,
            tokio::time::timeout(shared.head_timeout, client.head(MAX_HEAD_BYTES)),
        )
        .await;
        let head = match head {
            Some(Ok(Ok(head))) => head,
            // Too late, too large, closed or broken: closed without an answer and without reading more. Or the
            // tunnel kept alive under it had to close.
            _ => return,
        };
        let Some(request) = request::parse(&head) else {
            let _ = answer(&mut to_client, 400, true).await;
            return;
        };
        if !admitted(&shared.credentials, &request) {
            // A request with a body is not read further: the challenge closes it. Without one, the web view may ask
            // again on the same connection with the credentials.
            let close = request.body != Body::None;
            if answer(&mut to_client, 407, close).await.is_err() || close {
                return;
            }
            continue;
        }
        let target = Target::of(&request);
        let connect = request.form == Form::Connect;
        if connect || upstream.as_ref().map(|u| &u.target) != Some(&target) {
            // The old stream, and its tunnel, close before another opens.
            drop(upstream.take());
            drop(guard.take());
            let Some((opened, opened_guard)) = open(shared, &request, target, &mut to_client).await
            else {
                return;
            };
            upstream = Some(opened);
            guard = opened_guard;
        }
        let Some(up) = upstream.as_mut() else {
            return;
        };
        if connect {
            if to_client
                .write_all(b"HTTP/1.1 200 Connection Established\r\n\r\n")
                .await
                .is_err()
            {
                return;
            }
            let pipe = relay::pipe(&mut client, &mut to_client, &mut up.reader, &mut up.writer);
            unless_closed(&mut guard, pipe).await;
            return;
        }
        let Some(origin) = request.origin_head() else {
            return;
        };
        let exchange = relay::exchange(
            &mut client,
            &mut to_client,
            &mut up.reader,
            &mut up.writer,
            &origin,
            &request,
        );
        match unless_closed(&mut guard, exchange).await {
            Some(Ok(Exchanged::KeepAlive)) => {}
            Some(Ok(Exchanged::Upgraded)) => {
                let pipe = relay::pipe(&mut client, &mut to_client, &mut up.reader, &mut up.writer);
                unless_closed(&mut guard, pipe).await;
                return;
            }
            Some(Ok(Exchanged::Close) | Err(_)) | None => return,
        }
    }
}

/// The one `Proxy-Authorization` header, with the proxy's credentials.
fn admitted(credentials: &Credentials, request: &Request) -> bool {
    match request.authorizations.as_slice() {
        [value] => credentials.admit(value),
        _ => false,
    }
}

/// The decision for a request that passed the credentials: the stream to its target (with what closes it, for a
/// tunnel), or the answer given instead.
async fn open(
    shared: &Shared,
    request: &Request,
    target: Target,
    client: &mut (impl AsyncWrite + Unpin),
) -> Option<(Upstream, Option<Guard>)> {
    let port = match target {
        Target::Direct(..) => {
            return match shared
                .direct
                .open_direct(request.bare_host(), request.port)
                .await
            {
                Ok(stream) => Some((Upstream::new(target, stream), None)),
                Err(_) => {
                    let _ = answer(client, 502, true).await;
                    None
                }
            };
        }
        Target::Tunnel(port) => port,
    };
    match shared.tunnels.open_tunnel(&shared.engine, port).await {
        Ok(dialed) => {
            shared.refusals().opened(port);
            let guard = Guard {
                engine_gone: dialed.engine_gone,
            };
            Some((Upstream::new(target, dialed.stream), Some(guard)))
        }
        Err(e) => {
            shared.refusals().refused(port, refusal_cause(&e));
            let _ = answer(client, refusal_status(&e), true).await;
            None
        }
    }
}

/// Why a tunnel did not open, for the page, with the rule of every app (the Mac's proxy, Android's): the engine's `403`
/// (a port it does not admit) and `502` (nothing answered there) are a port not served, its `429` and `503` too many
/// connections, and anything else (another status, a close without an answer, which is a device it does not let in
/// now, or no way to the engine) an engine offline.
pub(crate) fn refusal_cause(error: &TunnelError) -> RefusalCause {
    match error {
        TunnelError::Refused { status: 403 | 502 } => RefusalCause::PortNotServed,
        TunnelError::Refused { status: 429 | 503 } => RefusalCause::TooManyConnections,
        TunnelError::Refused { .. }
        | TunnelError::NotAllowed
        | TunnelError::NotOpen(_)
        | TunnelError::NoRoute(_)
        | TunnelError::Unreachable(_) => RefusalCause::EngineOffline,
    }
}

/// The status the web view gets for a tunnel that did not open: the engine's own refusal (`403`, `429`, `502`,
/// `503`…), `403` when the engine closed without one, and `502` when it could not be reached or is not connected.
pub(crate) fn refusal_status(error: &TunnelError) -> u16 {
    match error {
        TunnelError::Refused { status } if (400..=599).contains(status) => *status,
        TunnelError::NotAllowed => 403,
        _ => 502,
    }
}

/// Writes a bodiless answer with `status`.
async fn answer(
    stream: &mut (impl AsyncWrite + Unpin),
    status: u16,
    close: bool,
) -> io::Result<()> {
    let reason = match status {
        400 => "Bad Request",
        403 => "Forbidden",
        407 => "Proxy Authentication Required",
        429 => "Too Many Requests",
        502 => "Bad Gateway",
        503 => "Service Unavailable",
        _ => "Error",
    };
    let mut text = format!("HTTP/1.1 {status} {reason}\r\nContent-Length: 0\r\n");
    if status == 407 {
        text.push_str(&format!("Proxy-Authenticate: Basic realm=\"{REALM}\"\r\n"));
    }
    if close {
        text.push_str("Connection: close\r\n");
    }
    text.push_str("\r\n");
    stream.write_all(text.as_bytes()).await?;
    stream.flush().await
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_limits() {
        assert_eq!(64, MAX_CONNECTIONS);
        assert_eq!(Duration::from_secs(10), HEAD_TIMEOUT);
        assert_eq!(4096, crate::MAX_HEAD_BYTES);
        assert_eq!(HEAD_TIMEOUT, ProxyOptions::default().head_timeout);
    }

    #[test]
    fn credentials_are_random_and_hidden() {
        let a = Credentials::random().unwrap();
        let b = Credentials::random().unwrap();
        assert_ne!(a, b);
        assert!(a.username().len() >= 16 && a.password().len() >= 32);
        assert!(!a.username().contains(':'));
        let shown = format!("{a:?}");
        assert!(!shown.contains(a.username()) && !shown.contains(a.password()));
    }

    #[test]
    fn only_basic_with_the_right_pair_is_admitted() {
        let c = Credentials::random().unwrap();
        let pair = format!("{}:{}", c.username(), c.password());
        let token = base64::engine::general_purpose::STANDARD.encode(&pair);
        assert!(c.admit(format!("Basic {token}").as_bytes()));
        assert!(c.admit(format!("basic  {token} ").as_bytes()));
        assert!(!c.admit(format!("Bearer {token}").as_bytes()));
        assert!(!c.admit(pair.as_bytes()));
        let wrong = base64::engine::general_purpose::STANDARD.encode(format!("{}:x", c.username()));
        assert!(!c.admit(format!("Basic {wrong}").as_bytes()));
        assert!(!c.admit(b"Basic"));
    }

    #[test]
    fn refusals_keep_the_engines_status() {
        assert_eq!(403, refusal_status(&TunnelError::Refused { status: 403 }));
        assert_eq!(429, refusal_status(&TunnelError::Refused { status: 429 }));
        assert_eq!(503, refusal_status(&TunnelError::Refused { status: 503 }));
        assert_eq!(502, refusal_status(&TunnelError::Refused { status: 302 }));
        assert_eq!(403, refusal_status(&TunnelError::NotAllowed));
        assert_eq!(502, refusal_status(&TunnelError::NotOpen("e".into())));
        assert_eq!(502, refusal_status(&TunnelError::NoRoute("e".into())));
    }
}
