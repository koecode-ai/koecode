//! Test engines for the connection tests: a WebSocket server over mutual TLS (as the engine's TCP listener: TLS 1.3,
//! a client certificate requested and not verified) and one over the local socket. Each follows a [`Script`] and logs
//! what it saw.
#![allow(dead_code)]

use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::{SinkExt as _, StreamExt as _};
use koe_connections::{ClientIdentity, ConnectionConfig, Connections, Event, FileIdentityStore};
use rustls::pki_types::{CertificateDer, PrivateKeyDer, PrivatePkcs8KeyDer, UnixTime};
use rustls::server::danger::{ClientCertVerified, ClientCertVerifier};
use rustls::{DigitallySignedStruct, DistinguishedName, SignatureScheme};
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::net::TcpListener;
use tokio::sync::mpsc;
use tokio_tungstenite::tungstenite::handshake::server::{ErrorResponse, Request, Response};
use tokio_tungstenite::tungstenite::http::StatusCode;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::protocol::CloseFrame;
use tokio_tungstenite::tungstenite::Message;

/// What a test engine does with each connection.
#[derive(Clone, Debug)]
pub enum Script {
    SlowFrame,
    /// Echoes every frame back.
    Echo,
    /// Sends these frames, then closes with `code` and `reason`.
    SendThenClose {
        frames: Vec<Vec<u8>>,
        code: u16,
        reason: String,
    },
    /// Sends these frames, then drops the connection without a WebSocket close.
    SendThenDrop {
        frames: Vec<Vec<u8>>,
    },
    /// Answers the upgrade with this HTTP status.
    RefuseUpgrade(u16),
    /// Closes the stream as soon as it is accepted, before reading anything (a local peer the engine does not admit).
    DropOnAccept,
    /// Never answers anything (no traffic, ever).
    Silent,
    /// Opens and reads nothing more, so that what is sent to it stops fitting. With `talks` it still sends pongs, and
    /// logs a close with no code once the client let go of the stream.
    StopsReading {
        talks: bool,
    },
}

/// What a test engine saw.
#[derive(Default, Debug)]
pub struct Seen {
    /// Streams accepted (TCP or Unix).
    pub accepted: usize,
    pub failed_handshakes: usize,
    pub offered_certificates: usize,
    /// WebSocket upgrades that reached the handler (after TLS).
    pub upgrades: usize,
    /// The client certificate of each TLS handshake that completed.
    pub client_certificates: Vec<Vec<u8>>,
    /// The headers of each upgrade request, lower-case names.
    pub headers: Vec<Vec<(String, String)>>,
    /// The close code of each close the client sent.
    pub closes: Vec<Option<u16>>,
    /// The frames received, in order.
    pub frames: Vec<Vec<u8>>,
    /// The request line of each `CONNECT` (tunnel) received, in order.
    pub connects: Vec<String>,
    /// The client certificate of each `CONNECT`'s TLS connection.
    pub tunnel_client_certificates: Vec<Vec<u8>>,
}

/// How a test engine answers a `CONNECT` (its loopback tunnel).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TunnelAnswer {
    /// `200`, then echoes every byte back.
    Echo,
    /// This status with `Connection: close`, then closes.
    Status(u16),
    /// Closes with no answer (the engine does not allow it).
    Close,
    /// Reads the `CONNECT` and never answers, holding the connection open.
    Silent,
}

/// The tunnel answer of a test engine, which a test may change while it runs.
pub type Tunnels = Arc<Mutex<TunnelAnswer>>;

pub type SeenLog = Arc<Mutex<Seen>>;

/// A new P-256 identity, for an engine or a client.
pub fn identity(name: &str) -> ClientIdentity {
    ClientIdentity::generate(name).expect("identity")
}

/// Accepts any client certificate (or none), as the engine's `tls.RequestClientCert`, and checks the handshake
/// signature with it.
#[derive(Debug)]
struct AnyClientCertificate {
    seen: SeenLog,
    provider: Arc<rustls::crypto::CryptoProvider>,
}

