//! The account record: what the app keeps of its last answer from the accounts
//! service (the address, the proof, the dates, whether the service was reached, and whether «Pro has ended» is
//! pending), as one entry of the system's secret store. The page writes it whole; this only keeps it there.

use std::sync::Arc;

use koe_engines::secrets::{SecretError, SecretSlot, SystemSecret};

/// The entry's account within the app's service.
pub const ACCOUNT: &str = "account";
/// The most bytes it may hold: what one generic credential of Windows' Credential Manager holds.
pub const MAX_RECORD: usize = 2_560;

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum RecordError {
    #[error("the system has no secret store")]
    NoStore,
    #[error("the system's secret store cannot be read")]
    Unreadable,
    #[error("the account record is larger than {MAX_RECORD} bytes")]
    TooLarge,
    #[error("the account record is not text")]
    NotText,
}

impl From<SecretError> for RecordError {
    fn from(e: SecretError) -> Self {
        match e {
            SecretError::Unavailable(_) => RecordError::NoStore,
            SecretError::Unreadable(_) => RecordError::Unreadable,
        }
    }
}

/// The record's entry.
pub struct AccountRecord {
    slot: Arc<dyn SecretSlot>,
}

impl AccountRecord {
    pub fn new(slot: Arc<dyn SecretSlot>) -> Self {
        AccountRecord { slot }
    }

    /// The app's entry, under the same service as the client identity.
    pub fn system() -> Self {
        Self::new(Arc::new(SystemSecret::new(
            koe_engines::identity::service_name(),
            ACCOUNT,
        )))
    }

    /// The record; `None` when there is none.
    pub fn read(&self) -> Result<Option<String>, RecordError> {
        match self.slot.read()? {
            None => Ok(None),
            Some(bytes) => String::from_utf8(bytes)
                .map(Some)
                .map_err(|_| RecordError::NotText),
        }
    }

    /// Keeps `record`, replacing the one before.
    pub fn write(&self, record: &str) -> Result<(), RecordError> {
        if record.len() > MAX_RECORD {
            return Err(RecordError::TooLarge);
        }
        Ok(self.slot.write(record.as_bytes())?)
    }

    /// Forgets it; none is no error.
    pub fn delete(&self) -> Result<(), RecordError> {
        Ok(self.slot.delete()?)
    }
}
