// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Network
import WebKit
import XCTest
import os
@testable import KoeCode

/// The Mac's Web tab for a remote engine's session, against harness engines and the engine's
/// development server (`internal/testutil/devserver`), which listens only on `[::1]` as Vite
/// does. The page is the app's own `MacWebPage`, made by `MacEngines` when the agent opens it,
/// in its engine's store through the app's loopback proxy: it loads under the engine's alias
/// (`e-<id>.localhost`), which nothing on this Mac serves, so every byte it gets has gone through
/// a tunnel of the engine. Over TCP here; through the local engine's forward of tunnels in
/// `TailcatClientScenarios`.
extension IOSClientScenarios {
    /// The agent opens `http://localhost:<p>/` from a remote engine's session: the Mac announced
    /// the tunnel and the remote device's tools; the session's Web tab loads the page by the
    /// alias, which the server sees in `Host`, through counted tunnels, reaches the API on its
    /// own port and the WebSocket echo; the rpc's result is the alias and the engine keeps the
    /// agent's URL. Then a server's `302` to `localhost:<q>` lands on the alias, and the alias of
    /// the engine's own port says «port not served».
    @MainActor
    func testMacEngines_aRemotePageLoadsThroughTheProxy() async throws {
        let server = try startDevServer()
        let agentURL = "http://localhost:\(server.pagePort)/"
        // Listening before the engine starts: the engine admits a port from its table of
        // listeners, which it reads again only every few seconds.
        let callback = "http://localhost:\(server.apiPort)/api?code=1#hecho"
        let redirector = try await LoopbackRedirector(location: callback, for: self)
        let mcpOut = macRemoteMCPOut()
        let engine = try await startTCPEngine(try agentEngineOptions(
            script: DeviceAgentScript(turns: Self.macRemotePageTurns(agentURL)), mcpOut: mcpOut))
        let unix = unixClient(engine, name: "remote user")
        try await connectOrFail(unix, engine)
        let session = try await macRemoteAgentSession(on: engine, with: unix)

        let preview = testRemotePreview()
        let log = IOSTransportLog()
        let appState = AppState()
        let effects = RemoteDeviceEffectsDouble()
        let (engines, mac, _) = try await connectedMacEngines(engine, appState: appState, effects: effects,
                                                              remotePreview: preview) { configuration, _ in
            configuration.wrapTransport = { inner in
                let transport = RecordingTransport(inner)
                log.append(transport)
                return transport
            }
        }
        let connection = try XCTUnwrap(engines.connection(for: mac.id))
        let hello = try XCTUnwrap(Self.hellos(log).first, "the Mac's hello on the wire")
        checkRemoteHello(capabilities: hello.capabilities ?? [], deviceCapabilities: hello.deviceCapabilities ?? [],
                         connection: connection)

        let rig = try await openRemotePage(engines: engines, mac: mac, appState: appState, engine: engine,
                                           mcpOut: mcpOut, server: server, agentURL: agentURL,
                                           engineSession: session, unix: unix)
        XCTAssertTrue(effects.opened.isEmpty, "nothing went to the system browser: \(effects.opened)")
        XCTAssertTrue(Self.rpcResults(log).contains { $0.result?["url"] == .string(rig.aliasURL.absoluteString) },
                      "webview.open answers the URL it loads, the alias: \(Self.rpcResults(log).map(\.result))")

        // The agent captures the page and reads its console, as with the local engine's.
        _ = try await rig.page.webView.callAsyncJavaScript("console.log('marca remota')", arguments: [:],
                                                            contentWorld: .page)
        let looked = try await runRemotePrompt("mirar", expecting: 2, connection: connection, session: rig.sessionId,
                                               mcpOut: mcpOut, engine: engine)
        XCTAssertEqual(looked.map(\.tool), ["webview_screenshot", "webview_console_logs"])
        XCTAssertFalse(looked[0].isError, "\(looked[0])")
        XCTAssertFalse(looked[0].images.isEmpty, "a PNG of the page")
        XCTAssertTrue(looked[1].text.contains("marca remota"), "\(looked[1])")

        // A server's redirect to another port of the engine's localhost (an OAuth callback)
        // goes to the alias, with its path, query and fragment.
        let alias = LoopbackProxyRules.alias(engineID: rig.engineID)
        rig.page.open(try XCTUnwrap(URL(string: "http://\(alias):\(redirector.port)/login")))
        let landed = try XCTUnwrap(URL(string: "http://\(alias):\(server.apiPort)/api?code=1#hecho"))
        do {
            try await waitUntil(20, "the redirect lands on the alias") {
                rig.page.webView.url == landed && !rig.page.webView.isLoading
            }
        } catch {
            throw IOSClientSetupError("\(error)\n  url: \(String(describing: rig.page.webView.url))\n"
                                      + Self.engineTunnelLog(engine))
        }
        let body = try await rig.page.webView.callAsyncJavaScript("return document.body.innerText;", arguments: [:],
                                                                   contentWorld: .page) as? String
        XCTAssertTrue(body?.contains("\"ok\":true") == true, "the API answered through the tunnel: \(String(describing: body))")
        XCTAssertGreaterThanOrEqual(preview.proxy.tunnelsOpened(engine: mac.id, port: UInt16(redirector.port)), 1)
        XCTAssertEqual(rig.page.shownURL.host, "localhost", "the bar shows the agent's host")

        // The engine's own port is never served: the page says so, with the port.
        let enginePort = try endpoint(engine).port
        rig.page.open(try XCTUnwrap(URL(string: "http://\(alias):\(enginePort)/")))
        try await waitUntil(15, "«port not served» for the engine's port") {
            rig.page.previewError == .portNotServed(UInt16(enginePort))
        }
        XCTAssertEqual(preview.proxy.tunnelsOpened(engine: mac.id, port: UInt16(enginePort)), 0)
        await unix.disconnect()
    }

