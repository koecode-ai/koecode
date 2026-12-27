//! `koe-engines`: what the engines and devices feature (`@koe/engines`) needs of the system.
//!
//! - [`identity`]: the client identity (one P-256 key and its certificate for every remote engine) in the system's
//!   secret store, Secret Service on Linux, the keychain on macOS and the Credential Manager on Windows
//!   ([`KeyringIdentityStore`]). The app hands it to `koe-connections` with
//!   `koe_connections::init_with(koe_engines::identity_store)` in `src-tauri/src/lib.rs`.
//! - [`secrets`]: one entry of the system's store, and its double for the tests.
//! - [`probe`]: the certificate an engine presents, read before pairing by PIN (trust on first use), on a TLS
//!   connection that never carries KoeWire.
//! - The Tauri plugin ([`init`], feature `tauri`): `identity_status`, `replace_lost_identity`, `probe_certificate`, `browse_engines`.

pub mod identity;
pub mod probe;
pub mod secrets;

#[cfg(feature = "tauri")]
mod discovery;
#[cfg(feature = "tauri")]
mod plugin;

pub use identity::{IdentityState, IdentityStatus, IdentityStorage, KeyringIdentityStore};
pub use probe::{probe_certificate, ProbeError, PROBE_TIMEOUT};
pub use secrets::{MemoryMode, MemorySecret, SecretError, SecretSlot, SystemSecret};

#[cfg(feature = "tauri")]
pub use plugin::{identity_store, init, PLUGIN_NAME};
