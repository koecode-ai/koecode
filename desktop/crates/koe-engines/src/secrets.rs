//! One secret in the system's secret store: the keychain on macOS, Secret Service on Linux, the Credential Manager on
//! Windows.
//!
//! [`SecretSlot`] is the seam: [`SystemSecret`] is the real store, and [`MemorySecret`] the double of the tests,
//! which can also play a store that does not exist or that refuses to be read.

use std::sync::{Arc, Mutex};

/// Why the store did not answer.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum SecretError {
    /// The system has no secret store (no Secret Service on the session bus, no keychain). Only then does the
    /// identity fall back to a file.
    #[error("the system's secret store is not available: {0}")]
    Unavailable(String),
    /// The store exists but did not answer: locked and the user cancelled the prompt, access denied, or another
    /// error. The identity is then unreadable, never replaced.
    #[error("the system's secret store cannot be read: {0}")]
    Unreadable(String),
}

/// One entry of a secret store.
pub trait SecretSlot: Send + Sync + 'static {
    /// The secret, or `None` if there is no entry.
    fn read(&self) -> Result<Option<Vec<u8>>, SecretError>;
    /// Stores the secret, replacing any earlier one.
    fn write(&self, secret: &[u8]) -> Result<(), SecretError>;
    /// Deletes the entry; no entry is no error.
    fn delete(&self) -> Result<(), SecretError>;
}

/// The entry `(service, account)` of the system's store. The store is opened on each use, so a Secret Service that
/// starts after the app is found on the next try.
pub struct SystemSecret {
    service: String,
    account: String,
}

impl SystemSecret {
    pub fn new(service: impl Into<String>, account: impl Into<String>) -> Self {
        SystemSecret {
            service: service.into(),
            account: account.into(),
        }
    }

    pub fn service(&self) -> &str {
        &self.service
    }

    fn entry(&self) -> Result<keyring_core::Entry, SecretError> {
        let store = system_store()?;
        store
            .build(&self.service, &self.account, None)
            .map_err(unreadable)
    }
}

impl SecretSlot for SystemSecret {
    fn read(&self) -> Result<Option<Vec<u8>>, SecretError> {
        match self.entry()?.get_secret() {
            Ok(secret) => Ok(Some(secret)),
            Err(keyring_core::Error::NoEntry) => Ok(None),
            Err(e) => Err(unreadable(e)),
        }
    }

    fn write(&self, secret: &[u8]) -> Result<(), SecretError> {
        self.entry()?.set_secret(secret).map_err(unreadable)
    }

    fn delete(&self) -> Result<(), SecretError> {
        match self.entry()?.delete_credential() {
            Ok(()) | Err(keyring_core::Error::NoEntry) => Ok(()),
            Err(e) => Err(unreadable(e)),
        }
    }
}

type Store = Arc<keyring_core::CredentialStore>;

/// The system's store. Failing to open it means there is none (on Linux: no Secret Service on the session bus).
#[cfg(target_os = "linux")]
fn system_store() -> Result<Store, SecretError> {
    zbus_secret_service_keyring_store::Store::new()
        .map(|s| s as Store)
        .map_err(|e| SecretError::Unavailable(e.to_string()))
}

#[cfg(target_os = "macos")]
fn system_store() -> Result<Store, SecretError> {
    apple_native_keyring_store::keychain::Store::new()
        .map(|s| s as Store)
        .map_err(|e| SecretError::Unavailable(e.to_string()))
}

#[cfg(windows)]
fn system_store() -> Result<Store, SecretError> {
    windows_native_keyring_store::Store::new()
        .map(|s| s as Store)
        .map_err(|e| SecretError::Unavailable(e.to_string()))
}

#[cfg(not(any(target_os = "linux", target_os = "macos", windows)))]
fn system_store() -> Result<Store, SecretError> {
    Err(SecretError::Unavailable(
        "no secret store on this system".to_owned(),
    ))
}

fn unreadable(e: keyring_core::Error) -> SecretError {
    SecretError::Unreadable(e.to_string())
}

/// How a [`MemorySecret`] behaves.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum MemoryMode {
    /// A working store.
    Working,
    /// A system without a store: every call is [`SecretError::Unavailable`].
    Unavailable,
    /// A store that refuses (locked, cancelled): every call is [`SecretError::Unreadable`].
    Unreadable,
}

/// A store in memory, for tests. Its mode can change while it is used.
pub struct MemorySecret {
    state: Mutex<(MemoryMode, Option<Vec<u8>>)>,
}

impl MemorySecret {
    pub fn new(mode: MemoryMode) -> Arc<Self> {
        Arc::new(MemorySecret {
            state: Mutex::new((mode, None)),
        })
    }

    pub fn set_mode(&self, mode: MemoryMode) {
        self.lock().0 = mode;
    }

    /// The stored secret, whatever the mode.
    pub fn stored(&self) -> Option<Vec<u8>> {
        self.lock().1.clone()
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, (MemoryMode, Option<Vec<u8>>)> {
        self.state.lock().unwrap_or_else(|e| e.into_inner())
    }

    fn check(mode: &MemoryMode) -> Result<(), SecretError> {
        match mode {
            MemoryMode::Working => Ok(()),
            MemoryMode::Unavailable => Err(SecretError::Unavailable("no store (test)".to_owned())),
            MemoryMode::Unreadable => Err(SecretError::Unreadable("locked (test)".to_owned())),
        }
    }
}

impl SecretSlot for MemorySecret {
    fn read(&self) -> Result<Option<Vec<u8>>, SecretError> {
        let state = self.lock();
        Self::check(&state.0)?;
        Ok(state.1.clone())
    }

    fn write(&self, secret: &[u8]) -> Result<(), SecretError> {
        let mut state = self.lock();
        Self::check(&state.0)?;
        state.1 = Some(secret.to_vec());
        Ok(())
    }

    fn delete(&self) -> Result<(), SecretError> {
        let mut state = self.lock();
        Self::check(&state.0)?;
        state.1 = None;
        Ok(())
    }
}
