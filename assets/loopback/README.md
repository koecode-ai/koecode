# Loopback URL cases

The one table of the URLs an agent opens for a page of a remote engine, and what every client does with each:
`url-cases.json`. It is test data, not code. The tests of the Apple apps, Android and the desktop read this file where it
is, never a copy, so the four apps cannot drift apart on which URL names the engine computer's loopback.

A page "on localhost" of a remote engine is on the engine's computer, never on the device that opens it. A client
reaches it through that engine's loopback tunnel, always as `CONNECT localhost:<port>`, and never loads it from its
own loopback. The engine alone decides what it admits (`engine/internal/loopback`); the clients only decide "tunnel or
direct", on the host as written and never by asking DNS.

## A row

- `kind`: `loopback` (a form of the loopback host), `rebinding` (a name that may resolve to `127.0.0.1` and is not
  loopback), `port` (a loopback host with a port no tunnel can take) or `outside` (any other address).
- `url`: the agent's URL. `{alias}` is the Mac's alias of the test's engine, `e-<engine_id in lower case>.localhost`.
- `loopback`: whether the client's classifier takes the URL's host as the engine computer's loopback.
- `connect`: the target of the `CONNECT` the device sends the engine for the URL, always `localhost:<port>`, or `null`
  when it never sends one: the host is not loopback, or the port is outside 1…65535.
- `loads`: the URL each family hands its web view. Missing: every family loads `url` as it is. `null`: not compared
  (no tunnel can be asked for it, whatever the web view shows).
  - `mirror`: the iPhone and the iPad, with the port mirror on the device's loopback. A loopback form the mirror
    does not listen on (`0.0.0.0`, `[::]`, `127.0.0.2`, `127.1`, `[::ffff:127.0.0.1]`, `localhost.`…) loads as
    `localhost` with the same port, path, query and fragment.
  - `proxy`: Android and the desktop, with the app's proxy. The URL as it is, but a wildcard host (`0.0.0.0`,
    `[::]`), which web views refuse, loads as `localhost`.
  - `alias`: the Mac with another engine. Every loopback form loads under the engine's alias, with the port it
    means (80 when the URL has none); `null` is `https` of loopback, which has its own error page.

A client whose URL parser refuses a `port` row (`65536`) passes it: nothing loads and nothing is tunneled. URLs are
compared as each platform's URL parser writes them, so `http://127.1:8080/` and `http://127.0.0.1:8080/` are the
same URL where the parser makes them so.

## The engine is narrower on purpose

The engine admits as the target of a `CONNECT` only `localhost`, `127.0.0.1`, `[::1]` and `0.0.0.0`, and its
`open_webview` looks at those four forms. The clients take more forms (`127.1`, `localhost.`, the subdomains of
`localhost`), because a web view reads them as loopback too, and any of them left out would load the device's own
loopback. To the engine they always send `localhost:<port>`, so the engine's rule stays the only decision on what is
admitted.

## Changing the table

Each app's test pins how many rows of each kind the table has. Removing a row, or changing a verdict, fails a test in
every app; adding one means updating those counts in the same commit, which names every folder it touches.

| App | Test |
| --- | --- |
| Apple (macOS test target, both families) | `apple/macOSTests/LoopbackURLCasesTests.swift` |
| Android | `android/core/connection/src/test/kotlin/ai/koecode/connection/tunnel/LoopbackUrlCasesTest.kt`, `android/app/src/test/kotlin/ai/koecode/android/web/PreviewUrlCasesTest.kt` |
| Desktop | `desktop/crates/koe-tunnel-proxy/src/url_cases.rs`, `desktop/crates/koe-project/src/web.rs` (`url_cases`), `desktop/packages/state/test/EngineUrlTest.test.ts`, `desktop/packages/sessions/test/SessionLinksTest.test.ts` (links of a remote engine) |
