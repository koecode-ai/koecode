//! The proxy against an engine double (a [`TunnelDialer`] that counts every `CONNECT` it gets and answers what the
//! test asks), a direct dialer that records every host it is asked for, and a listener on this computer's own
//! loopback that must never get a connection. Each attacker case of the requirements has its test here; none of them
//! waits for time to pass.

use std::collections::HashMap;
use std::io;
use std::net::{IpAddr, SocketAddr};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use base64::Engine as _;
use koe_connections::TunnelError;
use koe_tunnel_proxy::{
    BoxFuture, ByteStream, Dialed, DirectDialer, ProxyOptions, RefusalCause, TunnelDialer,
    TunnelProxy, MAX_CONNECTIONS, MAX_HEAD_BYTES,
};
use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _, DuplexStream};
use tokio::net::TcpStream;
use tokio::sync::watch;

// ---- doubles ----

/// The servers behind every way out, the engine's tunnel and the direct one: each request head that reached a server,
/// and how many of their streams are open. A stream that starts with an origin-form request speaks HTTP/1.1 (see
/// [`serve_origin`]); any other stream echoes what it gets, as the far side of a `CONNECT`.
struct Origins {
    heads: Mutex<Vec<String>>,
    open: watch::Sender<usize>,
}

impl Default for Origins {
    fn default() -> Self {
        Self {
            heads: Mutex::default(),
            open: watch::channel(0).0,
        }
    }
}

impl Origins {
    fn heads(&self) -> Vec<String> {
        self.heads.lock().unwrap().clone()
    }

    fn open(&self) -> usize {
        *self.open.borrow()
    }

    /// Waits until `n` streams are open (a stream the proxy dropped is closed here).
    async fn until_open(&self, n: usize) {
        let _ = self.open.subscribe().wait_for(|open| *open == n).await;
    }

    fn stream(self: &Arc<Self>) -> Box<dyn ByteStream> {
        let (near, mut far) = tokio::io::duplex(64 * 1024);
        self.open.send_modify(|n| *n += 1);
        let origins = self.clone();
        tokio::spawn(async move {
            let _ = serve_origin(&origins, &mut far).await;
            drop(far);
            origins.open.send_modify(|n| *n -= 1);
        });
        Box::new(near)
    }
}

/// One stream of an origin double. HTTP: each request's answer has as its body the request head as it arrived, then
/// its body; `/chunked` answers in chunks, `/close` with a body ended by the close, and `/ws` with `Upgrade` answers
/// `101` and then echoes.
async fn serve_origin(origins: &Origins, far: &mut DuplexStream) -> io::Result<()> {
    let mut buffer = Vec::new();
    if far.read_buf(&mut buffer).await? == 0 {
        return Ok(());
    }
    let http = ["GET /", "POST /", "HEAD /", "PUT /"]
        .iter()
        .any(|m| buffer.starts_with(m.as_bytes()));
    if !http {
        far.write_all(&buffer).await?;
        return echo_rest(far).await;
    }
    loop {
        let end = loop {
            if let Some(i) = buffer.windows(4).position(|w| w == b"\r\n\r\n") {
                break i + 4;
            }
            if far.read_buf(&mut buffer).await? == 0 {
                return Ok(());
            }
        };
        let head = String::from_utf8(buffer.drain(..end).collect()).unwrap();
        origins.heads.lock().unwrap().push(head.clone());
        let lower = head.to_ascii_lowercase();
        let path = head.split(' ').nth(1).unwrap_or("").to_owned();
        let mut body = head.clone().into_bytes();
        if let Some(length) = header(&lower, "content-length") {
            let length: usize = length.parse().unwrap();
            while buffer.len() < length {
                if far.read_buf(&mut buffer).await? == 0 {
                    return Ok(());
                }
            }
            body.extend(buffer.drain(..length));
        } else if header(&lower, "transfer-encoding").is_some() {
            body.extend(read_chunked(far, &mut buffer).await?);
        }
        if path.starts_with("/ws") && header(&lower, "upgrade").is_some() {
            far.write_all(b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
                .await?;
            far.write_all(&buffer).await?;
            return echo_rest(far).await;
        }
        if path.starts_with("/chunked") {
            let (a, b) = body.split_at(body.len() / 2);
            let mut answer = b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n".to_vec();
            for part in [a, b] {
                answer.extend(format!("{:x};x=1\r\n", part.len()).into_bytes());
                answer.extend(part);
                answer.extend(b"\r\n");
            }
            answer.extend(b"0\r\nX-Trailer: t\r\n\r\n");
            far.write_all(&answer).await?;
        } else if path.starts_with("/close") {
            far.write_all(b"HTTP/1.1 200 OK\r\n\r\n").await?;
            far.write_all(&body).await?;
            return Ok(());
        } else {
            far.write_all(
                format!("HTTP/1.1 200 OK\r\nContent-Length: {}\r\n\r\n", body.len()).as_bytes(),
            )
            .await?;
            far.write_all(&body).await?;
        }
    }
}

async fn echo_rest(far: &mut DuplexStream) -> io::Result<()> {
    let (mut read, mut write) = tokio::io::split(far);
    tokio::io::copy(&mut read, &mut write).await.map(|_| ())
}

/// A header's value in a lowercased head.
fn header<'a>(lower: &'a str, name: &str) -> Option<&'a str> {
    lower
        .split("\r\n")
        .find_map(|line| line.strip_prefix(&format!("{name}:")))
        .map(str::trim)
}

