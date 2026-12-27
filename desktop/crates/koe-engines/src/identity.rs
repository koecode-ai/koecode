//! The client identity in the system's secret store ([`KeyringIdentityStore`]), behind `koe-connections`'
//! [`ClientIdentityStore`].
//!
//! - The identity (the certificate and its PKCS#8 key, as the JSON of the file store) is one entry of the store.
//! - An identity left in the old `0600` file of the app's data (`client-identity.json`) moves into the store as it is,
//!   same key and same SPKI, so the paired engines keep accepting it; the file goes once the store holds it.
//! - Only when the system has no store at all does the identity live in a `0600` file inside a `0700` folder of the
//!   app's data (`identity/client-identity.json`), and [`KeyringIdentityStore::status`] says so for the interface.
//!   If a store shows up later, that file moves into it the same way.
//! - Once the store holds the identity, an empty file (`identity/in-secret-store`) says so. With it, a store that is not
//!   there (a Secret Service that has not started) counts as one that refuses, not as a system without a store.
//! - A store that exists but refuses (locked and the prompt cancelled, access denied) is an error: a new identity is
//!   never made in place of one that cannot be read, since every paired engine knows this one.
//! - A store that answers and no longer has the marked entry is an error too ([`IdentityState::Lost`]): it may be another
//!   keyring, or one reset or restored from a copy, and come back. For whoever deleted the entry, or cannot get it back,
//!   the interface offers another identity ([`KeyringIdentityStore::replace_lost`]), and the engines are paired again.
//!
//! Nothing here logs: the key never leaves the store and this module.

use std::fs;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use koe_connections::identity::{device_name, FileIdentityStore, IDENTITY_FILE};
use koe_connections::{ClientIdentity, ClientIdentityStore, IdentityError};
use serde::{Deserialize, Serialize};

use crate::secrets::{SecretError, SecretSlot, SystemSecret};

/// The store's service for the installed app. Debug builds use [`DEV_SERVICE`], so developing never touches the
/// installed app's entry; `KOECODE_KEYRING_SERVICE` names another one (tests, development).
pub const SERVICE: &str = "koecode-desktop";
/// The service of debug builds.
pub const DEV_SERVICE: &str = "koecode-desktop-dev";
/// The account of the entry within its service.
pub const ACCOUNT: &str = "client-identity";
/// The variable that names the store's service.
pub const SERVICE_ENV: &str = "KOECODE_KEYRING_SERVICE";
/// The variable that names the folder of the identity's files (the old file and the fallback), instead of the app's
/// data.
pub const DIR_ENV: &str = "KOECODE_IDENTITY_DIR";
/// The folder of the fallback file, inside the app's data.
pub const FALLBACK_DIR: &str = "identity";
/// The file beside the fallback that says that the system's store holds the identity.
const IN_STORE_FILE: &str = "in-secret-store";

/// The service to use: `KOECODE_KEYRING_SERVICE`, else [`DEV_SERVICE`] in a debug build and [`SERVICE`] otherwise.
pub fn service_name() -> String {
    match std::env::var(SERVICE_ENV) {
        Ok(s) if !s.trim().is_empty() => s,
        _ if cfg!(debug_assertions) => DEV_SERVICE.to_owned(),
        _ => SERVICE.to_owned(),
    }
}

/// Where the identity is kept, as the interface shows it.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum IdentityStorage {
    /// The system's secret store.
    Keyring,
    /// The fallback file: the system has no secret store.
    File,
}

/// Whether the identity can be used.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum IdentityState {
    /// There is one and it reads.
    Ready,
    /// There is none yet (it is made on the first pairing).
    None,
    /// The store refuses to be read. The remote engines stay disconnected until it reads again.
    Unreadable,
    /// The store answers and no longer has it. The remote engines stay disconnected until it is back or the user asks for
    /// another one.
    Lost,
}

/// What the interface needs: where the identity is and whether it reads.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct IdentityStatus {
    pub storage: IdentityStorage,
    pub state: IdentityState,
}

/// The client identity in the system's secret store, with the fallback file and the move from the old file.
pub struct KeyringIdentityStore {
    secret: Arc<dyn SecretSlot>,
    dir: PathBuf,
    device_name: String,
    cached: Mutex<Option<(Arc<ClientIdentity>, IdentityStorage)>>,
}

