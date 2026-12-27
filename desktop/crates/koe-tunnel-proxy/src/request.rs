//! What the proxy reads from a web view: one request head, at most [`MAX_HEAD_BYTES`], and the two proxy forms it
//! takes. The web views send `https://` as `CONNECT host:port` and `http://` and `ws://` in absolute form
//! (`GET http://localhost:5173/x HTTP/1.1`). Everything else is malformed here: the origin form (`GET / HTTP/1.1`,
//! what a page rebound by DNS against the proxy's own port sends), another method, a target with no valid port, an
//! IPv6 address without brackets, a user in the URL.

use std::net::Ipv6Addr;

use tokio::io::{AsyncRead, AsyncReadExt as _};

/// The largest request head (request line and headers) the proxy reads. A longer one is closed unread.
pub const MAX_HEAD_BYTES: usize = 4096;

/// The methods the absolute form may carry. `CONNECT` takes the authority form only, and `TRACE` is left out.
const ABSOLUTE_METHODS: &[&str] = &["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"];

/// The most headers a head may have (4 KiB hold no more in practice).
const MAX_HEADERS: usize = 128;

/// Why no head came.
#[derive(Debug, PartialEq, Eq)]
pub(crate) enum HeadError {
    /// The peer closed before sending anything.
    Closed,
    /// The peer closed in the middle of a head, or reading failed.
    Broken,
    /// [`MAX_HEAD_BYTES`] and still no end of the head.
    TooLarge,
}

/// Reads one request head from `stream`, at most [`MAX_HEAD_BYTES`]. See [`read_head_within`].
#[cfg(test)]
pub(crate) async fn read_head(
    stream: &mut (impl AsyncRead + Unpin),
    buffer: &mut Vec<u8>,
) -> Result<Vec<u8>, HeadError> {
    read_head_within(stream, buffer, MAX_HEAD_BYTES).await
}

/// Reads one head (a request's or a response's) from `stream`. `buffer` holds what was read past the previous
/// message on this connection and, on return, what was read past this head (the start of a body, the next message,
/// the bytes of a tunnel). Never reads past `limit` unconsumed bytes looking for the end.
pub(crate) async fn read_head_within(
    stream: &mut (impl AsyncRead + Unpin),
    buffer: &mut Vec<u8>,
    limit: usize,
) -> Result<Vec<u8>, HeadError> {
    let mut searched = 0;
    loop {
        if let Some(end) = find_end(buffer, searched) {
            let rest = buffer.split_off(end);
            return Ok(std::mem::replace(buffer, rest));
        }
        if buffer.len() >= limit {
            return Err(HeadError::TooLarge);
        }
        searched = buffer.len().saturating_sub(3);
        let start = buffer.len();
        buffer.resize(limit, 0);
        let read = stream.read(&mut buffer[start..]).await;
        match read {
            Ok(0) => {
                buffer.truncate(start);
                return Err(if start == 0 {
                    HeadError::Closed
                } else {
                    HeadError::Broken
                });
            }
            Ok(n) => buffer.truncate(start + n),
            Err(_) => {
                buffer.truncate(start);
                return Err(HeadError::Broken);
            }
        }
    }
}

/// The index just past the first `\r\n\r\n` at or after `from`.
fn find_end(buffer: &[u8], from: usize) -> Option<usize> {
    buffer
        .get(from..)?
        .windows(4)
        .position(|w| w == b"\r\n\r\n")
        .map(|i| from + i + 4)
}

/// How a request names its target.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) enum Form {
    /// `CONNECT host:port`: the stream after the head is the client's own (TLS, or anything).
    Connect,
    /// `GET http://host:port/path`: to be passed on in origin form, with this path (and query).
    Absolute { path: String },
}

/// How the body after a head is framed.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum Body {
    /// No body (no `Content-Length` above 0, no `Transfer-Encoding`).
    None,
    /// `Content-Length` bytes.
    Length(u64),
    /// `Transfer-Encoding: chunked`.
    Chunked,
}

