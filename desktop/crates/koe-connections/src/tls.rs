//! The TLS of a remote engine's connection (translation of Android's `tls/MutualTls.kt`): TLS 1.3 only, the client
//! identity offered to the engine, and the engine judged by its SPKI pin from the first byte. No chain building, no
//! CA, no host name check (self-signed certificates, hosts that change between LAN and Tailscale): the pin is the
//! check. Every connection gets a fresh configuration without session resumption, so every handshake carries the
//! client certificate.

use std::sync::{Arc, Mutex};

use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::crypto::{CryptoProvider, WebPkiSupportedAlgorithms};
use rustls::pki_types::{CertificateDer, PrivateKeyDer, PrivatePkcs8KeyDer, ServerName, UnixTime};
use rustls::{DigitallySignedStruct, SignatureScheme};

use crate::identity::ClientIdentity;
use crate::spki::{self, Pin};

/// The crypto provider of every connection (ring).
pub fn provider() -> Arc<CryptoProvider> {
    Arc::new(rustls::crypto::ring::default_provider())
}

/// What the verifier saw of the server: its leaf certificate, and whether the pin rejected it.
#[derive(Default, Debug)]
pub struct ServerCapture {
    pub certificate: Option<Vec<u8>>,
    pub rejected: bool,
}

/// Accepts only a server whose leaf certificate's SPKI SHA-256 is the pin, and checks the handshake's signature with
/// that certificate's key. It keeps the certificate it was shown (accepted or not).
#[derive(Debug)]
pub struct PinnedServerVerifier {
    pin: Pin,
    algorithms: WebPkiSupportedAlgorithms,
    capture: Arc<Mutex<ServerCapture>>,
}

impl PinnedServerVerifier {
    pub fn new(pin: Pin, provider: &CryptoProvider) -> Self {
        PinnedServerVerifier {
            pin,
            algorithms: provider.signature_verification_algorithms,
            capture: Arc::new(Mutex::new(ServerCapture::default())),
        }
    }

    pub fn capture(&self) -> Arc<Mutex<ServerCapture>> {
        self.capture.clone()
    }
}

impl ServerCertVerifier for PinnedServerVerifier {
    fn verify_server_cert(
        &self,
        end_entity: &CertificateDer<'_>,
        _intermediates: &[CertificateDer<'_>],
        _server_name: &ServerName<'_>,
        _ocsp_response: &[u8],
        _now: UnixTime,
    ) -> Result<ServerCertVerified, rustls::Error> {
        let mut capture = self.capture.lock().unwrap_or_else(|e| e.into_inner());
        capture.certificate = Some(end_entity.to_vec());
        if self.pin.matches(end_entity) {
            Ok(ServerCertVerified::assertion())
        } else {
            capture.rejected = true;
            Err(rustls::Error::InvalidCertificate(
                rustls::CertificateError::ApplicationVerificationFailure,
            ))
        }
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

/// The TLS of one connection attempt: its configuration and what its verifier captures.
pub struct TlsAttempt {
    pub config: Arc<rustls::ClientConfig>,
    pub capture: Arc<Mutex<ServerCapture>>,
}

/// A configuration that cannot be built (a client key the provider does not take).
#[derive(Debug, thiserror::Error)]
#[error("TLS configuration: {0}")]
pub struct TlsConfigError(pub String);

/// Builds the TLS of one connection attempt to an engine pinned at `pin`, as `identity`.
pub fn new_attempt(identity: &ClientIdentity, pin: Pin) -> Result<TlsAttempt, TlsConfigError> {
    let provider = provider();
    let verifier = Arc::new(PinnedServerVerifier::new(pin, &provider));
    let capture = verifier.capture();
    let key = PrivateKeyDer::Pkcs8(PrivatePkcs8KeyDer::from(
        identity.private_key_pkcs8_der.clone(),
    ));
    let mut config = rustls::ClientConfig::builder_with_provider(provider)
        .with_protocol_versions(&[&rustls::version::TLS13])
        .map_err(|e| TlsConfigError(e.to_string()))?
        .dangerous()
        .with_custom_certificate_verifier(verifier)
        .with_client_auth_cert(
            vec![CertificateDer::from(identity.certificate_der.clone())],
            key,
        )
        .map_err(|e| TlsConfigError(e.to_string()))?;
    config.resumption = rustls::client::Resumption::disabled();
    config.alpn_protocols = vec![b"http/1.1".to_vec()];
    Ok(TlsAttempt {
        config: Arc::new(config),
        capture,
    })
}

/// The server name of `host` for the handshake: an IP literal (with or without brackets) or a DNS name. The verifier
/// ignores it; a DNS name is sent as SNI.
pub fn server_name(host: &str) -> Result<ServerName<'static>, TlsConfigError> {
    let bare = host.trim_start_matches('[').trim_end_matches(']');
    if let Ok(ip) = bare.parse::<std::net::IpAddr>() {
        return Ok(ServerName::IpAddress(ip.into()));
    }
    ServerName::try_from(bare.to_owned()).map_err(|e| TlsConfigError(format!("{host}: {e}")))
}

/// The pin of a DER certificate, for the TLS facts of a connection.
pub fn pin_of(certificate_der: &[u8]) -> Option<Pin> {
    spki::sha256(certificate_der).ok()
}
