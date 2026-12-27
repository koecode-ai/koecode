//! The installation key: one P-256 key per installation of the app, made on first
//! use and kept as PKCS#8 in one entry of the system's secret store ([`SecretSlot`]), apart from the client identity
//! (another entry, another key), so that engines and the service cannot link the two. Its id is the SHA-256 of its
//! SPKI. Every call to the accounts service is signed by it (ASN.1 DER ECDSA P-256 SHA-256).
//!
//! - With no secret store at all there is no key, and no file stands in for it: the key is the account's session.
//! - A store that refuses to be read, or an entry that is not a key, is an error: the key is never replaced then,
//!   since the account knows this one.

use std::sync::Arc;

use ring::rand::SystemRandom;
use ring::signature::{EcdsaKeyPair, KeyPair, ECDSA_P256_SHA256_ASN1_SIGNING};
use sha2::{Digest, Sha256};

use koe_engines::secrets::{SecretError, SecretSlot, SystemSecret};

/// The entry's account within the app's service (`koecode-desktop`, or `koecode-desktop-dev` in a debug build).
pub const ACCOUNT: &str = "installation-key";

/// The DER of a P-256 SubjectPublicKeyInfo up to its 65-byte uncompressed point.
const SPKI_PREFIX: [u8; 26] = [
    0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06, 0x08, 0x2a,
    0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00,
];

/// Why there is no key to sign with.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum KeyError {
    /// The system has no secret store: the app does not sign in.
    #[error("the system has no secret store")]
    NoStore,
    /// The store did not answer (locked, the prompt cancelled, access denied).
    #[error("the system's secret store cannot be read")]
    Unreadable,
    /// The entry holds something that is not a key. It is left as it is.
    #[error("the installation key in the secret store is not a key")]
    Corrupt,
    /// The system's generator failed.
    #[error("the installation key could not be made")]
    Generate,
}

impl From<SecretError> for KeyError {
    fn from(e: SecretError) -> Self {
        match e {
            SecretError::Unavailable(_) => KeyError::NoStore,
            SecretError::Unreadable(_) => KeyError::Unreadable,
        }
    }
}

/// The installation key, loaded from its entry.
pub struct InstallationKey {
    pair: EcdsaKeyPair,
    rng: SystemRandom,
}

impl InstallationKey {
    /// The app's entry: the system's store, under the same service as the client identity.
    pub fn system_slot() -> Arc<dyn SecretSlot> {
        Arc::new(SystemSecret::new(
            koe_engines::identity::service_name(),
            ACCOUNT,
        ))
    }

    /// The key of `slot`, made and stored there when it holds none. A key that was stored is read back before it is
    /// used, so the one in use is always the one kept.
    pub fn load_or_create(slot: &dyn SecretSlot) -> Result<Self, KeyError> {
        let rng = SystemRandom::new();
        if let Some(pkcs8) = slot.read()? {
            return Self::from_pkcs8(&pkcs8, rng);
        }
        let made = EcdsaKeyPair::generate_pkcs8(&ECDSA_P256_SHA256_ASN1_SIGNING, &rng)
            .map_err(|_| KeyError::Generate)?;
        slot.write(made.as_ref())?;
        let kept = slot.read()?.ok_or(KeyError::Unreadable)?;
        Self::from_pkcs8(&kept, rng)
    }

    fn from_pkcs8(pkcs8: &[u8], rng: SystemRandom) -> Result<Self, KeyError> {
        let pair = EcdsaKeyPair::from_pkcs8(&ECDSA_P256_SHA256_ASN1_SIGNING, pkcs8, &rng)
            .map_err(|_| KeyError::Corrupt)?;
        Ok(InstallationKey { pair, rng })
    }

    /// The DER of its SubjectPublicKeyInfo (91 bytes).
    pub fn spki(&self) -> Vec<u8> {
        let mut spki = SPKI_PREFIX.to_vec();
        spki.extend_from_slice(self.pair.public_key().as_ref());
        spki
    }

    /// Its id: the SHA-256 of its SPKI, in lower-case hex.
    pub fn fingerprint(&self) -> String {
        hex::encode(Sha256::digest(self.spki()))
    }

    /// The ASN.1 DER ECDSA P-256 signature over the SHA-256 of `message`.
    pub fn sign(&self, message: &[u8]) -> Result<Vec<u8>, KeyError> {
        self.pair
            .sign(&self.rng, message)
            .map(|signature| signature.as_ref().to_vec())
            .map_err(|_| KeyError::Generate)
    }
}
