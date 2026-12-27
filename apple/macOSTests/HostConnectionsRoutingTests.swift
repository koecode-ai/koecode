// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// An iPhone or iPad with two engines at once: whatever the user does on a session reaches that
/// session's engine, even through the other engine's connection (the focused one the views
/// hold), and opening a session or a project moves the focus to its engine. Two
/// `HostConnection`s over two in-memory engines.
@MainActor
final class HostConnectionsRoutingTests: XCTestCase {
    private let homeId = UUID()
    private let cloudId = UUID()
    private let homeSession = UUID()
    private let cloudSession = UUID()
    private var home: FakeEngine!
    private var cloud: FakeEngine!
    private var state: AppState!
    private var engines: HostConnections!
    private var identityRoot: URL?

    override func setUp() async throws {
        try await super.setUp()
        state = AppState()
        engines = HostConnections(appState: state)
        home = FakeEngine()
        cloud = FakeEngine()
        let homeWire = Self.session(homeSession, name: "casa")
        let cloudWire = Self.session(cloudSession, name: "nube")
        home.rpcResponder = { Self.answer($0, sessions: [homeWire]) }
        cloud.rpcResponder = { Self.answer($0, sessions: [cloudWire]) }
    }

    override func tearDown() async throws {
        if let engines {
            for id in Array(engines.connections.keys) { await engines.close(id) }
        }
        engines = nil
        home = nil
        cloud = nil
        if let identityRoot { try? FileManager.default.removeItem(at: identityRoot) }
        identityRoot = nil
        try await super.tearDown()
    }

    private static func session(_ id: UUID, name: String) -> KoeWire.Session {
        KoeWire.Session(id: EngineID.wire(id), rev: 1, name: name, kind: .agent, path: "~/\(name)",
                          fullPath: "/tmp/\(name)", sortOrder: 0, isOrchestrator: false,
                          agentSessionID: "agent-\(name)", status: .stopped, activity: .idle, turnOrigin: nil,
                          activeSubagentIDs: [], pendingPermission: nil, holdingPeerMessage: false)
    }

