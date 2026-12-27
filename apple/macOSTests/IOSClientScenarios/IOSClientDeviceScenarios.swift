// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The iPhone does what the agent asks. A fake claude's turns call
/// the device tools of `koecode mcp` (`MCP` steps, as in the Mac device scenarios) in a session whose last prompt
/// came from `HostConnection` (`session.send`), so the engine sends the device rpcs to it; the
/// sinks are doubles, never the Mac's clipboard.
extension IOSClientScenarios {
    static let deviceToolTurns: [String: [[String: Any]]] = [
        "sin-web": [
            DeviceAgentScript.call("webview_navigate", ["action": "reload"]),
            DeviceAgentScript.call("webview_screenshot"),
            DeviceAgentScript.call("webview_console_logs"),
        ],
        "copiar": [DeviceAgentScript.call("copy_to_clipboard", ["text": "npm run dev -- --host ✓"])],
        "abrir": [DeviceAgentScript.call("open_webview", [
            "url": "http://localhost:5173/x", "title": "Vista", "presentation": "split",
        ])],
        "navegar": [
            DeviceAgentScript.call("webview_navigate", ["url": "http://localhost:5173/y"]),
            DeviceAgentScript.call("webview_navigate", ["action": "back"]),
            DeviceAgentScript.call("webview_navigate", ["action": "forward"]),
            DeviceAgentScript.call("webview_navigate", ["action": "reload"]),
        ],
        "capturar": [
            DeviceAgentScript.call("webview_screenshot"),
            DeviceAgentScript.call("webview_console_logs", ["level": "error", "pattern": "boom", "limit": 1, "clear": true]),
        ],
        "cambiar": [DeviceAgentScript.call("open_session", ["session": "otra"])],
        "ajenas": [DeviceAgentScript.call("open_webview", ["url": "https://example.com/"])],
        "archivo": [
            DeviceAgentScript.call("open_file", ["path": "README.md", "line": 1, "end_line": 1]),
            DeviceAgentScript.call("get_editor_state"),
        ],
        "fuera": [DeviceAgentScript.call("open_file", ["path": "../../fuera.txt"])],
    ]

