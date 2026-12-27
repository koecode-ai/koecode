//! The tunnel of a remote engine's page ([`Setup::Tunneled`](crate::web::Setup::Tunneled)): the page's own
//! [`TunnelProxy`].
//!
//! The proxy sends every loopback target of the page into the engine's tunnel while the page is open, whatever its
//! main frame shows, as a browser on the engine's computer would (an OAuth callback to `localhost` from a site of the
//! internet loads as any navigation). Which ports open is the engine's decision. Every other host is dialled from this
//! computer.
//!
//! When the main frame on a loopback port does not load (the webview's load failure, or the proxy's empty answer
//! committed as a page), the proxy's record of that port gives the [cause](TunnelCause).

use std::net::SocketAddr;
use std::sync::{Arc, Mutex, MutexGuard};

use koe_tunnel_proxy::{
    Credentials, DirectDialer, ProxyOptions, SystemDialer, TunnelDialer, TunnelProxy,
};

use crate::web::{loopback_port, TunnelCause, WebError};

/// A refusal of the tunnel for the main frame: its port and why.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Refused {
    pub port: u16,
    pub cause: TunnelCause,
}

/// A tunneled page's proxy. [`close`](Self::close) (or dropping it) stops the proxy and closes every connection it
/// serves.
pub struct PageTunnel {
    proxy: Mutex<Option<TunnelProxy>>,
    address: SocketAddr,
    credentials: Credentials,
}

impl std::fmt::Debug for PageTunnel {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("PageTunnel")
            .field("address", &self.address)
            .finish_non_exhaustive()
    }
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    // It holds no invariant a panic elsewhere could break.
    mutex.lock().unwrap_or_else(|e| e.into_inner())
}

impl PageTunnel {
    /// Starts the proxy of a page of `engine`, whose loopback goes into `tunnels` (the connections core) and whose
    /// other hosts are dialled from this computer. Needs a Tokio runtime.
    pub async fn start(engine: &str, tunnels: Arc<dyn TunnelDialer>) -> Result<Self, WebError> {
        Self::start_with(
            engine,
            tunnels,
            Arc::new(SystemDialer),
            ProxyOptions::default(),
        )
        .await
    }

    /// [`start`](Self::start) with other ways out and options (the tests' doubles).
    pub async fn start_with(
        engine: &str,
        tunnels: Arc<dyn TunnelDialer>,
        direct: Arc<dyn DirectDialer>,
        options: ProxyOptions,
    ) -> Result<Self, WebError> {
        let proxy = TunnelProxy::start(engine.to_owned(), tunnels, direct, options)
            .await
            .map_err(|e| WebError::System(format!("the page's proxy did not start: {e}")))?;
        Ok(Self {
            address: proxy.address(),
            credentials: proxy.credentials().clone(),
            proxy: Mutex::new(Some(proxy)),
        })
    }

    /// Where the page's proxy listens (`127.0.0.1`).
    pub fn address(&self) -> SocketAddr {
        self.address
    }

    /// The credentials the page's webview answers its proxy's challenge with.
    pub fn credentials(&self) -> &Credentials {
        &self.credentials
    }

    /// Why the tunnel refused the loopback page at `url`, if it did since its port's last tunnel opened: for a
    /// main frame that did not load.
    pub fn refusal(&self, url: &url::Url) -> Option<Refused> {
        let port = loopback_port(url)?;
        let cause = lock(&self.proxy).as_ref()?.refusal(port)?;
        Some(Refused {
            port,
            cause: cause.into(),
        })
    }

    /// Stops the proxy: its listener and every connection it serves (the page closed, or its engine was forgotten).
    pub fn close(&self) {
        lock(&self.proxy).take();
    }
}

#[cfg(test)]
mod tests {
    use std::io;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use base64::Engine as _;
    use koe_connections::TunnelError;
    use koe_tunnel_proxy::{BoxFuture, ByteStream, Dialed};
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    use tokio::net::TcpStream;

    use super::*;

    fn url(s: &str) -> url::Url {
        url::Url::parse(s).unwrap()
    }

    /// The engine's tunnel, answering each `CONNECT` with a refusal (or never opened).
    struct Engine {
        refusal: fn() -> TunnelError,
        dials: AtomicUsize,
    }

