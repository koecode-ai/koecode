//! The tunnel dialer: a byte stream to a port of a remote engine's computer's loopback, through the engine's
//! loopback tunnel (`protocol/schema/koewire/README.md`, «Loopback tunnel»).
//!
//! It is generic: it knows nothing of web views or of who uses the stream. A tunnel goes the way the engine's KoeWire
//! connection goes **now**, with the same TLS 1.3, client identity and pin ([`crate::tls`]), so there is no second
//! TLS stack and no second notion of where an engine is:
//!
//! - over TCP, to the host and port that answered the KoeWire connection;
//! - through the own engine's forward, to the local port of the engine's **tunnels forward** (a `remote.forward` with
//!   `tunnels: true`, given with [`Connections::route_tunnels`]), never the KoeWire connection's forward: a page's
//!   connections must not starve it. Without that port there is no tunnel through the forward.
//!
//! On the stream it sends `CONNECT localhost:<port>` and reads the engine's answer: `200` hands the stream over; any
//! other status is the refusal ([`TunnelError::Refused`]); a close with no answer means the engine does not allow
//! it ([`TunnelError::NotAllowed`]). A tunnel carries its KoeWire connection's end ([`EngineGone`]): when that connection
//! finishes, the tunnels opened beside it learn it, and no new one opens until a connection is open again.
//!
//! Nothing here is logged: the address, the port and the identity stay in the core.

use std::pin::Pin;
use std::task::{Context, Poll};

use tokio::io::{AsyncRead, AsyncReadExt as _, AsyncWrite, AsyncWriteExt as _, ReadBuf};
use tokio::net::TcpStream;
use tokio::sync::watch;
use tokio::time::timeout;
use tokio_rustls::client::TlsStream;

use crate::connection::{endpoint, Connections, EngineId, NotOpen, RemoteDial, Transport};
use crate::tls;

/// The largest answer head the dialer reads from the engine (the engine's own requests are capped the same).
pub const MAX_TUNNEL_ANSWER_BYTES: usize = 4096;

/// Why a tunnel could not open.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
pub enum TunnelError {
    /// The engine has no open KoeWire connection now (still connecting, closed, or never opened).
    #[error("no open connection to engine {0}")]
    NotOpen(EngineId),
    /// The engine's connection has no way for tunnels: the local engine (Unix socket), or a connection through the
    /// forward without a tunnels forward.
    #[error("no tunnel route to engine {0}")]
    NoRoute(EngineId),
    /// The engine could not be reached (TCP, TLS, the pin, the time limit).
    #[error("tunnel: {0}")]
    Unreachable(String),
    /// The engine closed the connection without an answer: it does not allow this device a tunnel now.
    #[error("the engine closed the tunnel without an answer")]
    NotAllowed,
    /// The engine answered with this status instead of `200` (`400`, `403`, `429`, `431`, `502`, `503`…).
    #[error("the engine refused the tunnel: HTTP {status}")]
    Refused { status: u16 },
}

/// Fires when the KoeWire connection a tunnel was opened beside is finished. Cloning shares it.
#[derive(Clone, Debug)]
pub struct EngineGone(watch::Receiver<bool>);

impl EngineGone {
    /// Whether the connection is finished already.
    pub fn is_gone(&self) -> bool {
        *self.0.borrow()
    }

    /// Waits until the connection is finished (at once if it is).
    pub async fn wait(&mut self) {
        // An error means the sender was dropped with its connection: gone too.
        let _ = self.0.wait_for(|gone| *gone).await;
    }
}

/// An open tunnel: the stream to the engine's loopback port, with its connection's end.
pub struct Tunnel {
    stream: TlsStream<TcpStream>,
    gone: EngineGone,
}

impl Tunnel {
    /// The end of the KoeWire connection the tunnel was opened beside.
    pub fn engine_gone(&self) -> EngineGone {
        self.gone.clone()
    }
}

impl std::fmt::Debug for Tunnel {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Tunnel").finish_non_exhaustive()
    }
}

impl AsyncRead for Tunnel {
    fn poll_read(
        mut self: Pin<&mut Self>,
        cx: &mut Context<'_>,
        buf: &mut ReadBuf<'_>,
    ) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.stream).poll_read(cx, buf)
    }
}

impl AsyncWrite for Tunnel {
    fn poll_write(
        mut self: Pin<&mut Self>,
        cx: &mut Context<'_>,
        buf: &[u8],
    ) -> Poll<std::io::Result<usize>> {
        Pin::new(&mut self.stream).poll_write(cx, buf)
    }

    fn poll_flush(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.stream).poll_flush(cx)
    }

    fn poll_shutdown(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.stream).poll_shutdown(cx)
    }
}

/// Where one tunnel goes, read from the engine's connection when it is dialed.
struct Route {
    host: String,
    port: u16,
    remote: RemoteDial,
    gone: EngineGone,
}

