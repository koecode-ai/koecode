//! The client's TLS identity: a P-256 key and its self-signed certificate, **one for every remote engine** (as
//! `CertificateService` on iOS and `ClientIdentity` on Android). An engine knows a device by the exact DER bytes of its
//! certificate, so the identity is never regenerated while any engine is paired.
//!
//! Where it lives is a [`ClientIdentityStore`]. [`FileIdentityStore`] keeps it in a `0600` file in the app's data;
//! `koe-engines` has the one of the system's secret store, which the app picks in `src-tauri/src/lib.rs`
//! (`koe_connections::init_with`).

use std::fs;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use base64::Engine as _;
use serde::{Deserialize, Serialize};

use crate::spki::{self, Pin};

/// Identity values shared by every implementation, copied from iOS.
pub mod defaults {
    /// iOS uses `KoeCode-<device name>` for the certificate's CN.
    pub fn common_name(device_name: &str) -> String {
        format!("KoeCode-{device_name}")
    }

    /// Ten years, as `CertificateService.createSelfSignedCertificate` (365-day years).
    pub const VALIDITY_DAYS: i64 = 365 * 10;
}

/// A client identity: the certificate (DER) and its private key (PKCS#8 DER).
///
/// Every store keeps it as the same JSON ([`to_json`](Self::to_json), [`from_json`](Self::from_json)).
#[derive(Clone)]
pub struct ClientIdentity {
    pub certificate_der: Vec<u8>,
    pub private_key_pkcs8_der: Vec<u8>,
}

impl std::fmt::Debug for ClientIdentity {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("ClientIdentity")
            .field("spki_sha256", &self.spki_sha256().ok())
            .finish_non_exhaustive()
    }
}

impl ClientIdentity {
    /// A new identity named after `device_name`: a P-256 key and a self-signed certificate valid for
    /// [`defaults::VALIDITY_DAYS`], with `CN=KoeCode-<device_name>` as subject and issuer.
    pub fn generate(device_name: &str) -> Result<Self, IdentityError> {
        let key = rcgen::KeyPair::generate_for(&rcgen::PKCS_ECDSA_P256_SHA256)
            .map_err(IdentityError::generate)?;
        let mut params = rcgen::CertificateParams::default();
        params.distinguished_name = rcgen::DistinguishedName::new();
        params.distinguished_name.push(
            rcgen::DnType::CommonName,
            defaults::common_name(device_name),
        );
        let now = time::OffsetDateTime::now_utc();
        params.not_before = now;
        params.not_after = now + time::Duration::days(defaults::VALIDITY_DAYS);
        let cert = params.self_signed(&key).map_err(IdentityError::generate)?;
        Ok(ClientIdentity {
            certificate_der: cert.der().to_vec(),
            private_key_pkcs8_der: key.serialize_der(),
        })
    }

    /// The identity as every store keeps it.
    pub fn to_json(&self) -> Result<Vec<u8>, IdentityError> {
        let b64 = base64::engine::general_purpose::STANDARD;
        serde_json::to_vec(&StoredIdentity {
            certificate: b64.encode(&self.certificate_der),
            private_key_pkcs8: b64.encode(&self.private_key_pkcs8_der),
        })
        .map_err(IdentityError::corrupt)
    }

    /// The identity kept as `json`, when its certificate reads.
    pub fn from_json(json: &[u8]) -> Result<Self, IdentityError> {
        let stored: StoredIdentity =
            serde_json::from_slice(json).map_err(IdentityError::corrupt)?;
        let b64 = base64::engine::general_purpose::STANDARD;
        let identity = ClientIdentity {
            certificate_der: b64
                .decode(stored.certificate)
                .map_err(IdentityError::corrupt)?,
            private_key_pkcs8_der: b64
                .decode(stored.private_key_pkcs8)
                .map_err(IdentityError::corrupt)?,
        };
        identity.spki_sha256()?;
        Ok(identity)
    }

    /// The pin of this identity's certificate (what an engine records, and what dedupes the registry).
    pub fn spki_sha256(&self) -> Result<Pin, IdentityError> {
        spki::sha256(&self.certificate_der).map_err(IdentityError::corrupt)
    }

    /// The SHA-256 of this identity's whole certificate (DER), in lower-case hex: the identity the own engine's
    /// forwards know this client by (`remote.forward`'s `identity`), one Tailcat key per certificate.
    pub fn certificate_sha256_hex(&self) -> String {
        use sha2::{Digest, Sha256};
        hex::encode(Sha256::digest(&self.certificate_der))
    }
}

