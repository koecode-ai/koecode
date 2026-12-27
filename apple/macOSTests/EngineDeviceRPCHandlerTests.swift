// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import class WebKit.WKWebView
import XCTest
@testable import KoeCode

/// The engine's device rpcs on the app's connection: each one
/// over the in-memory engine, through `MacDeviceActions` on the sink doubles. Nothing of the
/// system is touched. The engine sends to the active iPhone/iPad itself, so what
/// reaches the Mac runs on the Mac.
@MainActor
final class EngineDeviceRPCHandlerTests: XCTestCase {
    private let session = UUID()
    private var folder: URL!
    private var rig: MacDeviceRig!
    private var handler: EngineDeviceRPCHandler!
    private var client: EngineClient!
    private var engine: FakeEngine!
    private var nextID = 0
    /// The sessions whose voice the handler was asked to turn off, and what the Mac answers.
    private var voiceEnded: [UUID] = []
    private var voiceIsOn = true

    override func setUp() async throws {
        folder = FileManager.default.temporaryDirectory.appendingPathComponent("device-rpc-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: folder.appendingPathComponent("Sources"), withIntermediateDirectories: true)
        try "let x = 1\n".write(to: folder.appendingPathComponent("Sources/main.swift"), atomically: true, encoding: .utf8)
        rig = MacDeviceRig(sessions: [session: folder])
        let known = session
        handler = EngineDeviceRPCHandler(actions: rig.actions, endVoice: { [unowned self] id in
            self.voiceEnded.append(id)
            return self.voiceIsOn
        }, knowsSession: { $0 == known })
        engine = FakeEngine()
        client = EngineClient(configuration: engine.configuration())
        await handler.install(on: client)
        let state = await client.connect()
        guard case .connected = state else { throw TimedOut(what: "connection: \(state)") }
    }

    override func tearDown() async throws {
        await client?.disconnect()
        if let folder { try? FileManager.default.removeItem(at: folder) }
    }

    private var sessionID: String { session.uuidString.lowercased() }

    /// Sends one device rpc from the engine and waits for its `rpc_result`.
    private func call<M: RPCMethod>(_ method: M.Type, _ params: M.Params) async throws -> RPCResult {
        nextID += 1
        let id = "d\(nextID)"
        let transport = engine.current
        transport?.deliver(Frame(RPC(id: id, M.self, params: params)))
        return try await within(5, "rpc_result \(id)") {
            while true {
                for frame in transport?.sentFrames ?? [] {
                    if case .rpcResult(let result) = frame.message, result.id == id { return result }
                }
                try await Task.sleep(for: .milliseconds(2))
            }
        }
    }

    private func text(_ value: String) -> TextType {
        TextType(code: "agent_text", args: [:], text: value)
    }

    // MARK: Hello

    func testAnnouncedCapabilitiesCoverEveryDeviceRPC() {
        XCTAssertEqual(EngineDeviceRPCHandler.capabilities, [.deviceRPC])
        XCTAssertEqual(Set(handler.deviceCapabilities),
                       [.clipboard, .openURL, .editor, .webview, .screenshot, .consoleLogs, .selectSession, .voiceEnd])
    }

    // MARK: Voice

    func testVoiceEndTurnsVoiceOffInThatSessionAndSaysWhetherItWasOn() async throws {
        let ended = try await call(RPCMethods.VoiceEnd.self, .init(sessionID: sessionID))
        XCTAssertNil(ended.error)
        XCTAssertEqual(try ended.result(RPCMethods.VoiceEnd.self), VoiceEndResult(ended: true))
        XCTAssertEqual(voiceEnded, [session])

        voiceIsOn = false
        let off = try await call(RPCMethods.VoiceEnd.self, .init(sessionID: sessionID))
        XCTAssertEqual(try off.result(RPCMethods.VoiceEnd.self), VoiceEndResult(ended: false))

        // A session this Mac does not show: nothing is asked of its voice.
        let unknown = try await call(RPCMethods.VoiceEnd.self, .init(sessionID: UUID().uuidString.lowercased()))
        XCTAssertEqual(unknown.error?.code, .notFound)
        XCTAssertEqual(voiceEnded, [session, session])
    }

    // MARK: On the Mac

    func testClipboardCopyWritesTheExactText() async throws {
        let result = try await call(RPCMethods.ClipboardCopy.self, .init(sessionID: sessionID, text: "línea 1\nlínea 2"))
        XCTAssertEqual(try result.result(RPCMethods.ClipboardCopy.self), .init(copied: true))
        XCTAssertEqual(rig.sinks.copied, ["línea 1\nlínea 2"])
    }

    func testWebviewOpenWithoutDeviceOpensTheSystemBrowser() async throws {
        let result = try await call(RPCMethods.WebviewOpen.self,
                                    .init(sessionID: sessionID, url: "http://localhost:5173/", title: "App"))
        XCTAssertEqual(try result.result(RPCMethods.WebviewOpen.self).url, "http://localhost:5173/")
        XCTAssertEqual(rig.sinks.openedURLs, [URL(string: "http://localhost:5173/")!])
        XCTAssertEqual(rig.clearedWebViews, [session])
    }

    func testBrowserOpenURLOpensTheSystemBrowser() async throws {
        let result = try await call(RPCMethods.BrowserOpenURL.self, .init(sessionID: sessionID, url: "https://example.com/a"))
        XCTAssertNil(result.error)
        XCTAssertEqual(rig.sinks.openedURLs, [URL(string: "https://example.com/a")!])
    }

    func testOpenFileReachesTheEditorAtItsLine() async throws {
        let result = try await call(RPCMethods.EditorOpenFile.self,
                                    .init(sessionID: sessionID, path: "Sources/main.swift", line: 12, column: 3))
        let expected = folder.appendingPathComponent("Sources/main.swift").standardizedFileURL
        XCTAssertEqual(try result.result(RPCMethods.EditorOpenFile.self).resolvedPath, expected.path)
        let request = try XCTUnwrap(rig.sinks.openedFiles.first)
        XCTAssertEqual(request.sessionId, session)
        XCTAssertEqual(request.fileURL, expected)
        XCTAssertEqual(request.line, 12)
        XCTAssertEqual(request.column, 3)
    }

    func testOpenFileThatDoesNotExistIsNotFound() async throws {
        let result = try await call(RPCMethods.EditorOpenFile.self, .init(sessionID: sessionID, path: "nope.swift"))
        XCTAssertEqual(result.error?.code, .notFound)
        XCTAssertTrue(rig.sinks.openedFiles.isEmpty)
    }

    func testEditorStateReportsTheMacsEditor() async throws {
        let closed = try await call(RPCMethods.EditorState.self, .init(sessionID: sessionID))
        XCTAssertEqual(try closed.result(RPCMethods.EditorState.self), .init(open: false))

        let file = folder.appendingPathComponent("Sources/main.swift")
        rig.sinks.editors[session] = EditorSnapshot(
            fileURL: file, workingDirectory: folder,
            state: MonacoEditorState(line: 4, column: 2, selectionStartLine: 4, selectionStartColumn: 2,
                                     selectionEndLine: 5, selectionEndColumn: 1, selectedText: "x",
                                     language: "swift"))
        let open = try await call(RPCMethods.EditorState.self, .init(sessionID: sessionID))
        let state = try open.result(RPCMethods.EditorState.self)
        XCTAssertTrue(state.open)
        XCTAssertEqual(state.path, file.path)
        XCTAssertEqual(state.relativePath, "Sources/main.swift")
        XCTAssertEqual(state.language, "swift")
        XCTAssertEqual(state.cursor, EditorPosition(line: 4, column: 2))
        XCTAssertEqual(state.selection, EditorSelection(start: EditorPosition(line: 4, column: 2),
                                                        end: EditorPosition(line: 5, column: 1),
                                                        isEmpty: false, text: "x"))
    }

    // MARK: Without a device

    func testWebviewOnlyCallsWithoutDeviceGiveTodaysError() async throws {
        let results = [
            try await call(RPCMethods.WebviewScreenshot.self, .init(sessionID: sessionID)),
            try await call(RPCMethods.WebviewConsoleLogs.self, .init(sessionID: sessionID)),
            try await call(RPCMethods.WebviewNavigate.self, .init(sessionID: sessionID, url: "https://example.com")),
        ]
        for result in results {
            XCTAssertEqual(result.error?.code, .unavailable)
            XCTAssertEqual(result.error?.message, MacDeviceActionError.noRemoteWebviewMessage)
        }
        XCTAssertTrue(rig.sinks.isUntouched)
    }

    // MARK: The Web tab

    func testOpenReturnsToRequestedDocumentAfterFollowingALink() async throws {
        let pages = MacWebPages()
        defer { pages.close(session) }
        let web = HostDeviceRPCs(offersLoopbackTunnel: nil, setWebView: { _, _ in }, selectSession: { _ in })
        web.sinks = MacWebSinks(pages: pages) { _, _, _, _ in }
        func open(_ url: URL) async throws {
            _ = try await web.openWebview(sessionId: session, url: EngineDeviceURL(raw: url.absoluteString, url: url),
                                          title: nil, presentation: nil)
        }
        let first = try XCTUnwrap(URL(string: "data:text/html,first"))
        let second = try XCTUnwrap(URL(string: "data:text/html,second"))
        try await open(first)
        let view = try XCTUnwrap(pages.page(for: session)?.webView)
        func check(_ expected: URL) async {
            let ready = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                MainActor.assumeIsolated { view.url == expected && !view.isLoading }
            }, object: nil)
            await fulfillment(of: [ready], timeout: 5)
            XCTAssertEqual(view.url, expected)
        }
        await check(first)
        try await open(second)
        await check(second)
        view.load(URLRequest(url: first))
        await check(first)
        try await open(second)
        await check(second)
        XCTAssertTrue(pages.page(for: session)?.webView === view)
    }

    func testWithTheWebTabThePageOpensOnTheMacAndItsToolsAnswer() async throws {
        let pages = MacWebPages()
        var presented: [UUID] = []
        var kept: [WebView] = []
        let web = HostDeviceRPCs(offersLoopbackTunnel: nil, setWebView: { _, page in kept.append(page) },
                                 selectSession: { _ in })
        web.sinks = MacWebSinks(pages: pages) { id, _, _, _ in presented.append(id) }
        let sinks = MacEngineDeviceSinks(actions: rig.actions, web: web)
        let url = try XCTUnwrap(URL(string: "about:blank"))

        let opened = try await sinks.openWebview(sessionId: session, url: EngineDeviceURL(raw: url.absoluteString, url: url),
                                                 title: "Vite", presentation: nil)
        XCTAssertEqual(opened.url, "about:blank")
        XCTAssertEqual(pages.page(for: session)?.requestedURL, url)
        XCTAssertEqual(presented, [session])
        XCTAssertEqual(kept.map(\.url), ["about:blank"])
        XCTAssertTrue(rig.sinks.openedURLs.isEmpty, "not the system browser")

        let page = try XCTUnwrap(pages.page(for: session))
        page.consoleLogs = [ConsoleLogEntry(level: "warn", message: "careful", url: "", timestamp: Date())]
        let logs = try await sinks.consoleLogs(sessionId: session, WebviewConsoleLogsParams(sessionID: sessionID))
        XCTAssertEqual(logs.logs.map(\.message), ["careful"])
        let reloaded = try await sinks.navigateWebview(sessionId: session, url: nil, navAction: .reload)
        XCTAssertEqual(reloaded.navAction, .reload)

        pages.close(session)
        do {
            _ = try await sinks.screenshot(sessionId: session)
            XCTFail("a closed page has nothing to capture")
        } catch let error as RPCError {
            XCTAssertEqual(error.message, HostDeviceRPCs.noWebViewMessage)
        }
    }

    // MARK: Edge cases

    func testUnknownSessionOrInvalidParamsTouchNoSink() async throws {
        let stranger = UUID().uuidString.lowercased()
        let results: [(String, RPCResult, RPCErrorCode)] = [
            ("unknown session", try await call(RPCMethods.ClipboardCopy.self, .init(sessionID: stranger, text: "x")), .notFound),
            ("unknown session", try await call(RPCMethods.BrowserOpenURL.self, .init(sessionID: stranger, url: "https://a.b")), .notFound),
            ("not a uuid", try await call(RPCMethods.ClipboardCopy.self, .init(sessionID: "nope", text: "x")), .invalidParams),
            ("empty text", try await call(RPCMethods.ClipboardCopy.self, .init(sessionID: sessionID, text: "")), .invalidParams),
            ("bad url", try await call(RPCMethods.WebviewOpen.self, .init(sessionID: sessionID, url: "not a url")), .invalidParams),
            ("custom scheme", try await call(RPCMethods.BrowserOpenURL.self, .init(sessionID: sessionID, url: "javascript:alert(1)")), .invalidParams),
            ("empty path", try await call(RPCMethods.EditorOpenFile.self, .init(sessionID: sessionID, path: "")), .invalidParams),
            ("no target", try await call(RPCMethods.WebviewNavigate.self, .init(sessionID: sessionID)), .invalidParams),
            ("folder", try await call(RPCMethods.EditorOpenFile.self, .init(sessionID: sessionID, path: "Sources")), .invalidParams),
        ]
        for (what, result, code) in results {
            XCTAssertEqual(result.error?.code, code, what)
        }
        XCTAssertTrue(rig.sinks.isUntouched)
        XCTAssertTrue(rig.clearedWebViews.isEmpty)
    }

    // MARK: Sessions

    /// `open_session` and `create_session` of an agent: the Mac's window shows the session, as a
    /// tap in the list does. One the Mac does not list is not shown, and the engine hears so.
    func testSelectSessionShowsTheSessionOnTheMac() async throws {
        let shown = try await call(RPCMethods.AppSelectSession.self,
                                   .init(sessionID: sessionID, targetSessionID: sessionID))
        XCTAssertNil(shown.error)
        XCTAssertEqual(try shown.result(RPCMethods.AppSelectSession.self), AppSelectSessionResult(selected: true))
        XCTAssertEqual(rig.sinks.selectedSessions, [session])

        let stranger = try await call(RPCMethods.AppSelectSession.self,
                                      .init(sessionID: sessionID, targetSessionID: UUID().uuidString.lowercased()))
        XCTAssertEqual(stranger.error?.code, .notFound)
        XCTAssertEqual(rig.sinks.selectedSessions, [session])
    }
}