impl Connections {
    /// Only the adopted channel may supply the proxy route for its logical engine.
    /// Its separate forward lives and dies with it. A stale update cannot displace another winner.
    pub fn route_tunnels(
        &self,
        engine_id: &str,
        handle: Option<&str>,
        port: Option<u16>,
    ) -> Result<(), NotOpen> {
        let handle = handle.ok_or_else(|| NotOpen(engine_id.to_owned()))?;
        let entries = self.entries();
        let missing = || NotOpen(handle.to_owned());
        let conn = entries
            .get(handle)
            .filter(|c| c.logical_engine.as_deref() == Some(engine_id))
            .ok_or_else(missing)?;
        if entries.iter().any(|(key, c)| {
            key != handle && c.logical_engine.as_deref() == Some(engine_id) && c.lock().selected
        }) {
            return Err(missing());
        }
        let mut state = conn.lock();
        if !state.open || state.finished {
            return Err(missing());
        }
        state.selected = true;
        state.tunnel_port = port.filter(|p| *p != 0);
        Ok(())
    }

    /// Opens a tunnel to `localhost:<port>` of `engine_id`'s computer, the way its KoeWire connection goes now, within
    /// the connection's connect time.
    pub async fn dial_tunnel(&self, engine_id: &str, port: u16) -> Result<Tunnel, TunnelError> {
        let route = self.tunnel_route(engine_id)?;
        let limit = self.shared.config.connect_timeout;
        match timeout(limit, dial(&route, port)).await {
            Ok(Ok(stream)) => Ok(Tunnel {
                stream,
                gone: route.gone,
            }),
            Ok(Err(e)) => Err(e),
            Err(_) => Err(TunnelError::Unreachable(format!(
                "no answer from the engine in {limit:?}"
            ))),
        }
    }

    fn tunnel_route(&self, engine_id: &str) -> Result<Route, TunnelError> {
        let not_open = || TunnelError::NotOpen(engine_id.to_owned());
        let conn = {
            let entries = self.entries();
            entries
                .values()
                .find(|c| c.logical_engine.as_deref() == Some(engine_id) && c.lock().selected)
                .or_else(|| {
                    entries
                        .get(engine_id)
                        .filter(|c| c.logical_engine.is_none())
                })
                .cloned()
                .ok_or_else(not_open)?
        };
        let (transport, host, tunnel_port) = {
            let state = conn.lock();
            if !state.open || state.finished {
                return Err(not_open());
            }
            (state.transport, state.host.clone(), state.tunnel_port)
        };
        let remote = conn
            .remote
            .clone()
            .ok_or_else(|| TunnelError::NoRoute(engine_id.to_owned()))?;
        let gone = EngineGone(conn.gone.subscribe());
        let (host, port) = match (transport, host) {
            (Some(Transport::Tcp), Some(host)) => (host, remote.port),
            (Some(Transport::Forward), _) => {
                let local =
                    tunnel_port.ok_or_else(|| TunnelError::NoRoute(engine_id.to_owned()))?;
                ("127.0.0.1".to_owned(), local)
            }
            _ => return Err(TunnelError::NoRoute(engine_id.to_owned())),
        };
        Ok(Route {
            host,
            port,
            remote,
            gone,
        })
    }
}

/// The `CONNECT` sent to the engine for `port`, byte for byte: always to `localhost`, whatever the page wrote.
pub fn connect_request(port: u16) -> String {
    format!("CONNECT localhost:{port} HTTP/1.1\r\nHost: localhost:{port}\r\n\r\n")
}

/// TCP, the TLS of the engine's connection, then `CONNECT localhost:<port>` and the engine's answer.
async fn dial(route: &Route, target: u16) -> Result<TlsStream<TcpStream>, TunnelError> {
    let address = endpoint(&route.host, route.port);
    let tcp = TcpStream::connect(&address)
        .await
        .map_err(|e| TunnelError::Unreachable(e.to_string()))?;
    let _ = tcp.set_nodelay(true);
    let attempt = tls::new_attempt(&route.remote.identity, route.remote.pin)
        .map_err(|e| TunnelError::Unreachable(e.to_string()))?;
    let name =
        tls::server_name(&route.host).map_err(|e| TunnelError::Unreachable(e.to_string()))?;
    let connector = tokio_rustls::TlsConnector::from(attempt.config.clone());
    let mut stream = connector.connect(name, tcp).await.map_err(|e| {
        let capture = attempt.capture.lock().unwrap_or_else(|e| e.into_inner());
        if capture.rejected {
            TunnelError::Unreachable("the engine's certificate is not the pinned one".into())
        } else {
            TunnelError::Unreachable(e.to_string())
        }
    })?;
    let request = connect_request(target);
    stream
        .write_all(request.as_bytes())
        .await
        .map_err(|e| TunnelError::Unreachable(e.to_string()))?;
    stream
        .flush()
        .await
        .map_err(|e| TunnelError::Unreachable(e.to_string()))?;
    match read_answer(&mut stream).await? {
        200 => Ok(stream),
        status => Err(TunnelError::Refused { status }),
    }
}

