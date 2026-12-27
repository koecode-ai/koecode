//! The certificate an engine presents, read before pairing by PIN.
//!
//! A client that pairs by PIN does not know the engine's certificate yet: it trusts the one it sees on first use. The
//! connections of `koe-connections` pin the engine's SPKI from the first byte and offer no way around it, on purpose.
//! So the first use is split in two steps, and only the first one is here:
//!
//! 1. [`probe_certificate`]: a TLS 1.3 handshake that accepts whatever certificate the engine presents (the engine still
//!    has to prove it holds that certificate's key: the handshake's signature is checked) and returns its DER. Then the
//!    connection is closed. It never sends a byte of application data and never becomes a WebSocket, so it cannot be
//!    used as a connection to an engine.
//! 2. The pairing itself, in TypeScript, over an ordinary `koe-connections` connection pinned to the SPKI of that
//!    certificate: the one the user compared as a short fingerprint. The PIN exchange then binds the PIN to the
//!    certificates of that pinned connection, and the engine is stored only if they check.
//!
//! Splitting it this way keeps every connection that carries KoeWire pinned from its first byte, without touching the
//! connections crate: a machine in the middle has to show the same key on both connections, and then it is the engine
//! the user compared.

use std::sync::Arc;
use std::time::Duration;

use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::crypto::{CryptoProvider, WebPkiSupportedAlgorithms};
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::{DigitallySignedStruct, SignatureScheme};
use serde::{Deserialize, Serialize};
use tokio::io::AsyncWriteExt as _;
use tokio::time::timeout;

use koe_connections::tls;

/// How long a probe may take, connection and handshake together.
pub const PROBE_TIMEOUT: Duration = Duration::from_secs(10);

/// Why a probe got no certificate: `{ kind, message }`, as the commands of `koe-connections` fail.
#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq, thiserror::Error)]
#[serde(
    tag = "kind",
    rename_all = "snake_case",
    rename_all_fields = "camelCase"
)]
pub enum ProbeError {
    /// A host or port that cannot be dialled (empty, port 0, a name TLS does not take).
    #[error("invalid target: {message}")]
    InvalidTarget { message: String },
    /// Nothing answered: no route, connection refused, or no answer in time.
    #[error("unreachable: {message}")]
    Unreachable { message: String },
    /// Something answered but the TLS 1.3 handshake failed (not an engine, an older TLS, a bad signature).
    #[error("TLS: {message}")]
    Tls { message: String },
}

/// Accepts the certificate the server presents, whatever it is; the handshake's signature is still checked with that
/// certificate's key, so the server holds it.
#[derive(Debug)]
struct FirstUseVerifier {
    algorithms: WebPkiSupportedAlgorithms,
}

impl ServerCertVerifier for FirstUseVerifier {
    fn verify_server_cert(
        &self,
        _end_entity: &CertificateDer<'_>,
        _intermediates: &[CertificateDer<'_>],
        _server_name: &ServerName<'_>,
        _ocsp_response: &[u8],
        _now: UnixTime,
    ) -> Result<ServerCertVerified, rustls::Error> {
        Ok(ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        _message: &[u8],
        _cert: &CertificateDer<'_>,
        _dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        // Never reached: the configuration only offers TLS 1.3.
        Err(rustls::Error::PeerIncompatible(
            rustls::PeerIncompatible::Tls12NotOffered,
        ))
    }

    fn verify_tls13_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        rustls::crypto::verify_tls13_signature(message, cert, dss, &self.algorithms)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.algorithms.supported_schemes()
    }
}

fn first_use_config(
    provider: Arc<CryptoProvider>,
) -> Result<Arc<rustls::ClientConfig>, ProbeError> {
    let verifier = Arc::new(FirstUseVerifier {
        algorithms: provider.signature_verification_algorithms,
    });
    let mut config = rustls::ClientConfig::builder_with_provider(provider)
        .with_protocol_versions(&[&rustls::version::TLS13])
        .map_err(|e| ProbeError::Tls {
            message: e.to_string(),
        })?
        .dangerous()
        .with_custom_certificate_verifier(verifier)
        // No client certificate: the probe proves nothing about this client, and the engine only asks for one.
        .with_no_client_auth();
    config.resumption = rustls::client::Resumption::disabled();
    Ok(Arc::new(config))
}

fn endpoint(host: &str, port: u16) -> String {
    if host.contains(':') && !host.starts_with('[') {
        format!("[{host}]:{port}")
    } else {
        format!("{host}:{port}")
    }
}

/// The DER of the leaf certificate the engine at `host`:`port` presents in a TLS 1.3 handshake, within `limit`. The
/// connection is closed before this returns.
pub async fn probe_certificate(
    host: &str,
    port: u16,
    limit: Duration,
) -> Result<Vec<u8>, ProbeError> {
    let host = host.trim();
    if host.is_empty() {
        return Err(ProbeError::InvalidTarget {
            message: "no host".into(),
        });
    }
    if port == 0 {
        return Err(ProbeError::InvalidTarget {
            message: "port 0".into(),
        });
    }
    let name = tls::server_name(host).map_err(|e| ProbeError::InvalidTarget {
        message: e.to_string(),
    })?;
    let config = first_use_config(tls::provider())?;
    let address = endpoint(host, port);
    let handshake = async {
        let tcp = tokio::net::TcpStream::connect(&address)
            .await
            .map_err(|e| ProbeError::Unreachable {
                message: format!("{address}: {e}"),
            })?;
        let _ = tcp.set_nodelay(true);
        let connector = tokio_rustls::TlsConnector::from(config);
        let mut stream = connector
            .connect(name, tcp)
            .await
            .map_err(|e| ProbeError::Tls {
                message: format!("{address}: {e}"),
            })?;
        // The handshake is complete: the engine signed it with the key of the certificate it showed.
        let presented = stream
            .get_ref()
            .1
            .peer_certificates()
            .and_then(|c| c.first())
            .map(|c| c.to_vec());
        let _ = timeout(Duration::from_secs(1), stream.shutdown()).await;
        Ok::<_, ProbeError>(presented)
    };
    let presented = match timeout(limit, handshake).await {
        Ok(result) => result?,
        Err(_) => {
            return Err(ProbeError::Unreachable {
                message: format!("no TLS handshake with {address} in {limit:?}"),
            })
        }
    };
    presented.ok_or_else(|| ProbeError::Tls {
        message: format!("{address}: no certificate presented"),
    })
}
