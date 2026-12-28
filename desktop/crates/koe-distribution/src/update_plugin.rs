//! The Tauri side of the app's updates ([`crate::updates`]): Tauri's updater (`tauri-plugin-updater`), started only
//! when the build offers updates, and what the plugin's commands `update_status`, `update_check`,
//! `update_download` and `update_install` do with it.
//!
//! Tauri's updater picks the manifest's entry for this package (`linux-<arch>-deb` or `linux-<arch>-appimage`),
//! checks the package's signature with the build's key before anything is installed, replaces the `.AppImage` file
//! or installs the `.deb` with `dpkg -i` as administrator (`pkexec`, else `sudo` through `zenity`/`kdialog`, else
//! `sudo`), and this module restarts the app into the new version. Its own JavaScript commands are not allowed to
//! the window: the window only calls this plugin's.

use std::future::Future;
use std::io::ErrorKind;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};

use tauri::{AppHandle, Emitter, Runtime};
use tauri_plugin_updater::{Error, Update, UpdaterExt};

use crate::updates::{
    availability, Build, CheckOutcome, InstallOutcome, Installed, UpdateError, UpdateProgress,
    UpdaterConfig, UpdatesOff, UpdatesStatus, UPDATE_PROGRESS_EVENT,
};

/// How the running app was installed: the bundle Tauri wrote into the binary when it made the package.
fn installed() -> Installed {
    use tauri::utils::config::BundleType;
    if cfg!(target_os = "windows") && !cfg!(debug_assertions) {
        return Installed::Nsis;
    }
    if !cfg!(target_os = "linux") {
        return Installed::NotPackaged;
    }
    match tauri::utils::platform::bundle_type() {
        Some(BundleType::Deb) => Installed::Deb,
        Some(BundleType::AppImage) => Installed::AppImage,
        _ => Installed::NotPackaged,
    }
}

/// What the user is told about an update that failed.
pub(crate) fn update_error(error: &Error) -> UpdateError {
    match error {
        Error::Minisign(_)
        | Error::Base64(_)
        | Error::SignatureUtf8(_)
        | Error::SignedVersionMismatch { .. }
        | Error::MissingSignedVersion => UpdateError::Signature,
        Error::Reqwest(_)
        | Error::Network(_)
        | Error::ReleaseNotFound
        | Error::Serialization(_)
        | Error::Semver(_)
        | Error::UrlParse(_)
        | Error::InsecureTransportProtocol => UpdateError::Network,
        Error::TargetNotFound(_)
        | Error::TargetsNotFound(_)
        | Error::UnsupportedArch
        | Error::UnsupportedOs => UpdateError::NoBuild,
        Error::AuthenticationFailed | Error::DebInstallFailed | Error::PackageInstallFailed => {
            UpdateError::PermissionDenied
        }
        Error::Io(error) if error.kind() == ErrorKind::PermissionDenied => {
            UpdateError::PermissionDenied
        }
        _ => UpdateError::Failed,
    }
}

fn updater_plugin(build: Option<u64>) -> tauri_plugin_updater::Builder {
    let builder = tauri_plugin_updater::Builder::new();
    let Some(build) = build else { return builder };
    builder.default_version_comparator(move |current, release| {
        match release.version.cmp_precedence(&current) {
            std::cmp::Ordering::Equal => release
                .version
                .build
                .as_str()
                .parse::<u64>()
                .is_ok_and(|n| n > build),
            ordering => ordering.is_gt(),
        }
    })
}

fn display_version(version: &str) -> String {
    match version.split_once('+') {
        Some((version, build)) => format!("{version} ({build})"),
        None => version.to_owned(),
    }
}

/// The new version the last check found, and its package once it is downloaded.
#[derive(Clone)]
struct Pending {
    update: Update,
    package: Option<Arc<Vec<u8>>>,
}