/// Reads a chunked body from `stream` (after what `buffer` holds) and gives its data.
async fn read_chunked(
    stream: &mut (impl tokio::io::AsyncRead + Unpin),
    buffer: &mut Vec<u8>,
) -> io::Result<Vec<u8>> {
    let mut data = Vec::new();
    let mut trailers = false;
    loop {
        let end = loop {
            if let Some(i) = buffer.windows(2).position(|w| w == b"\r\n") {
                break i + 2;
            }
            if stream.read_buf(buffer).await? == 0 {
                return Err(io::ErrorKind::UnexpectedEof.into());
            }
        };
        let line = String::from_utf8(buffer.drain(..end).collect()).unwrap();
        if trailers {
            if line == "\r\n" {
                return Ok(data);
            }
            continue;
        }
        let size = usize::from_str_radix(line.trim_end().split(';').next().unwrap(), 16).unwrap();
        if size == 0 {
            trailers = true;
            continue;
        }
        while buffer.len() < size + 2 {
            if stream.read_buf(buffer).await? == 0 {
                return Err(io::ErrorKind::UnexpectedEof.into());
            }
        }
        data.extend(buffer.drain(..size));
        buffer.drain(..2);
    }
}

/// The engine's side of the tunnel: what each port answers, every `CONNECT` it saw as `(engine, port)`, and its KoeWire
/// connection, which a test may end ([`EngineDouble::go`]) and bring back ([`EngineDouble::come_back`]).
struct EngineDouble {
    origins: Arc<Origins>,
    refusals: Mutex<HashMap<u16, TunnelError>>,
    seen: Mutex<Vec<(String, u16)>>,
    /// `true` once the current KoeWire connection ended.
    gone: Mutex<watch::Sender<bool>>,
}

impl Default for EngineDouble {
    fn default() -> Self {
        Self::new(Arc::default())
    }
}

impl EngineDouble {
    fn new(origins: Arc<Origins>) -> Self {
        Self {
            origins,
            refusals: Mutex::default(),
            seen: Mutex::default(),
            gone: Mutex::new(watch::channel(false).0),
        }
    }

    fn refuse(&self, port: u16, error: TunnelError) {
        self.refusals.lock().unwrap().insert(port, error);
    }

    fn admit(&self, port: u16) {
        self.refusals.lock().unwrap().remove(&port);
    }

    fn seen(&self) -> Vec<(String, u16)> {
        self.seen.lock().unwrap().clone()
    }

    /// The KoeWire connection ends: the tunnels opened beside it hear it, and new ones are refused (`NotOpen`).
    fn go(&self) {
        self.gone.lock().unwrap().send_replace(true);
    }

    /// A new KoeWire connection.
    fn come_back(&self) {
        *self.gone.lock().unwrap() = watch::channel(false).0;
    }
}

impl TunnelDialer for EngineDouble {
    fn open_tunnel(&self, engine: &str, port: u16) -> BoxFuture<Result<Dialed, TunnelError>> {
        self.seen.lock().unwrap().push((engine.to_owned(), port));
        let gone = self.gone.lock().unwrap().subscribe();
        let refusal = if *gone.borrow() {
            Some(TunnelError::NotOpen(engine.into()))
        } else {
            self.refusals.lock().unwrap().get(&port).cloned()
        };
        let origins = self.origins.clone();
        Box::pin(async move {
            match refusal {
                Some(error) => Err(error),
                None => {
                    let mut gone = gone;
                    Ok(Dialed {
                        stream: origins.stream(),
                        engine_gone: Box::pin(async move {
                            let _ = gone.wait_for(|g| *g).await;
                        }),
                    })
                }
            }
        })
    }
}

/// The direct way out: records each `(host, port)`. A loopback address or `localhost` is really dialled, so a proxy
/// that sent loopback this way would reach the [`LocalListener`] (and get an error); any other host reaches an origin
/// double, with no network.
#[derive(Default)]
struct DirectRecorder {
    origins: Arc<Origins>,
    seen: Mutex<Vec<(String, u16)>>,
}

impl DirectRecorder {
    fn seen(&self) -> Vec<(String, u16)> {
        self.seen.lock().unwrap().clone()
    }
}

impl DirectDialer for DirectRecorder {
    fn open_direct(&self, host: &str, port: u16) -> BoxFuture<io::Result<Box<dyn ByteStream>>> {
        self.seen.lock().unwrap().push((host.to_owned(), port));
        let local = host.parse::<IpAddr>().is_ok_and(|ip| ip.is_loopback())
            || host.eq_ignore_ascii_case("localhost");
        let host = host.to_owned();
        let origins = self.origins.clone();
        Box::pin(async move {
            if local {
                // Reaches the listener (its accept queue), then fails at once, so a test of a broken proxy fails
                // instead of waiting on a listener that never answers.
                drop(TcpStream::connect((host.as_str(), port)).await?);
                Err(io::Error::other("this computer's loopback"))
            } else {
                Ok(origins.stream())
            }
        })
    }
}

/// A server on this computer's own loopback that no page of a remote engine may ever reach. Non-blocking, so asking
/// whether it got a connection is one `accept` that never waits.
struct LocalListener(std::net::TcpListener);

impl LocalListener {
    fn new() -> Self {
        let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        listener.set_nonblocking(true).unwrap();
        Self(listener)
    }

    fn port(&self) -> u16 {
        self.0.local_addr().unwrap().port()
    }

    fn assert_untouched(&self) {
        match self.0.accept() {
            Err(e) if e.kind() == io::ErrorKind::WouldBlock => {}
            other => panic!("this computer's loopback was reached: {other:?}"),
        }
    }
}

