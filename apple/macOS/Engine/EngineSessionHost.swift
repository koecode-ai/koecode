// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// Borrows the local client. The list and the feed consume one ordered event stream.
@MainActor
final class EngineSessionHost {
    /// The connection, once `start()` got it.
    private(set) var list: HostConnection.SessionList?
    var client: EngineClient? { list?.client }
    var mirror: EngineSessionMirror? { list?.mirror }

    /// The engine's sessions by id (lower-case UUID); empty until the mirror loads.
    var sessions: [String: KoeWire.Session] { mirror?.sessions ?? [:] }
    /// Whether the mirror holds a `session.list` (before that, an engine project shows none).
    var isLoaded: Bool { mirror?.isLoaded ?? false }

    /// Called on the main actor after each change of `sessions`, `isLoaded` or
    /// `hasWelcomed`.
    var onSessionsChanged: (() -> Void)?

    /// The engine welcomed the app at least once.
    private(set) var hasWelcomed = false
    /// The Mac as the engine names it where terminals are open (`welcome.terminal_device`); nil
    /// before it connects.
    private(set) var terminalDevice: String?
    /// The engine answers now: from a connection's welcome until it goes.
    private(set) var isConnected = false
    /// Whether the engine serves `session.move`: an older one does not announce it.
    private(set) var offersSessionMove = false

    let hostProjects = HostProjects()
    /// The agents this engine can run (`agents.list`, `agents.changed`), for «New session».
    let agentCatalog = EngineAgentCatalog()
    /// The agents' settings this engine keeps (`agents.settings`): «New session» shows the
    /// agents it lists in «New session» and starts on its default agent.
    let agentSettings = EngineAgentSettings()
    /// The agent this engine starts a new session on in each project, for the same forms.
    let startingAgents = EngineStartingAgents()
    /// The use of each agent's subscription, for the status bar's line and its warning.
    let subscriptionUsage = EngineSubscriptionUsage()
    private let noticesWorker = EngineMirrorWorker()
    /// The engine's name, editable from the pairing sheet and Settings.
    let engineName = EngineName()
    /// The one-time hand-over of the Mac's old agent settings: this engine is the Mac's own.
    var settingsImport: EngineAgentSettingsImport = .standard
    private let clientSource: @MainActor () async throws -> EngineClient
    private var startTask: Task<EngineClient, Error>?
    private var watchTask: Task<Void, Never>?
    private var isStopped = false

    var feed: HostSessionFeed? { list?.feed }
    var onFeedReady: ((HostSessionFeed) -> Void)?

    init(clientSource: @escaping @MainActor () async throws -> EngineClient) {
        self.clientSource = clientSource
    }

    /// The app's engine: the one `EngineService` brings up and keeps connected.
    convenience init(service: EngineService) {
        self.init { [weak service] in
            guard let service else { throw EngineServiceError.shutDown }
            return try await service.engine()
        }
    }

    /// Gets the client and starts following the engine's sessions. Concurrent and repeated
    /// calls share one start; a failed start is tried again by the next call.
    @discardableResult
    func start() async throws -> EngineClient {
        guard !isStopped else { throw EngineServiceError.shutDown }
        if let client { return client }
        let task = startTask ?? {
            let task = Task { @MainActor [clientSource] in try await clientSource() }
            startTask = task
            return task
        }()
        do {
            let client = try await task.value
            guard !isStopped else { throw EngineServiceError.shutDown }
            if self.client == nil { adopt(client) }
            return client
        } catch {
            if startTask == task { startTask = nil }
            throw error
        }
    }

    func stop() {
        guard !isStopped else { return }
        isStopped = true
        startTask?.cancel()
        startTask = nil
        watchTask?.cancel()
        watchTask = nil
        hostProjects.stop()
        agentCatalog.stop()
        agentSettings.stop()
        startingAgents.stop()
        subscriptionUsage.stop()
        noticesWorker.cancel()
        engineName.stop()
        list?.stop()
        onSessionsChanged = nil
        hostProjects.onChange = nil
        onFeedReady = nil
    }

    private func adopt(_ client: EngineClient) {
        let list = HostConnection.SessionList(client: client, scope: .allOpen)
        self.list = list
        onFeedReady?(list.feed)
        list.feed.start(orderedByMirror: true)
        list.mirror.onChange = { [weak self] in self?.onSessionsChanged?() }
        watchTask = Task { [weak self] in
            let lifecycle = await client.lifecycle()
            for await event in lifecycle {
                guard let self, !self.isStopped else { return }
                switch event {
                case .connected(let info) where info.authenticated:
                    self.isConnected = true
                    self.offersSessionMove = info.capabilities.contains(.sessionMove)
                    if self.terminalDevice != info.terminalDevice {
                        self.terminalDevice = info.terminalDevice
                        self.onSessionsChanged?()
                    }
                    if !self.hasWelcomed {
                        self.hasWelcomed = true
                        self.onSessionsChanged?()
                        self.hostProjects.onChange?()
                    }
                    await self.settingsImport.run(on: client)
                case .disconnected:
                    self.isConnected = false
                default:
                    break
                }
            }
        }
        hostProjects.cachedImage = MacProjectPictures.read
        hostProjects.saveImage = MacProjectPictures.save
        hostProjects.start(client)
        agentCatalog.start(engine: { client })
        agentSettings.start(engine: { client })
        startingAgents.start(engine: { client })
        subscriptionUsage.start(engine: { client })
        noticesWorker.start { await EngineNotices.shared.follow(client) }
        engineName.start(engine: { client })
        onSessionsChanged?()
    }

    /// `session.create`: the engine starts the agent and answers with the session, whose id
    /// becomes the app's. `agent` is the one «New session» chose, with its model (nil: the engine
    /// picks both).
    func createSession(projectId: UUID, name: String?, workingDirectory: URL?,
                       kind: SessionKind, agent: AgentChoice? = nil,
                       model: String? = nil) async throws -> KoeWire.Session {
        let client = try await start()
        return try await EngineSessionCreate(kind: kind, agent: agent, model: model)
            .create(on: client, projectId: projectId, name: name, cwd: workingDirectory?.standardized.path)
    }

    func setKoeFootprint(_ id: UUID, koe: Bool) async throws {
        let client = try await start()
        try await EngineSessionCommands(sessionId: id).setKoeFootprint(koe: koe).run(on: client)
    }

    func moveSession(_ id: UUID, toProject projectId: UUID?) async throws {
        let client = try await start()
        try await EngineSessionCommands(sessionId: id).move(to: projectId).run(on: client)
    }

    func deleteSession(_ id: UUID) async throws {
        let client = try await start()
        try await EngineSessionCommands(sessionId: id).delete.run(on: client)
    }

    func session(_ id: UUID) -> KoeWire.Session? {
        sessions[EngineID.wire(id)]
    }

}

extension AgentPermissionMode {
    /// The mode the old Settings › Agent chose, which `EngineAgentSettingsImport` hands over.
    static let settingKey = "agentPermissionMode"
}