    impl TunnelDialer for Engine {
        fn open_tunnel(&self, _engine: &str, _port: u16) -> BoxFuture<Result<Dialed, TunnelError>> {
            self.dials.fetch_add(1, Ordering::SeqCst);
            let error = (self.refusal)();
            Box::pin(async move { Err(error) })
        }
    }

    /// No host of the internet in these tests.
    struct NoDirect;

    impl DirectDialer for NoDirect {
        fn open_direct(
            &self,
            _host: &str,
            _port: u16,
        ) -> BoxFuture<io::Result<Box<dyn ByteStream>>> {
            Box::pin(async { Err(io::Error::other("no direct connection in the test")) })
        }
    }

    async fn tunnel(refusal: fn() -> TunnelError) -> (PageTunnel, Arc<Engine>) {
        let engine = Arc::new(Engine {
            refusal,
            dials: AtomicUsize::new(0),
        });
        let tunnel = PageTunnel::start_with(
            "engine-a",
            engine.clone(),
            Arc::new(NoDirect),
            ProxyOptions::default(),
        )
        .await
        .unwrap();
        (tunnel, engine)
    }

    /// What the page's webview asks the proxy for `target` (absolute form, with the page's credentials): the status.
    async fn page_asks(tunnel: &PageTunnel, target: &str) -> u16 {
        let credentials = tunnel.credentials();
        let token = base64::engine::general_purpose::STANDARD.encode(format!(
            "{}:{}",
            credentials.username(),
            credentials.password()
        ));
        let host = url(target).host_str().unwrap().to_owned();
        let port = url(target).port_or_known_default().unwrap();
        let mut stream = TcpStream::connect(tunnel.address()).await.unwrap();
        let head = format!(
            "GET {target} HTTP/1.1\r\nHost: {host}:{port}\r\nProxy-Authorization: Basic {token}\r\n\r\n"
        );
        stream.write_all(head.as_bytes()).await.unwrap();
        let mut answer = Vec::new();
        let mut byte = [0u8; 1];
        while !answer.ends_with(b"\r\n") {
            assert_eq!(1, stream.read(&mut byte).await.unwrap(), "an answer");
            answer.push(byte[0]);
        }
        let line = String::from_utf8(answer).unwrap();
        line.split(' ').nth(1).unwrap().parse().unwrap()
    }

    #[tokio::test]
    async fn the_page_reaches_its_engines_loopback_whatever_its_main_frame_shows() {
        let (tunnel, engine) = tunnel(|| TunnelError::Refused { status: 403 }).await;
        assert!(tunnel.address().ip().is_loopback());
        // From the start, with no load told: every loopback form of every port goes to the engine.
        for (n, target) in [
            "http://localhost:5173/",
            "http://127.0.0.1:5174/",
            "http://[::1]:3000/callback?code=x",
        ]
        .iter()
        .enumerate()
        {
            assert_eq!(403, page_asks(&tunnel, target).await, "{target}");
            assert_eq!(n + 1, engine.dials.load(Ordering::SeqCst), "{target}");
        }
        // The engine's refusal is the cause of the main frame on that port.
        assert_eq!(
            Some(Refused {
                port: 5173,
                cause: TunnelCause::PortNotServed
            }),
            tunnel.refusal(&url("http://localhost:5173/"))
        );
    }

    #[tokio::test]
    async fn a_failed_main_frame_tells_the_proxys_cause() {
        let agent = url("http://localhost:3000/x");
        let (busy, _) = tunnel(|| TunnelError::Refused { status: 429 }).await;
        assert_eq!(None, busy.refusal(&agent));
        assert_eq!(429, page_asks(&busy, agent.as_str()).await);
        assert_eq!(
            Some(Refused {
                port: 3000,
                cause: TunnelCause::TooManyConnections
            }),
            busy.refusal(&agent)
        );
        let (offline, _) = tunnel(|| TunnelError::NotOpen("engine-a".into())).await;
        assert_eq!(502, page_asks(&offline, agent.as_str()).await);
        assert_eq!(
            Some(Refused {
                port: 3000,
                cause: TunnelCause::EngineOffline
            }),
            offline.refusal(&agent)
        );
        // Not a loopback page: no cause.
        assert_eq!(None, offline.refusal(&url("https://example.com/")));
        // Closed: the proxy is gone, and the page's tunnel says nothing more.
        offline.close();
        assert_eq!(None, offline.refusal(&agent));
    }
}
