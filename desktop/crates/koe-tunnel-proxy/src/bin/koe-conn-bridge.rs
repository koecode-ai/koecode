//! `koe-conn-bridge`: the engine connections of the desktop app over stdio, for tests only. Tests in Node (`@koe/testing`) start it and reach real engines through the same Rust core as the app.
//! The protocol is in `koe_connections::bridge`, and the pages' proxies' requests in `koe_tunnel_proxy::bridge`.
//!
//! ```text
//! koe-conn-bridge --identity <file.json> [--device-name <name>] [--connect-timeout-ms N]
//!                 [--ping-interval-ms N] [--idle-timeout-ms N]
//! ```
//!
//! `--identity` is the client identity's file (created on first use, mode 0600); give each test its own.

use std::sync::Arc;
use std::time::Duration;

use koe_connections::{ConnectionConfig, Connections, FileIdentityStore};

const USAGE: &str = "usage: koe-conn-bridge --identity <file.json> [--device-name <name>] [--connect-timeout-ms N] \
[--ping-interval-ms N] [--idle-timeout-ms N]";

fn main() {
    let mut identity = None;
    let mut device_name = koe_connections::identity::device_name();
    let mut config = ConnectionConfig::default();
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        let mut value = || {
            args.next()
                .unwrap_or_else(|| fail(&format!("{arg} needs a value")))
        };
        match arg.as_str() {
            "--identity" => identity = Some(value()),
            "--device-name" => device_name = value(),
            "--connect-timeout-ms" => config.connect_timeout = millis(&value()),
            "--ping-interval-ms" => config.ping_interval = millis(&value()),
            "--idle-timeout-ms" => config.idle_timeout = millis(&value()),
            "-h" | "--help" => {
                println!("{USAGE}");
                return;
            }
            other => fail(&format!("unknown argument {other}")),
        }
    }
    let identity = identity.unwrap_or_else(|| fail("--identity is required"));
    let runtime = tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .build()
        .unwrap_or_else(|e| fail(&e.to_string()));
    let store = Arc::new(FileIdentityStore::new(identity, device_name));
    let connections = Connections::new(store, config, runtime.handle().clone());
    let result = runtime.block_on(koe_connections::bridge::serve_with(
        connections,
        tokio::io::stdin(),
        tokio::io::stdout(),
        koe_tunnel_proxy::bridge::ProxyExtension::default(),
    ));
    runtime.shutdown_timeout(Duration::from_secs(2));
    if let Err(e) = result {
        fail(&e.to_string());
    }
}

fn millis(text: &str) -> Duration {
    Duration::from_millis(
        text.parse()
            .unwrap_or_else(|_| fail(&format!("not a number of milliseconds: {text}"))),
    )
}

fn fail(message: &str) -> ! {
    eprintln!("koe-conn-bridge: {message}\n{USAGE}");
    std::process::exit(2)
}
