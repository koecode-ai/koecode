// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the iPhone tells the Apple Watch and what it does with the watch's commands, without
// WatchConnectivity so the tests can drive it. `WatchBridge` (iOS) carries the snapshots and the
// commands over WCSession. Not in the watch target: the watch only knows WatchProtocol.swift.

import Foundation
import os

/// The rule that builds the `WatchStateSnapshot`.
@MainActor
enum WatchSnapshotRule {
    /// The `UserDefaults` key of the session list's filter (the views' `@AppStorage`).
    static let sessionListFilterKey = "sessionListFilter"

    /// - Parameters:
    ///   - connected: connected to the engine and authenticated.
    ///   - sessionListFilter: the stored raw value of `SharedSessionListFilter`; nil is the
    ///     default (`projects`).
    static func snapshot(appState: AppState?, connected: Bool, macName: String?,
                         sessionListFilter: String?) -> WatchStateSnapshot {
        let projectsById = Dictionary(
            (appState?.projects ?? []).map { ($0.id, $0) },
            uniquingKeysWith: { first, _ in first }
        )
        // The «Activas» order, like the iPhone's swipe: the watch swipes and
        // groups by project in the order it receives.
        let sorted = appState?.sortedSessions ?? []
        let byId = Dictionary(sorted.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let ordered = (appState?.idsInActiveListOrder(sorted.map(\.id)) ?? []).compactMap { byId[$0] }
        let sessions = ordered.map { snapshot in
            let project = snapshot.projectId.flatMap { projectsById[$0] }
            return WatchSessionInfo(
                id: snapshot.id,
                name: snapshot.name,
                isRunning: snapshot.isRunning,
                isProcessing: snapshot.isWorking,
                isWaitingPermission: snapshot.isWaitingPermission,
                projectName: project?.name,
                projectColor: project?.color,
                // A custom image has no useful symbol: the default one.
                projectIcon: project.map { $0.customIconData != nil ? ProjectIcon.default.rawValue : $0.icon }
            )
        }
        return WatchStateSnapshot(
            phoneConnectedToMac: connected,
            macName: macName,
            voicePhase: phase(for: appState?.voiceFSMState ?? .inactive),
            isMicMuted: appState?.isMicMuted ?? false,
            activeSessionId: appState?.activeSessionId,
            sessions: sessions,
            // The inbox narrows the list too: the watch has no inbox of its own.
            activeSessionsOnly: (sessionListFilter ?? SharedSessionListFilter.projects.rawValue)
                != SharedSessionListFilter.projects.rawValue
        )
    }

    static func phase(for state: VoiceConversationState) -> WatchVoicePhase {
        switch state {
        case .inactive: return .inactive
        case .initializing: return .starting
        case .listeningReady, .capturing: return .listening
        case .transcribing, .waitingForAgent: return .processing
        case .speaking: return .speaking
        case .awaitingPermission: return .permission
        case .error: return .error
        }
    }
}

/// The watch's commands as local actions, the same mapping as the Dynamic Island's intents.
/// The session commands go to the active host's `HostConnection`; the ones that must reach
/// the Mac connect first when the watch woke the app in the background with the connection
/// down.
@MainActor
final class WatchCommandRelay {
    private let appState: AppState
    private let dispatcher: ActionDispatcher
    /// The active host's connection, read anew each time (connecting may make it).
    var connection: () -> HostConnection?
    /// Asks the active host to connect (`iOSServices.connectIfNeeded`).
    var connectIfNeeded: () -> Void
    /// iOS does not let the microphone start in the background.
    var isAppActive: () -> Bool
    /// How long a command waits for the connection: ~8 s, well inside the background window.
    var connectionWaitAttempts = 40
    var connectionWaitInterval: Duration = .milliseconds(200)

    init(appState: AppState, dispatcher: ActionDispatcher,
         connection: @escaping () -> HostConnection?,
         connectIfNeeded: @escaping () -> Void,
         isAppActive: @escaping () -> Bool) {
        self.appState = appState
        self.dispatcher = dispatcher
        self.connection = connection
        self.connectIfNeeded = connectIfNeeded
        self.isAppActive = isAppActive
    }

    /// Runs the command; an alert when it could not run (the watch shows it).
    func handle(_ command: WatchCommand, sessionId: UUID?) -> WatchAlert? {
        switch command {
        case .skipTTS:
            dispatcher.dispatch(.skipTTS)
        case .toggleMicrophone:
            dispatcher.dispatch(.toggleMicrophone)
        case .toggleVoiceMode:
            // Rather than leave the voice FSM in error, the watch shows the notice.
            if !appState.isVoiceModeActive && !isAppActive() {
                Logger.watchBridge.info("Voice mode requested from watch while backgrounded")
                return .voiceNeedsForeground
            }
            dispatcher.dispatch(.toggleVoiceMode)
        case .cancelExecution:
            if let id = sessionId ?? appState.activeSessionId {
                // With the connection down the cancel would be lost.
                whenConnected { [dispatcher] _ in dispatcher.dispatch(.cancelExecution(sessionId: id)) }
            }
        case .selectSession:
            // The same path as tapping a session in the list.
            if let id = sessionId {
                connection()?.selectSession(id)
            }
        case .clearSession:
            if let id = sessionId ?? appState.activeSessionId {
                whenConnected { connection in connection.clearSession(id) }
            }
        case .requestState:
            break // The bridge answers it itself.
        }
        return nil
    }

    /// Runs `block` with the connection up: at once when it is, otherwise after asking it to
    /// connect and waiting for it; never when it does not come in time.
    func whenConnected(_ block: @escaping @MainActor (HostConnection) -> Void) {
        if let connection = connection(), connection.isConnected {
            block(connection)
            return
        }
        connectIfNeeded()
        let attempts = connectionWaitAttempts, interval = connectionWaitInterval
        Task { @MainActor [weak self] in
            for _ in 0..<attempts {
                try? await Task.sleep(for: interval)
                guard let self else { return }
                if let connection = self.connection(), connection.isConnected {
                    block(connection)
                    return
                }
            }
            Logger.watchBridge.error("Watch relay: could not connect to Mac in time")
        }
    }
}
