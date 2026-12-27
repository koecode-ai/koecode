// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

#if DEBUG
import KoeWire
import SwiftUI

struct AgentsSettingsDemo: View {
    private let scene = ScreenshotDemo.scene
    private let studio = SettingsEngine(id: DemoContent.Ids.mac, name: "Estudio", state: .connected)
    private let laptop = SettingsEngine(id: DemoContent.Ids.otherMac, name: "Portátil", state: .offline(nil))
    @State private var adding = false

    static let koe = KoeAgentSummary(agent: "claude_code", state: .available, choices: agents.map(AgentChoice.init(catalog:)))

    private static let agents = [
        CatalogAgent(id: "claude_code", name: "Claude Code", provider: .claudeCode, origin: .included,
                     installed: true, login: .ok, version: "2.1.340", permissionModes: [.default, .acceptEdits, .autoMode],
                     defaultPermissionMode: .default, autoKind: .classifier,
                     models: [PlanModelOption(value: "opus", displayName: "Opus")],
                     efforts: [PlanModelOption(value: "high", displayName: "High")]),
        CatalogAgent(id: "codex", name: "Codex", provider: .codex, origin: .included,
                     installed: true, login: .ok, version: "0.176.0", permissionModes: [.autoMode, .plan], defaultPermissionMode: .autoMode),
        CatalogAgent(id: "opencode", name: "OpenCode", provider: .opencode, origin: .included,
                     installed: true, login: .ok, version: "2.5.1", permissionModes: [.autoMode], defaultPermissionMode: .autoMode)
    ]
    @State private var catalog = EngineAgentCatalog(list: .init(agents: AgentsSettingsDemo.agents))
    @State private var settings = general
    static let general = EngineAgentSettings(settings: AgentSettings(
        sessionAgent: "claude_code", planAgent: "codex", coAuthorship: true, startOnUse: true, restoreSessions: true,
        agents: [
            AgentConfig(id: "claude_code", effectivePermissionMode: .default, newSession: true, plans: true),
            AgentConfig(id: "codex", effectivePermissionMode: .autoMode, newSession: true, plans: true),
            AgentConfig(id: "opencode", effectivePermissionMode: .autoMode, newSession: true, plans: true)
        ]))

    var body: some View {
        if scene == .agentsOffline {
            UnavailableAgentsView(current: laptop, engines: [studio, laptop], selection: .constant(laptop.id.uuidString))
        } else {
            AgentsEngineSettingsView(catalog: catalog, settings: settings, engines: [studio, laptop],
                                     selection: .constant(studio.id.uuidString),
                                     expanded: scene == .agentsOpen ? ["claude_code"] : [])
                .task { adding = scene == .agentsAdd || scene == .agentsError }
                .sheet(isPresented: $adding) {
                    let error = EngineText.display(TextType(code: "agent_not_acp", args: ["agent": .string("Atlas")],
                                                            text: "Atlas did not respond as an ACP agent."))
                    AddAgentSheet(catalog: catalog, engine: studio.name, error: scene == .agentsError ? error : nil)
                }
        }
    }
}
#endif
