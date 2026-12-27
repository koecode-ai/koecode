//! The tunnel dialer: a `CONNECT localhost:<port>` to a remote engine, the way its KoeWire connection goes now (the host
//! that answered, or the tunnels forward and never the KoeWire forward), with the same TLS, client certificate and pin.
//! The engine's refusals come back with their status, and a tunnel learns when its KoeWire connection is gone.

mod support;

use std::collections::BTreeMap;

use koe_connections::{CandidateRoute, Event, Target, Transport, TunnelError};
use support::{identity, Client, Events, LocalEngine, Script, TlsEngine, TunnelAnswer};
use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};

fn remote(hosts: &[&str], port: u16, pin: &str, forward: bool) -> Target {
    Target::Candidate {
        engine_id: "b".into(),
        route: if forward {
            CandidateRoute::Forward { port }
        } else {
            CandidateRoute::Direct {
                host: hosts[0].into(),
                port,
            }
        },
        spki_sha256: pin.into(),
    }
}

fn open(client: &Client, engine: &str, target: Target) -> Events {
    let (sink, events) = Client::sink();
    client
        .connections
        .open(engine, target, BTreeMap::new(), sink)
        .unwrap();
    events
}

/// A KoeWire connection to `engine` over TCP, open.
async fn open_tcp(client: &Client, engine: &TlsEngine) -> Events {
    let mut events = open(
        client,
        "candidate-b",
        remote(&["127.0.0.1"], engine.port, &engine.pin(), false),
    );
    assert_eq!(
        Event::Opened {
            transport: Transport::Tcp,
            host: Some("127.0.0.1".into())
        },
        events.next().await
    );
    client
        .connections
        .route_tunnels("b", Some("candidate-b"), None)
        .unwrap();
    events
}

async fn echo(tunnel: &mut koe_connections::Tunnel, bytes: &[u8]) -> Vec<u8> {
    tunnel.write_all(bytes).await.unwrap();
    tunnel.flush().await.unwrap();
    let mut back = vec![0u8; bytes.len()];
    tunnel.read_exact(&mut back).await.unwrap();
    back
}

#[tokio::test(flavor = "multi_thread")]
async fn over_tcp_a_tunnel_goes_to_the_host_that_answered_with_the_same_tls() {
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    let _events = open_tcp(&client, &engine).await;

    let mut tunnel = client.connections.dial_tunnel("b", 5173).await.unwrap();
    assert_eq!(b"ping".to_vec(), echo(&mut tunnel, b"ping").await);

    let seen = engine.seen.lock().unwrap();
    // Exactly the request of the protocol, always `localhost`.
    assert_eq!(
        vec!["CONNECT localhost:5173 HTTP/1.1".to_owned()],
        seen.connects
    );
    // The KoeWire connection's client certificate, on a TLS connection of its own.
    assert_eq!(
        vec![client.client_certificate()],
        seen.tunnel_client_certificates
    );
    assert_eq!(1, seen.upgrades);
    assert_eq!(2, seen.accepted);
}

#[tokio::test(flavor = "multi_thread")]
async fn the_engines_refusals_come_back_with_their_status() {
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    let mut events = open_tcp(&client, &engine).await;
    for status in [400, 403, 429, 431, 502, 503] {
        engine.answer_tunnels(TunnelAnswer::Status(status));
        assert_eq!(
            TunnelError::Refused { status },
            client.connections.dial_tunnel("b", 3000).await.unwrap_err()
        );
    }
    engine.answer_tunnels(TunnelAnswer::Close);
    assert_eq!(
        TunnelError::NotAllowed,
        client.connections.dial_tunnel("b", 3000).await.unwrap_err()
    );
    // None of it touched the KoeWire connection.
    client
        .connections
        .send("candidate-b", vec![1, 2, 3])
        .unwrap();
    assert_eq!(Event::Frame(vec![1, 2, 3]), events.next().await);
    // And a later tunnel opens again.
    engine.answer_tunnels(TunnelAnswer::Echo);
    let mut tunnel = client.connections.dial_tunnel("b", 3000).await.unwrap();
    assert_eq!(b"ok".to_vec(), echo(&mut tunnel, b"ok").await);
}

#[tokio::test(flavor = "multi_thread")]
async fn an_engine_that_never_answers_the_connect_fails_at_the_connect_time_and_the_koewire_goes_on(
) {
    // The whole dial, the answer to the `CONNECT` included, has the connection's connect time: 10 s by default.
    assert_eq!(
        std::time::Duration::from_secs(10),
        koe_connections::ConnectionConfig::default().connect_timeout
    );
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::with_config(koe_connections::ConnectionConfig {
        connect_timeout: std::time::Duration::from_millis(500),
        ..Default::default()
    });
    let mut events = open_tcp(&client, &engine).await;
    engine.answer_tunnels(TunnelAnswer::Silent);
    let started = std::time::Instant::now();
    let error = client.connections.dial_tunnel("b", 3000).await.unwrap_err();
    assert!(matches!(error, TunnelError::Unreachable(_)), "{error:?}");
    assert!(
        started.elapsed() < std::time::Duration::from_secs(5),
        "{:?}",
        started.elapsed()
    );
    assert_eq!(
        vec!["CONNECT localhost:3000 HTTP/1.1".to_owned()],
        engine.seen.lock().unwrap().connects
    );
    client.connections.send("candidate-b", vec![7]).unwrap();
    assert_eq!(Event::Frame(vec![7]), events.next().await);
}

