// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// «Approve the plan and go on»: when the chat offers the plan-mode card (a session quiet in
/// `plan` whose agent switches modes while open, never Claude Code nor Koe), the mode it asks
/// for (the agent's default, or `default` when that is `plan`), and the rpc over the in-memory
/// engine with the engine's refusal said in the chat.
@MainActor
final class PlanApprovalTests: XCTestCase {
    typealias Agents = SessionAgentTests

    private static func session(provider: AgentProvider = .codex, agent: String? = nil,
                                capabilities: [ProviderCapability]? = [.permissionModeSwitch, .resume],
                                mode: KoeWire.PermissionMode? = .plan,
                                status: SessionStatus = .running, activity: SessionActivity = .idle,
                                origin: TurnOrigin? = nil, pending: PendingPermission? = nil,
                                orchestrator: Bool = false) -> KoeWire.Session {
        var session = Agents.session(provider: provider, agent: agent, capabilities: capabilities,
                                     activity: activity, pending: pending)
        session.status = status
        session.turnOrigin = origin
        session.permissionMode = mode
        session.isOrchestrator = orchestrator
        return session
    }

    private func offers(_ session: KoeWire.Session, file: StaticString = #filePath,
                        line: UInt = #line) throws -> Bool {
        try XCTUnwrap(SessionSnapshot(engine: session), file: file, line: line).offersPlanApproval
    }

    // MARK: When the card shows

    func testAQuietSessionInPlanThatSwitchesModesOffersTheCard() throws {
        XCTAssertTrue(try offers(Self.session(provider: .codex)))
        XCTAssertTrue(try offers(Self.session(provider: .opencode)))
        XCTAssertTrue(try offers(Self.session(provider: .acp, agent: "fake-acp")))
    }

    func testNeverForClaudeCodeNorKoe() throws {
        XCTAssertFalse(try offers(Self.session(provider: .claudeCode,
                                               capabilities: Agents.claudeCapabilities + [.permissionModeSwitch])),
                       "Claude Code keeps its own ExitPlanMode approval")
        XCTAssertFalse(try offers(Self.session(provider: .codex, orchestrator: true)), "Koe's session")
    }

    func testNotWithoutTheSwitchNorOutsidePlan() throws {
        XCTAssertFalse(try offers(Self.session(capabilities: [.resume])), "the session cannot switch")
        XCTAssertFalse(try offers(Self.session(capabilities: nil)), "a session that does not say")
        XCTAssertFalse(try offers(Self.session(mode: .acceptEdits)))
        XCTAssertFalse(try offers(Self.session(mode: nil)), "a mode not said")
    }

    func testNotWhileTheSessionIsBusyOrNotRunning() throws {
        for activity in [SessionActivity.working, .compacting, .waitingPermission, .waitingDialog,
                         .waitingFolderTrust] {
            XCTAssertFalse(try offers(Self.session(activity: activity)), "\(activity)")
        }
        let permission = PendingPermission(requestID: "r-t1", toolUseID: "t1", tool: "Bash", message: EngineSessionTranslatorTests.permissionText, allowAlways: true)
        XCTAssertFalse(try offers(Self.session(activity: .waitingPermission, pending: permission)))
        XCTAssertFalse(try offers(Self.session(activity: .working, origin: .background)), "a background turn")
        for status in [SessionStatus.stopped, .starting] {
            XCTAssertFalse(try offers(Self.session(status: status)), "\(status)")
        }
    }

    func testTheCardComesBackWhenTheSessionIsQuietAgainAndLeavesWithPlan() throws {
        var snapshot = try XCTUnwrap(SessionSnapshot(engine: Self.session()))
        snapshot.apply(engine: Self.session(activity: .working))
        XCTAssertFalse(snapshot.offersPlanApproval)
        snapshot.apply(engine: Self.session())
        XCTAssertTrue(snapshot.offersPlanApproval)
        snapshot.apply(engine: Self.session(mode: .default))
        XCTAssertFalse(snapshot.offersPlanApproval, "approved: out of plan")
    }

    func testTheChatsObservedSessionFollowsTheRule() throws {
        let state = AppState()
        let snapshot = try XCTUnwrap(SessionSnapshot(engine: Self.session()))
        state.upsertSession(snapshot)
        let observed = state.observedSession(for: snapshot.id)
        XCTAssertTrue(observed.offersPlanApproval)
        state.updateSession(snapshot.id) { $0.apply(engine: Self.session(activity: .working)) }
        XCTAssertFalse(state.observedSession(for: snapshot.id).offersPlanApproval)
    }

