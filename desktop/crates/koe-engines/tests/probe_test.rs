//! The certificate probe before pairing by PIN: it reads the engine's certificate on first use and never carries
//! anything else.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use koe_connections::ClientIdentity;
use koe_engines::{probe_certificate, ProbeError};
use rustls::pki_types::{CertificateDer, PrivateKeyDer, PrivatePkcs8KeyDer};
use tokio::io::AsyncReadExt as _;
use tokio::net::TcpListener;

/// What the test engine got after its handshake: the application bytes the client sent before closing.
type Received = Arc<Mutex<Vec<Vec<u8>>>>;

/// An engine's TLS listener on 127.0.0.1 with `versions`, presenting `certificate`; it records what each client sent.
async fn tls_engine(
    certificate: &ClientIdentity,
    versions: &[&'static rustls::SupportedProtocolVersion],
) -> (u16, Received) {
    let provider = Arc::new(rustls::crypto::ring::default_provider());
    let config = rustls::ServerConfig::builder_with_provider(provider)
        .with_protocol_versions(versions)
        .expect("versions")
        .with_no_client_auth()
        .with_single_cert(
            vec![CertificateDer::from(certificate.certificate_der.clone())],
            PrivateKeyDer::Pkcs8(PrivatePkcs8KeyDer::from(
                certificate.private_key_pkcs8_der.clone(),
            )),
        )
        .expect("certificate");
    let acceptor = tokio_rustls::TlsAcceptor::from(Arc::new(config));
    let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
    let port = listener.local_addr().expect("address").port();
    let received: Received = Arc::default();
    let log = received.clone();
    tokio::spawn(async move {
        loop {
            let Ok((tcp, _)) = listener.accept().await else {
                return;
            };
            let acceptor = acceptor.clone();
            let log = log.clone();
            tokio::spawn(async move {
                let Ok(mut stream) = acceptor.accept(tcp).await else {
                    return;
                };
                let mut bytes = Vec::new();
                let _ =
                    tokio::time::timeout(Duration::from_secs(5), stream.read_to_end(&mut bytes))
                        .await;
                log.lock().unwrap().push(bytes);
            });
        }
    });
    (port, received)
}

#[tokio::test]
async fn the_probe_returns_the_certificate_the_engine_presents_and_sends_nothing() {
    let engine = ClientIdentity::generate("Sample-Engine").expect("identity");
    let (port, received) = tls_engine(&engine, &[&rustls::version::TLS13]).await;

    let der = probe_certificate("127.0.0.1", port, Duration::from_secs(5))
        .await
        .expect("probe");

    assert_eq!(der, engine.certificate_der);
    // The connection ended without any application data: it was never a WebSocket.
    for _ in 0..50 {
        if !received.lock().unwrap().is_empty() {
            break;
        }
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
    assert_eq!(*received.lock().unwrap(), vec![Vec::<u8>::new()]);
}

#[tokio::test]
async fn nothing_listening_is_unreachable() {
    let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
    let port = listener.local_addr().expect("address").port();
    drop(listener);
    let error = probe_certificate("127.0.0.1", port, Duration::from_secs(5))
        .await
        .unwrap_err();
    assert!(matches!(error, ProbeError::Unreachable { .. }), "{error:?}");
}

#[tokio::test]
async fn a_server_that_never_answers_the_handshake_is_unreachable_in_time() {
    let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
    let port = listener.local_addr().expect("address").port();
    let held = tokio::spawn(async move {
        let mut open = Vec::new();
        while let Ok((tcp, _)) = listener.accept().await {
            open.push(tcp);
        }
    });
    let started = std::time::Instant::now();
    let error = probe_certificate("127.0.0.1", port, Duration::from_millis(300))
        .await
        .unwrap_err();
    assert!(matches!(error, ProbeError::Unreachable { .. }), "{error:?}");
    assert!(started.elapsed() < Duration::from_secs(3));
    held.abort();
}

#[tokio::test]
async fn an_engine_without_tls_1_3_is_a_tls_error() {
    let engine = ClientIdentity::generate("Sample-Engine").expect("identity");
    let (port, _) = tls_engine(&engine, &[&rustls::version::TLS12]).await;
    let error = probe_certificate("127.0.0.1", port, Duration::from_secs(5))
        .await
        .unwrap_err();
    assert!(matches!(error, ProbeError::Tls { .. }), "{error:?}");
}

#[tokio::test]
async fn a_target_that_cannot_be_dialled_is_invalid() {
    for (host, port) in [("", 8765), ("  ", 8765), ("127.0.0.1", 0)] {
        let error = probe_certificate(host, port, Duration::from_secs(1))
            .await
            .unwrap_err();
        assert!(
            matches!(error, ProbeError::InvalidTarget { .. }),
            "{host:?}:{port}: {error:?}"
        );
    }
}

#[test]
fn errors_travel_as_kind_and_message() {
    let json = serde_json::to_value(ProbeError::Unreachable {
        message: "10.0.0.7:8765: refused".into(),
    })
    .unwrap();
    assert_eq!(
        json,
        serde_json::json!({ "kind": "unreachable", "message": "10.0.0.7:8765: refused" })
    );
}
