// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

// The device rpcs the engine sends a client when an agent calls `copy_to_clipboard`,
// `open_webview`, `open_file`…, on the Mac and on the iPhone and the iPad.
// One handler for both: it registers the methods, checks the
// session and the parameters, and hands what passed to the device's `EngineDeviceSinks`
// (`MacEngineDeviceSinks` over `MacDeviceActions` on the Mac, `HostDeviceRPCs` on the
// iPhone, doubles in the tests).

/// A URL an rpc gave, checked as http(s) or file, with the text the agent wrote.
struct EngineDeviceURL: Sendable, Equatable {
    let raw: String
    let url: URL
}

/// What a device does with each rpc once `EngineDeviceRPCHandler` checked it. Only the
/// methods of `deviceCapabilities` are registered; the others answer `unknown_method`.
@MainActor
protocol EngineDeviceSinks: AnyObject {
    /// `hello.device_capabilities`; it also says which rpcs are registered.
    var deviceCapabilities: [DeviceCapability] { get }
    /// False answers `unavailable` (the app has not wired the device's effects yet).
    var isWired: Bool { get }

    func copyToClipboard(sessionId: UUID, text: String) async throws
    func openInBrowser(sessionId: UUID, url: URL) async throws
    /// `presentation` is already `fullscreen`, `split` or nil.
    func openWebview(sessionId: UUID, url: EngineDeviceURL, title: String?, presentation: String?)
        async throws -> WebviewOpenResult
    /// Either `url` or `navAction` is there; `url` wins on a device that takes one of them.
    func navigateWebview(sessionId: UUID, url: EngineDeviceURL?, navAction: WebViewNavAction?)
        async throws -> WebviewNavigateResult
    func screenshot(sessionId: UUID) async throws -> WebviewScreenshotResult
    /// `limit`, when given, is positive.
    func consoleLogs(sessionId: UUID, _ params: WebviewConsoleLogsParams) async throws -> WebviewConsoleLogsResult
    /// `path` is not empty.
    func openFile(sessionId: UUID, _ params: EditorOpenFileParams) async throws -> EditorOpenFileResult
    func editorState(sessionId: UUID) async throws -> EditorStateResult
    /// Shows a session as a tap in the list does; it need not be listed yet.
    func selectSession(_ sessionId: UUID) async throws
    /// Turns this device's voice mode off when it is on in the session, after its closing
    /// tone; false, and nothing changes, when it is not.
    func endVoiceMode(sessionId: UUID) async throws -> Bool
}

extension EngineDeviceSinks {
    var isWired: Bool { true }

    // A device without a capability never registers its methods.
    func openInBrowser(sessionId: UUID, url: URL) async throws { throw EngineDeviceRPCHandler.unsupported }
    func openFile(sessionId: UUID, _ params: EditorOpenFileParams) async throws -> EditorOpenFileResult {
        throw EngineDeviceRPCHandler.unsupported
    }
    func editorState(sessionId: UUID) async throws -> EditorStateResult { throw EngineDeviceRPCHandler.unsupported }
    func selectSession(_ sessionId: UUID) async throws { throw EngineDeviceRPCHandler.unsupported }
    func endVoiceMode(sessionId: UUID) async throws -> Bool { throw EngineDeviceRPCHandler.unsupported }
}

/// The device rpcs a client registers on its `EngineClient`.
@MainActor
final class EngineDeviceRPCHandler {
    /// What the client's `hello` announces with the handler installed.
    nonisolated static let capabilities: [Capability] = [.deviceRPC]

    let sinks: EngineDeviceSinks
    /// Whether the client knows a session: a call for any other changes nothing.
    private let knowsSession: @MainActor (UUID) -> Bool
    /// The app's id of a session the engine names (an alias when another engine has the same).
    private let appSessionID: @MainActor (String) -> UUID?
    /// Told of each call the handler answered: its method and the error's code (nil when it
    /// was done). Never its parameters, so a log made from it holds no content.
    var onCall: (@MainActor (_ method: String, _ error: RPCErrorCode?) -> Void)?

    init(sinks: EngineDeviceSinks, knowsSession: @escaping @MainActor (UUID) -> Bool,
         appSessionID: @escaping @MainActor (String) -> UUID? = { EngineID.app($0) }) {
        self.sinks = sinks
        self.appSessionID = appSessionID
        self.knowsSession = knowsSession
    }

