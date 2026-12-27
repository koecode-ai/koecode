//! Passing bytes on: an absolute-form request's body to the server and the server's answer back, one exchange at a
//! time on a kept-alive connection, and the plain pass-through both ways of a `CONNECT` or of a connection that
//! changed protocols (`101`, a WebSocket).
//!
//! The proxy changes nothing it passes on: bodies and answers go byte for byte. It only reads where each message
//! ends (`Content-Length`, chunks, or the close), so that it knows when the next request head starts.

use std::io;

use tokio::io::{AsyncRead, AsyncReadExt as _, AsyncWrite, AsyncWriteExt as _};

use crate::request::{self, Body, HeadError};

/// The largest answer head (status line and headers) the proxy passes on. Servers send more than a request's
/// [`MAX_HEAD_BYTES`](crate::MAX_HEAD_BYTES) (cookies, security policies); beyond this the connection is closed.
pub(crate) const MAX_RESPONSE_HEAD_BYTES: usize = 64 * 1024;

/// The longest chunk-size line (the size and its extensions) of a chunked body.
const MAX_CHUNK_LINE: usize = 4096;

/// The most headers an answer may have.
const MAX_RESPONSE_HEADERS: usize = 256;

/// How much is read from one side at a time.
const READ_SIZE: usize = 16 * 1024;

/// One side of a connection, read through a buffer that keeps what was read past the last message.
pub(crate) struct Reader<R> {
    inner: R,
    buffer: Vec<u8>,
}

impl<R: AsyncRead + Unpin> Reader<R> {
    pub fn new(inner: R) -> Self {
        Self {
            inner,
            buffer: Vec::new(),
        }
    }

    /// The next head, of at most `limit` bytes.
    pub async fn head(&mut self, limit: usize) -> Result<Vec<u8>, HeadError> {
        request::read_head_within(&mut self.inner, &mut self.buffer, limit).await
    }

    /// Reads more into the buffer; `false` at the end of the stream.
    async fn fill(&mut self) -> io::Result<bool> {
        let start = self.buffer.len();
        self.buffer.resize(start + READ_SIZE, 0);
        let read = self.inner.read(&mut self.buffer[start..]).await;
        let n = *read.as_ref().unwrap_or(&0);
        self.buffer.truncate(start + n);
        read.map(|n| n > 0)
    }

    /// Passes on exactly `n` bytes.
    async fn copy_exact(
        &mut self,
        mut n: u64,
        to: &mut (impl AsyncWrite + Unpin),
    ) -> io::Result<()> {
        while n > 0 {
            if self.buffer.is_empty() && !self.fill().await? {
                return Err(io::ErrorKind::UnexpectedEof.into());
            }
            let take = self
                .buffer
                .len()
                .min(usize::try_from(n).unwrap_or(usize::MAX));
            to.write_all(&self.buffer[..take]).await?;
            self.buffer.drain(..take);
            n -= take as u64;
        }
        Ok(())
    }

    /// One line, `\r\n` included, of at most `limit` bytes.
    async fn line(&mut self, limit: usize) -> io::Result<Vec<u8>> {
        let mut searched = 0;
        loop {
            let upto = self.buffer.len().min(limit);
            if let Some(i) = self.buffer[searched..upto]
                .windows(2)
                .position(|w| w == b"\r\n")
            {
                let end = searched + i + 2;
                return Ok(self.buffer.drain(..end).collect());
            }
            if self.buffer.len() >= limit {
                return Err(io::Error::new(io::ErrorKind::InvalidData, "line too long"));
            }
            searched = self.buffer.len().saturating_sub(1);
            if !self.fill().await? {
                return Err(io::ErrorKind::UnexpectedEof.into());
            }
        }
    }

    /// Passes on a chunked body as it is, chunks, last chunk and trailers.
    async fn copy_chunked(&mut self, to: &mut (impl AsyncWrite + Unpin)) -> io::Result<()> {
        loop {
            let line = self.line(MAX_CHUNK_LINE).await?;
            let size = chunk_size(&line)?;
            to.write_all(&line).await?;
            if size == 0 {
                break;
            }
            self.copy_exact(size, to).await?;
            if self.line(2).await? != b"\r\n" {
                return Err(io::Error::new(io::ErrorKind::InvalidData, "bad chunk end"));
            }
            to.write_all(b"\r\n").await?;
        }
        // Trailers, up to the empty line.
        loop {
            let line = self.line(MAX_CHUNK_LINE).await?;
            to.write_all(&line).await?;
            if line == b"\r\n" {
                return Ok(());
            }
        }
    }

