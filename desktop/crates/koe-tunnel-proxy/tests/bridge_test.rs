//! The test bridge `koe-conn-bridge`, run as the process the Node tests start: the same API as the Tauri plugin over
//! stdio (length-prefixed frames and JSON control).

// The test engines of koe-connections.
#[path = "../../koe-connections/tests/support/mod.rs"]
mod support;

use std::process::Stdio;
use std::time::Duration;

use koe_connections::bridge::Message;
use serde_json::{json, Value};
use support::{LocalEngine, Script, TlsEngine};
use tokio::io::AsyncWriteExt as _;
use tokio::process::{Child, ChildStdin, ChildStdout, Command};

struct Bridge {
    child: Child,
    stdin: ChildStdin,
    stdout: ChildStdout,
    next_id: u64,
    /// Messages read while waiting for a reply.
    pending: std::collections::VecDeque<Message>,
    _dir: tempfile::TempDir,
}

impl Bridge {
    fn start() -> Bridge {
        let dir = tempfile::tempdir().unwrap();
        let mut child = Command::new(env!("CARGO_BIN_EXE_koe-conn-bridge"))
            .arg("--identity")
            .arg(dir.path().join("identity.json"))
            .arg("--device-name")
            .arg("Bridge")
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .kill_on_drop(true)
            .spawn()
            .unwrap();
        let stdin = child.stdin.take().unwrap();
        let stdout = child.stdout.take().unwrap();
        Bridge {
            child,
            stdin,
            stdout,
            next_id: 1,
            pending: Default::default(),
            _dir: dir,
        }
    }

    async fn write(&mut self, message: Message) {
        self.stdin.write_all(&message.encode()).await.unwrap();
        self.stdin.flush().await.unwrap();
    }

    async fn read(&mut self) -> Message {
        if let Some(message) = self.pending.pop_front() {
            return message;
        }
        tokio::time::timeout(Duration::from_secs(10), Message::read(&mut self.stdout))
            .await
            .expect("nothing from the bridge within 10 s")
            .unwrap()
            .expect("the bridge ended")
    }

    /// Sends a request and waits for its reply; what comes meanwhile stays for [`Bridge::read`].
    async fn request(&mut self, mut request: Value) -> Value {
        let id = self.next_id;
        self.next_id += 1;
        request["id"] = json!(id);
        self.write(Message::Control(request)).await;
        let mut other = Vec::new();
        loop {
            let message =
                tokio::time::timeout(Duration::from_secs(10), Message::read(&mut self.stdout))
                    .await
                    .expect("no reply within 10 s")
                    .unwrap()
                    .expect("the bridge ended");
            match message {
                Message::Control(reply) if reply.get("id") == Some(&json!(id)) => {
                    self.pending.extend(other);
                    return reply;
                }
                message => other.push(message),
            }
        }
    }

