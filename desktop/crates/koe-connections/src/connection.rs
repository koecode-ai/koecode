//! The connections to engines, one per command key. For a candidate the key is an opaque handle,
//! independent of the logical engine. TypeScript selects the winner after welcome.
//!
//! The core is a pipe: it opens and closes only when asked, unwraps compressed replies and passes frames in order, and
//! tells how each connection opened and why it closed, through the same per-connection [`EventSink`], so the last
//! frames always come before the close. It never retries and never parses MessagePack: `HostConnection` in TypeScript decides.
//!
//! - **Local engine**: WebSocket over its local socket (with the extra upgrade headers asked for, such as
//!   `Koe-Client: desktop_app`): the Unix socket at its path or, on Windows, the named pipe that path names, whose
//!   server is checked to run as this user before anything is written (`koe_platform::local`).
//! - **Remote engine**: WebSocket over TCP with TLS 1.3, the client identity, and the engine's SPKI pinned from the
//!   first byte ([`crate::tls`]). Each handle opens one direct endpoint or loopback forward.
//!
//! Nothing here is logged: no address, token or key leaves the core except as events to its own sink.

use std::collections::{BTreeMap, HashMap};
use std::pin::Pin as Pinned;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll};
use std::time::Duration;

use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt as _, StreamExt as _};
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::sync::mpsc;
use tokio::time::{timeout, Instant};
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;
use tokio_tungstenite::tungstenite::http::{HeaderName, HeaderValue};
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::protocol::{CloseFrame, WebSocketConfig};
use tokio_tungstenite::tungstenite::{self, Message};
use tokio_tungstenite::WebSocketStream;

use crate::identity::{ClientIdentityStore, IdentityError};
use crate::spki::Pin;
use crate::tls;

/// The id of an engine: `own` for this computer's, the `engine_id` of a remote one. The core only uses it as a key.
pub type EngineId = String;

/// A single, already chosen destination. A forward always means 127.0.0.1.
#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(tag = "kind", rename_all = "snake_case", deny_unknown_fields)]
pub enum CandidateRoute {
    Direct { host: String, port: u16 },
    Forward { port: u16 },
}

/// Where an engine listens.
#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(
    tag = "kind",
    rename_all = "snake_case",
    rename_all_fields = "camelCase"
)]
pub enum Target {
    /// The command key is a fresh handle. Only the tunnel proxy uses the logical engine id.
    Candidate {
        engine_id: EngineId,
        route: CandidateRoute,
        spki_sha256: String,
    },
    /// The local engine's socket: its path (on Windows, the path names the engine's named pipe, or is a pipe's
    /// name; `koe_platform::local`). `unix` on the wire on every system.
    Unix { path: String },
}
/// How a connection is carried.
#[derive(Clone, Copy, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum Transport {
    /// The local engine's socket (a named pipe on Windows).
    Unix,
    Tcp,
    /// TCP with the same TLS to the own engine's local forward, which carries it to the engine's remote access
    /// address. The local address and port are never told.
    Forward,
}

/// Why a connection closed, or could not open. The TS side decides from it whether and when to open again.
#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(
    tag = "kind",
    rename_all = "snake_case",
    rename_all_fields = "camelCase"
)]
pub enum CloseReason {
    /// No host could be reached (no socket, connection refused, no route, timeout).
    Unreachable { message: String },
    /// Something answered but refused the WebSocket: an HTTP status other than 101 (`status`), or the connection
    /// dropped during the upgrade (a local peer the engine does not admit).
    Rejected {
        status: Option<u16>,
        message: String,
    },
    /// Every host presented a certificate whose SPKI is not the pin; `presented` is the last one's (hex).
    SpkiMismatch { presented: Option<String> },
    /// The TLS handshake failed for another reason.
    Tls { message: String },
    /// The engine closed the WebSocket, with its close code (1005 when it gave none) and reason.
    EngineClosed { code: u16, reason: String },
    /// The UI asked for it (`close`, or `open` again with the same `engineId`).
    Requested,
    /// The open connection broke without a close from the engine (reset, end of stream, no traffic for the idle
    /// time, a frame over the limit).
    Io { message: String },
}

/// What a connection tells the UI, in order.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Event {
    /// A frame from the engine, as it came.
    Frame(Vec<u8>),
    /// The WebSocket is open; `host` is the one that answered (TCP; none through a forward).
    Opened {
        transport: Transport,
        host: Option<String>,
    },
    /// The forward's local port refused the connection: nothing listens there any more (the own engine closed that
    /// forward), so whoever gave it should forget it and ask for another next time. At most once per connection,
    /// before [`Event::Closed`].
    ForwardRefused,
    /// The connection is over; nothing comes after it.
    Closed { reason: CloseReason },
}

/// The lifecycle notices as the UI receives them (JSON): `{type:'opened', transport, host?}` and
/// `{type:'closed', reason:{kind,…}}`. Frames go as they are, without an envelope.
#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum Notice {
    Opened {
        transport: Transport,
        #[serde(skip_serializing_if = "Option::is_none")]
        host: Option<String>,
    },
    Closed {
        reason: CloseReason,
    },
    ForwardRefused,
}