    /// In one session S: the hello, then each tool through the doubles with one
    /// `rpc_result` per call, the web view kept in the engine with the agent's URL (and in
    /// `AppState` at the host this device reaches), the errors with no web view, and the agent
    /// moving this device to another session T.
    @MainActor
    func testTheAgentsDeviceToolsReachTheiPhonesSinks() async throws {
        let rig = try await deviceRig()
        let sessionId = rig.sessionId
        let wireId = EngineID.wire(sessionId)
        let sinks = rig.sinks

        // `device_rpc` and exactly these device capabilities.
        let hello = try XCTUnwrap(rig.hello(), "the phone's hello")
        XCTAssertTrue(hello.capabilities?.contains(.deviceRPC) == true, "\(String(describing: hello.capabilities))")
        XCTAssertEqual(Set(hello.deviceCapabilities ?? []),
                       [.webview, .screenshot, .consoleLogs, .clipboard, .selectSession, .voiceEnd, .editor])
        XCTAssertEqual(hello.deviceCapabilities?.count, 7)

        // With no web view open for S, the web view rpcs fail at once.
        let none = try await rig.run("sin-web", expecting: 3)
        XCTAssertEqual(none.map(\.tool), ["webview_navigate", "webview_screenshot", "webview_console_logs"])
        for result in none {
            XCTAssertTrue(result.isError, "\(result)")
            XCTAssertTrue(result.text.contains("web view not open"), "\(result)")
        }
        XCTAssertTrue(sinks.presented.isEmpty)

        // The exact text in the clipboard double; an empty one is an error that writes nothing.
        let copy = try await rig.run("copiar", expecting: 1)
        XCTAssertFalse(copy[0].isError, "\(copy[0])")
        XCTAssertEqual(sinks.copied, ["npm run dev -- --host ✓"])
        XCTAssertTrue(rig.results().contains { $0.result?["copied"] == .bool(true) })
        do {
            _ = try await rig.connection.deviceRPCs.copyToClipboard(.init(sessionID: wireId, text: ""))
            XCTFail("an empty copy is an error")
        } catch {}
        XCTAssertEqual(sinks.copied.count, 1)

        // `voice.end` reaches the device's voice, and answers whether it was on in that session.
        let voiceOff = try await rig.connection.deviceRPCs.endVoiceMode(.init(sessionID: wireId))
        XCTAssertFalse(voiceOff.ended)
        sinks.voiceIsOn = true
        let voiceOn = try await rig.connection.deviceRPCs.endVoiceMode(.init(sessionID: wireId))
        XCTAssertTrue(voiceOn.ended)
        XCTAssertEqual(sinks.voiceEnded, [sessionId, sessionId])

        // The agent's URL loads as it is (the engine's port mirror serves its localhost), and
        // the engine keeps it.
        let open = try await rig.run("abrir", expecting: 1)
        XCTAssertFalse(open[0].isError, "\(open[0])")
        let shownURL = try XCTUnwrap(URL(string: "http://localhost:5173/x"))
        XCTAssertEqual(sinks.presented, [.init(sessionId: sessionId, url: shownURL, title: "Vista", presentation: "split")])
        XCTAssertTrue(rig.results().contains { $0.result?["url"] == .string(shownURL.absoluteString) },
                      "the rpc returns the URL it loads, the agent's")
        let opened = try await rig.engineWebView()
        XCTAssertEqual(opened, WebView(url: "http://localhost:5173/x", title: "Vista", presentation: "split"))
        try await waitUntil(2, "AppState has the session's web view, with the agent's URL") {
            rig.appState.sessions[sessionId]?.webViewURL?.absoluteString == "http://localhost:5173/x"
        }
        XCTAssertEqual(rig.connection.deviceEffects.loadedURL(try XCTUnwrap(rig.appState.sessions[sessionId]?.webViewURL)),
                       shownURL, "the views open it as it is")
        XCTAssertEqual(rig.connection.deviceEffects.linkDestination(shownURL), .preview(shownURL),
                       "a link to it in the chat, the terminal or a process opens the same preview")
        XCTAssertEqual(rig.appState.sessions[sessionId]?.webViewTitle, "Vista")
        XCTAssertEqual(rig.appState.sessions[sessionId]?.webViewPresentation, "split")

        // The web view mounts; a URL and back/forward/reload reach it, and the engine
        // keeps the page after each (it clears it before each navigation).
        let webView = DeviceWebViewDouble()
        webView.consoleLogs = [
            KoeCode.ConsoleLogEntry(level: "log", message: "hola", url: "", timestamp: Date(timeIntervalSince1970: 1_000)),
            KoeCode.ConsoleLogEntry(level: "error", message: "boom 1", url: "", timestamp: Date(timeIntervalSince1970: 1_001)),
            KoeCode.ConsoleLogEntry(level: "error", message: "boom 2", url: "", timestamp: Date(timeIntervalSince1970: 1_002.25)),
        ]
        sinks.webViews[sessionId] = webView
        let setsBefore = rig.rpcs.count(RPCMethods.SessionSetWebView.name)
        let navigate = try await rig.run("navegar", expecting: 4)
        for result in navigate { XCTAssertFalse(result.isError, "\(result)") }
        XCTAssertEqual(webView.actions, ["load http://localhost:5173/y", "back", "forward", "reload"])
        XCTAssertEqual(sinks.presented.last?.url, URL(string: "http://localhost:5173/y"))
        let results = rig.results()
        XCTAssertTrue(results.contains { $0.result?["url"] == .string("http://localhost:5173/y") })
        for action in ["back", "forward", "reload"] {
            XCTAssertTrue(results.contains { $0.result?["nav_action"] == .string(action) }, action)
        }
        let sets = rig.rpcs.calls(RPCMethods.SessionSetWebView.name).dropFirst(setsBefore)
        XCTAssertEqual(sets.count, 4, "session.set_web_view after each navigation")
        for set in sets {
            guard case .map(let view)? = set.params["web_view"] else { return XCTFail("no web_view in \(set.params)") }
            XCTAssertEqual(view["url"], .string("http://localhost:5173/y"))
            XCTAssertEqual(view["title"], .string("Vista"))
        }
        let navigated = try await rig.engineWebView()
        XCTAssertEqual(navigated?.url, "http://localhost:5173/y")
        XCTAssertEqual(navigated?.title, "Vista")

        // A whole iPhone screen, as bytes that fit the frame (a PNG would not: «result larger
        // than max_frame_bytes»); the console filtered, and cleared.
        let capture = try await rig.run("capturar", expecting: 2)
        XCTAssertFalse(capture[0].isError, "\(capture[0])")
        let shot = try XCTUnwrap(rig.results().first { $0.result?["mime_type"] != nil })
        XCTAssertEqual(shot.result?["mime_type"], .string("image/jpeg"))
        guard case .binary(let jpeg)? = shot.result?["image"] else { return XCTFail("bytes, not base64: \(shot)") }
        XCTAssertLessThanOrEqual(jpeg.count, PromptImageEncoding.budget)
        XCTAssertEqual(jpeg.prefix(2), Data([0xFF, 0xD8]), "a JPEG")
        XCTAssertEqual(capture[0].images, [jpeg.base64EncodedString()])
        XCTAssertFalse(capture[1].isError, "\(capture[1])")
        XCTAssertTrue(capture[1].text.contains("boom 2"), "\(capture[1])")
        XCTAssertFalse(capture[1].text.contains("boom 1"), "limit 1: the last one")
        XCTAssertFalse(capture[1].text.contains("hola"), "level error only")
        XCTAssertTrue(webView.consoleLogs.isEmpty, "clear empties the buffer")

        // Open_session of T shows T here as a tap does, with chat.watch of T.
        let watchesBefore = rig.rpcs.calls(RPCMethods.ChatWatch.name).count
        let switched = try await rig.run("cambiar", expecting: 1)
        XCTAssertFalse(switched[0].isError, "\(switched[0])")
        XCTAssertTrue(switched[0].text.contains("device_switched: true"), "\(switched[0])")
        try await waitUntil(5, "AppState shows T") { rig.appState.activeSessionId == rig.otherSessionId }
        try await waitUntil(5, "chat.watch of T") {
            rig.rpcs.calls(RPCMethods.ChatWatch.name).dropFirst(watchesBefore)
                .contains { $0.params["session_ids"] == .array([.string(EngineID.wire(rig.otherSessionId))]) }
        }
        XCTAssertTrue(rig.results().contains { $0.result?["selected"] == .bool(true) })

        // One rpc_result per device rpc.
        let ids = rig.results().map(\.id)
        XCTAssertEqual(ids.count, Set(ids).count, "never two answers to one call: \(ids)")
        XCTAssertEqual(sinks.copied.count, 1)
    }