    var deviceCapabilities: [DeviceCapability] { sinks.deviceCapabilities }

    /// Registers the rpcs of the sinks' capabilities on `client`; the core answers each call
    /// once. The handlers hold the handler weakly: one that is gone answers `unavailable`.
    func install(on client: EngineClient) async {
        // The calls the client refuses before any of these handlers runs (a method not
        // registered, params that do not decode) are told too, so a log misses none.
        await client.observeDeviceRPCRefusals { [weak self] method, code in
            self?.onCall?(Self.loggableMethod(method), code)
        }
        let capabilities = Set(sinks.deviceCapabilities)
        if capabilities.contains(.clipboard) {
            await client.handle(RPCMethods.ClipboardCopy.self) { [weak self] params in
                try await Self.run(self, RPCMethods.ClipboardCopy.name) { try await $0.copyToClipboard(params) }
            }
        }
        if capabilities.contains(.openURL) {
            await client.handle(RPCMethods.BrowserOpenURL.self) { [weak self] params in
                try await Self.run(self, RPCMethods.BrowserOpenURL.name) { try await $0.openURL(params) }
            }
        }
        if capabilities.contains(.editor) {
            await client.handle(RPCMethods.EditorOpenFile.self) { [weak self] params in
                try await Self.run(self, RPCMethods.EditorOpenFile.name) { try await $0.openFile(params) }
            }
            await client.handle(RPCMethods.EditorState.self) { [weak self] params in
                try await Self.run(self, RPCMethods.EditorState.name) { try await $0.editorState(params) }
            }
        }
        if capabilities.contains(.webview) {
            await client.handle(RPCMethods.WebviewOpen.self) { [weak self] params in
                try await Self.run(self, RPCMethods.WebviewOpen.name) { try await $0.openWebview(params) }
            }
            await client.handle(RPCMethods.WebviewNavigate.self) { [weak self] params in
                try await Self.run(self, RPCMethods.WebviewNavigate.name) { try await $0.navigateWebview(params) }
            }
        }
        if capabilities.contains(.screenshot) {
            await client.handle(RPCMethods.WebviewScreenshot.self) { [weak self] params in
                try await Self.run(self, RPCMethods.WebviewScreenshot.name) { try await $0.screenshot(params) }
            }
        }
        if capabilities.contains(.consoleLogs) {
            await client.handle(RPCMethods.WebviewConsoleLogs.self) { [weak self] params in
                try await Self.run(self, RPCMethods.WebviewConsoleLogs.name) { try await $0.consoleLogs(params) }
            }
        }
        if capabilities.contains(.selectSession) {
            await client.handle(RPCMethods.AppSelectSession.self) { [weak self] params in
                try await Self.run(self, RPCMethods.AppSelectSession.name) { try await $0.selectSession(params) }
            }
        }
        if capabilities.contains(.voiceEnd) {
            await client.handle(RPCMethods.VoiceEnd.self) { [weak self] params in
                try await Self.run(self, RPCMethods.VoiceEnd.name) { try await $0.endVoiceMode(params) }
            }
        }
    }

    /// What a log keeps of a refused call's method. The engine writes the method, so one the
    /// schema does not have could carry content; it is kept as a fixed word.
    nonisolated static func loggableMethod(_ method: String) -> String {
        knownMethods.contains(method) ? method : unknownMethodPlaceholder
    }

    nonisolated static let unknownMethodPlaceholder = "(not a protocol method)"
    private nonisolated static let knownMethods = Set(RPCMethods.all)

    private static func run<R: Sendable>(_ handler: EngineDeviceRPCHandler?, _ method: String,
                                         _ body: @MainActor (EngineDeviceRPCHandler) async throws -> R)
        async throws -> R {
        guard let handler else { throw RPCError(code: .unavailable, message: "the app is shutting down") }
        do {
            let result = try await body(handler)
            handler.onCall?(method, nil)
            return result
        } catch {
            handler.onCall?(method, (error as? RPCError)?.code ?? .internal)
            throw error
        }
    }

    // MARK: Clipboard

    func copyToClipboard(_ params: ClipboardCopyParams) async throws -> ClipboardCopyResult {
        let session = try knownSession(params.sessionID)
        guard !params.text.isEmpty else { throw Self.invalid("missing text") }
        try await sinks.copyToClipboard(sessionId: session, text: params.text)
        return ClipboardCopyResult(copied: true)
    }