struct World {
    origins: Arc<Origins>,
    engine: Arc<EngineDouble>,
    direct: Arc<DirectRecorder>,
    local: LocalListener,
    proxy: TunnelProxy,
}

impl World {
    async fn new() -> Self {
        Self::with(ProxyOptions::default()).await
    }

    async fn with(options: ProxyOptions) -> Self {
        let origins = Arc::new(Origins::default());
        let engine = Arc::new(EngineDouble::new(origins.clone()));
        let direct = Arc::new(DirectRecorder {
            origins: origins.clone(),
            ..DirectRecorder::default()
        });
        let proxy = TunnelProxy::start("engine-a", engine.clone(), direct.clone(), options)
            .await
            .unwrap();
        Self {
            origins,
            engine,
            direct,
            local: LocalListener::new(),
            proxy,
        }
    }

    fn auth(&self) -> String {
        auth_line(&self.proxy)
    }

    /// Nothing went anywhere: no `CONNECT` to the engine, no direct dial, nothing on this computer's loopback.
    fn assert_nothing_dialled(&self) {
        assert_eq!(Vec::<(String, u16)>::new(), self.engine.seen());
        assert_eq!(Vec::<(String, u16)>::new(), self.direct.seen());
        self.local.assert_untouched();
    }
}

fn auth_line(proxy: &TunnelProxy) -> String {
    let c = proxy.credentials();
    let token = base64::engine::general_purpose::STANDARD.encode(format!(
        "{}:{}",
        c.username(),
        c.password()
    ));
    format!("Proxy-Authorization: Basic {token}\r\n")
}

// ---- a web view's side ----

async fn connect(proxy: &TunnelProxy) -> TcpStream {
    TcpStream::connect(proxy.address()).await.unwrap()
}

/// Reads an answer's head (up to `\r\n\r\n`); `None` when the proxy closed (or reset) the connection first.
async fn read_answer(stream: &mut TcpStream) -> Option<String> {
    let mut head = Vec::new();
    let mut byte = [0u8; 1];
    while !head.ends_with(b"\r\n\r\n") {
        match stream.read(&mut byte).await {
            Ok(1) => head.push(byte[0]),
            _ => return None,
        }
    }
    Some(String::from_utf8(head).unwrap())
}

fn status(answer: &str) -> u16 {
    answer.split(' ').nth(1).unwrap().parse().unwrap()
}

/// Sends `request` on a new connection and gives the connection and the answer's head (`None` for a close).
async fn ask(proxy: &TunnelProxy, request: &str) -> (TcpStream, Option<String>) {
    let mut stream = connect(proxy).await;
    stream.write_all(request.as_bytes()).await.unwrap();
    let answer = read_answer(&mut stream).await;
    (stream, answer)
}

/// Reads one whole answer: its head and its body (by its length, its chunks, or up to the close). `None` when the
/// connection closed before a head.
async fn fetch(stream: &mut TcpStream) -> Option<(String, Vec<u8>)> {
    let head = read_answer(stream).await?;
    let lower = head.to_ascii_lowercase();
    let mut body = Vec::new();
    if let Some(length) = header(&lower, "content-length") {
        body.resize(length.parse().unwrap(), 0);
        stream.read_exact(&mut body).await.ok()?;
    } else if header(&lower, "transfer-encoding").is_some() {
        body = read_chunked(stream, &mut Vec::new()).await.ok()?;
    } else if status(&head) != 101 {
        stream.read_to_end(&mut body).await.ok()?;
    }
    Some((head, body))
}

/// Whether the connection is closed by the proxy: end of stream or a reset, never data.
async fn closed(stream: &mut TcpStream) -> bool {
    let mut byte = [0u8; 1];
    !matches!(stream.read(&mut byte).await, Ok(n) if n > 0)
}

/// Bytes written through an open tunnel come back from the echo.
async fn assert_echoes(stream: &mut TcpStream, text: &str) {
    stream.write_all(text.as_bytes()).await.unwrap();
    let mut back = vec![0u8; text.len()];
    stream.read_exact(&mut back).await.unwrap();
    assert_eq!(text.as_bytes(), back.as_slice());
}

// ---- Where it listens ----

#[tokio::test]
async fn it_listens_only_on_127_0_0_1_on_a_port_of_the_system() {
    let world = World::new().await;
    let address = world.proxy.address();
    assert_eq!("127.0.0.1".parse::<IpAddr>().unwrap(), address.ip());
    assert_ne!(0, address.port());
    // Not on IPv6 loopback, nor on any other address of this computer.
    assert!(TcpStream::connect(SocketAddr::from((
        [0u16, 0, 0, 0, 0, 0, 0, 1],
        address.port()
    )))
    .await
    .is_err());
    // Two proxies, two ports and two pairs of credentials.
    let other = World::new().await;
    assert_ne!(address.port(), other.proxy.address().port());
    assert_ne!(world.proxy.credentials(), other.proxy.credentials());
}

// ---- Only with the page's credentials ----