impl Event {
    /// The notice of a lifecycle event; `None` for a frame.
    pub fn notice(&self) -> Option<Notice> {
        match self {
            Event::Frame(_) => None,
            Event::Opened { transport, host } => Some(Notice::Opened {
                transport: *transport,
                host: host.clone(),
            }),
            Event::Closed { reason } => Some(Notice::Closed {
                reason: reason.clone(),
            }),
            Event::ForwardRefused => Some(Notice::ForwardRefused),
        }
    }
}

/// Where a connection's events go (a Tauri `Channel`, the bridge's stdout). `deliver` returns false when nobody
/// listens any more: the connection is then closed.
pub trait EventSink: Send + Sync + 'static {
    fn deliver(&self, event: Event) -> bool;
}

impl<F: Fn(Event) -> bool + Send + Sync + 'static> EventSink for F {
    fn deliver(&self, event: Event) -> bool {
        self(event)
    }
}

/// The certificates of an open TCP connection (the PIN pairing binds to them).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct PeerCertificates {
    /// The engine's leaf certificate (DER).
    pub server: Vec<u8>,
    /// The client certificate offered in the handshake (DER).
    pub client: Vec<u8>,
}

/// Timings and limits of every connection.
#[derive(Clone, Debug)]
pub struct ConnectionConfig {
    /// TCP connect, TLS handshake and WebSocket upgrade of the last host (or the only one).
    pub connect_timeout: Duration,
    /// A WebSocket ping is sent this often.
    pub ping_interval: Duration,
    /// Without any inbound traffic (frames, pings, pongs) for this long, the connection is dead (`io`).
    pub idle_timeout: Duration,
    /// The largest inbound message; a larger one closes the connection (`io`). The engine's own limit is 32 MiB.
    pub max_message_bytes: usize,
}

impl Default for ConnectionConfig {
    fn default() -> Self {
        ConnectionConfig {
            connect_timeout: Duration::from_secs(10),
            ping_interval: Duration::from_secs(30),
            idle_timeout: Duration::from_secs(60),
            max_message_bytes: 64 << 20,
        }
    }
}