    // MARK: The mode it asks for

    func testItAsksForTheAgentsDefaultOrDefaultWhenThatIsPlan() {
        XCTAssertEqual(PlanApproval.mode(agentDefault: .acceptEdits), .acceptEdits)
        XCTAssertEqual(PlanApproval.mode(agentDefault: .bypassPermissions), .bypassPermissions)
        XCTAssertEqual(PlanApproval.mode(agentDefault: .default), .default)
        XCTAssertEqual(PlanApproval.mode(agentDefault: .plan), .default)
        XCTAssertEqual(PlanApproval.mode(agentDefault: nil), .default)
    }

    func testTheAgentsDefaultComesFromTheEnginesCatalogue() {
        var codex = EngineAgentCatalogTests.agent("codex", "Codex", provider: .codex)
        codex.defaultPermissionMode = .acceptEdits
        var acp = EngineAgentCatalogTests.agent("fake-acp", "Fake ACP", provider: .acp)
        acp.defaultPermissionMode = .plan
        let catalogue = EngineAgentCatalogList(agents: [codex, acp])

        XCTAssertEqual(PlanApproval.agentDefault(of: SessionAgent(provider: .codex), in: catalogue), .acceptEdits)
        XCTAssertEqual(PlanApproval.agentDefault(of: SessionAgent(provider: .acp, catalogId: "fake-acp"), in: catalogue),
                       .plan)
        XCTAssertNil(PlanApproval.agentDefault(of: SessionAgent(provider: .opencode), in: catalogue))
        XCTAssertNil(PlanApproval.agentDefault(of: SessionAgent(provider: nil), in: catalogue))
    }

    // MARK: The rpc

    private var engine: FakeEngine!
    private var client: EngineClient!

    override func tearDown() async throws {
        await client?.disconnect()
        client = nil
        engine = nil
        try await super.tearDown()
    }

    private func feed(responder: @escaping @Sendable (RPC) -> RPCResult) async throws -> (HostSessionFeed, AppState) {
        engine = FakeEngine()
        engine.rpcResponder = responder
        client = EngineClient(configuration: engine.configuration())
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        let state = AppState()
        let feed = HostSessionFeed(client: client)
        feed.appState = state
        return (feed, state)
    }

    private func sent(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    func testApprovingAsksForTheModeWithContinue() async throws {
        let (feed, state) = try await feed { rpc in
            RPCResult(id: rpc.id, RPCMethods.SessionSetPermissionMode.self, result: .init(changed: true))
        }
        let sessionId = UUID()
        state.upsertSession(SessionSnapshot(id: sessionId))

        await feed.approvePlan(sessionId: sessionId, agentDefault: .plan)

        let rpc = try XCTUnwrap(sent(RPCMethods.SessionSetPermissionMode.name).first)
        let params = try rpc.params(RPCMethods.SessionSetPermissionMode.self)
        XCTAssertEqual(params.sessionID, EngineID.wire(sessionId))
        XCTAssertEqual(params.permissionMode, .default)
        XCTAssertEqual(params.continue, true)
        XCTAssertTrue(state.messages(for: sessionId).isEmpty, "the engine's own chat item says it")
    }

    func testARefusalShowsTheEnginesText() async throws {
        let detail = TextType(code: "not_a_known_code_for_tests", text: "The session is working")
        let (feed, state) = try await feed { rpc in
            RPCResult(id: rpc.id, error: RPCError(code: .conflict, message: "busy", detail: detail))
        }
        let sessionId = UUID()
        state.upsertSession(SessionSnapshot(id: sessionId))

        await feed.approvePlan(sessionId: sessionId, agentDefault: .acceptEdits)

        let params = try XCTUnwrap(sent(RPCMethods.SessionSetPermissionMode.name).first)
            .params(RPCMethods.SessionSetPermissionMode.self)
        XCTAssertEqual(params.permissionMode, .acceptEdits)
        let info = state.messages(for: sessionId).filter { $0.type == .info }
        XCTAssertEqual(info.map(\.text), [EngineText.display(detail)])
    }
}
