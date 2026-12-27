//! Which service a build talks to and which keys it trusts, and where
//! the door lets a request go.

use std::io::{Read, Write};
use std::net::TcpListener;
use std::sync::atomic::{AtomicUsize, Ordering};

use koe_account::{Door, DoorError, Service, ServiceError};

fn services() -> serde_json::Value {
    let path = concat!(
        env!("CARGO_MANIFEST_DIR"),
        "/../../../assets/pro/services.json"
    );
    serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap()
}

fn ready_file(base_url: &str) -> std::path::PathBuf {
    static NEXT: AtomicUsize = AtomicUsize::new(0);
    let n = NEXT.fetch_add(1, Ordering::Relaxed);
    let path =
        std::env::temp_dir().join(format!("koe-account-ready-{}-{n}.json", std::process::id()));
    let ready = serde_json::json!({"base_url": base_url, "audience": "billing.test", "keys": [{"kid": "135547a67a1c85f0", "public_key": "ed25519:NKxTbKCqqfNrUoJRusZda2TTFj42rZKKotzvUhXfnZw="}]});
    std::fs::write(&path, ready.to_string()).unwrap();
    path
}

#[test]
fn a_release_build_talks_to_the_release_service_and_trusts_its_keys_only() {
    let release = &services()["release_accounts_service"];
    let service = Service::release();
    assert_eq!(service.base_url, release["base_url"].as_str().unwrap());
    assert_eq!(service.audience, release["audience"].as_str().unwrap());
    let keys: Vec<String> = release["keys"]
        .as_array()
        .unwrap()
        .iter()
        .map(|k| k.as_str().unwrap().to_owned())
        .collect();
    assert_eq!(service.keys, keys);
    assert!(!service.keys.is_empty(), "the published keys");
    assert!(!service.allow_test_key);
}

#[test]
fn a_release_build_ignores_the_test_service() {
    let ready = ready_file("http://127.0.0.1:8790");
    assert_eq!(
        Service::for_build(false, Some(&ready)).unwrap(),
        Service::release()
    );
}

#[test]
fn a_debug_build_may_use_a_loopback_service_and_trusts_the_test_key() {
    let ready = ready_file("http://127.0.0.1:8790");
    let service = Service::for_build(true, Some(&ready)).unwrap();
    assert_eq!(service.base_url, "http://127.0.0.1:8790");
    assert_eq!(service.audience, "billing.test");
    assert_eq!(
        service.keys,
        vec!["ed25519:NKxTbKCqqfNrUoJRusZda2TTFj42rZKKotzvUhXfnZw=".to_owned()]
    );
    assert!(service.allow_test_key);
    let plain = Service::for_build(true, None).unwrap();
    assert_eq!(plain.base_url, Service::release().base_url);
    assert!(plain.allow_test_key);
}

#[test]
fn the_test_service_must_be_on_the_loopback_address() {
    for url in [
        "https://billing.koecode.ai",
        "http://192.168.1.2:8790",
        "http://billing.test:80",
        "http://127.0.0.1",
    ] {
        assert_eq!(
            Service::for_build(true, Some(&ready_file(url))),
            Err(ServiceError::NotLoopback),
            "{url}"
        );
    }
    assert!(Service::for_build(true, Some(&ready_file("http://localhost:8790"))).is_ok());
}

#[test]
fn only_the_apps_calls_are_reached() {
    let service = Service::release();
    assert_eq!(
        service.url("/v1/app/login/start").unwrap(),
        format!("{}/v1/app/login/start", service.base_url)
    );
    for path in [
        "/v1/engine/account",
        "/v1/app/",
        "/v1/app/../web/logout",
        "/v1/app/account?x=1",
        "/_local/checkout",
        "//evil.example/v1/app/account",
        "/v1/app/Account",
        "/v1/app//account",
    ] {
        assert_eq!(service.url(path), Err(ServiceError::Path), "{path}");
    }
}

#[tokio::test]
async fn the_door_sends_the_signature_and_nothing_else() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let base = format!("http://{}", listener.local_addr().unwrap());
    let server = std::thread::spawn(move || {
        let (mut stream, _) = listener.accept().unwrap();
        let mut seen = Vec::new();
        let mut buf = [0u8; 4096];
        loop {
            let n = stream.read(&mut buf).unwrap();
            seen.extend_from_slice(&buf[..n]);
            if let Some(end) = seen.windows(4).position(|w| w == b"\r\n\r\n") {
                let head = String::from_utf8_lossy(&seen[..end]).to_string();
                let length = head
                    .lines()
                    .find_map(|l| {
                        l.to_ascii_lowercase()
                            .strip_prefix("content-length:")
                            .map(|v| v.trim().parse::<usize>().unwrap())
                    })
                    .unwrap_or(0);
                if seen.len() >= end + 4 + length {
                    break;
                }
            }
        }
        stream
            .write_all(b"HTTP/1.1 429 Too Many Requests\r\nRetry-After: 42\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}")
            .unwrap();
        String::from_utf8_lossy(&seen).to_string()
    });
    let door = Door::new(Service::for_build(true, Some(&ready_file(&base))).unwrap()).unwrap();
    let headers = vec![(
        "KoeCode-Nonce".to_owned(),
        "AAAAAAAAAAAAAAAAAAAAAA".to_owned(),
    )];
    let answer = door
        .post("/v1/app/account", &headers, "{\"a\":1}".to_owned())
        .await
        .unwrap();
    assert_eq!(
        (answer.status, answer.body.as_str(), answer.retry_after),
        (429, "{}", Some(42))
    );
    let request = server.join().unwrap();
    assert!(
        request.starts_with("POST /v1/app/account HTTP/1.1\r\n"),
        "{request}"
    );
    assert!(request
        .to_ascii_lowercase()
        .contains("koecode-nonce: aaaaaaaaaaaaaaaaaaaaaa"));
    assert!(request
        .to_ascii_lowercase()
        .contains("content-type: application/json"));
    assert!(request.ends_with("{\"a\":1}"));

    let refused = door
        .post(
            "/v1/app/account",
            &[("Cookie".to_owned(), "x".to_owned())],
            String::new(),
        )
        .await;
    assert!(matches!(refused, Err(DoorError::Refused(_))));
    assert!(matches!(
        door.post("/v1/web/account", &[], String::new()).await,
        Err(DoorError::Refused(_))
    ));
}

#[tokio::test]
async fn a_service_down_is_unreachable() {
    let port = TcpListener::bind("127.0.0.1:0")
        .unwrap()
        .local_addr()
        .unwrap()
        .port();
    let door = Door::new(
        Service::for_build(true, Some(&ready_file(&format!("http://127.0.0.1:{port}")))).unwrap(),
    )
    .unwrap();
    assert_eq!(
        door.post("/v1/app/account", &[], String::new()).await,
        Err(DoorError::Unreachable)
    );
}