/// An `open` that cannot start.
#[derive(Debug, thiserror::Error)]
pub enum OpenError {
    #[error("invalid target: {0}")]
    InvalidTarget(String),
    #[error("invalid header {0}")]
    BadHeader(String),
    #[error(transparent)]
    Identity(#[from] IdentityError),
    #[error(transparent)]
    Tls(#[from] tls::TlsConfigError),
}

/// A `send` to a connection that is not open (still connecting, closed, or never opened).
#[derive(Debug, thiserror::Error, PartialEq, Eq)]
#[error("no open connection to engine {0}")]
pub struct NotOpen(pub EngineId);

/// `peer_certificates` of a connection that has none.
#[derive(Debug, thiserror::Error, PartialEq, Eq)]
pub enum PeerCertificatesError {
    #[error(transparent)]
    NotOpen(#[from] NotOpen),
    #[error("the connection to engine {0} is not over TCP")]
    NotTcp(EngineId),
}

/// Every connection, by `engineId`. Cloning shares them.
#[derive(Clone)]
pub struct Connections {
    pub(crate) shared: Arc<Shared>,
}

pub(crate) struct Shared {
    identity: Arc<dyn ClientIdentityStore>,
    pub(crate) config: ConnectionConfig,
    runtime: tokio::runtime::Handle,
    pub(crate) entries: Mutex<HashMap<EngineId, Arc<Conn>>>,
    next_id: AtomicU64,
}

enum Command {
    Frame(Vec<u8>),
    Close,
}

/// One connection: its sink, its state and the queue of its writer.
pub(crate) struct Conn {
    id: u64,
    engine_id: EngineId,
    pub(crate) logical_engine: Option<EngineId>,
    sink: Box<dyn EventSink>,
    state: Mutex<ConnState>,
    commands: mpsc::UnboundedSender<Command>,
    /// What a tunnel to the same engine needs (a remote engine only): the pin, the identity and the hosts' port.
    pub(crate) remote: Option<RemoteDial>,
    /// Turns true when the connection is finished, for the tunnels opened beside it ([`crate::tunnel`]).
    pub(crate) gone: tokio::sync::watch::Sender<bool>,
}

/// The TLS of a remote engine's connection, kept for its tunnels.
#[derive(Clone)]
pub(crate) struct RemoteDial {
    pub(crate) pin: Pin,
    pub(crate) identity: crate::identity::ClientIdentity,
    pub(crate) port: u16,
}

#[derive(Default)]
pub(crate) struct ConnState {
    pub(crate) open: bool,
    pub(crate) selected: bool,
    pub(crate) tunnel_port: Option<u16>,
    pub(crate) finished: bool,
    peer: Option<PeerCertificates>,
    endpoints: Option<(std::net::IpAddr, std::net::IpAddr)>,
    pub(crate) transport: Option<Transport>,
    /// The host that answered (TCP).
    pub(crate) host: Option<String>,
}

impl Conn {
    pub(crate) fn lock(&self) -> std::sync::MutexGuard<'_, ConnState> {
        self.state.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// Delivers `event` unless the connection is finished. The state's lock is held while delivering, so a frame
    /// never overtakes the close.
    fn emit(&self, event: Event) -> bool {
        let state = self.lock();
        if state.finished {
            return false;
        }
        self.sink.deliver(event)
    }

    /// Marks the connection finished and delivers its close, once; false when it was finished already.
    fn finish(&self, reason: CloseReason) -> bool {
        let mut state = self.lock();
        if state.finished {
            return false;
        }
        state.finished = true;
        state.open = false;
        self.gone.send_replace(true);
        self.sink.deliver(Event::Closed { reason });
        true
    }
}

impl Connections {
    /// Resolve a selected direct socket only. Never inspect a forward's loopback leg.
    pub fn direct_network(&self, handle: &str) -> Option<&'static str> {
        let conn = self.entries().get(handle)?.clone();
        let (source, peer) = {
            let state = conn.lock();
            if !state.selected || state.finished || state.transport != Some(Transport::Tcp) {
                return None;
            }
            state.endpoints?
        };
        if source.is_loopback() || peer.is_loopback() {
            return None;
        }
        #[cfg(any(windows, target_os = "linux"))]
        return koe_platform::network::direct_network(source, peer);
        #[cfg(not(any(windows, target_os = "linux")))]
        None
    }

    /// The connections of an app (or the bridge): its client identity for the remote engines, its timings, and the
    /// Tokio runtime its connections run on.
    pub fn new(
        identity: Arc<dyn ClientIdentityStore>,
        config: ConnectionConfig,
        runtime: tokio::runtime::Handle,
    ) -> Self {
        Connections {
            shared: Arc::new(Shared {
                identity,
                config,
                runtime,
                entries: Mutex::new(HashMap::new()),
                next_id: AtomicU64::new(1),
            }),
        }
    }

    pub fn identity(&self) -> &Arc<dyn ClientIdentityStore> {
        &self.shared.identity
    }

    /// Opens a connection to `engine_id` at `target`, its events going to `sink`. It returns at once: the outcome
    /// comes to `sink` as `Opened` or `Closed`. A connection already open (or opening) to the same engine is closed
    /// first, with [`CloseReason::Requested`] to its own sink. `headers` go in the WebSocket upgrade request.
    pub fn open(
        &self,
        engine_id: &str,
        target: Target,
        headers: BTreeMap<String, String>,
        sink: impl EventSink,
    ) -> Result<(), OpenError> {
        let logical_engine = match &target {
            Target::Candidate {
                engine_id: logical, ..
            } if !logical.is_empty()
                && logical != "own"
                && !logical.starts_with("candidate-")
                && engine_id.starts_with("candidate-") =>
            {
                Some(logical.clone())
            }
            Target::Candidate { .. } => {
                return Err(OpenError::InvalidTarget(
                    "invalid candidate handle or engine".into(),
                ))
            }
            _ => None,
        };
        let plan = self.plan(&target, &headers)?;
        let (commands, rx) = mpsc::unbounded_channel();
        let remote = match &plan.dial {
            Dial::Candidate { remote, .. } => Some(remote.clone()),
            Dial::Unix { .. } => None,
        };
        let conn = Arc::new(Conn {
            id: self.shared.next_id.fetch_add(1, Ordering::Relaxed),
            engine_id: engine_id.to_owned(),
            logical_engine,
            sink: Box::new(sink),
            state: Mutex::new(ConnState::default()),
            commands,
            remote,
            gone: tokio::sync::watch::channel(false).0,
        });
        let previous = {
            let mut entries = self.entries();
            if entries
                .get(engine_id)
                .is_some_and(|old| old.logical_engine.is_some() || conn.logical_engine.is_some())
            {
                return Err(OpenError::InvalidTarget(
                    "candidate handle already open".into(),
                ));
            }
            entries.insert(engine_id.to_owned(), conn.clone())
        };
        if let Some(previous) = previous {
            previous.finish(CloseReason::Requested);
            let _ = previous.commands.send(Command::Close);
        }
        let shared = self.shared.clone();
        self.shared.runtime.spawn(run(shared, conn, plan, rx));
        Ok(())
    }

    /// Sends one frame, as it is, after the ones sent before.
    pub fn send(&self, engine_id: &str, frame: Vec<u8>) -> Result<(), NotOpen> {
        let conn = self
            .entries()
            .get(engine_id)
            .cloned()
            .ok_or_else(|| NotOpen(engine_id.to_owned()))?;
        let state = conn.lock();
        if !state.open || state.finished {
            return Err(NotOpen(engine_id.to_owned()));
        }
        conn.commands
            .send(Command::Frame(frame))
            .map_err(|_| NotOpen(engine_id.to_owned()))
    }

    /// Closes the connection to `engine_id` (WebSocket close 1000). Its sink gets `Closed { Requested }` before this
    /// returns. False when there was none.
    pub fn close(&self, engine_id: &str) -> bool {
        let Some(conn) = self.entries().remove(engine_id) else {
            return false;
        };
        conn.finish(CloseReason::Requested);
        let _ = conn.commands.send(Command::Close);
        true
    }

    /// Closes every connection (the UI was reloaded, the app quits).
    pub fn close_all(&self) {
        let all: Vec<Arc<Conn>> = self.entries().drain().map(|(_, c)| c).collect();
        for conn in all {
            conn.finish(CloseReason::Requested);
            let _ = conn.commands.send(Command::Close);
        }
    }

    /// The engine's and the client's certificates of the open TCP connection to `engine_id`.
    pub fn peer_certificates(
        &self,
        engine_id: &str,
    ) -> Result<PeerCertificates, PeerCertificatesError> {
        let conn = self
            .entries()
            .get(engine_id)
            .cloned()
            .ok_or_else(|| NotOpen(engine_id.to_owned()))?;
        let state = conn.lock();
        if !state.open {
            return Err(NotOpen(engine_id.to_owned()).into());
        }
        match (&state.transport, &state.peer) {
            (Some(Transport::Tcp | Transport::Forward), Some(peer)) => Ok(peer.clone()),
            _ => Err(PeerCertificatesError::NotTcp(engine_id.to_owned())),
        }
    }

    /// The SPKI pin (hex) of the client identity, created if there is none yet.
    pub fn client_identity_spki(&self) -> Result<String, IdentityError> {
        Ok(self
            .shared
            .identity
            .get_or_create()?
            .spki_sha256()?
            .to_hex())
    }

    /// The SHA-256 (hex) of the client identity's certificate, created if there is none yet: what the own engine's
    /// forwards know this client by.
    pub fn client_certificate_sha256(&self) -> Result<String, IdentityError> {
        Ok(self
            .shared
            .identity
            .get_or_create()?
            .certificate_sha256_hex())
    }

    /// The engines with a connection open or opening.
    pub fn engine_ids(&self) -> Vec<EngineId> {
        let mut ids: Vec<EngineId> = self.entries().keys().cloned().collect();
        ids.sort();
        ids
    }

    pub(crate) fn entries(&self) -> std::sync::MutexGuard<'_, HashMap<EngineId, Arc<Conn>>> {
        self.shared
            .entries
            .lock()
            .unwrap_or_else(|e| e.into_inner())
    }

    fn remote_dial(&self, spki: &str, port: u16) -> Result<RemoteDial, OpenError> {
        let pin =
            Pin::parse(spki).ok_or_else(|| OpenError::InvalidTarget("invalid SPKI pin".into()))?;
        let identity = (*self.shared.identity.get_or_create()?).clone();
        // Reject an unusable client key before accepting the command.
        tls::new_attempt(&identity, pin)?;
        Ok(RemoteDial {
            pin,
            identity,
            port,
        })
    }

    /// Checks `target` and `headers` and prepares what the connection needs (the identity, for TCP).
    fn plan(&self, target: &Target, headers: &BTreeMap<String, String>) -> Result<Plan, OpenError> {
        let mut extra = Vec::with_capacity(headers.len());
        for (name, value) in headers {
            let name = HeaderName::from_bytes(name.as_bytes())
                .map_err(|_| OpenError::BadHeader(name.clone()))?;
            let value =
                HeaderValue::from_str(value).map_err(|_| OpenError::BadHeader(name.to_string()))?;
            extra.push((name, value));
        }
        let dial = match target {
            Target::Unix { path } => {
                if path.is_empty() {
                    return Err(OpenError::InvalidTarget("empty socket path".into()));
                }
                Dial::Unix { path: path.clone() }
            }
            Target::Candidate {
                route, spki_sha256, ..
            } => {
                let port = match route {
                    CandidateRoute::Direct { host, .. } if host.trim().is_empty() => {
                        return Err(OpenError::InvalidTarget("no host".into()))
                    }
                    CandidateRoute::Direct { port, .. } | CandidateRoute::Forward { port } => *port,
                };
                if port == 0 {
                    return Err(OpenError::InvalidTarget("port 0".into()));
                }
                Dial::Candidate {
                    route: route.clone(),
                    remote: self.remote_dial(spki_sha256, port)?,
                }
            }
        };
        Ok(Plan {
            dial,
            headers: extra,
        })
    }
}

/// What a connection's task dials.
struct Plan {
    dial: Dial,
    headers: Vec<(HeaderName, HeaderValue)>,
}

enum Dial {
    Candidate {
        route: CandidateRoute,
        remote: RemoteDial,
    },
    Unix {
        path: String,
    },
}

trait Io: AsyncRead + AsyncWrite + Unpin + Send {}
impl<T: AsyncRead + AsyncWrite + Unpin + Send> Io for T {}

// Tungstenite can consume many reads before it yields a single message.
struct Traffic {
    inner: Box<dyn Io>,
    received: Arc<Mutex<Instant>>,
}

impl AsyncRead for Traffic {
    fn poll_read(
        mut self: Pinned<&mut Self>,
        cx: &mut Context<'_>,
        buf: &mut tokio::io::ReadBuf<'_>,
    ) -> Poll<std::io::Result<()>> {
        let before = buf.filled().len();
        let result = Pinned::new(&mut self.inner).poll_read(cx, buf);
        if buf.filled().len() > before {
            *self.received.lock().unwrap_or_else(|e| e.into_inner()) = Instant::now();
        }
        result
    }
}

impl AsyncWrite for Traffic {
    fn poll_write(
        mut self: Pinned<&mut Self>,
        cx: &mut Context<'_>,
        buf: &[u8],
    ) -> Poll<std::io::Result<usize>> {
        Pinned::new(&mut self.inner).poll_write(cx, buf)
    }

