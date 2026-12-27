// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

// The agent settings an engine keeps for every client: read with
// `agents.settings`, replaced whole by each `agents.settings_changed`, and changed with
// `agents.update_settings`, which carries only what the user changed. Nothing here is kept in
// the app.

/// One engine's agent settings as last read; nil until then.
nonisolated struct EngineAgentSettingsState: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.agentsSettingsChanged]

    private(set) var settings: AgentSettings?

    init() {}

    init(settings: AgentSettings) {
        self.settings = settings
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineAgentSettingsState, events: AsyncStream<EngineEvent>) {
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.AgentsSettings.self, .init())
        return (EngineAgentSettingsState(settings: result.settings), events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard case .agentsSettingsChanged(let changed) = event.message, settings != nil,
              changed.settings != settings else { return .unchanged }
        settings = changed.settings
        return .changed
    }
}

/// The changes of the agent settings the page makes, each turned into the smallest
/// `agents.update_settings` that does it, or nil when it changes nothing.
nonisolated enum AgentSettingsChange: Equatable, Sendable {
    case permissionMode(agent: String, PermissionMode)
    /// nil: back to the agent's own choice (`reset: [model]`).
    case model(agent: String, String?)
    /// nil: back to the agent's own effort (`reset: [effort]`).
    case effort(agent: String, String?)
    case newSession(agent: String, Bool)
    case plans(agent: String, Bool)
    case sessionAgent(String)
    case planAgent(String)
    case coAuthorship(Bool)
    case restoreSessions(Bool)
    case startOnUse(Bool)

    /// The rpc's params against `current`; nil when the engine already has the value.
    func params(against current: AgentSettings) -> AgentsUpdateSettingsParams? {
        func config(_ id: String) -> AgentConfig? { current.agents.first(where: { $0.id == id }) }
        func agent(_ update: AgentConfigUpdate) -> AgentsUpdateSettingsParams { .init(agents: [update]) }

        switch self {
        case .permissionMode(let id, let mode):
            if let config = config(id), config.permissionMode == mode { return nil }
            return agent(AgentConfigUpdate(id: id, permissionMode: mode))
        case .model(let id, let model):
            let saved = config(id)?.model
            if saved == model { return nil }
            guard let model else { return agent(AgentConfigUpdate(id: id, reset: [.model])) }
            return agent(AgentConfigUpdate(id: id, model: model))
        case .effort(let id, let effort):
            if config(id)?.effort == effort { return nil }
            guard let effort else { return agent(AgentConfigUpdate(id: id, reset: [.effort])) }
            return agent(AgentConfigUpdate(id: id, effort: effort))
        case .newSession(let id, let shown):
            if config(id)?.newSession == shown { return nil }
            return agent(AgentConfigUpdate(id: id, newSession: shown))
        case .plans(let id, let allowed):
            if config(id)?.plans == allowed { return nil }
            return agent(AgentConfigUpdate(id: id, plans: allowed))
        case .sessionAgent(let id):
            if current.sessionAgent == id, current.sessionAgentSaved == true { return nil }
            return AgentsUpdateSettingsParams(sessionAgent: id)
        case .planAgent(let id):
            if current.planAgent == id, current.planAgentSaved == true { return nil }
            return AgentsUpdateSettingsParams(planAgent: id)
        case .coAuthorship(let kept):
            if current.coAuthorship == kept, current.coAuthorshipSaved == true { return nil }
            return AgentsUpdateSettingsParams(coAuthorship: kept)
        case .startOnUse(let on):
            guard let old = current.startOnUse, old != on else { return nil }
            return AgentsUpdateSettingsParams(startOnUse: on)
        case .restoreSessions(let on):
            guard let old = current.restoreSessions, old != on else { return nil }
            return AgentsUpdateSettingsParams(restoreSessions: on)
        }
    }

    /// `settings` as the page shows it right after the change, before the engine answers.
    func applied(to settings: AgentSettings) -> AgentSettings {
        var settings = settings
        func edit(_ id: String, _ body: (inout AgentConfig) -> Void) {
            guard let index = settings.agents.firstIndex(where: { $0.id == id }) else { return }
            body(&settings.agents[index])
        }
        switch self {
        case .permissionMode(let id, let mode):
            edit(id) { $0.permissionMode = mode; $0.effectivePermissionMode = mode }
        case .model(let id, let model):
            edit(id) { $0.model = model; $0.effectiveModel = model }
        case .effort(let id, let effort):
            edit(id) { $0.effort = effort; $0.effectiveEffort = effort }
        case .newSession(let id, let shown):
            edit(id) { $0.newSession = shown; $0.newSessionSaved = true }
        case .plans(let id, let allowed):
            edit(id) { $0.plans = allowed; $0.plansSaved = true }
        case .sessionAgent(let id):
            settings.sessionAgent = id
            settings.sessionAgentSaved = true
        case .planAgent(let id):
            settings.planAgent = id
            settings.planAgentSaved = true
        case .coAuthorship(let kept):
            settings.coAuthorship = kept
            settings.coAuthorshipSaved = true
        case .startOnUse(let on):
            settings.startOnUse = on
        case .restoreSessions(let on):
            settings.restoreSessions = on
        }
        return settings
    }
}

