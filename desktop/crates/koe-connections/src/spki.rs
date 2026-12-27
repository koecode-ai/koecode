//! The SHA-256 of a certificate's SubjectPublicKeyInfo: the pin of a remote engine (from the pairing link's `fp`, or
//! from the certificate received while pairing). Engines' certificates are self-signed and their names change between
//! LAN and Tailscale, so the pin is the whole check. Translation of Android's `tls/Spki.kt`.

use base64::Engine as _;
use sha2::{Digest, Sha256};

/// Length of a pin, in bytes.
pub const PIN_BYTES: usize = 32;

/// A certificate that cannot be read as X.509 DER.
#[derive(Debug, thiserror::Error)]
#[error("not an X.509 certificate: {0}")]
pub struct BadCertificate(String);

/// The SubjectPublicKeyInfo of a DER certificate, as it is encoded in it.
pub fn public_key_info(certificate_der: &[u8]) -> Result<Vec<u8>, BadCertificate> {
    let (_, cert) = x509_parser::parse_x509_certificate(certificate_der)
        .map_err(|e| BadCertificate(e.to_string()))?;
    Ok(cert.tbs_certificate.subject_pki.raw.to_vec())
}

/// The pin of a DER certificate: the SHA-256 of its SubjectPublicKeyInfo.
pub fn sha256(certificate_der: &[u8]) -> Result<Pin, BadCertificate> {
    let spki = public_key_info(certificate_der)?;
    Ok(Pin(Sha256::digest(&spki).into()))
}

/// An SPKI pin: always [`PIN_BYTES`] bytes.
#[derive(Clone, Copy, PartialEq, Eq, Hash)]
pub struct Pin([u8; PIN_BYTES]);

/// A pin that does not have [`PIN_BYTES`] bytes.
#[derive(Debug, thiserror::Error, PartialEq, Eq)]
#[error("an SPKI pin has {PIN_BYTES} bytes, not {0}")]
pub struct BadPinLength(pub usize);

impl Pin {
    /// A pin from its bytes; an error when they are not [`PIN_BYTES`] (Android's `ServerTrustPolicy.Pinned` check).
    pub fn new(bytes: &[u8]) -> Result<Self, BadPinLength> {
        <[u8; PIN_BYTES]>::try_from(bytes)
            .map(Pin)
            .map_err(|_| BadPinLength(bytes.len()))
    }

    /// Reads a pin written as 64 hex digits (how the registry stores it) or as base64 / base64url of 32 bytes, with
    /// or without padding (the pairing link's `fp`); `None` when it is neither.
    pub fn parse(text: &str) -> Option<Self> {
        let s = text.trim();
        if s.len() == PIN_BYTES * 2 && s.bytes().all(|b| b.is_ascii_hexdigit()) {
            return hex::decode(s).ok().and_then(|b| Pin::new(&b).ok());
        }
        let normalized: String = s.replace('+', "-").replace('/', "_");
        let bytes = base64::engine::general_purpose::URL_SAFE_NO_PAD
            .decode(normalized.trim_end_matches('='))
            .ok()?;
        Pin::new(&bytes).ok()
    }

    pub fn as_bytes(&self) -> &[u8; PIN_BYTES] {
        &self.0
    }

    /// Lower-case hex, the form the UI and the registry use.
    pub fn to_hex(&self) -> String {
        hex::encode(self.0)
    }

    /// Whether `certificate_der`'s SPKI is this pin (in constant time); false when it is not a certificate.
    pub fn matches(&self, certificate_der: &[u8]) -> bool {
        match sha256(certificate_der) {
            Ok(other) => constant_time_eq(&self.0, &other.0),
            Err(_) => false,
        }
    }

    /// The short fingerprint shown to compare with the engine's while pairing by PIN: the first 8 bytes of the pin,
    /// upper-case hex in groups of four (`1A2B 3C4D 5E6F 7A8B`).
    pub fn short_fingerprint(&self) -> String {
        let hex = hex::encode_upper(&self.0[..8]);
        hex.as_bytes()
            .chunks(4)
            .map(|c| std::str::from_utf8(c).unwrap_or_default())
            .collect::<Vec<_>>()
            .join(" ")
    }
}

impl std::fmt::Debug for Pin {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "Pin({})", self.to_hex())
    }
}

fn constant_time_eq(a: &[u8], b: &[u8]) -> bool {
    a.len() == b.len() && a.iter().zip(b).fold(0u8, |acc, (x, y)| acc | (x ^ y)) == 0
}
