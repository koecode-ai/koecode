//! The web view's pieces that need no Tauri: the page webview's label, which addresses
//! it may load, what the page and the system tell the app about it ([`WebEvent`]), and the console script every
//! document runs first ([`CONSOLE_SCRIPT`]).
//!
//! The window's interface (`@koe/project`, `src/web`) keeps one page webview per session, a child of the main
//! window placed over the Web tab's panel. The page webview has none of the app's permissions: its only way out is
//! the console channel (`web_console`), and only into its own page's events (see `plugin.rs`).
//!
//! A page of a remote engine loads the agent's address as it is (`http://localhost:5173`): where the system can
//! ([`TUNNEL`]), its webview goes through the page's own tunnel proxy ([`crate::tunnel`]), with its own store
//! ([`page_store`]), so its loopback is the engine's computer's. [`Setup::of`] decides how each page webview is made;
//! the own engine's pages and the app's window never get a proxy.

use std::net::SocketAddr;
use std::path::{Path, PathBuf};

use koe_tunnel_proxy::{is_loopback_host, RefusalCause};
use serde::{Deserialize, Serialize};

/// Every page webview's label starts with this; the app's own webview is `main`.
pub const LABEL_PREFIX: &str = "koe-web-";

/// The glob of the page webviews' labels, for their capability (only `web_console`).
pub const LABEL_GLOB: &str = "koe-web-*";

/// The console capture, run before each document's own scripts (a document-start script): the iPhone's script
/// (`apple/Shared/Services/WebSocket/WebViewSupport.swift`, `WebViewInterceptorScripts.console`) and Android's
/// (`res/raw/web_console.js`), posting to the app through Tauri's IPC in batches. Through the same command it tells
/// when the user presses inside the page or the page's window takes the focus ([`WebEvent::Focus`]).
pub const CONSOLE_SCRIPT: &str = include_str!("web_console.js");

/// Why a web view command failed: `{ kind, message }` for the interface.
#[derive(Debug, thiserror::Error, Serialize, PartialEq, Eq)]
#[serde(tag = "kind", content = "message", rename_all = "snake_case")]
pub enum WebError {
    /// The page id is empty, too long or has other characters than `A-Z a-z 0-9 - _`.
    #[error("not a page id: {0}")]
    BadId(String),
    /// The address is not an absolute `http(s)` URL.
    #[error("not an http(s) address: {0}")]
    NotWeb(String),
    /// No page webview with this id.
    #[error("no web view {0}")]
    NotOpen(String),
    /// The page webview cannot do it on this system (the screenshot where it is not announced).
    #[error("not on this system: {0}")]
    Unsupported(String),
    /// A remote engine's loopback page, on a system whose page webview cannot carry it through the tunnel proxy
    /// ([`TUNNEL`] is false): the address is not loaded.
    #[error("a remote engine's loopback page is not available on this system: {0}")]
    Unavailable(String),
    /// The system's webview failed.
    #[error("{0}")]
    System(String),
}

/// The longest page id: a session id and something more fit.
pub const MAX_ID_LEN: usize = 100;

/// The label of the page webview `id` (the interface names pages by their session), checked.
pub fn label_of(id: &str) -> Result<String, WebError> {
    let valid = !id.is_empty()
        && id.len() <= MAX_ID_LEN
        && id
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_');
    if valid {
        Ok(format!("{LABEL_PREFIX}{id}"))
    } else {
        Err(WebError::BadId(id.to_owned()))
    }
}

/// Whether `label` is a page webview's.
pub fn is_page_label(label: &str) -> bool {
    label.starts_with(LABEL_PREFIX) && label.len() > LABEL_PREFIX.len()
}

/// The URL `address` if it is an absolute `http(s)` one: the only ones the app asks a page webview to load.
pub fn web_url(address: &str) -> Result<url::Url, WebError> {
    match url::Url::parse(address) {
        Ok(url) if matches!(url.scheme(), "http" | "https") && url.has_host() => Ok(url),
        _ => Err(WebError::NotWeb(address.to_owned())),
    }
}

