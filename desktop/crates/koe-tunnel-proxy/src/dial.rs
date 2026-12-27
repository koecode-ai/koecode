//! The two ways out of the proxy, as traits, so the proxy is tested against doubles: the engine's tunnel
//! ([`TunnelDialer`], implemented by the connections core's dialer, [`Connections::dial_tunnel`]) and a direct
//! connection from this computer ([`DirectDialer`], [`SystemDialer`]).

use std::future::Future;
use std::io;
use std::pin::Pin;
use std::time::Duration;

use koe_connections::{Connections, TunnelError};
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::net::TcpStream;

/// A boxed future the proxy can spawn.
pub type BoxFuture<T> = Pin<Box<dyn Future<Output = T> + Send + 'static>>;

/// The longest a direct connection to a host that is not loopback may take to open.
pub const DIRECT_CONNECT_TIMEOUT: Duration = Duration::from_secs(10);

/// A byte stream both ways.
pub trait ByteStream: AsyncRead + AsyncWrite + Unpin + Send + 'static {}

impl<T: AsyncRead + AsyncWrite + Unpin + Send + 'static> ByteStream for T {}

/// An open tunnel: its stream, and a future that ends when the engine's KoeWire connection it was opened beside does.
pub struct Dialed {
    pub stream: Box<dyn ByteStream>,
    pub engine_gone: BoxFuture<()>,
}

/// Opens a stream to `localhost:<port>` of an engine's computer (`CONNECT localhost:<port>` to the engine).
pub trait TunnelDialer: Send + Sync + 'static {
    fn open_tunnel(&self, engine: &str, port: u16) -> BoxFuture<Result<Dialed, TunnelError>>;
}

impl TunnelDialer for Connections {
    fn open_tunnel(&self, engine: &str, port: u16) -> BoxFuture<Result<Dialed, TunnelError>> {
        let connections = self.clone();
        let engine = engine.to_owned();
        Box::pin(async move {
            let tunnel = connections.dial_tunnel(&engine, port).await?;
            let mut gone = tunnel.engine_gone();
            Ok(Dialed {
                stream: Box::new(tunnel),
                engine_gone: Box::pin(async move { gone.wait().await }),
            })
        })
    }
}

/// Opens a connection from this computer to a host that is not loopback, as a browser would.
pub trait DirectDialer: Send + Sync + 'static {
    /// `host` is bare (an IPv6 address without brackets).
    fn open_direct(&self, host: &str, port: u16) -> BoxFuture<io::Result<Box<dyn ByteStream>>>;
}

/// The system's TCP, within [`DIRECT_CONNECT_TIMEOUT`].
#[derive(Clone, Copy, Debug, Default)]
pub struct SystemDialer;

impl DirectDialer for SystemDialer {
    fn open_direct(&self, host: &str, port: u16) -> BoxFuture<io::Result<Box<dyn ByteStream>>> {
        let host = host.to_owned();
        Box::pin(async move {
            let stream =
                tokio::time::timeout(DIRECT_CONNECT_TIMEOUT, TcpStream::connect((host, port)))
                    .await
                    .map_err(|_| io::Error::new(io::ErrorKind::TimedOut, "no answer"))??;
            let _ = stream.set_nodelay(true);
            Ok(Box::new(stream) as Box<dyn ByteStream>)
        })
    }
}