    // MARK: Helpers

    /// The fake claude's turns of the remote page's scenarios.
    static func macRemotePageTurns(_ agentURL: String) -> [String: [[String: Any]]] {
        [
            "abrir": [DeviceAgentScript.call("open_webview", ["url": agentURL, "title": "Dev"])],
            "mirar": [DeviceAgentScript.call("webview_screenshot"), DeviceAgentScript.call("webview_console_logs")],
        ]
    }

    /// Where the fake claude records its tool calls, removed by the teardown.
    func macRemoteMCPOut() -> URL {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("koe-mac-mcp-\(UUID().uuidString).jsonl")
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url
    }

    /// A project «Remoto» with a running, idle session «agente» on `engine`, made by `client`.
    func macRemoteAgentSession(on engine: EngineHarness, with client: EngineClient) async throws -> KoeWire.Session {
        let project = try await createProject("Remoto", on: engine, with: client)
        let session = try await createSession("agente", in: project, with: client)
        try await waitUntil(20, "the session running and idle") {
            let list = try await client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return list.contains { $0.id == session.id && $0.status == .running && $0.activity == .idle }
        }
        return session
    }

    /// The remote pages' proxy and stores of a test: its own defaults, and after the test (once
    /// `MacEngines` closed its pages) the proxy stops and the stores it made are removed.
    @MainActor
    func testRemotePreview() -> MacRemotePreview {
        let suite = "koe-remote-preview-\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite) ?? .standard
        let preview = MacRemotePreview(stores: MacRemotePreviewStores(defaults: defaults))
        addTeardownBlock { @MainActor in
            preview.proxy.stop()
            for engine in preview.engineIDs.keys { await preview.stores.removeAll(of: engine) }
            let left = (defaults.dictionary(forKey: MacRemotePreviewStores.indexKey) as? [String: [String]] ?? [:])
                .values.flatMap { $0 } + (defaults.stringArray(forKey: WebPreviewStoreRemoval.pendingKey) ?? [])
            for id in left.compactMap(UUID.init(uuidString:)) { try? await WKWebsiteDataStore.remove(forIdentifier: id) }
            defaults.removePersistentDomain(forName: suite)
        }
        return preview
    }