    fn poll_flush(mut self: Pinned<&mut Self>, cx: &mut Context<'_>) -> Poll<std::io::Result<()>> {
        Pinned::new(&mut self.inner).poll_flush(cx)
    }

    fn poll_shutdown(
        mut self: Pinned<&mut Self>,
        cx: &mut Context<'_>,
    ) -> Poll<std::io::Result<()>> {
        Pinned::new(&mut self.inner).poll_shutdown(cx)
    }
}

type Ws = WebSocketStream<Traffic>;

struct Dialed {
    ws: Ws,
    transport: Transport,
    host: Option<String>,
    peer: Option<PeerCertificates>,
    endpoints: Option<(std::net::IpAddr, std::net::IpAddr)>,
}

impl Shared {
    /// Ends `conn` with `reason`: out of the table (unless another connection took its place), then its close.
    fn finish(&self, conn: &Arc<Conn>, reason: CloseReason) {
        {
            let mut entries = self.entries.lock().unwrap_or_else(|e| e.into_inner());
            if entries
                .get(&conn.engine_id)
                .is_some_and(|c| c.id == conn.id)
            {
                entries.remove(&conn.engine_id);
            }
        }
        conn.finish(reason);
    }
}

/// A connection's task: dial, then pump frames both ways until it ends.
async fn run(
    shared: Arc<Shared>,
    conn: Arc<Conn>,
    plan: Plan,
    mut rx: mpsc::UnboundedReceiver<Command>,
) {
    #[cfg(any(windows, target_os = "linux"))]
    let watch = |peer| {
        koe_platform::network::Watch::new(
            &conn.engine_id,
            conn.logical_engine.as_deref().unwrap(),
            peer,
        )
    };
    #[cfg(any(windows, target_os = "linux"))]
    let mut path = match &plan.dial {
        Dial::Candidate {
            route: CandidateRoute::Direct { host, .. },
            ..
        } => host.trim_matches(['[', ']']).parse().ok().map(watch),
        _ => None,
    };
    // Only a close can come before the connection opens (`send` refuses frames until then).
    let Some(dialed) = dial(&shared.config, &plan, &conn, &mut rx).await else {
        return;
    };
    let Dialed {
        mut ws,
        transport,
        host,
        peer,
        endpoints,
    } = match dialed {
        Ok(d) => d,
        Err(reason) => return shared.finish(&conn, reason),
    };
    // A DNS name becomes a concrete route once the socket has connected.
    #[cfg(any(windows, target_os = "linux"))]
    let _path = path.take().or_else(|| {
        if transport == Transport::Tcp {
            endpoints.map(|(_, peer)| watch(peer))
        } else {
            None
        }
    });
    let finished = {
        let mut state = conn.lock();
        if !state.finished {
            state.open = true;
            state.transport = Some(transport);
            state.peer = peer;
            state.endpoints = endpoints;
            state.host = host.clone();
        }
        state.finished
    };
    if finished {
        let _ = timeout(CLOSE_GRACE, ws.close(None)).await;
        return;
    }
    if !conn.emit(Event::Opened { transport, host }) {
        shared.finish(&conn, CloseReason::Requested);
        let _ = timeout(CLOSE_GRACE, ws.close(None)).await;
        return;
    }
    pump(&shared, &conn, ws, &mut rx).await;
}

/// How long the goodbye of a WebSocket may take.
const CLOSE_GRACE: Duration = Duration::from_secs(1);

/// How an open connection ends.
enum End {
    /// Asked for here: the engine is told with a WebSocket close.
    Requested,
    /// The engine closed it: its close gets its reply.
    Engine(CloseReason),
    /// It broke: there is nobody to tell.
    Broken(CloseReason),
}

impl End {
    fn broken(message: impl std::fmt::Display) -> Self {
        End::Broken(CloseReason::Io {
            message: message.to_string(),
        })
    }
}

/// Writing and reading go at once: while the network takes no more, the engine's frames still arrive and its silence
/// is still noticed, which ends the write too.
async fn pump(
    shared: &Shared,
    conn: &Arc<Conn>,
    ws: Ws,
    rx: &mut mpsc::UnboundedReceiver<Command>,
) {
    let config = &shared.config;
    let received = ws.get_ref().received.clone();
    let (mut sink, mut stream) = ws.split();
    let end = tokio::select! {
        end = write(&mut sink, rx, config.ping_interval) => end,
        end = read(&mut stream, conn, config, &received) => end,
        end = closed_while_writing(conn) => end,
    };
    match end {
        End::Requested => {
            // `close` finished it already; when nobody listens to its events any more, it ends here.
            shared.finish(conn, CloseReason::Requested);
            let frame = CloseFrame {
                code: CloseCode::Normal,
                reason: "".into(),
            };
            let _ = timeout(CLOSE_GRACE, async {
                sink.send(Message::Close(Some(frame))).await?;
                sink.close().await
            })
            .await;
        }
        End::Engine(reason) => {
            shared.finish(conn, reason);
            // Lets tungstenite send the reply to the engine's close.
            let _ = timeout(CLOSE_GRACE, sink.flush()).await;
        }
        End::Broken(reason) => shared.finish(conn, reason),
    }
}

/// The connection was closed here and what was sent before is still not out after the grace: the network takes no more.
async fn closed_while_writing(conn: &Conn) -> End {
    let mut gone = conn.gone.subscribe();
    let _ = gone.wait_for(|gone| *gone).await;
    tokio::time::sleep(CLOSE_GRACE).await;
    End::Requested
}

/// Sends the frames in order, and a ping every `ping_interval`, until the connection is closed here.
async fn write(
    sink: &mut SplitSink<Ws, Message>,
    rx: &mut mpsc::UnboundedReceiver<Command>,
    ping_interval: Duration,
) -> End {
    let mut ping = tokio::time::interval_at(Instant::now() + ping_interval, ping_interval);
    ping.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
    loop {
        let message = tokio::select! {
            command = rx.recv() => match command {
                Some(Command::Frame(frame)) => Message::Binary(frame.into()),
                Some(Command::Close) | None => return End::Requested,
            },
            _ = ping.tick() => Message::Ping(Vec::new().into()),
        };
        if let Err(e) = sink.send(message).await {
            return End::broken(e);
        }
    }
}

/// Hands over the engine's frames until it closes, breaks or says nothing for the idle time.
async fn read(
    stream: &mut SplitStream<Ws>,
    conn: &Conn,
    config: &ConnectionConfig,
    received: &Mutex<Instant>,
) -> End {
    let mut due = Instant::now() + config.idle_timeout;
    loop {
        let Ok(message) = tokio::time::timeout_at(due, stream.next()).await else {
            due = *received.lock().unwrap_or_else(|e| e.into_inner()) + config.idle_timeout;
            if due > Instant::now() {
                continue;
            }
            return End::broken(format!(
                "no traffic from the engine in {} ms",
                config.idle_timeout.as_millis()
            ));
        };
        due = Instant::now() + config.idle_timeout;
        let frame = match message {
            Some(Ok(Message::Binary(bytes))) => bytes.to_vec(),
            Some(Ok(Message::Text(text))) => text.as_bytes().to_vec(),
            Some(Ok(Message::Ping(_) | Message::Pong(_) | Message::Frame(_))) => continue,
            Some(Ok(Message::Close(frame))) => {
                let (code, reason) = match frame {
                    Some(f) => (u16::from(f.code), f.reason.to_string()),
                    None => (u16::from(CloseCode::Status), String::new()),
                };
                return End::Engine(CloseReason::EngineClosed { code, reason });
            }
            Some(Err(e)) => return End::broken(e),
            None => return End::broken("the connection ended without a close"),
        };
        let frame = if frame.first() == Some(&0xc1) {
            let Some(plain) = inflate_reply(&frame) else {
                return End::broken("Invalid compressed KoeWire reply");
            };
            plain
        } else {
            frame
        };
        if !conn.emit(Event::Frame(frame)) {
            return End::Requested;
        }
    }
}

/// Dials the plan's target. `None` when the connection was closed meanwhile.
async fn dial(
    config: &ConnectionConfig,
    plan: &Plan,
    conn: &Conn,
    rx: &mut mpsc::UnboundedReceiver<Command>,
) -> Option<Result<Dialed, CloseReason>> {
    match &plan.dial {
        Dial::Unix { path } => {
            let attempt = timeout(
                config.connect_timeout,
                dial_local(config, path, &plan.headers),
            );
            tokio::select! {
                result = attempt => Some(match result {
                    Ok(result) => result,
                    Err(_) => Err(CloseReason::Unreachable {
                        message: format!("no connection to {path} in {:?}", config.connect_timeout),
                    }),
                }),
                _ = closed(rx) => None,
            }
        }
        Dial::Candidate { route, remote } => {
            let remote = Remote {
                config,
                pin: remote.pin,
                identity: &remote.identity,
                headers: &plan.headers,
            };
            let attempt = async {
                match route {
                    CandidateRoute::Direct { host, port } => {
                        dial_host(&remote, host, *port, config.connect_timeout).await
                    }
                    CandidateRoute::Forward { port } => {
                        dial_forward(&remote, *port).await.map_err(|failure| {
                            if failure.refused {
                                conn.emit(Event::ForwardRefused);
                            }
                            failure.reason
                        })
                    }
                }
            };
            tokio::select! {
                result=attempt=>Some(result),
                _=closed(rx)=>None,
            }
        }
    }
}

/// Waits until the connection is closed, ignoring anything else.
async fn closed(rx: &mut mpsc::UnboundedReceiver<Command>) {
    loop {
        match rx.recv().await {
            Some(Command::Close) | None => return,
            Some(Command::Frame(_)) => {}
        }
    }
}

/// What every dial to a remote engine shares: the TLS and the upgrade's headers.
struct Remote<'a> {
    config: &'a ConnectionConfig,
    pin: Pin,
    identity: &'a crate::identity::ClientIdentity,
    headers: &'a [(HeaderName, HeaderValue)],
}

