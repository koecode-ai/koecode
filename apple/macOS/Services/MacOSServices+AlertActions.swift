// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Foundation

extension Notification.Name {
    /// A notification of an engine's alert asks to open what it names (`AlertTarget` under
    /// `"target"`); the window does it, as it owns the session and tab on screen.
    static let openAlertTargetRequested = Notification.Name("openAlertTargetRequested")
}

extension MacOSServices {
    /// Answering from the engines' alerts and opening what they name.
    func configureAlertActions() {
        let notifications = MacNotificationService.shared
        notifications.responder = AlertReplyResponder(engine: { [weak self] engineID in
            await self?.alertReplyEngine(engineID)
        })
        notifications.open = { target in
            guard let target else { return }
            NotificationCenter.default.post(name: .openAlertTargetRequested, object: nil, userInfo: ["target": target])
        }
        configureWaitingNavigation()
    }

    /// «Lo que te espera»: a row opens what its notification would, and an escalation's detail
    /// reads the engine's decisions mirror.
    private func configureWaitingNavigation() {
        let navigation = WaitingNavigation.shared
        // Follows the local engine from now on, so an escalation's detail opens already loaded.
        _ = localDecisions
        navigation.opener = { target in
            NotificationCenter.default.post(name: .openAlertTargetRequested, object: nil, userInfo: ["target": target])
        }
        navigation.showList = { [weak self] in
            UserDefaults.standard.set(SharedSessionListFilter.inbox.rawValue, forKey: "sessionListFilter")
            self?.openPanels.sidebar.selectedProjectId = nil
        }
        navigation.decision = { [weak self] key in
            guard let self, let id = UUID(uuidString: key.decisionID) else { return nil }
            if self.isLocalEngine(key.engineID) { return self.localDecisions.item(id) }
            guard let mac = self.macEngines.registry.visibleMacs.first(where: { $0.engineId == key.engineID }) else { return nil }
            return self.macEngines.decision(id, engine: mac.id)
        }
    }

    /// The engine of an alert: the local one, or a remote one this Mac paired, once connected.
    private func alertReplyEngine(_ engineID: String) async -> (any AlertReplyEngine)? {
        if case .connected(let info) = engineService.state, info.engineID == engineID {
            return try? await engineService.engine()
        }
        guard let client = remoteConnection(ofEngine: engineID)?.client else { return nil }
        return await client.untilConnected(timeout: .seconds(20)) ? client : nil
    }

    /// The connection of a remote engine by its `engine_id`; nil for the local engine.
    func remoteConnection(ofEngine engineID: String) -> HostConnection? {
        guard let mac = macEngines.registry.visibleMacs.first(where: { $0.engineId == engineID }) else { return nil }
        return macEngines.connections.connections[mac.id]
    }

    /// Whether an alert comes from the local engine (or from an engine the Mac does not know as
    /// remote, which it can only be).
    func isLocalEngine(_ engineID: String) -> Bool {
        if case .connected(let info) = engineService.state, info.engineID == engineID { return true }
        return remoteConnection(ofEngine: engineID) == nil
    }
}
