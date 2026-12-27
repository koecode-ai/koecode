//! The app's updates: which builds may update, from where, and what the user is told when an update fails.
//!
//! The updater is Tauri's (`tauri-plugin-updater`), configured in `plugins.updater` of `src-tauri/tauri.conf.json`:
//! the endpoint of the app's `latest.json` and the public key its packages are signed with. This module decides,
//! from that configuration and from how the app was built and installed, whether the app offers updates at all:
//!
//! - a normal build ([`Build::Production`]) only takes `https` endpoints, never the `dangerous…` switches, and the
//!   key of `tauri.conf.json`; without a key (the production key is created when the app is first published) it
//!   offers no updates and says so, instead of failing;
//! - a test build ([`Build::Test`], the Cargo feature `test-updates`, with `src-tauri/tauri.test-updates.conf.json`
//!   and a test key) may also take `http` (the local manifest server of the package tests);
//! - an app that is not a package (`tauri dev`, a build run from its folder, another system) has nothing to
//!   replace.
//!
//! The Tauri side (the plugin's commands) is in `src/update_plugin.rs`.

use serde::{Deserialize, Serialize};

/// How the app was built, for its updates.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Build {
    /// A normal build: `https` and the production key only.
    Production,
    /// A build for the package tests (Cargo feature `test-updates`): `http` is allowed, for a local server.
    Test,
}

impl Build {
    /// This binary's.
    pub fn current() -> Build {
        if cfg!(feature = "test-updates") {
            Build::Test
        } else {
            Build::Production
        }
    }
}

/// How the running app was installed, as far as updating it goes.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Installed {
    /// The `.deb`: an update installs the new `.deb` with `dpkg -i`, as administrator.
    Deb,
    /// The AppImage: an update replaces the `.AppImage` file.
    AppImage,
    /// Windows NSIS installer.
    Nsis,
    /// Unpackaged: `tauri dev`, a build run from its folder, or another system.
    NotPackaged,
}

/// Why the app offers no updates.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum UpdatesOff {
    /// The app is not packaged ([`Installed::NotPackaged`]).
    NotPackaged,
    /// The build has no public key to check the packages with.
    NoKey,
    /// The build has no endpoint to look for a new version at.
    NoEndpoint,
    /// A normal build configured with `http` or a `dangerous…` switch: refused, only test builds may.
    InsecureConfig,
    /// Tauri's updater could not start with this configuration (the detail says why).
    UpdaterFailed,
}

/// The part of `plugins.updater` this module reads (the plugin itself reads it all again).
#[derive(Debug, Clone, Default, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct UpdaterConfig {
    pub pubkey: String,
    pub endpoints: Vec<String>,
    pub dangerous_insecure_transport_protocol: bool,
    pub dangerous_accept_invalid_certs: bool,
    pub dangerous_accept_invalid_hostnames: bool,
}

impl UpdaterConfig {
    /// `plugins.updater` of the app's configuration; empty when it is missing or cannot be read.
    pub fn from_value(value: Option<&serde_json::Value>) -> UpdaterConfig {
        value
            .and_then(|value| serde_json::from_value(value.clone()).ok())
            .unwrap_or_default()
    }
}

/// Whether this app offers updates. `Ok` when it does: the configuration may be given to Tauri's updater.
pub fn availability(
    config: &UpdaterConfig,
    build: Build,
    installed: Installed,
) -> Result<(), UpdatesOff> {
    if installed == Installed::NotPackaged {
        return Err(UpdatesOff::NotPackaged);
    }
    if config.pubkey.trim().is_empty() {
        return Err(UpdatesOff::NoKey);
    }
    if config.endpoints.is_empty() {
        return Err(UpdatesOff::NoEndpoint);
    }
    let insecure = config.dangerous_insecure_transport_protocol
        || config.dangerous_accept_invalid_certs
        || config.dangerous_accept_invalid_hostnames
        || config
            .endpoints
            .iter()
            .any(|endpoint| !endpoint.starts_with("https://"));
    if insecure && build == Build::Production {
        return Err(UpdatesOff::InsecureConfig);
    }
    Ok(())
}

