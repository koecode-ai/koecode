// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What a remote engine may ask of the Mac: a notification, the clipboard, a page in the browser, the session's Web tab and a file in its Files,
// with the limits of an engine that is not this computer's. The local engine keeps
// `MacEngineDeviceSinks`.

import AppKit
import Foundation
import KoeWire
import os

/// The effects on the Mac of a remote engine's device rpcs. The app uses
/// `SystemMacRemoteDeviceEffects`; the tests use a double.
@MainActor
protocol MacRemoteDeviceEffects: AnyObject {
    func copyToClipboard(_ text: String)
    /// The system's default browser.
    func openURL(_ url: URL)
}

/// The app's: the system pasteboard and browser.
@MainActor
final class SystemMacRemoteDeviceEffects: MacRemoteDeviceEffects {
    func copyToClipboard(_ text: String) {
        let pasteboard = NSPasteboard.general
        pasteboard.clearContents()
        pasteboard.setString(text, forType: .string)
    }

    func openURL(_ url: URL) {
        NSWorkspace.shared.open(url)
    }
}

/// The Web tab's pages of one remote engine (in `MacWebPages`, with the local engine's): a
/// session's first page gets its store and credential through the engine's loopback proxy
/// before it is made, which takes the proxy's start, so it is prepared ahead of the rpc.
@MainActor
final class MacRemoteWebPages {
    let engine: UUID
    let pages: MacWebPages
    let preview: MacRemotePreview
    /// The tunnel of each session whose first page is about to be made.
    private var prepared: [UUID: MacWebPageTunnel] = [:]
    /// A session's folder on the engine's computer.
    private let folder: @MainActor (UUID) -> URL?

    init(engine: UUID, pages: MacWebPages, preview: MacRemotePreview,
         folder: @escaping @MainActor (UUID) -> URL? = { _ in nil }) {
        self.engine = engine
        self.pages = pages
        self.preview = preview
        self.folder = folder
    }

    /// False when the session's page cannot go through the proxy (no `welcome` yet, or the
    /// proxy cannot listen): it is not made at all.
    func prepare(_ sessionId: UUID) async -> Bool {
        if pages.page(for: sessionId) != nil { return true }
        guard let page = await preview.openPage(engine: engine, session: sessionId) else { return false }
        prepared[sessionId] = MacWebPageTunnel(page: page, preview: preview)
        return true
    }

    /// The pages' sinks for the device rpcs; `didPresent` shows the session's Web tab.
    func sinks(didPresent: @escaping @MainActor (UUID, URL, String?, String?) -> Void) -> MacWebSinks {
        // Held by the sinks (nothing else holds this), which it never holds back.
        MacWebSinks(pages: pages, tunnel: { self.prepared.removeValue(forKey: $0) }, folder: folder, didPresent: didPresent)
    }

    /// The rpcs' view of these pages.
    func web(didPresent: @escaping @MainActor (UUID, URL, String?, String?) -> Void) -> MacRemoteDeviceSinks.Web {
        MacRemoteDeviceSinks.Web(sinks: sinks(didPresent: didPresent)) { await self.prepare($0) }
    }
}

/// The device sinks of one remote engine's connection, so the limits are per engine. Only
/// what makes sense from another computer is announced: the session selection and push are not,
/// and answer `unknown_method`. The web view's rpcs are the iPhone's and the local engine's
/// (`HostDeviceRPCs` over `MacWebSinks`), with the engine's loopback under its alias; the
/// editor's are the iPhone's: the file is the engine's, read and saved through it. `voice.end` turns the Mac's voice mode off when it is on in a
/// session of this engine.
@MainActor
final class MacRemoteDeviceSinks: EngineDeviceSinks {
    nonisolated static let deviceCapabilities: [DeviceCapability] = [
        .clipboard, .openURL, .webview, .screenshot, .consoleLogs, .voiceEnd, .editor,
    ]
    /// Copies, and pages and files opened, served per engine and minute.
    nonisolated static let callsPerMinute = 10
    nonisolated static let maxClipboardBytes = 1 << 20

