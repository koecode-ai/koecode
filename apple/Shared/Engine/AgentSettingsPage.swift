// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

// What Settings › Agents draws, built only from what the engine
// announces: the catalogue (`agents.list`) and the agent settings (`agents.settings`). Nothing
// here knows an agent by its id: an agent the app has never heard of gets the same rows, page
// and fields as Claude Code, drawn from the catalogue's fields. The views only lay these
// values out and send the changes they return.

/// One agent of the list: its icon, the catalogue's name, its version and its marks.
nonisolated struct AgentRow: Identifiable, Equatable, Sendable {
    /// A mark next to the name, in the order they are drawn.
    enum Mark: Hashable, Sendable {
        case notInstalled
        /// Installed, but the engine says it cannot run it now.
        case unavailable
        /// It asked the user to sign in with its own CLI (`login: required`). Nothing is
        /// marked while the engine cannot tell (`unchecked`, or a value the app does not know).
        case signedOut
        case preview
        case addedByYou

        /// The mark of an agent's state; nil for one that needs none.
        init?(state: AgentChoice.State) {
            switch state {
            case .notInstalled: self = .notInstalled
            case .unavailable: self = .unavailable
            case .signedOut: self = .signedOut
            case .available, .notEligible: return nil
            }
        }

        /// The state it marks; nil for a descriptive mark.
        var state: AgentChoice.State? {
            switch self {
            case .notInstalled: return .notInstalled
            case .unavailable: return .unavailable
            case .signedOut: return .signedOut
            case .preview, .addedByYou: return nil
            }
        }

        var label: String {
            switch self {
            // The states are worded once, by `AgentChoice.State`.
            case .notInstalled, .unavailable, .signedOut: return state?.label ?? ""
            case .preview: return L10n.agentMarkPreview
            case .addedByYou: return L10n.agentMarkAddedByYou
            }
        }

        /// A warning about the agent's state, drawn apart from the descriptive marks.
        var isState: Bool { state != nil }
    }

    let id: String
    /// The catalogue's name, never translated.
    let name: String
    /// The version of its CLI; nil when the engine gives none, and nothing is drawn for it.
    let version: String?
    let icon: AgentIcon
    let marks: [Mark]

    init(agent: CatalogAgent) {
        var marks: [Mark] = []
        if let mark = Mark(state: AgentChoice.State(catalog: agent)) { marks.append(mark) }
        if agent.preview == true { marks.append(.preview) }
        if agent.origin == .user { marks.append(.addedByYou) }

        id = agent.id
        name = agent.name
        version = agent.version
        icon = AgentIcon(provider: agent.provider, agent: agent.id)
        self.marks = marks
    }

    /// What VoiceOver reads: its name and its marks.
    var accessibilityLabel: String {
        ([name] + marks.map(\.label)).joined(separator: ", ")
    }
}

/// Keep catalogue order within each group, including agents waiting for sign-in.
nonisolated struct AgentRowSections: Equatable, Sendable {
    let available: [AgentRow]
    let unavailable: [AgentRow]

    init(agents: [CatalogAgent]) {
        let rows = agents.map(AgentRow.init(agent:))
        available = rows.filter { !$0.marks.contains(where: \.isState) }
        unavailable = rows.filter { $0.marks.contains(where: \.isState) }
    }
}

nonisolated extension PermissionMode {
    /// Its name in the app's language; for a mode the app does not know, the engine's own
    /// name, and nil when it gives none (the mode is then left out).
    var localizedName: String? {
        switch self {
        case .default: return L10n.agentModeDefault
        case .acceptEdits: return L10n.permissionModeAcceptEdits
        case .plan: return L10n.agentModePlan
        case .autoMode: return L10n.agentModeAuto
        case .bypassPermissions: return L10n.agentModeBypass
        case .unknown(let raw):
            let name = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            return name.isEmpty ? nil : name
        }
    }

    /// What it lets the agent do, the same words for every agent; nil for a mode the app does
    /// not know.
    var localizedDetail: String? {
        switch self {
        case .default: return L10n.agentModeDefaultDetail
        case .acceptEdits: return L10n.agentModeAcceptEditsDetail
        case .plan: return L10n.agentModePlanDetail
        case .autoMode: return L10n.agentModeAutoDetail
        case .bypassPermissions: return L10n.agentModeBypassDetail
        case .unknown: return nil
        }
    }
}