    // MARK: Browser and web view

    func openURL(_ params: BrowserOpenURLParams) async throws -> BrowserOpenURLResult {
        let session = try knownSession(params.sessionID)
        try await sinks.openInBrowser(sessionId: session, url: try Self.webURL(params.url).url)
        return BrowserOpenURLResult()
    }

    func openWebview(_ params: WebviewOpenParams) async throws -> WebviewOpenResult {
        let session = try knownSession(params.sessionID)
        let url = try Self.webURL(params.url)
        let presentation = params.presentation.flatMap { ["fullscreen", "split"].contains($0) ? $0 : nil }
        return try await sinks.openWebview(sessionId: session, url: url, title: params.title,
                                           presentation: presentation)
    }

    func navigateWebview(_ params: WebviewNavigateParams) async throws -> WebviewNavigateResult {
        let session = try knownSession(params.sessionID)
        let url = try params.url.flatMap { $0.isEmpty ? nil : $0 }.map(Self.webURL)
        guard url != nil || params.navAction != nil else { throw Self.noNavigation }
        return try await sinks.navigateWebview(sessionId: session, url: url, navAction: params.navAction)
    }

    func screenshot(_ params: WebviewScreenshotParams) async throws -> WebviewScreenshotResult {
        try await sinks.screenshot(sessionId: try knownSession(params.sessionID))
    }

    func consoleLogs(_ params: WebviewConsoleLogsParams) async throws -> WebviewConsoleLogsResult {
        let session = try knownSession(params.sessionID)
        if let limit = params.limit, limit <= 0 { throw Self.invalid("limit must be positive") }
        return try await sinks.consoleLogs(sessionId: session, params)
    }

    // MARK: Editor

    func openFile(_ params: EditorOpenFileParams) async throws -> EditorOpenFileResult {
        let session = try knownSession(params.sessionID)
        guard !params.path.isEmpty else { throw Self.invalid("missing path") }
        return try await sinks.openFile(sessionId: session, params)
    }

    func editorState(_ params: EditorStateParams) async throws -> EditorStateResult {
        try await sinks.editorState(sessionId: try knownSession(params.sessionID))
    }

    // MARK: Sessions

    /// `open_session`/`create_session` of the agent. The session need not be listed yet: one
    /// just made comes right after.
    func selectSession(_ params: AppSelectSessionParams) async throws -> AppSelectSessionResult {
        guard let target = appSessionID(params.targetSessionID) else {
            throw Self.invalid("missing or invalid target_session_id")
        }
        guard sinks.isWired else { throw Self.unwired }
        try await sinks.selectSession(target)
        return AppSelectSessionResult(selected: true)
    }

    // MARK: Voice

    /// `end_voice_mode` of the agent of the session this device was speaking with.
    func endVoiceMode(_ params: VoiceEndParams) async throws -> VoiceEndResult {
        VoiceEndResult(ended: try await sinks.endVoiceMode(sessionId: try knownSession(params.sessionID)))
    }

    // MARK: Checks and errors

    private func knownSession(_ raw: String) throws -> UUID {
        guard let id = appSessionID(raw) else { throw Self.invalid("session_id is not a UUID: \(raw)") }
        guard knowsSession(id) else {
            Logger.engine.info("Device rpc for a session this client does not know: \(raw, privacy: .public)")
            throw RPCError(code: .notFound, message: "session not found: \(raw)")
        }
        guard sinks.isWired else { throw Self.unwired }
        return id
    }

    /// An http(s) or file URL; anything else would hand a custom scheme to the system.
    static func webURL(_ raw: String) throws -> EngineDeviceURL {
        guard let url = URL(string: raw), let scheme = url.scheme?.lowercased(),
              ["http", "https", "file"].contains(scheme) else {
            throw invalid("invalid url: \(raw)")
        }
        return EngineDeviceURL(raw: raw, url: url)
    }

    static func invalid(_ message: String) -> RPCError {
        RPCError(code: .invalidParams, message: message)
    }

    static let noNavigation = invalid("provide either 'url' or 'nav_action'")
    private static let unwired = RPCError(code: .unavailable, message: "the device's actions are not available")
    nonisolated static let unsupported = RPCError(code: .unavailable, message: "the device does not do this")
}