impl ClientCertVerifier for AnyClientCertificate {
    fn offer_client_auth(&self) -> bool {
        true
    }
    fn client_auth_mandatory(&self) -> bool {
        false
    }
    fn root_hint_subjects(&self) -> &[DistinguishedName] {
        &[]
    }
    fn verify_client_cert(
        &self,
        _: &CertificateDer<'_>,
        _: &[CertificateDer<'_>],
        _: UnixTime,
    ) -> Result<ClientCertVerified, rustls::Error> {
        self.seen.lock().unwrap().offered_certificates += 1;
        Ok(ClientCertVerified::assertion())
    }
    fn verify_tls12_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<rustls::client::danger::HandshakeSignatureValid, rustls::Error> {
        rustls::crypto::verify_tls12_signature(
            message,
            cert,
            dss,
            &self.provider.signature_verification_algorithms,
        )
    }
    fn verify_tls13_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<rustls::client::danger::HandshakeSignatureValid, rustls::Error> {
        rustls::crypto::verify_tls13_signature(
            message,
            cert,
            dss,
            &self.provider.signature_verification_algorithms,
        )
    }
    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.provider
            .signature_verification_algorithms
            .supported_schemes()
    }
}

/// A test engine over mutual TLS on 127.0.0.1.
pub struct TlsEngine {
    pub port: u16,
    pub certificate: ClientIdentity,
    pub seen: SeenLog,
    /// How it answers a `CONNECT` (echo at first).
    pub tunnels: Tunnels,
}

impl TlsEngine {
    /// TLS 1.3 only, as the engine.
    pub async fn start(script: Script) -> TlsEngine {
        Self::start_with(script, &[&rustls::version::TLS13]).await
    }

    /// Only TLS 1.2: a handshake with the client (1.3 only) fails.
    pub async fn start_tls12_only(script: Script) -> TlsEngine {
        Self::start_with(script, &[&rustls::version::TLS12]).await
    }

