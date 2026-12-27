//! The HTTP client of the model downloads: rustls with ring (as `koe-connections`) and the system's trust store,
//! HTTP/1.1, no compression (the archives are already compressed, and `Range` counts the archive's bytes).

use std::sync::{Arc, OnceLock};
use std::time::Duration;

use rustls_platform_verifier::BuilderVerifierExt;

/// How long connecting may take.
pub const CONNECT_TIMEOUT: Duration = Duration::from_secs(15);
/// How long a read may wait for bytes before the download fails as cut (and resumes on retry). Cancelling never
/// waits for it.
pub const READ_TIMEOUT: Duration = Duration::from_secs(30);

/// The client the model stores share, built by the first download and not before: a system without root certificates
/// has none, and everything but downloading works there. A failure is not kept, so a retry after installing them works.
#[derive(Clone)]
pub struct SharedClient {
    build: fn() -> Result<reqwest::Client, String>,
    client: Arc<OnceLock<reqwest::Client>>,
}

impl SharedClient {
    pub fn new(build: fn() -> Result<reqwest::Client, String>) -> Self {
        Self {
            build,
            client: Arc::default(),
        }
    }

    pub fn get(&self) -> Result<reqwest::Client, String> {
        if let Some(client) = self.client.get() {
            return Ok(client.clone());
        }
        let client = (self.build)()?;
        Ok(self.client.get_or_init(|| client).clone())
    }
}

impl Default for SharedClient {
    fn default() -> Self {
        Self::new(client)
    }
}

/// Fails when the system's trust store cannot be read or, on Linux, is empty.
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
        .connect_timeout(CONNECT_TIMEOUT)
        .read_timeout(READ_TIMEOUT)
        .user_agent(concat!("koecode-desktop/", env!("CARGO_PKG_VERSION")))
        .build()
        .map_err(|e| e.to_string())
}
