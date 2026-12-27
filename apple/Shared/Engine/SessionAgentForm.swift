// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

// The agent and the model of a form that starts sessions: «New session» and «New project» on
// the iPad, the iPhone and the Mac. One rule for all of them: what the
// person chose is kept (`AgentSelection`), what the form shows is worked out from it and from
// what the engine says now (`SessionAgentForm`), and only a choice of the person is sent. With
// nothing touched nothing is sent, and the engine picks what the form was showing.

/// One engine's agents as these forms need them: its catalogue, its agents' settings and the
/// agent it says a session starts on.
nonisolated struct SessionAgents: Equatable, Sendable {
    var catalog = EngineAgentCatalogList()
    /// nil until they load.
    var settings: AgentSettings?
    var starting = StartingAgentsList()

    /// Every agent of the engine, whatever its state; none before its catalogue loads.
    var choices: [AgentChoice] { catalog.choices }

    func choice(_ id: String?) -> AgentChoice? {
        id.flatMap { id in choices.first { $0.id == id } }
    }

    /// The catalogue's entry of an agent.
    func entry(_ id: String?) -> CatalogAgent? {
        id.flatMap { id in catalog.agents.first { $0.id == id } }
    }

    /// The agent the engine starts a session on in `project` when nothing names one, as it says
    /// it (`agents.starting`); unknown until the catalogue that names it loads.
    func startingAgent(in project: ProjectSummary?) -> StartingAgent {
        catalog.isLoaded ? starting.agent(in: project) : .unknown
    }
}

/// What the person chose in the form, and nothing else. An engine, a catalogue, some settings or
/// a project that arrives late changes what is shown, never this.
nonisolated struct AgentSelection: Equatable, Sendable {
    /// A model is always of an agent: the one it was chosen with.
    struct Model: Equatable, Sendable {
        let agent: String
        let value: String
    }

    /// The agent chosen, by its catalogue id.
    private(set) var agent: String?
    private(set) var model: Model?
    /// The agent of the session being duplicated: the form starts on it, as if chosen, while it
    /// can run.
    var original: String?

    init(original: String? = nil) {
        self.original = original
    }

    /// Another agent goes back to its default model.
    mutating func choose(agent id: String) {
        agent = id
        if model?.agent != id { model = nil }
    }

    /// A model of `agent`, the one shown; nil is «Default».
    mutating func choose(model value: String?, of agent: String) {
        model = value.map { Model(agent: agent, value: $0) }
    }

    /// Another project: its agent and model show, unless the agent was chosen by hand.
    mutating func changeProject() {
        if agent == nil { model = nil }
    }

    /// Back from «New project»: the agent and the model put there show, if any were.
    mutating func take(_ draft: ProjectDraft) {
        guard draft.agent != nil else { return changeProject() }
        self = AgentSelection()
    }
}

/// The agent's and the model's rows of a form: what they show and offer, and what is sent.
nonisolated struct SessionAgentForm: Sendable {
    /// One model of the row's menu.
    struct ModelOption: Identifiable, Equatable, Sendable {
        /// nil: «Default», which sends no model.
        let value: String?
        /// The engine's name of the model, never translated, or «Default» with the model a
        /// session would run, when it is known.
        let name: String
        var id: String { value ?? "" }
    }

    let agents: SessionAgents
    let selection: AgentSelection
    /// The session's project, with its own agent and model; nil in «New project».
    let project: ProjectSummary?

    init(agents: SessionAgents, selection: AgentSelection, project: ProjectSummary? = nil) {
        self.agents = agents
        self.selection = selection
        self.project = project
    }

    /// The agent chosen by the person: by itself, with a model of it, or the duplicated
    /// session's. One no longer installed is no longer chosen.
    private var chosen: AgentChoice? {
        let byHand = [selection.agent, selection.model?.agent].lazy.compactMap { agents.choice($0) }.first(where: \.isInstalled)
        return byHand ?? agents.choice(selection.original).flatMap { $0.isSelectable ? $0 : nil }
    }

    /// The agent the engine starts on while none is chosen.
    private var starting: StartingAgent { agents.startingAgent(in: project) }

    /// The agent the row shows: the chosen one, else the one the engine would start on.
    var agent: AgentChoice? {
        chosen ?? agents.choice(starting.id)
    }

    /// What the row says instead of an agent while the engine has not said which one it starts
    /// on: the session can be created all the same, on that one.
    var unnamedAgent: String? {
        chosen == nil && starting == .unknown ? L10n.modelDefault : nil
    }

    /// The agents of the menu: the installed ones «New session» shows, and the one on the row
    /// always, also when the settings hide it.
    var offered: [AgentChoice] {
        let shown = Set(AgentChoices.newSession(agents.choices, settings: agents.settings).map(\.id))
        let current = agent?.id
        return agents.choices.filter { $0.isInstalled && (shown.contains($0.id) || $0.id == current) }
    }

    /// Why «Create» is off for the agent shown, and what to do; nil when it can run.
    var blockReason: String? {
        guard let agent else { return unnamedAgent == nil ? L10n.agentNoneAvailable : nil }
        return agent.blockReason
    }

    /// The models the agent shown offers; empty hides the row.
    private var models: [PlanModelOption] {
        agents.entry(agent?.id)?.models ?? []
    }

    /// The model chosen; nil while it is «Default», or when the agent no longer offers it.
    var model: String? {
        guard let chosen = selection.model, chosen.agent == agent?.id,
              models.contains(where: { $0.value == chosen.value }) else { return nil }
        return chosen.value
    }

    /// The model's menu, «Default» first; empty for an agent without models, whose row does not
    /// show.
    var modelOptions: [ModelOption] {
        guard !models.isEmpty else { return [] }
        return [ModelOption(value: nil, name: defaultModelName.map(L10n.modelDefaultNamed(model:)) ?? L10n.modelDefault)]
            + models.map { ModelOption(value: $0.value, name: $0.displayName) }
    }

    /// The model a session runs with «Default», when it is known: the project's on the project's
    /// agent, else the one the agent's settings give.
    private var defaultModelName: String? {
        let ofProject = agent?.id == project?.agent ? project?.model : nil
        let value = ofProject ?? agents.entry(agent?.id)?.defaultModel
        return value.map { value in models.modelName(value) }
    }

    /// The agent to send: only one the person chose; nil leaves it, and its model, to the engine.
    var sentAgent: AgentChoice? { chosen }
    /// The model to send, always with `sentAgent`.
    var sentModel: String? { model }
}