/// Whether this system's page webview can carry a remote engine's loopback through the page's tunnel proxy, protected
/// by its credentials. WebKitGTK (Linux and the BSDs) sends every loopback form to the proxy and answers its challenge
/// from the `authenticate` signal (`native.rs`). Not macOS, whose WebKit skips the proxy for loopback literals, nor
/// Windows, where WebView2's answer to the proxy's challenge is not measured: there a remote engine's loopback page is
/// [unavailable](WebError::Unavailable).
pub const TUNNEL: bool = cfg!(webkitgtk);

/// How a page webview is made, decided from its engine before it is made.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Setup {
    /// A page of the own engine: as always, with no proxy and the webviews' default store.
    Plain,
    /// A page of the remote engine `engine`, where [`TUNNEL`] holds: its own tunnel proxy and its own store
    /// ([`page_store`]).
    Tunneled { engine: String },
    /// A page of a remote engine where [`TUNNEL`] does not hold: no proxy, and no loopback page in its main frame
    /// (this computer's loopback is not the engine's), neither loaded by the app nor navigated to by the page.
    Guarded,
}

impl Setup {
    /// The setup of a page of `remote_engine` (`None`: the own engine), on a system with or without the tunnel.
    pub fn of(remote_engine: Option<&str>, tunnel: bool) -> Setup {
        match remote_engine {
            None => Setup::Plain,
            Some(engine) if tunnel => Setup::Tunneled {
                engine: engine.to_owned(),
            },
            Some(_) => Setup::Guarded,
        }
    }

    /// Whether the app may load `url` in a page of this setup: a guarded page refuses a loopback address.
    pub fn check_load(&self, url: &url::Url) -> Result<(), WebError> {
        match self {
            Setup::Guarded if loopback_port(url).is_some() => {
                Err(WebError::Unavailable(url.to_string()))
            }
            _ => Ok(()),
        }
    }

    /// The address a page of this setup loads for `url`: a tunneled page loads a wildcard host (`0.0.0.0`, `[::]`,
    /// which web views refuse) as `localhost`, with the same port, path, query and fragment, as the other apps do
    /// (`assets/loopback/url-cases.json`). Anything else, and any page of another setup, as it is.
    pub fn page_url(&self, mut url: url::Url) -> url::Url {
        let wildcard = match url.host() {
            Some(url::Host::Ipv4(address)) => address.is_unspecified(),
            Some(url::Host::Ipv6(address)) => address.is_unspecified(),
            _ => false,
        };
        if matches!(self, Setup::Tunneled { .. }) && wildcard {
            // A host of an `http(s)` URL always takes a name.
            let _ = url.set_host(Some("localhost"));
        }
        url
    }

    /// The remote engine of a tunneled page.
    pub fn engine(&self) -> Option<&str> {
        match self {
            Setup::Tunneled { engine } => Some(engine),
            _ => None,
        }
    }
}

/// The port of `url` when its host is a loopback host ([`is_loopback_host`], on the literal name): its own or the
/// scheme's (`http://localhost/` is port 80). `None` for any other host.
pub fn loopback_port(url: &url::Url) -> Option<u16> {
    let host = url.host_str()?;
    if is_loopback_host(host) {
        url.port_or_known_default()
    } else {
        None
    }
}

/// The folder, in the app's data folder, of the remote engines' page stores: one folder per engine
/// ([`engine_store`]), removed when the engine is forgotten.
pub const STORES_DIR: &str = "web-engines";

/// The folder of the stores of `engine`'s pages under `stores` ([`STORES_DIR`]). An engine id of other characters
/// than `A-Z a-z 0-9 - _` is written in hexadecimal after a `~`, so no id can name another one's folder, nor leave
/// `stores`.
pub fn engine_store(stores: &Path, engine: &str) -> Result<PathBuf, WebError> {
    if engine.is_empty() || engine.len() > MAX_ID_LEN {
        return Err(WebError::BadId(engine.to_owned()));
    }
    let plain = engine
        .bytes()
        .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_');
    let name = if plain {
        engine.to_owned()
    } else {
        let hex: String = engine.bytes().map(|b| format!("{b:02x}")).collect();
        format!("~{hex}")
    };
    Ok(stores.join(name))
}