/// One agent's page, in the order it is drawn: the header, its limitations, its mode, its
/// model, «Show in New session», «Use in plans» and, for an agent the user added, its command.
/// A field that does not apply to the agent is nil and not drawn. Permissions are only the
/// agent's native modes: the engine keeps no list of commands allowed without asking.
nonisolated struct AgentPage: Equatable, Sendable {
    struct ModeOption: Identifiable, Equatable, Sendable {
        let mode: PermissionMode
        let name: String
        let detail: String?
        var id: String { mode.rawValue }
    }

    struct ModelOption: Identifiable, Equatable, Sendable {
        /// nil: the agent's own choice.
        let value: String?
        /// The engine's name of the model, never translated, or «Agent's default».
        let name: String
        var id: String { value ?? "" }
    }

    /// «Show in New session» or «Use in plans».
    struct Switch: Equatable, Sendable {
        let isOn: Bool
        /// Why it cannot be changed now; nil when it can.
        let disabledReason: String?
        var isEnabled: Bool { disabledReason == nil }
    }

    let row: AgentRow
    /// Why the engine cannot run it now, readable; nil when it can.
    let unavailableReason: String?
    /// What keeps an installed agent from running (its CLI is too old) and what to do, in the
    /// engine's words; nil for any other.
    let blockedDetail: String?
    /// Its last session that failed to start because of the agent, readable.
    let lastError: String?
    let limitations: String?
    /// nil: the agent takes no mode, and the field is not drawn.
    let modes: [ModeOption]?
    let selectedMode: PermissionMode?
    /// nil: the engine announces no models for it, and the field is not drawn.
    let models: [ModelOption]?
    /// nil: the agent's own choice.
    let selectedModel: String?
    /// The engine's effort levels for the agent after its own
    /// option, reusing the model's option shape. nil: the agent has no levels, and the
    /// field is not drawn.
    let efforts: [ModelOption]?
    /// nil: the agent's own effort.
    let selectedEffort: String?
    /// nil until the engine's agent settings arrive.
    let newSession: Switch?
    let plans: Switch?
    /// Only for an agent the user added: its command line.
    let userCommand: String?

    var id: String { row.id }
    /// Only the agents the user added can be removed.
    var canRemove: Bool { userCommand != nil }

    /// `settings` is nil until the engine's arrive: the page then shows the
    /// agent's state and its limitations, and nothing can be changed.
    init(agent: CatalogAgent, settings: AgentSettings?) {
        let config = settings?.agents.first(where: { $0.id == agent.id })
        row = AgentRow(agent: agent)

        unavailableReason = row.marks.first(where: \.isState)?.label
        let choice = AgentChoice(catalog: agent)
        blockedDetail = choice.state == .unavailable ? choice.engineReason : nil
        lastError = agent.lastError.map(EngineText.display)
        limitations = agent.limitations.map(EngineText.display)

        let modeOptions = (agent.permissionModes ?? []).compactMap { mode in
            mode.localizedName.map { ModeOption(mode: mode, name: $0, detail: mode.localizedDetail) }
        }
        modes = modeOptions.isEmpty ? nil : modeOptions
        selectedMode = modes == nil ? nil
            : config?.effectivePermissionMode ?? agent.defaultPermissionMode ?? .default

        if let offered = agent.models, !offered.isEmpty {
            models = [ModelOption(value: nil, name: L10n.agentModelAgentsDefault)]
                + offered.map { ModelOption(value: $0.value, name: $0.displayName) }
            selectedModel = config.map(\.effectiveModel) ?? agent.defaultModel
        } else {
            models = nil
            selectedModel = nil
        }

        if let offered = agent.efforts, !offered.isEmpty {
            efforts = [ModelOption(value: nil, name: L10n.agentModelAgentsDefault)]
                + offered.map { ModelOption(value: $0.value, name: $0.displayName) }
            selectedEffort = config.map(\.effectiveEffort) ?? agent.defaultEffort
        } else {
            efforts = nil
            selectedEffort = nil
        }

        if let settings, let config {
            // The default agent cannot be hidden nor left out of plans: another one is chosen first.
            let isSessionAgent = settings.sessionAgent == agent.id && config.newSession
            newSession = Switch(isOn: config.newSession,
                                disabledReason: isSessionAgent ? L10n.agentIsDefaultReason : nil)
            let reason: String?
            if config.plans {
                reason = settings.planAgent == agent.id ? L10n.agentIsDefaultReason : nil
            } else if config.plansSaved != true {
                // Plans default to on for every agent that can run unattended: off without the
                // user choosing it is the engine saying this one cannot.
                reason = L10n.agentCannotRunPlans
            } else {
                reason = nil
            }
            plans = Switch(isOn: config.plans, disabledReason: reason)
        } else {
            newSession = nil
            plans = nil
        }

        if agent.origin == .user, let command = agent.command {
            userCommand = AgentCommandLine.join([command] + (agent.args ?? []))
        } else {
            userCommand = nil
        }
    }
}

