// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

struct AgentDisclosureRow: View {
    let agent: CatalogAgent
    let catalog: EngineAgentCatalog
    let settings: EngineAgentSettings
    @Binding var isExpanded: Bool

    var body: some View {
        let page = AgentPage(agent: agent, settings: settings.settings)
        if page.unavailableReason != nil && !page.canRemove {
            label(page)
        } else {
            DisclosureGroup(isExpanded: $isExpanded) {
                AgentPageSections(page: page, catalog: catalog, settings: settings,
                                  isConnected: catalog.status.isReady, onRemoved: { isExpanded = false })
            } label: {
                label(page)
            }
        }
    }

    private func label(_ page: AgentPage) -> some View {
        HStack(spacing: 8) {
            AgentIconView(icon: page.row.icon, size: 24)
            VStack(alignment: .leading, spacing: 2) {
                Text(agent.name).fontWeight(.medium)
                    .accessibilityLabel(page.row.accessibilityLabel)
                if let detail = page.detail(isExpanded: isExpanded) {
                    Text(detail.replacingOccurrences(of: " · ", with: "\u{00a0}· "))
                        .foregroundStyle(.secondary)
                        #if os(iOS)
                        .font(.subheadline)
                        #endif
                }
            }
            Spacer(minLength: 0)
            if let reason = page.unavailableReason {
                Text(reason).foregroundStyle(.secondary).font(.subheadline)
            }
            if !agent.installed, let url = agent.installURL.flatMap(URL.init(string:)), url.scheme == "https" {
                Link(L10n.install, destination: url)
            }
        }
    }
}
