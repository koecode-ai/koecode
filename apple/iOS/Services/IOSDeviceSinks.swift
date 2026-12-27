// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import UIKit
import UserNotifications

/// The iPhone's and the iPad's own effects of the device rpcs: the system
/// clipboard, a local notification, the web preview (`pendingWebView` and the session's web
/// view fields), the web views registered in `WebViewRegistry`, and the session's Files
/// (`pendingFiles` and `EditorStateRegistry`).
@MainActor
final class IOSDeviceSinks: HostDeviceSinks {
    private weak var appState: AppState?
    /// Turns voice mode off for the agent of a session (`ActionDispatcher.endVoiceModeByAgent`).
    private let endVoice: @MainActor (UUID) -> Bool

    init(appState: AppState, endVoice: @escaping @MainActor (UUID) -> Bool) {
        self.appState = appState
        self.endVoice = endVoice
    }

    /// Writing asks no permission and shows no banner: iOS warns only when another app reads.
    func copyToClipboard(_ text: String) {
        UIPasteboard.general.string = text
    }

    /// The session's fields open the iPad's web panel (with the agent's URL, as the engine
    /// keeps it; the panel loads it through the port mirror); `pendingWebView` (a new id each time) opens the
    /// iPhone's sheet and nudges the iPad when the URL did not change.
    func presentWebView(sessionId: UUID, url: URL, agentURL: URL, title: String?, presentation: String?) {
        // A retained page can be off screen and therefore absent from the registry.
        // On remount even a repeated URL must take precedence over a followed link.
        if WebViewRegistry.shared.state(for: sessionId) == nil {
            appState?.observedSession(for: sessionId).webPreview?.state.requestedURL = nil
        }
        appState?.updateSession(sessionId) { session in
            session.webViewURL = agentURL
            session.webViewTitle = title
            session.webViewPresentation = presentation
        }
        appState?.pendingWebView = AppState.WebViewRequest(url: url, title: title, sessionId: sessionId)
    }

    func webView(for sessionId: UUID) -> HostWebView? {
        WebViewRegistry.shared.state(for: sessionId).map(RegisteredWebView.init)
    }

    func endVoiceMode(sessionId: UUID) -> Bool {
        endVoice(sessionId)
    }

    func sessionFolder(_ sessionId: UUID) -> URL? {
        guard let path = appState?.sessions[sessionId]?.fullPath, !path.isEmpty else { return nil }
        return URL(enginePath: path, isDirectory: true)
    }

    /// The request waits in the registry until the session's explorer is mounted, which
    /// `pendingFiles` makes the screen do.
    func openInFiles(_ request: OpenFileRequest) {
        OpenInFilesAction.publish(request)
        appState?.pendingFiles = AppState.FilesRequest(sessionId: request.sessionId)
    }

    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot? {
        await EditorStateRegistry.shared.editorSnapshot(sessionId: sessionId)
    }
}

/// A `WebViewState` as the device rpcs drive it.
@MainActor
private final class RegisteredWebView: HostWebView {
    private let state: WebViewState

    init(_ state: WebViewState) {
        self.state = state
    }

    var canGoBack: Bool { state.canGoBack }
    var canGoForward: Bool { state.canGoForward }

    var consoleLogs: [ConsoleLogEntry] {
        get { state.consoleLogs }
        set { state.consoleLogs = newValue }
    }

    func load(_ url: URL) -> Bool {
        guard let load = state.loadURL else { return false }
        state.requestedURL = url
        load(url)
        return true
    }

    func goBack() -> Bool {
        guard let go = state.goBack else { return false }
        go()
        return true
    }

    func goForward() -> Bool {
        guard let go = state.goForward else { return false }
        go()
        return true
    }

    func reload() -> Bool {
        guard let reload = state.reload else { return false }
        reload()
        return true
    }

    func snapshot() async -> HostWebViewSnapshot {
        guard let take = state.takeSnapshot else { return .notReady }
        let image: UIImage? = await withCheckedContinuation { continuation in
            take { continuation.resume(returning: $0) }
        }
        guard let cgImage = image?.cgImage else { return .failed }
        return .captured(cgImage)
    }
}