/// The store of the page `id` of `engine`: a store per engine and page, so the page's proxy settings reach its own
/// webview alone (WebKitGTK sets the proxy on the store's context; WebView2 needs one data folder per set of
/// arguments), and two engines' `localhost` cookies never meet. The page id is the session's, so a page keeps its
/// logins across launches.
pub fn page_store(stores: &Path, engine: &str, id: &str) -> Result<PathBuf, WebError> {
    label_of(id)?;
    Ok(engine_store(stores, engine)?.join(id))
}

/// The page's proxy as its webview takes it (WebKitGTK, through wry): `http://127.0.0.1:<port>`.
pub fn proxy_url(proxy: SocketAddr) -> url::Url {
    url::Url::parse(&format!("http://{proxy}")).expect("a socket address makes a URL")
}

/// WebView2's switches for a page behind `proxy`. wry drops its own `--proxy-server` and its default
/// `--disable-features` when the app gives any switch, so the app gives all three: wry's defaults, the proxy, and
/// `<-loopback>`, without which Chromium sends loopback hosts straight to this computer.
pub fn webview2_browser_args(proxy: SocketAddr) -> String {
    format!(
        "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection --proxy-server=http://{proxy} \
         --proxy-bypass-list=<-loopback>"
    )
}

/// Whether the page's webview answers an authentication request with its proxy's credentials: only the proxy's
/// challenge (`for_proxy`), from the page's own proxy (`host:port`), and never a retry (the credentials are the app's
/// own, so a retry means the proxy refused them, and the webview would ask forever). Anything else (a site's `401`,
/// another proxy) is cancelled, with no dialog.
pub fn answers_proxy_challenge(
    for_proxy: bool,
    retry: bool,
    host: &str,
    port: u32,
    proxy: SocketAddr,
) -> bool {
    for_proxy
        && !retry
        && port == u32::from(proxy.port())
        && host.parse::<std::net::IpAddr>().ok() == Some(proxy.ip())
}

/// Why the tunnel refused a page's loopback port, for the page's error: taken from the proxy's record (the engine's
/// status, the proxy's own limit, or the engine's connection), never from a text.
#[derive(Debug, Clone, Copy, Serialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum TunnelCause {
    /// Nothing of the user serves that port on the engine's computer (or the engine does not admit it).
    PortNotServed,
    /// Too many connections (the engine's or the proxy's limit).
    TooManyConnections,
    /// The engine's connection is not open.
    EngineOffline,
}

impl From<RefusalCause> for TunnelCause {
    fn from(cause: RefusalCause) -> Self {
        match cause {
            RefusalCause::PortNotServed => TunnelCause::PortNotServed,
            RefusalCause::TooManyConnections => TunnelCause::TooManyConnections,
            RefusalCause::EngineOffline => TunnelCause::EngineOffline,
        }
    }
}

/// Whether the page may navigate its main frame to `url` by itself (a link, a redirect, a script): the web's
/// schemes and the documents that are made in the page. Anything else (`file:`, the app's own `tauri:`, `ipc:`, an
/// app's scheme) is refused and told to the interface ([`WebEvent::NavigationBlocked`]).
pub fn page_may_navigate(url: &url::Url) -> bool {
    matches!(url.scheme(), "http" | "https" | "about" | "blob" | "data")
}

/// One message the page wrote to its console, or an uncaught error (the wire's `ConsoleLogEntry`).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct ConsoleEntry {
    /// `log`, `info`, `warn`, `error`, `debug`.
    pub level: String,
    pub message: String,
    /// When the page wrote it, in milliseconds since 1970.
    pub timestamp: i64,
}

/// Where a page load is.
#[derive(Debug, Clone, Copy, Serialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum LoadPhase {
    Started,
    Finished,
}