/// The app's updates while it runs: whether it offers them, Tauri's updater once started, and the version found.
pub(crate) struct Updates {
    status: Mutex<UpdatesStatus>,
    /// Whether Tauri's updater was started (it is started once, on the first check).
    started: Mutex<bool>,
    pending: Mutex<Option<Pending>>,
    installing: AtomicBool,
}

impl Updates {
    /// From the app's configuration (`plugins.updater`), this build and how the app was installed.
    pub(crate) fn new<R: Runtime>(app: &AppHandle<R>) -> Updates {
        let config = UpdaterConfig::from_value(app.config().plugins.0.get("updater"));
        let installed = installed();
        let off = availability(&config, Build::current(), installed).err();
        Updates {
            status: Mutex::new(UpdatesStatus {
                enabled: off.is_none(),
                off,
                detail: None,
                version: app.package_info().version.to_string(),
                build: Build::current(),
                installed,
            }),
            started: Mutex::new(false),
            pending: Mutex::new(None),
            installing: AtomicBool::new(false),
        }
    }

    pub(crate) fn status(&self) -> UpdatesStatus {
        self.status.lock().unwrap().clone()
    }

    /// Starts Tauri's updater the first time. When it cannot start, the app offers no updates from then on.
    fn start<R: Runtime>(&self, app: &AppHandle<R>) -> Result<(), UpdatesOff> {
        let mut status = self.status.lock().unwrap();
        if let Some(off) = status.off {
            return Err(off);
        }
        let mut started = self.started.lock().unwrap();
        if !*started {
            // Not in the plugin's setup: Tauri holds its list of plugins while it sets them up.
            if let Err(error) = app.plugin(
                updater_plugin(
                    option_env!("KOE_BUILD_NUMBER")
                        .map(|n| n.parse().expect("invalid release build")),
                )
                .build(),
            ) {
                eprintln!("koe-distribution: the updater could not start: {error}");
                status.enabled = false;
                status.off = Some(UpdatesOff::UpdaterFailed);
                status.detail = Some(error.to_string());
                return Err(UpdatesOff::UpdaterFailed);
            }
            *started = true;
        }
        Ok(())
    }

    /// Looks for a version newer than this one. Never installs anything.
    pub(crate) async fn check<R: Runtime>(&self, app: &AppHandle<R>) -> CheckOutcome {
        if let Err(off) = self.start(app) {
            return CheckOutcome::Off { off };
        }
        let found = match app.updater() {
            Ok(updater) => updater.check().await,
            Err(error) => Err(error),
        };
        match found {
            Ok(Some(update)) => {
                let outcome = CheckOutcome::Available {
                    version: display_version(&update.version),
                    current: update.current_version.clone(),
                    notes: update.body.clone().filter(|notes| !notes.trim().is_empty()),
                };
                *self.pending.lock().unwrap() = Some(Pending {
                    update,
                    package: None,
                });
                outcome
            }
            Ok(None) => {
                *self.pending.lock().unwrap() = None;
                CheckOutcome::UpToDate
            }
            Err(error) => {
                eprintln!("koe-distribution: looking for updates failed: {error}");
                CheckOutcome::Error {
                    error: update_error(&error),
                    detail: error.to_string(),
                }
            }
        }
    }

    /// Downloads the version the last check found and checks its signature. Nothing is installed: the page asks about
    /// the unsaved files first, and a package already here is not downloaded again.
    pub(crate) async fn download<R: Runtime>(&self, app: &AppHandle<R>) -> InstallOutcome {
        self.one_at_a_time(async {
            let Some(pending) = self.pending.lock().unwrap().clone() else {
                return Ok(InstallOutcome::NothingToInstall);
            };
            if pending.package.is_none() {
                let package = Arc::new(download(app, &pending.update).await?);
                *self.pending.lock().unwrap() = Some(Pending {
                    update: pending.update,
                    package: Some(package),
                });
            }
            Ok(InstallOutcome::Downloaded)
        })
        .await
    }