#[tokio::test]
async fn without_the_credentials_the_answer_is_407_and_nothing_is_dialled() {
    let world = World::new().await;
    let port = world.local.port();
    let c = world.proxy.credentials().clone();
    let basic = |pair: String| base64::engine::general_purpose::STANDARD.encode(pair);
    let wrong = [
        String::new(),
        format!(
            "Proxy-Authorization: Basic {}\r\n",
            basic(format!("{}:wrong", c.username()))
        ),
        format!(
            "Proxy-Authorization: Basic {}\r\n",
            basic(format!("other:{}", c.password()))
        ),
        format!(
            "Proxy-Authorization: Bearer {}\r\n",
            basic(format!("{}:{}", c.username(), c.password()))
        ),
        // The right ones twice is not the right one once.
        format!("{0}{0}", world.auth()),
        // Credentials for a site, not for the proxy.
        format!(
            "Authorization: Basic {}\r\n",
            basic(format!("{}:{}", c.username(), c.password()))
        ),
    ];
    for extra in &wrong {
        for request in [
            format!("CONNECT localhost:{port} HTTP/1.1\r\nHost: localhost:{port}\r\n{extra}\r\n"),
            format!(
                "GET http://localhost:{port}/ HTTP/1.1\r\nHost: localhost:{port}\r\n{extra}\r\n"
            ),
            format!("CONNECT evil.com:443 HTTP/1.1\r\n{extra}\r\n"),
        ] {
            let (_, answer) = ask(&world.proxy, &request).await;
            let answer = answer.expect("an answer");
            assert_eq!(407, status(&answer), "{request:?}");
            assert!(
                answer.contains("Proxy-Authenticate: Basic realm="),
                "{answer:?}"
            );
        }
    }
    world.assert_nothing_dialled();
}

#[tokio::test]
async fn after_a_407_the_same_connection_may_ask_again_with_the_credentials() {
    let world = World::new().await;
    let mut stream = connect(&world.proxy).await;
    stream
        .write_all(b"CONNECT localhost:5173 HTTP/1.1\r\n\r\n")
        .await
        .unwrap();
    assert_eq!(407, status(&read_answer(&mut stream).await.unwrap()));
    assert_eq!(Vec::<(String, u16)>::new(), world.engine.seen());
    let again = format!("CONNECT localhost:5173 HTTP/1.1\r\n{}\r\n", world.auth());
    stream.write_all(again.as_bytes()).await.unwrap();
    assert_eq!(200, status(&read_answer(&mut stream).await.unwrap()));
    assert_echoes(&mut stream, "hello").await;
    assert_eq!(vec![("engine-a".to_owned(), 5173)], world.engine.seen());
}

#[tokio::test]
async fn a_challenged_request_with_a_body_is_closed() {
    let world = World::new().await;
    let (mut stream, answer) = ask(
        &world.proxy,
        "POST http://localhost:5173/api HTTP/1.1\r\nContent-Length: 4\r\n\r\nbody",
    )
    .await;
    let answer = answer.unwrap();
    assert_eq!(407, status(&answer));
    assert!(answer.contains("Connection: close"));
    assert!(closed(&mut stream).await);
    world.assert_nothing_dialled();
}

// ---- Malformed, large and slow requests ----

#[tokio::test]
async fn malformed_requests_get_400_or_a_close_and_nothing_is_dialled() {
    let world = World::new().await;
    let auth = world.auth();
    let port = world.local.port();
    for request in [
        // The origin form: a page rebound by DNS against the proxy's own port.
        format!("GET / HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\n{auth}\r\n"),
        "GET /x?y HTTP/1.1\r\n\r\n".to_owned(),
        // No port, port 0, beyond 65535.
        format!("CONNECT localhost HTTP/1.1\r\n{auth}\r\n"),
        format!("CONNECT localhost:0 HTTP/1.1\r\n{auth}\r\n"),
        format!("CONNECT localhost:65536 HTTP/1.1\r\n{auth}\r\n"),
        format!("GET http://localhost:0/ HTTP/1.1\r\n{auth}\r\n"),
        // IPv6 without brackets.
        format!("CONNECT ::1:{port} HTTP/1.1\r\n{auth}\r\n"),
        format!("GET http://::1:{port}/ HTTP/1.1\r\n{auth}\r\n"),
        // Methods that are not a proxy's.
        format!("TRACE http://localhost:{port}/ HTTP/1.1\r\n{auth}\r\n"),
        format!("BREW http://localhost:{port}/ HTTP/1.1\r\n{auth}\r\n"),
        format!("GET localhost:{port} HTTP/1.1\r\n{auth}\r\n"),
        // https in absolute form, a user in the URL, not HTTP at all.
        format!("GET https://localhost:{port}/ HTTP/1.1\r\n{auth}\r\n"),
        format!("GET http://me@localhost:{port}/ HTTP/1.1\r\n{auth}\r\n"),
        "SSH-2.0-OpenSSH_9.6\r\n\r\n".to_owned(),
    ] {
        let (mut stream, answer) = ask(&world.proxy, &request).await;
        if let Some(answer) = answer {
            assert_eq!(400, status(&answer), "{request:?}");
        }
        assert!(closed(&mut stream).await, "{request:?}");
    }
    world.assert_nothing_dialled();
}

#[tokio::test]
async fn a_head_beyond_4_kib_is_closed_unanswered() {
    let world = World::new().await;
    let mut request = format!(
        "CONNECT localhost:{} HTTP/1.1\r\n{}X: ",
        world.local.port(),
        world.auth()
    )
    .into_bytes();
    request.resize(MAX_HEAD_BYTES + 100, b'a');
    let mut stream = connect(&world.proxy).await;
    // The proxy may close while this is still being written.
    let _ = stream.write_all(&request).await;
    let mut back = Vec::new();
    let _ = stream.read_to_end(&mut back).await;
    assert!(back.is_empty(), "{:?}", String::from_utf8_lossy(&back));
    world.assert_nothing_dialled();
}