/// Why the forward's dial failed, and whether its port refused the connection (nothing listens there).
struct ForwardFailure {
    reason: CloseReason,
    refused: bool,
}
async fn dial_host(
    remote: &Remote<'_>,
    host: &str,
    port: u16,
    limit: Duration,
) -> Result<Dialed, CloseReason> {
    timeout(limit, dial_tcp(remote, host, port, Transport::Tcp))
        .await
        .unwrap_or_else(|_| {
            Err(CloseReason::Unreachable {
                message: format!("no connection to {} in {limit:?}", endpoint(host, port)),
            })
        })
}

/// The forward at `127.0.0.1:<local>`, within `connect_timeout`. Its messages never name the local port.
async fn dial_forward(remote: &Remote<'_>, local: u16) -> Result<Dialed, ForwardFailure> {
    let limit = remote.config.connect_timeout;
    let dial = async {
        let tcp = connect_tcp("127.0.0.1", local, Transport::Forward)
            .await
            .map_err(|(reason, error)| ForwardFailure {
                reason,
                refused: error.kind() == std::io::ErrorKind::ConnectionRefused,
            })?;
        handshake(remote, "127.0.0.1", local, tcp, Transport::Forward)
            .await
            .map_err(|reason| ForwardFailure {
                reason,
                refused: false,
            })
    };
    match timeout(limit, dial).await {
        Ok(result) => result,
        Err(_) => Err(ForwardFailure {
            reason: CloseReason::Unreachable {
                message: format!("no connection through the remote access forward in {limit:?}"),
            },
            refused: false,
        }),
    }
}