    /// The agent's `open_file` from a session the user writes to on the iPhone or the iPad opens
    /// there, in the session's Files (the engine's rule takes the client of the last prompt, which
    /// now announces `editor`; before, it went on to this computer). `get_editor_state` reads what
    /// the Files show, and a file outside the session's folder opens there too, by the path the
    /// engine serves it at.
    @MainActor
    func testTheAgentsOpenFileOpensInTheiPhonesFiles() async throws {
        let rig = try await deviceRig()
        let sinks = rig.sinks
        let folder = try XCTUnwrap(sinks.sessionFolder(rig.sessionId), "the phone knows S's folder")
        let readme = folder.appendingPathComponent("README.md").standardizedFileURL
        sinks.editors[rig.sessionId] = EditorSnapshot(fileURL: readme, workingDirectory: folder, state: nil)

        let opened = try await rig.run("archivo", expecting: 2)
        XCTAssertFalse(opened[0].isError, "\(opened[0])")
        XCTAssertTrue(opened[0].text.contains("Target: Test iPhone"), "\(opened[0])")
        XCTAssertEqual(sinks.openedFiles.map(\.sessionId), [rig.sessionId])
        XCTAssertEqual(sinks.openedFiles.first?.fileURL, readme)
        XCTAssertEqual(sinks.openedFiles.first?.line, 1)
        XCTAssertEqual(sinks.openedFiles.first?.endLine, 1)
        XCTAssertFalse(opened[1].isError, "\(opened[1])")
        XCTAssertTrue(opened[1].text.contains("\"relative_path\":\"README.md\""), "\(opened[1])")

        try "fuera\n".write(to: rig.engine.root.appendingPathComponent("fuera.txt"), atomically: true, encoding: .utf8)
        let outside = try await rig.run("fuera", expecting: 1)
        XCTAssertFalse(outside[0].isError, "\(outside[0])")
        XCTAssertEqual(sinks.openedFiles.count, 2)
        let file = try XCTUnwrap(sinks.openedFiles.last?.fileURL)
        XCTAssertEqual(file.lastPathComponent, "fuera.txt")
        let files = rig.connection.fileExplorers.dataSource(for: rig.sessionId)
        let saved = await files.writeFile(at: file, content: "guardado\n", replacing: nil)
        XCTAssertTrue(saved.isSaved)
        let read = await files.readFile(at: file)
        XCTAssertEqual(read.text, "guardado\n")

        // Followed too, outside the session's folder, and again on each new connection.
        var told = 0
        let watch = await files.watchFile(file) { told += 1 }
        try "del agente\n".write(to: file, atomically: true, encoding: .utf8)
        try await waitUntil(15, "files.changed of a file outside") { told > 0 }
        try "guardado\n".write(to: file, atomically: true, encoding: .utf8)
        try await waitUntil(15, "files.changed again") { told > 1 }
        let beforeRestart = told

        // The engine starts again: it refuses the file, and says so, until the agent opens it again.
        try rig.engine.kill()
        try await waitUntil(5, "the phone notices the engine is gone") { !rig.connection.isConnected }
        try rig.engine.start(reusingPort: true)
        try await ensureTCPListening(rig.engine)
        try await waitUntil(15, "the phone is back") { rig.connection.isConnected }
        try await waitUntil(15, "the open file is read again") { told > beforeRestart }
        watch?.stop()
        let refused = await files.writeFile(at: file, content: "tras el reinicio\n", replacing: nil)
        XCTAssertEqual(refused, .failed(message: L10n.filesErrorOutside))
        XCTAssertEqual(try String(contentsOf: file, encoding: .utf8), "guardado\n")

        try await waitUntil(15, "the other device is back") { await rig.other.state.isConnected }
        do {
            _ = try await rig.other.call(RPCMethods.SessionStart.self, .init(sessionID: EngineID.wire(rig.sessionId)),
                                         timeout: .seconds(10))
        } catch EngineRPCError.engine(let error) where error.code == .conflict {} // the engine reopened it by itself
        try await waitUntil(20, "the session is running and idle") {
            let session = try await rig.other.engineSession(EngineID.wire(rig.sessionId))
            return session?.status == .running && session?.activity == .idle
        }
        let again = try await rig.run("fuera", expecting: 2)
        XCTAssertFalse(again[1].isError, "\(again[1])")
        let savedAgain = await files.writeFile(at: file, content: "tras el reinicio\n", replacing: nil)
        XCTAssertTrue(savedAgain.isSaved)
        XCTAssertEqual(try String(contentsOf: file, encoding: .utf8), "tras el reinicio\n")

        // Removed, the engine does not make it again: the panel keeps the text and says why.
        guard case .saved(let version) = savedAgain else { return }
        try FileManager.default.removeItem(at: file)
        guard case .failed = await files.writeFile(at: file, content: "mío\n", replacing: version) else {
            return XCTFail("a removed file outside the folder was not refused")
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
    }

    /// A device rpc the iPhone does not serve (`browser.open_url`) gets `unknown_method` from the
    /// core. A connection that announces `open_url` (so the engine sends it here) and no web view.
    @MainActor
    func testDeviceRPCsTheiPhoneDoesNotServeGetUnknownMethod() async throws {
        let rig = try await deviceRig(deviceCapabilities: [.openURL])
        let results = try await rig.run("ajenas", expecting: 1)
        XCTAssertEqual(results.map(\.tool), ["open_webview"])
        for result in results { XCTAssertTrue(result.isError, "\(result)") }
        let errors = rig.results().compactMap(\.error)
        XCTAssertEqual(errors.map(\.code), [.unknownMethod], "\(errors)")
        XCTAssertTrue(errors.contains { $0.message.contains(RPCMethods.BrowserOpenURL.name) }, "\(errors)")
        XCTAssertTrue(rig.sinks.isUntouched)
    }

    // MARK: Helpers

    /// An engine running the fake claude with the device tool turns, a project with two running
    /// sessions (S «agente», T «otra») made by another client, and the phone connected with
    /// the sink doubles, showing S. `turns` replaces the fake claude's turns, and
    /// `mirrorFamilies` the port mirror's addresses.
    @MainActor
    func deviceRig(deviceCapabilities: [DeviceCapability] = HostDeviceRPCs.deviceCapabilities,
                   turns: [String: [[String: Any]]] = IOSClientScenarios.deviceToolTurns,
                   mirrorFamilies: EngineLoopbackMirror.Families = .both) async throws -> IOSDeviceRig {
        let mcpOut = FileManager.default.temporaryDirectory.appendingPathComponent("koe-ios-mcp-\(UUID().uuidString).jsonl")
        addTeardownBlock { try? FileManager.default.removeItem(at: mcpOut) }
        let engine = try await startTCPEngine(try agentEngineOptions(script: DeviceAgentScript(turns: turns),
                                                                     mcpOut: mcpOut))
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Dispositivo", on: engine, with: other)
        // `open_file` opens only a file that exists.
        try "# Dispositivo\n".write(to: engine.root.appendingPathComponent("projects/Dispositivo/README.md"),
                                   atomically: true, encoding: .utf8)
        let session = try await createSession("agente", in: project, with: other)
        let target = try await createSession("otra", in: project, with: other)
        let sessionId = try XCTUnwrap(EngineID.app(session.id))
        let otherSessionId = try XCTUnwrap(EngineID.app(target.id))
        try await waitUntil(20, "both sessions running and idle") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return [session.id, target.id].allSatisfy { id in
                list.contains { $0.id == id && $0.status == .running && $0.activity == .idle }
            }
        }

        let appState = AppState()
        let log = IOSTransportLog()
        var configuration = HostConnection.Configuration(primary: try endpoint(engine), identity: paired.device,
                                                         trust: .pinned(paired.engineCertificate),
                                                         client: Self.phoneInfo())
        configuration.deviceCapabilities = deviceCapabilities
        configuration.loopbackMirrorFamilies = mirrorFamilies
        configuration.wrapTransport = { inner in
            let transport = RecordingTransport(inner)
            log.append(transport)
            return transport
        }
        let connection = HostConnection(configuration: configuration, appState: appState)
        addTeardownBlock { await connection.stop() }
        let sinks = DeviceSinksDouble()
        sinks.folders = { [appState] id in
            appState.sessions[id].flatMap { $0.fullPath.isEmpty ? nil : URL(fileURLWithPath: $0.fullPath, isDirectory: true) }
        }
        connection.deviceSinks = sinks
        let rig = IOSDeviceRig(engine: engine, other: other, connection: connection, appState: appState, sinks: sinks,
                               sessionId: sessionId, otherSessionId: otherSessionId, log: log, mcpOut: mcpOut)
        await connection.client.setRPCObserver(rig.rpcs.observer)
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("not connected: \(state)\n\(engine.logSinceStart())") }
        try await waitUntil(10, "S and T in AppState") {
            appState.sessions[sessionId] != nil && appState.sessions[otherSessionId] != nil
        }
        connection.selectSession(sessionId)
        return rig
    }
}

