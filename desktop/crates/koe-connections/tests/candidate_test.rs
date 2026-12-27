mod support;

use koe_connections::{CloseReason, Event, Target, Transport};
use support::{Client, Events, Script, TlsEngine};

fn candidate(client: &Client, handle: &str, port: u16, pin: &str, forward: bool) -> Events {
    let route = if forward {
        serde_json::json!({"kind":"forward","port":port})
    } else {
        serde_json::json!({"kind":"direct","host":"127.0.0.1","port":port})
    };
    let target: Target = serde_json::from_value(serde_json::json!({
        "kind":"candidate","engineId":"remote","route":route,"spkiSha256":pin
    }))
    .unwrap();
    let (sink, events) = Client::sink();
    client
        .connections
        .open(handle, target, Default::default(), sink)
        .unwrap();
    events
}

#[tokio::test]
async fn wrong_peer_then_pinned_peer_on_each_route() {
    for forward in [false, true] {
        let client = Client::new();
        let bad = TlsEngine::start(Script::Echo).await;
        let good = TlsEngine::start(Script::Echo).await;
        let c = &client.connections;
        let mut wrong = candidate(&client, "candidate-1", bad.port, &good.pin(), forward);
        assert!(matches!(
            wrong.next().await,
            Event::Closed {
                reason: CloseReason::SpkiMismatch { .. }
            }
        ));
        let claim = br#"{"method":"pairing.claim","token":"synthetic"}"#.to_vec();
        assert!(c.send("candidate-1", claim.clone()).is_err());
        let mut right = candidate(&client, "candidate-2", good.port, &good.pin(), forward);
        let expected = if forward {
            Transport::Forward
        } else {
            Transport::Tcp
        };
        assert!(matches!(right.next().await,Event::Opened{transport,..} if transport==expected));
        let mut other = candidate(&client, "candidate-3", good.port, &good.pin(), !forward);
        assert!(matches!(other.next().await, Event::Opened { .. }));
        assert!(c.close("candidate-3"));
        assert!(!c.close("candidate-3"));
        assert!(c.peer_certificates("candidate-3").is_err());
        assert_eq!(
            c.peer_certificates("candidate-2").unwrap().server,
            good.certificate.certificate_der
        );
        c.send("candidate-2", claim.clone()).unwrap();
        assert_eq!(right.next().await, Event::Frame(claim.clone()));
        {
            let seen = good.seen.lock().unwrap();
            assert_eq!(seen.frames, vec![claim]);
            assert_eq!(seen.client_certificates.len(), 2);
        }
        tokio::time::timeout(std::time::Duration::from_secs(3), async {
            while bad.seen.lock().unwrap().failed_handshakes == 0 {
                tokio::task::yield_now().await;
            }
        })
        .await
        .unwrap();
        let seen = bad.seen.lock().unwrap();
        assert_eq!(seen.accepted, 1);
        assert_eq!(seen.offered_certificates, 0);
        assert_eq!(seen.upgrades, 0);
        assert!(seen.frames.is_empty() && seen.connects.is_empty());
    }
}

#[tokio::test]
async fn only_the_selected_handle_routes_loopback_and_its_forward_is_pinned() {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let client = Client::new();
    let c = &client.connections;
    let engine = TlsEngine::start(Script::Echo).await;
    let bad = TlsEngine::start(Script::Echo).await;
    let tunnels = TlsEngine::start_as(Script::Echo, engine.certificate.clone()).await;
    let mut direct = candidate(&client, "candidate-d", engine.port, &engine.pin(), false);
    let mut forward = candidate(&client, "candidate-f", engine.port, &engine.pin(), true);
    assert!(matches!(direct.next().await, Event::Opened { .. }));
    assert!(matches!(forward.next().await, Event::Opened { .. }));
    assert!(c.dial_tunnel("remote", 80).await.is_err());
    assert_eq!(c.direct_network("candidate-d"), None);
    assert!(c.dial_tunnel("candidate-d", 80).await.is_err());
    assert!(c
        .route_tunnels("different", Some("candidate-d"), None)
        .is_err());
    c.route_tunnels("remote", Some("candidate-f"), None)
        .unwrap();
    assert_eq!(c.direct_network("candidate-f"), None);
    assert!(c.dial_tunnel("remote", 80).await.is_err());
    assert!(c
        .route_tunnels("remote", Some("candidate-d"), None)
        .is_err());
    c.route_tunnels("remote", Some("candidate-f"), Some(bad.port))
        .unwrap();
    assert!(c.dial_tunnel("remote", 80).await.is_err());
    c.route_tunnels("remote", Some("candidate-f"), Some(tunnels.port))
        .unwrap();
    let mut tunnel = c.dial_tunnel("remote", 80).await.unwrap();
    assert!(c.close("candidate-d"));
    tunnel.write_all(b"echo").await.unwrap();
    let mut data = [0; 4];
    tunnel.read_exact(&mut data).await.unwrap();
    assert_eq!(&data, b"echo");
    assert_eq!(bad.seen.lock().unwrap().offered_certificates, 0);
    assert_eq!(tunnels.seen.lock().unwrap().connects.len(), 1);
    assert!(c.close("candidate-f"));
    assert!(tunnel.engine_gone().is_gone());
    let mut direct = candidate(&client, "candidate-new", engine.port, &engine.pin(), false);
    assert!(matches!(direct.next().await, Event::Opened { .. }));
    c.route_tunnels("remote", Some("candidate-new"), None)
        .unwrap();
    assert!(c
        .route_tunnels("remote", Some("candidate-f"), Some(bad.port))
        .is_err());
    c.dial_tunnel("remote", 80).await.unwrap();
    assert_eq!(engine.seen.lock().unwrap().connects.len(), 1);
}

#[tokio::test]
async fn fixed_forward_requires_trust_and_reports_refusal_without_asking_again() {
    let client = Client::new();
    let port = support::free_port().await;
    let target:Target=serde_json::from_value(serde_json::json!({
        "kind":"candidate","engineId":"remote","route":{"kind":"forward","port":port},"spkiSha256":""
    })).unwrap();
    let (sink, _) = Client::sink();
    assert!(matches!(
        client
            .connections
            .open("candidate-invalid", target, Default::default(), sink),
        Err(koe_connections::OpenError::InvalidTarget(_))
    ));
    let mut events = candidate(&client, "candidate-refused", port, &"01".repeat(32), true);
    assert_eq!(events.next().await, Event::ForwardRefused);
    assert!(matches!(
        events.next().await,
        Event::Closed {
            reason: CloseReason::Unreachable { .. }
        }
    ));
}
