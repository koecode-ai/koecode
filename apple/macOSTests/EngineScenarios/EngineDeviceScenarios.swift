// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// The Mac as a device of the engine. A child engine of the harness
// runs the fake claude, whose turns call the device tools of `koecode mcp` as the CLI does
// (`MCP` steps); the engine sends the device rpcs to the app's connection, which is the real
// `EngineService` with `EngineDeviceRPCHandler` installed over `MacDeviceActions`, on the sink
// doubles of `MacDeviceDoubles.swift`. Nothing of the system is touched: no
// `NSPasteboard.general`, no notification or iCloud alert, no browser.

/// The fake claude's script: each prompt that starts with a key of `turns` runs that turn's
/// `koecode` MCP tool calls, then replies and ends the turn.
struct DeviceAgentScript {
    var turns: [String: [[String: Any]]]

    func write(to url: URL, mcpOut: URL) throws {
        var cases: [String: Any] = [:]
        for (prefix, calls) in turns {
            cases[prefix] = [["mcp": ["out": mcpOut.path, "calls": calls]]]
        }
        let script: [String: Any] = ["turns": [[
            ["prompt_cases": cases, "default": []],
            ["say": "Hecho: {{prompt}}"],
            ["hook": "Stop", "fields": ["stop_hook_active": false]],
        ]]]
        try JSONSerialization.data(withJSONObject: script, options: [.prettyPrinted, .sortedKeys]).write(to: url)
    }

    static func call(_ tool: String, _ arguments: [String: Any] = [:]) -> [String: Any] {
        arguments.isEmpty ? ["name": tool] : ["name": tool, "arguments": arguments]
    }
}

/// One `tools/call` as the fake claude recorded it: the MCP result the agent read.
struct DeviceToolResult: CustomStringConvertible {
    let tool: String
    let isError: Bool
    /// The text blocks, joined by newlines.
    let text: String
    /// The image blocks' base64 data.
    let images: [String]

    init(_ exchange: [String: Any]) {
        tool = exchange["tool"] as? String ?? ""
        let result = exchange["result"] as? [String: Any]
        let content = result?["content"] as? [[String: Any]] ?? []
        text = content.compactMap { $0["text"] as? String }.joined(separator: "\n")
        images = content.filter { $0["type"] as? String == "image" }.compactMap { $0["data"] as? String }
        let failed = exchange["failure"] as? String
        let rpcError = exchange["error"].map { "\($0)" }
        isError = result?["isError"] as? Bool == true || failed != nil || rpcError != nil || result == nil
        if result == nil { failure = failed ?? rpcError ?? "no result" } else { failure = nil }
    }

    private let failure: String?

    var description: String { "\(tool)\(isError ? " (error)" : ""): \(failure ?? text)" }
}

/// The engine, its session, and the app's side of one device scenario.
@MainActor
final class DeviceRig {
    let harness: EngineHarness
    /// The app's connection: `EngineService.engine()` with the handler, or a plain client with it.
    let client: EngineClient
    /// The app's engine service, when the app's connection is the real one.
    let service: EngineService?
    /// The test's own client: it makes the project and the sessions.
    let other: EngineClient
    /// The sinks and the shared actions, all doubles of the Mac.
    let device: MacDeviceRig
    let handler: EngineDeviceRPCHandler
    /// The project's folder, the session's working directory.
    let root: URL
    /// The session the app knows (same id in the app and the engine).
    let sessionId: UUID
    var engineId: String { EngineID.wire(sessionId) }
    /// The fake claude's MCP exchanges, one JSON line each.
    let mcpOut: URL

    init(harness: EngineHarness, client: EngineClient, service: EngineService?, other: EngineClient,
         device: MacDeviceRig, handler: EngineDeviceRPCHandler, root: URL, sessionId: UUID, mcpOut: URL) {
        self.harness = harness
        self.client = client
        self.service = service
        self.other = other
        self.device = device
        self.handler = handler
        self.root = root
        self.sessionId = sessionId
        self.mcpOut = mcpOut
    }

    var sinks: MacDeviceSinksDouble { device.sinks }

