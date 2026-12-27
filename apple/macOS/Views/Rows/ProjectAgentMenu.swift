// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// «Project agent» of a project's menus: the agent its new sessions and its plans' agents run,
/// or none of its own, which is the engine's default, and, with one, its model. The engine keeps
/// them (`project.update`), for what starts from then on: the sessions there are do not change.
struct ProjectAgentMenu: View {
    let project: ProjectSummary
    var openPanels: MacOpenPanels

    var body: some View {
        Menu {
            ProjectAgentMenuItems(project: project, openPanels: openPanels)
        } label: {
            Label(L10n.projectAgent, systemImage: "cpu")
        }
        .macPopoverSubmenu()
    }
}

/// The rows of `ProjectAgentMenu`: the agents and, under them, the models of the one chosen.
struct ProjectAgentMenuItems: View {
    let project: ProjectSummary
    var openPanels: MacOpenPanels

    var body: some View {
        let options = ProjectAgentOptions(project: project, agents: openPanels.actions.sessionAgents)
        Picker(L10n.agent, selection: Binding(get: { project.agent }, set: { agent in
            openPanels.actions.projectActions.changeProjectAgent(project, to: agent)
        })) {
            Text(options.defaultAgentName).tag(String?.none)
            ForEach(options.agents) { choice in
                Label {
                    Text(choice.title)
                } icon: {
                    choice.icon.menuImage()
                }
                .accessibilityLabel(choice.accessibilityLabel)
                .tag(Optional(choice.id))
            }
        }
        .pickerStyle(.inline)
        if !options.models.isEmpty {
            Picker(L10n.usageModel, selection: Binding(get: { project.model }, set: { model in
                openPanels.actions.projectActions.changeProjectModel(project, to: model)
            })) {
                ForEach(options.models) { option in
                    Text(option.name).tag(option.value)
                }
            }
            .pickerStyle(.inline)
        }
    }
}

/// What «Project agent» lists for a project.
struct ProjectAgentOptions {
    /// «Default», naming the agent the engine starts on for a project without one.
    let defaultAgentName: String
    /// The installed agents the engine can run, and the project's own also when it no longer is.
    let agents: [AgentChoice]
    /// The models of the project's agent, «Default» first; empty without an agent of its own.
    let models: [SessionAgentForm.ModelOption]

    init(project: ProjectSummary, agents: SessionAgents) {
        defaultAgentName = agents.choice(agents.startingAgent(in: nil).id)
            .map { L10n.modelDefaultNamed(model: $0.name) } ?? L10n.modelDefault
        self.agents = agents.choices.filter { ($0.isInstalled && $0.state != .unavailable) || $0.id == project.agent }
        var selection = AgentSelection()
        if let agent = project.agent { selection.choose(agent: agent) }
        let form = SessionAgentForm(agents: agents, selection: selection)
        models = project.agent != nil && form.agent?.id == project.agent ? form.modelOptions : []
    }
}
