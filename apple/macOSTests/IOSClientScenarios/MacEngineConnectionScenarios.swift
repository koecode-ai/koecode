// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// After pairing, the Mac keeps one connection per remote engine through `MacEngines`: it
/// connects as `mac_app`, shows the engine's sessions marked as that engine's, says it is
/// revoked when the engine revokes it, forgets it with `device.unpair`, and answers a remote
/// session's device tools through its own (doubled) effects. Against engines of the harness
/// listening on TCP.
extension IOSClientScenarios {

    /// `MacEngines` over a throwaway registry and pin store, sharing `appState`, whose device
    /// effects are `effects` and whose remote pages go through `remotePreview` (a test's own:
    /// `testRemotePreview()`); it pairs with `engine` by PIN and its connection comes up, made
    /// with `adjust`.
    @MainActor
    func connectedMacEngines(_ engine: EngineHarness, appState: AppState,
                             effects: RemoteDeviceEffectsDouble? = nil,
                             remotePreview: MacRemotePreview? = nil,
                             adjust: ((inout HostConnection.Configuration, PairedMac) -> Void)? = nil)
        async throws -> (engines: MacEngines, mac: PairedMac, rpcs: SessionRPCLog) {
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: engine.root)
        let engines = MacEngines(appState: appState, registry: sandbox.registry, pins: sandbox.pins,
                                 client: MacEngines.clientInfo(), identity: { .ready(identity.device) },
                                 makeIdentity: { identity.device }, remotePreview: remotePreview ?? testRemotePreview())
        engines.deviceEffects = effects ?? RemoteDeviceEffectsDouble()
        engines.adjustConfiguration = adjust
        let rpcs = SessionRPCLog()
        let flow = engines.makePairingFlow(environment: engines.pairingEnvironment { endpoint, identity, trust in
            EngineTCPTransport(primary: endpoint, identity: identity, trust: trust)
        })
        addTeardownBlock { @MainActor in
            flow.cancel()
            await engines.stop()
        }
        let window = try await openPairingWindow(engine)
        let target = try endpoint(engine)
        await flow.connect(host: target.host, port: target.port)
        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        let mac = try XCTUnwrap(sandbox.registry.macs.first)