#[tokio::test(flavor = "multi_thread")]
async fn without_an_open_connection_there_is_no_tunnel() {
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    assert_eq!(
        TunnelError::NotOpen("b".into()),
        client.connections.dial_tunnel("b", 3000).await.unwrap_err()
    );
    let _events = open_tcp(&client, &engine).await;
    assert!(client.connections.close("candidate-b"));
    assert_eq!(
        TunnelError::NotOpen("b".into()),
        client.connections.dial_tunnel("b", 3000).await.unwrap_err()
    );
    // Nothing reached the engine's tunnel.
    assert!(engine.seen.lock().unwrap().connects.is_empty());
}

#[tokio::test(flavor = "multi_thread")]
async fn the_local_engine_has_no_tunnel() {
    let dir = tempfile::tempdir().unwrap();
    let engine = LocalEngine::start(dir.path(), Script::Echo).await;
    let client = Client::new();
    let mut events = open(
        &client,
        "own",
        Target::Unix {
            path: engine.path.to_string_lossy().into_owned(),
        },
    );
    assert!(matches!(events.next().await, Event::Opened { .. }));
    assert_eq!(
        TunnelError::NoRoute("own".into()),
        client
            .connections
            .dial_tunnel("own", 3000)
            .await
            .unwrap_err()
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn through_the_forward_tunnels_go_only_to_the_tunnels_forward() {
    let engine = identity("engine");
    // The KoeWire connection's forward and the tunnels forward: two local ports to the same engine.
    let koewire_forward = TlsEngine::start_as(Script::Echo, engine.clone()).await;
    let tunnels_forward = TlsEngine::start_as(Script::Echo, engine).await;
    let client = Client::new();
    let mut events = open(
        &client,
        "candidate-b",
        remote(&[], koewire_forward.port, &koewire_forward.pin(), true),
    );
    assert_eq!(
        Event::Opened {
            transport: Transport::Forward,
            host: None
        },
        events.next().await
    );

    client
        .connections
        .route_tunnels("b", Some("candidate-b"), None)
        .unwrap();
    // No tunnels forward yet: never the KoeWire connection's.
    assert_eq!(
        TunnelError::NoRoute("b".into()),
        client.connections.dial_tunnel("b", 5173).await.unwrap_err()
    );

    client
        .connections
        .route_tunnels("b", Some("candidate-b"), Some(tunnels_forward.port))
        .unwrap();
    let mut tunnel = client.connections.dial_tunnel("b", 5173).await.unwrap();
    assert_eq!(b"hmr".to_vec(), echo(&mut tunnel, b"hmr").await);
    assert_eq!(
        vec!["CONNECT localhost:5173 HTTP/1.1".to_owned()],
        tunnels_forward.seen.lock().unwrap().connects
    );
    assert_eq!(
        vec![client.client_certificate()],
        tunnels_forward
            .seen
            .lock()
            .unwrap()
            .tunnel_client_certificates
    );
    {
        let koewire = koewire_forward.seen.lock().unwrap();
        assert!(koewire.connects.is_empty());
        assert_eq!(1, koewire.accepted);
    }

    // Cleared again (the forward was released): no route.
    client
        .connections
        .route_tunnels("b", Some("candidate-b"), None)
        .unwrap();
    assert_eq!(
        TunnelError::NoRoute("b".into()),
        client.connections.dial_tunnel("b", 5173).await.unwrap_err()
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_tunnels_forward_to_another_engine_fails_the_pin() {
    let koewire_forward = TlsEngine::start(Script::Echo).await;
    // Something else answers at the tunnels forward's port.
    let impostor = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    let mut events = open(
        &client,
        "candidate-b",
        remote(&[], koewire_forward.port, &koewire_forward.pin(), true),
    );
    assert!(matches!(events.next().await, Event::Opened { .. }));
    client
        .connections
        .route_tunnels("b", Some("candidate-b"), Some(impostor.port))
        .unwrap();
    assert!(matches!(
        client.connections.dial_tunnel("b", 5173).await,
        Err(TunnelError::Unreachable(_))
    ));
    // Nothing was sent to it.
    assert!(impostor.seen.lock().unwrap().connects.is_empty());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_tunnel_learns_when_its_koewire_connection_is_gone() {
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    let _events = open_tcp(&client, &engine).await;
    let tunnel = client.connections.dial_tunnel("b", 5173).await.unwrap();
    let mut gone = tunnel.engine_gone();
    assert!(!gone.is_gone());

    assert!(client.connections.close("candidate-b"));
    tokio::time::timeout(std::time::Duration::from_secs(5), gone.wait())
        .await
        .expect("the tunnel learns the end of its connection");
    assert!(tunnel.engine_gone().is_gone());
    // And no new tunnel until a connection is open again.
    assert_eq!(
        TunnelError::NotOpen("b".into()),
        client.connections.dial_tunnel("b", 5173).await.unwrap_err()
    );
    let _events = open_tcp(&client, &engine).await;
    let mut again = client.connections.dial_tunnel("b", 5173).await.unwrap();
    assert!(!again.engine_gone().is_gone());
    assert_eq!(b"back".to_vec(), echo(&mut again, b"back").await);
}

#[tokio::test(flavor = "multi_thread")]
async fn an_engine_that_drops_the_connection_ends_its_tunnels_too() {
    let engine = TlsEngine::start(Script::SendThenDrop { frames: vec![] }).await;
    let client = Client::new();
    let mut events = open(
        &client,
        "candidate-b",
        remote(&["127.0.0.1"], engine.port, &engine.pin(), false),
    );
    assert!(matches!(events.next().await, Event::Opened { .. }));
    // The engine drops the KoeWire connection by itself.
    assert!(matches!(events.next().await, Event::Closed { .. }));
    assert_eq!(
        TunnelError::NotOpen("b".into()),
        client.connections.dial_tunnel("b", 5173).await.unwrap_err()
    );
}