pub(crate) fn endpoint(host: &str, port: u16) -> String {
    if host.contains(':') && !host.starts_with('[') {
        format!("[{host}]:{port}")
    } else {
        format!("{host}:{port}")
    }
}

/// The local engine's socket, then the WebSocket upgrade.
async fn dial_local(
    config: &ConnectionConfig,
    path: &str,
    headers: &[(HeaderName, HeaderValue)],
) -> Result<Dialed, CloseReason> {
    let stream = local_stream(path, config.connect_timeout)
        .await
        .map_err(|e| CloseReason::Unreachable {
            message: format!("{path}: {e}"),
        })?;
    let ws = upgrade(config, stream, "ws://localhost/", headers).await?;
    Ok(Dialed {
        ws,
        transport: Transport::Unix,
        host: None,
        peer: None,
        endpoints: None,
    })
}

#[cfg(unix)]
async fn local_stream(path: &str, _limit: Duration) -> std::io::Result<Box<dyn Io>> {
    Ok(Box::new(tokio::net::UnixStream::connect(path).await?))
}

/// The engine's pipe for `path`, opened as the supervisor opens it (`koe_platform::local::open_local`: its server
/// checked, and a wait for a free instance bounded by `limit`), off the runtime's threads, and then handed to the
/// runtime.
#[cfg(windows)]
async fn local_stream(path: &str, limit: Duration) -> std::io::Result<Box<dyn Io>> {
    use std::os::windows::io::IntoRawHandle as _;
    use tokio::net::windows::named_pipe::NamedPipeClient;

    let path = std::path::PathBuf::from(path);
    let pipe = tokio::task::spawn_blocking(move || koe_platform::local::open_local(&path, limit))
        .await
        .map_err(std::io::Error::other)??;
    // SAFETY: `open_local` gives an open pipe handle, opened for overlapped I/O, whose ownership passes here.
    let pipe = unsafe { NamedPipeClient::from_raw_handle(pipe.into_raw_handle())? };
    Ok(Box::new(pipe))
}