/// What went wrong with an update, as the user is told it.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum UpdateError {
    /// The package's signature is not the build key's (changed, the package changed after signing, another key).
    Signature,
    /// The manifest or the package could not be fetched, or the manifest could not be read.
    Network,
    /// The manifest has no package for this system (architecture and kind of package).
    NoBuild,
    /// Installing needed the administrator's permission and did not get it, or the file could not be replaced.
    PermissionDenied,
    /// Anything else (the detail says what).
    Failed,
}

/// The app's updates as the window sees them.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct UpdatesStatus {
    /// Whether the app offers updates.
    pub enabled: bool,
    /// Why not, when it does not.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub off: Option<UpdatesOff>,
    /// In English, for the log.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
    /// The app's version.
    pub version: String,
    pub build: Build,
    pub installed: Installed,
}

/// What looking for a new version found.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "outcome", rename_all = "snake_case")]
pub enum CheckOutcome {
    /// No version newer than this one (the same or an older one is not offered).
    UpToDate,
    /// `version` may be installed.
    Available {
        version: String,
        current: String,
        #[serde(skip_serializing_if = "Option::is_none")]
        notes: Option<String>,
    },
    /// The app offers no updates.
    Off {
        off: UpdatesOff,
    },
    Error {
        error: UpdateError,
        detail: String,
    },
}

/// How downloading or installing ended.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "outcome", rename_all = "snake_case")]
pub enum InstallOutcome {
    /// Its package is downloaded and its signature checked: it can be installed.
    Downloaded,
    /// Installed: the app restarts into the new version.
    Restarting,
    /// There was nothing to install: look for a new version first.
    NothingToInstall,
    /// Already installing.
    Busy,
    Error {
        error: UpdateError,
        detail: String,
    },
}

/// The progress of a download, sent as [`UPDATE_PROGRESS_EVENT`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
pub struct UpdateProgress {
    /// Bytes downloaded so far.
    pub downloaded: u64,
    /// The package's size, when the server says it.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub total: Option<u64>,
}

