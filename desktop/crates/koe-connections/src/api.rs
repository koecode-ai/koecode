//! What the two wrappers of [`Connections`](crate::Connections) (the Tauri plugin and the test bridge) answer, in JSON,
//! so the TS side reads them alike.

use base64::Engine as _;
use serde::{Deserialize, Serialize};

use crate::connection::{NotOpen, OpenError, PeerCertificates, PeerCertificatesError};
use crate::identity::IdentityError;

/// An error of a command: `{ kind, message }`. `kind` is one of `invalid_target`, `bad_header`, `identity`,
/// `identity_lost`, `tls`, `not_open`, `not_tcp`, `bad_request`.
#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq, thiserror::Error)]
#[error("{kind}: {message}")]
pub struct ApiError {
    pub kind: String,
    pub message: String,
}

impl ApiError {
    pub fn new(kind: &str, message: impl std::fmt::Display) -> Self {
        ApiError {
            kind: kind.to_owned(),
            message: message.to_string(),
        }
    }
}

impl From<OpenError> for ApiError {
    fn from(e: OpenError) -> Self {
        let kind = match &e {
            OpenError::InvalidTarget(_) => "invalid_target",
            OpenError::BadHeader(_) => "bad_header",
            OpenError::Identity(e) => identity_kind(e),
            OpenError::Tls(_) => "tls",
        };
        ApiError::new(kind, e)
    }
}

impl From<NotOpen> for ApiError {
    fn from(e: NotOpen) -> Self {
        ApiError::new("not_open", e)
    }
}

impl From<PeerCertificatesError> for ApiError {
    fn from(e: PeerCertificatesError) -> Self {
        match e {
            PeerCertificatesError::NotOpen(e) => e.into(),
            e @ PeerCertificatesError::NotTcp(_) => ApiError::new("not_tcp", e),
        }
    }
}

impl From<IdentityError> for ApiError {
    fn from(e: IdentityError) -> Self {
        ApiError::new(identity_kind(&e), e)
    }
}

fn identity_kind(e: &IdentityError) -> &'static str {
    match e {
        IdentityError::Lost => "identity_lost",
        _ => "identity",
    }
}

/// [`PeerCertificates`] in JSON: base64 (standard, padded) of each DER.
#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
pub struct PeerCertificatesJson {
    pub server: String,
    pub client: String,
}

impl From<PeerCertificates> for PeerCertificatesJson {
    fn from(p: PeerCertificates) -> Self {
        let b64 = base64::engine::general_purpose::STANDARD;
        PeerCertificatesJson {
            server: b64.encode(p.server),
            client: b64.encode(p.client),
        }
    }
}