impl KeyringIdentityStore {
    /// The store over `secret`, with its files in `dir` (the app's data); a new identity is named after `device_name`.
    pub fn new(
        secret: Arc<dyn SecretSlot>,
        dir: impl Into<PathBuf>,
        device_name: impl Into<String>,
    ) -> Self {
        KeyringIdentityStore {
            secret,
            dir: dir.into(),
            device_name: device_name.into(),
            cached: Mutex::new(None),
        }
    }

    /// The app's store: the system's entry [`service_name`]/[`ACCOUNT`], the files in `KOECODE_IDENTITY_DIR` or else
    /// `app_data`, named after this computer.
    pub fn for_app(app_data: &Path) -> Self {
        let dir = match std::env::var_os(DIR_ENV) {
            Some(d) if !d.is_empty() => PathBuf::from(d),
            _ => app_data.to_path_buf(),
        };
        Self::new(
            Arc::new(SystemSecret::new(service_name(), ACCOUNT)),
            dir,
            device_name(),
        )
    }

    /// The old client-identity file, whose identity moves into the store.
    pub fn old_file(&self) -> PathBuf {
        self.dir.join(IDENTITY_FILE)
    }

    /// The fallback file, used only when the system has no store.
    pub fn fallback_file(&self) -> PathBuf {
        self.dir.join(FALLBACK_DIR).join(IDENTITY_FILE)
    }

    fn in_store_file(&self) -> PathBuf {
        self.dir.join(FALLBACK_DIR).join(IN_STORE_FILE)
    }

    /// The store's secret. A store that held the identity and is not there now is unreadable, not missing: another
    /// identity in its place would unpair every engine.
    fn read_secret(&self) -> Result<Option<Vec<u8>>, SecretError> {
        self.secret.read().map_err(|e| self.gone_or_missing(e))
    }

    fn gone_or_missing(&self, e: SecretError) -> SecretError {
        match e {
            SecretError::Unavailable(why) if self.in_store_file().exists() => {
                SecretError::Unreadable(why)
            }
            e => e,
        }
    }

    fn files_hold_one(&self) -> bool {
        self.old_file().exists() || self.fallback_file().exists()
    }

    /// Whether what the store answered (`stored`) means that the identity it held is gone, and no file has one.
    fn is_lost(&self, stored: &Option<Vec<u8>>) -> bool {
        stored.is_none() && self.in_store_file().exists() && !self.files_hold_one()
    }

    /// Another identity in place of the lost one, because the user asked for it: the engines paired with that one are
    /// paired again. An identity that is there, or that a store refuses, stays as it is.
    pub fn replace_lost(&self) -> Result<(), IdentityError> {
        {
            let _cached = self.lock();
            let stored = self.read_secret().map_err(secret_error)?;
            if self.is_lost(&stored) {
                remove(&self.in_store_file())?;
            }
        }
        self.get_or_create().map(|_| ())
    }

    /// The store holds the identity from now on.
    fn mark_in_store(&self) -> Result<(), IdentityError> {
        let mark = self.in_store_file();
        if !mark.exists() {
            koe_platform::create_private_dir(&self.dir.join(FALLBACK_DIR))?;
            koe_platform::write_private_atomic(&mark, b"")?;
        }
        Ok(())
    }