#[tokio::test]
async fn a_slow_head_is_closed_at_its_deadline_while_others_are_served() {
    // The deadline is injected (the real one is HEAD_TIMEOUT, 10 s); nothing here waits for it but the close.
    let world = World::with(ProxyOptions {
        head_timeout: Duration::from_millis(300),
    })
    .await;
    let mut slow = connect(&world.proxy).await;
    slow.write_all(b"CONNECT localhost:5173 HTTP/1.1\r\nHost: loc")
        .await
        .unwrap();
    // Another connection is served meanwhile.
    let (mut quick, answer) = ask(
        &world.proxy,
        &format!("CONNECT localhost:4000 HTTP/1.1\r\n{}\r\n", world.auth()),
    )
    .await;
    assert_eq!(200, status(&answer.unwrap()));
    assert_echoes(&mut quick, "still here").await;
    // The slow one is closed, unanswered and undialled.
    let mut back = Vec::new();
    let _ = slow.read_to_end(&mut back).await;
    assert!(back.is_empty());
    assert_eq!(vec![("engine-a".to_owned(), 4000)], world.engine.seen());
    assert_echoes(&mut quick, "and after").await;
}

// ---- The decision ----

const LOOPBACK_FORMS: &[&str] = &[
    "localhost",
    "127.0.0.1",
    "127.0.0.2",
    "[::1]",
    "0.0.0.0",
    "LOCALHOST",
    "localhost.",
    "app.localhost",
];

#[tokio::test]
async fn every_loopback_form_goes_into_the_engines_tunnel() {
    let world = World::new().await;
    let port = world.local.port();
    for host in LOOPBACK_FORMS {
        let (mut stream, answer) = ask(
            &world.proxy,
            &format!(
                "CONNECT {host}:{port} HTTP/1.1\r\nHost: {host}:{port}\r\n{}\r\n",
                world.auth()
            ),
        )
        .await;
        assert_eq!(200, status(&answer.unwrap()), "{host}");
        assert_echoes(&mut stream, host).await;
    }
    assert_eq!(
        vec![("engine-a".to_owned(), port); LOOPBACK_FORMS.len()],
        world.engine.seen()
    );
    assert_eq!(Vec::<(String, u16)>::new(), world.direct.seen());
    world.local.assert_untouched();
}

#[tokio::test]
async fn the_absolute_form_goes_into_the_tunnel_in_origin_form_without_the_proxy_headers() {
    let world = World::new().await;
    let port = world.local.port();
    for (scheme, host) in [
        ("http", "localhost"),
        ("ws", "[::1]"),
        ("http", "app.localhost"),
    ] {
        let mut stream = connect(&world.proxy).await;
        let request = format!(
            "GET {scheme}://{host}:{port}/app?x=1 HTTP/1.1\r\nHost: {host}:{port}\r\n{}Proxy-Connection: keep-alive\r\n\
             Cookie: a=1\r\n\r\n",
            world.auth()
        );
        stream.write_all(request.as_bytes()).await.unwrap();
        // The origin double answers with what reached it.
        let (answer, body) = fetch(&mut stream).await.unwrap();
        assert_eq!(200, status(&answer));
        let reached = String::from_utf8(body).unwrap();
        assert_eq!(
            format!("GET /app?x=1 HTTP/1.1\r\nHost: {host}:{port}\r\nCookie: a=1\r\n\r\n"),
            reached
        );
        assert!(!reached.contains(world.proxy.credentials().password()));
    }
    assert_eq!(3, world.engine.seen().len());
    assert_eq!(Vec::<(String, u16)>::new(), world.direct.seen());
    world.local.assert_untouched();
}

#[tokio::test]
async fn names_that_only_look_like_loopback_never_enter_the_tunnel() {
    let world = World::new().await;
    for host in [
        "localhost.evil.com",
        "127.0.0.1.nip.io",
        "evil.com",
        "192.168.1.10",
    ] {
        let (mut stream, answer) = ask(
            &world.proxy,
            &format!("CONNECT {host}:5173 HTTP/1.1\r\n{}\r\n", world.auth()),
        )
        .await;
        // Dialled directly from this computer, as a browser would.
        assert_eq!(200, status(&answer.unwrap()), "{host}");
        assert_echoes(&mut stream, host).await;
        let mut stream = connect(&world.proxy).await;
        stream
            .write_all(
                format!("GET http://{host}:5173/ HTTP/1.1\r\n{}\r\n", world.auth()).as_bytes(),
            )
            .await
            .unwrap();
        let (_, body) = fetch(&mut stream).await.unwrap();
        assert_eq!(b"GET / HTTP/1.1\r\n\r\n".to_vec(), body);
    }
    // The engine saw no CONNECT at all.
    assert_eq!(Vec::<(String, u16)>::new(), world.engine.seen());
    let hosts: Vec<String> = world.direct.seen().into_iter().map(|(h, _)| h).collect();
    assert_eq!(
        vec![
            "localhost.evil.com",
            "localhost.evil.com",
            "127.0.0.1.nip.io",
            "127.0.0.1.nip.io",
            "evil.com",
            "evil.com",
            "192.168.1.10",
            "192.168.1.10",
        ],
        hosts
    );
    world.local.assert_untouched();
}

