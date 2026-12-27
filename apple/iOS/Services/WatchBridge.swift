// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// WatchConnectivity bridge: pushes the app's state to the Apple Watch and
// turns the watch's commands into local actions (same mapping as the
// Dynamic Island).

import Foundation
import WatchConnectivity
import os

@MainActor
final class WatchBridge: NSObject {

    weak var appState: AppState?
    /// The active host: its `HostConnection` says whether the phone is connected to the Mac.
    weak var activeHost: HostConnections?
    weak var macRegistry: MacRegistry?

    /// Runs the watch's commands. The UUID only comes with selectSession; an alert goes back
    /// in the reply when the command could not run, for the watch to show it.
    var commands: WatchCommandRelay?

    private var lastSentState: Data?
    private var pushScheduled = false

    func start() {
        guard WCSession.isSupported() else {
            Logger.watchBridge.info("WCSession not supported on this device")
            return
        }
        WCSession.default.delegate = self
        WCSession.default.activate()
        observeState()
        // The session list's filter lives in UserDefaults (@AppStorage), out of
        // withObservationTracking's reach.
        NotificationCenter.default.addObserver(
            forName: UserDefaults.didChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.schedulePush()
            }
        }
    }

    // MARK: - State → watch

    /// onChange fires only once, so each notification starts the tracking again
    /// with the new state.
    private func observeState() {
        withObservationTracking {
            guard let appState else { return }
            _ = appState.voiceFSMState
            _ = appState.isMicMuted
            _ = appState.activeSessionId
            _ = appState.sessions
            _ = appState.projects
            _ = activeHost?.connection?.isConnected
            _ = macRegistry?.activeMacId
        } onChange: { [weak self] in
            Task { @MainActor [weak self] in
                guard let self else { return }
                self.schedulePush()
                self.observeState()
            }
        }
    }

    /// Coalesces bursts of changes into a single push.
    private func schedulePush() {
        guard !pushScheduled else { return }
        pushScheduled = true
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(150))
            guard let self else { return }
            self.pushScheduled = false
            self.pushState()
        }
    }

    /// The snapshot by the shared rule: connected and authenticated from the active host's
    /// `HostConnection`, the filter from the list's stored choice.
    private func currentSnapshot() -> WatchStateSnapshot {
        WatchSnapshotRule.snapshot(
            appState: appState,
            connected: activeHost?.connection?.isConnected ?? false,
            macName: macRegistry?.activeMac?.name,
            sessionListFilter: UserDefaults.standard.string(forKey: WatchSnapshotRule.sessionListFilterKey)
        )
    }

    private func encodedSnapshot() -> Data? {
        try? JSONEncoder().encode(currentSnapshot())
    }

    private func pushState() {
        let session = WCSession.default
        guard session.activationState == .activated, session.isPaired, session.isWatchAppInstalled else { return }
        guard let data = encodedSnapshot(), data != lastSentState else { return }
        lastSentState = data
        do {
            try session.updateApplicationContext([WatchMessageKey.state: data])
        } catch {
            Logger.watchBridge.error("updateApplicationContext failed: \(error.localizedDescription, privacy: .public)")
        }
        if session.isReachable {
            session.sendMessage([WatchMessageKey.state: data], replyHandler: nil, errorHandler: nil)
        }
    }

    // MARK: - Commands ← watch

    /// Runs the command and builds the reply: a snapshot for requestState, an alert
    /// if the command could not run, empty otherwise.
    private func handleCommand(_ raw: String, sessionIdString: String?) -> [String: Any] {
        guard let command = WatchCommand(rawValue: raw) else {
            Logger.watchBridge.error("Unknown watch command: \(raw, privacy: .public)")
            return [:]
        }
        if command == .requestState {
            guard let data = encodedSnapshot() else { return [:] }
            return [WatchMessageKey.state: data]
        }
        Logger.watchBridge.info("Watch command: \(raw, privacy: .public)")
        let alert = commands?.handle(command, sessionId: sessionIdString.flatMap(UUID.init(uuidString:)))
        // The command's effect (skip TTS, cancel…) reaches AppState a moment later.
        // Forcing a push makes sure the watch sees the result even if the observation
        // does not fire or the watch was unreachable when the state changed.
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(400))
            self?.lastSentState = nil
            self?.schedulePush()
        }
        if let alert {
            return [WatchMessageKey.alert: alert.rawValue]
        }
        return [:]
    }
}

// MARK: - WCSessionDelegate

extension WatchBridge: WCSessionDelegate {
    nonisolated func session(_ session: WCSession, activationDidCompleteWith activationState: WCSessionActivationState, error: Error?) {
        if let error {
            Logger.watchBridge.error("WCSession activation failed: \(error.localizedDescription, privacy: .public)")
            return
        }
        Task { @MainActor [weak self] in
            self?.lastSentState = nil
            self?.schedulePush()
        }
    }

    nonisolated func sessionDidBecomeInactive(_ session: WCSession) {}

    nonisolated func sessionDidDeactivate(_ session: WCSession) {
        // The paired watch changed: activate again for the new one.
        session.activate()
    }

    nonisolated func sessionReachabilityDidChange(_ session: WCSession) {
        Task { @MainActor [weak self] in
            // Force a resend: the watch may be reachable again.
            self?.lastSentState = nil
            self?.schedulePush()
        }
    }

    nonisolated func session(_ session: WCSession, didReceiveMessage message: [String: Any]) {
        guard let raw = message[WatchMessageKey.command] as? String else { return }
        let sessionIdString = message[WatchMessageKey.sessionId] as? String
        Task { @MainActor [weak self] in
            _ = self?.handleCommand(raw, sessionIdString: sessionIdString)
        }
    }

    nonisolated func session(_ session: WCSession, didReceiveMessage message: [String: Any], replyHandler: @escaping ([String: Any]) -> Void) {
        guard let raw = message[WatchMessageKey.command] as? String else {
            replyHandler([:])
            return
        }
        let sessionIdString = message[WatchMessageKey.sessionId] as? String
        Task { @MainActor [weak self] in
            replyHandler(self?.handleCommand(raw, sessionIdString: sessionIdString) ?? [:])
        }
    }
}