    /// The Mac's `hello` to a remote engine: `localhost_tunnel` among its capabilities, and as
    /// device exactly what a remote engine may ask of it, the web view's tools and the end of voice mode included.
    @MainActor
    func checkRemoteHello(capabilities: [Capability], deviceCapabilities: [DeviceCapability],
                          connection: HostConnection) {
        XCTAssertTrue(capabilities.contains(.localhostTunnel), "\(capabilities)")
        XCTAssertEqual(deviceCapabilities, MacRemoteDeviceSinks.deviceCapabilities)
        XCTAssertEqual(Set(deviceCapabilities), [.clipboard, .openURL, .webview, .screenshot, .consoleLogs, .voiceEnd, .editor])
        XCTAssertTrue(connection.offersLoopbackTunnel, "the engine's welcome carries localhost_tunnel")
    }

    /// The remote session's page, open and checked.
    struct MacRemotePage {
        let page: MacWebPage
        let sessionId: UUID
        let engineID: String
        let aliasURL: URL
    }

    /// The agent of the remote engine's session «agente» opens `agentURL` (the development
    /// server's page) from the Mac: the session's Web tab shows a page of its engine's tunnel,
    /// loaded by the alias until the page's script reached the API and the WebSocket; the
    /// server saw the alias in `Host`, the proxy piped tunnels to both ports, and the engine
    /// keeps the agent's URL.
    @MainActor
    func openRemotePage(engines: MacEngines, mac: PairedMac, appState: AppState, engine: EngineHarness,
                        mcpOut: URL, server: LoopbackDevServer, agentURL: String, engineSession: KoeWire.Session,
                        unix: EngineClient) async throws -> MacRemotePage {
        try await waitUntil(10, "the remote session in AppState") {
            appState.sessions.values.contains { $0.name == "agente" && appState.sessionEngines[$0.id] == mac.id }
        }
        let shown = try XCTUnwrap(appState.sessions.values.first { $0.name == "agente" }).id
        let connection = try XCTUnwrap(engines.connection(for: mac.id))
        let engineID = try XCTUnwrap(connection.info?.engineID)
        let alias = LoopbackProxyRules.alias(engineID: engineID)
        let aliasURL = try XCTUnwrap(URL(string: "http://\(alias):\(server.pagePort)/"))

        let open = try await runRemotePrompt("abrir", expecting: 1, connection: connection, session: shown,
                                             mcpOut: mcpOut, engine: engine)
        XCTAssertFalse(open[0].isError, "\(open[0])")
        let page = try XCTUnwrap(engines.webPages.page(for: shown), "the session's Web tab has the page")
        XCTAssertEqual(page.tunnel?.page.engine, mac.id, "a page of the engine's tunnel")
        XCTAssertEqual(page.requestedURL, aliasURL)
        XCTAssertEqual(engines.webPageShown?.sessionId, shown, "the session's view shows the Web tab")
        do {
            try await waitUntil(20, "the page's script reaches the API and the WebSocket") {
                page.webView.title == "devserver ok"
            }
        } catch {
            let body = try? await page.webView.callAsyncJavaScript("return document.body ? document.body.innerText : '';",
                                                                    arguments: [:], contentWorld: .page)
            throw IOSClientSetupError("\(error)\n  url: \(String(describing: page.webView.url)), "
                                      + "error: \(String(describing: page.previewError)), body: \(String(describing: body))\n"
                                      + Self.engineTunnelLog(engine))
        }
        // The same checks as the iPhone's page: its own Host, the API's port by the alias and the echo.
        try await checkDevServerPage(LoopbackPreviewPage(webView: page.webView), server: server, engine: engine)
        XCTAssertEqual(page.webView.url?.host, alias)
        XCTAssertTrue(page.isTunnelled)
        XCTAssertEqual(page.shownURL, URL(string: agentURL), "the bar shows the agent's URL")
        let proxy = engines.remotePreview.proxy
        XCTAssertGreaterThanOrEqual(proxy.tunnelsOpened(engine: mac.id, port: UInt16(server.pagePort)), 1)
        XCTAssertGreaterThanOrEqual(proxy.tunnelsOpened(engine: mac.id, port: UInt16(server.apiPort)), 1)

        let kept = try await unix.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            .sessions.first { $0.id == engineSession.id }?.webView
        XCTAssertEqual(kept?.url, agentURL, "the engine keeps the agent's URL, not the alias")
        return MacRemotePage(page: page, sessionId: shown, engineID: engineID, aliasURL: aliasURL)
    }

