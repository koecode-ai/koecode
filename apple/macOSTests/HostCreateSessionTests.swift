// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The iPhone and iPad create sessions and act on them from the list: `session.create` in an
/// existing project of the engine, with the agent «New session» chose, one `project.create` with
/// the session as its main one when «New session» chose a project it filled in, and a delete
/// that waits for the engine's answer so its refusal can be shown. A `HostConnection` over the
/// in-memory engine.
@MainActor
final class HostCreateSessionTests: XCTestCase {
    private let projectId = UUID()
    private let createdId = UUID()
    private var engine: FakeEngine!
    private var script: Script!
    private var state: AppState!
    private var connection: HostConnection!
    private var identityRoot: URL?

    private final class Script: @unchecked Sendable {
        private let lock = NSLock()
        private var _failure: RPCError?
        private var _imageFailure: RPCError?
        private var _created = false
        let createdWireId: String

        init(createdWireId: String) { self.createdWireId = createdWireId }

        /// What `session.create` and `session.delete` answer instead of succeeding.
        var failure: RPCError? {
            get { lock.withLock { _failure } }
            set { lock.withLock { _failure = newValue } }
        }

        /// What `project.set_image` answers instead of succeeding.
        var imageFailure: RPCError? {
            get { lock.withLock { _imageFailure } }
            set { lock.withLock { _imageFailure = newValue } }
        }

        let projectWireId = UUID().uuidString.lowercased()

        private var project: KoeWire.Project {
            KoeWire.Project(id: projectWireId, rev: 1, name: "Nuevo", color: "blue", icon: "folder.fill",
                              rootDirectory: "/tmp/nuevo", mainSessionID: createdWireId)
        }

        private var session: KoeWire.Session {
            KoeWire.Session(id: createdWireId, rev: 1, name: "nueva", kind: .agent, path: "~/p", fullPath: "/tmp/p",
                              sortOrder: 0, isOrchestrator: false, agentSessionID: "agent-1",
                              status: .running, activity: .idle, turnOrigin: nil,
                              activeSubagentIDs: [], pendingPermission: nil, holdingPeerMessage: false)
        }