/// The catalogue groups and the defaults for sessions and plans.
nonisolated struct AgentSettingsOverview: Equatable, Sendable {
    let sections: AgentRowSections
    /// The agents «Default agent of new sessions» offers: those shown in «New session».
    let sessionChoices: [AgentChoice]
    /// The agents «Default agent of plans» offers: those allowed in plans.
    let planChoices: [AgentChoice]
    let sessionAgent: String?
    let planAgent: String?

    init(agents: [CatalogAgent], settings: AgentSettings?) {
        sections = AgentRowSections(agents: agents)
        func config(_ id: String) -> AgentConfig? { settings?.agents.first(where: { $0.id == id }) }

        if let settings {
            // The current default stays offered even if the lists disagree for a moment.
            sessionChoices = AgentChoices.newSession(agents.map(AgentChoice.init(catalog:)), settings: settings)
            planChoices = agents.filter { $0.id == settings.planAgent || config($0.id)?.plans == true }
                .map(AgentChoice.init(catalog:))
            sessionAgent = settings.sessionAgent
            planAgent = settings.planAgent
        } else {
            sessionChoices = []
            planChoices = []
            sessionAgent = nil
            planAgent = nil
        }
    }

    /// Fields for a row that still belongs to the catalogue.
    static func page(for id: String, agents: [CatalogAgent], settings: AgentSettings?) -> AgentPage? {
        agents.first(where: { $0.id == id }).map { AgentPage(agent: $0, settings: settings) }
    }
}

nonisolated enum AgentChoices {
    /// «New session»'s agents under the engine's settings, in the catalogue's order: those
    /// shown in «New session», and the default agent of sessions always (the current default
    /// stays offered even if the lists disagree for a moment). An agent the settings do not
    /// list yet (just added) is shown, as the engine's default. Without settings, all of them.
    nonisolated static func newSession(_ choices: [AgentChoice], settings: AgentSettings?) -> [AgentChoice] {
        guard let settings else { return choices }
        return choices.filter { choice in
            choice.id == settings.sessionAgent
                || settings.agents.first(where: { $0.id == choice.id })?.newSession ?? true
        }
    }
}

nonisolated extension AgentPage {
    /// The secondary line under the name: the version and, in a closed row of an agent the engine
    /// can run, what its sessions start with. An installed agent it cannot run says why instead:
    /// the reason names the version. nil when there is nothing to say.
    func detail(isExpanded: Bool) -> String? {
        if let blockedDetail { return blockedDetail }
        let parts = [row.version, unavailableReason == nil && !isExpanded ? summary : nil].compactMap(\.self)
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    var summary: String {
        var parts = [models?.first(where: { $0.value == selectedModel && selectedModel != nil })?.name
                     ?? selectedModel ?? L10n.agentsDefaultSummary]
        if let selectedEffort {
            let level = efforts?.first(where: { $0.value == selectedEffort })?.name ?? selectedEffort
            parts.append(L10n.agentsEffortSummary(level: level.lowercased()))
        }
        if let mode = modes?.first(where: { $0.mode == selectedMode }) { parts.append(mode.name) }
        if newSession?.isOn == false { parts.append(L10n.agentsHiddenSummary) }
        if plans?.isOn == false { parts.append(L10n.agentsPlansSummary) }
        return parts.joined(separator: " · ")
    }
}