/// The phone's side of a device scenario.
@MainActor
final class IOSDeviceRig {
    let engine: EngineHarness
    let other: EngineClient
    let connection: HostConnection
    let appState: AppState
    let sinks: DeviceSinksDouble
    /// S: the session the prompts go to.
    let sessionId: UUID
    /// T: the one the agent moves the device to.
    let otherSessionId: UUID
    let log: IOSTransportLog
    let mcpOut: URL
    /// Every rpc the phone sent.
    let rpcs = SessionRPCLog()

    init(engine: EngineHarness, other: EngineClient, connection: HostConnection, appState: AppState,
         sinks: DeviceSinksDouble, sessionId: UUID, otherSessionId: UUID, log: IOSTransportLog, mcpOut: URL) {
        self.engine = engine
        self.other = other
        self.connection = connection
        self.appState = appState
        self.sinks = sinks
        self.sessionId = sessionId
        self.otherSessionId = otherSessionId
        self.log = log
        self.mcpOut = mcpOut
    }

    /// Sends `prompt` to S from the phone (`session.send` of `HostConnection`, so the engine
    /// picks it as the session's device) and waits for the `count` tool results of its turn.
    func run(_ prompt: String, expecting count: Int, within seconds: Double = 40) async throws -> [DeviceToolResult] {
        if appState.activeSessionId != sessionId { connection.selectSession(sessionId) }
        let sent = connection.sendPrompt(prompt, isVoice: false)
        XCTAssertNotNil(sent, "the phone shows S")
        do {
            try await waitUntil(seconds, "\(count) MCP results of «\(prompt)»") {
                self.toolResults(forPrompt: prompt).count >= count
            }
        } catch {
            throw IOSClientSetupError("\(error)\n  mcp: \((try? String(contentsOf: mcpOut, encoding: .utf8)) ?? "-")\n"
                                      + engine.logSinceStart())
        }
        return toolResults(forPrompt: prompt)
    }