    /// Sends `prompt` to the remote session from the Mac (so the engine picks the Mac as its
    /// device) and waits for its `count` tool results.
    @MainActor
    func runRemotePrompt(_ prompt: String, expecting count: Int, connection: HostConnection, session: UUID,
                         mcpOut: URL, engine: EngineHarness) async throws -> [DeviceToolResult] {
        connection.selectSession(session)
        XCTAssertNotNil(connection.sendPrompt(prompt, isVoice: false), "the Mac shows the remote session")
        do {
            try await waitUntil(40, "the MCP results of «\(prompt)»") { self.mcpResults(mcpOut, prompt).count >= count }
        } catch {
            throw IOSClientSetupError("\(error)\n  mcp: \((try? String(contentsOf: mcpOut, encoding: .utf8)) ?? "-")\n"
                                      + engine.logSinceStart())
        }
        return mcpResults(mcpOut, prompt)
    }

    /// Every `hello` sent on the recorded transports.
    static func hellos(_ log: IOSTransportLog) -> [Hello] {
        log.sent.compactMap { message in
            guard case .binary(let data) = message, let frame = try? Frame.decode(data),
                  case .hello(let hello) = frame.message else { return nil }
            return hello
        }
    }

    /// Every `rpc_result` sent on the recorded transports: the answers to the engine's device rpcs.
    static func rpcResults(_ log: IOSTransportLog) -> [RPCResult] {
        log.sent.compactMap { message in
            guard case .binary(let data) = message, let frame = try? Frame.decode(data),
                  case .rpcResult(let result) = frame.message else { return nil }
            return result
        }
    }
}

/// The Mac's Web tab for a remote engine reached only through Tailcat: engine A plays the Mac's
/// local engine (over its Unix socket) and engine B the remote one, with one local relay. The
/// page's tunnels go through A's forward of tunnels, never through the KoeWire connection's; revoking
/// the Mac on B closes the page's WebSocket.
extension TailcatClientScenarios {
    @MainActor
    func testTailcat_aRemotePageOfTheMacGoesThroughTheForwardOfTunnels() async throws {
        guard let binary = TailcatTestRelay.binary(configuration) else {
            throw IOSClientSetupError("no test relay (KOE_TESTRELAY_BIN): run scripts/engine-scenarios.sh")
        }
        let server = try startDevServer()
        let agentURL = "http://localhost:\(server.pagePort)/"
        let relay = try TailcatTestRelay(binary: binary, for: self)
        let local = try await startTailcatEngine(relay: relay)
        let mcpOut = macRemoteMCPOut()
        var options = try agentEngineOptions(script: DeviceAgentScript(turns: Self.macRemotePageTurns(agentURL)),
                                             mcpOut: mcpOut)
        options.extraArguments = ["--tailcat-derp", relay.hostPort, "--tailcat-derp-insecure", "--debug"]
        let remote = try await startTCPEngine(options)
        _ = try await tailcatLink(local)
        try await closePairingWindow(local)
        let unix = unixClient(remote, name: "remote user")
        try await connectOrFail(unix, remote)
        let session = try await macRemoteAgentSession(on: remote, with: unix)

        // The app's connection to its own engine, which its forwards go through.
        let app = unixClient(local, name: "the Mac")
        let localRPCs = SessionRPCLog()
        await app.setRPCObserver(localRPCs.observer)
        try await connectOrFail(app, local)

        // MacEngines as the app makes it, its forwards through the local engine, recording which
        // bridge each kind of connection takes.
        let sandbox = try makeSandbox(remote)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: remote.root)
        let preview = testRemotePreview()
        let appState = AppState()
        let engines = MacEngines(appState: appState, registry: sandbox.registry, pins: sandbox.pins,
                                 client: MacEngines.clientInfo(), identity: { .ready(identity.device) },
                                 makeIdentity: { identity.device }, remotePreview: preview)
        let effects = RemoteDeviceEffectsDouble()
        engines.deviceEffects = effects
        engines.localEngine = { app }
        let koewireBridge = BridgeRecorder(), tunnelsBridge = BridgeRecorder()
        engines.adjustConfiguration = { configuration, _ in
            configuration.tunnel = configuration.tunnel.map { PortRecorder($0, into: koewireBridge) }
            configuration.loopbackTunnelBridge = configuration.loopbackTunnelBridge.map { PortRecorder($0, into: tunnelsBridge) }
        }
        addTeardownBlock { @MainActor in await engines.stop() }

