// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

struct AgentsSettingsView: View {
    var mcp = false
    @Environment(MacRegistry.self) private var registry
    @Environment(iOSServices.self) private var services
    @AppStorage("agentsSettingsEngine") private var saved = ""

    var body: some View {
        #if DEBUG
        if mcp, ScreenshotDemo.initialSettingsCategory == .mcp, let scene = ScreenshotDemo.scene {
            MCPSettingsDemo(scene: scene.rawValue)
        } else if ScreenshotDemo.initialSettingsCategory == .agent {
            AgentsSettingsDemo()
        } else {
            content
        }
        #else
        content
        #endif
    }

    @ViewBuilder private var content: some View {
        let paired = registry.visibleMacs + registry.hiddenMacs
        let connections = services.activeHost.connections
        let engines = paired.map { mac in
            SettingsEngine(id: mac.id, name: paired.displayName(of: mac),
                           state: EngineLiveState(connections[mac.id], engine: mac.id, in: registry))
        }
        if let current = SettingsEngine.selected(saved, in: engines) {
            let selection = Binding(get: { current.id.uuidString }, set: { saved = $0 })
            if mcp {
                UserMCPServersSection(current: current, engines: engines, selection: selection,
                                      source: connections[current.id]?.projectData.userMCPServers(),
                                      remedy: connections[current.id]?.status.remedy)
                    .id(current.id.uuidString + current.title)
            } else if current.state.isConnected, let host = connections[current.id] {
                AgentsEngineSettingsView(catalog: host.agentCatalog, settings: host.agentSettings,
                                         remote: host, engines: engines, selection: selection)
                    .id(current.id)
            } else {
                UnavailableAgentsView(current: current, engines: engines, selection: selection,
                                      remedy: connections[current.id]?.status.remedy)
            }
        } else {
            Text(L10n.engineDataOffline).foregroundStyle(.secondary)
        }
    }
}
