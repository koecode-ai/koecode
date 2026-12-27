// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The Mac as a device of the engine: the device
/// rpcs `EngineDeviceRPCHandler` checked go through `MacDeviceActions`. The engine sends them to
/// the iPhone/iPad active for the session when there is one, so those reaching the Mac run on
/// it. The web preview's go through `web` (the session's Web tab, as on iOS); without it they
/// open the system browser and the tools answer that no device is active.
/// `voice.end` turns the Mac's own voice mode off (`ActionDispatcher.endVoiceModeByAgent`), and
/// `app.select_session` (an agent's `open_session` or `create_session`) shows the session in the
/// window. Methods not announced here get `unknown_method` from `EngineClient`.
@MainActor
final class MacEngineDeviceSinks: EngineDeviceSinks {
    /// What the app's `hello` announces with the handler installed.
    nonisolated static let deviceCapabilities: [DeviceCapability] = [
        .clipboard, .openURL, .editor, .webview, .screenshot, .consoleLogs, .selectSession, .voiceEnd,
    ]

    let actions: MacDeviceActions
    /// The Web tab's pages; nil keeps the system browser.
    let web: HostDeviceRPCs?
    /// Turns the Mac's voice mode off for the agent of a session; false when it is not on there.
    private let endVoice: @MainActor (UUID) -> Bool

    init(actions: MacDeviceActions, web: HostDeviceRPCs? = nil,
         endVoice: @escaping @MainActor (UUID) -> Bool = { _ in false }) {
        self.actions = actions
        self.web = web
        self.endVoice = endVoice
    }

    var deviceCapabilities: [DeviceCapability] { Self.deviceCapabilities }

    // MARK: Clipboard

    func copyToClipboard(sessionId: UUID, text: String) async throws {
        actions.copyToClipboard(text)
    }

    // MARK: Browser and web view

    func openInBrowser(sessionId: UUID, url: URL) async throws {
        actions.openInBrowser(url)
    }

    func openWebview(sessionId: UUID, url: EngineDeviceURL, title: String?, presentation: String?)
        async throws -> WebviewOpenResult {
        if let web {
            return try await web.openWebview(sessionId: sessionId, url: url, title: title, presentation: presentation)
        }
        actions.openWebview(sessionId: sessionId, url: url.url)
        return WebviewOpenResult(url: url.url.absoluteString)
    }

    func navigateWebview(sessionId: UUID, url: EngineDeviceURL?, navAction: WebViewNavAction?)
        async throws -> WebviewNavigateResult {
        if let web {
            return try await web.navigateWebview(sessionId: sessionId, url: url, navAction: navAction)
        }
        if let navAction, !WebViewNavAction.knownCases.contains(navAction) {
            throw EngineDeviceRPCHandler.invalid("unknown nav_action: \(navAction.rawValue)")
        }
        throw Self.rpcError(MacDeviceActionError.noActiveDevice)
    }

    func screenshot(sessionId: UUID) async throws -> WebviewScreenshotResult {
        guard let web else { throw Self.rpcError(MacDeviceActionError.noActiveDevice) }
        return try await web.screenshot(sessionId: sessionId)
    }

    func consoleLogs(sessionId: UUID, _ params: WebviewConsoleLogsParams) async throws -> WebviewConsoleLogsResult {
        guard let web else { throw Self.rpcError(MacDeviceActionError.noActiveDevice) }
        return try await web.consoleLogs(sessionId: sessionId, params)
    }

    // MARK: Editor

    func openFile(sessionId: UUID, _ params: EditorOpenFileParams) async throws -> EditorOpenFileResult {
        do {
            let resolved = try actions.openFile(sessionId: sessionId, path: params.path,
                                                line: params.line.map(Int.init), column: params.column.map(Int.init),
                                                endLine: params.endLine.map(Int.init),
                                                endColumn: params.endColumn.map(Int.init))
            return EditorOpenFileResult(resolvedPath: resolved.path)
        } catch {
            throw Self.rpcError(error)
        }
    }

    func editorState(sessionId: UUID) async throws -> EditorStateResult {
        EditorStateResult(report: await actions.editorState(sessionId: sessionId))
    }

    // MARK: Sessions

    func selectSession(_ sessionId: UUID) async throws {
        do {
            try actions.selectSession(sessionId)
        } catch {
            throw Self.rpcError(error)
        }
    }

    // MARK: Voice

    func endVoiceMode(sessionId: UUID) async throws -> Bool {
        endVoice(sessionId)
    }

    // MARK: Errors

    /// The shared actions' errors, with the texts of the MCP tools.
    static func rpcError(_ error: Error) -> RPCError {
        let message = MacDeviceActionError.message(for: error)
        switch error as? MacDeviceActionError {
        case .noActiveDevice: return RPCError(code: .unavailable, message: message)
        case .sessionNotFound, .fileNotFound: return RPCError(code: .notFound, message: message)
        case .isDirectory: return RPCError(code: .invalidParams, message: message)
        case nil: return RPCError(code: .internal, message: message)
        }
    }
}

extension EngineDeviceRPCHandler {
    /// The Mac's handler, over `MacDeviceActions`.
    convenience init(actions: MacDeviceActions, web: HostDeviceRPCs? = nil,
                     endVoice: @escaping @MainActor (UUID) -> Bool = { _ in false },
                     knowsSession: @escaping @MainActor (UUID) -> Bool) {
        self.init(sinks: MacEngineDeviceSinks(actions: actions, web: web, endVoice: endVoice), knowsSession: knowsSession)
    }
}