        // Paired with B's link whose LAN host is a black hole: only the forward reaches B.
        var link = try await tailcatLink(remote)
        link.port = try endpoint(remote).port
        link.hosts = ["192.0.2.1"]
        let flow = engines.makePairingFlow(environment: engines.pairingEnvironment { endpoint, identity, trust in
            EngineTCPTransport(primary: endpoint, identity: identity, trust: trust)
        })
        addTeardownBlock { @MainActor in flow.cancel() }
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "paired through the forward\n\(local.logSinceStart())\n\(remote.logSinceStart())")
        flow.cancel()
        try await closePairingWindow(remote)
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        let connected = try await waitUntil(30) {
            engines.state(of: mac.id) == .connected && engines.connection(for: mac.id)?.info?.authenticated == true
        }
        XCTAssertTrue(connected, "connected through the forward\n\(local.logSinceStart())\n\(remote.logSinceStart())")
        let connection = try XCTUnwrap(engines.connection(for: mac.id))
        XCTAssertEqual(connection.connectionPath?.isTailcat, true, "\(String(describing: connection.connectionPath))")
        // Its transport through the forward is not recorded: what its client says in `hello`.
        let hello = await connection.client.configuration
        checkRemoteHello(capabilities: hello.capabilities, deviceCapabilities: hello.deviceCapabilities,
                         connection: connection)

        let rig = try await openRemotePage(engines: engines, mac: mac, appState: appState, engine: remote,
                                           mcpOut: mcpOut, server: server, agentURL: agentURL,
                                           engineSession: session, unix: unix)
        XCTAssertTrue(effects.opened.isEmpty, "nothing went to the system browser: \(effects.opened)")

        // The tunnels took the forward of tunnels: a forward of its own on the local engine,
        // asked with `tunnels`, never the KoeWire connection's.
        let tunnelsPort = try XCTUnwrap(tunnelsBridge.ports.last, "the tunnels went through a bridge of their own")
        XCTAssertFalse(koewireBridge.ports.isEmpty, "the KoeWire connection went through its forward")
        XCTAssertFalse(koewireBridge.ports.contains(tunnelsPort), "two forwards: \(koewireBridge.ports) and \(tunnelsBridge.ports)")
        let forwards = localRPCs.calls(RPCMethods.RemoteForward.name)
        XCTAssertTrue(forwards.contains { $0.params["tunnels"] == .bool(true) }, "\(forwards.map(\.params))")
        XCTAssertTrue(forwards.contains { $0.params["tunnels"] == nil }, "the KoeWire connection's forward is a plain one")

        // Revoked on B with the page's WebSocket open: it closes, and no tunnel opens after.
        let held = try await rig.page.webView.callAsyncJavaScript("""
            window.held = new WebSocket("ws://" + location.host + "/echo");
            return await new Promise((resolve) => {
              window.held.onopen = () => resolve("open");
              window.held.onerror = () => resolve("error");
              setTimeout(() => resolve("timeout"), 8000);
            });
            """, arguments: [:], contentWorld: .page)
        XCTAssertEqual(held as? String, "open")
        let devices = try await unix.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(10)).devices
        let device = try XCTUnwrap(devices.first, "B lists the Mac")
        _ = try await unix.call(RPCMethods.DeviceRevoke.self, .init(deviceID: device.deviceID), timeout: .seconds(10))
        let revoked = try await waitUntil(15) { connection.status == .revoked }
        XCTAssertTrue(revoked, "\(remote.logSinceStart())")
        var state: Int?
        let deadline = Date().addingTimeInterval(10)
        while state != 3, Date() < deadline {
            state = (try? await rig.page.webView.callAsyncJavaScript("return window.held.readyState;", arguments: [:],
                                                                    contentWorld: .page)) as? Int
            if state != 3 { try await Task.sleep(for: .milliseconds(50)) }
        }
        XCTAssertEqual(state, 3, "the page's WebSocket closed")
        XCTAssertEqual(preview.proxy.openTunnels(engine: mac.id), 0)
        XCTAssertFalse(preview.proxy.isEngineAvailable(mac.id))
        await unix.disconnect()
    }

    /// The ports a bridge gave, in order.
    final class BridgeRecorder: @unchecked Sendable {
        private let lock = NSLock()
        private var opened: [UInt16] = []
        func record(_ port: UInt16) { lock.withLock { opened.append(port) } }
        var ports: [UInt16] { lock.withLock { opened } }
    }
}

