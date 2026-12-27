//! The connections against test engines and their edge cases: mutual TLS with the SPKI
//! pinned (ok, a pin that does not match, a TLS failure), the hosts tried in order, the local socket with its extra
//! headers, the engine's close with its code, the requested close, and no retries.

mod support;

use std::collections::BTreeMap;
use std::time::Duration;

use koe_connections::{
    CandidateRoute, CloseReason, ConnectionConfig, Event, NotOpen, PeerCertificatesError, Target,
    Transport,
};
use support::{eventually, free_port, Client, LocalEngine, Script, TlsEngine};

fn tcp(hosts: &[&str], port: u16, pin: &str) -> Target {
    Target::Candidate {
        engine_id: "b".into(),
        route: CandidateRoute::Direct {
            host: hosts.first().copied().unwrap_or_default().into(),
            port,
        },
        spki_sha256: pin.into(),
    }
}

fn closed(event: Event) -> CloseReason {
    match event {
        Event::Closed { reason } => reason,
        other => panic!("expected closed, got {other:?}"),
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_pinned_engine_opens_with_the_client_certificate() {
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &engine.pin()),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    assert_eq!(
        Event::Opened {
            transport: Transport::Tcp,
            host: Some("127.0.0.1".into())
        },
        events.next().await
    );

    // The engine got this app's one client certificate.
    assert_eq!(
        vec![client.client_certificate()],
        engine.seen.lock().unwrap().client_certificates
    );
    // The DER of both certificates.
    let peer = client.connections.peer_certificates("candidate-b").unwrap();
    assert_eq!(engine.certificate.certificate_der, peer.server);
    assert_eq!(client.client_certificate(), peer.client);
    let spki = client.connections.client_identity_spki().unwrap();
    assert_eq!(
        koe_connections::spki::sha256(&peer.client)
            .unwrap()
            .to_hex(),
        spki
    );
    // The forwards' identity: the SHA-256 of the whole certificate, which the engine knows this client by.
    assert_eq!(
        hex::encode(<sha2::Sha256 as sha2::Digest>::digest(&peer.client)),
        client.connections.client_certificate_sha256().unwrap()
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn frames_pass_as_they_are_and_in_order() {
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &engine.pin()),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    let frames: Vec<Vec<u8>> = (0..200u32)
        .map(|i| [i.to_be_bytes().to_vec(), vec![0xC1, 0x00, 0xFF]].concat())
        .collect();
    for frame in &frames {
        client
            .connections
            .send("candidate-b", frame.clone())
            .unwrap();
    }
    for frame in &frames {
        assert_eq!(Event::Frame(frame.clone()), events.next().await);
    }
    assert_eq!(frames, engine.seen.lock().unwrap().frames);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_pin_that_does_not_match_is_refused_before_any_request() {
    let engine = TlsEngine::start(Script::Echo).await;
    let other = support::identity("other").spki_sha256().unwrap().to_hex();
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &other),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    // The presented SPKI is the engine's (it changed: reinstalled, or another engine at that address).
    assert_eq!(
        CloseReason::SpkiMismatch {
            presented: Some(engine.pin())
        },
        closed(events.next().await)
    );
    let seen = engine.seen.lock().unwrap();
    assert_eq!(1, seen.accepted);
    assert_eq!(
        0, seen.upgrades,
        "no HTTP request reached a server that is not the pinned one"
    );
    assert!(seen.headers.is_empty());
    drop(seen);
    assert_eq!(
        Err(NotOpen("candidate-b".into())),
        client.connections.send("candidate-b", vec![1])
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_tls_failure_is_its_own_reason() {
    let engine = TlsEngine::start_tls12_only(Script::Echo).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &engine.pin()),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    let reason = closed(events.next().await);
    assert!(matches!(reason, CloseReason::Tls { .. }), "{reason:?}");
}

#[tokio::test(flavor = "multi_thread")]
async fn no_host_reachable_is_unreachable() {
    let port = free_port().await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    let pin = support::identity("x").spki_sha256().unwrap().to_hex();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], port, &pin),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    let reason = closed(events.next().await);
    assert!(
        matches!(reason, CloseReason::Unreachable { .. }),
        "{reason:?}"
    );
    // The core never retries on its own.
    assert!(events.nothing_for(Duration::from_millis(300)).await);
    assert!(client.connections.engine_ids().is_empty());
}

#[tokio::test(flavor = "multi_thread")]
async fn an_http_refusal_is_rejected_with_its_status() {
    let engine = TlsEngine::start(Script::RefuseUpgrade(503)).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &engine.pin()),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    let reason = closed(events.next().await);
    assert!(
        matches!(
            reason,
            CloseReason::Rejected {
                status: Some(503),
                ..
            }
        ),
        "{reason:?}"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn the_local_socket_carries_the_extra_headers() {
    let dir = tempfile::tempdir().unwrap();
    let engine = LocalEngine::start(dir.path(), Script::Echo).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    let headers = BTreeMap::from([("Koe-Client".to_owned(), "desktop_app".to_owned())]);
    let target = Target::Unix {
        path: engine.path.to_string_lossy().into_owned(),
    };
    client
        .connections
        .open("own", target, headers, sink)
        .unwrap();
    assert_eq!(
        Event::Opened {
            transport: Transport::Unix,
            host: None
        },
        events.next().await
    );
    let request = engine.seen.lock().unwrap().headers[0].clone();
    assert!(
        request.contains(&("koe-client".to_owned(), "desktop_app".to_owned())),
        "{request:?}"
    );
    client
        .connections
        .send("own", vec![0x81, 0xA1, 0x74])
        .unwrap();
    assert_eq!(Event::Frame(vec![0x81, 0xA1, 0x74]), events.next().await);
    // The local connection has no certificates.
    assert_eq!(
        Err(PeerCertificatesError::NotTcp("own".into())),
        client.connections.peer_certificates("own")
    );
    // No identity is needed (nor created) for the local engine.
    assert!(!client.identity_path.exists());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_missing_socket_is_unreachable() {
    let dir = tempfile::tempdir().unwrap();
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    let target = Target::Unix {
        path: dir.path().join("none.sock").to_string_lossy().into_owned(),
    };
    client
        .connections
        .open("own", target, BTreeMap::new(), sink)
        .unwrap();
    let reason = closed(events.next().await);
    assert!(
        matches!(reason, CloseReason::Unreachable { .. }),
        "{reason:?}"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_peer_dropped_on_accept_is_rejected() {
    let dir = tempfile::tempdir().unwrap();
    let engine = LocalEngine::start(dir.path(), Script::DropOnAccept).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    let target = Target::Unix {
        path: engine.path.to_string_lossy().into_owned(),
    };
    client
        .connections
        .open("own", target, BTreeMap::new(), sink)
        .unwrap();
    let reason = closed(events.next().await);
    assert!(
        matches!(reason, CloseReason::Rejected { status: None, .. }),
        "{reason:?}"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn the_engine_close_comes_with_its_code_after_its_last_frames() {
    let frames = vec![vec![1u8], vec![2u8, 2], vec![3u8, 3, 3]];
    let script = Script::SendThenClose {
        frames: frames.clone(),
        code: 4001,
        reason: "going away".into(),
    };
    let engine = TlsEngine::start(script).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &engine.pin()),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    for frame in frames {
        assert_eq!(Event::Frame(frame), events.next().await);
    }
    assert_eq!(
        CloseReason::EngineClosed {
            code: 4001,
            reason: "going away".into()
        },
        closed(events.next().await)
    );
    // Nothing after the close, and no new attempt.
    assert!(events.nothing_for(Duration::from_millis(300)).await);
    assert_eq!(1, engine.seen.lock().unwrap().accepted);
    assert!(client.connections.engine_ids().is_empty());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_connection_that_breaks_is_io_after_its_last_frames() {
    let dir = tempfile::tempdir().unwrap();
    let engine = LocalEngine::start(
        dir.path(),
        Script::SendThenDrop {
            frames: vec![vec![9u8; 1000]],
        },
    )
    .await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    let target = Target::Unix {
        path: engine.path.to_string_lossy().into_owned(),
    };
    client
        .connections
        .open("own", target, BTreeMap::new(), sink)
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    assert_eq!(Event::Frame(vec![9u8; 1000]), events.next().await);
    let reason = closed(events.next().await);
    assert!(matches!(reason, CloseReason::Io { .. }), "{reason:?}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_requested_close_is_said_at_once_and_reaches_the_engine() {
    let engine = TlsEngine::start(Script::Echo).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &engine.pin()),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    assert!(client.connections.close("candidate-b"));
    // `closed` is in the sink before `close` returns.
    assert_eq!(
        Some(Event::Closed {
            reason: CloseReason::Requested
        }),
        events.0.try_recv().ok()
    );
    assert_eq!(
        Err(NotOpen("candidate-b".into())),
        client.connections.send("candidate-b", vec![1])
    );
    assert!(!client.connections.close("candidate-b"));
    let seen = engine.seen.clone();
    eventually(|| seen.lock().unwrap().closes == vec![Some(1000)]).await;
    assert!(events.nothing_for(Duration::from_millis(200)).await);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_close_while_connecting_abandons_the_attempt() {
    let engine = TlsEngine::start(Script::Silent).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], engine.port, &engine.pin()),
            BTreeMap::new(),
            sink,
        )
        .unwrap();
    assert_eq!(
        Err(NotOpen("candidate-b".into())),
        client.connections.send("candidate-b", vec![1]),
        "frames wait for `opened`"
    );
    assert!(client.connections.close("candidate-b"));
    assert_eq!(CloseReason::Requested, closed(events.next().await));
    assert!(events.nothing_for(Duration::from_millis(200)).await);
}

#[tokio::test(flavor = "multi_thread")]
async fn several_engines_at_once_do_not_touch_each_other() {
    let dir = tempfile::tempdir().unwrap();
    let local = LocalEngine::start(dir.path(), Script::Echo).await;
    let remote = TlsEngine::start(Script::SendThenClose {
        frames: vec![],
        code: 1001,
        reason: String::new(),
    })
    .await;
    let client = Client::new();
    let (own_sink, mut own) = Client::sink();
    let (b_sink, mut b) = Client::sink();
    let target = Target::Unix {
        path: local.path.to_string_lossy().into_owned(),
    };
    client
        .connections
        .open("own", target, BTreeMap::new(), own_sink)
        .unwrap();
    client
        .connections
        .open(
            "candidate-b",
            tcp(&["127.0.0.1"], remote.port, &remote.pin()),
            BTreeMap::new(),
            b_sink,
        )
        .unwrap();
    assert!(matches!(
        own.next().await,
        Event::Opened {
            transport: Transport::Unix,
            ..
        }
    ));
    assert!(matches!(
        b.next().await,
        Event::Opened {
            transport: Transport::Tcp,
            ..
        }
    ));
    assert_eq!(
        CloseReason::EngineClosed {
            code: 1001,
            reason: String::new()
        },
        closed(b.next().await)
    );
    // The other engine's connection goes on.
    client.connections.send("own", vec![42]).unwrap();
    assert_eq!(Event::Frame(vec![42]), own.next().await);
    assert_eq!(vec!["own".to_owned()], client.connections.engine_ids());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_silent_open_connection_dies_after_the_idle_time() {
    let dir = tempfile::tempdir().unwrap();
    // The test engine answers pings (tungstenite does), so silence is made by a pinging interval longer than the
    // idle time: no ping goes out, no pong comes back.
    let engine = LocalEngine::start(dir.path(), Script::Echo).await;
    let config = ConnectionConfig {
        ping_interval: Duration::from_secs(60),
        idle_timeout: Duration::from_millis(300),
        ..ConnectionConfig::default()
    };
    let client = Client::with_config(config);
    let (sink, mut events) = Client::sink();
    let target = Target::Unix {
        path: engine.path.to_string_lossy().into_owned(),
    };
    client
        .connections
        .open("own", target, BTreeMap::new(), sink)
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    let reason = closed(events.next().await);
    assert!(matches!(reason, CloseReason::Io { .. }), "{reason:?}");
}

/// More than a socket's buffers hold.
const TOO_MUCH: usize = 16 << 20;

#[tokio::test(flavor = "multi_thread")]
async fn partial_frame_bytes_count_until_the_engine_goes_silent() {
    let engine = TlsEngine::start(Script::SlowFrame).await;
    let client = Client::with_config(ConnectionConfig {
        idle_timeout: Duration::from_millis(300),
        ..ConnectionConfig::default()
    });
    let (sink, mut events) = Client::sink();
    let target = tcp(&["127.0.0.1"], engine.port, &engine.pin());
    client
        .connections
        .open("candidate-b", target, BTreeMap::new(), sink)
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    assert_eq!(Event::Frame((0..8).collect()), events.next().await);
    let reason = closed(events.next().await);
    assert!(matches!(reason, CloseReason::Io { .. }), "{reason:?}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_blocked_write_does_not_hide_that_the_engine_is_gone() {
    let engine = TlsEngine::start(Script::StopsReading { talks: false }).await;
    let client = Client::with_config(ConnectionConfig {
        idle_timeout: Duration::from_millis(300),
        ..ConnectionConfig::default()
    });
    let (sink, mut events) = Client::sink();
    let target = tcp(&["127.0.0.1"], engine.port, &engine.pin());
    client
        .connections
        .open("candidate-b", target, BTreeMap::new(), sink)
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    client
        .connections
        .send("candidate-b", vec![0; TOO_MUCH])
        .unwrap();
    let reason = closed(events.next().await);
    assert!(matches!(reason, CloseReason::Io { .. }), "{reason:?}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_requested_close_ends_a_blocked_write() {
    let engine = TlsEngine::start(Script::StopsReading { talks: true }).await;
    let client = Client::new();
    let (sink, mut events) = Client::sink();
    let target = tcp(&["127.0.0.1"], engine.port, &engine.pin());
    client
        .connections
        .open("candidate-b", target, BTreeMap::new(), sink)
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    client
        .connections
        .send("candidate-b", vec![0; TOO_MUCH])
        .unwrap();
    // The write has begun before the close.
    assert!(events.nothing_for(Duration::from_millis(100)).await);
    assert!(client.connections.close("candidate-b"));
    let seen = engine.seen.clone();
    eventually(|| !seen.lock().unwrap().closes.is_empty()).await;
}

#[tokio::test(flavor = "multi_thread")]
async fn pings_keep_a_quiet_connection_alive() {
    let dir = tempfile::tempdir().unwrap();
    let engine = LocalEngine::start(dir.path(), Script::Echo).await;
    let config = ConnectionConfig {
        ping_interval: Duration::from_millis(50),
        idle_timeout: Duration::from_millis(300),
        ..ConnectionConfig::default()
    };
    let client = Client::with_config(config);
    let (sink, mut events) = Client::sink();
    let target = Target::Unix {
        path: engine.path.to_string_lossy().into_owned(),
    };
    client
        .connections
        .open("own", target, BTreeMap::new(), sink)
        .unwrap();
    assert!(matches!(events.next().await, Event::Opened { .. }));
    assert!(
        events.nothing_for(Duration::from_millis(900)).await,
        "the pongs are traffic"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn invalid_targets_do_not_open() {
    let client = Client::new();
    let open = |target: Target| {
        client
            .connections
            .open("candidate-b", target, BTreeMap::new(), |_| true)
    };
    assert!(open(tcp(&[], 1, &"00".repeat(32))).is_err());
    assert!(open(tcp(&["127.0.0.1"], 0, &"00".repeat(32))).is_err());
    assert!(open(tcp(&["127.0.0.1"], 1, "not a pin")).is_err());
    assert!(open(Target::Unix {
        path: String::new()
    })
    .is_err());
    let bad_header = BTreeMap::from([("bad header".to_owned(), "x".to_owned())]);
    assert!(client
        .connections
        .open(
            "own",
            Target::Unix {
                path: "/tmp/x".into()
            },
            bad_header,
            |_| true
        )
        .is_err());
    assert!(client.connections.engine_ids().is_empty());
}

#[test]
fn the_notices_are_the_documented_json() {
    let opened = Event::Opened {
        transport: Transport::Tcp,
        host: Some("10.0.0.2".into()),
    }
    .notice()
    .unwrap();
    assert_eq!(
        r#"{"type":"opened","transport":"tcp","host":"10.0.0.2"}"#,
        serde_json::to_string(&opened).unwrap()
    );
    let unix = Event::Opened {
        transport: Transport::Unix,
        host: None,
    }
    .notice()
    .unwrap();
    assert_eq!(
        r#"{"type":"opened","transport":"unix"}"#,
        serde_json::to_string(&unix).unwrap()
    );
    let reasons = [
        (
            CloseReason::Unreachable {
                message: "m".into(),
            },
            r#"{"kind":"unreachable","message":"m"}"#,
        ),
        (
            CloseReason::Rejected {
                status: Some(503),
                message: "m".into(),
            },
            r#"{"kind":"rejected","status":503,"message":"m"}"#,
        ),
        (
            CloseReason::SpkiMismatch {
                presented: Some("ab".into()),
            },
            r#"{"kind":"spki_mismatch","presented":"ab"}"#,
        ),
        (
            CloseReason::Tls {
                message: "m".into(),
            },
            r#"{"kind":"tls","message":"m"}"#,
        ),
        (
            CloseReason::EngineClosed {
                code: 4001,
                reason: "r".into(),
            },
            r#"{"kind":"engine_closed","code":4001,"reason":"r"}"#,
        ),
        (CloseReason::Requested, r#"{"kind":"requested"}"#),
        (
            CloseReason::Io {
                message: "m".into(),
            },
            r#"{"kind":"io","message":"m"}"#,
        ),
    ];
    for (reason, json) in reasons {
        let notice = Event::Closed { reason }.notice().unwrap();
        assert_eq!(
            format!(r#"{{"type":"closed","reason":{json}}}"#),
            serde_json::to_string(&notice).unwrap()
        );
    }
    let forward = Event::Opened {
        transport: Transport::Forward,
        host: None,
    }
    .notice()
    .unwrap();
    assert_eq!(
        r#"{"type":"opened","transport":"forward"}"#,
        serde_json::to_string(&forward).unwrap()
    );
    let target: Target = serde_json::from_str(r#"{"kind":"unix","path":"/tmp/k.sock"}"#).unwrap();
    assert_eq!(
        Target::Unix {
            path: "/tmp/k.sock".into()
        },
        target
    );
}
