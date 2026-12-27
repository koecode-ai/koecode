// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// `MacOpenPanels` with the app on the engine over the in-memory engine (the app-wide engine
/// mode): the sessions come from the engine's mirror and never reach the store, and each
/// lifecycle action is one rpc of its kind.
@MainActor
final class MacWindowEngineTests: XCTestCase {
    private static let storeKeys = ["savedSessions", "savedProjects", MacSessionLaunch.lastRunningSessionIdsKey, "lastActiveSessionId",
                                    PanelLayoutStore.defaultsKey, PanelLayoutStore.enginesKey]

    private var savedDefaults: [Any?] = []
    private var engine: FakeEngine!
    private var client: EngineClient!
    private var project: KoeCode.LegacyProject!
    private var appProject: KoeCode.LegacyProject!
    private var engineSessionId: UUID!
    private var appSession: LegacySessionConfig!
    private var createdSessionId: UUID!

    override func setUp() async throws {
        try await super.setUp()
        try TestHostIsolation.require()
        let defaults = UserDefaults.standard
        savedDefaults = Self.storeKeys.map { defaults.object(forKey: $0) }
        Self.storeKeys.forEach { defaults.removeObject(forKey: $0) }

        let root = FileManager.default.temporaryDirectory.appendingPathComponent("engine-sm-\(UUID().uuidString)")
        project = KoeCode.LegacyProject(name: "Motor")
        appProject = KoeCode.LegacyProject(name: "App")
        engineSessionId = UUID()
        createdSessionId = UUID()
        // The app's own copy of a session of the project, from before it moved to the engine.
        SessionStore.shared.saveSession(LegacySessionConfig(id: engineSessionId, name: "Copia vieja", workingDirectory: root,
                                                      type: .agent, projectId: project.id))
        appSession = LegacySessionConfig(name: "De la app", workingDirectory: root, type: .agent, projectId: appProject.id)
        SessionStore.shared.saveSession(appSession)

        let listed = wireSession(engineSessionId, name: "En el motor", status: .stopped)
        let created = wireSession(createdSessionId, name: "Nueva", status: .running)
        let wireProject = KoeWire.Project(id: project.id.uuidString.lowercased(), rev: 1, name: project.name,
                                            color: project.color.rawValue, icon: project.icon.rawValue)
        engine = FakeEngine()
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: [listed]))
            case RPCMethods.ProjectList.name:
                // Only `project` is the engine's: `appProject` is the app's old copy.
                return RPCResult(id: rpc.id, RPCMethods.ProjectList.self,
                                 result: ProjectListResult(projects: [wireProject]))
            case RPCMethods.SessionCreate.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionCreate.self, result: SessionCreateResult(session: created))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        client = EngineClient(configuration: engine.configuration())
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
    }

    override func tearDown() async throws {
        await client?.disconnect()
        client = nil
        engine = nil
        let defaults = UserDefaults.standard
        for (key, value) in zip(Self.storeKeys, savedDefaults) {
            if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
        }
        try await super.tearDown()
    }

    private func wireSession(_ id: UUID, name: String, status: SessionStatus, rev: Int64 = 1) -> KoeWire.Session {
        KoeWire.Session(id: id.uuidString.lowercased(), rev: rev, name: name, kind: .agent,
                          projectID: project.id.uuidString.lowercased(), path: "~/p", fullPath: "/tmp/p",
                          sortOrder: 0, isOrchestrator: false, agentSessionID: "agent-\(name)",
                          status: status, activity: .idle, activeSubagentIDs: [], holdingPeerMessage: false)
    }

    private func storedSessions() -> Data? {
        UserDefaults.standard.data(forKey: "savedSessions")
    }

    private func sentRPCs(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func waitForRPC(_ method: String) async throws -> RPC {
        try await waitUntil(3, method) { !sentRPCs(method).isEmpty }
        // A late duplicate would show up here.
        try await Task.sleep(for: .milliseconds(50))
        let calls = sentRPCs(method)
        XCTAssertEqual(calls.count, 1, "exactly one \(method)")
        return calls[0]
    }

    private func managerFollowingTheEngine() async throws -> MacOpenPanels {
        let manager = MacOpenPanels()
        let client = client!
        manager.engineHost = EngineSessionHost { client }
        try await waitUntil(3, "the engine's session shows") {
            manager.sidebar.sessions.contains { $0.id == engineSessionId }
        }
        return manager
    }

    func testMCPRestartWaitsForCloseEvenWhenTheMirrorStillSaysRunning() async throws {
        let manager = try await managerFollowingTheEngine()
        defer { manager.closeAllSessions() }
        var row = wireSession(createdSessionId, name: "Working", status: .running, rev: 2)
        row.provider = .claudeCode
        manager.adoptEngineSession(row)
        let service = MCPServersService(openPanels: manager, isSessionBusy: { _ in false })
        XCTAssertEqual(service.runningSessions(of: project.id).map(\.id), [createdSessionId!])
        service.markNeedsRestart(project.id)
        engine.rpcResponder = { rpc in
            if rpc.method == RPCMethods.SessionClose.name { return nil }
            return RPCResult(id: rpc.id, result: [:])
        }
        let restart = Task { await service.restartSessions(of: project.id) }
        let close = try await waitForRPC(RPCMethods.SessionClose.name)
        XCTAssertTrue(sentRPCs(RPCMethods.SessionStart.name).isEmpty)
        XCTAssertTrue(service.pendingRestartProjects.contains(project.id))
        engine.current?.deliver(Frame(RPCResult(id: close.id, result: [:])))
        let result = await restart.value
        XCTAssertEqual(result.restarted, ["Working"])
        XCTAssertEqual(sentRPCs(RPCMethods.SessionStart.name).map { $0.params?["session_id"] }, [.string(EngineID.wire(createdSessionId))])
        XCTAssertFalse(service.pendingRestartProjects.contains(project.id))
    }

    func testMCPRestartReportsACloseRefusalAndKeepsThePanel() async throws {
        let manager = try await managerFollowingTheEngine()
        defer { manager.closeAllSessions() }
        var row = wireSession(createdSessionId, name: "Working", status: .running, rev: 2)
        row.provider = .claudeCode
        manager.adoptEngineSession(row)
        let panel = try XCTUnwrap(manager.mounted.first)
        let service = MCPServersService(openPanels: manager, isSessionBusy: { _ in false })
        XCTAssertEqual(service.runningSessions(of: project.id).map(\.id), [createdSessionId!])
        service.markNeedsRestart(project.id)
        engine.rpcResponder = { rpc in
            if rpc.method == RPCMethods.SessionClose.name {
                return RPCResult(id: rpc.id, error: RPCError(code: .unavailable, message: "refused"))
            }
            return RPCResult(id: rpc.id, result: [:])
        }
        let result = await service.restartSessions(of: project.id)
        XCTAssertTrue(result.restarted.isEmpty)
        XCTAssertEqual(result.failed, ["Working"])
        XCTAssertTrue(service.pendingRestartProjects.contains(project.id))
        XCTAssertEqual(manager.actions.actionFailure?.title, L10n.sessionCloseFailedTitle(name: "Working"))
        XCTAssertTrue(manager.mounted.first === panel)
        XCTAssertTrue(sentRPCs(RPCMethods.SessionStart.name).isEmpty)
    }

    // MARK: Sessions from the mirror

    func testNewSessionsPrecedeDraggedSessionsAcrossMirrorUpdates() async throws {
        let manager = try await managerFollowingTheEngine()
        let other = UUID()
        var second = wireSession(other, name: "Second", status: .stopped)
        second.sortOrder = -1
        engine.current?.deliver(Frame(SessionUpsert(session: second), seq: 1))
        try await waitUntil(3, "second session") { manager.sidebar.sessions.contains { $0.id == other } }
        manager.sidebar.moveSessions(from: IndexSet(integer: 0), to: 2, in: project.id)

        var newest = wireSession(createdSessionId, name: "Newest", status: .stopped)
        newest.sortOrder = -2
        let expected = [createdSessionId!, engineSessionId!, other]
        manager.adoptEngineSession(newest)
        XCTAssertEqual(manager.sidebar.sessions.map(\.id), expected)
        newest.rev = 2
        engine.current?.deliver(Frame(SessionUpsert(session: newest), seq: 2))
        try await waitUntil(3, "creation mirrored") { manager.engineHost?.session(self.createdSessionId)?.rev == 2 }
        XCTAssertEqual(manager.sidebar.sessions.map(\.id), expected)
    }

    func testEngineProjectShowsTheEngineSessionsAndNotItsStoredCopies() async throws {
        let manager = try await managerFollowingTheEngine()
        let before = storedSessions()

        let shown = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == engineSessionId })
        XCTAssertEqual(shown.name, "En el motor", "the engine's session, not the app's old copy")
        XCTAssertEqual(shown.projectId, project.id)
        XCTAssertEqual(shown.agentSessionId, "agent-En el motor")
        XCTAssertEqual(manager.sidebar.sessions.filter { $0.projectId == project.id }.count, 1)
        XCTAssertFalse(manager.sidebar.sessions.contains { $0.id == appSession.id },
                       "one mode for the whole app: no project shows its stored sessions on the engine")

        let watch = try await waitForRPC(RPCMethods.ChatWatch.name)
        XCTAssertEqual(watch.params?["all"], .bool(true))

        // Another client creates and removes a session: it appears and goes without a restart.
        let other = UUID()
        engine.current?.deliver(Frame(SessionUpsert(session: wireSession(other, name: "Otra", status: .running)), seq: 1))
        try await waitUntil(3, "the other client's session appears") { manager.sidebar.sessions.contains { $0.id == other } }
        engine.current?.deliver(Frame(SessionRemoved(sessionID: other.uuidString.lowercased()), seq: 2))
        try await waitUntil(3, "the removed session goes") { !manager.sidebar.sessions.contains { $0.id == other } }

        XCTAssertEqual(storedSessions(), before, "nothing of the engine is written to savedSessions")
    }

    /// On the engine the host starts with no project at all (Koe
    /// needs it), also when the mode changes after the manager was set up.
    func testTheEngineModeAsksForTheEngineWithoutProjects() async throws {
        UserDefaults.standard.removeObject(forKey: "savedSessions")
        let manager = MacOpenPanels()
        XCTAssertTrue(manager.sidebar.projects.isEmpty)
        var asked = 0
        manager.engineHost = EngineSessionHost {
            asked += 1
            throw EngineRPCError.notConnected
        }
        try await waitUntil(3, "the host asks for the engine") { asked > 0 }
    }

    // MARK: Lifecycle

    func testOfflineSelectionReadsAnotherAttachedLocalSessionWithoutStartingAnAgent() async throws {
        let manager = try await managerFollowingTheEngine()
        let state = AppState()
        manager.appState = state
        let stopped = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == engineSessionId })
        let first = UUID(), second = UUID()
        for (index, id) in [first, second].enumerated() {
            engine.current?.deliver(Frame(SessionUpsert(session: wireSession(id, name: "Loaded", status: .running)),
                                          seq: UInt64(index + 1)))
        }
        try await waitUntil(3, "both sessions attached") { manager.mounted.count == 2 }
        manager.selection.activeSessionId = first
        let config = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == second })
        state.appendMessage(ChatMessage(text: "cached", type: .user), for: second)
        await client.disconnect()
        try await waitUntil(3, "offline") { manager.engineHost?.isConnected == false }
        XCTAssertFalse(manager.canSelectSession(stopped.id, connected: false))
        XCTAssertTrue(manager.canSelectSession(config.id, connected: false))
        manager.selectSession(config)
        XCTAssertEqual(manager.activeSession?.id, second)
        XCTAssertEqual(state.observedSession(for: second).messages.last?.text, "cached")
        XCTAssertTrue(sentRPCs(RPCMethods.SessionStart.name).isEmpty)
    }

    func testOpenSessionFootprint() async throws {
        func footprint() -> UInt64 {
            var info = task_vm_info_data_t()
            var count = mach_msg_type_number_t(MemoryLayout.size(ofValue: info) / MemoryLayout<integer_t>.size)
            let result = withUnsafeMutablePointer(to: &info) {
                $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                    task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
                }
            }
            XCTAssertEqual(result, KERN_SUCCESS)
            return info.phys_footprint
        }
        let ids = (0..<210).map { _ in UUID() }
        let rows = ids.enumerated().map { wireSession($1, name: "test-\($0)", status: $0 < 30 ? .running : .stopped) }
        let (fake, client) = try await ownEngine(sessions: rows) { rpc in
            if rpc.method == RPCMethods.ChatHistory.name {
                return RPCResult(id: rpc.id, RPCMethods.ChatHistory.self,
                                 result: ChatHistoryResult(items: [], hasMore: false, cursor: nil))
            }
            if rpc.method == RPCMethods.TerminalSubscribe.name {
                return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                    buffer: Data(), cols: 80, rows: 24, driverClientID: "mac"))
            }
            return nil
        }
        let manager = MacOpenPanels()
        let state = AppState()
        let dispatcher = ActionDispatcher(state: state)
        let chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        defer { withExtendedLifetime(chat) {} }
        manager.appState = state
        manager.actionDispatcher = dispatcher
        let baseline = footprint()
        manager.engineHost = EngineSessionHost { client }
        try await waitUntil(15, "all open chats ready") {
            manager.mounted.count == 30 && state.historyLoadingSessionIds.isEmpty &&
                ids.prefix(30).allSatisfy { state.sessions[$0]?.agentSessionId != nil }
        }
        let opened = footprint()
        for index in 0..<30 {
            for (offset, id) in ids.prefix(30).enumerated() {
                let item = ChatItem(id: "reply-\(index)", sessionID: EngineID.wire(id), rev: 1, ts: Int64(index),
                                    kind: .assistant, assistant: ChatAssistant(text: "\(id)-\(index)" + String(repeating: "x", count: 512)))
                fake.current?.deliver(Frame(ChatUpsert(item: item), seq: UInt64(index * 30 + offset + 1)))
            }
            try await waitUntil(10, "one reply per open chat") {
                ids.prefix(30).allSatisfy { state.messages(for: $0).filter { $0.type == .assistant }.count == index + 1 }
            }
        }
        print("Footprint in bytes: baseline=\(baseline) open=\(opened) history=\(footprint())")
        XCTAssertTrue(sent(RPCMethods.SessionStart.name, on: fake).isEmpty)
    }

    func testOpeningAStoppedSessionStartsItWithItsProviders() async throws {
        let manager = try await managerFollowingTheEngine()
        let config = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == engineSessionId })

        manager.launchSession(config)
        let session = try XCTUnwrap(manager.mounted.first { $0.id == engineSessionId })
        XCTAssertNotNil(manager.engineHost?.list?.feed(for: session.id))
        XCTAssertNil(manager.sidebar.sessions.first(where: { $0.id == session.id })?.agentSessionId.flatMap(UUID.init(uuidString:)), "no Claude id allocated by the app")

        let start = try await waitForRPC(RPCMethods.SessionStart.name)
        XCTAssertEqual(start.params?["session_id"], .string(engineSessionId.uuidString.lowercased()))

        // The session runs with a new agent session id: adopted in memory only.
        let before = storedSessions()
        engine.current?.deliver(Frame(SessionPatch(sessionID: engineSessionId.uuidString.lowercased(), rev: 2,
                                                   changes: SessionChanges(agentSessionID: "agent-2", status: .running)), seq: 1))
        try await waitUntil(3, "the new agent session id is adopted") { manager.sidebar.sessions.first(where: { $0.id == session.id })?.agentSessionId == "agent-2" }
        XCTAssertEqual(storedSessions(), before)

        manager.actions.clearSession(engineSessionId)
        _ = try await waitForRPC(RPCMethods.SessionClear.name)
        XCTAssertTrue(sentRPCs(RPCMethods.SessionSend.name).isEmpty, "no /clear prompt")

        manager.closeSession(session)
        _ = try await waitForRPC(RPCMethods.SessionClose.name)
        try await waitUntil(3, "the session closes in the app") { manager.mounted.isEmpty }
        XCTAssertEqual(storedSessions(), before)
    }

    func testOnlyASessionAtTheRootCanBecomeTheMainOne() async throws {
        let manager = try await managerFollowingTheEngine()
        let root = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == engineSessionId })
        manager.sidebar.projects = [ProjectSummary(id: project.id, name: "Alfa", color: "blue", icon: "folder.fill",
                                           rootDirectory: root.workingDirectory.path)]
        var other = wireSession(UUID(), name: "Other", status: .stopped)
        other.fullPath = root.workingDirectory.appendingPathComponent("sub").path
        let elsewhere = try XCTUnwrap(manager.adoptEngineSession(other))
        XCTAssertFalse(manager.actions.projectActions.makeMainSession(elsewhere))
        XCTAssertTrue(manager.actions.projectActions.makeMainSession(root))
    }

    func testReplacingTheLocalClientRetiresItsObserversFirst() async throws {
        let manager = try await managerFollowingTheEngine()
        let old = try XCTUnwrap(manager.engineHost)
        let session = wireSession(createdSessionId, name: "Old", status: .running)
        _ = manager.adoptEngineSession(session)
        let attached = try XCTUnwrap(manager.mounted.first { $0.id == createdSessionId })
        let (_, next) = try await ownEngine(sessions: [])
        manager.engineHost = EngineSessionHost {
            XCTAssertNil(old.mirror?.onChange)
            XCTAssertNil(manager.engineHost?.list?.feed(for: attached.id))
            return next
        }
        try await waitUntil(3, "new list") { manager.engineHost?.isLoaded == true }
        XCTAssertFalse(manager.actions.isEngineSession(createdSessionId))
        XCTAssertTrue(manager.mounted.isEmpty)
    }

    func testRestoreWithoutAUsableSelectionLeavesTheDetailEmpty() async throws {
        for selected in [nil, engineSessionId, UUID()] as [UUID?] {
            var dormant = wireSession(createdSessionId, name: "Restored", status: .running)
            dormant.dormant = true
            let closed = wireSession(engineSessionId, name: "Closed", status: .stopped)
            let (fake, client) = try await ownEngine(sessions: [closed, dormant])
            let manager = MacOpenPanels()
            let state = AppState()
            manager.appState = state
            manager.sessionLaunch.save(open: [createdSessionId] + [selected].compactMap { $0 },
                                       active: selected, importing: false)
            manager.restoreLastSessions()
            manager.engineHost = EngineSessionHost { client }
            try await waitUntil(3, "dormant session restored") {
                manager.sidebar.engineListsLoaded && manager.mounted.contains { $0.id == self.createdSessionId }
            }
            XCTAssertNil(manager.selection.activeSessionId)
            XCTAssertNil(manager.activeSession)
            XCTAssertTrue(sent(RPCMethods.SessionStart.name, on: fake).isEmpty)
            manager.closeAllSessions()
        }
    }

    func testWatchingADormantSessionDoesNotSelectOrStartIt() async throws {
        let manager = try await managerFollowingTheEngine()
        let state = AppState()
        manager.appState = state
        var dormant = wireSession(engineSessionId, name: "Restored", status: .running, rev: 2)
        dormant.dormant = true
        engine.current?.deliver(Frame(SessionUpsert(session: dormant), seq: 1))
        try await waitUntil(3, "dormant session attached") { manager.mounted.count == 1 }
        XCTAssertNil(manager.selection.activeSessionId)
        XCTAssertTrue(manager.sidebar.running.contains(engineSessionId))
        XCTAssertTrue(sentRPCs(RPCMethods.SessionStart.name).isEmpty)
        manager.closeAllSessions()
        XCTAssertNil(manager.engineHost?.mirror?.onChange)
        XCTAssertTrue(manager.mounted.isEmpty)
    }

    /// An open session closed and started from another device: its agent may ask in its terminal
    /// before the session runs, so the terminal is followed from the start.
    func testAnOpenSessionStartedAgainShowsItsTerminalWhileItStarts() async throws {
        let answer = try XCTUnwrap(engine.rpcResponder)
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.TerminalSubscribe.name else { return answer(rpc) }
            return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self,
                             result: TerminalSubscribeResult(buffer: Data("trust?".utf8), cols: 80, rows: 24))
        }
        let manager = try await managerFollowingTheEngine()
        defer { manager.closeAllSessions() }
        let state = AppState()
        manager.appState = state
        let id = EngineID.wire(engineSessionId)
        engine.current?.deliver(Frame(SessionUpsert(session: wireSession(engineSessionId, name: "Open", status: .running, rev: 2)), seq: 1))
        try await waitUntil(3, "the running session's terminal") { manager.mounted.first?.agent.isSubscribed == true }
        let terminal = try XCTUnwrap(manager.mounted.first?.agent)

        engine.current?.deliver(Frame(SessionPatch(sessionID: id, rev: 3, changes: SessionChanges(status: .stopped)), seq: 2))
        try await waitUntil(3, "stopped") { manager.engineHost?.session(self.engineSessionId)?.status == .stopped }
        engine.current?.deliver(Frame(TerminalClosed(sessionID: id, slot: "agent", reason: .exited)))
        try await waitUntil(3, "closed") { !terminal.isSubscribed }

        engine.current?.deliver(Frame(SessionPatch(sessionID: id, rev: 4, changes: SessionChanges(
            status: .starting, activity: .waitingFolderTrust)), seq: 3))
        try await waitUntil(3, "the starting session's terminal") { terminal.isSubscribed }
        XCTAssertTrue(terminal.screenText.contains("trust?"))
    }

    func testCreateAndUpsertShareOneProviderInEitherOrder() async throws {
        let manager = try await managerFollowingTheEngine()
        for (index, eventFirst) in [true, false].enumerated() {
            let id = UUID()
            let reply = wireSession(id, name: "Original", status: .running)
            let event = wireSession(id, name: "Updated", status: .running, rev: 2)
            if !eventFirst { _ = manager.adoptEngineSession(reply) }
            let first = manager.mounted.first { $0.id == id }
            engine.current?.deliver(Frame(SessionUpsert(session: event), seq: UInt64(index + 1)))
            try await waitUntil(3, "newer listing") { manager.engineHost?.session(id)?.rev == 2 }
            let attached = try XCTUnwrap(manager.mounted.first { $0.id == id })
            if eventFirst { _ = manager.adoptEngineSession(reply) }
            else { XCTAssertTrue(first === attached) }
            XCTAssertEqual(manager.sidebar.sessions.filter { $0.id == id }.map(\.name), ["Updated"])
            XCTAssertTrue(manager.mounted.first { $0.id == id } === attached)
        }
        XCTAssertEqual(sentRPCs(RPCMethods.ChatWatch.name).count, 1)
        XCTAssertTrue(sentRPCs(RPCMethods.SessionStart.name).isEmpty)
    }

    func testCreatingUsesTheEngineIdAndDeletingDeletesNothingLocal() async throws {
        let manager = try await managerFollowingTheEngine()
        let before = storedSessions()

        let requested = SessionSnapshot(name: "Nueva", workingDirectory: URL(fileURLWithPath: "/tmp/p"), type: .agent,
                                      projectId: project.id)
        manager.actions.createSession(config: requested)
        let create = try await waitForRPC(RPCMethods.SessionCreate.name)
        XCTAssertEqual(create.params?["project_id"], .string(project.id.uuidString.lowercased()))
        XCTAssertEqual(create.params?["name"], .string("Nueva"))
        try await waitUntil(3, "the created session opens") { manager.mounted.contains { $0.id == createdSessionId } }
        XCTAssertFalse(manager.sidebar.sessions.contains { $0.id == requested.id }, "the app's id is not used")
        XCTAssertTrue(manager.sidebar.sessions.contains { $0.id == createdSessionId })
        XCTAssertTrue(sentRPCs(RPCMethods.SessionStart.name).isEmpty, "session.create already started it")

        let created = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == createdSessionId })
        manager.actions.deleteSession(created)
        let delete = try await waitForRPC(RPCMethods.SessionDelete.name)
        XCTAssertEqual(delete.params?["session_id"], .string(createdSessionId.uuidString.lowercased()))
        try await waitUntil(3, "the deleted session goes") {
            !manager.sidebar.sessions.contains { $0.id == createdSessionId } && manager.mounted.isEmpty
        }
        XCTAssertEqual(storedSessions(), before, "the app deletes nothing of its own")
    }

    // MARK: The agent of a new session

    /// An engine with the catalogue of the agent-catalogue tests, that lists one `acp`
    /// session, and answers `session.create` with the created session.
    private func managerOnACatalogueEngine() async throws -> (MacOpenPanels, FakeEngine) {
        var acp = wireSession(engineSessionId, name: "Gemini", status: .stopped)
        acp.provider = .acp
        acp.agent = "fake-acp"
        let created = wireSession(createdSessionId, name: "Nueva", status: .running)
        let (fake, client) = try await ownEngine(sessions: [acp]) { rpc in
            switch rpc.method {
            case RPCMethods.AgentsList.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsList.self,
                                 result: AgentsListResult(agents: EngineAgentCatalogTests.catalogue))
            case RPCMethods.SessionCreate.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionCreate.self, result: SessionCreateResult(session: created))
            default:
                return nil
            }
        }
        let manager = MacOpenPanels()
        manager.engineHost = EngineSessionHost { client }
        try await waitUntil(3, "the catalogue and the project load") {
            manager.actions.sessionAgents.choices.count == 4 && manager.sidebar.isEngineProject(project.id)
        }
        return (manager, fake)
    }

    /// Ajustes → Agente on a mode other than the default, so a missing `permission_mode` is
    /// the agent's doing.
    private func withAppPermissionMode(_ mode: AgentPermissionMode) {
        let defaults = UserDefaults.standard
        let saved = defaults.object(forKey: AgentPermissionMode.settingKey)
        defaults.set(mode.rawValue, forKey: AgentPermissionMode.settingKey)
        addTeardownBlock {
            if let saved { defaults.set(saved, forKey: AgentPermissionMode.settingKey) } else {
                defaults.removeObject(forKey: AgentPermissionMode.settingKey)
            }
        }
    }

    func testAnAgentOfTheCatalogueIsCreatedWithItsIdAndNoAppMode() async throws {
        withAppPermissionMode(.acceptEdits)
        let (manager, fake) = try await managerOnACatalogueEngine()
        XCTAssertEqual(manager.actions.sessionAgents.choices.map(\.name), ["Claude Code", "Codex", "OpenCode", "Fake ACP"])
        let fakeACP = try XCTUnwrap(manager.actions.sessionAgents.choices.last)

        let requested = SessionSnapshot(name: "Nueva", workingDirectory: URL(fileURLWithPath: "/tmp/p"), type: .agent,
                                        projectId: project.id)
        manager.actions.createSession(config: requested, agent: fakeACP)
        try await waitUntil(3, "session.create") { !sent(RPCMethods.SessionCreate.name, on: fake).isEmpty }
        let create = try XCTUnwrap(sent(RPCMethods.SessionCreate.name, on: fake).first)
        XCTAssertEqual(create.params?["agent"], .string("fake-acp"), "the catalogue's id, untouched")
        XCTAssertEqual(create.params?["provider"], .string("acp"))
        XCTAssertNil(create.params?["permission_mode"], "the engine applies the agent's own")
        try await waitUntil(3, "the created session opens") { manager.mounted.contains { $0.id == createdSessionId } }
    }

    func testAnUntouchedNewSessionLeavesTheAgentAndItsModeToTheEngine() async throws {
        withAppPermissionMode(.acceptEdits)
        let manager = try await managerFollowingTheEngine()

        manager.actions.createSession(config: SessionSnapshot(name: "Nueva", workingDirectory: URL(fileURLWithPath: "/tmp/p"),
                                                      type: .agent, projectId: project.id),
                              agent: SessionAgentForm(agents: manager.actions.sessionAgents, selection: AgentSelection()).sentAgent)
        let create = try await waitForRPC(RPCMethods.SessionCreate.name)
        XCTAssertNil(create.params?["agent"])
        XCTAssertNil(create.params?["provider"])
        XCTAssertNil(create.params?["permission_mode"])
    }

    func testADuplicateStartsFromTheOriginalsAgent() async throws {
        let (manager, fake) = try await managerOnACatalogueEngine()
        let original = try XCTUnwrap(manager.actions.agentChoiceId(of: engineSessionId))
        XCTAssertEqual(original, "fake-acp", "an acp session's agent is its catalogue id")
        let form = SessionAgentForm(agents: manager.actions.sessionAgents, selection: AgentSelection(original: original))
        XCTAssertEqual(form.agent?.id, "fake-acp")
        // Untouched, the duplicate is asked for on that agent, not on the engine's default.
        manager.actions.createSession(config: SessionSnapshot(name: "Copia", workingDirectory: URL(fileURLWithPath: "/tmp/p"),
                                                      type: .agent, projectId: project.id),
                              agent: form.sentAgent, model: form.sentModel)
        try await waitUntil(3, "session.create") { !sent(RPCMethods.SessionCreate.name, on: fake).isEmpty }
        XCTAssertEqual(sent(RPCMethods.SessionCreate.name, on: fake).first?.params?["agent"], .string("fake-acp"))
    }

    // MARK: Koe on the engine

    private func storeAppKoe() -> LegacySessionConfig {
        var koe = LegacySessionConfig(name: "Koe", workingDirectory: URL(fileURLWithPath: "/tmp/koe-app", isDirectory: true),
                                type: .agent, agentProvider: .claudeCode)
        koe.role = .orchestrator
        SessionStore.shared.saveSession(koe)
        return koe
    }

    func testOnTheEngineTheAppsKoeIsHiddenAndNeverLaunched() async throws {
        let appKoe = storeAppKoe()
        let before = storedSessions()
        let manager = try await managerFollowingTheEngine()
        XCTAssertNil(manager.sidebar.orchestratorConfig, "the app's Koe shows on the engine")
        XCTAssertFalse(manager.sidebar.sessions.contains { $0.id == appKoe.id })
        XCTAssertTrue(manager.mounted.isEmpty, "the app's Koe was launched")
        XCTAssertEqual(storedSessions(), before)
    }

    func testKoeOnTheEngineIsTheMacsKoeWithTheEnginesProviders() async throws {
        let appKoe = storeAppKoe()
        let koeId = UUID()
        let koe = KoeWire.Session(id: koeId.uuidString.lowercased(), rev: 1, name: "Koe", kind: .agent,
                                    path: "/tmp/koe-app", fullPath: "/tmp/koe-app", sortOrder: 0,
                                    isOrchestrator: true, role: .orchestrator, agentSessionID: "agent-koe",
                                    status: .running, activity: .idle, activeSubagentIDs: [], holdingPeerMessage: false)
        let engine = FakeEngine()
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: []))
            case RPCMethods.KoeEnsure.name:
                return RPCResult(id: rpc.id, RPCMethods.KoeEnsure.self, result: KoeEnsureResult(session: koe, created: true))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        let koeClient = EngineClient(configuration: engine.configuration())
        let state = await koeClient.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        defer { Task { await koeClient.disconnect() } }
        let manager = MacOpenPanels()
        manager.engineHost = EngineSessionHost { koeClient }
        let before = storedSessions()

        let config = try await manager.ensureEngineKoe()

        let calls = engine.transports.flatMap(\.sentFrames).compactMap { frame -> RPC? in
            if case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.KoeEnsure.name { return rpc }
            return nil
        }
        XCTAssertEqual(calls.count, 1)
        XCTAssertEqual(calls.first?.params?["path"], .string("/tmp/koe-app"), "the app's Koe folder")
        XCTAssertEqual(config.id, koeId)
        XCTAssertTrue(config.isOrchestrator)
        XCTAssertEqual(manager.sidebar.orchestratorConfig?.id, koeId)
        XCTAssertEqual(manager.sidebar.sessions.filter(\.isOrchestrator).count, 1)
        XCTAssertNil(manager.sessionLaunch.engineKoeError)
        let running = try XCTUnwrap(manager.mounted.first { $0.id == koeId }, "Koe did not open")
        XCTAssertNotNil(manager.engineHost?.list?.feed(for: running.id))
        XCTAssertFalse(manager.mounted.contains { $0.id == appKoe.id })
        XCTAssertEqual(storedSessions(), before, "Koe on the engine writes nothing to the store")
    }

    func testLaunchLeavesStoppedKoeToTheReopeningEngine() async throws {
        try await checkStoppedKoe(reopened: true)
        try await checkStoppedKoe(reopened: false)
    }

    private func checkStoppedKoe(reopened: Bool) async throws {
        let id = UUID()
        UserDefaults.standard.set([id.uuidString], forKey: MacSessionLaunch.lastRunningSessionIdsKey)
        let koe = KoeWire.Session(id: EngineID.wire(id), rev: 1, name: "Koe", kind: .agent,
                                    path: "/tmp/koe", fullPath: "/tmp/koe", sortOrder: 0,
                                    isOrchestrator: true, role: .orchestrator, agentSessionID: "agent-koe",
                                    status: .stopped, activity: .idle, activeSubagentIDs: [], holdingPeerMessage: false)
        let (fake, client) = try await ownEngine(sessions: [koe]) { rpc in
            guard rpc.method == RPCMethods.KoeEnsure.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.KoeEnsure.self, result: KoeEnsureResult(session: koe, created: false))
        }
        let manager = MacOpenPanels()
        let host = EngineSessionHost { client }
        manager.engineHost = host
        try await waitUntil(3, "the initial list") { host.isLoaded }
        manager.restoreLastSessions()
        try await manager.ensureEngineKoe(atLaunch: true)
        try await waitUntil(3, "restore processed the previous selection") { !manager.sessionLaunch.isRestoring }
        XCTAssertEqual(manager.sidebar.orchestratorConfig?.id, id)
        XCTAssertTrue(manager.mounted.isEmpty)
        XCTAssertTrue(sent(RPCMethods.SessionStart.name, on: fake).isEmpty)
        if !reopened {
            manager.openOrchestrator()
            try await waitUntil(3, "explicit opening starts Koe") { !sent(RPCMethods.SessionStart.name, on: fake).isEmpty }
            XCTAssertEqual(sent(RPCMethods.SessionStart.name, on: fake).count, 1)
            return
        }
        fake.current?.deliver(Frame(SessionPatch(sessionID: koe.id, rev: 2,
                                                changes: SessionChanges(status: .running)), seq: 1))
        try await waitUntil(3, "Koe attached") { manager.mounted.map(\.id) == [id] }
        XCTAssertTrue(sent(RPCMethods.SessionStart.name, on: fake).isEmpty)
    }
}