    /// Passes on everything up to the end of the stream.
    async fn copy_to_end(&mut self, to: &mut (impl AsyncWrite + Unpin)) -> io::Result<()> {
        to.write_all(&self.buffer).await?;
        self.buffer.clear();
        tokio::io::copy(&mut self.inner, to).await.map(|_| ())
    }

    /// Passes on a body framed as `body`.
    async fn copy_body(
        &mut self,
        body: Body,
        to: &mut (impl AsyncWrite + Unpin),
    ) -> io::Result<()> {
        match body {
            Body::None => Ok(()),
            Body::Length(n) => self.copy_exact(n, to).await,
            Body::Chunked => self.copy_chunked(to).await,
        }
    }
}

/// The size of a chunk-size line (`1a;ext=x\r\n`), hexadecimal, at most 15 digits.
fn chunk_size(line: &[u8]) -> io::Result<u64> {
    let bad = || io::Error::new(io::ErrorKind::InvalidData, "bad chunk size");
    let text = std::str::from_utf8(line).map_err(|_| bad())?;
    let size = text
        .trim_end_matches("\r\n")
        .split(';')
        .next()
        .unwrap_or("")
        .trim_end_matches([' ', '\t']);
    if size.is_empty() || size.len() > 15 || !size.bytes().all(|b| b.is_ascii_hexdigit()) {
        return Err(bad());
    }
    u64::from_str_radix(size, 16).map_err(|_| bad())
}

/// How an exchange ended.
#[derive(Debug, PartialEq, Eq)]
pub(crate) enum Exchanged {
    /// The answer is complete and the connection may carry the next request.
    KeepAlive,
    /// The answer ends the connection (`Connection: close`, an answer framed by the close, HTTP/1.0).
    Close,
    /// The server answered `101`: from here the bytes pass through both ways as they are.
    Upgraded,
}

/// What the proxy reads from an answer head.
struct Answer {
    status: u16,
    body: Option<Body>,
    close: bool,
}

fn read_answer(head: &[u8]) -> io::Result<Answer> {
    let bad = || io::Error::new(io::ErrorKind::InvalidData, "bad answer");
    let mut headers = vec![httparse::EMPTY_HEADER; MAX_RESPONSE_HEADERS];
    let mut response = httparse::Response::new(&mut headers);
    match response.parse(head) {
        Ok(httparse::Status::Complete(n)) if n == head.len() => {}
        _ => return Err(bad()),
    }
    let status = response.code.ok_or_else(bad)?;
    let mut close = response.version == Some(0);
    for header in response.headers.iter() {
        if header.name.eq_ignore_ascii_case("connection") {
            let value = String::from_utf8_lossy(header.value);
            for token in value.split(',').map(str::trim) {
                if token.eq_ignore_ascii_case("close") {
                    close = true;
                } else if token.eq_ignore_ascii_case("keep-alive") && response.version == Some(0) {
                    close = false;
                }
            }
        }
    }
    // With neither header the body runs to the close (for a request it would be empty).
    let framed = response.headers.iter().any(|h| {
        h.name.eq_ignore_ascii_case("content-length")
            || h.name.eq_ignore_ascii_case("transfer-encoding")
    });
    let body = if framed {
        request::framing(response.headers)
    } else {
        None
    };
    Ok(Answer {
        status,
        body,
        close,
    })
}