#[derive(Debug, thiserror::Error)]
pub enum IdentityError {
    #[error("cannot create the client identity: {0}")]
    Generate(String),
    #[error("the stored client identity cannot be read: {0}")]
    Corrupt(String),
    /// The secret store answers and no longer has it. Another one unpairs every engine, so only the user asks for it.
    #[error("the client identity is no longer in the system's secret store")]
    Lost,
    #[error("client identity storage: {0}")]
    Io(#[from] std::io::Error),
}

impl IdentityError {
    fn generate(e: impl std::fmt::Display) -> Self {
        IdentityError::Generate(e.to_string())
    }

    fn corrupt(e: impl std::fmt::Display) -> Self {
        IdentityError::Corrupt(e.to_string())
    }
}

/// Where the identity comes from: created on first use, deleted when the last remote engine is unpaired.
pub trait ClientIdentityStore: Send + Sync + 'static {
    /// The identity, created the first time; the same one afterwards.
    fn get_or_create(&self) -> Result<Arc<ClientIdentity>, IdentityError>;

    /// Whether an identity exists already (without creating one).
    fn exists(&self) -> bool;

    /// Deletes the identity. Only when no engine is paired: the engines know it by its certificate.
    fn delete(&self) -> Result<(), IdentityError>;
}

/// The identity in one JSON file readable only by the user (`0600`), written atomically (a temporary file in the same
/// directory, then renamed). The identity read is kept in memory.
pub struct FileIdentityStore {
    path: PathBuf,
    device_name: String,
    cached: Mutex<Option<Arc<ClientIdentity>>>,
}

#[derive(Serialize, Deserialize)]
struct StoredIdentity {
    /// base64 of the certificate's DER.
    certificate: String,
    /// base64 of the private key's PKCS#8 DER.
    private_key_pkcs8: String,
}

/// The file name in the app's data directory.
pub const IDENTITY_FILE: &str = "client-identity.json";

impl FileIdentityStore {
    /// A store at `path`; a new identity is named after `device_name`.
    pub fn new(path: impl Into<PathBuf>, device_name: impl Into<String>) -> Self {
        FileIdentityStore {
            path: path.into(),
            device_name: device_name.into(),
            cached: Mutex::new(None),
        }
    }

    /// The store in `dir` ([`IDENTITY_FILE`]), named after this computer's host name.
    pub fn in_dir(dir: &Path) -> Self {
        Self::new(dir.join(IDENTITY_FILE), device_name())
    }

    pub fn path(&self) -> &Path {
        &self.path
    }

    /// The identity in the file, without creating one; `None` when there is no file.
    pub fn read(&self) -> Result<Option<ClientIdentity>, IdentityError> {
        match fs::read(&self.path) {
            Ok(json) => ClientIdentity::from_json(&json).map(Some),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
            Err(e) => Err(e.into()),
        }
    }
}

impl ClientIdentityStore for FileIdentityStore {
    fn get_or_create(&self) -> Result<Arc<ClientIdentity>, IdentityError> {
        let mut cached = self.cached.lock().unwrap_or_else(|e| e.into_inner());
        if let Some(identity) = cached.as_ref() {
            return Ok(identity.clone());
        }
        let identity = match self.read()? {
            Some(identity) => identity,
            None => {
                let identity = ClientIdentity::generate(&self.device_name)?;
                koe_platform::write_private_atomic(&self.path, &identity.to_json()?)?;
                identity
            }
        };
        let identity = Arc::new(identity);
        *cached = Some(identity.clone());
        Ok(identity)
    }

    fn exists(&self) -> bool {
        self.cached.lock().map(|c| c.is_some()).unwrap_or(false) || self.path.exists()
    }

    fn delete(&self) -> Result<(), IdentityError> {
        let mut cached = self.cached.lock().unwrap_or_else(|e| e.into_inner());
        *cached = None;
        match fs::remove_file(&self.path) {
            Ok(()) => Ok(()),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(()),
            Err(e) => Err(e.into()),
        }
    }
}

/// This computer's name for a new identity's CN: the host name without its domain (`koe-mac.local` → `koe-mac`).
pub fn device_name() -> String {
    let host = gethostname::gethostname().to_string_lossy().into_owned();
    let short = host.split('.').next().unwrap_or_default().trim();
    if short.is_empty() {
        "Desktop".to_owned()
    } else {
        short.to_owned()
    }
}
