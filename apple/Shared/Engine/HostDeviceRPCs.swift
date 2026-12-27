// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreGraphics
import Foundation
import KoeWire

// What the device rpcs do on the iPhone and the iPad, once the shared
// `EngineDeviceRPCHandler` checked them, through sinks that are the system's in the app
// (`IOSDeviceSinks`) and doubles in the tests. It compiles in the macOS target so
// `macOSTests` drives it.

/// The capture of a web view, as the sink gives it.
enum HostWebViewSnapshot: Sendable, Equatable {
    /// The page is not mounted yet: there is nothing to capture.
    case notReady
    /// The capture failed.
    case failed
    /// The page as shown, at the screen's resolution; `webview.screenshot` encodes it
    /// (`PromptImageEncoding`).
    case captured(CGImage)
}

/// One session's web view open on this device (`WebViewState`, through `WebViewRegistry`).
@MainActor
protocol HostWebView: AnyObject {
    var canGoBack: Bool { get }
    var canGoForward: Bool { get }
    /// What `console.*` and the uncaught errors of the page logged, oldest first.
    var consoleLogs: [ConsoleLogEntry] { get set }
    /// Loads `url` in this same web view; false while it is not ready to (it then opens
    /// through the presentation, as `webview.open`).
    @discardableResult func load(_ url: URL) -> Bool
    /// False when there is no page to go to, or the web view is not ready.
    func goBack() -> Bool
    func goForward() -> Bool
    /// False while the web view is not ready.
    func reload() -> Bool
    func snapshot() async -> HostWebViewSnapshot
}

/// Where the device rpcs take effect.
@MainActor
protocol HostDeviceSinks: AnyObject {
    /// Writes `text` to the device's clipboard.
    func copyToClipboard(_ text: String)
    /// Shows a web page for a session: `url` is the one this device loads
    /// (`HostDeviceRPCs.loadedURL`); `agentURL` is the agent's, as the engine keeps it in the
    /// session's `web_view`.
    func presentWebView(sessionId: UUID, url: URL, agentURL: URL, title: String?, presentation: String?)
    /// The web view open for a session on this device, if any.
    func webView(for sessionId: UUID) -> HostWebView?
    /// Turns this device's voice mode off when it is on in the session
    /// (`ActionDispatcher.endVoiceModeByAgent`); false when it is not.
    func endVoiceMode(sessionId: UUID) -> Bool
    /// The session's folder on the engine's computer (`ObservedSession.fullPath`); nil while the
    /// device does not know it.
    func sessionFolder(_ sessionId: UUID) -> URL?
    /// Opens a file in the session's Files and brings them on screen, as «Abrir en Archivos» of
    /// the chat does (`OpenInFilesAction`).
    func openInFiles(_ request: OpenFileRequest)
    /// What the session's editor shows (`EditorStateRegistry.editorSnapshot`).
    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot?
}

extension HostDeviceSinks {
    // Sinks that only show pages have no voice to turn off and no Files: their connection does
    // not announce `editor`, so the engine never asks them.
    func endVoiceMode(sessionId: UUID) -> Bool { false }
    func sessionFolder(_ sessionId: UUID) -> URL? { nil }
    func openInFiles(_ request: OpenFileRequest) {}
    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot? { nil }
}

/// What a connection's own device sinks (`HostConnection.Configuration.makeDeviceSinks`) learn
/// from it, read at each call: what its loopback tunnels need (the Mac's pages of a remote
/// engine).
@MainActor
struct HostDeviceContext {
    /// The `engine_id` of the last authenticated `welcome`; nil before the first.
    var engineID: () -> String? = { nil }
    /// Whether the last `welcome` announced `localhost_tunnel`.
    var offersLoopbackTunnel: () -> Bool = { false }
    /// Whether the engine lets this device's tunnels in now: an authenticated connection is
    /// up, and the device is neither revoked nor let go of.
    var tunnelsUsable: () -> Bool = { false }
    /// Opens a loopback tunnel to the engine's computer (`HostConnection.tunnelDialer`).
    var openTunnel: @Sendable (UInt16) async throws -> any EngineBridgeStream = { _ in
        throw EngineTunnelError.unavailable
    }
    /// `session.set_web_view` on the engine, with the URL the agent gave (as `HostDeviceRPCs`
    /// keeps it).
    var setWebView: @MainActor (UUID, WebView) async -> Void = { _, _ in }
}