/// One request and its answer: `head` (already in origin form) and the request's body go to the server while its
/// answers come back to the client, until the final answer is complete. Interim answers (`100`, `103`) pass on and
/// the final one follows. Both directions run at once, so a server that answers before it has read the whole body,
/// or a client that waits for `100 Continue`, does not stall.
pub(crate) async fn exchange<C, S>(
    client: &mut Reader<C>,
    to_client: &mut (impl AsyncWrite + Unpin),
    server: &mut Reader<S>,
    to_server: &mut (impl AsyncWrite + Unpin),
    head: &[u8],
    request: &request::Request,
) -> io::Result<Exchanged>
where
    C: AsyncRead + Unpin,
    S: AsyncRead + Unpin,
{
    to_server.write_all(head).await?;
    let send = async {
        client.copy_body(request.body, to_server).await?;
        to_server.flush().await
    };
    let receive = async {
        loop {
            let head = server
                .head(MAX_RESPONSE_HEAD_BYTES)
                .await
                .map_err(|_| io::Error::new(io::ErrorKind::InvalidData, "no answer"))?;
            let answer = read_answer(&head)?;
            to_client.write_all(&head).await?;
            match answer.status {
                101 if request.upgrade => {
                    to_client.flush().await?;
                    return Ok(Exchanged::Upgraded);
                }
                101 => return Err(io::Error::new(io::ErrorKind::InvalidData, "101 unasked")),
                100..=199 => continue,
                _ => {}
            }
            let bodiless = request.method == "HEAD" || answer.status == 204 || answer.status == 304;
            let ended = if bodiless {
                answer.close
            } else {
                match answer.body {
                    Some(body) => {
                        server.copy_body(body, to_client).await?;
                        answer.close
                    }
                    // Neither a length nor chunks (or framing a proxy cannot trust): the body is everything up
                    // to the server's close, and so is the connection.
                    None => {
                        server.copy_to_end(to_client).await?;
                        true
                    }
                }
            };
            to_client.flush().await?;
            return Ok(if ended {
                Exchanged::Close
            } else {
                Exchanged::KeepAlive
            });
        }
    };
    let (_, exchanged) = tokio::try_join!(send, receive)?;
    Ok(exchanged)
}

/// Passes bytes both ways until both sides are done (or either breaks): what each side's reader buffered first,
/// then the streams. When one side ends, the other is told with a close of its writing half.
pub(crate) async fn pipe<C, S>(
    client: &mut Reader<C>,
    to_client: &mut (impl AsyncWrite + Unpin),
    server: &mut Reader<S>,
    to_server: &mut (impl AsyncWrite + Unpin),
) where
    C: AsyncRead + Unpin,
    S: AsyncRead + Unpin,
{
    let up = async {
        client.copy_to_end(to_server).await?;
        to_server.shutdown().await
    };
    let down = async {
        server.copy_to_end(to_client).await?;
        to_client.shutdown().await
    };
    let _ = tokio::try_join!(up, down);
}

#[cfg(test)]
mod tests {
    use super::*;

    async fn chunked(input: &[u8]) -> io::Result<(Vec<u8>, Vec<u8>)> {
        let mut reader = Reader::new(input);
        let mut out = Vec::new();
        reader.copy_chunked(&mut out).await?;
        Ok((out, reader.buffer))
    }

    #[tokio::test]
    async fn a_chunked_body_passes_as_it_is_and_stops_at_its_end() {
        let body = b"4;x=y\r\nWiki\r\n5\r\npedia\r\n0\r\nTrailer: t\r\n\r\n";
        let mut input = body.to_vec();
        input.extend_from_slice(b"GET next");
        let (out, rest) = chunked(&input).await.unwrap();
        assert_eq!(body.to_vec(), out);
        assert_eq!(b"GET next".to_vec(), rest);
        for bad in [
            &b"z\r\n"[..],
            b"\r\n",
            b"4\r\nWikiXX",
            b"10000000000000000\r\n",
            b"4\r\nWi",
        ] {
            assert!(
                chunked(bad).await.is_err(),
                "{:?}",
                String::from_utf8_lossy(bad)
            );
        }
    }

    #[test]
    fn answers_say_how_they_end() {
        let answer = |head: &str| read_answer(head.as_bytes()).unwrap();
        let a = answer("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\n");
        assert_eq!(
            (200, Some(Body::Length(5)), false),
            (a.status, a.body, a.close)
        );
        let a =
            answer("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n");
        assert_eq!((Some(Body::Chunked), true), (a.body, a.close));
        let a = answer("HTTP/1.0 200 OK\r\nContent-Length: 1\r\n\r\n");
        assert!(a.close);
        let a = answer("HTTP/1.0 200 OK\r\nConnection: Keep-Alive\r\nContent-Length: 1\r\n\r\n");
        assert!(!a.close);
        let a = answer("HTTP/1.1 200 OK\r\nTransfer-Encoding: gzip\r\n\r\n");
        assert_eq!(None, a.body);
        let a = answer("HTTP/1.1 200 OK\r\n\r\n");
        assert_eq!(None, a.body);
        let a = answer("HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n");
        assert_eq!(Some(Body::None), a.body);
        assert!(read_answer(b"nonsense\r\n\r\n").is_err());
    }
}