/// A request head the proxy can act on.
#[derive(Clone, Debug)]
pub(crate) struct Request {
    pub method: String,
    pub form: Form,
    /// The host as written, IPv6 in brackets (`localhost`, `127.0.0.2`, `[::1]`, `evil.com`).
    pub host: String,
    pub port: u16,
    /// The head as it came, request line included.
    head: Vec<u8>,
    /// `Proxy-Authorization` values, in order.
    pub authorizations: Vec<Vec<u8>>,
    /// The body that follows the head. A request whose body cannot be framed (a `Transfer-Encoding` that does not
    /// end in `chunked`, one with a `Content-Length` too, two different lengths) is refused, so the proxy and the
    /// server always agree on where the next request starts.
    pub body: Body,
    /// Whether it asks to change protocols (`Upgrade`, as a WebSocket does): after a `101` the connection is passed
    /// through both ways as it is.
    pub upgrade: bool,
}

impl Request {
    /// The host without the brackets of an IPv6 address, as it is dialled.
    pub fn bare_host(&self) -> &str {
        self.host
            .strip_prefix('[')
            .and_then(|h| h.strip_suffix(']'))
            .unwrap_or(&self.host)
    }

    /// The head in origin form for the server: `<method> <path> HTTP/1.x`, then every header line as it came except
    /// `Proxy-Authorization` and `Proxy-Connection`. `None` for a `CONNECT`.
    pub fn origin_head(&self) -> Option<Vec<u8>> {
        let Form::Absolute { path } = &self.form else {
            return None;
        };
        let text = std::str::from_utf8(&self.head).ok()?;
        let mut lines = text.split("\r\n");
        let request_line = lines.next()?;
        let version = request_line.rsplit(' ').next()?;
        let mut out = format!("{} {} {}\r\n", self.method, path, version).into_bytes();
        for line in lines.filter(|l| !l.is_empty()) {
            let name = line.split(':').next().unwrap_or("").trim();
            if name.eq_ignore_ascii_case("proxy-authorization")
                || name.eq_ignore_ascii_case("proxy-connection")
            {
                continue;
            }
            out.extend_from_slice(line.as_bytes());
            out.extend_from_slice(b"\r\n");
        }
        out.extend_from_slice(b"\r\n");
        Some(out)
    }
}

/// Reads `head` (ending in `\r\n\r\n`) as a proxy request, or `None` when the proxy must answer `400`.
pub(crate) fn parse(head: &[u8]) -> Option<Request> {
    // Lines end in CRLF only: a bare LF would let a server read the head differently from the proxy.
    if head
        .iter()
        .enumerate()
        .any(|(i, b)| *b == b'\n' && (i == 0 || head[i - 1] != b'\r'))
    {
        return None;
    }
    let mut headers = [httparse::EMPTY_HEADER; MAX_HEADERS];
    let mut request = httparse::Request::new(&mut headers);
    match request.parse(head) {
        Ok(httparse::Status::Complete(n)) if n == head.len() => {}
        _ => return None,
    }
    let method = request.method?.to_owned();
    let target = request.path?;
    let (form, host, port) = if method == "CONNECT" {
        let (host, port) = authority(target, None)?;
        (Form::Connect, host, port)
    } else if ABSOLUTE_METHODS.contains(&method.as_str()) {
        absolute(target)?
    } else {
        return None;
    };
    let mut authorizations = Vec::new();
    let mut upgrade = false;
    for header in request.headers.iter() {
        if header.name.eq_ignore_ascii_case("proxy-authorization") {
            authorizations.push(header.value.to_vec());
        } else if header.name.eq_ignore_ascii_case("upgrade") {
            upgrade = true;
        }
    }
    let body = framing(request.headers)?;
    Some(Request {
        method,
        form,
        host,
        port,
        head: head.to_vec(),
        authorizations,
        body,
        upgrade,
    })
}