#[tokio::test]
async fn a_page_of_engine_a_only_ever_reaches_engine_a() {
    let engine = Arc::new(EngineDouble::default());
    let direct = Arc::new(DirectRecorder::default());
    let a = TunnelProxy::start(
        "engine-a",
        engine.clone(),
        direct.clone(),
        ProxyOptions::default(),
    )
    .await
    .unwrap();
    let b = TunnelProxy::start(
        "engine-b",
        engine.clone(),
        direct.clone(),
        ProxyOptions::default(),
    )
    .await
    .unwrap();
    for host in LOOPBACK_FORMS {
        let request = format!("CONNECT {host}:5173 HTTP/1.1\r\n{}\r\n", auth_line(&a));
        assert_eq!(200, status(&ask(&a, &request).await.1.unwrap()));
    }
    let request = format!(
        "GET http://localhost:5173/ HTTP/1.1\r\n{}\r\n",
        auth_line(&a)
    );
    let (_, answer) = ask(&a, &request).await;
    assert_eq!(200, status(&answer.unwrap()));
    // A's credentials do not open B's proxy.
    let request = format!("CONNECT localhost:5173 HTTP/1.1\r\n{}\r\n", auth_line(&a));
    assert_eq!(407, status(&ask(&b, &request).await.1.unwrap()));
    assert_eq!(
        vec![("engine-a".to_owned(), 5173); LOOPBACK_FORMS.len() + 1],
        engine.seen()
    );
    assert_eq!(Vec::<(String, u16)>::new(), direct.seen());
}

// ---- the engine's refusals of other ports and of its own ----

#[tokio::test]
async fn the_engines_refusal_reaches_the_web_view_and_nothing_else_is_tried() {
    let world = World::new().await;
    let port = world.local.port();
    world
        .engine
        .refuse(port, TunnelError::Refused { status: 403 });
    world
        .engine
        .refuse(8765, TunnelError::Refused { status: 403 });
    world.engine.refuse(22, TunnelError::NotAllowed);
    world
        .engine
        .refuse(11434, TunnelError::Refused { status: 502 });
    world
        .engine
        .refuse(4000, TunnelError::Refused { status: 429 });
    world
        .engine
        .refuse(4001, TunnelError::NotOpen("engine-a".into()));
    for (target, expected) in [
        (port, 403),
        (8765, 403),
        (22, 403),
        (11434, 502),
        (4000, 429),
        (4001, 502),
    ] {
        let (mut stream, answer) = ask(
            &world.proxy,
            &format!(
                "CONNECT localhost:{target} HTTP/1.1\r\n{}\r\n",
                world.auth()
            ),
        )
        .await;
        assert_eq!(expected, status(&answer.unwrap()), "{target}");
        assert!(closed(&mut stream).await);
    }
    // No way around the refusal: this computer's own loopback is never tried.
    assert_eq!(Vec::<(String, u16)>::new(), world.direct.seen());
    world.local.assert_untouched();
    // Another port still opens.
    let (mut stream, answer) = ask(
        &world.proxy,
        &format!("CONNECT localhost:5173 HTTP/1.1\r\n{}\r\n", world.auth()),
    )
    .await;
    assert_eq!(200, status(&answer.unwrap()));
    assert_echoes(&mut stream, "ok").await;
}

// ---- 64 at once ----

#[tokio::test]
async fn the_65th_connection_at_once_gets_503_and_the_64_go_on() {
    let world = World::new().await;
    let request = format!("CONNECT localhost:5173 HTTP/1.1\r\n{}\r\n", world.auth());
    let mut open = Vec::new();
    for _ in 0..MAX_CONNECTIONS {
        let (stream, answer) = ask(&world.proxy, &request).await;
        assert_eq!(200, status(&answer.unwrap()));
        open.push(stream);
    }
    let (mut refused, answer) = ask(&world.proxy, &request).await;
    assert_eq!(503, status(&answer.unwrap()));
    assert!(closed(&mut refused).await);
    // The proxy's own limit is a cause for the main frame too (its port unknown: the head was never read).
    assert_eq!(
        Some(RefusalCause::TooManyConnections),
        world.proxy.refusal(5173)
    );
    for (i, stream) in open.iter_mut().enumerate() {
        assert_echoes(stream, &format!("tunnel {i}")).await;
    }
    assert_eq!(MAX_CONNECTIONS, world.engine.seen().len());
}

// ---- The credentials stay inside ----

#[tokio::test]
async fn the_credentials_are_not_shown() {
    let world = World::new().await;
    let c = world.proxy.credentials();
    for shown in [format!("{:?}", world.proxy), format!("{c:?}")] {
        assert!(!shown.contains(c.username()), "{shown}");
        assert!(!shown.contains(c.password()), "{shown}");
    }
}

// ---- the absolute form: kept-alive exchanges, bodies and WebSockets ----

/// Sends `request` on `stream` and reads its whole answer.
async fn exchange(stream: &mut TcpStream, request: &str) -> (u16, String) {
    stream.write_all(request.as_bytes()).await.unwrap();
    let (head, body) = fetch(stream).await.expect("an answer");
    (status(&head), String::from_utf8(body).unwrap())
}