    /// Installs the package downloaded and restarts the app into it. What it returns is how it ended when the app
    /// does not restart: nothing is installed then.
    pub(crate) async fn install<R: Runtime>(&self, app: &AppHandle<R>) -> InstallOutcome {
        self.one_at_a_time(async {
            let Some(Pending {
                update,
                package: Some(package),
            }) = self.pending.lock().unwrap().clone()
            else {
                return Ok(InstallOutcome::NothingToInstall);
            };
            // Installing waits for the administrator's permission (the `.deb`) or writes the AppImage: not on the
            // runtime's threads. `install` checks the signature again.
            tauri::async_runtime::spawn_blocking(move || update.install(package.as_slice()))
                .await
                .map_err(|error| Error::Io(std::io::Error::other(error.to_string())))??;
            *self.pending.lock().unwrap() = None;
            // Through the app's exit, so that every plugin cleans up (the single instance's lock first).
            app.request_restart();
            Ok(InstallOutcome::Restarting)
        })
        .await
    }

    async fn one_at_a_time(
        &self,
        step: impl Future<Output = Result<InstallOutcome, Error>>,
    ) -> InstallOutcome {
        if self.installing.swap(true, Ordering::SeqCst) {
            return InstallOutcome::Busy;
        }
        let result = step.await;
        self.installing.store(false, Ordering::SeqCst);
        result.unwrap_or_else(|error| {
            eprintln!("koe-distribution: the update was not installed: {error}");
            InstallOutcome::Error {
                error: update_error(&error),
                detail: error.to_string(),
            }
        })
    }
}

/// How often the download's progress is sent: every 1 % of the package, and at least every 256 KiB.
fn progress_step(total: Option<u64>) -> u64 {
    total.map_or(256 * 1024, |total| {
        (total / 100).clamp(64 * 1024, 256 * 1024)
    })
}

/// The package of `update`: `download` checks the signature of what it downloaded with the build's key.
async fn download<R: Runtime>(app: &AppHandle<R>, update: &Update) -> Result<Vec<u8>, Error> {
    let mut downloaded = 0u64;
    let mut sent = 0u64;
    update
        .download(
            |chunk, total| {
                downloaded += chunk as u64;
                if downloaded - sent >= progress_step(total) || Some(downloaded) == total {
                    sent = downloaded;
                    let _ = app.emit(UPDATE_PROGRESS_EVENT, UpdateProgress { downloaded, total });
                }
            },
            || {},
        )
        .await
}

#[cfg(test)]
mod tests {
    use super::*;