/// What the iPhone and the iPad do with the device rpcs `EngineDeviceRPCHandler` checked: the
/// effects go to `sinks`, and the session's web view is kept in the engine.
@MainActor
final class HostDeviceRPCs: EngineDeviceSinks {
    /// `hello.device_capabilities`. `editor`: the
    /// iPhone and the iPad have the session's Files, where `open_file` opens.
    nonisolated static let deviceCapabilities: [DeviceCapability] = [
        .webview, .screenshot, .consoleLogs, .clipboard, .selectSession, .voiceEnd, .editor,
    ]

    /// Where the rpcs take effect; nil answers `unavailable` (the app has not wired them).
    var sinks: HostDeviceSinks?

    /// Whether the engine announced `localhost_tunnel`, for a device that reaches the engine's
    /// localhost through its port mirror (the iPhone and the iPad); nil on the engine's own
    /// computer (the Mac with its local engine), whose localhost is the engine's.
    private let offersLoopbackTunnel: (@MainActor () -> Bool)?
    /// The URL this device loads for an agent's URL when it is not the engine's computer; nil:
    /// the port mirror's (`LoopbackHost.mirrorable`). The Mac with a remote engine loads the
    /// engine's loopback under the engine's alias, through its loopback proxy.
    private let remoteURL: (@MainActor (URL) -> URL)?
    /// `session.set_web_view` on the engine, with the URL the agent gave.
    private let setWebView: @MainActor (UUID, WebView) async -> Void
    /// Shows a session as a tap in the list does.
    private let select: @MainActor (UUID) -> Void

    /// The last web view each session got through these rpcs, as the agent gave it: the
    /// engine clears the session's `web_view` before each open and navigation
    /// (`clearWebView`), and a navigation sets it again with the same title and presentation.
    private var lastWebViews: [UUID: WebView] = [:]

    init(offersLoopbackTunnel: (@MainActor () -> Bool)?,
         remoteURL: (@MainActor (URL) -> URL)? = nil,
         setWebView: @escaping @MainActor (UUID, WebView) async -> Void,
         selectSession: @escaping @MainActor (UUID) -> Void) {
        self.offersLoopbackTunnel = offersLoopbackTunnel
        self.remoteURL = remoteURL
        self.setWebView = setWebView
        self.select = selectSession
    }

    var deviceCapabilities: [DeviceCapability] { Self.deviceCapabilities }
    var isWired: Bool { sinks != nil }

    /// What a host let go of held.
    func reset() {
        lastWebViews = [:]
    }

    // MARK: Clipboard and notification

    func copyToClipboard(sessionId: UUID, text: String) async throws {
        try wired().copyToClipboard(text)
    }

    // MARK: Web view

    func openWebview(sessionId: UUID, url: EngineDeviceURL, title: String?, presentation: String?)
        async throws -> WebviewOpenResult {
        let sinks = try wired()
        let loaded = loadedURL(url.url)
        // An explicit request targets the live document even if the last request
        // had this URL. A link may have taken that document elsewhere since.
        sinks.webView(for: sessionId)?.load(loaded)
        sinks.presentWebView(sessionId: sessionId, url: loaded, agentURL: url.url, title: title,
                             presentation: presentation)
        await keep(WebView(url: url.raw, title: title, presentation: presentation), for: sessionId)
        // The preview is open and says the engine must be updated; the agent is told the same.
        try requireTunnel(for: loaded)
        return WebviewOpenResult(url: loaded.absoluteString)
    }