// MARK: Projects and the sessions' restore with the engine

extension MacWindowEngineTests {
    /// An engine of the test's own: `sessions` and `projects` listed, and `answer` for the
    /// rest; without `projects` it lists the test's project, whose sessions the Mac shows.
    private func ownEngine(sessions: [KoeWire.Session] = [],
                           projects listed: [KoeWire.Project]? = nil, answersProjects: Bool = true,
                           answer: (@Sendable (RPC) -> RPCResult?)? = nil) async throws -> (FakeEngine, EngineClient) {
        let projects = listed ?? [wireProject(rev: 1, name: project.name, color: project.color.rawValue,
                                              icon: project.icon.rawValue)]
        let fake = FakeEngine()
        fake.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: sessions))
            case RPCMethods.ProjectList.name:
                guard answersProjects else { return nil }
                return RPCResult(id: rpc.id, RPCMethods.ProjectList.self, result: ProjectListResult(projects: projects))
            default:
                return answer?(rpc) ?? RPCResult(id: rpc.id, result: [:])
            }
        }
        let client = EngineClient(configuration: fake.configuration())
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        addTeardownBlock { await client.disconnect() }
        return (fake, client)
    }

    private func wireProject(rev: Int64, name: String, color: String, icon: String) -> KoeWire.Project {
        KoeWire.Project(id: project.id.uuidString.lowercased(), rev: rev, name: name, color: color, icon: icon)
    }

    private func sent(_ method: String, on fake: FakeEngine) -> [RPC] {
        fake.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    /// A project changed on the iPhone or by an agent reaches the Mac's list, and nothing goes
    /// back to the engine.
    func testAnEngineProjectsChangesReachTheAppsCopy() async throws {
        let listed = wireProject(rev: 1, name: project.name, color: project.color.rawValue, icon: project.icon.rawValue)
        let (fake, client) = try await ownEngine(projects: [listed])
        let manager = MacOpenPanels()
        let host = EngineSessionHost { client }
        manager.engineHost = host
        try await waitUntil(3, "the engine's projects load") { host.hostProjects.loaded }

        fake.current?.deliver(Frame(ProjectUpsert(project: wireProject(rev: 2, name: "Motor nuevo", color: "red", icon: "star.fill")), seq: 1))
        try await waitUntil(3, "the change reaches the app") {
            manager.sidebar.projects.first { $0.id == project.id }?.name == "Motor nuevo"
        }
        let shown = try XCTUnwrap(manager.sidebar.projects.first { $0.id == project.id })
        XCTAssertEqual(shown.projectColor, .red)
        XCTAssertEqual(shown.projectIcon, .star)
        XCTAssertNil(UserDefaults.standard.data(forKey: "savedProjects"), "nothing of the engine's projects is stored")
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(sent(RPCMethods.ProjectUpdate.name, on: fake).isEmpty, "the engine's change does not go back")
        XCTAssertTrue(sent(RPCMethods.ProjectSetImage.name, on: fake).isEmpty)
    }

    /// A project renamed on the Mac goes to the engine with `project.update` (only the name),
    /// and the mirror's older copy does not undo the engine's answer.
    func testRenamingAnEngineProjectSendsProjectUpdate() async throws {
        let listed = wireProject(rev: 1, name: project.name, color: project.color.rawValue, icon: project.icon.rawValue)
        let renamed = wireProject(rev: 2, name: "Otro", color: project.color.rawValue, icon: project.icon.rawValue)
        let (fake, client) = try await ownEngine(projects: [listed]) { rpc in
            guard rpc.method == RPCMethods.ProjectUpdate.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.ProjectUpdate.self, result: ProjectUpdateResult(project: renamed))
        }
        let manager = MacOpenPanels()
        let host = EngineSessionHost { client }
        manager.engineHost = host
        try await waitUntil(3, "the engine's projects load") { host.hostProjects.loaded }
        let stored = try XCTUnwrap(manager.sidebar.projects.first { $0.id == project.id })

        manager.actions.projectActions.renameProject(stored, newName: "Otro")
        try await waitUntil(3, "project.update") { !sent(RPCMethods.ProjectUpdate.name, on: fake).isEmpty }
        let update = try XCTUnwrap(sent(RPCMethods.ProjectUpdate.name, on: fake).first)
        XCTAssertEqual(update.params?["project_id"], .string(project.id.uuidString.lowercased()))
        XCTAssertEqual(update.params?["name"], .string("Otro"))
        XCTAssertNil(update.params?["color"])
        XCTAssertNil(update.params?["icon"])
        try await waitUntil(3, "the reply reaches the shared mirror before any upsert") {
            host.hostProjects.list.projects[listed.id]?.rev == renamed.rev
        }
        host.hostProjects.adopt(listed)
        XCTAssertEqual(host.hostProjects.list.projects[listed.id], renamed)
        manager.refreshEngineProjects()
        XCTAssertEqual(manager.sidebar.projects.first { $0.id == project.id }?.name, "Otro")
    }

    /// «New project» on the Mac's own engine: its one `project.create` carries the colour and the
    /// icon the form showed, and the project's agent and model only when they were chosen there, a
    /// model always with its agent. The main session is the engine's own, started, and takes them
    /// from the project.
    func testNewProjectSendsItsLookAndItsAgentOnlyWhenChosen() async throws {
        let projectId = project.id.uuidString.lowercased()
        let made = wireProject(rev: 1, name: "Web", color: "teal", icon: "leaf.fill")
        let main = wireSession(createdSessionId, name: "Web", status: .running)
        let (fake, client) = try await ownEngine(projects: []) { rpc in
            guard rpc.method == RPCMethods.ProjectCreate.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.ProjectCreate.self, result: ProjectCreateResult(project: made, session: main))
        }
        let manager = MacOpenPanels()
        let host = EngineSessionHost { client }
        manager.engineHost = host
        try await waitUntil(3, "the engine's projects load") { host.hostProjects.loaded }
        var codex = EngineAgentCatalogTests.catalogue[1]
        codex.models = [PlanModelOption(value: "gpt-5.5", displayName: "GPT-5.5")]
        let agents = SessionAgents(catalog: EngineAgentCatalogList(agents: [EngineAgentCatalogTests.catalogue[0], codex]))

        let cases: [(what: String, choose: (inout AgentSelection) -> Void, agent: String?, model: String?)] = [
            ("untouched", { _ in }, nil, nil),
            ("an agent", { $0.choose(agent: "codex") }, "codex", nil),
            ("a model alone, with its agent", { $0.choose(model: "gpt-5.5", of: "codex") }, "codex", "gpt-5.5"),
            ("an agent and a model", {
                $0.choose(agent: "codex")
                $0.choose(model: "gpt-5.5", of: "codex")
            }, "codex", "gpt-5.5"),
        ]
        for (index, expected) in cases.enumerated() {
            let form = NewProjectForm()
            form.choose(folder: "/tmp/web", shown: "/tmp/web")
            form.type(name: "Web")
            form.choose(color: .teal)
            form.choose(icon: .leaf)
            expected.choose(&form.agent)

            let id = await manager.actions.projectActions.createProject(try XCTUnwrap(form.draft(agents: agents)))

            XCTAssertEqual(id.map(EngineID.wire), projectId, expected.what)
            let creates = sent(RPCMethods.ProjectCreate.name, on: fake)
            XCTAssertEqual(creates.count, index + 1, "one project.create: \(expected.what)")
            let params = try XCTUnwrap(creates.last?.params)
            XCTAssertEqual(params["name"], .string("Web"))
            XCTAssertEqual(params["root_directory"], .string("/tmp/web"))
            XCTAssertEqual(params["color"], .string("teal"))
            XCTAssertEqual(params["icon"], .string("leaf.fill"))
            XCTAssertEqual(params["agent"], expected.agent.map(KoeValue.string), expected.what)
            XCTAssertEqual(params["model"], expected.model.map(KoeValue.string), expected.what)
            XCTAssertEqual(params["main_session"], KoeValue.map(["start": .bool(true)]), expected.what)
        }
        XCTAssertTrue(sent(RPCMethods.ProjectUpdate.name, on: fake).isEmpty)
        XCTAssertTrue(sent(RPCMethods.SessionCreate.name, on: fake).isEmpty)
        let shown = try XCTUnwrap(manager.sidebar.projects.first { $0.id == project.id })
        XCTAssertEqual([shown.color, shown.icon], ["teal", "leaf.fill"], "the colour and the icon the form showed")
    }

    /// «Project agent» sends `project.update` with the agent alone or the model alone, an empty
    /// one to go back to none, nothing for the one it has, and says why the engine refused.
    func testTheProjectsAgentIsChangedWithProjectUpdate() async throws {
        var listed = wireProject(rev: 1, name: project.name, color: project.color.rawValue, icon: project.icon.rawValue)
        listed.agent = "codex"
        listed.model = "gpt-mini"
        let (fake, client) = try await ownEngine(projects: [listed]) { rpc in
            guard rpc.method == RPCMethods.ProjectUpdate.name else { return nil }
            if rpc.params?["agent"] == .string("gone") {
                return RPCResult(id: rpc.id, error: RPCError(code: .invalidParams, message: "no such agent"))
            }
            return RPCResult(id: rpc.id, RPCMethods.ProjectUpdate.self, result: ProjectUpdateResult(project: listed))
        }
        let manager = MacOpenPanels()
        let host = EngineSessionHost { client }
        manager.engineHost = host
        try await waitUntil(3, "the engine's projects load") { host.hostProjects.loaded }
        let stored = try XCTUnwrap(manager.sidebar.projects.first { $0.id == project.id })
        XCTAssertEqual(stored.agent, "codex")
        XCTAssertEqual(stored.model, "gpt-mini")

        manager.actions.projectActions.changeProjectAgent(stored, to: "codex")
        manager.actions.projectActions.changeProjectModel(stored, to: "gpt-mini")
        let changes: [(agent: String?, model: String?, change: () -> Void)] = [
            ("claude_code", nil, { manager.actions.projectActions.changeProjectAgent(stored, to: "claude_code") }),
            ("", nil, { manager.actions.projectActions.changeProjectAgent(stored, to: nil) }),
            (nil, "gpt-codex", { manager.actions.projectActions.changeProjectModel(stored, to: "gpt-codex") }),
            (nil, "", { manager.actions.projectActions.changeProjectModel(stored, to: nil) }),
        ]
        for (index, expected) in changes.enumerated() {
            expected.change()
            try await waitUntil(3, "project.update") { sent(RPCMethods.ProjectUpdate.name, on: fake).count == index + 1 }
            let params = try XCTUnwrap(sent(RPCMethods.ProjectUpdate.name, on: fake).last?.params)
            XCTAssertEqual(params["agent"], expected.agent.map(KoeValue.string))
            XCTAssertEqual(params["model"], expected.model.map(KoeValue.string))
            XCTAssertNil(params["name"])
            XCTAssertNil(params["color"])
            XCTAssertNil(params["icon"])
        }
        XCTAssertNil(manager.actions.actionFailure)

        manager.actions.projectActions.changeProjectAgent(stored, to: "gone")
        try await waitUntil(3, "the refusal") { manager.actions.actionFailure != nil }
        XCTAssertEqual(manager.actions.actionFailure?.title, L10n.projectUpdateFailedTitle(name: project.name))
        XCTAssertEqual(manager.sidebar.projects.first { $0.id == project.id }?.agent, "codex", "it stays as it was")
    }

    /// The menu: «Default» names the agent of a project without one, and the models are those
    /// of the project's own agent, none without it.
    func testTheProjectsAgentMenuListsWhatTheEngineHas() async throws {
        func agent(_ id: String, installed: Bool = true, unavailable: TextType? = nil, models: [String] = []) -> CatalogAgent {
            CatalogAgent(id: id, name: id, provider: id == "claude_code" ? .claudeCode : .codex, origin: .included,
                         installed: installed, login: .ok, unavailable: unavailable,
                         models: models.map { PlanModelOption(value: $0, displayName: $0) }, defaultModel: models.first)
        }
        let agents = SessionAgents(catalog: EngineAgentCatalogList(agents: [
            agent("claude_code", models: ["opus"]), agent("codex", models: ["gpt-codex", "gpt-mini"]),
            agent("old", installed: false, models: ["x"]), agent("other", installed: false),
            agent("outdated", unavailable: TextType(code: "unknown_code", text: "outdated 0.1 is too old")),
        ]), starting: StartingAgentsList(AgentsStartingResult(agent: "claude_code", projects: [])))
        func options(_ own: String?) -> ProjectAgentOptions {
            ProjectAgentOptions(project: ProjectSummary(id: UUID(), name: "p", color: "blue", icon: "star.fill", agent: own),
                                agents: agents)
        }
        XCTAssertEqual(options(nil).defaultAgentName, L10n.modelDefaultNamed(model: "claude_code"))
        XCTAssertEqual(options(nil).agents.map(\.id), ["claude_code", "codex"])
        XCTAssertEqual(options(nil).models, [])
        XCTAssertEqual(options("codex").models.map(\.value), [nil, "gpt-codex", "gpt-mini"])
        XCTAssertEqual(options("old").agents.map(\.id), ["claude_code", "codex", "old"], "its own, though it is gone")
        XCTAssertEqual(options("old").models, [])
    }

    func testRestoreSelectsTheLastActiveSessionWhenTheFirstListArrives() async throws {
        let other = UUID()
        UserDefaults.standard.set([other.uuidString, engineSessionId.uuidString], forKey: MacSessionLaunch.lastRunningSessionIdsKey)
        UserDefaults.standard.set(engineSessionId.uuidString, forKey: "lastActiveSessionId")
        let (_, client) = try await ownEngine(sessions: [
            wireSession(other, name: "A", status: .running),
            wireSession(engineSessionId, name: "B", status: .running)
        ])
        let manager = MacOpenPanels()
        let state = AppState()
        manager.appState = state
        manager.restoreLastSessions()
        XCTAssertTrue(manager.mounted.isEmpty)
        manager.engineHost = EngineSessionHost { client }
        try await waitUntil(3, "both sessions attached") { manager.mounted.count == 2 }
        XCTAssertEqual(state.activeSessionId, engineSessionId)
    }

    /// The engine reopens its sessions, so the app does not start the ones open when it quit: it
    /// opens each one the engine reports running, and leaves one it
    /// keeps stopped (the user quit with «Salir y detener las sesiones») as it is.
    func testRestoreFollowsTheEngineThatReopensItsSessions() async throws {
        for expired in [false, true] {
            UserDefaults.standard.set([engineSessionId.uuidString], forKey: MacSessionLaunch.lastRunningSessionIdsKey)
            let stopped = wireSession(engineSessionId, name: "En el motor", status: .stopped)
            let (fake, client) = try await ownEngine(sessions: [stopped])
            let manager = MacOpenPanels()
            let host = EngineSessionHost { client }
            manager.engineHost = host
            manager.restoreLastSessions()
            try await waitUntil(3, "the engine's sessions load") { host.isLoaded }
            try await Task.sleep(for: .milliseconds(150))
            XCTAssertTrue(sent(RPCMethods.SessionStart.name, on: fake).isEmpty, "the app starts no session")
            XCTAssertFalse(manager.mounted.contains { $0.id == engineSessionId }, "stopped: not opened")

            if expired { manager.sessionLaunch.deadline = .distantPast }
            fake.current?.deliver(Frame(SessionPatch(sessionID: engineSessionId.uuidString.lowercased(), rev: 2,
                                                     changes: SessionChanges(status: .running)), seq: 1))
            try await waitUntil(3, "the reopened session opens in the app") {
                manager.mounted.contains { $0.id == engineSessionId }
            }
            try await Task.sleep(for: .milliseconds(150))
            XCTAssertTrue(sent(RPCMethods.SessionStart.name, on: fake).isEmpty, "attached, not started")
        }
    }

    /// The launch that ran the cut-over: the engine imported the sessions
    /// open in the app stopped, so it reopens none of them. The app starts them; the engine keeps them open from then on.
    func testRestoreAfterTheCutOverStartsTheSessionsTheEngineImportedStopped() async throws {
        UserDefaults.standard.set([engineSessionId.uuidString], forKey: MacSessionLaunch.lastRunningSessionIdsKey)
        let stopped = wireSession(engineSessionId, name: "En el motor", status: .stopped)
        let (fake, client) = try await ownEngine(sessions: [stopped])
        let manager = MacOpenPanels()
        manager.engineHost = EngineSessionHost { client }
        manager.restoreLastSessions(afterCutOver: true)
        try await waitUntil(3, "session.start") { !sent(RPCMethods.SessionStart.name, on: fake).isEmpty }
        XCTAssertTrue(manager.mounted.contains { $0.id == engineSessionId })
    }

    // MARK: Saved panels

    /// The session list can load before the project list: a project's session keeps its saved
    /// panels meanwhile, and once both are in, a session the engine removes loses them.
    func testASessionsPanelsOutliveTheProjectsLoadingAfterTheSessions() async throws {
        let kept = UUID()
        let removed = UUID()
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        let saved = PanelLayoutStore()
        saved.set(layout, for: kept)
        saved.set(layout, for: removed)
        // A session without a project lists before the projects load, as Koe's does.
        var withoutProject = wireSession(UUID(), name: "Sin proyecto", status: .stopped)
        withoutProject.projectID = nil
        let sessions = [wireSession(kept, name: "Se queda", status: .stopped),
                        wireSession(removed, name: "Se va", status: .stopped), withoutProject]
        let (fake, client) = try await ownEngine(sessions: sessions, answersProjects: false)
        let manager = MacOpenPanels()
        let host = EngineSessionHost { client }
        manager.engineHost = host
        try await waitUntil(3, "the engine's sessions load") { host.isLoaded }
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertFalse(host.hostProjects.loaded, "the projects are still on their way")
        XCTAssertTrue(manager.sidebar.sessions.contains { $0.name == "Sin proyecto" }, "the sessions were applied")
        XCTAssertEqual(manager.actions.panelLayouts.savedLayout(of: kept), layout)
        XCTAssertEqual(manager.actions.panelLayouts.savedLayout(of: removed), layout)

        let projectList = try XCTUnwrap(sent(RPCMethods.ProjectList.name, on: fake).first)
        let listed = wireProject(rev: 1, name: project.name, color: project.color.rawValue, icon: project.icon.rawValue)
        fake.current?.deliver(Frame(RPCResult(id: projectList.id, RPCMethods.ProjectList.self,
                                              result: ProjectListResult(projects: [listed]))))
        try await waitUntil(3, "the engine's projects load") { host.hostProjects.loaded }
        try await waitUntil(3, "the project's sessions show") { manager.sidebar.sessions.contains { $0.id == kept } }
        XCTAssertEqual(manager.actions.panelLayouts.savedLayout(of: kept), layout)
        XCTAssertEqual(manager.actions.panelLayouts.savedLayout(of: removed), layout)

        fake.current?.deliver(Frame(SessionRemoved(sessionID: removed.uuidString.lowercased()), seq: 1))
        try await waitUntil(3, "the removed session's panels go") {
            manager.actions.panelLayouts.savedLayout(of: removed) == .agentAlone
        }
        XCTAssertEqual(manager.actions.panelLayouts.savedLayout(of: kept), layout)
        XCTAssertEqual(PanelLayoutStore().savedLayout(of: removed), .agentAlone, "forgotten on disk too")
    }
}
