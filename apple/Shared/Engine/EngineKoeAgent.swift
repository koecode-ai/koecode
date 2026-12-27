// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

// The agent Koe runs on: `koe.agent` gives it with the
// agents that could run Koe, each with its state, and `koe.update_agent` changes it. There is
// no event of its own: a change arrives as `session.upsert` of Koe, and a change in what is
// installed or signed in as `agents.changed`, so either reads `koe.agent` again.

/// What Settings › Koe shows of Koe's agent.
nonisolated struct KoeAgentSummary: Equatable, Sendable {
    /// The saved agent's id; nil while no Koe was ever created on the engine.
    var agent: String?
    /// The saved agent's state; other than `available`, Koe does not start.
    var state: AgentChoice.State?
    /// In the catalogue's order.
    var choices: [AgentChoice]

    init(agent: String? = nil, state: AgentChoice.State? = nil, choices: [AgentChoice] = []) {
        self.agent = agent
        self.state = state
        self.choices = choices
    }

    init(_ result: KoeAgentResult) {
        self.init(agent: result.agent, state: result.state.map(AgentChoice.State.init(koe:)),
                  choices: result.agents.map(AgentChoice.init(koe:)))
    }

    /// The saved agent's entry, when the engine still lists it.
    var current: AgentChoice? { choices.first { $0.id == agent } }

    /// The picker's lines: the engine's list, plus the saved agent when the engine no longer
    /// lists it (it left the catalogue), so the field still says where Koe is.
    var pickerChoices: [AgentChoice] {
        guard let agent, current == nil else { return choices }
        // Only its id is known: a native agent's id is its provider's value, and anything
        // else is named by its id with the generic icon.
        let provider = AgentProvider(rawValue: agent)
        return choices + [AgentChoice(id: agent, provider: provider,
                                      name: EngineAgentCatalogList().displayName(provider: provider, agent: agent),
                                      state: state ?? .notEligible)]
    }

    /// The saved agent cannot run Koe: Koe does not start until it is fixed or another is
    /// chosen.
    var isBlocked: Bool {
        guard agent != nil, let state else { return false }
        return state != .available
    }
}

/// `koe.agent` as last read. Reloaded after a reconnection (the loop does it), when Koe's
/// session comes with another agent, and when the catalogue changes.
nonisolated struct EngineKoeAgentState: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.sessionUpsert, .agentsChanged]

    private(set) var result: KoeAgentResult?

    init() {}

    init(result: KoeAgentResult) {
        self.result = result
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineKoeAgentState, events: AsyncStream<EngineEvent>) {
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.KoeAgent.self, .init())
        return (EngineKoeAgentState(result: result), events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        switch event.message {
        case .sessionUpsert(let upsert):
            let session = upsert.session
            guard session.role == .orchestrator, let provider = session.provider else { return .unchanged }
            let agent = provider.catalogId(agent: session.agent)
            return agent == result?.agent ? .unchanged : .needsReload
        case .agentsChanged:
            return .needsReload
        default:
            return .unchanged
        }
    }
}

@MainActor @Observable
final class EngineKoeAgentSource {
    /// The engine's Koe agent and the agents that could run it; nil until the first load.
    private(set) var summary: KoeAgentSummary?
    private(set) var status: EngineDataStatus = .loading
    /// The last change the engine refused or could not get: the engine's text.
    private(set) var lastWriteError: String?
    /// A change sent and not answered yet.
    private(set) var isChanging = false

    @ObservationIgnored private var engineSummary: KoeAgentSummary?
    @ObservationIgnored private let engine: EngineClientProvider
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private let reloads: AsyncStream<Void>.Continuation

    init(engine: @escaping EngineClientProvider) {
        self.engine = engine
        let (reloadStream, reloads) = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
        self.reloads = reloads
        worker.start { [weak self] in
            await EngineMirrorLoop.run(EngineKoeAgentState(), engine: engine, reloads: reloadStream) { [weak self] update in
                await self?.receive(update)
            }
        }
    }

    deinit {
        worker.cancel()
    }

    func stop() {
        worker.cancel()
        reloads.finish()
    }

    func clearWriteError() {
        lastWriteError = nil
    }

    private func receive(_ update: EngineMirrorUpdate<EngineKoeAgentState>) {
        switch update {
        case .list(let state):
            guard let result = state.result else { return }
            let shown = KoeAgentSummary(result)
            engineSummary = shown
            // A change in flight keeps showing the chosen agent until the engine answers.
            if !isChanging, summary != shown { summary = shown }
        case .status(let status):
            if self.status != status { self.status = status }
        }
    }

    /// One `koe.update_agent`, once the user confirmed it. The view shows the new agent at
    /// once; a refusal or a failure puts the engine's agent back and keeps the engine's text in
    /// `lastWriteError`.
    @discardableResult
    func setAgent(_ id: String) -> Task<Void, Never>? {
        guard var wanted = summary, status.isReady, !isChanging, wanted.agent != id,
              wanted.choices.first(where: { $0.id == id })?.isSelectable == true else { return nil }
        wanted.agent = id
        wanted.state = .available
        summary = wanted
        isChanging = true
        let engine = engine
        return Task { [weak self] in
            do {
                let client = try await engine()
                _ = try await client.call(RPCMethods.KoeUpdateAgent.self, KoeUpdateAgentParams(agent: id))
                self?.finished(error: nil)
            } catch {
                self?.finished(error: error)
            }
        }
    }

    private func finished(error: Error?) {
        isChanging = false
        if let error {
            let message = EngineDataError.message(error)
            Logger.engine.info("Engine Koe agent change failed: \(message, privacy: .public)")
            lastWriteError = message
            if let engineSummary { summary = engineSummary }
        } else {
            lastWriteError = nil
        }
        // The answer only says the agent; its state and the list come with `koe.agent`.
        reloads.yield()
    }
}