    async fn event(&mut self) -> Value {
        match self.read().await {
            Message::Control(value) => value,
            other => panic!("expected an event, got {other:?}"),
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn the_bridge_opens_sends_and_closes_like_the_plugin() {
    let dir = tempfile::tempdir().unwrap();
    let local = LocalEngine::start(dir.path(), Script::Echo).await;
    let remote = TlsEngine::start(Script::Echo).await;
    let mut bridge = Bridge::start();

    let path = local.path.to_string_lossy().into_owned();
    let reply = bridge
        .request(json!({"op": "open", "engineId": "own", "target": {"kind": "unix", "path": path}, "headers": {"Koe-Client": "desktop_app"}}))
        .await;
    assert_eq!(json!(true), reply["ok"], "{reply}");
    assert_eq!(
        json!({"event": "opened", "engineId": "own", "transport": "unix"}),
        bridge.event().await
    );
    assert!(local.seen.lock().unwrap().headers[0]
        .contains(&("koe-client".into(), "desktop_app".into())));

    let target = json!({"kind":"candidate","engineId":"b","route":{"kind":"direct","host":"127.0.0.1","port":remote.port}, "spkiSha256": remote.pin()});
    let reply = bridge
        .request(json!({"op": "open", "engineId": "candidate-b", "target": target}))
        .await;
    assert_eq!(json!(true), reply["ok"], "{reply}");
    assert_eq!(
        json!({"event": "opened", "engineId": "candidate-b", "transport": "tcp", "host": "127.0.0.1"}),
        bridge.event().await
    );

    // Frames as they are, each tagged with its engine.
    bridge
        .write(Message::Frame {
            engine_id: "own".into(),
            frame: vec![1, 2, 3],
        })
        .await;
    assert_eq!(
        Message::Frame {
            engine_id: "own".into(),
            frame: vec![1, 2, 3]
        },
        bridge.read().await
    );
    bridge
        .write(Message::Frame {
            engine_id: "candidate-b".into(),
            frame: vec![4, 5],
        })
        .await;
    assert_eq!(
        Message::Frame {
            engine_id: "candidate-b".into(),
            frame: vec![4, 5]
        },
        bridge.read().await
    );

    // The TLS facts.
    let certs = bridge
        .request(json!({"op": "peer_certificates", "engineId": "candidate-b"}))
        .await;
    assert_eq!(json!(true), certs["ok"], "{certs}");
    let b64 = base64::engine::general_purpose::STANDARD;
    use base64::Engine as _;
    let server = b64
        .decode(certs["result"]["server"].as_str().unwrap())
        .unwrap();
    assert_eq!(remote.certificate.certificate_der, server);
    let client = b64
        .decode(certs["result"]["client"].as_str().unwrap())
        .unwrap();
    assert_eq!(
        remote.seen.lock().unwrap().client_certificates,
        vec![client.clone()]
    );
    let spki = bridge.request(json!({"op": "client_identity_spki"})).await;
    assert_eq!(
        json!(koe_connections::spki::sha256(&client).unwrap().to_hex()),
        spki["result"]
    );
    // The forwards' identity: the SHA-256 of the whole certificate, not of its key.
    let identity = bridge
        .request(json!({"op": "client_certificate_sha256"}))
        .await;
    assert_eq!(
        json!(hex::encode(<sha2::Sha256 as sha2::Digest>::digest(&client))),
        identity["result"]
    );
    let not_tcp = bridge
        .request(json!({"op": "peer_certificates", "engineId": "own"}))
        .await;
    assert_eq!(json!("not_tcp"), not_tcp["error"]["kind"]);

    // A requested close: its `closed` comes before the reply.
    let reply = bridge
        .request(json!({"op": "close", "engineId": "candidate-b"}))
        .await;
    assert_eq!(
        json!({"id": reply["id"], "ok": true, "result": true}),
        reply
    );
    assert_eq!(
        json!({"event": "closed", "engineId": "candidate-b", "reason": {"kind": "requested"}}),
        bridge.event().await
    );

    // A frame to a closed engine is reported, not lost silently.
    bridge
        .write(Message::Frame {
            engine_id: "candidate-b".into(),
            frame: vec![9],
        })
        .await;
    let failed = bridge.event().await;
    assert_eq!(json!("send_failed"), failed["event"]);
    assert_eq!(json!("not_open"), failed["error"]["kind"]);

    // Errors of a request.
    let bad = bridge.request(json!({"op": "open", "engineId": "c", "target": {"kind":"candidate","engineId":"b","route":{"kind":"forward","port":1}, "spkiSha256": "x"}})).await;
    assert_eq!(json!("invalid_target"), bad["error"]["kind"]);
    let unknown = bridge.request(json!({"op": "fly"})).await;
    assert_eq!(json!("bad_request"), unknown["error"]["kind"]);

    // The end of stdin closes everything and ends the bridge.
    drop(bridge.stdin);
    let status = tokio::time::timeout(Duration::from_secs(10), bridge.child.wait())
        .await
        .unwrap()
        .unwrap();
    assert!(status.success());
    let seen = local.seen.clone();
    support::eventually(|| seen.lock().unwrap().closes == vec![Some(1000)]).await;
}

#[tokio::test(flavor = "multi_thread")]
async fn the_bridge_tells_the_engine_close_after_its_frames() {
    let script = Script::SendThenClose {
        frames: vec![vec![1], vec![2]],
        code: 4000,
        reason: "bye".into(),
    };
    let remote = TlsEngine::start(script).await;
    let mut bridge = Bridge::start();
    let target = json!({"kind":"candidate","engineId":"b","route":{"kind":"direct","host":"127.0.0.1","port":remote.port}, "spkiSha256": remote.pin()});
    let reply = bridge
        .request(json!({"op": "open", "engineId": "candidate-b", "target": target}))
        .await;
    assert_eq!(json!(true), reply["ok"], "{reply}");
    assert_eq!(json!("opened"), bridge.event().await["event"]);
    assert_eq!(
        Message::Frame {
            engine_id: "candidate-b".into(),
            frame: vec![1]
        },
        bridge.read().await
    );
    assert_eq!(
        Message::Frame {
            engine_id: "candidate-b".into(),
            frame: vec![2]
        },
        bridge.read().await
    );
    assert_eq!(
        json!({"event": "closed", "engineId": "candidate-b", "reason": {"kind": "engine_closed", "code": 4000, "reason": "bye"}}),
        bridge.event().await
    );
}

#[test]
fn bridge_messages_round_trip() {
    let runtime = tokio::runtime::Builder::new_current_thread()
        .build()
        .unwrap();
    let messages = vec![
        Message::Frame {
            engine_id: "own".into(),
            frame: vec![],
        },
        Message::Frame {
            engine_id: "ñ-engine".into(),
            frame: vec![0, 255, 7],
        },
        Message::Control(json!({"id": 1, "op": "close", "engineId": "own"})),
    ];
    let bytes: Vec<u8> = messages.iter().flat_map(Message::encode).collect();
    let mut input = &bytes[..];
    for expected in messages {
        assert_eq!(
            Some(expected),
            runtime.block_on(Message::read(&mut input)).unwrap()
        );
    }
    assert_eq!(None, runtime.block_on(Message::read(&mut input)).unwrap());
}

/// Reads an HTTP answer's head (up to the blank line) from `stream`.
async fn read_head(stream: &mut tokio::net::TcpStream) -> String {
    use tokio::io::AsyncReadExt as _;
    let mut head = Vec::new();
    let mut byte = [0u8; 1];
    while !head.ends_with(b"\r\n\r\n") {
        let n = tokio::time::timeout(Duration::from_secs(10), stream.read(&mut byte))
            .await
            .expect("no answer within 10 s")
            .unwrap();
        assert_eq!(1, n, "closed after {:?}", String::from_utf8_lossy(&head));
        head.push(byte[0]);
    }
    String::from_utf8(head).unwrap()
}

#[tokio::test(flavor = "multi_thread")]
async fn the_bridge_runs_a_pages_proxy_into_its_engines_tunnel() {
    use base64::Engine as _;
    use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};

    let engine = TlsEngine::start(Script::Echo).await;
    engine.answer_tunnels(support::TunnelAnswer::Echo);
    let mut bridge = Bridge::start();
    let target = json!({"kind":"candidate","engineId":"b","route":{"kind":"direct","host":"127.0.0.1","port":engine.port}, "spkiSha256": engine.pin()});
    let reply = bridge
        .request(json!({"op": "open", "engineId": "candidate-b", "target": target}))
        .await;
    assert_eq!(json!(true), reply["ok"], "{reply}");
    assert_eq!(json!("opened"), bridge.event().await["event"]);
    assert_eq!(
        json!(true),
        bridge
            .request(
                json!({"op":"tunnel_forward","engineId":"b","handle":"candidate-b","port":null})
            )
            .await["ok"]
    );

    let reply = bridge
        .request(json!({"op": "tunnel_proxy_start", "engineId": "b"}))
        .await;
    assert_eq!(json!(true), reply["ok"], "{reply}");
    let proxy = &reply["result"];
    let id = proxy["proxyId"].clone();
    let port = proxy["port"].as_u64().unwrap() as u16;
    let basic = base64::engine::general_purpose::STANDARD.encode(format!(
        "{}:{}",
        proxy["username"].as_str().unwrap(),
        proxy["password"].as_str().unwrap()
    ));

    // The web view's part: a CONNECT with the proxy's credentials reaches the engine's tunnel, bytes both ways.
    let mut client = tokio::net::TcpStream::connect(("127.0.0.1", port))
        .await
        .unwrap();
    client
        .write_all(format!("CONNECT 127.0.0.1:5173 HTTP/1.1\r\nHost: 127.0.0.1:5173\r\nProxy-Authorization: Basic {basic}\r\n\r\n").as_bytes())
        .await
        .unwrap();
    let head = read_head(&mut client).await;
    assert!(head.starts_with("HTTP/1.1 200"), "{head}");
    client.write_all(b"ping").await.unwrap();
    let mut echoed = [0u8; 4];
    client.read_exact(&mut echoed).await.unwrap();
    assert_eq!(b"ping", &echoed);
    assert_eq!(1, engine.seen.lock().unwrap().connects.len());
    assert!(engine.seen.lock().unwrap().connects[0].starts_with("CONNECT localhost:5173 "));

    let dials = bridge
        .request(json!({"op": "tunnel_proxy_dials", "proxyId": id}))
        .await;
    assert_eq!(
        json!({"tunnels": [{"engineId": "b", "port": 5173}], "direct": []}),
        dials["result"],
        "{dials}"
    );
    let refusal = bridge
        .request(json!({"op": "tunnel_proxy_refusal", "proxyId": id, "port": 5173}))
        .await;
    assert_eq!(json!(null), refusal["result"], "{refusal}");

    // The page closes: its proxy stops, and its tunnel closes with it.
    let stop = json!({"op": "tunnel_proxy_stop", "proxyId": id});
    assert_eq!(json!(true), bridge.request(stop.clone()).await["result"]);
    let mut rest = Vec::new();
    let read = tokio::time::timeout(Duration::from_secs(10), client.read_to_end(&mut rest)).await;
    assert!(
        read.is_ok(),
        "the tunnel stays open after its page's proxy stopped"
    );
    assert_eq!(json!(false), bridge.request(stop).await["result"]);
    let unknown = bridge
        .request(json!({"op": "tunnel_proxy_dials", "proxyId": id}))
        .await;
    assert_eq!(json!("not_found"), unknown["error"]["kind"], "{unknown}");
    let other = bridge.request(json!({"op": "no_such_op"})).await;
    assert_eq!(json!("bad_request"), other["error"]["kind"], "{other}");
}

#[tokio::test(flavor = "multi_thread")]
async fn bridge_keeps_two_handles_of_one_engine_separate() {
    let remote = TlsEngine::start(Script::Echo).await;
    let mut bridge = Bridge::start();
    for (handle, route) in [
        (
            "candidate-d",
            json!({"kind":"direct","host":"127.0.0.1","port":remote.port}),
        ),
        ("candidate-f", json!({"kind":"forward","port":remote.port})),
    ] {
        let reply = bridge
            .request(json!({"op":"open","engineId":handle,"target":{
                "kind":"candidate","engineId":"b","route":route,"spkiSha256":remote.pin()
            }}))
            .await;
        assert_eq!(reply["ok"], true);
        let opened = bridge.event().await;
        assert_eq!(opened["event"], "opened");
        assert_eq!(opened["engineId"], handle);
    }
    let route =
        |handle: &str| json!({"op":"tunnel_forward","engineId":"b","handle":handle,"port":null});
    assert_eq!(bridge.request(route("candidate-d")).await["ok"], true);
    assert_eq!(bridge.request(route("candidate-f")).await["ok"], false);
    assert_eq!(
        bridge
            .request(json!({"op":"close","engineId":"candidate-f"}))
            .await["result"],
        true
    );
    let closed = bridge.event().await;
    assert_eq!(closed["event"], "closed");
    assert_eq!(closed["engineId"], "candidate-f");
    assert_eq!(
        bridge
            .request(json!({"op":"peer_certificates","engineId":"candidate-d"}))
            .await["ok"],
        true
    );
    let message = Message::Frame {
        engine_id: "candidate-d".into(),
        frame: vec![10, 11],
    };
    bridge.write(message.clone()).await;
    assert_eq!(bridge.read().await, message);
}
