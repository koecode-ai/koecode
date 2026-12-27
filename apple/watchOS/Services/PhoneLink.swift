// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The watch's WCSession client: receives state snapshots from the iPhone and
// sends it commands. The watch never talks directly to the engine.

import Foundation
import WatchConnectivity
import WatchKit
import os

@MainActor
@Observable
final class PhoneLink: NSObject {

    /// Last state the iPhone sent.
    private(set) var state: WatchStateSnapshot?

    private(set) var isPhoneReachable = false

    /// Transient notice for a command the iPhone could not run, such as starting voice with its app
    /// in the background. It clears itself.
    private(set) var alertText: String?

    /// Session chosen on the watch until the iPhone confirms it with a snapshot: the header and the
    /// list change at once.
    private(set) var pendingSessionId: UUID?

    @ObservationIgnored
    private var alertClearTask: Task<Void, Never>?

    @ObservationIgnored
    private var pendingClearTask: Task<Void, Never>?

    @ObservationIgnored
    private let logger = Logger.phoneLink

    func activate() {
        #if DEBUG
        // Marketing screenshots (scripts/screenshots.sh): made-up sessions,
        // no iPhone involved.
        if UserDefaults.standard.string(forKey: "KoeScreenshot") != nil {
            state = Self.screenshotState
            isPhoneReachable = true
            return
        }
        #endif
        guard WCSession.isSupported() else { return }
        WCSession.default.delegate = self
        WCSession.default.activate()
    }

    /// Sends a command to the iPhone with haptic feedback, and shows the alert it may answer with.
    func send(_ command: WatchCommand, sessionId: UUID? = nil) {
        var message: [String: Any] = [WatchMessageKey.command: command.rawValue]
        if let sessionId {
            message[WatchMessageKey.sessionId] = sessionId.uuidString
        }
        WCSession.default.sendMessage(message) { [weak self] reply in
            guard let raw = reply[WatchMessageKey.alert] as? String,
                  let alert = WatchAlert(rawValue: raw) else { return }
            Task { @MainActor in self?.show(alert) }
        } errorHandler: { [logger] error in
            logger.error("sendMessage failed: \(error.localizedDescription, privacy: .public)")
        }
        WKInterfaceDevice.current().play(.click)
    }

    /// Selects a session, shown at once. Without the iPhone's confirmation in a few seconds the
    /// choice is dropped and the real state shows again.
    func selectSession(_ sessionId: UUID) {
        pendingSessionId = sessionId
        pendingClearTask?.cancel()
        pendingClearTask = Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(3))
            guard !Task.isCancelled else { return }
            self?.pendingSessionId = nil
        }
        send(.selectSession, sessionId: sessionId)
    }

    private func show(_ alert: WatchAlert) {
        switch alert {
        case .voiceNeedsForeground:
            alertText = L10n.watchOpenIphone
        }
        WKInterfaceDevice.current().play(.failure)
        alertClearTask?.cancel()
        alertClearTask = Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(4))
            guard !Task.isCancelled else { return }
            self?.alertText = nil
        }
    }

    /// On coming back to the foreground: applies the last cached context, which can arrive while the
    /// app is suspended without calling the delegate, and asks a reachable iPhone for fresh state.
    func refresh() {
        #if DEBUG
        guard UserDefaults.standard.string(forKey: "KoeScreenshot") == nil else { return }
        #endif
        if let cached = WCSession.default.receivedApplicationContext[WatchMessageKey.state] as? Data {
            apply(cached)
        }
        requestState()
    }

    /// Asks the iPhone for its state, on activation or when it becomes reachable.
    func requestState() {
        guard WCSession.default.isReachable else { return }
        let message = [WatchMessageKey.command: WatchCommand.requestState.rawValue]
        WCSession.default.sendMessage(message) { [weak self] reply in
            guard let data = reply[WatchMessageKey.state] as? Data else { return }
            Task { @MainActor in self?.apply(data) }
        } errorHandler: { [logger] error in
            logger.error("requestState failed: \(error.localizedDescription, privacy: .public)")
        }
    }

    private func apply(_ data: Data) {
        guard let snapshot = try? JSONDecoder().decode(WatchStateSnapshot.self, from: data) else {
            logger.error("Could not decode WatchStateSnapshot")
            return
        }
        state = snapshot
        if snapshot.activeSessionId == pendingSessionId {
            pendingClearTask?.cancel()
            pendingSessionId = nil
        }
    }

    /// The session waiting for confirmation, if any, or the last snapshot's active one.
    var effectiveActiveSessionId: UUID? {
        pendingSessionId ?? state?.activeSessionId
    }

    /// The session to show: the one waiting for confirmation, or the active one.
    var displayedSession: WatchSessionInfo? {
        guard let state else { return nil }
        if let id = pendingSessionId, let session = state.sessions.first(where: { $0.id == id }) {
            return session
        }
        return state.activeSession
    }
}

// MARK: - WCSessionDelegate

extension PhoneLink: WCSessionDelegate {
    nonisolated func session(_ session: WCSession, activationDidCompleteWith activationState: WCSessionActivationState, error: Error?) {
        let reachable = session.isReachable
        // The last updateApplicationContext, there even when the iPhone is out of reach.
        let cached = session.receivedApplicationContext[WatchMessageKey.state] as? Data
        Task { @MainActor [weak self] in
            guard let self else { return }
            self.isPhoneReachable = reachable
            if let cached { self.apply(cached) }
            self.requestState()
        }
    }

    nonisolated func sessionReachabilityDidChange(_ session: WCSession) {
        let reachable = session.isReachable
        Task { @MainActor [weak self] in
            self?.isPhoneReachable = reachable
            if reachable { self?.requestState() }
        }
    }

    nonisolated func session(_ session: WCSession, didReceiveApplicationContext applicationContext: [String: Any]) {
        guard let data = applicationContext[WatchMessageKey.state] as? Data else { return }
        Task { @MainActor [weak self] in self?.apply(data) }
    }

    nonisolated func session(_ session: WCSession, didReceiveMessage message: [String: Any]) {
        guard let data = message[WatchMessageKey.state] as? Data else { return }
        Task { @MainActor [weak self] in self?.apply(data) }
    }
}

#if DEBUG
private extension PhoneLink {
    static var screenshotState: WatchStateSnapshot {
        let recipes = WatchSessionInfo(
            id: UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000020")!,
            name: DemoText.Names.recipes, isRunning: true, isProcessing: true, isWaitingPermission: false,
            projectName: DemoText.Names.recipes, projectColor: "orange", projectIcon: "fork.knife"
        )
        return WatchStateSnapshot(
            phoneConnectedToMac: true,
            macName: DemoText.Names.mac,
            voicePhase: .listening,
            isMicMuted: false,
            activeSessionId: recipes.id,
            sessions: [
                recipes,
                WatchSessionInfo(
                    id: UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000022")!,
                    name: DemoText.Names.shop, isRunning: true, isProcessing: false, isWaitingPermission: true,
                    projectName: DemoText.Names.shop, projectColor: "blue", projectIcon: "cart.fill"
                ),
                WatchSessionInfo(
                    id: UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000023")!,
                    name: DemoText.Names.travel, isRunning: true, isProcessing: false, isWaitingPermission: false,
                    projectName: DemoText.Names.travel, projectColor: "green", projectIcon: "airplane"
                ),
            ]
        )
    }
}
#endif
