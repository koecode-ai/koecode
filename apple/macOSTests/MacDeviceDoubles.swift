// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
@testable import KoeCode

// Doubles of the Mac as a device: sinks that record instead of touching the system. Shared by
// `MacDeviceActionsTests` and the device scenarios of `EngineScenarios`.

@MainActor
final class MacDeviceSinksDouble: MacDeviceSinks {
    private(set) var copied: [String] = []
    private(set) var openedURLs: [URL] = []
    private(set) var openedFiles: [OpenFileRequest] = []
    private(set) var selectedSessions: [UUID] = []
    /// What `editorSnapshot` gives, by session.
    var editors: [UUID: EditorSnapshot] = [:]

    var isUntouched: Bool {
        copied.isEmpty && openedURLs.isEmpty && openedFiles.isEmpty && selectedSessions.isEmpty
    }

    func copyToClipboard(_ text: String) {
        copied.append(text)
    }

    func openURL(_ url: URL) {
        openedURLs.append(url)
    }

    func openFile(_ request: OpenFileRequest) {
        openedFiles.append(request)
    }

    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot? {
        editors[sessionId]
    }

    func selectSession(_ sessionId: UUID) {
        selectedSessions.append(sessionId)
    }
}

/// `MacDeviceActions` over the doubles, with the sessions the app knows and their folders.
@MainActor
struct MacDeviceRig {
    let sinks = MacDeviceSinksDouble()
    let actions: MacDeviceActions
    private let cleared: ClearedWebViews

    final class ClearedWebViews {
        var sessions: [UUID] = []
    }

    var clearedWebViews: [UUID] { cleared.sessions }

    init(sessions: [UUID: URL] = [:]) {
        let cleared = ClearedWebViews()
        self.cleared = cleared
        actions = MacDeviceActions(sinks: sinks,
                                   sessionDirectory: { sessions[$0] },
                                   listsSession: { sessions[$0] != nil },
                                   clearWebView: { cleared.sessions.append($0) })
    }
}
