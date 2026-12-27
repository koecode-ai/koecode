// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Selection lives in AppState. Delay the voice and navigation events until
/// the gesture that changed the SwiftUI view tree has returned.
@MainActor
final class MacWindowSelection {
    weak var appState: AppState?
    weak var actionDispatcher: ActionDispatcher?
    var onChange: (() -> Void)?
    let sidebar: MacSidebarRows

    init(sidebar: MacSidebarRows) {
        self.sidebar = sidebar
    }

    var activeSessionId: UUID? {
        get { appState?.activeSessionId }
        set {
            guard let appState = appState else { return }
            let previousId = appState.activeSessionId

            if let prev = previousId, prev != newValue {
                appState.updateSession(prev) { $0.isSessionActive = false }
            }

            appState.activeSessionId = newValue

            if let new = newValue {
                appState.updateSession(new) { $0.isSessionActive = true }
            }

            if previousId != newValue {
                onChange?()
                dispatchSessionChanged(from: previousId, to: newValue)
            }
        }
    }

    private func dispatchSessionChanged(from previousId: UUID?, to newId: UUID?) {
        Task { @MainActor [weak self] in
            guard let self, let dispatcher = self.actionDispatcher else { return }
            if let newId {
                guard self.sidebar.sessions.contains(where: { $0.id == newId }) else { return }
                dispatcher.processEvent(.sessionChanged(sessionId: newId, previousSessionId: previousId))
            } else {
                dispatcher.processEvent(.sessionsUpdated)
            }
        }
    }
}
