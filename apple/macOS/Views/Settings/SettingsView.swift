// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

// MARK: - Settings Detail View

#if DEBUG
extension EnvironmentValues {
    @Entry var settingsPreview: AnyView? = nil
}
#endif

struct SettingsDetailView: View {
    @Environment(EngineService.self) private var service
    #if DEBUG
    @Environment(\.settingsPreview) private var preview
    #endif
    let category: SettingsCategory

    var body: some View {
        ScrollView {
            Group {
                #if DEBUG
                if let preview { preview } else { detailContent }
                #else
                detailContent
                #endif
            }
                .frame(maxWidth: 550)
                .padding()
        }
        .scrollContentBackground(.hidden)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .textSelection(.disabled)
    }

    @ViewBuilder
    private var detailContent: some View {
        switch category {
        case .general:
            GeneralSettingsView()
        case .account:
            ProBuyingSections.settings(account: .shared, buying: .shared)
        case .notifications:
            SharedNotificationSettingsView(deviceClient: service.state.isConnected ? service.client : nil)
        case .conversation:
            SharedConversationSettingsView()
        case .engines:
            EnginesSettingsView()
        case .agent:
            AgentsSettingsView()
        case .mcp:
            AgentsSettingsView(mcp: true)
        case .help:
            HelpSettingsView()
        }
    }
}

struct SettingsNavigationRow<Label: View>: View {
    let open: () -> Void
    @ViewBuilder let label: () -> Label

    var body: some View {
        Button(action: open) {
            HStack(spacing: 10) {
                HStack(spacing: 10) { label() }
                    .frame(maxWidth: .infinity, alignment: .leading)
                Image(systemName: "chevron.right")
                    .font(.caption)
                    .foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

#Preview("General") {
    SettingsDetailView(category: .general)
}

#Preview("Conversation") {
    SettingsDetailView(category: .conversation)
}

#Preview("Engines") {
    SettingsDetailView(category: .engines)
}
