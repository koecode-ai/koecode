// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// What a section of Settings holds, on the iPhone and on the iPad.
struct SettingsCategoryView: View {
    let category: SettingsCategory

    var body: some View {
        switch category {
        case .general:
            SharedGeneralSettingsView()
        case .account:
            ProAccountSettingsView()
        case .notifications:
            SharedNotificationSettingsView()
        case .conversation:
            SharedConversationSettingsView()
        case .recording:
            SharedRecordingSettingsView()
        case .engines:
            ConnectionSettingsView()
        case .agent:
            AgentsSettingsView()
        case .mcp:
            AgentsSettingsView(mcp: true)
        case .help:
            iOSHelpSettingsView()
        }
    }
}