        // The saved entry opens its connection with no restart.
        try await waitUntil(10, "the remote engine connected") { engines.state(of: mac.id) == .connected }
        let connection = try XCTUnwrap(engines.connection(for: mac.id))
        await connection.client.setRPCObserver(rpcs.observer)
        return (engines, mac, rpcs)
    }

    /// The engine's own view of the devices paired with it.
    func pairedDevices(_ engine: EngineHarness) async throws -> [PairedDevice] {
        let unix = unixClient(engine, name: "devices")
        try await connectOrFail(unix, engine)
        defer { Task { await unix.disconnect() } }
        return try await unix.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
    }

    /// Paired and connected: the engine's projects and sessions show in the Mac's `AppState`
    /// marked as that engine's; revoked from the remote engine, the page says «pair again» and
    /// the entry, its pin and the loaded session stay, with live commands disabled.
    @MainActor
    func testMacEngines_connectsShowsItsSessionsAndIsRevokedFromTheRemote() async throws {
        let engine = try await startTCPEngine()
        let unix = unixClient(engine, name: "remote user")
        try await connectOrFail(unix, engine)
        let project = try await createProject("Remoto", on: engine, with: unix)
        _ = try await createSession("servidor", in: project, with: unix)

        let appState = AppState()
        let (engines, mac, _) = try await connectedMacEngines(engine, appState: appState)
        try await waitUntil(10, "the remote session in AppState, marked as the engine's") {
            appState.sessions.values.contains { session in
                session.name == "servidor" && appState.sessionEngines[session.id] == mac.id
            }
        }
        let shown = try XCTUnwrap(appState.sessions.values.first {
            $0.name == "servidor" && appState.sessionEngines[$0.id] == mac.id
        }).id
        guard case .remote = engines.route(ofSession: shown) else {
            return XCTFail("live commands should reach the remote engine before revocation")
        }
        XCTAssertTrue(appState.projectEngines.values.contains(mac.id), "its project is marked too")
        let listed = try await pairedDevices(engine)
        let device = try XCTUnwrap(listed.first, "the engine lists the Mac")
        XCTAssertEqual(EngineID.app(device.deviceID), mac.deviceId)

        _ = try await unix.call(RPCMethods.DeviceRevoke.self, .init(deviceID: device.deviceID), timeout: .seconds(10))
        await unix.disconnect()
        let connection = try XCTUnwrap(engines.connection(for: mac.id))
        try await waitUntil(10, "revoked") { connection.status == .revoked }
        XCTAssertTrue(connection.needsRepairing, "the page offers «Pair again»")
        guard case .offline = engines.state(of: mac.id) else {
            return XCTFail("a revoked engine shows offline: \(engines.state(of: mac.id))")
        }
        XCTAssertEqual(engines.registry.macs.map(\.id), [mac.id], "the entry is not removed")
        XCTAssertNotNil(engines.pins.pinnedCertificate(for: mac.id), "nor its pin")
        XCTAssertEqual(connection.presentation.notice, .failed(.revoked))
        XCTAssertEqual(appState.sessions[shown]?.name, "servidor")
        XCTAssertEqual(appState.sessionEngines[shown], mac.id)
        guard case .unavailable = engines.route(ofSession: shown) else {
            return XCTFail("live commands must be unavailable after revocation")
        }
    }

    /// Forgetting a connected engine sends `device.unpair` (the engine no longer lists the
    /// Mac), removes the entry and its pin, and takes its sessions with it.
    @MainActor
    func testMacEngines_forgettingUnpairsAndRemovesTheEntry() async throws {
        let engine = try await startTCPEngine()
        let unix = unixClient(engine, name: "remote user")
        try await connectOrFail(unix, engine)
        let project = try await createProject("Remoto", on: engine, with: unix)
        _ = try await createSession("servidor", in: project, with: unix)
        await unix.disconnect()

        let appState = AppState()
        let (engines, mac, rpcs) = try await connectedMacEngines(engine, appState: appState)
        try await waitUntil(10, "the remote session in AppState") { appState.sessionEngines.values.contains(mac.id) }
        let listed = try await pairedDevices(engine)
        XCTAssertEqual(listed.count, 1)

        await engines.forget(mac.id)
        XCTAssertEqual(rpcs.count(RPCMethods.DeviceUnpair.name), 1, "device.unpair before closing")
        XCTAssertTrue(engines.registry.macs.isEmpty)
        XCTAssertNil(engines.pins.pinnedCertificate(for: mac.id))
        XCTAssertNil(engines.connection(for: mac.id))
        try await waitUntil(10, "the engine no longer lists the Mac") { try await self.pairedDevices(engine).isEmpty }
        try await waitUntil(10, "its sessions leave AppState") { !appState.sessionEngines.values.contains(mac.id) }
    }

    /// An agent of a remote engine's session, prompted from the Mac, copies to the Mac's
    /// clipboard and opens a page of its computer there: through `MacRemoteDeviceSinks` and its
    /// effects, the page in the session's Web tab under the engine's alias (never the system
    /// browser, which would load this Mac's own loopback), and the engine keeps the agent's URL.
    @MainActor
    func testMacEngines_aRemoteSessionsDeviceToolsReachTheMac() async throws {
        let mcpOut = FileManager.default.temporaryDirectory.appendingPathComponent("koe-mac-mcp-\(UUID().uuidString).jsonl")
        addTeardownBlock { try? FileManager.default.removeItem(at: mcpOut) }
        let turns: [String: [[String: Any]]] = [
            "copiar": [DeviceAgentScript.call("copy_to_clipboard", ["text": "make test ✓"])],
            "abrir": [DeviceAgentScript.call("open_webview", ["url": "http://localhost:5173/x"])],
        ]
        let engine = try await startTCPEngine(try agentEngineOptions(script: DeviceAgentScript(turns: turns),
                                                                     mcpOut: mcpOut))
        let unix = unixClient(engine, name: "remote user")
        try await connectOrFail(unix, engine)
        let project = try await createProject("Remoto", on: engine, with: unix)
        let session = try await createSession("agente", in: project, with: unix)
        try await waitUntil(20, "the session running and idle") {
            let list = try await unix.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return list.contains { $0.id == session.id && $0.status == .running && $0.activity == .idle }
        }

        let appState = AppState()
        let effects = RemoteDeviceEffectsDouble()
        var calls: [MacEngines.DeviceCall] = []
        let (engines, mac, _) = try await connectedMacEngines(engine, appState: appState, effects: effects)
        engines.recordDeviceCall = { calls.append($0) }
        try await waitUntil(10, "the remote session in AppState") {
            appState.sessions.values.contains { $0.name == "agente" && appState.sessionEngines[$0.id] == mac.id }
        }
        let shown = try XCTUnwrap(appState.sessions.values.first { $0.name == "agente" }).id
        let connection = try XCTUnwrap(engines.connection(for: mac.id))

        func run(_ prompt: String) async throws -> DeviceToolResult {
            connection.selectSession(shown)
            XCTAssertNotNil(connection.sendPrompt(prompt, isVoice: false), "the Mac shows the remote session")
            do {
                try await waitUntil(40, "the MCP result of «\(prompt)»") { self.mcpResults(mcpOut, prompt).count >= 1 }
            } catch {
                throw IOSClientSetupError("\(error)\n  mcp: \((try? String(contentsOf: mcpOut, encoding: .utf8)) ?? "-")\n"
                                          + engine.logSinceStart())
            }
            return try XCTUnwrap(mcpResults(mcpOut, prompt).first)
        }

        let copy = try await run("copiar")
        XCTAssertFalse(copy.isError, "\(copy)")
        XCTAssertEqual(effects.copied, ["make test ✓"])

        let open = try await run("abrir")
        XCTAssertFalse(open.isError, "\(open)")
        XCTAssertTrue(effects.opened.isEmpty, "not the system browser: \(effects.opened)")
        let engineID = try XCTUnwrap(connection.info?.engineID)
        let alias = try XCTUnwrap(URL(string: "http://\(LoopbackProxyRules.alias(engineID: engineID)):5173/x"))
        let page = try XCTUnwrap(engines.webPages.page(for: shown), "the session's Web tab has the page")
        XCTAssertEqual(page.requestedURL, alias, "localhost loads under the engine's alias")
        XCTAssertEqual(page.tunnel?.page.engine, mac.id, "through its engine's tunnel")
        XCTAssertEqual(page.shownURL, URL(string: "http://localhost:5173/x"), "the bar shows the agent's URL")
        XCTAssertEqual(engines.webPageShown?.sessionId, shown, "the session's view shows the Web tab")
        let kept = try await unix.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            .sessions.first { $0.id == session.id }?.webView
        XCTAssertEqual(kept?.url, "http://localhost:5173/x", "the engine keeps the agent's URL")

        XCTAssertEqual(Set(calls.map(\.engine)), [mac.id])
        XCTAssertTrue(calls.allSatisfy { $0.error == nil }, "\(calls.map(\.logLine))")
        for line in calls.map(\.logLine) {
            XCTAssertFalse(line.contains("make test"), "the log line holds no content: \(line)")
            XCTAssertFalse(line.contains("5173"), "the log line holds no URL: \(line)")
        }
        await unix.disconnect()
    }

    private static let inputBoxRule = String(repeating: "─", count: 40)

    /// The agent asks to trust the folder before its session starts, as Claude Code does.
    static let folderTrustScript = SessionAgentScript(raw: ["start": [
        SessionAgentScript.print("\u{1b}[2J\u{1b}[H Accessing workspace:\r\n\r\n /tmp/p\r\n\r\n"
            + " Is this a project you created or one you trust?\r\n\r\n"
            + " \u{1b}[36m❯ 1. Yes, I trust this folder\u{1b}[39m\r\n   2. No, exit\r\n\r\n"
            + " \u{1b}[2mEnter to confirm · Esc to cancel\u{1b}[22m\r\n"),
        SessionAgentScript.awaitKey(cases: ["\r": [
            ["hook": "SessionStart", "fields": ["source": "startup", "model": "fake-model"]],
            // The engine takes the session as running once the agent draws its input box.
            SessionAgentScript.print("\u{1b}[2J\u{1b}[HWelcome back\r\n\(inputBoxRule)\r\n❯ \r\n\(inputBoxRule)\r\n"),
        ]], otherwise: []),
    ]])

    /// A remote session whose agent asks in its terminal before it starts: the window shows what the
    /// agent already painted, also after its chat and «View terminal», the user answers with the
    /// keyboard, and the same terminal goes on once the session runs.
    @MainActor
    func testMacEngines_aStartingRemoteSessionsDialogIsAnsweredInItsTerminal() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions(Self.folderTrustScript))
        let user = unixClient(engine, name: "remote user")
        try await connectOrFail(user, engine)
        let project = try await createProject("Remoto", on: engine, with: user)
        let created = try await createSession("servidor", in: project, with: user)
        func remote() async throws -> KoeWire.Session? { try await user.engineSession(created.id) }
        try await waitUntil(20, "the agent asks while its session starts") {
            let session = try await remote()
            return session?.status == .starting && session?.activity == .waitingFolderTrust
        }

        let rig = try AppWindowRig()
        let appState = AppState()
        let (engines, mac, rpcs) = try await connectedMacEngines(engine, appState: appState)
        let shown = try XCTUnwrap(EngineSessionAliases.shared.local(created.id, engine: mac.id))
        try await waitUntil(10, "the session in AppState") { appState.sessions[shown] != nil }
        engines.openSession(shown, engine: mac.id)
        let selection = RemoteSelection(engine: mac.id, session: shown)
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        let window = AppWindowRig.layOutWindow(
            rig.environment(MacRemoteSessionView(isVisible: true, selection: selection, engines: engines,
                                                 appState: appState, dispatch: { _ in })),
            size: CGSize(width: 1000, height: 700), appearance: .aqua)
        // The window's services outlive the test, so that their end hides no failure of it.
        addTeardownBlock { @MainActor in
            withExtendedLifetime(rig) { window.contentViewController = nil }
        }
        let root = try XCTUnwrap(window.contentView)
        func terminal() -> RendererAwareTerminalView? { root.firstDescendant() }

        try await waitUntil(10, "the dialog shows") { terminal()?.screenText.contains("Yes, I trust this folder") == true }

        SessionIslandActions(remote: selection, engines: engines, appState: appState).chooseAgentTerminal(false)
        try await waitUntil(10, "the chat in its place") {
            terminal() == nil && AccessibilityProbe.button(containing: L10n.viewTerminal, in: root) != nil
        }
        let button = try XCTUnwrap(AccessibilityProbe.button(containing: L10n.viewTerminal, in: root))
        XCTAssertTrue(button.accessibilityPerformPress?() ?? false)
        try await waitUntil(10, "the dialog shows again") {
            terminal()?.screenText.contains("Yes, I trust this folder") == true
        }
        let starting = try await remote()
        XCTAssertEqual(starting?.status, .starting)

        let answering = try XCTUnwrap(terminal())
        answering.keyDown(with: try XCTUnwrap(NSEvent.keyEvent(
            with: .keyDown, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, characters: "\r", charactersIgnoringModifiers: "\r",
            isARepeat: false, keyCode: 36)))
        try await waitUntil(20, "the session runs") {
            let session = try await remote()
            return session?.status == .running && session?.activity == .idle
        }
        try await waitUntil(10, "the agent goes on in the same terminal") {
            terminal() === answering && answering.screenText.contains("Welcome back")
        }
        XCTAssertEqual(rpcs.count(RPCMethods.SessionStart.name), 0, "a starting session is not started again")
        await user.disconnect()
    }

    /// The Shell tab of a remote session is a shell of its engine: what is typed runs there, and the
    /// same shell is still there after another tab.
    @MainActor
    func testMacEngines_aRemoteSessionsShellRunsOnItsEngine() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let user = unixClient(engine, name: "remote user")
        try await connectOrFail(user, engine)
        let project = try await createProject("Remoto", on: engine, with: user)
        let created = try await createSession("servidor", in: project, with: user)

        let rig = try AppWindowRig()
        let appState = AppState()
        let (engines, mac, _) = try await connectedMacEngines(engine, appState: appState)
        let shown = try XCTUnwrap(EngineSessionAliases.shared.local(created.id, engine: mac.id))
        try await waitUntil(20, "the session runs") { appState.sessions[shown]?.isRunning == true }
        engines.openSession(shown, engine: mac.id)
        let window = AppWindowRig.layOutWindow(
            rig.environment(MacRemoteSessionView(isVisible: true, selection: RemoteSelection(engine: mac.id, session: shown),
                                                 engines: engines, appState: appState, dispatch: { _ in })),
            size: CGSize(width: 1000, height: 700), appearance: .aqua)
        addTeardownBlock { @MainActor in
            withExtendedLifetime(rig) { window.contentViewController = nil }
        }
        let root = try XCTUnwrap(window.contentView)
        func screen() -> String { (root.firstDescendant() as RendererAwareTerminalView?)?.screenText ?? "" }
        let terminals = try XCTUnwrap(engines.connection(for: mac.id)).terminals

        engines.shownRemoteTab = .shell
        try await waitUntil(15, "the shell") { terminals.phase(sessionId: shown, slot: .shell) == .subscribed }
        // The command does not hold what it prints.
        terminals.send(Data("KOE=here; echo shell-$KOE\r".utf8), sessionId: shown, slot: .shell)
        try await waitUntil(15, "the command ran") { screen().contains("shell-here") }

        engines.shownRemoteTab = .agent
        try await waitUntil(10, "the shell let go") { terminals.phase(sessionId: shown, slot: .shell) == nil }
        engines.shownRemoteTab = .shell
        try await waitUntil(10, "the same shell") { screen().contains("shell-here") }
        terminals.send(Data("echo again-$KOE\r".utf8), sessionId: shown, slot: .shell)
        try await waitUntil(10, "its variables are kept") { screen().contains("again-here") }

        terminals.send(Data("exit\r".utf8), sessionId: shown, slot: .shell)
        try await waitUntil(10, "back to the agent") { engines.shownRemoteTab == .agent }
        await user.disconnect()
    }

    /// The fake claude's recorded `tools/call` results for `prompt`.
    func mcpResults(_ mcpOut: URL, _ prompt: String) -> [DeviceToolResult] {
        guard let text = try? String(contentsOf: mcpOut, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap { line in
            guard let object = try? JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any],
                  object["prompt"] as? String == prompt,
                  object["method"] as? String == "tools/call" || object["failure"] != nil else { return nil }
            return DeviceToolResult(object)
        }
    }
}

private extension NSView {
    func firstDescendant<View: NSView>() -> View? {
        for view in subviews {
            if let found = view as? View ?? view.firstDescendant() { return found }
        }
        return nil
    }
}