/// What the app hears of a page webview, through the channel given when it was made.
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(
    tag = "kind",
    rename_all = "snake_case",
    rename_all_fields = "camelCase"
)]
pub enum WebEvent {
    /// A document starts or ends loading, at `url`. `started` is the commit on WebKitGTK.
    PageLoad { phase: LoadPhase, url: String },
    /// The document's title changed.
    Title { title: String },
    /// The page wrote to its console (in the order it wrote).
    Console { entries: Vec<ConsoleEntry> },
    /// The user pressed inside the page, or the page's window took the system's focus: the app gives its panel the
    /// focus. Told by the page's own script through its console channel ([`CONSOLE_SCRIPT`]); it carries nothing.
    Focus,
    /// Loading `url` failed (a cancelled load is not a failure): the system's `message`, and its error `domain`
    /// and `code` as the iPhone writes them in the console.
    LoadFailed {
        url: String,
        message: String,
        domain: String,
        code: i64,
    },
    /// The page asked for a new window (`target=_blank`, `window.open`) for `url`; none is opened.
    NewWindow { url: String },
    /// The page tried to go to `url`, which it may not ([`page_may_navigate`], or a loopback page in a
    /// [guarded](Setup::Guarded) page).
    NavigationBlocked { url: String },
    /// The main frame of a tunneled page, at the loopback `url` on `port`, did not load because the tunnel refused
    /// it, for `cause`. Told after the `load_failed` or the `page_load` (`started`) of that document: the proxy's
    /// refusal of an `http://` request is an empty answer the webview shows as a page.
    MainFrameRefused {
        url: String,
        port: u16,
        cause: TunnelCause,
    },
}

/// The history moves of `web_history`.
#[derive(Debug, Clone, Copy, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum HistoryAction {
    Back,
    Forward,
    Reload,
}

/// Where the page webview goes over the window, in logical pixels from the window's top left (the panel's
/// `getBoundingClientRect`). A size under one pixel is one pixel (a view of size 0 is not drawn and cannot be
/// captured).
#[derive(Debug, Clone, Copy, Deserialize, PartialEq)]
pub struct Bounds {
    pub x: f64,
    pub y: f64,
    pub width: f64,
    pub height: f64,
}

impl Bounds {
    /// The bounds with finite values and a size of at least one pixel.
    pub fn sane(self) -> Bounds {
        let finite = |v: f64, or: f64| if v.is_finite() { v } else { or };
        Bounds {
            x: finite(self.x, 0.0),
            y: finite(self.y, 0.0),
            width: finite(self.width, 1.0).max(1.0),
            height: finite(self.height, 1.0).max(1.0),
        }
    }
}

