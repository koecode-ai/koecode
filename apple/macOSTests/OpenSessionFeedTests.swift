// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// `HostSessionFeed` over the in-memory engine: the
/// rpcs it sends, with their params, and the events it turns into `AppEvent`s.
@MainActor
final class OpenSessionFeedTests: XCTestCase {
    static let appId = EngineSessionTranslatorTests.appId
    static let engineId = EngineSessionTranslatorTests.engineId

    private var engine: FakeEngine!
    private var client: EngineClient!

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(
                    sessions: [EngineSessionTranslatorTests.session(rev: 1)]))
            case RPCMethods.SessionSend.name:
                return RPCResult(id: rpc.id, result: ["item_id": rpc.params?["message_id"] ?? .string("")])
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
        try await super.tearDown()
    }

    private var commands: EngineSessionCommands { EngineSessionCommands(sessionId: Self.appId) }

    private func sentRPCs(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func waitForRPC(_ method: String) async throws -> RPC {
        try await waitUntil(2, method) { !sentRPCs(method).isEmpty }
        let calls = sentRPCs(method)
        XCTAssertEqual(calls.count, 1, "exactly one \(method)")
        return calls[0]
    }

    // MARK: Events

    func testFollowsItsSessionAndIgnoresOthers() async throws {
        let state = AppState()
        let dispatcher = ActionDispatcher(state: state)
        let feed = HostSessionFeed(client: client, scope: .allOpen)
        feed.dispatcher = dispatcher
        feed.followOpenSessions([Self.appId])
        var events: [AppEventType] = []
        var states: [Int64] = []
        feed.onEvent = { events.append($0.type) }
        feed.onState = { _, row, answered in
            XCTAssertFalse(answered)
            states.append(row.rev)
            XCTAssertEqual(events.last, row.rev == 1
                ? .agentSessionStarted(info: AgentStartInfo(agentSessionId: "agent-1"))
                : row.rev == 2 ? .processingStarted : .processingFinished)
        }
        let mirror = EngineSessionMirror(client: client) { [weak feed] in feed?.received($0) }
        mirror.onChange = { [weak mirror] in
            guard let mirror else { return }
            feed.apply(sessions: Array(mirror.sessions.values))
        }
        defer { mirror.stop() }
        try await waitUntil(2, "initial state") { states == [1] }
        let other = UUID().uuidString.lowercased()
        engine.current?.deliver(Frame(ChatUpsert(item: ChatItem(id: "other", sessionID: other, rev: 1, ts: 0,
            kind: .assistant, assistant: ChatAssistant(text: "other"))), seq: 1))
        engine.current?.deliver(Frame(SessionPatch(sessionID: Self.engineId, rev: 2, changes: SessionChanges(activity: .working)), seq: 2))
        engine.current?.deliver(Frame(ChatUpsert(item: EngineSessionTranslatorTests.item(
            "r1", kind: .assistant, assistant: ChatAssistant(text: "Recibido: hola"))), seq: 3))
        engine.current?.deliver(Frame(SessionPatch(sessionID: Self.engineId, rev: 3, changes: SessionChanges(activity: .idle)), seq: 4))
        try await waitUntil(2, "all states") { states == [1, 2, 3] }
        XCTAssertEqual(Array(events.dropFirst()), [.processingStarted, .agentResponse(text: "Recibido: hola", itemId: "r1"), .processingFinished])
        engine.current?.deliver(Frame(SessionRemoved(sessionID: Self.engineId), seq: 5))
        try await waitUntil(2, "session.removed") { feed.session(Self.appId) == nil }
    }

    func testTurnStateIsTheEnginesWord() {
        let pending = PendingPermission(requestID: "r-tu-1", toolUseID: "tu-1", tool: "Bash", message: EngineSessionTranslatorTests.permissionText, allowAlways: true)
        var snapshot = SessionSnapshot(id: Self.appId)
        snapshot.applyTurnState(engine: EngineSessionTranslatorTests.session(rev: 1, activity: .waitingPermission, pending: pending))
        XCTAssertTrue(snapshot.isSessionReady)
        XCTAssertTrue(snapshot.isProcessing, "a turn that waits for a permission is still going")
        XCTAssertTrue(snapshot.isWaitingPermission)
        XCTAssertEqual(snapshot.pendingPermissionTool, "Bash")
        XCTAssertEqual(snapshot.pendingPermissionToolUseId, "tu-1")

        snapshot.applyTurnState(engine: EngineSessionTranslatorTests.session(rev: 2, activity: .waitingPermission, pending: pending),
                                permissionAnsweredLocally: true)
        XCTAssertFalse(snapshot.isWaitingPermission, "the card answered here stays closed")
        XCTAssertNil(snapshot.pendingPermissionTool)

        snapshot.applyTurnState(engine: EngineSessionTranslatorTests.session(rev: 3, activity: .compacting))
        XCTAssertTrue(snapshot.isCompacting)
        XCTAssertTrue(snapshot.isProcessing)

        snapshot.applyTurnState(engine: EngineSessionTranslatorTests.session(rev: 4, status: .stopped, activity: .working))
        XCTAssertFalse(snapshot.isSessionReady)
        XCTAssertFalse(snapshot.isProcessing, "a stopped agent works on nothing")
        XCTAssertFalse(snapshot.isCompacting)
        XCTAssertNil(snapshot.currentToolName)
    }

    // MARK: rpcs

    func testPromptGoesOutAsSessionSendWithTheAppsMessageIdAndVoice() async throws {
        var translator = EngineSessionTranslator(appSessionId: Self.appId)
        let appMessageId = UUID().uuidString
        try await commands.send("hola", messageId: EngineSessionCommands.messageId(for: appMessageId),
                                voiceLanguage: "es", translator: &translator).run(on: client)
        let params = try await waitForRPC(RPCMethods.SessionSend.name).params(RPCMethods.SessionSend.self)
        XCTAssertEqual(params.sessionID, Self.engineId)
        XCTAssertEqual(params.messageID, appMessageId.lowercased())
        XCTAssertEqual(params.text, "hola")
        XCTAssertEqual(params.voice, VoiceOptions(language: "es"))
    }

    func testATypedPromptHasNoVoice() async throws {
        var translator = EngineSessionTranslator(appSessionId: Self.appId)
        let id = EngineSessionCommands.messageId(for: nil)
        try await commands.send("texto", messageId: id, voiceLanguage: nil, translator: &translator).run(on: client)
        let params = try await waitForRPC(RPCMethods.SessionSend.name).params(RPCMethods.SessionSend.self)
        XCTAssertNil(params.voice)
        XCTAssertEqual(params.messageID, id)
        XCTAssertEqual(id, id.lowercased())
        XCTAssertNotNil(UUID(uuidString: id))
    }

    func testPermissionAnswerCarriesTheDecisionAndToolUse() async throws {
        var translator = EngineSessionTranslator(appSessionId: Self.appId)
        try await commands.answerPermission(.allowAlways, optionId: nil, requestId: "r-1", translator: &translator).run(on: client)
        let params = try await waitForRPC(RPCMethods.PermissionAnswer.name).params(RPCMethods.PermissionAnswer.self)
        XCTAssertEqual(params.sessionID, Self.engineId)
        XCTAssertEqual(params.requestID, "r-1")
        XCTAssertEqual(params.decision, .allowAlways)
    }

    func testQuestionAnswerCarriesBothIndexes() async throws {
        var translator = EngineSessionTranslator(appSessionId: Self.appId)
        try await commands.answerQuestion(requestId: "r-2", questionIndex: 1, optionIndex: 2, translator: &translator).run(on: client)
        let params = try await waitForRPC(RPCMethods.QuestionAnswer.name).params(RPCMethods.QuestionAnswer.self)
        XCTAssertEqual(params.sessionID, Self.engineId)
        XCTAssertEqual(params.questionIndex, 1)
        XCTAssertEqual(params.optionIndex, 2)
        XCTAssertTrue(sentRPCs(RPCMethods.PermissionAnswer.name).isEmpty)
    }

    func testLifecycleRPCs() async throws {
        for call in [commands.cancel, commands.start, commands.clear, commands.close, commands.delete] {
            try await call.run(on: client)
        }
        for method in [RPCMethods.SessionCancel.name, RPCMethods.SessionStart.name, RPCMethods.SessionClear.name,
                       RPCMethods.SessionClose.name, RPCMethods.SessionDelete.name] {
            let rpc = try await waitForRPC(method)
            XCTAssertEqual(rpc.params?["session_id"], .string(Self.engineId), method)
        }
    }

    func testAnEngineErrorIsThrown() async throws {
        var translator = EngineSessionTranslator(appSessionId: Self.appId)
        engine.rpcResponder = { rpc in .failure(id: rpc.id, code: .unavailable, message: "not running") }
        do {
            try await commands.send("hola", messageId: UUID().uuidString, voiceLanguage: nil, translator: &translator).run(on: client)
            XCTFail("no error")
        } catch EngineRPCError.engine(let error) {
            XCTAssertEqual(error.code, .unavailable)
        }
    }
}