    func toolResults(forPrompt prompt: String) -> [DeviceToolResult] {
        guard let text = try? String(contentsOf: mcpOut, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap { line in
            guard let object = try? JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any],
                  object["prompt"] as? String == prompt,
                  object["method"] as? String == "tools/call" || object["failure"] != nil else { return nil }
            return DeviceToolResult(object)
        }
    }

    /// The `hello` the phone sent on its first connection.
    func hello() -> Hello? {
        for message in log.sent {
            guard case .binary(let data) = message, let frame = try? Frame.decode(data),
                  case .hello(let hello) = frame.message else { continue }
            return hello
        }
        return nil
    }

    /// Every `rpc_result` the phone sent: its answers to the engine's device rpcs.
    func results() -> [RPCResult] {
        log.sent.compactMap { message in
            guard case .binary(let data) = message, let frame = try? Frame.decode(data),
                  case .rpcResult(let result) = frame.message else { return nil }
            return result
        }
    }

    /// S's `web_view` as a fresh `session.list` gives it.
    func engineWebView() async throws -> WebView? {
        try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            .sessions.first { $0.id == EngineID.wire(sessionId) }?.webView
    }
}

/// The device's sinks, recording instead of touching the system.
@MainActor
final class DeviceSinksDouble: HostDeviceSinks {
    struct Presented: Equatable {
        let sessionId: UUID
        let url: URL
        let title: String?
        let presentation: String?
    }