/// A cancellation, a policy change or a handoff to the media player leaves no failed page.
/// WebKitGTK names the handoff domain differently across API versions.
pub fn is_cancelled_load(domain: &str, code: i64) -> bool {
    matches!(
        (domain, code),
        ("NSURLErrorDomain", -999)
            | ("WebKitErrorDomain", 102 | 204)
            | ("WebKitPluginError" | "WebKitMediaError", 204)
            | ("WebKitNetworkError", 302)
            | ("WebKitPolicyError", 102)
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_page_id_becomes_its_label() {
        assert_eq!(label_of("s-1_A").unwrap(), "koe-web-s-1_A");
        assert!(is_page_label("koe-web-s-1"));
        assert!(!is_page_label("koe-web-"));
        assert!(!is_page_label("main"));
        for bad in ["", "a/b", "a b", "é", "a.b", &"x".repeat(MAX_ID_LEN + 1)] {
            assert_eq!(label_of(bad), Err(WebError::BadId(bad.to_owned())));
        }
    }

    #[test]
    fn only_http_addresses_are_loaded() {
        assert!(web_url("http://localhost:3000/a?b#c").is_ok());
        assert!(web_url("https://example.com").is_ok());
        for bad in [
            "file:///etc/passwd",
            "tauri://localhost",
            "javascript:alert(1)",
            "localhost:3000",
            "http://",
            "",
        ] {
            assert_eq!(web_url(bad), Err(WebError::NotWeb(bad.to_owned())));
        }
    }

    #[test]
    fn the_page_may_go_to_web_addresses_only() {
        let may = |s: &str| page_may_navigate(&url::Url::parse(s).unwrap());
        assert!(may("https://a.example/x"));
        assert!(may("about:blank"));
        assert!(may("data:text/html,hi"));
        assert!(!may("file:///etc/passwd"));
        assert!(!may("tauri://localhost/index.html"));
        assert!(!may("ipc://localhost/x"));
        assert!(!may("vscode://open"));
    }

    #[test]
    fn events_are_tagged_for_the_interface() {
        let json = |e: &WebEvent| serde_json::to_value(e).unwrap();
        assert_eq!(
            json(&WebEvent::PageLoad {
                phase: LoadPhase::Started,
                url: "http://a/".into()
            }),
            serde_json::json!({"kind": "page_load", "phase": "started", "url": "http://a/"})
        );
        assert_eq!(
            json(&WebEvent::LoadFailed {
                url: "http://a/".into(),
                message: "refused".into(),
                domain: "WebKitNetworkError".into(),
                code: 1
            }),
            serde_json::json!({"kind": "load_failed", "url": "http://a/", "message": "refused",
                "domain": "WebKitNetworkError", "code": 1})
        );
        assert_eq!(
            json(&WebEvent::NavigationBlocked {
                url: "file:///x".into()
            }),
            serde_json::json!({"kind": "navigation_blocked", "url": "file:///x"})
        );
        let entries: Vec<ConsoleEntry> = serde_json::from_value(serde_json::json!([
            {"level": "warn", "message": "m", "timestamp": 1_700_000_000_000_i64}
        ]))
        .unwrap();
        assert_eq!(
            json(&WebEvent::Console { entries }),
            serde_json::json!({"kind": "console", "entries": [
                {"level": "warn", "message": "m", "timestamp": 1_700_000_000_000_i64}]})
        );
        assert_eq!(
            serde_json::to_value(WebError::NotOpen("s".into())).unwrap(),
            serde_json::json!({"kind": "not_open", "message": "s"})
        );
        assert_eq!(json(&WebEvent::Focus), serde_json::json!({"kind": "focus"}));
    }

    #[test]
    fn bounds_never_have_size_zero() {
        let b = Bounds {
            x: f64::NAN,
            y: 4.0,
            width: 0.0,
            height: -3.0,
        }
        .sane();
        assert_eq!(
            b,
            Bounds {
                x: 0.0,
                y: 4.0,
                width: 1.0,
                height: 1.0
            }
        );
    }

    #[test]
    fn cancelled_loads_are_not_failures() {
        assert!(is_cancelled_load("NSURLErrorDomain", -999));
        assert!(is_cancelled_load("WebKitNetworkError", 302));
        assert!(!is_cancelled_load("NSURLErrorDomain", -1004));
        assert!(!is_cancelled_load("WebKitNetworkError", 300));
        assert!(is_cancelled_load("WebKitPolicyError", 102));
        assert!(is_cancelled_load("WebKitErrorDomain", 102));
        for domain in ["WebKitErrorDomain", "WebKitPluginError", "WebKitMediaError"] {
            assert!(is_cancelled_load(domain, 204));
            assert!(!is_cancelled_load(domain, 201));
        }
        assert!(!is_cancelled_load("WebKitErrorDomain", 103));
        assert!(!is_cancelled_load("WebKitNetworkError", 204));
    }

    fn url(s: &str) -> url::Url {
        url::Url::parse(s).unwrap()
    }

    #[test]
    fn only_a_remote_engines_pages_get_a_proxy() {
        // The own engine's pages (and so the app's window, which is never a page): as always.
        assert_eq!(Setup::Plain, Setup::of(None, true));
        assert_eq!(Setup::Plain, Setup::of(None, false));
        assert_eq!(None, Setup::of(None, true).engine());
        // A remote engine's page: its proxy and its store where the system can carry the tunnel.
        let tunneled = Setup::of(Some("engine-a"), true);
        assert_eq!(
            Setup::Tunneled {
                engine: "engine-a".into()
            },
            tunneled
        );
        assert_eq!(Some("engine-a"), tunneled.engine());
        assert!(tunneled.check_load(&url("http://localhost:5173/")).is_ok());
        // Elsewhere, no loopback page of a remote engine at all; other addresses load as they are.
        let guarded = Setup::of(Some("engine-a"), false);
        assert_eq!(Setup::Guarded, guarded);
        for loopback in [
            "http://localhost:5173/app?x=1#y",
            "http://127.0.0.2:3000/",
            "http://[::1]:8080/",
            "http://app.localhost/",
        ] {
            assert_eq!(
                Err(WebError::Unavailable(url(loopback).to_string())),
                guarded.check_load(&url(loopback))
            );
        }
        assert!(guarded.check_load(&url("https://example.com/")).is_ok());
        assert!(Setup::Plain
            .check_load(&url("http://localhost:5173/"))
            .is_ok());
        assert_eq!(cfg!(webkitgtk), TUNNEL);
    }

    #[test]
    fn loopback_ports_are_read_on_the_literal_host() {
        assert_eq!(Some(5173), loopback_port(&url("http://localhost:5173/a")));
        assert_eq!(Some(80), loopback_port(&url("http://localhost/")));
        assert_eq!(Some(443), loopback_port(&url("https://127.0.0.1/")));
        assert_eq!(Some(3000), loopback_port(&url("http://[::1]:3000/")));
        assert_eq!(Some(3000), loopback_port(&url("http://0.0.0.0:3000/")));
        assert_eq!(Some(3000), loopback_port(&url("http://LOCALHOST.:3000/")));
        assert_eq!(None, loopback_port(&url("http://localhost.evil.com:3000/")));
        assert_eq!(None, loopback_port(&url("http://127.0.0.1.nip.io:3000/")));
        assert_eq!(None, loopback_port(&url("http://192.168.1.10:3000/")));
        assert_eq!(None, loopback_port(&url("about:blank")));
        assert_eq!(None, loopback_port(&url("data:text/html,hi")));
    }

    /// The common table of loopback URL cases (`assets/loopback/url-cases.json`, read where it is): the verdict on
    /// each agent's URL and the address a remote engine's tunneled page loads for it, the family «proxy». The
    /// proxy's reading and the `CONNECT` are checked in koe-tunnel-proxy (`url_cases`).
    #[test]
    fn url_cases() {
        let table: serde_json::Value =
            serde_json::from_str(include_str!("../../../../assets/loopback/url-cases.json"))
                .unwrap();
        let tunneled = Setup::of(Some("engine-a"), true);
        let mut counts = std::collections::BTreeMap::<String, usize>::new();
        for case in table["cases"].as_array().unwrap() {
            *counts
                .entry(case["kind"].as_str().unwrap().to_owned())
                .or_default() += 1;
            let address = case["url"].as_str().unwrap().replace("{alias}", ALIAS);
            let Ok(parsed) = web_url(&address) else {
                assert_eq!("port", case["kind"], "{address} does not parse");
                continue;
            };
            assert_eq!(
                case["loopback"],
                loopback_port(&parsed).is_some(),
                "{address}"
            );
            let expected = match &case.get("loads") {
                None => address.clone(),
                Some(serde_json::Value::Null) => continue,
                Some(loads) => loads["proxy"].as_str().unwrap().replace("{alias}", ALIAS),
            };
            assert_eq!(
                url(&expected),
                tunneled.page_url(parsed.clone()),
                "{address}"
            );
            assert_eq!(
                parsed,
                Setup::Plain.page_url(parsed.clone()),
                "{address}: the own engine's page as before"
            );
        }
        let pinned: std::collections::BTreeMap<String, usize> = [
            ("loopback", 19),
            ("outside", 10),
            ("port", 3),
            ("rebinding", 6),
        ]
        .into_iter()
        .map(|(kind, n)| (kind.to_owned(), n))
        .collect();
        assert_eq!(pinned, counts, "the rows of each kind the table had");
    }

    /// `{alias}` of the table: the Mac's alias of a test engine.
    const ALIAS: &str = "e-6f1c2b9a-0d3e-8f5a-9b7c-1e2d3c4b5a69.localhost";

    #[test]
    fn each_engine_and_page_has_its_own_store() {
        let stores = Path::new("/data/web-engines");
        assert_eq!(
            PathBuf::from("/data/web-engines/engine-A_1/s-1"),
            page_store(stores, "engine-A_1", "s-1").unwrap()
        );
        assert_ne!(
            page_store(stores, "a", "s-1").unwrap(),
            page_store(stores, "b", "s-1").unwrap()
        );
        assert_eq!(
            PathBuf::from("/data/web-engines/engine-A_1"),
            engine_store(stores, "engine-A_1").unwrap()
        );
        // Any other id is written in hexadecimal: it can neither leave the folder nor name another engine's.
        assert_eq!(
            PathBuf::from("/data/web-engines/~2e2e"),
            engine_store(stores, "..").unwrap()
        );
        assert_eq!(
            PathBuf::from("/data/web-engines/~612f62"),
            engine_store(stores, "a/b").unwrap()
        );
        for bad in ["", &"x".repeat(MAX_ID_LEN + 1)] {
            assert_eq!(
                Err(WebError::BadId(bad.to_owned())),
                engine_store(stores, bad)
            );
        }
        assert_eq!(
            Err(WebError::BadId("../x".into())),
            page_store(stores, "a", "../x")
        );
    }

    #[test]
    fn the_proxy_is_given_to_each_webview_its_own_way() {
        let proxy: SocketAddr = "127.0.0.1:41234".parse().unwrap();
        assert_eq!("http://127.0.0.1:41234/", proxy_url(proxy).as_str());
        // WebView2: wry's own switches, the proxy, and loopback through the proxy too.
        let args = webview2_browser_args(proxy);
        let switches: Vec<&str> = args.split(' ').collect();
        assert_eq!(
            vec![
                "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection",
                "--proxy-server=http://127.0.0.1:41234",
                "--proxy-bypass-list=<-loopback>",
            ],
            switches
        );
    }

    #[test]
    fn only_the_pages_own_proxy_gets_its_credentials() {
        let proxy: SocketAddr = "127.0.0.1:41234".parse().unwrap();
        assert!(answers_proxy_challenge(
            true,
            false,
            "127.0.0.1",
            41234,
            proxy
        ));
        // A retry: the proxy refused them; no more answers.
        assert!(!answers_proxy_challenge(
            true,
            true,
            "127.0.0.1",
            41234,
            proxy
        ));
        // A site's 401, even on the proxy's address.
        assert!(!answers_proxy_challenge(
            false,
            false,
            "127.0.0.1",
            41234,
            proxy
        ));
        assert!(!answers_proxy_challenge(
            false,
            false,
            "localhost",
            5173,
            proxy
        ));
        // Another proxy, or another page's.
        assert!(!answers_proxy_challenge(
            true,
            false,
            "127.0.0.1",
            41235,
            proxy
        ));
        assert!(!answers_proxy_challenge(
            true,
            false,
            "proxy.example",
            41234,
            proxy
        ));
        assert!(!answers_proxy_challenge(true, false, "", 41234, proxy));
    }

    #[test]
    fn the_tunnels_refusal_is_told_with_its_cause() {
        assert_eq!(
            serde_json::to_value(WebEvent::MainFrameRefused {
                url: "http://localhost:5173/".into(),
                port: 5173,
                cause: RefusalCause::PortNotServed.into(),
            })
            .unwrap(),
            serde_json::json!({"kind": "main_frame_refused", "url": "http://localhost:5173/", "port": 5173,
                "cause": "port_not_served"})
        );
        assert_eq!(
            TunnelCause::TooManyConnections,
            RefusalCause::TooManyConnections.into()
        );
        assert_eq!(
            TunnelCause::EngineOffline,
            RefusalCause::EngineOffline.into()
        );
        assert_eq!(
            serde_json::to_value(WebError::Unavailable("http://localhost:1/".into())).unwrap(),
            serde_json::json!({"kind": "unavailable", "message": "http://localhost:1/"})
        );
    }

    #[test]
    fn the_console_script_posts_through_the_plugin() {
        assert!(CONSOLE_SCRIPT.contains("plugin:koe-project|web_console"));
        // The focus notice goes the same way, on a press or the window's focus, and nowhere else.
        assert!(CONSOLE_SCRIPT.contains("focus: true"));
        assert!(CONSOLE_SCRIPT.contains("'pointerdown'"));
        assert_eq!(CONSOLE_SCRIPT.matches("internals.invoke(").count(), 2);
        assert!(CONSOLE_SCRIPT.contains("unhandledrejection"));
    }
}