    private nonisolated static func answer(_ rpc: RPC, sessions: [KoeWire.Session],
                                           decisions: [KoeWire.Decision] = [], waiting: [Alert] = []) -> RPCResult? {
        if rpc.method == RPCMethods.SessionList.name {
            return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: sessions))
        }
        if rpc.method == RPCMethods.DecisionList.name {
            return RPCResult(id: rpc.id, RPCMethods.DecisionList.self,
                             result: DecisionListResult(decisions: decisions, koePaused: false))
        }
        if rpc.method == RPCMethods.WaitingList.name {
            return RPCResult(id: rpc.id, RPCMethods.WaitingList.self, result: WaitingListResult(alerts: waiting))
        }
        if rpc.method == RPCMethods.DecisionAnswer.name, var answered = decisions.first {
            answered.status = .answered
            return RPCResult(id: rpc.id, RPCMethods.DecisionAnswer.self, result: DecisionAnswerResult(decision: answered))
        }
        return RPCResult(id: rpc.id, result: [:])
    }

    private static func engineInfo(_ engineID: String, name: String) -> EngineInfo {
        EngineInfo(engineID: engineID, engineName: name, kind: .linux, os: "linux", arch: "amd64",
                   engineVersion: "9.9.9-fake")
    }

    private func configuration(_ engine: FakeEngine) throws -> HostConnection.Configuration {
        let root = identityRoot ?? FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-engines-routing-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        identityRoot = root
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone \(UUID().uuidString.prefix(4))", in: root)
        var configuration = HostConnection.Configuration(
            primary: EngineTCPEndpoint(host: "engine.local", port: 1), fallback: nil, identity: identity.device,
            trust: .pinned(identity.certificateDER), client: IOSClientScenarios.phoneInfo())
        configuration.timing.handshakeTimeout = .seconds(2)
        let factory = engine.factory
        configuration.wrapTransport = { _ in factory() }
        return configuration
    }

    /// Both engines connected, each one's session merged into the one list.
    private func connectBoth() async throws {
        engines.open(homeId, configuration: try configuration(home))
        engines.open(cloudId, configuration: try configuration(cloud))
        try await waitUntil(5, "both engines' sessions") {
            self.state.sessionRef(self.homeSession)?.engineId == self.homeId
                && self.state.sessionRef(self.cloudSession)?.engineId == self.cloudId
        }
    }

    func testMissingKoeIsCreatedOnlyOnTheChosenEngine() async throws {
        let session = Self.session(cloudSession, name: "Cloud")
        var newKoe = Self.session(UUID(), name: "Koe")
        newKoe.isOrchestrator = true
        let result = KoeEnsureResult(session: newKoe, created: true)
        cloud.rpcResponder = { rpc in
            if rpc.method == RPCMethods.KoeEnsure.name {
                return RPCResult(id: rpc.id, RPCMethods.KoeEnsure.self, result: result)
            }
            return Self.answer(rpc, sessions: [session])
        }
        try await connectBoth()
        let owner = try XCTUnwrap(engines.connections[cloudId])
        let id = try await owner.ensureKoe()
        XCTAssertEqual(EngineID.wire(id), newKoe.id)
        let calls = sent(RPCMethods.KoeEnsure.name, to: cloud)
        XCTAssertEqual(calls.count, 1)
        XCTAssertNil(try calls.first?.params(RPCMethods.KoeEnsure.self).path)
        XCTAssertTrue(sent(RPCMethods.KoeEnsure.name, to: home).isEmpty)
    }

    func testAgentFailuresLeaveTheOwningEngineConnected() async throws {
        let project = try XCTUnwrap(UUID(uuidString: PlanStepFixture.projectID))
        let planID = try XCTUnwrap(UUID(uuidString: PlanStepFixture.planID))
        let service = TextType(code: "test_service", text: "Service unavailable")
        let plan: KoeWire.Plan = {
            var wire = PlanStepFixture.plan(.running)
            wire.run?.holds = [
                PlanAgentHold(agent: "A", cause: .network, retryAt: 0, text: service),
                PlanAgentHold(agent: "B", cause: .service, retryAt: 0, text: service)
            ]
            return wire
        }()
        let blocked = [SessionBlockReason.network, .service].map { reason in
            var wire = Self.session(UUID(), name: reason.rawValue)
            wire.status = .running
            wire.state = .waitingForUser
            wire.waitingFor = SessionWait(kind: .blocked, signal: .engine, reason: reason)
            return wire
        }
        home.rpcResponder = { rpc in
            if rpc.method == RPCMethods.PlanGet.name {
                return RPCResult(id: rpc.id, RPCMethods.PlanGet.self, asOfSeq: 1, result: PlanGetResult(plan: plan, overlaps: []))
            }
            return Self.answer(rpc, sessions: blocked)
        }
        let host = engines.open(homeId, configuration: try configuration(home))
        try await waitUntil(5, "blocked sessions") { self.state.sessions.count == 2 }
        let result = try await host.projectData.plans(for: project).fetch(planID)
        let time = Date(timeIntervalSince1970: 0).formatted(date: .omitted, time: .shortened)
        XCTAssertEqual(result.run?.holds?.map(\.explanation),
                       [L10n.planHoldNetwork(agent: "A", retryAt: time), service.text])
        for (wire, reason) in zip(blocked, [L10n.blockReasonNetwork, L10n.blockReasonService]) {
            let id = try XCTUnwrap(UUID(uuidString: wire.id))
            XCTAssertEqual(state.sessions[id]?.phaseText, L10n.sessionBlockedWithReason(reason: reason))
            XCTAssertEqual(engines.connection(forSession: id)?.presentation.liveState, .connected)
        }
        XCTAssertNil(host.presentation.notice)
    }

    func testNoticesFollowThePairingEvenWhenFocusChanges() async throws {
        try await connectBoth()
        let old = try XCTUnwrap(engines.connection(forSession: cloudSession))
        engines.focus(homeId)
        let first = try XCTUnwrap(engines.connection(forSession: homeSession))
        var changes: [EngineConnectionNotice?] = []
        old.onPresentationChange = { _, notice in changes.append(notice) }
        old.setEndpoints([], reconnect: false)
        cloud.transports.last?.closeByPeer()
        try await waitUntil(5, "no remaining route") { old.presentation.notice == .failed(.unreachable) }
        XCTAssertEqual(first.presentation.liveState, .connected)
        engines.focus(cloudId)
        XCTAssertTrue(engines.connection === old)
        await old.disconnect()
        XCTAssertEqual(old.presentation.notice, .failed(.unreachable))
        XCTAssertEqual(changes, [.attempting(returning: true), .failed(.unreachable)])
        let replacement = engines.open(cloudId, configuration: try configuration(cloud), connect: false)
        old.connectIfNeeded(manual: true)
        XCTAssertNil(replacement.presentation.notice)
        XCTAssertNil(replacement.presentation.route)
        XCTAssertEqual(first.presentation.liveState, .connected)
    }

    private func sent(_ method: String, to engine: FakeEngine) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    /// An escalation of the engine that is not focused: its detail («Lo que te espera») has that
    /// engine's options and Koe's recommendation, and an answer reaches that engine only.
    func testAnEscalationOfTheEngineNotFocusedHasItsOptionsAndItsAnswerReachesIt() async throws {
        let suffix = UUID().uuidString.prefix(8).lowercased()
        let homeEngine = "engine-home-\(suffix)", cloudEngine = "engine-cloud-\(suffix)"
        home.welcome.engine = Self.engineInfo(homeEngine, name: "Casa")
        cloud.welcome.engine = Self.engineInfo(cloudEngine, name: "Nube")
        let decisionID = UUID()
        let decision = KoeWire.Decision(
            id: EngineID.wire(decisionID), kind: .decision, title: "¿MQTT o HTTP?",
            context: "La telemetría necesita un transporte.",
            options: [DecisionOption(label: "MQTT"), DecisionOption(label: "HTTP", detail: "Más sencillo")],
            recommendation: 0, recommendationReason: "Ya lo usáis", urgency: .normal, status: .open,
            createdAt: 0, answerKind: .choose)
        var alert = testAlert(id: "escalation-\(suffix)", reason: .escalation, title: "¿MQTT o HTTP?", session: nil)
        alert.decisionID = EngineID.wire(decisionID)
        let homeWire = Self.session(homeSession, name: "casa")
        let cloudWire = Self.session(cloudSession, name: "nube")
        cloud.rpcResponder = { Self.answer($0, sessions: [cloudWire], decisions: [decision], waiting: [alert]) }
        home.rpcResponder = { Self.answer($0, sessions: [homeWire]) }
        // As the apps wire it: each connection follows its engine's alerts and «Lo que te espera».
        engines.prepare = { $0.onAlerts = { _ in } }
        try await connectBoth()
        XCTAssertEqual(engines.focusedId, homeId)

        try await waitUntil(5, "the cloud engine's escalation") {
            self.engines.decision(decisionID, engineID: cloudEngine) != nil
        }
        let detail = try XCTUnwrap(engines.decision(decisionID, engineID: cloudEngine))
        XCTAssertEqual(detail.reply, .choose)
        XCTAssertEqual(detail.options.map(\.label), ["MQTT", "HTTP"])
        XCTAssertEqual(detail.options.last?.detail, "Más sencillo")
        XCTAssertEqual(detail.recommendation, 0)
        XCTAssertEqual(detail.recommendationReason, "Ya lo usáis")
        XCTAssertTrue(EscalationDetailView.takesText(detail))
        XCTAssertNil(engines.decision(decisionID, engineID: homeEngine), "the escalation is the cloud engine's")

        let board = EngineWaitingBoard.shared
        try await waitUntil(5, "the escalation in «Lo que te espera»") {
            board.items.contains { $0.alert.id == alert.id }
        }
        let item = try XCTUnwrap(board.items.first { $0.alert.id == alert.id })
        XCTAssertEqual(item.engineID, cloudEngine)
        try await board.answer(item, optionIndex: 1, text: nil)
        let sent = try XCTUnwrap(self.sent(RPCMethods.DecisionAnswer.name, to: cloud).first)
        XCTAssertEqual(sent.params?["decision_id"], .string(EngineID.wire(decisionID)))
        XCTAssertEqual(sent.params?["option_index"], .int(1))
        XCTAssertTrue(self.sent(RPCMethods.DecisionAnswer.name, to: home).isEmpty)
    }

    func testBothEnginesConnectAndTheFirstIsFocused() async throws {
        try await connectBoth()
        XCTAssertEqual(engines.focusedId, homeId)
        XCTAssertTrue(engines.hasSeveralEngines)
        XCTAssertTrue(engines.isConnected(session: cloudSession))
        XCTAssertTrue(engines.connection(forSession: cloudSession) === engines.connections[cloudId])
    }

    /// Both engines have a session with the same UUID: both are listed, each under its engine,
    /// and a prompt to the cloud's goes to the cloud engine with the cloud's own session id.
    func testTwoEnginesSessionsWithTheSameIdAreBothListedAndEachGetsItsOwnPrompt() async throws {
        let shared = UUID()
        let homeWire = Self.session(shared, name: "casa")
        let cloudWire = Self.session(shared, name: "nube")
        home.rpcResponder = { Self.answer($0, sessions: [homeWire]) }
        cloud.rpcResponder = { Self.answer($0, sessions: [cloudWire]) }
        engines.open(homeId, configuration: try configuration(home))
        try await waitUntil(5, "the home engine's session") { self.state.sessionRef(shared)?.engineId == self.homeId }
        engines.open(cloudId, configuration: try configuration(cloud))
        try await waitUntil(5, "both sessions") { self.state.sessions.count == 2 }

        XCTAssertEqual(state.sessionRef(shared)?.engineId, homeId)
        XCTAssertEqual(state.sessions[shared]?.name, "casa")
        let cloudLocal = try XCTUnwrap(state.sessions.keys.first { $0 != shared })
        XCTAssertEqual(state.sessionRef(cloudLocal)?.engineId, cloudId)
        XCTAssertEqual(state.sessions[cloudLocal]?.name, "nube")
        XCTAssertTrue(engines.connection(forSession: cloudLocal) === engines.connections[cloudId])

        state.activeSessionId = cloudLocal
        XCTAssertNotNil(try XCTUnwrap(engines.connection).sendPrompt("hola", isVoice: false))
        try await waitUntil(3, "session.send on the cloud engine") {
            !self.sent(RPCMethods.SessionSend.name, to: self.cloud).isEmpty
        }
        XCTAssertTrue(sent(RPCMethods.SessionSend.name, to: home).isEmpty)
        let send = try XCTUnwrap(sent(RPCMethods.SessionSend.name, to: cloud).first)
        XCTAssertEqual(send.params?["session_id"], .string(shared.uuidString.lowercased()))
    }

    /// A prompt typed or spoken through the focused (home) connection for the cloud's session
    /// goes to the cloud engine, never to the home one.
    func testAPromptForAnotherEnginesSessionGoesToThatEngine() async throws {
        try await connectBoth()
        let focused = try XCTUnwrap(engines.connection)
        state.activeSessionId = cloudSession

        XCTAssertNotNil(focused.sendPrompt("hola", isVoice: false))

        try await waitUntil(3, "session.send on the cloud engine") {
            !self.sent(RPCMethods.SessionSend.name, to: self.cloud).isEmpty
        }
        XCTAssertTrue(sent(RPCMethods.SessionSend.name, to: home).isEmpty)
        let send = try XCTUnwrap(sent(RPCMethods.SessionSend.name, to: cloud).first)
        XCTAssertEqual(send.params?["session_id"], .string(EngineID.wire(cloudSession)))
    }

    /// The list's menu (start) on a session of the other engine reaches that engine.
    func testRenameGoesToTheOwnerEvenWhenAnotherEngineHasFocus() async throws {
        try await connectBoth()
        let focused = try XCTUnwrap(engines.connection)
        try await focused.renameSession(cloudSession, to: "Review")
        let calls = sent(RPCMethods.SessionRename.name, to: cloud)
        XCTAssertEqual(calls.count, 1)
        let params = try XCTUnwrap(calls.first).params(RPCMethods.SessionRename.self)
        XCTAssertEqual(params.sessionID, EngineID.wire(cloudSession))
        XCTAssertEqual(params.name, "Review")
        XCTAssertTrue(sent(RPCMethods.SessionRename.name, to: home).isEmpty)
    }

    /// A move goes to the session's own engine, offered only if that one announces it.
    func testAMoveGoesToTheOwnerThatAnnouncesIt() async throws {
        cloud.welcome.capabilities = [.sessionMove]
        try await connectBoth()
        let focused = try XCTUnwrap(engines.connection)
        XCTAssertFalse(focused.offersSessionMove)
        XCTAssertTrue(try XCTUnwrap(engines.connection(forSession: cloudSession)).offersSessionMove)
        let project = UUID()
        try await focused.moveSession(cloudSession, toProject: project)
        let params = try XCTUnwrap(sent(RPCMethods.SessionMove.name, to: cloud).first).params(RPCMethods.SessionMove.self)
        XCTAssertEqual(params.sessionID, EngineID.wire(cloudSession))
        XCTAssertEqual(params.projectID, EngineID.wire(project))
        XCTAssertTrue(sent(RPCMethods.SessionMove.name, to: home).isEmpty)
    }

    func testARowActionGoesToTheSessionsEngine() async throws {
        try await connectBoth()
        let focused = try XCTUnwrap(engines.connection)

        focused.startSession(cloudSession)

        try await waitUntil(3, "session.start on the cloud engine") {
            !self.sent(RPCMethods.SessionStart.name, to: self.cloud).isEmpty
        }
        XCTAssertTrue(sent(RPCMethods.SessionStart.name, to: home).isEmpty)
    }

    /// Opening a session of the other engine moves the focus there, so the views (Git, files,
    /// the plan) act on that engine.
    func testOpeningASessionFocusesItsEngine() async throws {
        try await connectBoth()
        var chosen: [UUID] = []
        engines.onEngineChosen = { chosen.append($0) }

        try XCTUnwrap(engines.connection).selectSession(cloudSession)

        XCTAssertEqual(engines.focusedId, cloudId)
        XCTAssertEqual(state.activeSessionId, cloudSession)
        XCTAssertEqual(chosen, [cloudId])
    }

    /// The iPad's navigation follows the session on screen whoever opened it: over Settings, a new
    /// session or a notification's leaves that session alone as the base, and Settings' back names it.
    func testTheNavigationFollowsASessionOpenedByAnyPath() async throws {
        try await connectBoth()
        var stack = AppNavigation(layout: .wide)
        let names = NavigationPlaceNames(session: { self.state.sessions[$0]?.name })
        let home = try XCTUnwrap(engines.connection)

        // What creating a session and a notification end in, with no tap on the list.
        for (session, name) in [(homeSession, "casa"), (cloudSession, "nube")] {
            stack.open()
            let opened = engines.sessionsOpened
            home.selectSession(session)
            XCTAssertEqual(engines.sessionsOpened, opened + 1)
            stack.follow(session: state.activeSessionId)
            XCTAssertFalse(stack.isInSettings, "the session shows")
            stack.open()
            XCTAssertEqual(SettingsIsland(stack, names: names).backLabel, L10n.backTo(place: name))
        }

        // The one already on screen is opened again: no change of session, but it is told.
        let opened = engines.sessionsOpened
        home.selectSession(cloudSession)
        XCTAssertEqual(engines.sessionsOpened, opened + 1)

        // Closed with Settings on screen: Settings stays, and back leads to the home.
        state.activeSessionId = nil
        stack.follow(session: nil)
        XCTAssertTrue(stack.isInSettings)
        XCTAssertEqual(SettingsIsland(stack, names: names).backLabel, L10n.backTo(place: L10n.navigationHome))
    }

    /// Opening a project of the other engine moves the focus there too.
    func testOpeningAProjectFocusesItsEngine() throws {
        engines.open(homeId, configuration: try configuration(home), connect: false)
        engines.open(cloudId, configuration: try configuration(cloud), connect: false)
        let project = ProjectSummary(id: UUID(), name: "web", color: "blue", icon: "folder.fill", rootDirectory: "/tmp/web")
        state.mergeProjects([project], from: cloudId)
        XCTAssertEqual(engines.focusedId, homeId)

        engines.focus(projectOf: project.id)

        XCTAssertEqual(engines.focusedId, cloudId)
        XCTAssertTrue(engines.connection(forProject: project.id) === engines.connections[cloudId])
    }

    /// The lists tell engines apart only when they hold more than one engine's things: a second
    /// engine that never connected (and lists nothing) is not counted; once it lists a project,
    /// even without connection, it is.
    func testTheListsCountOnlyTheEnginesTheyHoldSomethingOf() async throws {
        engines.open(homeId, configuration: try configuration(home))
        engines.open(cloudId, configuration: try configuration(cloud), connect: false)
        try await waitUntil(5, "the home engine's session") { self.state.sessionRef(self.homeSession) != nil }

        XCTAssertTrue(engines.hasSeveralEngines)
        XCTAssertEqual(engines.listedEngineIds, [homeId])
        XCTAssertFalse(engines.listsSeveralEngines)

        let project = ProjectSummary(id: UUID(), name: "web", color: "blue", icon: "folder.fill", rootDirectory: "/tmp/web")
        state.mergeProjects([project], from: cloudId)

        XCTAssertEqual(engines.listedEngineIds, [homeId, cloudId])
        XCTAssertTrue(engines.listsSeveralEngines)
    }

    /// Two connected engines are both in the lists.
    func testTwoConnectedEnginesAreBothListed() async throws {
        try await connectBoth()
        XCTAssertEqual(engines.listedEngineIds, [homeId, cloudId])
        XCTAssertTrue(engines.listsSeveralEngines)
    }

    /// Forgetting an engine deletes its web previews' website data, and only its own; closing
    /// one (a new certificate, the app letting go) keeps it.
    func testForgettingAnEngineRemovesItsWebPreviewData() async throws {
        var removed: [UUID] = []
        engines.removeWebsiteData = { removed.append($0) }
        try await connectBoth()
        await engines.close(cloudId)
        XCTAssertEqual(removed, [])
        await engines.forget(homeId)
        XCTAssertEqual(removed, [homeId])
    }
}
