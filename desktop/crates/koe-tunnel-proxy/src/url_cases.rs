//! The common table of loopback URL cases (`assets/loopback/url-cases.json`, read where it is, never copied) against
//! what the proxy does with the request the web view sends it for the address a tunneled page loads: the decision on
//! the literal host ([`is_loopback_host`]), the port, and the `CONNECT` the engine gets, always `localhost:<port>`.
//! The address itself is checked in koe-project (`web::tests::url_cases`).

use std::collections::BTreeMap;

use crate::loopback::is_loopback_host;
use crate::request::{parse, Form};

/// How many rows of each kind the table has: removing a row fails here, and adding one is a change every app's test
/// takes in the same commit.
const COUNTS: [(&str, usize); 4] = [
    ("loopback", 19),
    ("outside", 10),
    ("port", 3),
    ("rebinding", 6),
];

/// `{alias}` of the table: the Mac's alias of a test engine.
const ALIAS: &str = "e-6f1c2b9a-0d3e-8f5a-9b7c-1e2d3c4b5a69.localhost";

#[test]
fn the_proxy_tunnels_exactly_the_rows_with_a_connect_always_to_localhost() {
    let table: serde_json::Value =
        serde_json::from_str(include_str!("../../../../assets/loopback/url-cases.json")).unwrap();
    let mut counts = BTreeMap::<String, usize>::new();
    for case in table["cases"].as_array().unwrap() {
        *counts
            .entry(case["kind"].as_str().unwrap().to_owned())
            .or_default() += 1;
        let address = case["url"].as_str().unwrap().replace("{alias}", ALIAS);
        let loaded = match case.get("loads") {
            Some(loads) if !loads.is_null() => {
                loads["proxy"].as_str().unwrap().replace("{alias}", ALIAS)
            }
            _ => address.clone(),
        };
        let connect = case["connect"].as_str().map(|c| {
            c.strip_prefix("localhost:")
                .expect(c)
                .parse::<u16>()
                .expect(c)
        });
        let Ok(url) = url::Url::parse(&loaded) else {
            assert_eq!(None, connect, "{address} does not parse");
            continue;
        };
        // How the web view asks the proxy: `https` as a `CONNECT`, `http` in absolute form.
        let host = url.host_str().unwrap();
        let port = url.port_or_known_default().unwrap();
        let head = if url.scheme() == "https" {
            format!("CONNECT {host}:{port} HTTP/1.1\r\nHost: {host}:{port}\r\n\r\n")
        } else {
            format!("GET http://{host}:{port}/ HTTP/1.1\r\nHost: {host}:{port}\r\n\r\n")
        };
        let Some(request) = parse(head.as_bytes()) else {
            assert_eq!(None, connect, "{address}: the proxy refused {head:?}");
            continue;
        };
        assert_eq!(url.scheme() == "https", request.form == Form::Connect);
        match connect {
            Some(target) => {
                assert!(is_loopback_host(&request.host), "{address}: not tunnelled");
                assert_eq!(target, request.port, "{address}");
                assert_eq!(
                    format!(
                        "CONNECT localhost:{target} HTTP/1.1\r\nHost: localhost:{target}\r\n\r\n"
                    ),
                    koe_connections::tunnel::connect_request(request.port),
                );
            }
            None => assert!(
                !is_loopback_host(&request.host),
                "{address}: tunnelled as {}",
                request.host
            ),
        }
        assert_eq!(case["loopback"], is_loopback_host(host), "{address}");
    }
    let pinned: BTreeMap<String, usize> =
        COUNTS.iter().map(|(k, n)| ((*k).to_owned(), *n)).collect();
    assert_eq!(pinned, counts, "the rows of each kind the table had");
}
