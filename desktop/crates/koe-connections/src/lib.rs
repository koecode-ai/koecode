//! `koe-connections`: the desktop app's connections to its engines.
//!
//! - [`Connections`]: the common API. Any number of connections at once, one per `engineId`: the local engine over its
//!   Unix socket, remote ones over TCP with TLS 1.3, the client certificate and the engine's SPKI pinned. Frames pass
//!   as they are and in order; `opened`/`closed {reason}` come through the same sink. TypeScript schedules independent candidate handles.
//! - [`identity`]: the client identity (one P-256 key for every remote engine) behind [`ClientIdentityStore`]: the
//!   app's comes from `koe-engines`; [`FileIdentityStore`] keeps it in a `0600` file.
//! - [`spki`]: the SPKI pins.
//! - [`tunnel`]: the tunnel dialer, a byte stream to a port of a remote engine's loopback (`CONNECT`), the way its
//!   KoeWire connection goes now, with the same TLS ([`Connections::dial_tunnel`]).
//! - Two thin wrappers of the same API, so they cannot diverge: the Tauri plugin ([`init`], feature `tauri`) and the
//!   test bridge `koe-conn-bridge` (stdio; see `src/bin/koe-conn-bridge.rs` and [`bridge`]).

pub mod api;
pub mod bridge;
pub mod connection;
pub mod identity;
pub mod spki;
pub mod tls;
pub mod tunnel;

#[cfg(feature = "tauri")]
mod plugin;

pub use connection::{
    CandidateRoute, CloseReason, ConnectionConfig, Connections, EngineId, Event, EventSink,
    NotOpen, Notice, OpenError, PeerCertificates, PeerCertificatesError, Target, Transport,
};
pub use identity::{ClientIdentity, ClientIdentityStore, FileIdentityStore, IdentityError};
pub use spki::Pin;
pub use tunnel::{EngineGone, Tunnel, TunnelError, MAX_TUNNEL_ANSWER_BYTES};

#[cfg(feature = "tauri")]
pub use plugin::{init, init_with, PLUGIN_NAME};