extension TailcatClientScenarios.PortRecorder {
    /// Also records every port in `recorder`.
    convenience init(_ inner: any EngineTunnel, into recorder: TailcatClientScenarios.BridgeRecorder) {
        self.init(RecordingBridge(inner, recorder: recorder))
    }
}

/// A bridge that records each port it opens.
private final class RecordingBridge: EngineTunnel, @unchecked Sendable {
    let inner: any EngineTunnel
    let recorder: TailcatClientScenarios.BridgeRecorder
    init(_ inner: any EngineTunnel, recorder: TailcatClientScenarios.BridgeRecorder) {
        self.inner = inner
        self.recorder = recorder
    }
    func openBridge() async throws -> UInt16 {
        let port = try await inner.openBridge()
        recorder.record(port)
        return port
    }
    func currentPath() async -> EngineConnectionPath { await inner.currentPath() }
    func notifyNetworkChanged() async { await inner.notifyNetworkChanged() }
    func close() async { await inner.close() }
}

/// A server on `[::1]` that answers every request with a `302` to `location`, as a sign-in's
/// last step sends the browser back to the app; stopped by the teardown.
final class LoopbackRedirector: @unchecked Sendable {
    let port: Int
    private let listener: NWListener

    init(location: String, for testCase: XCTestCase) async throws {
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: .ipv6(.loopback), port: .any)
        let listener = try NWListener(using: parameters)
        self.listener = listener
        let queue = DispatchQueue(label: "koe.tests.redirector")
        let response = Data("HTTP/1.1 302 Found\r\nLocation: \(location)\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".utf8)
        listener.newConnectionHandler = { connection in
            connection.start(queue: queue)
            connection.receive(minimumIncompleteLength: 1, maximumLength: 65536) { _, _, _, _ in
                connection.send(content: response, completion: .contentProcessed { _ in connection.cancel() })
            }
        }
        // The listener's first `ready` or `failed` settles the start; any later state does not.
        let settled = OSAllocatedUnfairLock(initialState: false)
        let first: @Sendable () -> Bool = { settled.withLock { done in defer { done = true }; return !done } }
        port = try await withCheckedThrowingContinuation { continuation in
            listener.stateUpdateHandler = { state in
                switch state {
                case .ready:
                    guard let port = listener.port?.rawValue, first() else { return }
                    continuation.resume(returning: Int(port))
                case .failed(let error):
                    guard first() else { return }
                    continuation.resume(throwing: error)
                default:
                    break
                }
            }
            listener.start(queue: queue)
        }
        testCase.addTeardownBlock { listener.cancel() }
    }
}