/// Reads the answer's head byte by byte, so nothing after it is taken from the stream, and gives its status.
async fn read_answer(stream: &mut (impl AsyncRead + Unpin)) -> Result<u16, TunnelError> {
    let mut head = Vec::with_capacity(64);
    let mut byte = [0u8; 1];
    while !head.ends_with(b"\r\n\r\n") {
        if head.len() >= MAX_TUNNEL_ANSWER_BYTES {
            return Err(TunnelError::Unreachable(
                "the engine's answer is too long".into(),
            ));
        }
        match stream.read(&mut byte).await {
            Ok(0) if head.is_empty() => return Err(TunnelError::NotAllowed),
            Ok(0) => {
                return Err(TunnelError::Unreachable(
                    "the engine's answer ended early".into(),
                ))
            }
            Ok(_) => head.push(byte[0]),
            // A reset or a TLS close before any answer is the engine's refusal without one.
            Err(_) if head.is_empty() => return Err(TunnelError::NotAllowed),
            Err(e) => return Err(TunnelError::Unreachable(e.to_string())),
        }
    }
    parse_status(&head).ok_or_else(|| TunnelError::Unreachable("a malformed answer".into()))
}

/// The status of `HTTP/1.x <status> …`.
fn parse_status(head: &[u8]) -> Option<u16> {
    let line = head.split(|b| *b == b'\n').next()?;
    let line = std::str::from_utf8(line).ok()?.trim_end_matches('\r');
    let mut parts = line.splitn(3, ' ');
    let version = parts.next()?;
    if !version.starts_with("HTTP/1.") {
        return None;
    }
    let status = parts.next()?;
    if status.len() != 3 {
        return None;
    }
    status.parse().ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn statuses() {
        assert_eq!(Some(200), parse_status(b"HTTP/1.1 200 OK\r\n\r\n"));
        assert_eq!(
            Some(403),
            parse_status(b"HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n")
        );
        assert_eq!(Some(503), parse_status(b"HTTP/1.0 503\r\n\r\n"));
        assert_eq!(None, parse_status(b"SSH-2.0\r\n\r\n"));
        assert_eq!(None, parse_status(b"HTTP/1.1 2000 OK\r\n\r\n"));
    }

    #[tokio::test]
    async fn an_answer_is_read_up_to_its_head_only() {
        let (mut a, mut b) = tokio::io::duplex(64);
        b.write_all(b"HTTP/1.1 200 OK\r\n\r\nrest").await.unwrap();
        assert_eq!(Ok(200), read_answer(&mut a).await);
        let mut rest = [0u8; 4];
        a.read_exact(&mut rest).await.unwrap();
        assert_eq!(b"rest", &rest);
    }

    #[tokio::test]
    async fn a_close_without_an_answer_is_not_allowed() {
        let (mut a, b) = tokio::io::duplex(64);
        drop(b);
        assert_eq!(Err(TunnelError::NotAllowed), read_answer(&mut a).await);
    }

    #[tokio::test]
    async fn an_endless_answer_stops_at_the_limit() {
        let (mut a, mut b) = tokio::io::duplex(8192);
        b.write_all(&[b'x'; 5000]).await.unwrap();
        assert!(matches!(
            read_answer(&mut a).await,
            Err(TunnelError::Unreachable(_))
        ));
    }

    #[tokio::test]
    async fn an_answer_that_is_not_http_or_is_over_the_limit_with_its_end_fails() {
        let over = format!(
            "HTTP/1.1 200 OK\r\nX-Padding: {}\r\n\r\n",
            "a".repeat(MAX_TUNNEL_ANSWER_BYTES)
        );
        for answer in [
            "SSH-2.0-OpenSSH_9.6\r\n\r\n".to_owned(),
            "HTTP/1.1 OK\r\n\r\n".to_owned(),
            over,
        ] {
            let (mut a, mut b) = tokio::io::duplex(8192);
            b.write_all(answer.as_bytes()).await.unwrap();
            assert!(
                matches!(read_answer(&mut a).await, Err(TunnelError::Unreachable(_))),
                "{:?}",
                &answer[..20]
            );
        }
        // An answer that ends exactly at the limit is still read.
        let start = "HTTP/1.1 200 OK\r\nX: ";
        let exact = format!(
            "{start}{}\r\n\r\n",
            "a".repeat(MAX_TUNNEL_ANSWER_BYTES - start.len() - 4)
        );
        let (mut a, mut b) = tokio::io::duplex(8192);
        b.write_all(exact.as_bytes()).await.unwrap();
        assert_eq!(Ok(200), read_answer(&mut a).await);
    }
}