/// The event of a download's progress.
pub const UPDATE_PROGRESS_EVENT: &str = "koe-distribution:update-progress";

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn config(value: serde_json::Value) -> UpdaterConfig {
        UpdaterConfig::from_value(Some(&value))
    }

    const KEY: &str = "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk=";

    #[test]
    fn a_production_build_takes_https_and_its_key() {
        let production = config(json!({
            "pubkey": KEY,
            "endpoints": ["https://example.org/desktop/latest.json"],
            "requireSignedVersion": true,
        }));
        assert_eq!(
            availability(&production, Build::Production, Installed::Deb),
            Ok(())
        );
        assert_eq!(
            availability(&production, Build::Production, Installed::AppImage),
            Ok(())
        );
    }

    #[test]
    fn a_production_build_refuses_http_and_the_dangerous_switches() {
        let http =
            config(json!({ "pubkey": KEY, "endpoints": ["http://127.0.0.1:8099/latest.json"] }));
        assert_eq!(
            availability(&http, Build::Production, Installed::Deb),
            Err(UpdatesOff::InsecureConfig)
        );
        for switch in [
            "dangerousInsecureTransportProtocol",
            "dangerousAcceptInvalidCerts",
            "dangerousAcceptInvalidHostnames",
        ] {
            let mut value =
                json!({ "pubkey": KEY, "endpoints": ["https://example.org/latest.json"] });
            value[switch] = json!(true);
            assert_eq!(
                availability(&config(value), Build::Production, Installed::AppImage),
                Err(UpdatesOff::InsecureConfig),
                "{switch}"
            );
        }
        let mixed = config(json!({
            "pubkey": KEY,
            "endpoints": ["https://example.org/latest.json", "http://example.org/latest.json"],
        }));
        assert_eq!(
            availability(&mixed, Build::Production, Installed::Deb),
            Err(UpdatesOff::InsecureConfig)
        );
    }

    #[test]
    fn a_test_build_may_take_the_local_http_server() {
        let test = config(json!({
            "pubkey": KEY,
            "endpoints": ["http://127.0.0.1:8099/latest.json"],
            "dangerousInsecureTransportProtocol": true,
        }));
        assert_eq!(availability(&test, Build::Test, Installed::Deb), Ok(()));
        assert_eq!(
            availability(&test, Build::Production, Installed::Deb),
            Err(UpdatesOff::InsecureConfig)
        );
    }

    #[test]
    fn without_a_key_or_an_endpoint_there_are_no_updates() {
        let no_key =
            config(json!({ "pubkey": "", "endpoints": ["https://example.org/latest.json"] }));
        assert_eq!(
            availability(&no_key, Build::Production, Installed::Deb),
            Err(UpdatesOff::NoKey)
        );
        let blank_key =
            config(json!({ "pubkey": "  ", "endpoints": ["https://example.org/latest.json"] }));
        assert_eq!(
            availability(&blank_key, Build::Test, Installed::Deb),
            Err(UpdatesOff::NoKey)
        );
        let no_endpoint = config(json!({ "pubkey": KEY }));
        assert_eq!(
            availability(&no_endpoint, Build::Production, Installed::Deb),
            Err(UpdatesOff::NoEndpoint)
        );
        // No `plugins.updater` at all, or one that cannot be read: no key.
        assert_eq!(
            availability(
                &UpdaterConfig::from_value(None),
                Build::Production,
                Installed::Deb
            ),
            Err(UpdatesOff::NoKey)
        );
        assert_eq!(
            availability(&config(json!(42)), Build::Production, Installed::Deb),
            Err(UpdatesOff::NoKey)
        );
    }

    #[test]
    fn an_app_that_is_not_a_package_has_nothing_to_replace() {
        let production =
            config(json!({ "pubkey": KEY, "endpoints": ["https://example.org/latest.json"] }));
        assert_eq!(
            availability(&production, Build::Production, Installed::NotPackaged),
            Err(UpdatesOff::NotPackaged)
        );
    }

    #[test]
    fn the_window_reads_what_it_is_sent() {
        let status = UpdatesStatus {
            enabled: false,
            off: Some(UpdatesOff::NoKey),
            detail: None,
            version: "1.2.3".into(),
            build: Build::Production,
            installed: Installed::AppImage,
        };
        assert_eq!(
            serde_json::to_value(&status).unwrap(),
            json!({ "enabled": false, "off": "no_key", "version": "1.2.3", "build": "production", "installed": "app_image" })
        );
        assert_eq!(
            serde_json::to_value(CheckOutcome::Available {
                version: "1.3.0".into(),
                current: "1.2.3".into(),
                notes: None
            })
            .unwrap(),
            json!({ "outcome": "available", "version": "1.3.0", "current": "1.2.3" })
        );
        assert_eq!(
            serde_json::to_value(CheckOutcome::Error {
                error: UpdateError::NoBuild,
                detail: "x".into()
            })
            .unwrap(),
            json!({ "outcome": "error", "error": "no_build", "detail": "x" })
        );
        assert_eq!(
            serde_json::to_value(InstallOutcome::Error {
                error: UpdateError::PermissionDenied,
                detail: "x".into()
            })
            .unwrap(),
            json!({ "outcome": "error", "error": "permission_denied", "detail": "x" })
        );
        assert_eq!(
            serde_json::to_value(UpdateProgress {
                downloaded: 10,
                total: None,
            })
            .unwrap(),
            json!({ "downloaded": 10 })
        );
    }
}
