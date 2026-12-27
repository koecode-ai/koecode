// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

// The agent a new session starts on when nobody chose one, as the engine
// says it with `agents.starting`: in each project, and in one without an agent of its own. The
// engine alone decides it, with the rule it creates the session with; the app only shows it.

/// What one engine said. `said` is nil until it answers.
nonisolated struct StartingAgentsList: EngineMirrorRules {
    /// What may change the answer: the catalogue, the agent settings and the projects' agents.
    static let eventTypes: Set<KoeWire.MessageType> = [.agentsChanged, .agentsSettingsChanged, .projectUpsert]

    /// No agent can run, in any project.
    static let nothingRuns = StartingAgentsList(AgentsStartingResult(projects: []))

    private(set) var said: AgentsStartingResult?

    init(_ said: AgentsStartingResult? = nil) {
        self.said = said
    }

    func follow(_ client: EngineClient) async throws -> (loaded: StartingAgentsList, events: AsyncStream<EngineEvent>) {
        let events = await client.events(Self.eventTypes)
        return (StartingAgentsList(try await client.call(RPCMethods.AgentsStarting.self, .init())), events)
    }

    /// Never worked out here: the engine is asked again.
    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome { .needsReload }

    /// The agent of a session in `project`, or in one without an agent of its own for nil. A
    /// project the engine has not made yet (a `ProjectDraft`) runs the agent chosen for it.
    func agent(in project: ProjectSummary?) -> StartingAgent {
        guard let said else { return .unknown }
        guard let project else { return StartingAgent(said.agent) }
        if let known = said.projects.first(where: { EngineID.app($0.projectID) == project.id }) {
            return StartingAgent(known.agent)
        }
        return StartingAgent(project.agent ?? said.agent)
    }
}

/// The agent a new session would start on.
nonisolated enum StartingAgent: Equatable, Sendable {
    /// Its catalogue id.
    case agent(String)
    /// None can run: the engine refuses the session.
    case none
    /// The engine has not said it yet.
    case unknown

    init(_ id: String?) {
        self = id.map(Self.agent) ?? .none
    }

    var id: String? {
        if case .agent(let id) = self { return id }
        return nil
    }
}

/// One engine's answer, kept loaded and asked again whenever it may have changed, while `start`
/// runs it.
@MainActor @Observable
final class EngineStartingAgents {
    private(set) var list = StartingAgentsList()
    @ObservationIgnored private let worker = EngineMirrorWorker()

    func start(engine: @escaping EngineClientProvider) {
        worker.start { [weak self] in
            await EngineMirrorLoop.run(StartingAgentsList(), engine: engine,
                                       reloads: AsyncStream { _ in }) { [weak self] update in
                await self?.apply(update)
            }
        }
    }

    func stop() {
        worker.cancel()
    }

    private func apply(_ update: EngineMirrorUpdate<StartingAgentsList>) {
        if case .list(let fresh) = update, list != fresh { list = fresh }
    }
}
