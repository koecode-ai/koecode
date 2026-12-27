// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

/// Compatibility surface for the existing Mac controls. The connection
/// owns both the subscription and the confirmed values.
@MainActor @Observable
final class EngineRemoteAccessModel {
    let settings: EngineConnectionSettings

    init(_ settings: EngineConnectionSettings) { self.settings = settings }

    var status: RemoteStatus? { settings.remote }
    var pendingEnabled: Bool? {
        if case .remote(let value) = settings.pending { return value }
        return nil
    }
    var isAvailable: Bool { status != nil }
    var isEnabled: Bool { status?.enabled ?? false }
    private(set) var failure: EnginePairingFailure?

    func begin() {}
    func end() {
        failure = nil
        rotated = false
    }

    var isRotating: Bool { settings.pending == .rotate }
    private(set) var rotated = false

    func rotate() async {
        rotated = await settings.apply(.rotate)
        reportFailure(rotated)
    }

    @discardableResult
    func setEnabled(_ enabled: Bool) async -> Bool {
        reportFailure(await settings.apply(.remote(enabled)))
        return isEnabled
    }

    private func reportFailure(_ success: Bool) {
        failure = success ? nil : EnginePairingFailure(title: settings.failure ?? L10n.connectionSettingsDenied)
    }
}