    /// The URL this device loads for the agent's: as it is, but for the loopback forms the
    /// port mirror does not listen on, which become `localhost` (`LoopbackHost.mirrorable`), or
    /// what `remoteURL` makes of it. On the engine's own computer every URL loads as it is.
    func loadedURL(_ url: URL) -> URL {
        guard offersLoopbackTunnel != nil else { return url }
        return remoteURL?(url) ?? LoopbackHost.mirrorable(url)
    }

    /// Where a link of this engine's sessions, processes or terminals goes. A page of the engine's
    /// computer on a device that is not that computer opens in the app's preview, as `loadedURL`:
    /// only the preview reaches it, through the engine's port mirror, and the system browser
    /// would load this device's own localhost. Every other link, and every link on the engine's
    /// own computer, goes to the system browser as it is.
    func linkDestination(_ url: URL) -> LinkDestination {
        guard offersLoopbackTunnel != nil, EngineLoopbackMirror.Conditions.isLoopbackPage(url) else {
            return .browser(url)
        }
        return .preview(loadedURL(url))
    }

    /// Where `linkDestination` sends a link.
    enum LinkDestination: Equatable {
        /// The app's web preview, with the engine's port mirror, at this URL.
        case preview(URL)
        /// The system browser, at this URL.
        case browser(URL)
    }

    /// A page of the engine's localhost needs `localhost_tunnel`: without it the device would load
    /// its own localhost. The preview shows the page that asks to update the engine.
    private func requireTunnel(for url: URL) throws {
        guard let offers = offersLoopbackTunnel, EngineLoopbackMirror.Conditions.isLoopbackPage(url),
              !offers() else { return }
        throw Self.engineWithoutTunnel
    }

    func navigateWebview(sessionId: UUID, url: EngineDeviceURL?, navAction: WebViewNavAction?)
        async throws -> WebviewNavigateResult {
        if let url {
            let last = lastWebViews[sessionId]
            let opened = try await openWebview(sessionId: sessionId, url: url, title: last?.title,
                                              presentation: last?.presentation)
            return WebviewNavigateResult(url: opened.url)
        }
        let sinks = try wired()
        guard let action = navAction else { throw EngineDeviceRPCHandler.noNavigation }
        guard let webView = sinks.webView(for: sessionId) else {
            throw RPCError(code: .unavailable, message: "web view not open for session")
        }
        switch action {
        case .back:
            guard webView.canGoBack, webView.goBack() else { throw Self.failed("no previous page in history") }
        case .forward:
            guard webView.canGoForward, webView.goForward() else { throw Self.failed("no next page in history") }
        case .reload:
            guard webView.reload() else { throw Self.failed("web view not ready") }
        case .unknown(let raw):
            throw EngineDeviceRPCHandler.invalid("unknown nav_action: \(raw)")
        }
        // The page is still open here: the engine's `web_view` says so again.
        if let last = lastWebViews[sessionId] { await keep(last, for: sessionId) }
        return WebviewNavigateResult(navAction: action)
    }

    func screenshot(sessionId: UUID) async throws -> WebviewScreenshotResult {
        guard let webView = try wired().webView(for: sessionId) else { throw Self.noWebView }
        switch await webView.snapshot() {
        case .notReady: throw Self.failed("web view not ready yet")
        case .failed: throw Self.failed("failed to capture snapshot")
        case .captured(let image):
            // At full resolution a screen does not fit a frame as PNG: the result would be
            // refused as larger than max_frame_bytes.
            guard let encoded = PromptImageEncoding.encode(image) else { throw Self.failed("failed to encode snapshot") }
            return WebviewScreenshotResult(image: encoded.data, mimeType: encoded.mimeType)
        }
    }

    func consoleLogs(sessionId: UUID, _ params: WebviewConsoleLogsParams) async throws -> WebviewConsoleLogsResult {
        guard let webView = try wired().webView(for: sessionId) else { throw Self.noWebView }
        let filtered = WebViewBufferFiltering.filterConsole(webView.consoleLogs, level: params.level,
                                                            pattern: params.pattern,
                                                            limit: params.limit.map { Int($0) } ?? 200)
        if params.clear == true { webView.consoleLogs.removeAll() }
        return WebviewConsoleLogsResult(logs: filtered.map {
            KoeWire.ConsoleLogEntry(level: $0.level, message: $0.message,
                                      timestamp: EngineTaskWire.milliseconds($0.timestamp))
        })
    }