    async fn start_with(
        script: Script,
        versions: &[&'static rustls::SupportedProtocolVersion],
    ) -> TlsEngine {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        Self::serve_on(listener, script, versions)
    }

    /// TLS 1.3, but each accepted connection waits `delay` before its handshake (a slower path to the engine).
    pub async fn start_delayed(script: Script, delay: Duration) -> TlsEngine {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        Self::serve_delayed(listener, script, &[&rustls::version::TLS13], delay)
    }

    /// TLS 1.3 with `certificate`: the same engine on another path (its forward).
    pub async fn start_as(script: Script, certificate: ClientIdentity) -> TlsEngine {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        Self::serve(
            listener,
            script,
            &[&rustls::version::TLS13],
            Duration::ZERO,
            certificate,
        )
    }

    fn serve_on(
        listener: TcpListener,
        script: Script,
        versions: &[&'static rustls::SupportedProtocolVersion],
    ) -> TlsEngine {
        Self::serve_delayed(listener, script, versions, Duration::ZERO)
    }

    fn serve_delayed(
        listener: TcpListener,
        script: Script,
        versions: &[&'static rustls::SupportedProtocolVersion],
        delay: Duration,
    ) -> TlsEngine {
        Self::serve(listener, script, versions, delay, identity("engine"))
    }

    fn serve(
        listener: TcpListener,
        script: Script,
        versions: &[&'static rustls::SupportedProtocolVersion],
        delay: Duration,
        certificate: ClientIdentity,
    ) -> TlsEngine {
        let provider = Arc::new(rustls::crypto::ring::default_provider());
        let key = PrivateKeyDer::Pkcs8(PrivatePkcs8KeyDer::from(
            certificate.private_key_pkcs8_der.clone(),
        ));
        let seen = SeenLog::default();
        let config = rustls::ServerConfig::builder_with_provider(provider.clone())
            .with_protocol_versions(versions)
            .unwrap()
            .with_client_cert_verifier(Arc::new(AnyClientCertificate {
                provider,
                seen: seen.clone(),
            }))
            .with_single_cert(
                vec![CertificateDer::from(certificate.certificate_der.clone())],
                key,
            )
            .unwrap();
        let acceptor = tokio_rustls::TlsAcceptor::from(Arc::new(config));
        let port = listener.local_addr().unwrap().port();
        let log = seen.clone();
        let tunnels = Tunnels::new(Mutex::new(TunnelAnswer::Echo));
        let answer = tunnels.clone();
        tokio::spawn(async move {
            loop {
                let Ok((tcp, _)) = listener.accept().await else {
                    return;
                };
                log.lock().unwrap().accepted += 1;
                let (acceptor, log, script) = (acceptor.clone(), log.clone(), script.clone());
                let answer = answer.clone();
                tokio::spawn(async move {
                    tokio::time::sleep(delay).await;
                    match script {
                        Script::DropOnAccept => return drop(tcp),
                        // Not even the TLS handshake is answered.
                        Script::Silent => return serve(tcp, script, log).await,
                        _ => {}
                    }
                    let Ok(tls) = acceptor.accept(tcp).await else {
                        log.lock().unwrap().failed_handshakes += 1;
                        return;
                    };
                    let certificate = tls
                        .get_ref()
                        .1
                        .peer_certificates()
                        .and_then(|c| c.first())
                        .map(|c| c.to_vec());
                    // As the engine: a `CONNECT` is read before the WebSocket upgrade, on the same listener.
                    let mut tls = tokio::io::BufReader::new(tls);
                    let connect = {
                        use tokio::io::AsyncBufReadExt as _;
                        matches!(tls.fill_buf().await, Ok(b) if b.starts_with(b"CONNECT "))
                    };
                    if connect {
                        if let Some(cert) = certificate {
                            log.lock().unwrap().tunnel_client_certificates.push(cert);
                        }
                        let answer = *answer.lock().unwrap();
                        return serve_tunnel(tls, answer, log).await;
                    }
                    if let Some(cert) = certificate {
                        log.lock().unwrap().client_certificates.push(cert);
                    }
                    serve(tls, script, log).await;
                });
            }
        });
        TlsEngine {
            port,
            certificate,
            seen,
            tunnels,
        }
    }

    /// From now on, every `CONNECT` gets `answer`.
    pub fn answer_tunnels(&self, answer: TunnelAnswer) {
        *self.tunnels.lock().unwrap() = answer;
    }

    /// The engine's SPKI pin, hex.
    pub fn pin(&self) -> String {
        self.certificate.spki_sha256().unwrap().to_hex()
    }
}

/// On one port: a server on ::1 that never answers (accepts, then silence) and the engine on 127.0.0.1.
pub async fn silent_and_answering_on_one_port() -> (TlsEngine, TlsEngine) {
    for _ in 0..20 {
        let v4 = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let port = v4.local_addr().unwrap().port();
        if let Ok(v6) = TcpListener::bind(("::1", port)).await {
            let silent = TlsEngine::serve_on(v6, Script::Silent, &[&rustls::version::TLS13]);
            let engine = TlsEngine::serve_on(v4, Script::Echo, &[&rustls::version::TLS13]);
            return (silent, engine);
        }
    }
    panic!("no port free on both 127.0.0.1 and ::1");
}

/// One `CONNECT`: its head read and logged, then the answer.
async fn serve_tunnel<S: AsyncRead + AsyncWrite + Unpin>(
    mut stream: S,
    answer: TunnelAnswer,
    log: SeenLog,
) {
    use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
    let mut head = Vec::new();
    let mut byte = [0u8; 1];
    while !head.ends_with(b"\r\n\r\n") {
        match stream.read(&mut byte).await {
            Ok(1) => head.push(byte[0]),
            _ => return,
        }
    }
    let line = String::from_utf8_lossy(&head)
        .lines()
        .next()
        .unwrap_or_default()
        .to_owned();
    log.lock().unwrap().connects.push(line);
    match answer {
        TunnelAnswer::Close => {}
        TunnelAnswer::Silent => {
            let mut buf = [0u8; 1024];
            while let Ok(n) = stream.read(&mut buf).await {
                if n == 0 {
                    return;
                }
            }
        }
        TunnelAnswer::Status(status) => {
            let answer = format!("HTTP/1.1 {status} Refused\r\nConnection: close\r\n\r\n");
            let _ = stream.write_all(answer.as_bytes()).await;
            let _ = stream.shutdown().await;
        }
        TunnelAnswer::Echo => {
            if stream.write_all(b"HTTP/1.1 200 OK\r\n\r\n").await.is_err() {
                return;
            }
            let _ = stream.flush().await;
            let mut buf = [0u8; 4096];
            loop {
                match stream.read(&mut buf).await {
                    Ok(0) | Err(_) => return,
                    Ok(n) => {
                        if stream.write_all(&buf[..n]).await.is_err() {
                            return;
                        }
                        let _ = stream.flush().await;
                    }
                }
            }
        }
    }
}

/// A test engine on a local socket in `dir`: a Unix socket at `path`, or on Windows the named pipe that path names
/// (`koe_platform::local::pipe_of`), as the engine listens.
pub struct LocalEngine {
    pub path: PathBuf,
    pub seen: SeenLog,
}

impl LocalEngine {
    pub async fn start(dir: &Path, script: Script) -> LocalEngine {
        let path = dir.join("e.sock");
        let seen = SeenLog::default();
        let log = seen.clone();
        let mut accept = accepter(&path);
        tokio::spawn(async move {
            loop {
                let Some(stream) = accept().await else {
                    return;
                };
                log.lock().unwrap().accepted += 1;
                let (log, script) = (log.clone(), script.clone());
                tokio::spawn(async move {
                    if matches!(script, Script::DropOnAccept) {
                        drop(stream);
                        return;
                    }
                    serve(stream, script, log).await;
                });
            }
        });
        LocalEngine { path, seen }
    }
}

trait LocalStream: AsyncRead + AsyncWrite + Unpin + Send + 'static {}
impl<T: AsyncRead + AsyncWrite + Unpin + Send + 'static> LocalStream for T {}

type Accepted =
    std::pin::Pin<Box<dyn std::future::Future<Output = Option<Box<dyn LocalStream>>> + Send>>;

/// The next connection to the local socket at `path`, each time it is called; `None` when it can take no more.
#[cfg(unix)]
fn accepter(path: &Path) -> impl FnMut() -> Accepted + Send {
    let listener = Arc::new(tokio::net::UnixListener::bind(path).unwrap());
    move || {
        let listener = listener.clone();
        Box::pin(async move {
            let (stream, _) = listener.accept().await.ok()?;
            Some(Box::new(stream) as Box<dyn LocalStream>)
        })
    }
}

#[cfg(windows)]
fn accepter(path: &Path) -> impl FnMut() -> Accepted + Send {
    use tokio::net::windows::named_pipe::ServerOptions;
    let name = koe_platform::local::pipe_of(path).unwrap();
    let first = ServerOptions::new()
        .first_pipe_instance(true)
        .create(&name)
        .unwrap();
    let next = Arc::new(tokio::sync::Mutex::new(first));
    move || {
        let (next, name) = (next.clone(), name.clone());
        Box::pin(async move {
            let mut next = next.lock().await;
            next.connect().await.ok()?;
            let following = ServerOptions::new().create(&name).ok()?;
            let connected = std::mem::replace(&mut *next, following);
            Some(Box::new(connected) as Box<dyn LocalStream>)
        })
    }
}

// The handshake callback's error type is tungstenite's own.
#[allow(clippy::result_large_err)]
async fn serve<S: AsyncRead + AsyncWrite + Unpin>(stream: S, script: Script, log: SeenLog) {
    if matches!(script, Script::Silent) {
        // Holds the stream open without a byte.
        let _keep = stream;
        tokio::time::sleep(Duration::from_secs(3600)).await;
        return;
    }
    let refuse = match script {
        Script::RefuseUpgrade(status) => Some(status),
        _ => None,
    };
    let header_log = log.clone();
    let callback =
        move |request: &Request, response: Response| -> Result<Response, ErrorResponse> {
            let headers = request
                .headers()
                .iter()
                .map(|(k, v)| {
                    (
                        k.as_str().to_lowercase(),
                        v.to_str().unwrap_or_default().to_owned(),
                    )
                })
                .collect();
            header_log.lock().unwrap().headers.push(headers);
            if let Some(status) = refuse {
                let mut error = ErrorResponse::new(None);
                *error.status_mut() = StatusCode::from_u16(status).unwrap();
                return Err(error);
            }
            Ok(response)
        };
    let Ok(mut ws) = tokio_tungstenite::accept_hdr_async(stream, callback).await else {
        return;
    };
    log.lock().unwrap().upgrades += 1;
    match script {
        Script::SendThenClose {
            frames,
            code,
            reason,
        } => {
            for frame in frames {
                ws.send(Message::Binary(frame.into())).await.unwrap();
            }
            let frame = CloseFrame {
                code: CloseCode::from(code),
                reason: reason.into(),
            };
            let _ = ws.close(Some(frame)).await;
            // Waits for the client's reply to the close.
            while let Some(Ok(_)) = ws.next().await {}
            return;
        }
        Script::SendThenDrop { frames } => {
            for frame in frames {
                ws.send(Message::Binary(frame.into())).await.unwrap();
            }
            ws.flush().await.unwrap();
            drop(ws);
            return;
        }
        Script::SlowFrame => {
            use tokio::io::AsyncWriteExt as _;
            let stream = ws.get_mut();
            stream.write_all(&[0x02, 4]).await.unwrap();
            for byte in 0..8 {
                tokio::time::sleep(Duration::from_millis(75)).await;
                if byte == 4 {
                    // A pong, then the last four bytes and an empty final continuation.
                    stream.write_all(&[0x8a, 2, 72, 73, 0, 4]).await.unwrap();
                }
                stream.write_all(&[byte]).await.unwrap();
                stream.flush().await.unwrap();
            }
            stream.write_all(&[0x80, 0]).await.unwrap();
            stream.flush().await.unwrap();
            std::future::pending::<()>().await;
        }
        Script::StopsReading { talks } => {
            while !talks || ws.send(Message::Pong(Vec::new().into())).await.is_ok() {
                tokio::time::sleep(Duration::from_millis(20)).await;
            }
            log.lock().unwrap().closes.push(None);
            return;
        }
        _ => {}
    }
    while let Some(message) = ws.next().await {
        match message {
            Ok(Message::Binary(bytes)) => {
                log.lock().unwrap().frames.push(bytes.to_vec());
                if ws.send(Message::Binary(bytes)).await.is_err() {
                    return;
                }
            }
            Ok(Message::Close(frame)) => {
                log.lock()
                    .unwrap()
                    .closes
                    .push(frame.map(|f| u16::from(f.code)));
            }
            Ok(_) => {}
            Err(_) => return,
        }
    }
}

/// A client side: the connections with their own identity file, and the events of each connection.
pub struct Client {
    pub connections: Connections,
    pub identity_path: PathBuf,
    _dir: tempfile::TempDir,
}

impl Client {
    pub fn new() -> Client {
        Self::with_config(ConnectionConfig::default())
    }

    pub fn with_config(config: ConnectionConfig) -> Client {
        let dir = tempfile::tempdir().unwrap();
        let identity_path = dir.path().join("client-identity.json");
        let store = Arc::new(FileIdentityStore::new(identity_path.clone(), "Test"));
        let connections = Connections::new(store, config, tokio::runtime::Handle::current());
        Client {
            connections,
            identity_path,
            _dir: dir,
        }
    }

    /// A sink that forwards to a channel, and its receiving end.
    pub fn sink() -> (impl Fn(Event) -> bool + Send + Sync + 'static, Events) {
        let (tx, rx) = mpsc::unbounded_channel();
        (move |event| tx.send(event).is_ok(), Events(rx))
    }

    pub fn client_certificate(&self) -> Vec<u8> {
        self.connections
            .identity()
            .get_or_create()
            .unwrap()
            .certificate_der
            .clone()
    }
}

/// The events of one connection.
pub struct Events(pub mpsc::UnboundedReceiver<Event>);

impl Events {
    /// The next event, within 10 s.
    pub async fn next(&mut self) -> Event {
        tokio::time::timeout(Duration::from_secs(10), self.0.recv())
            .await
            .expect("no event within 10 s")
            .expect("the sink was dropped")
    }

    /// No event within `wait` (the connection may have let go of its sink meanwhile: nothing more can come).
    pub async fn nothing_for(&mut self, wait: Duration) -> bool {
        !matches!(tokio::time::timeout(wait, self.0.recv()).await, Ok(Some(_)))
    }
}

/// A local port that accepts and answers anything with bytes that are not TLS; it counts what it accepted.
pub async fn garbage_port() -> (u16, Arc<Mutex<usize>>) {
    use tokio::io::AsyncWriteExt as _;
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let port = listener.local_addr().unwrap().port();
    let accepted = Arc::new(Mutex::new(0));
    let count = accepted.clone();
    tokio::spawn(async move {
        while let Ok((mut tcp, _)) = listener.accept().await {
            *count.lock().unwrap() += 1;
            tokio::spawn(async move {
                let _ = tcp
                    .write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nhello\r\n\r\n")
                    .await;
                tokio::time::sleep(Duration::from_secs(3600)).await;
            });
        }
    });
    (port, accepted)
}

/// A TCP port nobody listens on (bound, then released).
pub async fn free_port() -> u16 {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    listener.local_addr().unwrap().port()
}

/// Waits until `f` holds, for up to 5 s.
pub async fn eventually(mut f: impl FnMut() -> bool) {
    for _ in 0..500 {
        if f() {
            return;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
    panic!("the condition did not hold within 5 s");
}