    /// Where the web view's and the editor's rpcs take effect: the sessions' tabs
    /// (`MacRemoteWebPages`), or doubles in the tests.
    struct Web {
        let sinks: HostDeviceSinks
        /// Readies the session's page to go through the tunnel; false: it cannot.
        let prepare: @MainActor (UUID) async -> Bool
    }

    private let context: HostDeviceContext
    private let effects: MacRemoteDeviceEffects
    /// The web view's rpcs, shared with the iPhone and the local engine, and the editor's, shared
    /// with the iPhone.
    private let webRPCs: HostDeviceRPCs
    private let preparePage: @MainActor (UUID) async -> Bool
    /// Turns the Mac's voice mode off for the agent of a session of this engine.
    private let endVoice: @MainActor (UUID) -> Bool
    private let now: @MainActor () -> Date
    private var copies = RateWindow()
    private var opens = RateWindow()

    init(context: HostDeviceContext, effects: MacRemoteDeviceEffects,
         web: Web? = nil,
         endVoice: @escaping @MainActor (UUID) -> Bool = { _ in false },
         now: @escaping @MainActor () -> Date = Date.init) {
        self.context = context
        self.effects = effects
        self.endVoice = endVoice
        self.now = now
        // The context, not its closures, is captured: it is the main actor's, so it may be.
        webRPCs = HostDeviceRPCs(
            offersLoopbackTunnel: { context.offersLoopbackTunnel() },
            remoteURL: { url in
                guard let engineID = context.engineID(),
                      case .tunnel(let alias) = RemotePreviewURL.load(url, engineID: engineID) else { return url }
                return alias
            },
            setWebView: context.setWebView,
            selectSession: { _ in })
        webRPCs.sinks = web?.sinks
        if let prepare = web?.prepare {
            preparePage = prepare
        } else {
            preparePage = { @MainActor _ in false }
        }
    }

    var deviceCapabilities: [DeviceCapability] { Self.deviceCapabilities }

    // MARK: Voice

    func endVoiceMode(sessionId: UUID) async throws -> Bool {
        endVoice(sessionId)
    }

    // MARK: Clipboard

    func copyToClipboard(sessionId: UUID, text: String) async throws {
        guard text.utf8.count <= Self.maxClipboardBytes else {
            throw EngineDeviceRPCHandler.invalid("text is longer than \(Self.maxClipboardBytes) bytes")
        }
        try copies.admit(at: now(), limit: Self.callsPerMinute)
        effects.copyToClipboard(text)
    }

    // MARK: Browser

    /// `open_url`, by the rule of every link of a remote session (`MacRemoteLink`): a page of
    /// the engine's computer opens in the session's Web tab, through the tunnel; any other in the
    /// system browser. Both count with the pages opened.
    func openInBrowser(sessionId: UUID, url: URL) async throws {
        let link = try Self.requireWebURL(url)
        if case .webTab = link { try await prepare(sessionId) }
        try opens.admit(at: now(), limit: Self.callsPerMinute)
        show(link, sessionId: sessionId)
    }

    /// A link the user clicked in one of the session's views (its terminal, chat, files or plan),
    /// by the same rule as `open_url`, and not counted: the user asked for it.
    func openLink(_ link: MacRemoteLink, sessionId: UUID) async {
        if case .webTab = link, await !preparePage(sessionId) { return }
        show(link, sessionId: sessionId)
    }

    /// A link opened, not the agent's page: the session's `web_view` on its engine stays as it
    /// is, as the iPhone and iPad leave it for a link.
    private func show(_ link: MacRemoteLink, sessionId: UUID) {
        switch link {
        case .browser(let url):
            effects.openURL(url)
        case .webTab(let url):
            webRPCs.sinks?.presentWebView(sessionId: sessionId, url: webRPCs.loadedURL(url), agentURL: url,
                                          title: nil, presentation: nil)
        }
    }

    // MARK: Web view