    // Signed with a throwaway Tauri CLI key and --app-version 3.0.0+30005.
    // restore_update uses the same release selection as check and requires a signed version.
    #[cfg(feature = "test-updates")]
    #[test]
    fn signed_build_upgrades_legacy_and_numbered_apps() {
        use serde_json::json;
        use tauri::test::{mock_builder, mock_context, noop_assets};
        let dir = tempfile::tempdir().unwrap();
        let executable = dir.path().join("app.AppImage");
        let mut package = [0; 64];
        package[..4].copy_from_slice(b"\x7fELF");
        for build in [None, Some(30004), Some(30005), Some(30006)] {
            let mut context = mock_context(noop_assets());
            context.package_info_mut().version = "3.0.0".parse().unwrap();
            context.config_mut().plugins.0.insert("updater".into(), json!({
                "pubkey": "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk6IERGQTQzNDgzRkE4M0NGQjYKUldTMno0UDZnelNrM3hEQzJKZlNQU2tLSEIwL25mVStXOW5DSU5hRUFMaG5pU0hrQ0dneWF6M0UK",
                "requireSignedVersion": true,
                "endpoints": ["https://example.invalid/latest.json"]
            }));
            let app = mock_builder()
                .plugin(updater_plugin(build).build())
                .build(context)
                .unwrap();
            let updater = app
                .updater_builder()
                .target("test")
                .executable_path(&executable)
                .build()
                .unwrap();
            let offered = |version: &str| {
                updater.restore_update(json!({
                "version": version,
                "platforms": {"test": {"url": "https://example.invalid/package", "signature": "dW50cnVzdGVkIGNvbW1lbnQ6IHNpZ25hdHVyZSBmcm9tIHRhdXJpIHNlY3JldCBrZXkKUlVTMno0UDZnelNrMzVVMVl4dHhQRGI3T0UvOTVEMGh3K051MFA5OXRka2N6YXZtTXppM1R6M3V5TVNNdzBDY2h0VFhxZGl6TDc3RU53MWJHKzBMMVdXRmsyUlluNUNGSGdZPQp0cnVzdGVkIGNvbW1lbnQ6IHRpbWVzdGFtcDoxNzk4NDczMzczCWZpbGU6cGFja2FnZQl2ZXJzaW9uOjMuMC4wKzMwMDA1CllXdkxmMUl4M0NnSnMyWDZrdUZNZ3BSajNHRlVpSUFUR3hzN2RnSm1kUDIzYW5XS1RHbXJFZi9rNC9jR0UwUWtBZDlqYVNVNnl2bDNGYmNmNW9aQ0NBPT0K"}}
            })).unwrap()
            };
            assert!(offered("2.9.9+99999").is_none());
            assert!(offered("3.0.0").is_none());
            assert!(offered("3.0.1+1").is_some());
            let update = offered("3.0.0+30005");
            assert_eq!(update.is_some(), build.unwrap_or_default() < 30005);
            if let Some(update) = update {
                update.verify(&package).unwrap();
                #[cfg(target_os = "linux")]
                {
                    std::fs::write(&executable, b"old image").unwrap();
                    update.install(package).unwrap();
                    assert_eq!(std::fs::read(&executable).unwrap(), package);
                }
                assert_eq!(display_version(&update.version), "3.0.0 (30005)");
            }
            assert!(matches!(
                offered("3.0.0+30007").unwrap().verify(&package),
                Err(Error::SignedVersionMismatch { .. })
            ));
        }
    }

    #[test]
    fn errors_are_told_as_the_user_understands_them() {
        assert_eq!(
            update_error(&Error::SignedVersionMismatch {
                signed: "1.0.0".into(),
                announced: "2.0.0".into()
            }),
            UpdateError::Signature
        );
        assert_eq!(
            update_error(&Error::MissingSignedVersion),
            UpdateError::Signature
        );
        assert_eq!(
            update_error(&Error::SignatureUtf8("x".into())),
            UpdateError::Signature
        );
        assert_eq!(
            update_error(&Error::Network(
                "Download request failed with status: 404".into()
            )),
            UpdateError::Network
        );
        assert_eq!(update_error(&Error::ReleaseNotFound), UpdateError::Network);
        assert_eq!(
            update_error(&Error::TargetsNotFound(vec![
                "linux-aarch64-deb".into(),
                "linux-aarch64".into()
            ])),
            UpdateError::NoBuild
        );
        assert_eq!(
            update_error(&Error::AuthenticationFailed),
            UpdateError::PermissionDenied
        );
        assert_eq!(
            update_error(&Error::PackageInstallFailed),
            UpdateError::PermissionDenied
        );
        assert_eq!(
            update_error(&Error::Io(std::io::Error::from(
                ErrorKind::PermissionDenied
            ))),
            UpdateError::PermissionDenied
        );
        assert_eq!(
            update_error(&Error::Io(std::io::Error::from(ErrorKind::NotFound))),
            UpdateError::Failed
        );
        assert_eq!(
            update_error(&Error::InvalidUpdaterFormat),
            UpdateError::Failed
        );
    }

    #[test]
    fn the_progress_is_sent_in_steps() {
        assert_eq!(progress_step(None), 256 * 1024);
        assert_eq!(progress_step(Some(1024)), 64 * 1024);
        assert_eq!(
            progress_step(Some(10 * 1024 * 1024)),
            10 * 1024 * 1024 / 100
        );
        assert_eq!(progress_step(Some(500 * 1024 * 1024)), 256 * 1024);
    }
}
