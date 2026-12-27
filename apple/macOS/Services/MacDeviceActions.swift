// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Foundation
import os

// The Mac as a device: what the agent's device tools do when the engine sends
// their device rpcs to the Mac (`EngineDeviceRPCHandler`). The engine sends them to the
// iPhone/iPad active for the session when there is one, so what reaches the Mac runs on the Mac,
// through `MacDeviceSinks` so the tests never touch the system.

/// The effects on the Mac itself. The app uses `SystemMacDeviceSinks`; tests use doubles.
@MainActor
protocol MacDeviceSinks: AnyObject {
    func copyToClipboard(_ text: String)
    /// The system's default browser.
    func openURL(_ url: URL)
    /// Asks the session's file explorer to open a file.
    func openFile(_ request: OpenFileRequest)
    /// What the session's editor shows; nil when no editor is mounted or no file is open.
    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot?
    /// Shows the session in the main window, as a tap in the sidebar does.
    func selectSession(_ sessionId: UUID)
}

enum MacDeviceActionError: Error, Equatable {
    /// A web view tool with no iPhone/iPad active for the session: the Mac has no web preview.
    case noActiveDevice
    case sessionNotFound
    case fileNotFound(path: String)
    case isDirectory(path: String)
}

extension MacDeviceActionError {
    /// A web view tool with no iPhone/iPad active: on the Mac the web opens in the system
    /// browser, which cannot be inspected.
    static let noRemoteWebviewMessage =
        "No iPhone/iPad is active for this session. On the Mac, open_webview opens the system browser, which cannot be inspected — the webview_* tools only work against the web preview on an iOS device."

    /// The texts the agent's device tools have always given for these errors.
    static func message(for error: Error) -> String {
        switch error as? MacDeviceActionError {
        case .noActiveDevice: return noRemoteWebviewMessage
        case .sessionNotFound: return "session not found"
        case .fileNotFound(let path): return "file not found: \(path)"
        case .isDirectory(let path): return "path is a directory: \(path)"
        case nil: return error.localizedDescription
        }
    }
}

@MainActor
final class MacDeviceActions {
    let sinks: MacDeviceSinks
    /// The working folder of a session the app runs; nil for a session it does not know.
    private let sessionDirectory: @MainActor (UUID) -> URL?
    /// Whether the sidebar lists the session, running or not.
    private let listsSession: @MainActor (UUID) -> Bool
    /// Clears the web view the session showed, so no stale one is left once the Mac opens it.
    private let clearWebView: @MainActor (UUID) -> Void

    init(sinks: MacDeviceSinks,
         sessionDirectory: @escaping @MainActor (UUID) -> URL?,
         listsSession: @escaping @MainActor (UUID) -> Bool,
         clearWebView: @escaping @MainActor (UUID) -> Void) {
        self.sinks = sinks
        self.sessionDirectory = sessionDirectory
        self.listsSession = listsSession
        self.clearWebView = clearWebView
    }

    // MARK: Clipboard

    func copyToClipboard(_ text: String) {
        sinks.copyToClipboard(text)
    }

    // MARK: Browser and web view

    func openInBrowser(_ url: URL) {
        sinks.openURL(url)
    }

    /// The Mac has no embedded web view: the system browser opens it.
    func openWebview(sessionId: UUID, url: URL) {
        clearWebView(sessionId)
        sinks.openURL(url)
    }

    // MARK: Sessions

    /// `open_session` and `create_session` of an agent: the window shows the session, which the
    /// engine has just started when it was stopped. One the sidebar does not list is not shown.
    func selectSession(_ sessionId: UUID) throws(MacDeviceActionError) {
        guard listsSession(sessionId) else { throw .sessionNotFound }
        sinks.selectSession(sessionId)
    }

    // MARK: Editor

    /// Resolves `path` against the session's folder, checks it is a file, and asks the
    /// session's explorer to open it. Returns the absolute path opened.
    func openFile(sessionId: UUID, path: String, line: Int?, column: Int?,
                  endLine: Int?, endColumn: Int?) throws(MacDeviceActionError) -> URL {
        guard let directory = sessionDirectory(sessionId) else { throw .sessionNotFound }
        let resolved = directory.resolvingEnginePath(path)
        var isDirectory: ObjCBool = false
        guard FileManager.default.fileExists(atPath: resolved.path, isDirectory: &isDirectory) else {
            throw .fileNotFound(path: resolved.path)
        }
        if isDirectory.boolValue { throw .isDirectory(path: resolved.path) }

        func positive(_ value: Int?) -> Int? { value.flatMap { $0 > 0 ? $0 : nil } }
        sinks.openFile(OpenFileRequest(sessionId: sessionId, fileURL: resolved,
                                       line: positive(line), column: positive(column),
                                       endLine: positive(endLine), endColumn: positive(endColumn)))
        return resolved
    }

    /// What the session's editor shows; nil when no file is open (or the editor is not shown).
    func editorState(sessionId: UUID) async -> EditorReport? {
        await sinks.editorSnapshot(sessionId: sessionId).map(EditorReport.init)
    }
}

/// The app's sinks: the Mac's notification center, `NSPasteboard.general`,
/// `NSWorkspace` and the file explorers' registry.
@MainActor
final class SystemMacDeviceSinks: MacDeviceSinks {
    func copyToClipboard(_ text: String) {
        let pasteboard = NSPasteboard.general
        pasteboard.clearContents()
        pasteboard.setString(text, forType: .string)
    }

    func openURL(_ url: URL) {
        NSWorkspace.shared.open(url)
    }

    func openFile(_ request: OpenFileRequest) {
        // If the explorer was not mounted (another tab was shown), the main view switches tab on
        // the notice and the explorer reads the pending request once it is in the tree.
        OpenInFilesAction.publish(request)
    }

    func selectSession(_ sessionId: UUID) {
        NotificationCenter.default.post(name: .selectSessionRequested, object: nil, userInfo: ["sessionId": sessionId])
    }

    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot? {
        await EditorStateRegistry.shared.editorSnapshot(sessionId: sessionId)
    }
}

extension Notification.Name {
    /// An agent asked the Mac to show a session (`app.select_session`); `userInfo["sessionId"]`
    /// is its id. The main window opens it.
    static let selectSessionRequested = Notification.Name("selectSessionRequested")
}
