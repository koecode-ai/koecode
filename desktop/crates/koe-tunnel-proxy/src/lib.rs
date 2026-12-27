//! `koe-tunnel-proxy`: the local proxy that lets a page of a remote engine reach that engine's computer's loopback.
//!
//! A page of a remote engine loads the agent's URL as it is (`http://localhost:5173`), in a web view whose proxy is
//! one [`TunnelProxy`]. The proxy sends the page's loopback targets into the engine's tunnel (the connections
//! core's dialer, through [`TunnelDialer`]) as `CONNECT localhost:<port>`, and dials every other host directly, as
//! a browser would. It is the desktop's client side of the engine's loopback tunnel
//! (`protocol/schema/koewire/README.md`, «Loopback tunnel»).
//!
//! - One proxy per page: its port and its random [`Credentials`] say which page a connection is from, and the proxy
//!   knows the page's engine. Every loopback target of the page goes into that engine's tunnel while the page is
//!   open, whatever its main frame shows, as in a browser on the engine's computer.
//! - It listens on `127.0.0.1` only, admits only requests with its credentials (`407` otherwise, before anything is
//!   dialled), takes `CONNECT` and the absolute form (`http://`, `ws://`) and nothing else (`400`).
//! - [`is_loopback_host`]: the desktop's one definition of a loopback host, decided on the literal name.
//! - When the main frame does not load, [`TunnelProxy::refusal`] gives the [`RefusalCause`].
//! - Limits: [`MAX_CONNECTIONS`] at once per proxy, a head of [`MAX_HEAD_BYTES`] read within [`HEAD_TIMEOUT`].
//!
//! A library with no commands of its own: the web view plugin (`koe-project`) starts a proxy for each page that
//! needs one. The test bridge `koe-conn-bridge` (`src/bin`) lives here, the crate that sees both the connections and
//! the proxies: [`bridge`] adds the pages' proxies to its requests.

pub mod bridge;
mod dial;
mod loopback;
mod page;
mod proxy;
mod relay;
mod request;
#[cfg(test)]
mod url_cases;

pub use dial::{
    BoxFuture, ByteStream, Dialed, DirectDialer, SystemDialer, TunnelDialer, DIRECT_CONNECT_TIMEOUT,
};
pub use loopback::is_loopback_host;
pub use page::RefusalCause;
pub use proxy::{Credentials, ProxyOptions, TunnelProxy, HEAD_TIMEOUT, MAX_CONNECTIONS};
pub use request::MAX_HEAD_BYTES;