    /// Types `prompt` into an engine session from the app's connection: the engine's «last
    /// prompt» client of the session is the app's.
    func send(_ prompt: String, to engineSession: String? = nil) async throws {
        _ = try await client.call(RPCMethods.SessionSend.self,
                                  .init(sessionID: engineSession ?? engineId,
                                        messageID: UUID().uuidString.lowercased(), text: prompt),
                                  timeout: .seconds(10))
    }

    /// The `tools/call` results the fake claude recorded for the turn of `prompt`, in order.
    func toolResults(forPrompt prompt: String) -> [DeviceToolResult] {
        guard let text = try? String(contentsOf: mcpOut, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap { line in
            guard let data = line.data(using: .utf8),
                  let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  object["prompt"] as? String == prompt else { return nil }
            if object["method"] as? String == "tools/call" || object["failure"] != nil {
                return DeviceToolResult(object)
            }
            return nil
        }
    }

    /// Sends `prompt` and waits for the `count` tool results of its turn.
    func run(_ prompt: String, expecting count: Int, to engineSession: String? = nil,
             within seconds: Double = 40) async throws -> [DeviceToolResult] {
        try await send(prompt, to: engineSession)
        return try await waitForResults(of: prompt, count: count, within: seconds)
    }

    func waitForResults(of prompt: String, count: Int, within seconds: Double = 40) async throws -> [DeviceToolResult] {
        try await waitUntil(seconds, "\(count) MCP results of «\(prompt)»\n\(harness.fakeClaudeLog())") {
            self.toolResults(forPrompt: prompt).count >= count
        }
        return toolResults(forPrompt: prompt)
    }

}

@MainActor
extension EngineScenarios {
    /// A child engine running `script`, a project with one running session made in it, and the
    /// app's connection with the device handler over the doubles. With `appCapabilities` nil
    /// the connection is the app's own (`EngineService` adopting the harness's engine, as
    /// `MacOSServices` wires it); otherwise a plain client with the handler that announces only
    /// those device capabilities.
    func deviceRig(_ script: DeviceAgentScript, appCapabilities: [DeviceCapability]? = nil) async throws -> DeviceRig {
        let scratch = try engineScratchFolder()
        let mcpOut = scratch.appendingPathComponent("mcp.jsonl")
        let scriptURL = scratch.appendingPathComponent("script.json")
        try script.write(to: scriptURL, mcpOut: mcpOut)
        var options = EngineHarness.Options()
        options.fakeClaudeScript = scriptURL
        options.requiresFakeClaude = true
        let harness = try startEngine(options)

        let other = sessionClient(on: harness, name: "other")
        let connected = await other.connect()
        guard connected.isConnected else {
            throw TimedOut(what: "connecting to the engine: \(connected)\n\(harness.logSinceStart())")
        }

        let root = harness.root.appendingPathComponent("projects/devices", isDirectory: true)
        try FileManager.default.createDirectory(at: root.appendingPathComponent("Sources", isDirectory: true),
                                                withIntermediateDirectories: true)
        try "import Foundation\n\nlet answer = 42\nprint(answer)\n"
            .write(to: root.appendingPathComponent("Sources/main.swift"), atomically: true, encoding: .utf8)
        let project = try await other.call(RPCMethods.ProjectCreate.self,
                                           .init(name: "Devices", rootDirectory: root.path), timeout: .seconds(10)).project
        let created = try await other.call(RPCMethods.SessionCreate.self,
                                           .init(projectID: project.id, name: "agente"), timeout: .seconds(10)).session
        let sessionId = try XCTUnwrap(UUID(uuidString: created.id), "engine session id \(created.id)")
        try await waitUntilRunning(created.id, on: other)

        let device = MacDeviceRig(sessions: [sessionId: root])
        let known = sessionId
        let handler = EngineDeviceRPCHandler(actions: device.actions) { $0 == known }

        let client: EngineClient
        var service: EngineService?
        if let appCapabilities {
            var timing = EngineClientConfiguration.Timing()
            timing.reconnectInitialDelay = .milliseconds(100)
            timing.reconnectMaxDelay = .seconds(1)
            client = EngineClient(configuration: EngineClientConfiguration(
                transportFactory: EngineUnixTransport.factory(socketPath: harness.socketPath),
                client: ClientInfo(kind: .macApp, deviceName: "app", appVersion: "test",
                                   osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
                capabilities: EngineDeviceRPCHandler.capabilities, deviceCapabilities: appCapabilities,
                timing: timing))
            addTeardownBlock { await client.disconnect() }
            await handler.install(on: client)
            let state = await client.connect()
            guard state.isConnected else { throw TimedOut(what: "the app's client: \(state)") }
        } else {
            let appService = makeService(on: harness)
            // As MacOSServices.configureServices: before the first connection.
            appService.deviceRPCHandler = handler
            client = try await appService.engine()
            XCTAssertEqual(appService.launchedPIDs, [], "the service adopts the harness's engine")
            service = appService
        }

        return DeviceRig(harness: harness, client: client, service: service, other: other, device: device,
                     handler: handler, root: root, sessionId: sessionId, mcpOut: mcpOut)
    }

    func waitUntilRunning(_ engineSession: String, on client: EngineClient) async throws {
        try await waitUntil(20, "the engine session ready") {
            let list = try await client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            guard let session = list.sessions.first(where: { $0.id == engineSession }) else { return false }
            return session.status == .running && session.activity == .idle
        }
    }

    // MARK: On the Mac

    func testDeviceToolsOfAnEngineSessionReachTheMacSinks() async throws {
        let script = DeviceAgentScript(turns: ["mac-tools": [
            DeviceAgentScript.call("copy_to_clipboard", ["text": "let answer = 42 ✓"]),
            DeviceAgentScript.call("open_webview", ["url": "http://localhost:5173/docs"]),
            DeviceAgentScript.call("open_file", ["path": "Sources/main.swift", "line": 3]),
            DeviceAgentScript.call("get_editor_state"),
        ]])
        let rig = try await deviceRig(script)
        let file = rig.root.appendingPathComponent("Sources/main.swift")

        // The app's hello (what EngineService's client announces). The engine
        // routing every tool below to it, and the web view tools without an iPhone
        // reaching the handler (not «no client has the capability»), is the engine's side.
        let hello = await rig.client.configuration
        // Its own engine's pages load as they are: no loopback tunnel, unlike a remote engine's.
        XCTAssertEqual(hello.capabilities, [.deviceRPC])
        XCTAssertEqual(Set(hello.deviceCapabilities),
                       [.clipboard, .openURL, .editor, .webview, .screenshot, .consoleLogs, .selectSession, .voiceEnd])

        rig.sinks.editors[rig.sessionId] = EditorSnapshot(
            fileURL: file, workingDirectory: rig.root,
            state: MonacoEditorState(line: 3, column: 5, selectionStartLine: 3, selectionStartColumn: 5,
                                     selectionEndLine: 3, selectionEndColumn: 11, selectedText: "answer",
                                     language: "swift"))

        let results = try await rig.run("mac-tools", expecting: 4)
        XCTAssertEqual(results.map(\.tool),
                       ["copy_to_clipboard", "open_webview", "open_file", "get_editor_state"])
        for result in results { XCTAssertFalse(result.isError, "\(result)") }

        // The exact text in the Mac's clipboard.
        XCTAssertEqual(rig.sinks.copied, ["let answer = 42 ✓"])
        XCTAssertTrue(results[0].text.hasPrefix("Copied 17 characters to clipboard on: "), "\(results[0])")

        // No iPhone, so the system browser (the Mac has no web view).
        XCTAssertEqual(rig.sinks.openedURLs, [URL(string: "http://localhost:5173/docs")!])
        XCTAssertTrue(results[1].text.hasPrefix("Web view opened: http://localhost:5173/docs"), "\(results[1])")
        XCTAssertEqual(rig.device.clearedWebViews, [rig.sessionId])

        // The app's editor gets the file at its line; the path resolved comes back.
        let opened = try XCTUnwrap(rig.sinks.openedFiles.first)
        XCTAssertEqual(rig.sinks.openedFiles.count, 1)
        XCTAssertEqual(opened.sessionId, rig.sessionId)
        XCTAssertEqual(opened.fileURL.resolvingSymlinksInPath().path, file.resolvingSymlinksInPath().path)
        XCTAssertEqual(opened.line, 3)
        XCTAssertNil(opened.endLine)
        XCTAssertTrue(results[2].text.hasPrefix("Opened "), "\(results[2])")
        XCTAssertTrue(results[2].text.contains("Sources/main.swift at line 3"), "\(results[2])")

        // …and editor.state gives the Mac's editor.
        let state = try XCTUnwrap(try JSONSerialization.jsonObject(with: Data(results[3].text.utf8)) as? [String: Any],
                                  "\(results[3])")
        XCTAssertEqual(state["open"] as? Bool, true)
        XCTAssertEqual(state["relative_path"] as? String, "Sources/main.swift")
        XCTAssertEqual(state["language"] as? String, "swift")
        let cursor = try XCTUnwrap(state["cursor"] as? [String: Any])
        XCTAssertEqual(cursor["line"] as? Int, 3)
        XCTAssertEqual(cursor["column"] as? Int, 5)
        let selection = try XCTUnwrap(state["selection"] as? [String: Any])
        XCTAssertEqual(selection["text"] as? String, "answer")
    }

    func testBrowserOpenURLOpensTheMacBrowser() async throws {
        // A connection without a web view: the engine's open_webview falls back to
        // browser.open_url, which the same handler takes to the same sink.
        let script = DeviceAgentScript(turns: ["browser": [
            DeviceAgentScript.call("open_webview", ["url": "https://example.com/guia"]),
        ]])
        let rig = try await deviceRig(script, appCapabilities: [.clipboard, .openURL, .editor])

        let results = try await rig.run("browser", expecting: 1)
        XCTAssertFalse(results[0].isError, "\(results[0])")
        XCTAssertEqual(rig.sinks.openedURLs, [URL(string: "https://example.com/guia")!])
        XCTAssertTrue(results[0].text.contains("Opened in the user's default browser on the Mac"), "\(results[0])")
    }

    // MARK: Without an iPhone

    func testWithoutAniPhoneTheWebviewToolsGiveTodaysError() async throws {
        let script = DeviceAgentScript(turns: ["sin-iphone": [
            DeviceAgentScript.call("webview_screenshot"),
            DeviceAgentScript.call("webview_console_logs"),
            DeviceAgentScript.call("webview_navigate", ["action": "reload"]),
        ]])
        let rig = try await deviceRig(script)

        let results = try await rig.run("sin-iphone", expecting: 3)
        XCTAssertEqual(results.map(\.tool), ["webview_screenshot", "webview_console_logs", "webview_navigate"])
        for result in results {
            XCTAssertTrue(result.isError, "\(result)")
            XCTAssertTrue(result.text.contains(MacDeviceActionError.noRemoteWebviewMessage), "\(result)")
        }
        XCTAssertTrue(rig.sinks.isUntouched)
    }

    /// An agent's `open_session` while the user talks to it on the Mac (Koe's «llévame a ella»):
    /// the engine asks the Mac, the client of the session's last prompt, to show the session; the
    /// window moves and the tool says so.
    func testOpenSessionMovesTheMacToTheSession() async throws {
        let script = DeviceAgentScript(turns: ["llevame": [
            DeviceAgentScript.call("open_session", ["session": "agente"]),
        ]])
        let rig = try await deviceRig(script)

        let results = try await rig.run("llevame", expecting: 1)
        XCTAssertFalse(results[0].isError, "\(results[0])")
        XCTAssertTrue(results[0].text.contains("device_switched: true"), "\(results[0])")
        XCTAssertEqual(rig.sinks.selectedSessions, [rig.sessionId])
    }

    // MARK: Edge cases

    func testASessionTheAppDoesNotKnowTouchesNothing() async throws {
        let script = DeviceAgentScript(turns: ["ajena": [
            DeviceAgentScript.call("copy_to_clipboard", ["text": "nada"]),
        ]])
        let rig = try await deviceRig(script)
        // A second session of the project, made by another client: the app does not know it.
        let known = try await rig.other.engineSession(rig.engineId)
        let projectId = try XCTUnwrap(known?.projectID)
        let stranger = try await rig.other.call(RPCMethods.SessionCreate.self,
                                                .init(projectID: projectId, name: "ajena"),
                                                timeout: .seconds(10)).session
        try await waitUntilRunning(stranger.id, on: rig.other)

        let results = try await rig.run("ajena", expecting: 1, to: stranger.id)
        for result in results {
            XCTAssertTrue(result.isError, "\(result)")
            XCTAssertTrue(result.text.contains("session not found"), "\(result)")
        }
        XCTAssertTrue(rig.sinks.isUntouched)
    }
}

extension DeviceRig {
}
