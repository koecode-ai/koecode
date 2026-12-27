// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Installed once at preparation, before the first attempt. The owner already
/// compares semantic transitions. Reading the presentation never replays one.
@MainActor
enum EngineAnnouncements {
    static func observer(
        visibleName: @escaping () -> String?,
        post: @escaping (String) -> Void = { AccessibilityNotification.Announcement($0).post() }
    ) -> (EngineLiveState, EngineConnectionNotice?) -> Void {
        { state, notice in
            guard let name = visibleName() else { return }
            if let notice {
                post(notice.label(engine: name))
            } else if state.isConnected {
                post(L10n.engineStatusLabel(engine: name, status: state.text))
            }
        }
    }

    static func prepare(_ connection: HostConnection, in hosts: HostConnections,
                        visibleName: @escaping (UUID) -> String?) {
        guard let id = connection.engineId else { return }
        connection.onPresentationChange = observer { [weak hosts, weak connection] in
            guard let connection, hosts?.connections[id] === connection else { return nil }
            return visibleName(id)
        }
    }
}
