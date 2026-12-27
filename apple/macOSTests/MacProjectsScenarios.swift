// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac's projects are the engine's: against a child engine of the
/// harness, the app's real `MacOpenPanels` creates, orders and deletes projects with the
/// engine's rpcs, sees those another client makes, and moves the projects it kept in its
/// defaults to the engine once, without duplicating them.
///
/// Run only with the oracle's harness (`KOE_ORACLE=1`); outside it the whole class is skipped.
@MainActor
final class MacProjectsScenarios: XCTestCase {
    static let skipReason = "only with KOE_ORACLE=1"

    /// The app's keys in the test host's own defaults domain (never the app's), put back by
    /// the teardown.
    private static let storeKeys = ["savedSessions", "savedProjects", MacSessionLaunch.lastRunningSessionIdsKey,
                                    "lastActiveSessionId", CutOverLegacyProjects.legacyProjectsMovedKey]

    override func setUpWithError() throws {
        try super.setUpWithError()
        guard EngineHarness.Configuration.current.isOracle else { throw XCTSkip(Self.skipReason) }
        try TestHostIsolation.require()
    }

    // MARK: The rig

    /// A child engine, the app's `MacOpenPanels` on a client of its own that announces what
    /// the app announces (every rpc it sends is in `rpcs`), and another client, «another
    /// device» of the user.
    struct Rig {
        let harness: EngineHarness
        let client: EngineClient
        let other: EngineClient
        let rpcs: SessionRPCLog
        @MainActor
        func moveLegacyProjects(_ defaults: UserDefaults) async -> LegacyProjectsMove? {
            await CutOverLegacyProjects.moveIfNeeded(host: manager.engineHost, gate: manager.actions.cutOverGate, defaults: defaults)
        }

        let manager: MacOpenPanels
        let state: AppState
        let dispatcher: ActionDispatcher

        /// A new folder of the engine's temporary tree, as a project's root.
        func folder(_ name: String) throws -> URL {
            let url = harness.root.appendingPathComponent("projects/\(name)", isDirectory: true)
            try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
            return url.standardizedFileURL
        }

        /// The engine's projects, as a fresh `project.list` of the other client gives them.
        func engineProjects() async throws -> [KoeWire.Project] {
            try await other.call(RPCMethods.ProjectList.self, .init(), timeout: .seconds(5)).projects
        }

        func engineProject(_ id: UUID) async throws -> KoeWire.Project? {
            try await engineProjects().first { $0.id.lowercased() == EngineID.wire(id) }
        }

        /// A project made by the other client.
        func createOnOther(_ name: String) async throws -> UUID {
            let project = try await other.call(RPCMethods.ProjectCreate.self,
                                               .init(name: name, rootDirectory: try folder(name).path),
                                               timeout: .seconds(10)).project
            return try XCTUnwrap(EngineID.app(project.id), "engine project id \(project.id)")
        }
    }

    /// `attach: false` leaves the manager without the engine, for a test that watches it
    /// arrive.
    private func makeRig(attach: Bool = true) async throws -> Rig {
        let scratch = try scratchFolder()
        let script = scratch.appendingPathComponent("script.json")
        try SessionAgentScript().write(to: script)
        var options = EngineHarness.Options()
        options.fakeClaudeScript = script
        options.requiresFakeClaude = true
        let harness = try EngineHarness.start(options, for: self)

        let rpcs = SessionRPCLog()
        let client = engineClient(on: harness, name: "Projects app")
        await client.setRPCObserver(rpcs.observer)
        let other = engineClient(on: harness, name: "Projects other")
        for c in [client, other] {
            let connected = await c.connect()
            guard connected.isConnected else {
                throw TimedOut(what: "connecting to the engine: \(connected)\n\(harness.logSinceStart())")
            }
        }

        let defaults = UserDefaults.standard
        let saved = Self.storeKeys.map { defaults.object(forKey: $0) }
        Self.storeKeys.forEach { defaults.removeObject(forKey: $0) }
        addTeardownBlock {
            for (key, value) in zip(Self.storeKeys, saved) {
                if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
            }
        }

        let state = AppState()
        let dispatcher = ActionDispatcher(state: state)
        let manager = MacOpenPanels()
        manager.appState = state
        manager.actionDispatcher = dispatcher
        if attach {
            manager.engineHost = EngineSessionHost { client }
            try await waitUntil(10, "the app's mirror of the projects") { manager.engineHost?.hostProjects.loaded == true }
        }
        return Rig(harness: harness, client: client, other: other, rpcs: rpcs, manager: manager,
                   state: state, dispatcher: dispatcher)
    }