/// TCP, TLS 1.3 with the client certificate and the pin, then the WebSocket upgrade. Nothing is written to the
/// stream before the pin has been checked. Through a forward, the messages say so instead of the local address.
async fn dial_tcp(
    remote: &Remote<'_>,
    host: &str,
    port: u16,
    transport: Transport,
) -> Result<Dialed, CloseReason> {
    let tcp = connect_tcp(host, port, transport)
        .await
        .map_err(|(reason, _)| reason)?;
    handshake(remote, host, port, tcp, transport).await
}

/// What the UI may show of `host:port`: never the forward's local port.
fn shown(host: &str, port: u16, transport: Transport) -> String {
    match transport {
        Transport::Forward => "the remote access forward".to_owned(),
        _ => endpoint(host, port),
    }
}

/// The TCP connection to `host:port`; when it fails, its close reason and the system's error.
async fn connect_tcp(
    host: &str,
    port: u16,
    transport: Transport,
) -> Result<tokio::net::TcpStream, (CloseReason, std::io::Error)> {
    tokio::net::TcpStream::connect(endpoint(host, port))
        .await
        .map_err(|e| {
            let reason = CloseReason::Unreachable {
                message: format!("{}: {e}", shown(host, port, transport)),
            };
            (reason, e)
        })
}