/// One engine's agent settings, kept loaded and followed for the views while `start` runs it.
/// Each change shows at once and goes to the engine; what the engine answers (or, on an error,
/// what it last had) is what stays.
@MainActor @Observable
final class EngineAgentSettings {
    /// What the page shows: the engine's settings, with a change in flight already applied.
    /// nil until the first load.
    private(set) var settings: AgentSettings?
    private(set) var status: EngineDataStatus = .loading
    /// The last change the engine refused or could not get, localized.
    private(set) var lastWriteError: String?

    /// The engine's own settings, without changes in flight.
    @ObservationIgnored private var confirmed: AgentSettings?
    @ObservationIgnored private var engine: EngineClientProvider?
    @ObservationIgnored private let worker = EngineMirrorWorker()

    init() {}

    /// For tests and previews: settings already read.
    init(settings: AgentSettings) {
        self.settings = settings
        confirmed = settings
        status = .ready
    }

    func start(engine: @escaping EngineClientProvider) {
        self.engine = engine
        worker.start { [weak self] in
            await EngineMirrorLoop.run(EngineAgentSettingsState(), engine: engine,
                                       reloads: AsyncStream { _ in }) { [weak self] update in
                await self?.apply(update)
            }
        }
    }

    func stop() {
        worker.cancel()
    }

    func apply(_ update: EngineMirrorUpdate<EngineAgentSettingsState>) {
        switch update {
        case .list(let state):
            show(state.settings)
        case .status(let fresh):
            if status != fresh { status = fresh }
        }
    }

    /// The configuration of one agent of the catalogue; nil while the engine has none for it.
    func config(_ agentID: String) -> AgentConfig? {
        settings?.agents.first(where: { $0.id == agentID })
    }

    /// Sends `change` with only what it changes; nothing goes when the engine already has it
    /// or its settings are not read yet. Returns the write's task, nil when nothing went.
    @discardableResult
    func update(_ change: AgentSettingsChange) -> Task<Void, Never>? {
        guard let shown = settings, let engine,
              let params = change.params(against: shown) else { return nil }
        lastWriteError = nil
        let optimistic = change.applied(to: shown)
        if optimistic != shown { settings = optimistic }
        return Task { [weak self] in
            do {
                let client = try await engine()
                let result = try await client.call(RPCMethods.AgentsUpdateSettings.self, params)
                self?.confirm(result.settings)
            } catch {
                self?.refused(error)
            }
        }
    }

    /// Reads the settings again, for «Check again» after an agent was installed: the engine's
    /// default agent of sessions, while unsaved, follows which agents are installed, and no
    /// `agents.settings_changed` says so. Nil when it was read, else the reason, localized.
    @discardableResult
    func readAgain() async -> String? {
        guard settings != nil, let engine else { return nil }
        do {
            let result = try await engine().call(RPCMethods.AgentsSettings.self, .init())
            show(result.settings)
            return nil
        } catch {
            return EngineDataError.message(error)
        }
    }

    /// Drops the warning once the user saw it.
    func clearWriteError() {
        lastWriteError = nil
    }

    private func confirm(_ fresh: AgentSettings) {
        show(fresh)
    }

    private func refused(_ error: Error) {
        lastWriteError = L10n.agentSettingsWriteFailed(reason: EngineDataError.message(error))
        if settings != confirmed { settings = confirmed }
    }

    private func show(_ fresh: AgentSettings?) {
        confirmed = fresh
        if settings != fresh { settings = fresh }
    }
}