    private func engineClient(on harness: EngineHarness, name: String) -> EngineClient {
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(100)
        timing.reconnectMaxDelay = .seconds(1)
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: harness.socketPath),
            client: ClientInfo(kind: .macApp, deviceName: name, appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing))
        addTeardownBlock { await client.disconnect() }
        return client
    }

    /// Short, so that the engine's socket paths below it fit.
    private func scratchFolder() throws -> URL {
        var template = Array("/tmp/koep-XXXXXX".utf8CString)
        guard let made = mkdtemp(&template) else { throw TimedOut(what: "mkdtemp") }
        let url = URL(fileURLWithPath: String(cString: made), isDirectory: true).resolvingSymlinksInPath()
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url
    }

    private static func standardPath(_ path: String?) -> String? {
        path.map { URL(fileURLWithPath: $0).resolvingSymlinksInPath().standardizedFileURL.path }
    }

    // MARK: Creating

    /// «Nuevo proyecto» with an agent chosen: the project keeps it, and its main session, the
    /// engine's own at the root, started, takes the project's.
    func test_aProjectCreatedOnTheMacStartsOnTheChosenAgent() async throws {
        let rig = try await makeRig()
        let root = try rig.folder("con-agente")
        let created = await rig.manager.actions.projectActions.createProject(
            ProjectDraft(name: "Con agente", rootDirectory: root.path, agent: "claude_code"))
        XCTAssertNil(rig.manager.actions.actionFailure, "\(String(describing: rig.manager.actions.actionFailure))")
        XCTAssertNotNil(created, "the engine did not create the project")
        let params = rig.rpcs.calls(RPCMethods.ProjectCreate.name).first?.params
        XCTAssertEqual(params?["agent"], .string("claude_code"))
        XCTAssertEqual(params?["main_session"], KoeValue.map(["start": .bool(true)]))
    }

    /// «Nuevo proyecto» on the Mac is `project.create` alone, with the main session the desktop
    /// asks for (`start` alone): the engine makes it at its root and starts it, the Mac has it
    /// at once and opens it without another `session.start`, and another client of the engine
    /// sees both.
    func test_aProjectCreatedOnTheMacReachesAnotherClient() async throws {
        let rig = try await makeRig()
        let root = try rig.folder("mac")

        let created = await rig.manager.actions.projectActions.createProject(ProjectDraft(name: "Del Mac", rootDirectory: root.path))
        XCTAssertNil(rig.manager.actions.actionFailure, "\(String(describing: rig.manager.actions.actionFailure))")
        let id = try XCTUnwrap(created, "the engine did not create the project")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectCreate.name), 1, "one project.create")
        XCTAssertEqual(rig.rpcs.calls(RPCMethods.ProjectCreate.name).first?.params["main_session"],
                       KoeValue.map(["start": .bool(true)]), "the engine makes the main session and starts it")
        XCTAssertTrue(rig.manager.sidebar.projects.contains { $0.id == id }, "the Mac shows it at once")

        var seen: KoeWire.Project?
        try await waitUntil(10, "the other client sees the project with its main session") {
            seen = try await rig.engineProject(id)
            return seen?.mainSessionID != nil
        }
        let project = try XCTUnwrap(seen)
        XCTAssertEqual(project.name, "Del Mac")
        XCTAssertEqual(Self.standardPath(project.rootDirectory), Self.standardPath(root.path))
        let mainId = try XCTUnwrap(project.mainSessionID)
        let main = try await rig.other.engineSession(mainId)
        XCTAssertEqual(main?.projectID?.lowercased(), EngineID.wire(id), "the main session is the project's")
        XCTAssertEqual(rig.manager.sidebar.projects.first { $0.id == id }?.mainSessionId, EngineID.app(mainId))
        XCTAssertTrue(rig.manager.sidebar.sessions.contains { $0.id == EngineID.app(mainId) }, "the Mac has the main session to open it")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionCreate.name), 0, "the Mac makes no main session of its own")
        XCTAssertEqual(rig.manager.selection.activeSessionId, EngineID.app(mainId), "the main session opens on the Mac")
        try await waitUntil(20, "the engine starts the main session") {
            try await rig.other.engineSession(mainId)?.status == .running
        }
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionStart.name), 0, "the engine started it: no session.start")
        XCTAssertNil(UserDefaults.standard.data(forKey: SessionStore.projectsDefaultsKey),
                     "nothing of the project is kept in the app's defaults")
    }

    /// «New project», from the sidebar and from «New session» with a project filled in alike,
    /// asks whether the user trusts the folder right before its one `project.create`, and only
    /// while the engine has no answer for it: the answer is the engine's, kept before the project
    /// and its main session are made, which another client reads; it covers the folders inside
    /// it, a «no» is kept as well, and nothing is asked again.
    func test_theFolderTrustAnswerIsKeptByTheEngine() async throws {
        let rig = try await makeRig()
        let claude = AgentChoice(id: "claude_code", provider: .claudeCode, name: "Claude Code")
        let trustMethods = [RPCMethods.FolderTrustStatus.name, RPCMethods.FolderTrustSet.name,
                            RPCMethods.ProjectCreate.name]
        for (name, trusted, fromNewSession) in [("confiada", true, false), ("ajena", false, true)] {
            let root = try rig.folder(name)
            var asked: [String] = []
            let ask: MacProjectActions.FolderTrustAsk = { folder in
                asked.append(folder.path)
                return trusted
            }
            rig.rpcs.reset()
            if fromNewSession {
                _ = try await rig.manager.actions.projectActions.createProject(ProjectDraft(name: name, rootDirectory: root.path),
                                                        sessionName: nil, workingDirectory: root, agent: claude,
                                                        askTrust: ask)
            } else {
                let created = await rig.manager.actions.projectActions.createProject(ProjectDraft(name: name, rootDirectory: root.path), askTrust: ask)
                XCTAssertNotNil(created, "\(name): \(String(describing: rig.manager.actions.actionFailure))")
            }
            XCTAssertEqual(asked, [root.path], "\(name): asked once, about its root")
            XCTAssertEqual(rig.rpcs.all.map(\.method).filter(trustMethods.contains), trustMethods,
                           "\(name): the answer is kept before the one project.create")
            let seen = try await rig.other.call(RPCMethods.FolderTrustStatus.self, .init(path: root.path),
                                                timeout: .seconds(5))
            XCTAssertEqual(seen.decision, trusted ? .trusted : .declined, name)
            for folder in [root, root.appendingPathComponent("app", isDirectory: true)] {
                let again = await rig.manager.actions.projectActions.asksFolderTrust(folder)
                XCTAssertFalse(again, "\(folder.path) is asked again")
            }
        }

        // A folder the engine already has an answer for (from another client): nothing is asked.
        let decided = try rig.folder("decidida")
        _ = try await rig.other.call(RPCMethods.FolderTrustSet.self, .init(path: decided.path, trusted: true),
                                     timeout: .seconds(5))
        rig.rpcs.reset()
        let created = await rig.manager.actions.projectActions.createProject(ProjectDraft(name: "Decidida", rootDirectory: decided.path), askTrust: { folder in
            XCTFail("\(folder.path) asked again")
            return false
        })
        XCTAssertNotNil(created, "\(String(describing: rig.manager.actions.actionFailure))")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.FolderTrustSet.name), 0, "no folder_trust.set without a question")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectCreate.name), 1)
    }

    /// «New project…» from «New session»: nothing is made until «Create», which makes the project
    /// with the form's session as its main one in one `project.create` (`main_session` with the
    /// typed name, the chosen agent and `start`), then sends its picture; no `session.create`
    /// and no `project.update`. The project ends with that one session, its main one, open on
    /// the Mac and started by the engine. A picture the engine refuses says so and leaves both
    /// made; a project the engine refuses makes nothing.
    func test_aProjectFromNewSessionIsMadeWithItsSessionAsMain() async throws {
        let rig = try await makeRig()
        let root = try rig.folder("desde-sesion")
        let claude = AgentChoice(id: "claude_code", provider: .claudeCode, name: "Claude Code")
        let draft = ProjectDraft(name: "Desde sesión", rootDirectory: root.path, picture: Self.png)

        let opened = try await rig.manager.actions.projectActions.createProject(draft, sessionName: " primera ", workingDirectory: root,
                                                         agent: claude)
        XCTAssertNil(rig.manager.actions.actionFailure, "\(String(describing: rig.manager.actions.actionFailure))")
        let create = try await rig.rpcs.waitForRPCs(RPCMethods.ProjectCreate.name, count: 1)[0]
        XCTAssertEqual(create.params["name"], .string("Desde sesión"))
        guard case .map(let main)? = create.params["main_session"] else {
            return XCTFail("project.create without main_session: \(create.params)")
        }
        XCTAssertEqual(main["name"], .string("primera"))
        XCTAssertEqual(main["agent"], .string("claude_code"))
        XCTAssertEqual(main["provider"], .string("claude_code"))
        XCTAssertEqual(main["start"], .bool(true))
        XCTAssertNil(main["cwd"], "the root goes without a cwd")
        XCTAssertNil(main["permission_mode"])
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectSetImage.name), 1, "one project.set_image")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionCreate.name), 0, "no session.create")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectUpdate.name), 0, "no project.update")
        XCTAssertTrue(rig.manager.mounted.contains { $0.id == opened.id }, "the main session opens")
        XCTAssertEqual(rig.manager.selection.activeSessionId, opened.id)

        let listed = try await rig.engineProjects()
        let project = try XCTUnwrap(listed.first { $0.name == "Desde sesión" })
        let projectId = try XCTUnwrap(EngineID.app(project.id))
        XCTAssertEqual(project.mainSessionID.flatMap(EngineID.app), opened.id, "the form's session is the main one")
        XCTAssertNotNil(project.image, "the engine keeps its picture")
        XCTAssertEqual(rig.manager.sidebar.projects.first { $0.id == projectId }?.mainSessionId, opened.id)
        let sessions = try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            .filter { $0.projectID.flatMap(EngineID.app) == projectId }
        XCTAssertEqual(sessions.map { EngineID.app($0.id) }, [opened.id], "one session, the main one")
        XCTAssertEqual(sessions.first?.name, "primera")
        try await waitUntil(20, "the engine starts the main session") {
            try await rig.other.engineSession(EngineID.wire(opened.id))?.status == .running
        }

        let unnamed = try await rig.manager.actions.projectActions.createProject(
            ProjectDraft(name: "Sin imagen", rootDirectory: try rig.folder("sin-imagen").path,
                         picture: Data("no es una imagen".utf8)),
            sessionName: "", workingDirectory: nil, agent: nil)
        XCTAssertEqual(rig.manager.actions.actionFailure?.message, L10n.projectImageRejected)
        XCTAssertEqual(unnamed.name, "Sin imagen", "without a typed name the main session carries the project's")
        XCTAssertTrue(rig.manager.mounted.contains { $0.id == unnamed.id }, "a refused picture still opens it")
        rig.manager.actions.actionFailure = nil

        let file = rig.harness.root.appendingPathComponent("projects/un-fichero")
        try Data("no es una carpeta".utf8).write(to: file)
        let projectsBefore = try await rig.engineProjects().count
        let openBefore = rig.manager.mounted.count
        do {
            _ = try await rig.manager.actions.projectActions.createProject(ProjectDraft(name: "Rechazado", rootDirectory: file.path),
                                                    sessionName: "primera", workingDirectory: nil, agent: claude)
            XCTFail("the engine took a file as a project's folder")
        } catch {
            XCTAssertFalse(SessionActionFailure.reason(for: error).isEmpty, "the engine's reason")
        }
        let projectsAfter = try await rig.engineProjects().count
        XCTAssertEqual(projectsAfter, projectsBefore, "a refused project makes nothing")
        XCTAssertEqual(rig.manager.mounted.count, openBefore)
    }

    /// At launch the window showed the home while the app connected to the engine. Every
    /// state the window can draw is recorded, from before the engine is asked for: with a
    /// project on the engine the home never shows, and on an empty engine it shows only
    /// after both of its first lists arrived.
    func test_theHomeWaitsUntilTheEngineSaysItHoldsNothing() async throws {
        let rig = try await makeRig(attach: false)
        _ = try await rig.createOnOther("al-arrancar")
        let seen = PlaceholderRecorder(rig.manager)
        rig.manager.engineHost = EngineSessionHost { rig.client }
        try await waitUntil(10, "the engine's project in the window") {
            rig.manager.sidebar.engineListsLoaded && !rig.manager.sidebar.projects.isEmpty
        }
        XCTAssertEqual(seen.states.first?.shown, .loading, "\(seen.states)")
        XCTAssertFalse(seen.states.contains { $0.shown == .home }, "\(seen.states)")
        XCTAssertEqual(seen.current, .pickSession)

        let empty = try await makeRig(attach: false)
        let seenEmpty = PlaceholderRecorder(empty.manager)
        empty.manager.engineHost = EngineSessionHost { empty.client }
        try await waitUntil(10, "the empty engine's lists") { empty.manager.sidebar.engineListsLoaded }
        XCTAssertEqual(seenEmpty.states.first?.shown, .loading, "\(seenEmpty.states)")
        XCTAssertEqual(seenEmpty.current, .home)
        XCTAssertFalse(seenEmpty.states.contains { $0.shown == .home && !$0.listsLoaded },
                       "the home before the engine's lists: \(seenEmpty.states)")
    }

    /// A 4 × 4 PNG.
    static var png: Data {
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 4, pixelsHigh: 4, bitsPerSample: 8,
                                   samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                   colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        return rep.representation(using: .png, properties: [:])!
    }

    /// A project another client creates, renames and deletes shows, changes and goes on the
    /// Mac, which sends nothing for it.
    func test_aProjectCreatedByAnotherClientReachesTheMac() async throws {
        let rig = try await makeRig()

        let id = try await rig.createOnOther("Ajeno")
        try await waitUntil(10, "the Mac shows the other client's project") {
            rig.manager.sidebar.projects.contains { $0.id == id && $0.name == "Ajeno" }
        }
        let shown = try XCTUnwrap(rig.manager.sidebar.projects.first { $0.id == id })
        XCTAssertEqual(Self.standardPath(shown.rootDirectory), Self.standardPath(try rig.folder("Ajeno").path))

        _ = try await rig.other.call(RPCMethods.ProjectUpdate.self,
                                     .init(projectID: EngineID.wire(id), name: "Ajeno renombrado"),
                                     timeout: .seconds(10))
        try await waitUntil(10, "the Mac shows the new name") {
            rig.manager.sidebar.projects.first { $0.id == id }?.name == "Ajeno renombrado"
        }

        _ = try await rig.other.call(RPCMethods.ProjectDelete.self, .init(projectID: EngineID.wire(id)),
                                     timeout: .seconds(10))
        try await waitUntil(10, "the Mac drops the deleted project") {
            !rig.manager.sidebar.projects.contains { $0.id == id }
        }
        let appMethods = Set(rig.rpcs.all.map(\.method))
        XCTAssertTrue(appMethods.isDisjoint(with: [RPCMethods.ProjectCreate.name, RPCMethods.ProjectUpdate.name,
                                                   RPCMethods.ProjectDelete.name]),
                      "the Mac changed nothing itself: \(appMethods)")
    }

    // MARK: Ordering and deleting

    /// The sidebar's drag and drop is one `project.reorder` with the whole list, and deleting
    /// a project is `project.delete` and the `session.delete` of its main session: the engine and
    /// another client have both, and any other session of the deleted project stays in the engine
    /// without a project.
    func test_orderingAndDeletingReachTheEngine() async throws {
        let rig = try await makeRig()
        let a = try await rig.createOnOther("A")
        let b = try await rig.createOnOther("B")
        let c = try await rig.createOnOther("C")
        try await waitUntil(10, "the Mac shows the three projects in the engine's order") {
            rig.manager.sidebar.projects.map(\.id) == [a, b, c]
        }

        // C to the top.
        rig.manager.actions.projectActions.moveProjects(from: IndexSet(integer: 2), to: 0)
        XCTAssertEqual(rig.manager.sidebar.projects.map(\.id), [c, a, b], "the new order shows at once")
        let reorder = try await rig.rpcs.waitForRPCs(RPCMethods.ProjectReorder.name, count: 1)[0]
        XCTAssertEqual(reorder.params["project_ids"], .array([c, a, b].map { .string(EngineID.wire($0)) }))
        try await waitUntil(10, "the engine keeps the new order") {
            try await rig.engineProjects().compactMap { EngineID.app($0.id) } == [c, a, b]
        }
        try await waitUntil(10, "the Mac keeps it once the engine confirmed it") {
            rig.manager.actions.projectActions.pendingProjectOrder == nil && rig.manager.sidebar.projects.map(\.id) == [c, a, b]
        }
        XCTAssertNil(rig.manager.actions.actionFailure, "\(String(describing: rig.manager.actions.actionFailure))")

        // A session of B, made by the other client, idle.
        let session = try await rig.other.call(RPCMethods.SessionCreate.self,
                                               .init(projectID: EngineID.wire(b), name: "de B"),
                                               timeout: .seconds(10)).session
        try await waitUntil(20, "B's session ready") {
            guard let found = try await rig.other.engineSession(session.id) else { return false }
            return found.status == .running && found.activity == .idle
        }
        let project = try XCTUnwrap(rig.manager.sidebar.projects.first { $0.id == b })
        let main = try XCTUnwrap(project.mainSessionId, "the engine made B with its main session")
        try await waitUntil(10, "the Mac has B's two sessions") {
            rig.manager.sidebar.sessions.filter { $0.projectId == b }.count == 2
        }
        rig.manager.actions.projectActions.deleteProject(project)
        let delete = try await rig.rpcs.waitForRPCs(RPCMethods.ProjectDelete.name, count: 1)[0]
        XCTAssertEqual(delete.params["project_id"], .string(EngineID.wire(b)))
        try await waitUntil(10, "the engine no longer has B") {
            try await rig.engineProject(b) == nil
        }
        try await waitUntil(10, "the Mac no longer shows B") {
            rig.manager.sidebar.projects.map(\.id) == [c, a]
        }
        let mainDelete = try await rig.rpcs.waitForRPCs(RPCMethods.SessionDelete.name, count: 1)[0]
        XCTAssertEqual(mainDelete.params["session_id"], .string(EngineID.wire(main)), "B's main session and no other")
        try await waitUntil(10, "the engine no longer has B's main session") {
            try await rig.other.engineSession(EngineID.wire(main)) == nil
        }
        XCTAssertNil(rig.manager.actions.actionFailure, "\(String(describing: rig.manager.actions.actionFailure))")
        let kept = try await rig.other.engineSession(session.id)
        XCTAssertNotNil(kept, "the session of the deleted project stays in the engine")
        XCTAssertNil(kept?.projectID, "without a project")
    }

    // MARK: Moving the app's old list

    /// The projects the app kept in its defaults go to the engine once, with their picture
    /// and context; one the engine has (same root and name) is not created again, and a
    /// second move, cut short or not, creates nothing.
    func test_theAppsStoredProjectsMoveToTheEngineWithoutDuplicates() async throws {
        let rig = try await makeRig()
        let existing = try await rig.createOnOther("Existente")
        let existingRoot = try rig.folder("Existente")

        // The app's old list, in a defaults suite of the test after a finished cut-over.
        let suiteName = "MacProjectsScenarios.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock { UserDefaults().removePersistentDomain(forName: suiteName) }
        defaults.set(true, forKey: EngineLaunch.markerKey)

        var same = KoeCode.LegacyProject(name: "Existente")
        same.rootDirectory = existingRoot.path
        var withPicture = KoeCode.LegacyProject(name: "Nuevo", color: .green, icon: .default)
        withPicture.rootDirectory = try rig.folder("nuevo").path
        withPicture.context = "Contexto del Mac"
        let png = try Self.picturePNG()
        let picture = rig.harness.root.appendingPathComponent("nuevo.png")
        try png.write(to: picture)
        withPicture.customIconPath = picture.path
        // No root: the folder of its session, which was its main one.
        let sessionFolder = try rig.folder("de-sesion")
        var fromSession = KoeCode.LegacyProject(name: "Sin raíz")
        var stored = LegacySessionConfig(name: "sesión", workingDirectory: sessionFolder, type: .agent,
                                         projectId: fromSession.id)
        stored.sortOrder = 0
        fromSession.mainSessionId = stored.id
        let withoutFolder = KoeCode.LegacyProject(name: "Sin carpeta")
        defaults.set(try JSONEncoder().encode([same, withPicture, fromSession, withoutFolder]),
                     forKey: SessionStore.projectsDefaultsKey)
        defaults.set(try JSONEncoder().encode([stored]), forKey: SessionStore.sessionsDefaultsKey)

        let move = try await XCTUnwrapAsync(await rig.moveLegacyProjects(defaults))
        XCTAssertEqual(move.alreadyInEngine, [same.id])
        XCTAssertEqual(Set(move.created.keys), [withPicture.id, fromSession.id])
        XCTAssertEqual(move.withoutFolder, [withoutFolder.id])
        XCTAssertEqual(move.refused, [])
        XCTAssertEqual(move.failed, [])
        XCTAssertTrue(defaults.bool(forKey: CutOverLegacyProjects.legacyProjectsMovedKey), "the marker")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectCreate.name), 2)

        let engine = try await rig.engineProjects()
        XCTAssertEqual(engine.count, 3, "\(engine.map(\.name))")
        XCTAssertEqual(engine.filter { $0.name == "Existente" }.map { EngineID.app($0.id) }, [existing],
                       "the project the engine had is not duplicated")
        let moved = try XCTUnwrap(engine.first { EngineID.app($0.id) == move.created[withPicture.id] })
        XCTAssertEqual(moved.name, "Nuevo")
        XCTAssertEqual(Self.standardPath(moved.rootDirectory), Self.standardPath(withPicture.rootDirectory))
        XCTAssertEqual(moved.color, ProjectColor.green.rawValue)
        XCTAssertEqual(moved.context, "Contexto del Mac")
        let hash = SHA256.hash(data: png).map { String(format: "%02x", $0) }.joined()
        XCTAssertEqual(moved.image?.hash, hash, "the picture went with it")
        let rootless = try XCTUnwrap(engine.first { EngineID.app($0.id) == move.created[fromSession.id] })
        XCTAssertEqual(Self.standardPath(rootless.rootDirectory), Self.standardPath(sessionFolder.path))
        // One main session, the engine's, at its root: the app's old main one does not move.
        let rootlessMain = try XCTUnwrap(rootless.mainSessionID)
        let rootlessSessions = try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            .sessions.filter { $0.projectID?.lowercased() == rootless.id.lowercased() }
        XCTAssertEqual(rootlessSessions.map(\.id), [rootlessMain], "one session, its main one")
        XCTAssertNotEqual(EngineID.app(rootlessMain), stored.id)
        XCTAssertEqual(Self.standardPath(rootlessSessions.first?.fullPath), Self.standardPath(sessionFolder.path))
        XCTAssertNotEqual(rootlessSessions.first?.status, .running, "a moved project starts nothing")
        try await waitUntil(10, "the Mac shows the three") { rig.manager.sidebar.projects.count == 3 }

        // Once moved, the app's copy is not read again.
        let again = await rig.moveLegacyProjects(defaults)
        XCTAssertNil(again, "nothing runs after the marker")

        // A move cut short before its marker runs again and creates nothing.
        defaults.removeObject(forKey: CutOverLegacyProjects.legacyProjectsMovedKey)
        let retried = try await XCTUnwrapAsync(await rig.moveLegacyProjects(defaults))
        XCTAssertEqual(retried.created, [:])
        XCTAssertEqual(Set(retried.alreadyInEngine), [same.id, withPicture.id, fromSession.id])
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectCreate.name), 2, "no project.create again")
        let after = try await rig.engineProjects()
        XCTAssertEqual(after.count, 3, "\(after.map(\.name))")
    }

    /// A stored project the engine refuses (a name no project may take) is not moved and not
    /// tried again: the marker is written, so it does not come back at every launch, and the
    /// others still move.
    func test_aStoredProjectTheEngineRefusesIsNotTriedAgain() async throws {
        let rig = try await makeRig()
        let suiteName = "MacProjectsScenarios.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock { UserDefaults().removePersistentDomain(forName: suiteName) }
        defaults.set(true, forKey: EngineLaunch.markerKey)
        var koe = KoeCode.LegacyProject(name: "Koe")
        koe.rootDirectory = try rig.folder("koe").path
        var long = KoeCode.LegacyProject(name: String(repeating: "x", count: 81))
        long.rootDirectory = try rig.folder("largo").path
        var fine = KoeCode.LegacyProject(name: "Bien")
        fine.rootDirectory = try rig.folder("bien").path
        defaults.set(try JSONEncoder().encode([koe, long, fine]), forKey: SessionStore.projectsDefaultsKey)

        let move = try await XCTUnwrapAsync(await rig.moveLegacyProjects(defaults))
        XCTAssertEqual(Set(move.refused), [koe.id, long.id])
        XCTAssertEqual(move.failed, [])
        XCTAssertEqual(Set(move.created.keys), [fine.id])
        XCTAssertTrue(defaults.bool(forKey: CutOverLegacyProjects.legacyProjectsMovedKey), "the marker")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectCreate.name), 3)
        let again = await rig.moveLegacyProjects(defaults)
        XCTAssertNil(again, "not tried again")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectCreate.name), 3)
        let engine = try await rig.engineProjects()
        XCTAssertEqual(engine.map(\.name), ["Bien"])
    }

    /// Before the cut-over is done nothing moves: the cut-over takes every project itself.
    func test_nothingMovesBeforeTheCutOver() async throws {
        let rig = try await makeRig()
        let suiteName = "MacProjectsScenarios.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock { UserDefaults().removePersistentDomain(forName: suiteName) }
        var project = KoeCode.LegacyProject(name: "Antes")
        project.rootDirectory = try rig.folder("antes").path
        defaults.set(try JSONEncoder().encode([project]), forKey: SessionStore.projectsDefaultsKey)

        let move = await rig.moveLegacyProjects(defaults)
        XCTAssertNil(move)
        XCTAssertFalse(defaults.bool(forKey: CutOverLegacyProjects.legacyProjectsMovedKey))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.ProjectCreate.name), 0)
        let engine = try await rig.engineProjects()
        XCTAssertTrue(engine.isEmpty, "\(engine.map(\.name))")
    }

    /// An 8×8 PNG.
    private static func picturePNG() throws -> Data {
        let rep = try XCTUnwrap(NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: 8, pixelsHigh: 8, bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        for x in 0..<8 {
            for y in 0..<8 { rep.setColor(NSColor(red: 0.2, green: 0.3, blue: 0.8, alpha: 1), atX: x, y: y) }
        }
        return try XCTUnwrap(rep.representation(using: .png, properties: [:]))
    }
}

