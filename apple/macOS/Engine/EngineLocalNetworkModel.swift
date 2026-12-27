// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

/// Compatibility surface for the existing Mac controls. The connection
/// owns both the subscription and the confirmed values.
@MainActor @Observable
final class EngineLocalNetworkModel {
    let settings: EngineConnectionSettings

    init(_ settings: EngineConnectionSettings) { self.settings = settings }

    var status: LocalNetworkStatus? { settings.direct }
    var pendingEnabled: Bool? {
        if case .direct(let value) = settings.pending { return value }
        return nil
    }
    var isAvailable: Bool { status != nil }
    var isEnabled: Bool { status?.enabled ?? false }
    private(set) var failure: EnginePairingFailure?

    func begin() {}
    func end() { failure = nil }

    /// Only the engine knows which instance name Bonjour granted on a conflict.
    var announcedName: String? {
        guard let announcement = status?.announcement, announcement.state == .announced else { return nil }
        return announcement.name
    }

    /// A line on why the port does not listen while the setting is on, if it does not.
    var portNotice: String? {
        guard let status, status.enabled else { return nil }
        switch status.tcp.state {
        case .awaitingPort: return L10n.localNetworkPortTaken(address: status.tcp.address ?? "")
        case .none: return L10n.localNetworkNoPort
        case .awaitingIdentity, .off, .listening, .unknown: return nil
        }
    }

    @discardableResult
    func setEnabled(_ enabled: Bool) async -> Bool {
        reportFailure(await settings.apply(.direct(enabled)))
        return isEnabled
    }

    private func reportFailure(_ success: Bool) {
        failure = success ? nil : EnginePairingFailure(title: settings.failure ?? L10n.connectionSettingsDenied)
    }
}