    private(set) var copied: [String] = []
    private(set) var presented: [Presented] = []
    var webViews: [UUID: DeviceWebViewDouble] = [:]
    /// The sessions whose voice was asked to turn off, and whether the device's voice is on there.
    private(set) var voiceEnded: [UUID] = []
    var voiceIsOn = false

    /// The files the agent opened, and what each session's Files show.
    private(set) var openedFiles: [OpenFileRequest] = []
    var editors: [UUID: EditorSnapshot] = [:]
    /// The sessions' folders, as the app's `AppState` knows them.
    var folders: (UUID) -> URL? = { _ in nil }

    var isUntouched: Bool { copied.isEmpty && presented.isEmpty && openedFiles.isEmpty }

    func copyToClipboard(_ text: String) { copied.append(text) }

    func presentWebView(sessionId: UUID, url: URL, agentURL: URL, title: String?, presentation: String?) {
        presented.append(Presented(sessionId: sessionId, url: url, title: title, presentation: presentation))
    }

    func webView(for sessionId: UUID) -> HostWebView? { webViews[sessionId] }

    func endVoiceMode(sessionId: UUID) -> Bool {
        voiceEnded.append(sessionId)
        return voiceIsOn
    }

    func sessionFolder(_ sessionId: UUID) -> URL? { folders(sessionId) }

    func openInFiles(_ request: OpenFileRequest) { openedFiles.append(request) }

    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot? { editors[sessionId] }
}

/// A web view that records what it is asked to do.
@MainActor
final class DeviceWebViewDouble: HostWebView {
    var canGoBack = true
    var canGoForward = true
    var consoleLogs: [KoeCode.ConsoleLogEntry] = []
    private(set) var actions: [String] = []
    /// The page as an iPhone captures it: a whole screen, of noise so it does not compress.
    let page = PromptImageFixture.noise(width: 1206, height: 2622)

    func load(_ url: URL) -> Bool {
        actions.append("load \(url.absoluteString)")
        return true
    }

    func goBack() -> Bool {
        actions.append("back")
        return true
    }

    func goForward() -> Bool {
        actions.append("forward")
        return true
    }

    func reload() -> Bool {
        actions.append("reload")
        return true
    }

    func snapshot() async -> HostWebViewSnapshot { .captured(page) }
}