        func answer(_ rpc: RPC) -> RPCResult? {
            switch rpc.method {
            case RPCMethods.SessionList.name:
                let sessions = lock.withLock { _created } ? [session] : []
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: sessions))
            case RPCMethods.SessionCreate.name:
                if let failure { return RPCResult(id: rpc.id, error: failure) }
                lock.withLock { _created = true }
                return RPCResult(id: rpc.id, RPCMethods.SessionCreate.self, result: SessionCreateResult(session: session))
            case RPCMethods.ProjectCreate.name:
                if let failure { return RPCResult(id: rpc.id, error: failure) }
                lock.withLock { _created = true }
                return RPCResult(id: rpc.id, RPCMethods.ProjectCreate.self,
                                 result: ProjectCreateResult(project: project, session: session))
            case RPCMethods.ProjectSetImage.name:
                if let imageFailure { return RPCResult(id: rpc.id, error: imageFailure) }
                return RPCResult(id: rpc.id, RPCMethods.ProjectSetImage.self, result: ProjectSetImageResult(project: project))
            case RPCMethods.SessionDelete.name:
                if let failure { return RPCResult(id: rpc.id, error: failure) }
                return RPCResult(id: rpc.id, result: [:])
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
    }

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        let script = Script(createdWireId: EngineID.wire(createdId))
        self.script = script
        engine.rpcResponder = { script.answer($0) }
        state = AppState()
    }

    override func tearDown() async throws {
        await connection?.stop()
        connection = nil
        engine = nil
        if let identityRoot { try? FileManager.default.removeItem(at: identityRoot) }
        identityRoot = nil
        try await super.tearDown()
    }

    private func connect() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-create-session-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        identityRoot = root
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        var configuration = HostConnection.Configuration(
            primary: EngineTCPEndpoint(host: "mac.local", port: 1), fallback: nil, identity: identity.device,
            trust: .pinned(identity.certificateDER), client: IOSClientScenarios.phoneInfo())
        configuration.timing.handshakeTimeout = .seconds(2)
        let factory = engine.factory
        configuration.wrapTransport = { _ in factory() }
        connection = HostConnection(configuration: configuration, appState: state)
        let connected = await connection.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
    }

    private func sent(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func codex() -> AgentChoice {
        AgentChoice(catalog: EngineAgentCatalogTests.agent("codex", "Codex", provider: .codex))
    }

    // MARK: Creating

    /// The project, the trimmed name and the catalogue's agent go out in one `session.create`,
    /// with no permission mode (the engine applies the agent's), and the new session shows.
    func testCreateSendsTheProjectNameAndAgentAndShowsTheNewSession() async throws {
        try await connect()
        connection.userWantsSessionList = true

        let id = try await connection.createSession(projectId: projectId, name: "  nueva  ", agent: codex())

        XCTAssertEqual(id, createdId)
        let create = try XCTUnwrap(sent(RPCMethods.SessionCreate.name).first)
        XCTAssertEqual(create.params?["project_id"], .string(EngineID.wire(projectId)))
        XCTAssertEqual(create.params?["name"], .string("nueva"))
        XCTAssertEqual(create.params?["kind"], .string("agent"))
        XCTAssertEqual(create.params?["agent"], .string("codex"))
        XCTAssertEqual(create.params?["provider"], .string("codex"))
        XCTAssertNil(create.params?["permission_mode"])
        XCTAssertEqual(state.activeSessionId, createdId)
        XCTAssertFalse(connection.userWantsSessionList, "the new session did not open")
    }

    /// The model «New session» chose goes with its agent, also in the session of a project made
    /// with it; the project's own agent and model are the project's alone.
    func testTheModelGoesWithTheAgentAndTheProjectKeepsItsOwn() async throws {
        try await connect()
        try await connection.createSession(projectId: projectId, name: nil, agent: codex(), model: "gpt-5.5")
        let create = try XCTUnwrap(sent(RPCMethods.SessionCreate.name).first)
        XCTAssertEqual(create.params?["agent"], .string("codex"))
        XCTAssertEqual(create.params?["model"], .string("gpt-5.5"))

        let draft = ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/nuevo", color: "teal", icon: "leaf.fill",
                                 agent: "claude_code", model: "opus")
        _ = try await connection.createProject(draft, sessionName: nil, agent: codex(), model: "gpt-5.5")
        let project = try XCTUnwrap(sent(RPCMethods.ProjectCreate.name).first)
        XCTAssertEqual(project.params?["color"], .string("teal"))
        XCTAssertEqual(project.params?["icon"], .string("leaf.fill"))
        XCTAssertEqual(project.params?["agent"], .string("claude_code"))
        XCTAssertEqual(project.params?["model"], .string("opus"))
        XCTAssertEqual(project.params?["main_session"], KoeValue.map([
            "agent": .string("codex"), "provider": .string("codex"), "model": .string("gpt-5.5"), "start": .bool(true),
        ]))
    }

    /// An empty name and no agent chosen leave both to the engine.
    func testCreateWithoutNameOrAgentLeavesThemToTheEngine() async throws {
        try await connect()

        try await connection.createSession(projectId: projectId, name: "   ", agent: nil)

        let create = try XCTUnwrap(sent(RPCMethods.SessionCreate.name).first)
        XCTAssertNil(create.params?["name"])
        XCTAssertNil(create.params?["agent"])
        XCTAssertNil(create.params?["provider"])
        XCTAssertNil(create.params?["permission_mode"])
    }

    /// A form that asks again for the same goes with the same id; changed, with another.
    func testAFormGivesTheSameIdToTheSameCreation() {
        var creation = CreationID()
        let first = creation.id(for: ["p", "nueva", nil])
        XCTAssertEqual(creation.id(for: ["p", "nueva", nil]), first)
        XCTAssertNotEqual(creation.id(for: ["p", "otra", nil]), first)

        creation.done()
        XCTAssertNotEqual(creation.id(for: ["p", "nueva", nil]), first, "made: asked again, it is another one")

        let sent = ProjectDraft(name: "Nuevo", rootDirectory: "~/nuevo")
        XCTAssertEqual(ProjectDraft(name: "Nuevo", rootDirectory: "~/nuevo").resuming(sent).id, sent.id)
        XCTAssertNotEqual(ProjectDraft(name: "Otro", rootDirectory: "~/nuevo").resuming(sent).id, sent.id)
    }

    /// A project filled in «New session» goes with the id of all the form sends: the draft is the same
    /// with another agent, but the engine must not answer with what it made for the first one.
    func testADraftProjectGoesWithTheFormsId() async throws {
        try await connect()
        let draft = ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/nuevo")
        var creation = CreationID()
        let ids = ["claude_code", "codex", "codex"].map { creation.id(for: [draft.id.uuidString, $0]) }
        for id in ids {
            _ = try await connection.createProject(draft.made(as: id), sessionName: nil, agent: nil)
        }
        let sentIds = sent(RPCMethods.ProjectCreate.name).map { $0.params?["id"] }
        XCTAssertEqual(sentIds, ids.map { .string(EngineID.wire($0)) })
        XCTAssertNotEqual(ids[0], ids[1])
        XCTAssertEqual(ids[1], ids[2])
    }

    /// The engine's refusal reaches the caller with its text, and nothing opens.
    func testCreateRefusedThrowsTheEnginesReason() async throws {
        script.failure = RPCError(code: .notFound, message: "project not found")
        try await connect()

        do {
            try await connection.createSession(projectId: projectId, name: nil, agent: nil)
            XCTFail("the refusal was not thrown")
        } catch {
            XCTAssertEqual(SessionActionFailure(title: "t", error: error).message, "project not found")
        }
        XCTAssertNil(state.activeSessionId)
    }

    // MARK: Creating with a project filled in «New session»

    /// «New session» in a project «New project…» filled in: one `project.create` with the
    /// project's name, folder and colour and this session as `main_session` (the typed name
    /// trimmed, the catalogue's agent as `session.create` sends it, no folder of its own,
    /// started), then the picture; no `session.create` and no `project.update`. The main
    /// session the engine answers shows.
    func testANewProjectCarriesTheSessionAsItsMainOne() async throws {
        try await connect()
        connection.userWantsSessionList = true
        let draft = ProjectDraft(name: "Nuevo", rootDirectory: "~/nuevo", color: "green", picture: Data([1, 2, 3]))

        let created = try await connection.createProject(draft, sessionName: "  primera  ", agent: codex())

        XCTAssertEqual(created.session, createdId)
        XCTAssertFalse(created.pictureRefused)
        let creates = sent(RPCMethods.ProjectCreate.name)
        XCTAssertEqual(creates.count, 1, "one project.create")
        let create = try XCTUnwrap(creates.first)
        XCTAssertEqual(create.params?["id"], .string(EngineID.wire(draft.id)), "the draft's, so asking again is the same project")
        XCTAssertEqual(create.params?["name"], .string("Nuevo"))
        XCTAssertEqual(create.params?["root_directory"], .string("~/nuevo"))
        XCTAssertEqual(create.params?["color"], .string("green"))
        guard case .map(let main)? = create.params?["main_session"] else {
            return XCTFail("no main_session: \(String(describing: create.params))")
        }
        XCTAssertEqual(main["name"], .string("primera"))
        XCTAssertEqual(main["agent"], .string("codex"))
        XCTAssertEqual(main["provider"], .string("codex"))
        XCTAssertEqual(main["start"], .bool(true))
        XCTAssertNil(main["cwd"], "the project's root")
        XCTAssertNil(main["permission_mode"])
        let image = try XCTUnwrap(sent(RPCMethods.ProjectSetImage.name).first, "the picture goes after the project")
        XCTAssertEqual(image.params?["project_id"], .string(script.projectWireId))
        XCTAssertTrue(sent(RPCMethods.SessionCreate.name).isEmpty, "no session.create")
        XCTAssertTrue(sent(RPCMethods.ProjectUpdate.name).isEmpty, "no project.update")
        XCTAssertEqual(state.activeSessionId, createdId)
        XCTAssertFalse(connection.userWantsSessionList, "the main session did not open")
    }

    /// No name typed: the main session goes without one, so it carries the project's; the
    /// engine's default agent sends no agent either.
    func testANewProjectWithoutASessionNameLeavesItToTheProject() async throws {
        try await connect()

        _ = try await connection.createProject(ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/nuevo"),
                                               sessionName: "   ", agent: nil)

        let create = try XCTUnwrap(sent(RPCMethods.ProjectCreate.name).first)
        guard case .map(let main)? = create.params?["main_session"] else {
            return XCTFail("no main_session: \(String(describing: create.params))")
        }
        XCTAssertNil(main["name"])
        XCTAssertNil(main["agent"])
        XCTAssertNil(main["provider"])
        XCTAssertEqual(main["start"], .bool(true))
        XCTAssertNil(create.params?["color"], "the engine picks it")
        XCTAssertNil(create.params?["agent"], "the project has none of its own")
        XCTAssertNil(create.params?["model"])
        XCTAssertNil(main["model"])
        XCTAssertTrue(sent(RPCMethods.ProjectSetImage.name).isEmpty, "no picture, no project.set_image")
    }

    /// A picture the engine refuses leaves the project and its session made: the session still
    /// shows, and the caller is told so it can say why.
    func testANewProjectsRefusedPictureStillShowsTheSession() async throws {
        script.imageFailure = RPCError(code: .invalidParams, message: "not an image")
        try await connect()

        let created = try await connection.createProject(
            ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/nuevo", picture: Data("no".utf8)),
            sessionName: nil, agent: nil)

        XCTAssertTrue(created.pictureRefused)
        XCTAssertEqual(state.activeSessionId, createdId)
    }

    /// The engine's refusal of the project reaches the caller with its text; nothing else is
    /// sent and nothing opens.
    func testANewProjectRefusedThrowsTheEnginesReason() async throws {
        script.failure = RPCError(code: .invalidParams, message: "folder cannot be used")
        try await connect()

        do {
            _ = try await connection.createProject(
                ProjectDraft(name: "Nuevo", rootDirectory: "/etc/passwd", picture: Data([1])),
                sessionName: "primera", agent: nil)
            XCTFail("the refusal was not thrown")
        } catch {
            XCTAssertEqual(SessionActionFailure(title: "t", error: error).message, "folder cannot be used")
        }
        XCTAssertTrue(sent(RPCMethods.ProjectSetImage.name).isEmpty)
        XCTAssertTrue(sent(RPCMethods.SessionCreate.name).isEmpty)
        XCTAssertNil(state.activeSessionId)
    }

    /// «New project» from the Mac's sidebar on a remote engine asks for the main session the
    /// desktop asks for: the engine's own, at the root, started (`main_session` with `start`
    /// alone), so it opens running; no `session.create` and no `session.start` after it.
    func testTheSidebarsNewProjectStartsItsMainSession() async throws {
        try await connect()

        let created = try await connection.createProject(name: "Nuevo", folder: "~/nuevo")

        XCTAssertEqual(created.mainSession, createdId)
        let create = try XCTUnwrap(sent(RPCMethods.ProjectCreate.name).first)
        XCTAssertEqual(create.params?["main_session"], KoeValue.map(["start": .bool(true)]))
        XCTAssertEqual(ProjectMainSession.newProject, ProjectMainSession(start: true))
        XCTAssertTrue(sent(RPCMethods.SessionCreate.name).isEmpty, "no session.create")
        XCTAssertTrue(sent(RPCMethods.SessionStart.name).isEmpty, "no session.start")
    }

    /// «New project» on a remote engine with another agent chosen: the project keeps it, and its
    /// main session, still the engine's own at the root, started, takes the project's.
    func testTheSidebarsNewProjectGoesOnTheChosenAgent() async throws {
        try await connect()

        _ = try await connection.createProject(name: "Nuevo", folder: "~/nuevo", agent: "codex")

        let create = try XCTUnwrap(sent(RPCMethods.ProjectCreate.name).first)
        XCTAssertEqual(create.params?["agent"], .string("codex"))
        XCTAssertNil(create.params?["model"])
        XCTAssertEqual(create.params?["main_session"], KoeValue.map(["start": .bool(true)]))
        XCTAssertTrue(sent(RPCMethods.SessionCreate.name).isEmpty, "no session.create")
    }

    /// Until the engine's catalogue arrives, «New session» offers no agent and sends none.
    func testBeforeTheCatalogueNoAgentIsOfferedNorSent() async throws {
        try await connect()
        let form = SessionAgentForm(agents: connection.sessionAgents, selection: AgentSelection())
        XCTAssertTrue(form.offered.isEmpty)
        XCTAssertNil(form.sentAgent)
    }

    // MARK: The folders of «New project»

    /// A name alone does not complete «New project»; a folder of the engine's does.
    func testTheFormIsCompleteWithAFolderOfTheEngines() async throws {
        let script = script!
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.FoldersList.name else { return script.answer(rpc) }
            return RPCResult(id: rpc.id, RPCMethods.FoldersList.self,
                             result: FoldersListResult(path: "/home/ana", parent: "/home", folders: []))
        }
        try await connect()

        let browser = FolderBrowser(engine: connection.engineProvider) { _ in nil }
        await browser.open(nil)
        XCTAssertEqual(sent(RPCMethods.FoldersList.name).count, 1)
        let form = NewProjectForm()
        form.type(name: "Nuevo")
        XCTAssertFalse(form.isComplete(connected: connection.isConnected), "a name and no folder")
        XCTAssertNil(form.draft(agents: connection.sessionAgents))
        form.choose(folder: try XCTUnwrap(browser.listing?.path), shown: "~")
        XCTAssertTrue(form.isComplete(connected: connection.isConnected))
    }

    // MARK: Deleting

    /// A delete the engine refuses throws, so the list can say so as the Mac does.
    func testDeleteRefusedThrows() async throws {
        script.failure = RPCError(code: .conflict, message: "session is busy")
        try await connect()

        do {
            try await connection.deleteSessionConfirmed(createdId)
            XCTFail("the refusal was not thrown")
        } catch {
            XCTAssertEqual(SessionActionFailure(title: L10n.sessionDeleteFailedTitle(name: "nueva"), error: error).message,
                           "session is busy")
        }
        let delete = try XCTUnwrap(sent(RPCMethods.SessionDelete.name).first)
        XCTAssertEqual(delete.params?["session_id"], .string(EngineID.wire(createdId)))
    }

    /// Deleting the session on screen goes back to the list.
    func testDeletingTheShownSessionGoesBackToTheList() async throws {
        try await connect()
        try await connection.createSession(projectId: projectId, name: nil, agent: nil)

        try await connection.deleteSessionConfirmed(createdId)

        XCTAssertNil(state.activeSessionId)
        XCTAssertTrue(connection.userWantsSessionList)
    }
}