    /// The session's Web tab, as with the local engine: the engine's loopback loads under its
    /// alias (the result says so), and the session's `web_view` keeps the agent's URL.
    func openWebview(sessionId: UUID, url: EngineDeviceURL, title: String?, presentation: String?)
        async throws -> WebviewOpenResult {
        try Self.requireWebURL(url.url)
        try await prepare(sessionId)
        try opens.admit(at: now(), limit: Self.callsPerMinute)
        return try await webRPCs.openWebview(sessionId: sessionId, url: url, title: title, presentation: presentation)
    }

    /// The same tab navigates; not counted with the pages opened.
    func navigateWebview(sessionId: UUID, url: EngineDeviceURL?, navAction: WebViewNavAction?)
        async throws -> WebviewNavigateResult {
        if let navAction, url == nil, !WebViewNavAction.knownCases.contains(navAction) {
            throw EngineDeviceRPCHandler.invalid("unknown nav_action: \(navAction.rawValue)")
        }
        if let url {
            try Self.requireWebURL(url.url)
            try await prepare(sessionId)
        }
        return try await webRPCs.navigateWebview(sessionId: sessionId, url: url, navAction: navAction)
    }

    func screenshot(sessionId: UUID) async throws -> WebviewScreenshotResult {
        try await webRPCs.screenshot(sessionId: sessionId)
    }

    func consoleLogs(sessionId: UUID, _ params: WebviewConsoleLogsParams) async throws -> WebviewConsoleLogsResult {
        try await webRPCs.consoleLogs(sessionId: sessionId, params)
    }

    // MARK: Editor

    /// The file in the session's Files, which show the engine's files and never this Mac's.
    /// Counted with the pages opened.
    func openFile(sessionId: UUID, _ params: EditorOpenFileParams) async throws -> EditorOpenFileResult {
        try opens.admit(at: now(), limit: Self.callsPerMinute)
        return try await webRPCs.openFile(sessionId: sessionId, params)
    }

    func editorState(sessionId: UUID) async throws -> EditorStateResult {
        try await webRPCs.editorState(sessionId: sessionId)
    }

    private func prepare(_ sessionId: UUID) async throws {
        guard await preparePage(sessionId) else {
            throw RPCError(code: .unavailable, message: "the web view is not available on this device now")
        }
    }

    /// Another computer's `file:` path is never one of this Mac's: only what `MacRemoteLink`
    /// opens, http(s) with a host.
    @discardableResult
    static func requireWebURL(_ url: URL) throws -> MacRemoteLink {
        guard let link = MacRemoteLink(url) else {
            throw EngineDeviceRPCHandler.invalid("only http and https URLs with a host open on this device")
        }
        return link
    }
}

/// Where a link of a remote engine's session goes: the one rule for the links of its terminals
/// and tabs (`MacRemoteTerminalLimits`) and for its engine's `open_url`. Only http and https
/// with a host open: another computer's `file:` path, an app's scheme, `javascript:` or a bare
/// path is never one of this Mac's files or apps. Pure.
nonisolated enum MacRemoteLink: Equatable, Sendable {
    /// A page of the engine's computer (any form `LoopbackHost` takes): the session's Web tab,
    /// which loads it under the engine's alias, through the tunnel. The system browser would
    /// load this Mac's own loopback.
    case webTab(URL)
    /// Any other page, as it is.
    case browser(URL)

    /// Nil: the link opens nothing.
    init?(_ url: URL) {
        guard let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https",
              let host = url.host.map(LoopbackHost.bare), !host.isEmpty else { return nil }
        self = LoopbackHost.isLoopback(host) ? .webTab(url) : .browser(url)
    }

    /// A link as text (a terminal's), trimmed.
    init?(_ text: String) {
        guard let url = URL(string: text.trimmingCharacters(in: .whitespacesAndNewlines)) else { return nil }
        self.init(url)
    }
}

/// The calls served in the last minute; a refused one does not count.
struct RateWindow {
    private var served: [Date] = []

    mutating func admit(at now: Date, limit: Int) throws {
        served.removeAll { now.timeIntervalSince($0) >= 60 }
        guard served.count < limit else {
            throw RPCError(code: .rateLimited, message: "more than \(limit) calls a minute from this engine")
        }
        served.append(now)
    }
}