/// TLS with the pin and the client identity, then the WebSocket upgrade, over `tcp` to `host:port`.
async fn handshake(
    remote: &Remote<'_>,
    host: &str,
    port: u16,
    tcp: tokio::net::TcpStream,
    transport: Transport,
) -> Result<Dialed, CloseReason> {
    let address = endpoint(host, port);
    let shown = shown(host, port, transport);
    let _ = tcp.set_nodelay(true);
    let attempt = tls::new_attempt(remote.identity, remote.pin).map_err(|e| CloseReason::Tls {
        message: e.to_string(),
    })?;
    let name = tls::server_name(host).map_err(|e| CloseReason::Unreachable {
        message: e.to_string(),
    })?;
    let connector = tokio_rustls::TlsConnector::from(attempt.config.clone());
    let stream = match connector.connect(name, tcp).await {
        Ok(stream) => stream,
        Err(e) => {
            let capture = attempt.capture.lock().unwrap_or_else(|e| e.into_inner());
            if capture.rejected {
                let presented = capture
                    .certificate
                    .as_deref()
                    .and_then(tls::pin_of)
                    .map(|p| p.to_hex());
                return Err(CloseReason::SpkiMismatch { presented });
            }
            return Err(CloseReason::Tls {
                message: format!("{shown}: {e}"),
            });
        }
    };
    let socket = stream.get_ref().0;
    let endpoints = socket
        .local_addr()
        .ok()
        .zip(socket.peer_addr().ok())
        .map(|(a, b)| (a.ip(), b.ip()));
    let server = stream
        .get_ref()
        .1
        .peer_certificates()
        .and_then(|c| c.first())
        .map(|c| c.to_vec());
    let peer = server.map(|server| PeerCertificates {
        server,
        client: remote.identity.certificate_der.clone(),
    });
    let ws = upgrade(
        remote.config,
        Box::new(stream),
        &format!("ws://{address}/"),
        remote.headers,
    )
    .await?;
    Ok(Dialed {
        ws,
        transport,
        host: (transport == Transport::Tcp).then(|| host.to_owned()),
        peer,
        endpoints,
    })
}

/// The WebSocket upgrade over an open stream.
async fn upgrade(
    config: &ConnectionConfig,
    stream: Box<dyn Io>,
    url: &str,
    headers: &[(HeaderName, HeaderValue)],
) -> Result<Ws, CloseReason> {
    let mut request = url
        .into_client_request()
        .map_err(|e| CloseReason::Unreachable {
            message: e.to_string(),
        })?;
    for (name, value) in headers {
        request.headers_mut().insert(name.clone(), value.clone());
    }
    let ws_config = WebSocketConfig::default()
        .max_message_size(Some(config.max_message_bytes))
        .max_frame_size(Some(config.max_message_bytes));
    let stream = Traffic {
        inner: stream,
        received: Arc::new(Mutex::new(Instant::now())),
    };
    match tokio_tungstenite::client_async_with_config(request, stream, Some(ws_config)).await {
        Ok((ws, _response)) => Ok(ws),
        Err(tungstenite::Error::Http(response)) => Err(CloseReason::Rejected {
            status: Some(response.status().as_u16()),
            message: format!(
                "the engine refused the WebSocket: HTTP {}",
                response.status()
            ),
        }),
        Err(e) => Err(CloseReason::Rejected {
            status: None,
            message: format!("WebSocket upgrade: {e}"),
        }),
    }
}

// This runs on the Tokio socket reader, before frames enter the UI queue.
fn inflate_reply(wire: &[u8]) -> Option<Vec<u8>> {
    const MAX: usize = 1 << 20;
    let size = u32::from_be_bytes(wire.get(1..5)?.try_into().ok()?) as usize;
    if !(1..=MAX).contains(&size) || wire.len() > MAX || wire[0] != 0xc1 {
        return None;
    }
    let mut output = vec![0; size + 1];
    let mut decoder = flate2::Decompress::new(true);
    let status = decoder
        .decompress(&wire[5..], &mut output, flate2::FlushDecompress::Finish)
        .ok()?;
    if status != flate2::Status::StreamEnd
        || decoder.total_in() != (wire.len() - 5) as u64
        || decoder.total_out() != size as u64
    {
        return None;
    }
    output.truncate(size);
    Some(output)
}

#[test]
fn compressed_reply() {
    use base64::Engine as _;
    let wire = base64::engine::general_purpose::STANDARD
        .decode("wQAAkAB4nO3GsQkAMAgAsF3oZR7QCxw6Cf4/+EdJpmTXfVMnUkRERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERETk3ywD29KV")
        .unwrap();
    assert_eq!(inflate_reply(&wire).unwrap(), b"KoeWire\r\n".repeat(4096));
    for index in [1, 3, 4, 7, wire.len() - 1] {
        let mut damaged = wire.clone();
        damaged[index] ^= 1;
        assert!(inflate_reply(&damaged).is_none());
    }
    assert!(inflate_reply(&wire[..wire.len() - 1]).is_none());
    assert!(inflate_reply(&[wire.as_slice(), &[0]].concat()).is_none());
}

#[test]
fn best_speed_replies_across_decoder_boundaries() {
    use sha2::{Digest, Sha256};
    let vectors = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../../protocol/schema/koewire/vectors/deflate");
    for size in [32768, 131072, 131073, 300000, 307200, 1048576] {
        let data = std::fs::read(vectors.join(format!("{size}.bin"))).unwrap();
        let (digest, wire) = data.split_at(32);
        let plain = inflate_reply(wire).unwrap_or_else(|| panic!("failed to inflate {size} bytes"));
        assert_eq!(plain.len(), size);
        assert_eq!(&Sha256::digest(plain)[..], digest);
        let mut truncated = wire.to_vec();
        truncated.remove(wire.len() - 5);
        assert!(inflate_reply(&truncated).is_none());
        let mut oversized = wire.to_vec();
        oversized[1..5].copy_from_slice(&1048577_u32.to_be_bytes());
        assert!(inflate_reply(&oversized).is_none());
    }
}