/// The body framing a message's headers give (RFC 9112 §6), or `None` when it is ambiguous: a `Transfer-Encoding`
/// that does not end in `chunked`, one beside a `Content-Length`, two `Transfer-Encoding` headers, two different
/// lengths or one that is not a number. For a request, no framing headers means no body.
pub(crate) fn framing(headers: &[httparse::Header<'_>]) -> Option<Body> {
    let mut length: Option<u64> = None;
    let mut encodings = 0;
    let mut chunked = false;
    for header in headers {
        if header.name.eq_ignore_ascii_case("transfer-encoding") {
            encodings += 1;
            let value = std::str::from_utf8(header.value).ok()?;
            let last = value.rsplit(',').next().unwrap_or("").trim();
            chunked = last.eq_ignore_ascii_case("chunked");
        } else if header.name.eq_ignore_ascii_case("content-length") {
            let value = std::str::from_utf8(header.value).ok()?.trim();
            if value.is_empty() || !value.bytes().all(|b| b.is_ascii_digit()) {
                return None;
            }
            let value = value.parse::<u64>().ok()?;
            if length.is_some_and(|l| l != value) {
                return None;
            }
            length = Some(value);
        }
    }
    match (encodings, length) {
        (0, None | Some(0)) => Some(Body::None),
        (0, Some(n)) => Some(Body::Length(n)),
        (1, None) if chunked => Some(Body::Chunked),
        _ => None,
    }
}

/// `http://host[:port]/path` or `ws://…` (scheme in any case): the form, the host and the port (80 when absent).
fn absolute(target: &str) -> Option<(Form, String, u16)> {
    let (scheme, rest) = target.split_once("://")?;
    if !scheme.eq_ignore_ascii_case("http") && !scheme.eq_ignore_ascii_case("ws") {
        return None;
    }
    let end = rest.find(['/', '?', '#']).unwrap_or(rest.len());
    let (authority_part, rest) = rest.split_at(end);
    let rest = rest.split('#').next().unwrap_or("");
    let path = match rest.chars().next() {
        None => "/".to_owned(),
        Some('?') => format!("/{rest}"),
        Some(_) => rest.to_owned(),
    };
    let (host, port) = authority(authority_part, Some(80))?;
    Some((Form::Absolute { path }, host, port))
}

/// `host:port`, `[v6]:port` (or without the port, given `default`): the host as written and the port, 1 to 65535.
/// A user (`@`), an IPv6 address without brackets, an empty host or an odd character are refused.
fn authority(text: &str, default: Option<u16>) -> Option<(String, u16)> {
    if text.contains('@') {
        return None;
    }
    let (host, port) = if let Some(inner) = text.strip_prefix('[') {
        let (address, after) = inner.split_once(']')?;
        address.parse::<Ipv6Addr>().ok()?;
        let host = format!("[{address}]");
        match after {
            "" => (host, None),
            _ => (host, Some(after.strip_prefix(':')?)),
        }
    } else {
        match text.split_once(':') {
            // A second colon: an IPv6 address without brackets.
            Some((_, port)) if port.contains(':') => return None,
            Some((host, port)) => (host.to_owned(), Some(port)),
            None => (text.to_owned(), None),
        }
    };
    if host.is_empty()
        || !host.starts_with('[')
            && !host
                .chars()
                .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '_'))
    {
        return None;
    }
    let port = match port {
        None => default?,
        Some(port) => {
            if port.is_empty() || port.len() > 5 || !port.chars().all(|c| c.is_ascii_digit()) {
                return None;
            }
            u16::try_from(port.parse::<u32>().ok()?).ok()?
        }
    };
    (port != 0).then_some((host, port))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn target(head: &str) -> Option<(Form, String, u16)> {
        parse(head.as_bytes()).map(|r| (r.form, r.host, r.port))
    }

    fn connect(host: &str, port: u16) -> Option<(Form, String, u16)> {
        Some((Form::Connect, host.to_owned(), port))
    }

    fn absolute_to(path: &str, host: &str, port: u16) -> Option<(Form, String, u16)> {
        Some((
            Form::Absolute {
                path: path.to_owned(),
            },
            host.to_owned(),
            port,
        ))
    }

    #[test]
    fn connect_takes_the_authority_form_with_a_port() {
        assert_eq!(
            connect("localhost", 5173),
            target("CONNECT localhost:5173 HTTP/1.1\r\nHost: localhost:5173\r\n\r\n")
        );
        assert_eq!(
            connect("[::1]", 443),
            target("CONNECT [::1]:443 HTTP/1.1\r\n\r\n")
        );
        assert_eq!(
            connect("evil.com", 65535),
            target("CONNECT evil.com:65535 HTTP/1.1\r\n\r\n")
        );
        for bad in [
            "CONNECT localhost HTTP/1.1\r\n\r\n",
            "CONNECT localhost: HTTP/1.1\r\n\r\n",
            "CONNECT localhost:0 HTTP/1.1\r\n\r\n",
            "CONNECT localhost:65536 HTTP/1.1\r\n\r\n",
            "CONNECT localhost:99999 HTTP/1.1\r\n\r\n",
            "CONNECT localhost:+80 HTTP/1.1\r\n\r\n",
            "CONNECT ::1:5173 HTTP/1.1\r\n\r\n",
            "CONNECT [::1] HTTP/1.1\r\n\r\n",
            "CONNECT [::1]5173 HTTP/1.1\r\n\r\n",
            "CONNECT [nope]:5173 HTTP/1.1\r\n\r\n",
            "CONNECT user@localhost:5173 HTTP/1.1\r\n\r\n",
            "CONNECT http://localhost:5173/ HTTP/1.1\r\n\r\n",
            "CONNECT :5173 HTTP/1.1\r\n\r\n",
            "CONNECT local%68ost:5173 HTTP/1.1\r\n\r\n",
        ] {
            assert_eq!(None, target(bad), "{bad:?}");
        }
    }

    #[test]
    fn the_absolute_form_takes_http_and_ws() {
        assert_eq!(
            absolute_to("/app?x=1", "localhost", 5173),
            target("GET http://localhost:5173/app?x=1 HTTP/1.1\r\nHost: localhost:5173\r\n\r\n")
        );
        assert_eq!(
            absolute_to("/ws", "localhost", 18403),
            target("GET ws://localhost:18403/ws HTTP/1.1\r\nUpgrade: websocket\r\n\r\n")
        );
        assert_eq!(
            absolute_to("/", "[::1]", 80),
            target("GET HTTP://[::1] HTTP/1.1\r\n\r\n")
        );
        assert_eq!(
            absolute_to("/?q", "example.com", 80),
            target("POST http://example.com?q HTTP/1.1\r\nContent-Length: 0\r\n\r\n")
        );
        for bad in [
            "GET / HTTP/1.1\r\nHost: 127.0.0.1:8080\r\n\r\n",
            "GET * HTTP/1.1\r\n\r\n",
            "GET https://localhost:5173/ HTTP/1.1\r\n\r\n",
            "GET ftp://localhost:21/ HTTP/1.1\r\n\r\n",
            "GET localhost:5173 HTTP/1.1\r\n\r\n",
            "TRACE http://localhost:5173/ HTTP/1.1\r\n\r\n",
            "BREW http://localhost:5173/ HTTP/1.1\r\n\r\n",
            "GET http://localhost:0/ HTTP/1.1\r\n\r\n",
            "GET http://localhost:70000/ HTTP/1.1\r\n\r\n",
            "GET http://::1:5173/ HTTP/1.1\r\n\r\n",
            "GET http://user:pw@localhost:5173/ HTTP/1.1\r\n\r\n",
            "GET http:///x HTTP/1.1\r\n\r\n",
            "GET http://localhost:5173/ HTTP/1.1\nHost: x\r\n\r\n",
            "GET http://localhost:5173/ HTTP/2.0\r\n\r\n",
            "GET http://localhost:5173/ HTTP/1.1\r\nContent-Length: x\r\n\r\n",
        ] {
            assert_eq!(None, target(bad), "{bad:?}");
        }
    }

    #[test]
    fn the_origin_head_drops_only_the_proxy_headers() {
        let request = parse(
            b"GET ws://localhost:5173/ws?t=1 HTTP/1.1\r\nHost: localhost:5173\r\nProxy-Authorization: Basic eDp5\r\n\
              Upgrade: websocket\r\nproxy-connection: keep-alive\r\nX-Odd:  spaced \r\n\r\n",
        )
        .unwrap();
        assert_eq!(
            "GET /ws?t=1 HTTP/1.1\r\nHost: localhost:5173\r\nUpgrade: websocket\r\nX-Odd:  spaced \r\n\r\n",
            String::from_utf8(request.origin_head().unwrap()).unwrap()
        );
        assert_eq!(vec![b"Basic eDp5".to_vec()], request.authorizations);
        assert_eq!(Body::None, request.body);
        assert!(request.upgrade);
        let connect = parse(b"CONNECT localhost:1 HTTP/1.1\r\n\r\n").unwrap();
        assert_eq!(None, connect.origin_head());
    }

    #[test]
    fn a_body_is_framed_by_its_length_or_chunks_and_never_ambiguously() {
        let body = |headers: &str| {
            parse(format!("POST http://localhost:1/ HTTP/1.1\r\n{headers}\r\n").as_bytes())
                .map(|r| r.body)
        };
        assert_eq!(Some(Body::None), body(""));
        assert_eq!(Some(Body::None), body("Content-Length: 0\r\n"));
        assert_eq!(Some(Body::Length(12)), body("Content-Length: 12\r\n"));
        assert_eq!(
            Some(Body::Length(12)),
            body("Content-Length: 12\r\nContent-Length: 12\r\n")
        );
        assert_eq!(Some(Body::Chunked), body("Transfer-Encoding: chunked\r\n"));
        assert_eq!(
            Some(Body::Chunked),
            body("Transfer-Encoding: gzip, Chunked\r\n")
        );
        for bad in [
            "Content-Length: x\r\n",
            "Content-Length: -1\r\n",
            "Content-Length: +1\r\n",
            "Content-Length: 1\r\nContent-Length: 2\r\n",
            "Transfer-Encoding: gzip\r\n",
            "Transfer-Encoding: chunked\r\nContent-Length: 3\r\n",
            "Transfer-Encoding: chunked\r\nTransfer-Encoding: chunked\r\n",
        ] {
            assert_eq!(None, body(bad), "{bad:?}");
        }
        let plain = parse(b"GET http://localhost:1/ HTTP/1.1\r\n\r\n").unwrap();
        assert!(!plain.upgrade);
    }

    #[tokio::test]
    async fn a_head_is_read_up_to_its_end_and_keeps_the_rest() {
        let (mut a, mut b) = tokio::io::duplex(8192);
        tokio::io::AsyncWriteExt::write_all(&mut b, b"CONNECT x:1 HTTP/1.1\r\n\r\nhello")
            .await
            .unwrap();
        let mut buffer = Vec::new();
        let head = read_head(&mut a, &mut buffer).await.unwrap();
        assert_eq!(b"CONNECT x:1 HTTP/1.1\r\n\r\n".to_vec(), head);
        assert_eq!(b"hello".to_vec(), buffer);
    }

    #[tokio::test]
    async fn a_head_longer_than_the_limit_is_refused_without_reading_more() {
        let (mut a, mut b) = tokio::io::duplex(16384);
        tokio::io::AsyncWriteExt::write_all(&mut b, &[b'a'; 6000])
            .await
            .unwrap();
        let mut buffer = Vec::new();
        assert_eq!(
            Err(HeadError::TooLarge),
            read_head(&mut a, &mut buffer).await
        );
        assert_eq!(MAX_HEAD_BYTES, buffer.len());
        // A head of exactly the limit is still read.
        let mut exact = b"GET http://x:1/ HTTP/1.1\r\nX: ".to_vec();
        exact.resize(MAX_HEAD_BYTES - 4, b'a');
        exact.extend_from_slice(b"\r\n\r\n");
        let (mut a, mut b) = tokio::io::duplex(16384);
        tokio::io::AsyncWriteExt::write_all(&mut b, &exact)
            .await
            .unwrap();
        let mut buffer = Vec::new();
        assert_eq!(Ok(exact), read_head(&mut a, &mut buffer).await);
    }

    #[tokio::test]
    async fn a_close_before_or_inside_a_head() {
        let (mut a, b) = tokio::io::duplex(64);
        drop(b);
        assert_eq!(
            Err(HeadError::Closed),
            read_head(&mut a, &mut Vec::new()).await
        );
        let (mut a, mut b) = tokio::io::duplex(64);
        tokio::io::AsyncWriteExt::write_all(&mut b, b"GET ")
            .await
            .unwrap();
        drop(b);
        assert_eq!(
            Err(HeadError::Broken),
            read_head(&mut a, &mut Vec::new()).await
        );
    }
}