#[tokio::test]
async fn kept_alive_requests_pass_one_by_one_with_their_bodies_on_one_stream_until_the_target_changes(
) {
    let world = World::new().await;
    let auth = world.auth();
    let mut stream = connect(&world.proxy).await;
    // A GET, a POST with a length and a PUT in chunks (answered in chunks), all on one tunnel.
    let (code, reached) = exchange(
        &mut stream,
        &format!("GET http://localhost:5173/a HTTP/1.1\r\nHost: localhost:5173\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(
        (200, "GET /a HTTP/1.1\r\nHost: localhost:5173\r\n\r\n"),
        (code, reached.as_str())
    );
    let (code, reached) = exchange(
        &mut stream,
        &format!(
            "POST http://localhost:5173/b HTTP/1.1\r\nHost: localhost:5173\r\n{auth}Proxy-Connection: keep-alive\r\n\
             Content-Length: 5\r\n\r\nhello"
        ),
    )
    .await;
    assert_eq!(
        (
            200,
            "POST /b HTTP/1.1\r\nHost: localhost:5173\r\nContent-Length: 5\r\n\r\nhello"
        ),
        (code, reached.as_str())
    );
    let (code, reached) = exchange(
        &mut stream,
        &format!(
            "PUT http://localhost:5173/chunked HTTP/1.1\r\nHost: localhost:5173\r\n{auth}\
             Transfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n6\r\n world\r\n0\r\n\r\n"
        ),
    )
    .await;
    assert_eq!(
        (
            200,
            "PUT /chunked HTTP/1.1\r\nHost: localhost:5173\r\nTransfer-Encoding: chunked\r\n\r\nhello world"
        ),
        (code, reached.as_str())
    );
    // Without the credentials a request of the same connection is challenged, and the connection goes on.
    stream
        .write_all(b"GET http://localhost:5173/c HTTP/1.1\r\n\r\n")
        .await
        .unwrap();
    assert_eq!(407, status(&read_answer(&mut stream).await.unwrap()));
    // Another loopback form of the same port is the same target.
    let (code, _) = exchange(
        &mut stream,
        &format!("GET http://127.0.0.1:5173/d HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(200, code);
    assert_eq!(vec![("engine-a".to_owned(), 5173)], world.engine.seen());
    assert_eq!(1, world.origins.open());
    // Another port: the old tunnel closes and a new one opens.
    let (code, reached) = exchange(
        &mut stream,
        &format!("GET http://localhost:4000/e HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!((200, "GET /e HTTP/1.1\r\n\r\n"), (code, reached.as_str()));
    assert_eq!(
        vec![("engine-a".to_owned(), 5173), ("engine-a".to_owned(), 4000)],
        world.engine.seen()
    );
    world.origins.until_open(1).await;
    // A host that is not loopback: dialled directly, the tunnel closed. An answer ended by the close ends the
    // connection.
    let (code, reached) = exchange(
        &mut stream,
        &format!("GET http://example.com/close HTTP/1.1\r\nHost: example.com\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(
        (200, "GET /close HTTP/1.1\r\nHost: example.com\r\n\r\n"),
        (code, reached.as_str())
    );
    assert!(closed(&mut stream).await);
    assert_eq!(vec![("example.com".to_owned(), 80)], world.direct.seen());
    world.origins.until_open(0).await;
    world.local.assert_untouched();
}

#[tokio::test]
async fn a_websocket_in_absolute_form_passes_both_ways_after_its_101() {
    let world = World::new().await;
    let mut stream = connect(&world.proxy).await;
    let request = format!(
        "GET ws://localhost:5173/ws?token=1 HTTP/1.1\r\nHost: localhost:5173\r\n{}Proxy-Connection: keep-alive\r\n\
         Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\
         Sec-WebSocket-Version: 13\r\n\r\n",
        world.auth()
    );
    stream.write_all(request.as_bytes()).await.unwrap();
    let answer = read_answer(&mut stream).await.unwrap();
    assert_eq!(101, status(&answer));
    // From here the bytes pass as they are, both ways, even ones that look like a request.
    assert_echoes(&mut stream, "a frame").await;
    assert_echoes(&mut stream, "GET http://evil.com/ HTTP/1.1\r\n\r\n").await;
    assert_eq!(vec![("engine-a".to_owned(), 5173)], world.engine.seen());
    assert_eq!(Vec::<(String, u16)>::new(), world.direct.seen());
    assert_eq!(
        vec![
            "GET /ws?token=1 HTTP/1.1\r\nHost: localhost:5173\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\
             Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n"
                .to_owned()
        ],
        world.origins.heads()
    );
    // The page closing the socket closes the tunnel.
    drop(stream);
    world.origins.until_open(0).await;
}

// ---- The servers never get the proxy's credentials ----

#[tokio::test]
async fn no_server_gets_the_proxys_credentials() {
    let world = World::new().await;
    let auth = world.auth();
    let c = world.proxy.credentials().clone();
    for host in [
        "localhost:5173",
        "[::1]:4000",
        "example.com",
        "10.0.0.2:8080",
    ] {
        let mut stream = connect(&world.proxy).await;
        // First without them (challenged), then with them, then again on the kept-alive connection.
        stream
            .write_all(format!("GET http://{host}/ HTTP/1.1\r\nHost: {host}\r\n\r\n").as_bytes())
            .await
            .unwrap();
        assert_eq!(407, status(&read_answer(&mut stream).await.unwrap()));
        for path in ["/one", "/two"] {
            let (code, _) = exchange(
                &mut stream,
                &format!(
                    "GET http://{host}{path} HTTP/1.1\r\nHost: {host}\r\n{auth}proxy-connection: keep-alive\r\n\
                     Proxy-Authorization: Basic again\r\n\r\n"
                ),
            )
            .await;
            // Two `Proxy-Authorization` headers are not the credentials.
            assert_eq!(407, code);
            let (code, _) = exchange(
                &mut stream,
                &format!("GET http://{host}{path} HTTP/1.1\r\nHost: {host}\r\n{auth}Proxy-Connection: close\r\n\r\n"),
            )
            .await;
            assert_eq!(200, code);
        }
    }
    let heads = world.origins.heads();
    assert_eq!(8, heads.len());
    for head in heads {
        let lower = head.to_ascii_lowercase();
        assert!(!lower.contains("proxy-"), "{head:?}");
        assert!(
            !head.contains(c.username()) && !head.contains(c.password()),
            "{head:?}"
        );
    }
}

// ---- The engine's refusals ----

#[tokio::test]
async fn an_engine_refusal_fails_only_its_connection_and_records_its_cause() {
    let world = World::new().await;
    let auth = world.auth();
    let (mut open, answer) = ask(
        &world.proxy,
        &format!("CONNECT localhost:5173 HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(200, status(&answer.unwrap()));
    let cases = [
        (
            4000,
            TunnelError::Refused { status: 429 },
            429,
            RefusalCause::TooManyConnections,
        ),
        (
            4001,
            TunnelError::Refused { status: 503 },
            503,
            RefusalCause::TooManyConnections,
        ),
        (
            4002,
            TunnelError::Refused { status: 403 },
            403,
            RefusalCause::PortNotServed,
        ),
        (
            4003,
            TunnelError::Refused { status: 502 },
            502,
            RefusalCause::PortNotServed,
        ),
        (
            4004,
            TunnelError::NotAllowed,
            403,
            RefusalCause::EngineOffline,
        ),
        (
            4008,
            TunnelError::Refused { status: 400 },
            400,
            RefusalCause::EngineOffline,
        ),
        (
            4005,
            TunnelError::Unreachable("tls".into()),
            502,
            RefusalCause::EngineOffline,
        ),
        (
            4006,
            TunnelError::NoRoute("engine-a".into()),
            502,
            RefusalCause::EngineOffline,
        ),
    ];
    for (port, error, _, _) in &cases {
        world.engine.refuse(*port, error.clone());
    }
    for (port, _, code, cause) in cases {
        for request in [
            format!("CONNECT localhost:{port} HTTP/1.1\r\n{auth}\r\n"),
            format!("GET http://localhost:{port}/ HTTP/1.1\r\n{auth}\r\n"),
        ] {
            let (mut stream, answer) = ask(&world.proxy, &request).await;
            assert_eq!(code, status(&answer.unwrap()), "{request:?}");
            assert!(closed(&mut stream).await);
        }
        assert_eq!(Some(cause), world.proxy.refusal(port), "{port}");
    }
    // The other connections go on: the open tunnel, and new ones.
    assert_echoes(&mut open, "still here").await;
    assert_eq!(None, world.proxy.refusal(5173));
    assert_eq!(None, world.proxy.refusal(9999));
    // Once the port opens, its refusal is forgotten.
    world.engine.admit(4000);
    let (mut stream, answer) = ask(
        &world.proxy,
        &format!("CONNECT localhost:4000 HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(200, status(&answer.unwrap()));
    assert_echoes(&mut stream, "ok").await;
    assert_eq!(None, world.proxy.refusal(4000));
    assert_eq!(Vec::<(String, u16)>::new(), world.direct.seen());
    world.local.assert_untouched();
}

// ---- The engine's KoeWire connection ends ----

#[tokio::test]
async fn when_the_engines_connection_ends_its_tunnels_close_and_new_ones_are_refused_until_it_returns(
) {
    let world = World::new().await;
    let auth = world.auth();
    let (mut tunnel, answer) = ask(
        &world.proxy,
        &format!("CONNECT localhost:5173 HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(200, status(&answer.unwrap()));
    let mut kept = connect(&world.proxy).await;
    let (code, _) = exchange(
        &mut kept,
        &format!("GET http://localhost:4000/ HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(200, code);
    let mut socket = connect(&world.proxy).await;
    socket
        .write_all(
            format!(
                "GET ws://localhost:5173/ws HTTP/1.1\r\n{auth}Connection: Upgrade\r\nUpgrade: websocket\r\n\r\n"
            )
            .as_bytes(),
        )
        .await
        .unwrap();
    assert_eq!(101, status(&read_answer(&mut socket).await.unwrap()));
    let (mut site, answer) = ask(
        &world.proxy,
        &format!("CONNECT example.com:443 HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(200, status(&answer.unwrap()));
    // The KoeWire connection closes (or the engine revokes this device, or the user forgets it).
    world.engine.go();
    assert!(closed(&mut tunnel).await);
    assert!(closed(&mut kept).await);
    assert!(closed(&mut socket).await);
    world.origins.until_open(1).await;
    assert_echoes(&mut site, "a site is not the engine").await;
    // New ones are refused while it is gone, and never sent to this computer's loopback.
    let port = world.local.port();
    for request in [
        format!("CONNECT localhost:{port} HTTP/1.1\r\n{auth}\r\n"),
        format!("GET http://localhost:{port}/ HTTP/1.1\r\n{auth}\r\n"),
    ] {
        let (mut stream, answer) = ask(&world.proxy, &request).await;
        assert_eq!(502, status(&answer.unwrap()));
        assert!(closed(&mut stream).await);
    }
    assert_eq!(Some(RefusalCause::EngineOffline), world.proxy.refusal(port));
    world.local.assert_untouched();
    assert_eq!(vec![("example.com".to_owned(), 443)], world.direct.seen());
    // It comes back: tunnels open again.
    world.engine.come_back();
    let (mut tunnel, answer) = ask(
        &world.proxy,
        &format!("CONNECT localhost:{port} HTTP/1.1\r\n{auth}\r\n"),
    )
    .await;
    assert_eq!(200, status(&answer.unwrap()));
    assert_echoes(&mut tunnel, "back").await;
    assert_eq!(None, world.proxy.refusal(port));
}