    /// The engine keeps the session's web view with the agent's URL, so every client sees it
    /// and the engine's earlier clear does not close it.
    private func keep(_ webView: WebView, for sessionId: UUID) async {
        lastWebViews[sessionId] = webView
        await setWebView(sessionId, webView)
    }

    // MARK: Sessions

    /// `open_session`/`create_session` of the agent: this device shows the session as a tap
    /// in the list would.
    func selectSession(_ sessionId: UUID) async throws {
        select(sessionId)
    }

    // MARK: Editor

    /// `open_file` of the agent: the file in the session's Files, which come on screen. The engine
    /// checked the file can be read on its computer and serves it to the session, also from outside
    /// its folder. A session whose folder is not known yet is refused instead of opening nothing.
    func openFile(sessionId: UUID, _ params: EditorOpenFileParams) async throws -> EditorOpenFileResult {
        let sinks = try wired()
        guard let folder = sinks.sessionFolder(sessionId)?.standardized else {
            throw Self.failed("the session's folder is not known on this device yet")
        }
        let file = folder.resolvingEnginePath(params.path)
        func positive(_ value: Int64?) -> Int? { value.flatMap { $0 > 0 ? Int($0) : nil } }
        sinks.openInFiles(OpenFileRequest(sessionId: sessionId, fileURL: file,
                                          line: positive(params.line), column: positive(params.column),
                                          endLine: positive(params.endLine), endColumn: positive(params.endColumn)))
        return EditorOpenFileResult(resolvedPath: file.path)
    }

    /// `get_editor_state` of the agent: what the session's Files show on this device.
    func editorState(sessionId: UUID) async throws -> EditorStateResult {
        let sinks = try wired()
        return EditorStateResult(report: await sinks.editorSnapshot(sessionId: sessionId).map(EditorReport.init))
    }

    // MARK: Voice

    func endVoiceMode(sessionId: UUID) async throws -> Bool {
        try wired().endVoiceMode(sessionId: sessionId)
    }

    // MARK: Errors

    /// The handler checks `isWired` first; this is for the sinks going away meanwhile.
    private func wired() throws -> HostDeviceSinks {
        guard let sinks else { throw RPCError(code: .unavailable, message: "the device's actions are not available") }
        return sinks
    }

    /// The text of the web view rpcs with no web view open for the session.
    nonisolated static let noWebViewMessage = "web view not open or not visible for this session"
    private static let noWebView = RPCError(code: .unavailable, message: noWebViewMessage)

    /// A page of the engine's localhost with an engine that does not announce `localhost_tunnel`.
    nonisolated static let engineWithoutTunnelMessage =
        "the engine must be updated to preview its localhost on this device"
    private static let engineWithoutTunnel = RPCError(code: .unavailable, message: engineWithoutTunnelMessage)

    private static func failed(_ message: String) -> RPCError {
        RPCError(code: .unavailable, message: message)
    }
}

extension EditorStateResult {
    /// `editor.state`'s answer for what a session's editor shows: closed when nothing is open.
    init(report: EditorReport?) {
        guard let report else {
            self.init(open: false)
            return
        }
        guard let details = report.details else {
            self.init(open: true, path: report.path, relativePath: report.relativePath)
            return
        }
        func position(_ value: EditorReport.Position) -> EditorPosition {
            EditorPosition(line: Int64(value.line), column: Int64(value.column))
        }
        self.init(open: true, path: report.path, relativePath: report.relativePath, language: details.language,
                  cursor: position(details.cursor),
                  selection: EditorSelection(start: position(details.selectionStart), end: position(details.selectionEnd),
                                             isEmpty: details.isEmpty, text: details.text))
    }
}
