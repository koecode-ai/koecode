//! The accounts service a build talks to and the keys it trusts.
//!
//! - A release build: `release_accounts_service` of `assets/pro/services.json`, taken in at build (no copy is kept),
//!   and only its published keys; the test-only key never counts.
//! - A debug build: the same, also trusting the test-only key, unless [`SERVICE_ENV`] names the ready file of
//!   `appsim` (`{"base_url","audience","keys":[{"public_key"}]}`), whose loopback address it then talks to.

use std::net::IpAddr;
use std::path::Path;

use serde::{Deserialize, Serialize};

/// The shared facts about the services, from the monorepo's assets.
const SERVICES: &str = include_str!("../../../../assets/pro/services.json");

/// The variable that points a debug build at `appsim`'s ready file. A release build ignores it.
pub const SERVICE_ENV: &str = "KOECODE_ACCOUNTS_SERVICE";

/// The prefix of every path the app may call.
const APP_PATHS: &str = "/v1/app/";

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum ServiceError {
    #[error("the test service's ready file cannot be read: {0}")]
    ReadyFile(String),
    #[error("the test service is not on this computer's loopback address")]
    NotLoopback,
    #[error("not a path of the app's calls")]
    Path,
}

/// The service and what the page needs to verify its proofs.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Service {
    pub base_url: String,
    /// The host every signed request names.
    pub audience: String,
    /// Its signing keys, `ed25519:<base64>`.
    pub keys: Vec<String>,
    /// Whether the public test-only key counts: only in a debug build.
    pub allow_test_key: bool,
}

#[derive(Deserialize)]
struct Services {
    release_accounts_service: Release,
}

#[derive(Deserialize)]
struct Release {
    base_url: String,
    audience: String,
    keys: Vec<String>,
}

#[derive(Deserialize)]
struct Ready {
    base_url: String,
    audience: String,
    keys: Vec<ReadyKey>,
}

#[derive(Deserialize)]
struct ReadyKey {
    public_key: String,
}

impl Service {
    /// The release build's service: `release_accounts_service`, its published keys only.
    pub fn release() -> Self {
        let services: Services =
            serde_json::from_str(SERVICES).expect("assets/pro/services.json is checked at build");
        let release = services.release_accounts_service;
        Service {
            base_url: release.base_url,
            audience: release.audience,
            keys: release.keys,
            allow_test_key: false,
        }
    }

    /// The service of a build: a release build's is always [`Service::release`]; a debug build also trusts the
    /// test-only key, and talks to the service of `ready` when given.
    pub fn for_build(debug: bool, ready: Option<&Path>) -> Result<Self, ServiceError> {
        if !debug {
            return Ok(Self::release());
        }
        let Some(path) = ready else {
            return Ok(Service {
                allow_test_key: true,
                ..Self::release()
            });
        };
        let text =
            std::fs::read_to_string(path).map_err(|e| ServiceError::ReadyFile(e.to_string()))?;
        let ready: Ready =
            serde_json::from_str(&text).map_err(|e| ServiceError::ReadyFile(e.to_string()))?;
        if !is_loopback(&ready.base_url) {
            return Err(ServiceError::NotLoopback);
        }
        Ok(Service {
            base_url: ready.base_url,
            audience: ready.audience,
            keys: ready.keys.into_iter().map(|k| k.public_key).collect(),
            allow_test_key: true,
        })
    }

    /// This build's service: [`SERVICE_ENV`] counts only in a debug build.
    pub fn of_app() -> Result<Self, ServiceError> {
        let debug = cfg!(debug_assertions);
        let ready = std::env::var_os(SERVICE_ENV).filter(|v| debug && !v.is_empty());
        Self::for_build(debug, ready.as_deref().map(Path::new))
    }

    /// The URL of the app's call `path`: only `/v1/app/` and lower-case words, so nothing else of the service, and no
    /// other host, can be reached through it.
    pub fn url(&self, path: &str) -> Result<String, ServiceError> {
        let rest = path.strip_prefix(APP_PATHS).ok_or(ServiceError::Path)?;
        let words_only = !rest.is_empty()
            && rest.split('/').all(|word| {
                !word.is_empty() && word.bytes().all(|b| b.is_ascii_lowercase() || b == b'_')
            });
        if !words_only {
            return Err(ServiceError::Path);
        }
        Ok(format!("{}{path}", self.base_url.trim_end_matches('/')))
    }
}

/// Whether `url` is `http://` on a loopback address with a port: where `appsim` listens.
fn is_loopback(url: &str) -> bool {
    let Some(rest) = url.strip_prefix("http://") else {
        return false;
    };
    let host = rest.split('/').next().unwrap_or("");
    let Some((name, port)) = host.rsplit_once(':') else {
        return false;
    };
    let name = name.trim_start_matches('[').trim_end_matches(']');
    port.parse::<u16>().is_ok()
        && (name == "localhost"
            || name
                .parse::<IpAddr>()
                .map(|ip| ip.is_loopback())
                .unwrap_or(false))
}
