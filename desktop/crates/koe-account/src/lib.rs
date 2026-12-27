//! `koe-account`: what the KoeCode account of the desktop app (`@koe/account`) needs of
//! the system.
//!
//! - [`key`]: the installation key, a P-256 key made on first use and kept only in the system's secret store, apart
//!   from the client identity. Its private part never leaves this crate: the page gets its SPKI and its signatures.
//! - [`record`]: the account record (what the last answer of the service left) in the same store.
//! - [`service`]: the accounts service of the build, from `assets/pro/services.json`; a debug build may be pointed
//!   at `appsim`.
//! - [`door`]: the one way to that service: a request under `/v1/app/`, to the build's service only.
//! - The Tauri plugin ([`init`], feature `tauri`).
//!
//! Nothing here logs: the key, the record and the bodies stay out of every log.

pub mod door;
pub mod key;
pub mod record;
pub mod service;

#[cfg(feature = "tauri")]
mod plugin;

pub use door::{Door, DoorError, DoorResponse};
pub use key::{InstallationKey, KeyError, ACCOUNT as KEY_ACCOUNT};
pub use record::{AccountRecord, RecordError, MAX_RECORD};
pub use service::{Service, ServiceError, SERVICE_ENV};

#[cfg(feature = "tauri")]
pub use plugin::{init, PLUGIN_NAME};

/// The platform this installation declares at sign-in (`app_platforms` of services.json): the desktop app on Linux or
/// Windows, and on macOS while it is developed there.
pub fn platform() -> &'static str {
    if cfg!(windows) {
        "windows"
    } else if cfg!(target_os = "macos") {
        "macos"
    } else {
        "linux"
    }
}