    /// Where the identity is and whether it reads, without creating one.
    pub fn status(&self) -> IdentityStatus {
        if let Some((_, storage)) = self.lock().as_ref() {
            return IdentityStatus {
                storage: *storage,
                state: IdentityState::Ready,
            };
        }
        let files_hold_one = self.files_hold_one();
        match self.read_secret() {
            Ok(found) if self.is_lost(&found) => IdentityStatus {
                storage: IdentityStorage::Keyring,
                state: IdentityState::Lost,
            },
            Ok(found) => IdentityStatus {
                storage: IdentityStorage::Keyring,
                state: if found.is_some() || files_hold_one {
                    IdentityState::Ready
                } else {
                    IdentityState::None
                },
            },
            Err(SecretError::Unavailable(_)) => IdentityStatus {
                storage: IdentityStorage::File,
                state: if files_hold_one {
                    IdentityState::Ready
                } else {
                    IdentityState::None
                },
            },
            Err(SecretError::Unreadable(_)) => IdentityStatus {
                storage: IdentityStorage::Keyring,
                state: IdentityState::Unreadable,
            },
        }
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, Option<(Arc<ClientIdentity>, IdentityStorage)>> {
        self.cached.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// The identity from the store, moving a file's into it, or a new one if there is none anywhere.
    fn in_store(&self, stored: Option<Vec<u8>>) -> Result<ClientIdentity, IdentityError> {
        if let Some(bytes) = stored {
            let identity = ClientIdentity::from_json(&bytes)?;
            self.mark_in_store()?;
            // A file left with this same identity (a move cut short) goes now. Another identity in a file is not this
            // one and is left alone.
            for file in [self.old_file(), self.fallback_file()] {
                if read_file(&file).ok().flatten().as_ref().map(spki) == Some(spki(&identity)) {
                    remove(&file)?;
                }
            }
            return Ok(identity);
        }
        let mut moved = None;
        for file in [self.fallback_file(), self.old_file()] {
            if let Some(identity) = read_file(&file)? {
                moved = Some((identity, file));
                break;
            }
        }
        let identity = match &moved {
            Some((identity, _)) => identity.clone(),
            None => ClientIdentity::generate(&self.device_name)?,
        };
        let encoded = identity.to_json()?;
        self.secret.write(&encoded).map_err(secret_error)?;
        // Read it back before a file goes: the key must never be in neither place.
        if self.secret.read().map_err(secret_error)?.as_deref() != Some(encoded.as_slice()) {
            return Err(IdentityError::Io(std::io::Error::other(
                "the system's secret store did not keep the client identity",
            )));
        }
        self.mark_in_store()?;
        for file in [self.fallback_file(), self.old_file()] {
            remove(&file)?;
        }
        Ok(identity)
    }

    /// The identity from the fallback file, moving the old file there first.
    fn in_fallback_file(&self) -> Result<Arc<ClientIdentity>, IdentityError> {
        let fallback = self.fallback_file();
        let dir = fallback.parent().unwrap_or(&self.dir).to_path_buf();
        koe_platform::create_private_dir(&dir)?;
        let old = self.old_file();
        if !fallback.exists() && old.exists() {
            // Same folder tree, so a rename; the file store sets 0600 again on its own writes only.
            fs::rename(&old, &fallback)?;
            koe_platform::set_private(&fallback)?;
        }
        FileIdentityStore::new(fallback, self.device_name.clone()).get_or_create()
    }
}

impl ClientIdentityStore for KeyringIdentityStore {
    fn get_or_create(&self) -> Result<Arc<ClientIdentity>, IdentityError> {
        let mut cached = self.lock();
        if let Some((identity, _)) = cached.as_ref() {
            return Ok(identity.clone());
        }
        let (identity, storage) = match self.read_secret() {
            Ok(stored) if self.is_lost(&stored) => return Err(IdentityError::Lost),
            Ok(stored) => (Arc::new(self.in_store(stored)?), IdentityStorage::Keyring),
            Err(SecretError::Unavailable(_)) => (self.in_fallback_file()?, IdentityStorage::File),
            Err(e @ SecretError::Unreadable(_)) => return Err(secret_error(e)),
        };
        *cached = Some((identity.clone(), storage));
        Ok(identity)
    }

    fn exists(&self) -> bool {
        if self.lock().is_some() || self.files_hold_one() {
            return true;
        }
        match self.read_secret() {
            Ok(found) => found.is_some() || self.is_lost(&found),
            Err(SecretError::Unavailable(_)) => false,
            // It may well be there: never treat an unreadable store as empty.
            Err(SecretError::Unreadable(_)) => true,
        }
    }

    fn delete(&self) -> Result<(), IdentityError> {
        let mut cached = self.lock();
        *cached = None;
        match self.secret.delete().map_err(|e| self.gone_or_missing(e)) {
            Ok(()) | Err(SecretError::Unavailable(_)) => {}
            Err(e) => return Err(secret_error(e)),
        }
        for file in [self.old_file(), self.fallback_file(), self.in_store_file()] {
            remove(&file)?;
        }
        Ok(())
    }
}

fn read_file(path: &Path) -> Result<Option<ClientIdentity>, IdentityError> {
    FileIdentityStore::new(path, "").read()
}

fn spki(identity: &ClientIdentity) -> Option<String> {
    identity.spki_sha256().ok().map(|p| p.to_hex())
}

fn remove(path: &Path) -> Result<(), IdentityError> {
    match fs::remove_file(path) {
        Ok(()) => Ok(()),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(()),
        Err(e) => Err(e.into()),
    }
}

fn secret_error(e: SecretError) -> IdentityError {
    IdentityError::Io(std::io::Error::other(e.to_string()))
}