/// `XCTUnwrap` of an async expression's value.
private func XCTUnwrapAsync<T>(_ value: @autoclosure () async throws -> T?, file: StaticString = #filePath,
                               line: UInt = #line) async throws -> T {
    let result = try await value()
    return try XCTUnwrap(result, file: file, line: line)
}

/// What the Mac's window with no session open would draw after each change of the manager,
/// as SwiftUI sees it: re-read once the change is made, on the main actor.
@MainActor
private final class PlaceholderRecorder {
    struct Seen: Equatable, CustomStringConvertible {
        let shown: NoSessionPlaceholder
        let listsLoaded: Bool
        var description: String { "\(shown)\(listsLoaded ? "" : " (lists not in)")" }
    }

    private(set) var states: [Seen] = []
    private let manager: MacOpenPanels

    init(_ manager: MacOpenPanels) {
        self.manager = manager
        record()
    }

    var current: NoSessionPlaceholder { Self.placeholder(manager) }

    /// No `EngineService` here: the engine is asked for directly, so it counts as connecting
    /// until its lists say otherwise.
    private static func placeholder(_ manager: MacOpenPanels) -> NoSessionPlaceholder {
        .mac(engine: .unused, listsLoaded: manager.sidebar.engineListsLoaded, restoring: manager.sessionLaunch.isRestoring,
             hasSessions: NoSessionPlaceholder.hasSomethingToPick(manager.sidebar.sessions, projects: manager.sidebar.projects))
    }

    private func record() {
        let seen = withObservationTracking {
            Seen(shown: Self.placeholder(manager), listsLoaded: manager.sidebar.engineListsLoaded)
        } onChange: { [weak self] in
            Task { @MainActor in self?.record() }
        }
        if states.last != seen { states.append(seen) }
    }
}
