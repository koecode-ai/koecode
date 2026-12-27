//! The one way to the accounts service: a `POST` to one of the app's calls, with
//! the four headers of its signature, to the build's [`Service`] only. The page builds and signs the request; the door
//! decides where it may go. Bodies and headers are never logged.

use std::sync::Arc;
use std::time::Duration;

use rustls_platform_verifier::BuilderVerifierExt;
use serde::Serialize;

use crate::service::{Service, ServiceError};

/// The only headers a request may carry besides its content type: those of a signed request (`assets/signed`).
pub const SIGNATURE_HEADERS: [&str; 4] = [
    "KoeCode-Identity",
    "KoeCode-Timestamp",
    "KoeCode-Nonce",
    "KoeCode-Signature",
];

/// How long a call may take, connecting included.
const TIMEOUT: Duration = Duration::from_secs(20);

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error, Serialize)]
#[serde(tag = "kind", content = "message", rename_all = "snake_case")]
pub enum DoorError {
    /// Not a call the door takes: another path, or a header that is not the signature's.
    #[error("refused: {0}")]
    Refused(String),
    /// The service did not answer (no network, a timeout, the service down).
    #[error("the accounts service cannot be reached")]
    Unreachable,
}

impl From<ServiceError> for DoorError {
    fn from(e: ServiceError) -> Self {
        DoorError::Refused(e.to_string())
    }
}

/// What the service answered.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct DoorResponse {
    pub status: u16,
    pub body: String,
    /// `Retry-After`, in seconds, when the service gave one.
    pub retry_after: Option<u64>,
}

pub struct Door {
    service: Service,
    client: reqwest::Client,
}

impl Door {
    pub fn new(service: Service) -> Result<Self, String> {
        Ok(Door {
            service,
            client: client()?,
        })
    }

    pub fn service(&self) -> &Service {
        &self.service
    }

    /// Sends `body` (JSON, or empty) to the app's call `path` with the signature's `headers`.
    pub async fn post(
        &self,
        path: &str,
        headers: &[(String, String)],
        body: String,
    ) -> Result<DoorResponse, DoorError> {
        let url = self.service.url(path)?;
        let mut request = self.client.post(url);
        for (name, value) in headers {
            if !SIGNATURE_HEADERS
                .iter()
                .any(|allowed| allowed.eq_ignore_ascii_case(name))
            {
                return Err(DoorError::Refused(format!("header {name}")));
            }
            request = request.header(name.as_str(), value.as_str());
        }
        if !body.is_empty() {
            request = request.header("Content-Type", "application/json");
        }
        let response = request
            .body(body)
            .send()
            .await
            .map_err(|_| DoorError::Unreachable)?;
        let status = response.status().as_u16();
        let retry_after = response
            .headers()
            .get("Retry-After")
            .and_then(|v| v.to_str().ok())
            .and_then(|v| v.trim().parse().ok());
        let body = response.text().await.map_err(|_| DoorError::Unreachable)?;
        Ok(DoorResponse {
            status,
            body,
            retry_after,
        })
    }
}

/// rustls with ring and the system's trust store, as the app's other HTTP client (koe-voice's downloads); no
/// redirect is followed, so a call never ends anywhere but the service.
fn client() -> Result<reqwest::Client, String> {
    let provider = Arc::new(rustls::crypto::ring::default_provider());
    let tls = rustls::ClientConfig::builder_with_provider(provider)
        .with_safe_default_protocol_versions()
        .map_err(|e| e.to_string())?
        .with_platform_verifier()
        .map_err(|e| e.to_string())?
        .with_no_client_auth();
    reqwest::Client::builder()
        .tls_backend_preconfigured(tls)
        .redirect(reqwest::redirect::Policy::none())
        .timeout(TIMEOUT)
        .user_agent(concat!("koecode-desktop/", env!("CARGO_PKG_VERSION")))
        .build()
        .map_err(|e| e.to_string())
}
