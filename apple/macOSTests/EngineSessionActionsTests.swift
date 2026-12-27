// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The app's actions on a session that runs in the engine, over the in-memory engine, with the
/// real `MacOpenPanels`, `ActionDispatcher`, `AppState` and chat handler: each action is one
/// rpc and nothing is typed; a failure is a localized line in the chat and leaves no turn or
/// card hanging; after the engine restarts the providers load again, watch and subscribe again,
/// and keep working.
@MainActor
final class EngineSessionActionsTests: XCTestCase {
    private static let storeKeys = ["savedSessions", "savedProjects", MacSessionLaunch.lastRunningSessionIdsKey, "lastActiveSessionId"]

    /// What the in-memory engine answers; changed by the tests between steps.
    private final class Script: @unchecked Sendable {
        private let lock = NSLock()
        private var _sessions: [KoeWire.Session] = []
        private var _failures: [String: RPCErrorCode] = [:]
        private var _projects: [KoeWire.Project] = []
        /// The engine's projects, as `project.list` serves them.
        var projects: [KoeWire.Project] {
            get { lock.withLock { _projects } }
            set { lock.withLock { _projects = newValue } }
        }
        var sessions: [KoeWire.Session] {
            get { lock.withLock { _sessions } }
            set { lock.withLock { _sessions = newValue } }
        }
        /// Methods the engine answers with an error code.
        var failures: [String: RPCErrorCode] {
            get { lock.withLock { _failures } }
            set { lock.withLock { _failures = newValue } }
        }

        private var _whole: ChatItem?
        /// What `chat.item` answers.
        var whole: ChatItem? {
            get { lock.withLock { _whole } }
            set { lock.withLock { _whole = newValue } }
        }

        private var _history: [ChatItem] = []
        private var _pageSize = 100
        /// The session's chat log, as `chat.history` serves it: the cursor is a position in it.
        var history: [ChatItem] {
            get { lock.withLock { _history } }
            set { lock.withLock { _history = newValue } }
        }
        var pageSize: Int {
            get { lock.withLock { _pageSize } }
            set { lock.withLock { _pageSize = newValue } }
        }

        private func chatHistory(after: String?) -> ChatHistoryResult {
            let log = history
            if let after, let start = Int(after) {
                let end = min(log.count, start + pageSize)
                return ChatHistoryResult(items: Array(log[min(start, end)..<end]), hasMore: end < log.count,
                                         cursor: end > start ? String(end) : nil)
            }
            // The newest page: each item once, as it is now.
            var newest: [ChatItem] = []
            for item in log {
                if let index = newest.firstIndex(where: { $0.id == item.id }) { newest[index] = item } else { newest.append(item) }
            }
            return ChatHistoryResult(items: newest, hasMore: false, cursor: log.isEmpty ? nil : String(log.count))
        }

        func answer(_ rpc: RPC) -> RPCResult? {
            if let code = failures[rpc.method] {
                return .failure(id: rpc.id, code: code, message: "scripted \(code)")
            }
            switch rpc.method {
            case RPCMethods.ChatHistory.name:
                var after: String?
                if case .string(let value)? = rpc.params?["after"] { after = value }
                return RPCResult(id: rpc.id, RPCMethods.ChatHistory.self, result: chatHistory(after: after))
            case RPCMethods.ChatItem.name:
                return whole.map { RPCResult(id: rpc.id, RPCMethods.ChatItem.self, result: ChatItemResult(item: $0)) }
            case RPCMethods.SessionCreate.name:
                return nil // The test releases the reply after the mirror has attached.
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: sessions))
            case RPCMethods.ProjectList.name:
                return RPCResult(id: rpc.id, RPCMethods.ProjectList.self, result: ProjectListResult(projects: projects))
            case RPCMethods.SessionSend.name:
                return RPCResult(id: rpc.id, result: ["item_id": rpc.params?["message_id"] ?? .string("")])
            case RPCMethods.TerminalSubscribe.name:
                return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                    buffer: Data("$ ".utf8), cols: 80, rows: 24, driverClientID: "client-1"))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
    }

    private var savedDefaults: [Any?] = []
    private var engine: FakeEngine!
    private var client: EngineClient!
    private var script: Script!
    private var project: KoeCode.LegacyProject!
    private var sessionId: UUID!
    private var state: AppState!
    private var dispatcher: ActionDispatcher!
    private var chat: ChatEventHandler!
    private var manager: MacOpenPanels!

    private var engineId: String { sessionId.uuidString.lowercased() }

    override func setUp() async throws {
        try await super.setUp()
        try TestHostIsolation.require()
        let defaults = UserDefaults.standard
        savedDefaults = Self.storeKeys.map { defaults.object(forKey: $0) }
        Self.storeKeys.forEach { defaults.removeObject(forKey: $0) }

        project = KoeCode.LegacyProject(name: "Motor")
        sessionId = UUID()

        script = Script()
        script.projects = [KoeWire.Project(id: project.id.uuidString.lowercased(), rev: 1, name: project.name,
                                             color: project.color.rawValue, icon: project.icon.rawValue)]
        script.sessions = [wireSession(rev: 1)]
        engine = FakeEngine()
        let script = script!
        engine.rpcResponder = { rpc in script.answer(rpc) }
        client = EngineClient(configuration: engine.configuration { timing in
            timing.reconnectInitialDelay = .milliseconds(20)
            timing.reconnectMaxDelay = .milliseconds(20)
        })
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")

        state = AppState()
        dispatcher = ActionDispatcher(state: state)
        chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        manager = MacOpenPanels()
        manager.appState = state
        manager.actionDispatcher = dispatcher
        let client = client!
        manager.engineHost = EngineSessionHost { client }
        manager.connectTestActions(dispatcher)
    }

    override func tearDown() async throws {
        await client?.disconnect()
        client = nil
        engine = nil
        manager = nil
        let defaults = UserDefaults.standard
        for (key, value) in zip(Self.storeKeys, savedDefaults) {
            if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
        }
        try await super.tearDown()
    }

    // MARK: Helpers

    private func wireSession(rev: Int64, status: SessionStatus = .running, activity: SessionActivity = .idle,
                               agentSessionID: String = "agent-1", origin: TurnOrigin? = nil,
                               pending: PendingPermission? = nil) -> KoeWire.Session {
        KoeWire.Session(id: engineId, rev: rev, name: "En el motor", kind: .agent,
                          projectID: project.id.uuidString.lowercased(), path: "~/p", fullPath: "/tmp/p",
                          sortOrder: 0, isOrchestrator: false, agentSessionID: agentSessionID,
                          status: status, activity: activity, turnOrigin: origin, activeSubagentIDs: [],
                          pendingPermission: pending,
                          holdingPeerMessage: false)
    }

    private func sentRPCs(_ method: String, on transport: EngineTransportDouble? = nil) -> [RPC] {
        (transport.map { [$0] } ?? engine.transports).flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func waitForSentRPCs(_ method: String, count: Int) async throws -> [RPC] {
        try await waitUntil(3, "\(count) \(method)") { sentRPCs(method).count >= count }
        // A late duplicate would show up here.
        try await Task.sleep(for: .milliseconds(50))
        let calls = sentRPCs(method)
        XCTAssertEqual(calls.count, count, "exactly \(count) \(method)")
        return calls
    }

    /// Nothing went to any terminal as keys (no `terminal.in`).
    private func assertNothingTyped(file: StaticString = #filePath, line: UInt = #line) {
        let typed = engine.transports.flatMap(\.sentFrames).filter { $0.message.type == .terminalIn }
        XCTAssertTrue(typed.isEmpty, "keys were typed: \(typed.count)", file: file, line: line)
    }

    private func deliver(_ session: KoeWire.Session, seq: UInt64) {
        script.sessions = [session]
        engine.current?.deliver(Frame(SessionUpsert(session: session), seq: seq))
    }

    /// Opens the engine's running session in the app and waits until its provider loaded it.
    private func openSession() async throws -> (MacPanelResources, HostSessionFeed) {
        try await waitUntil(3, "the engine's session shows") { manager.sidebar.sessions.contains { $0.id == sessionId } }
        let config = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == sessionId })
        manager.launchSession(config)
        let session = try XCTUnwrap(manager.mounted.first { $0.id == sessionId })
        let provider = try XCTUnwrap(manager.engineHost?.list?.feed(for: session.id))
        try await waitUntil(3, "the provider loads") { provider.session(sessionId) != nil }
        try await waitUntil(3, "the app knows the agent session") { state.sessions[sessionId]?.agentSessionId == "agent-1" }
        try await waitUntil(3, "the chat says the session started") {
            state.sessions[sessionId]?.messages.contains { $0.type == .info } == true
        }
        infoBaseline = state.sessions[sessionId]?.messages.filter { $0.type == .info }.count ?? 0
        return (session, provider)
    }

    /// A prompt as the app sends it: shown in the chat, then dispatched.
    func testRenameWaitsForTheEngineAndFollowsAnotherClient() async throws {
        _ = try await openSession()
        let config = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == sessionId })
        manager.actions.renameSession(config, newName: "Review")
        let call = try await waitForSentRPCs(RPCMethods.SessionRename.name, count: 1)[0].params(RPCMethods.SessionRename.self)
        XCTAssertEqual(call.sessionID, engineId)
        XCTAssertEqual(call.name, "Review")
        XCTAssertEqual(manager.actions.title(sessionId), config.name)
        var renamed = wireSession(rev: 2)
        renamed.name = "From phone"
        deliver(renamed, seq: 1)
        try await waitUntil(3, "the engine name reaches the open session") {
            manager.actions.title(sessionId) == renamed.name && state.sessions[sessionId]?.name == renamed.name
        }
    }

    /// «Mover a proyecto» is `session.move`, and the row follows the engine's answer. An engine
    /// that does not announce it, as an older one, has no move to offer.
    func testMovingASessionWaitsForTheEngine() async throws {
        _ = try await openSession()
        XCTAssertEqual(manager.engineHost?.offersSessionMove, false)
        let target = UUID()
        manager.actions.moveSession(sessionId, toProject: target)
        manager.actions.moveSession(sessionId, toProject: nil)
        let calls = try await waitForSentRPCs(RPCMethods.SessionMove.name, count: 2)
            .map { try $0.params(RPCMethods.SessionMove.self) }
        XCTAssertEqual(calls.map(\.sessionID), [engineId, engineId])
        XCTAssertEqual(Set(calls.map(\.projectID)), [EngineID.wire(target), nil])
        XCTAssertEqual(manager.sidebar.sessions.first { $0.id == sessionId }?.projectId, project.id)
        var moved = wireSession(rev: 2)
        moved.projectID = nil
        deliver(moved, seq: 1)
        try await waitUntil(3, "the row leaves its project") {
            manager.sidebar.sessions.contains { $0.id == sessionId && $0.projectId == nil }
        }
    }

    private func sendPrompt(_ text: String, isVoice: Bool) {
        dispatcher.dispatch(.sendPrompt(sessionId: sessionId, text: text, isVoice: isVoice))
    }

    /// The chat's info lines since the session opened (its «session started» is not one).
    private func infoMessages() -> [String] {
        Array((state.sessions[sessionId]?.messages ?? []).filter { $0.type == .info }.map(\.text).dropFirst(infoBaseline))
    }
    private var infoBaseline = 0

    private static let permissionText = TextType(code: "not_a_known_code_for_tests", text: "Allow Bash: ls")

    private func question(toolUseID: String) -> PendingPermission {
        PendingPermission(requestID: toolUseID, toolUseID: toolUseID, tool: "AskUserQuestion", message: Self.permissionText, allowAlways: false,
                          question: Question(questions: [
                              QuestionItem(question: "¿Uno?", options: [QuestionOption(label: "sí"), QuestionOption(label: "no")]),
                              QuestionItem(question: "¿Dos?", options: [QuestionOption(label: "a"), QuestionOption(label: "b")]),
                          ], currentIndex: 0, answers: []))
    }

    /// The engine publishes the session while starting it, before session.create returns.
    private func createAfterMirrorAttachment() async throws {
        _ = try await openSession()
        let previous = sessionId!
        sessionId = UUID()
        let request = SessionSnapshot(name: "New", workingDirectory: URL(fileURLWithPath: "/tmp/p"),
                                      type: .agent, projectId: project.id)
        let creation = Task { try await manager.actions.createEngineSession(config: request) }
        let call = try await waitForSentRPCs(RPCMethods.SessionCreate.name, count: 1)[0]
        let created = wireSession(rev: 1)
        deliver(created, seq: 1)
        try await waitUntil(3, "the mirror attaches the new session") {
            manager.mounted.contains { $0.id == sessionId && $0.agent.isSubscribed }
        }
        XCTAssertEqual(manager.selection.activeSessionId, previous)
        let attached = try XCTUnwrap(manager.mounted.first { $0.id == sessionId })
        attached.agent.resize(cols: 194, rows: 91)
        try await waitUntil(3, "the view sends its size") {
            sentRPCs(RPCMethods.TerminalResize.name).contains { (try? $0.params(RPCMethods.TerminalResize.self).cols) == 194 }
        }
        engine.current?.deliver(Frame(RPCResult(id: call.id, RPCMethods.SessionCreate.self,
                                                result: SessionCreateResult(session: created))))
        _ = try await creation.value
        XCTAssertEqual(manager.selection.activeSessionId, sessionId)
        try await waitUntil(3, "all providers loaded") {
            manager.mounted.filter { $0.id == sessionId }.allSatisfy {
                self.manager.engineHost?.list?.feed(for: $0.id)?.session($0.id) != nil && $0.agent.isSubscribed
            }
        }
    }

    func testCreationKeepsTheAttachedTerminalSize() async throws {
        try await createAfterMirrorAttachment()
        let subscriptions = sentRPCs(RPCMethods.TerminalSubscribe.name).filter { $0.params?["session_id"] == .string(engineId) }
        XCTAssertEqual(subscriptions.count, 1)
        let last = try XCTUnwrap(sentRPCs(RPCMethods.TerminalResize.name).last { $0.params?["session_id"] == .string(engineId) })
        let size = try last.params(RPCMethods.TerminalResize.self)
        XCTAssertEqual([size.cols, size.rows], [194, 91])
    }

    func testCreationDeliversOneAnswerToVoice() async throws {
        try await createAfterMirrorAttachment()
        let tts = MockTTSService()
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        let voice = try XCTUnwrap(dispatcher.voiceFSMAdapter?.controller(for: sessionId))
        voice.send(.userActivatedVoice)
        voice.send(.servicesReady)
        voice.send(.readyToneCompleted)
        voice.send(.agentProcessingStarted)
        XCTAssertEqual(voice.state, .waitingForAgent)
        engine.current?.deliver(Frame(ChatUpsert(item: assistant("answer", "Hello")), seq: 2))
        try await waitUntil(3, "the reply is spoken") { !tts.spokenTexts.isEmpty }
        XCTAssertEqual(tts.spokenTexts, ["Hello"])
    }

    // MARK: Each action is its rpc

    func testActionsAreTheEngineRPCsAndNothingIsTyped() async throws {
        _ = try await openSession()

        // A dictated prompt: session.send with voice.language.
        sendPrompt("hola", isVoice: true)
        let send = try await waitForSentRPCs(RPCMethods.SessionSend.name, count: 1)[0].params(RPCMethods.SessionSend.self)
        XCTAssertEqual(send.sessionID, engineId)
        XCTAssertEqual(send.text, "hola")
        XCTAssertNotNil(send.voice?.language, "a dictated prompt carries voice.language")

        // A permission, allowed always: permission.answer with allow_always and its tool use.
        let permission = PendingPermission(requestID: "r-tu-1", toolUseID: "tu-1", tool: "Bash", message: Self.permissionText, allowAlways: true)
        deliver(wireSession(rev: 2, activity: .waitingPermission, pending: permission), seq: 1)
        try await waitUntil(3, "the card opens") { state.sessions[sessionId]?.isWaitingPermission == true }
        XCTAssertEqual(state.sessions[sessionId]?.pendingPermissionMessage, "Allow Bash: ls")
        XCTAssertEqual(state.sessions[sessionId]?.pendingPermissionAllowAlways, true)
        dispatcher.pressPermission(in: sessionId, granted: true, always: true)
        let allow = try await waitForSentRPCs(RPCMethods.PermissionAnswer.name, count: 1)[0].params(RPCMethods.PermissionAnswer.self)
        XCTAssertEqual(allow.decision, .allowAlways)
        XCTAssertEqual(allow.requestID, "r-tu-1")
        deliver(wireSession(rev: 3, activity: .working), seq: 2)

        // A question of two parts: one question.answer per part, and no permission.answer after the last.
        deliver(wireSession(rev: 4, activity: .waitingPermission, pending: question(toolUseID: "q-1")), seq: 3)
        try await waitUntil(3, "the question opens") { state.sessions[sessionId]?.pendingAskUserQuestion != nil }
        dispatcher.pressQuestionOption(1, in: sessionId)
        dispatcher.pressQuestionOption(0, in: sessionId)
        let answers = try await waitForSentRPCs(RPCMethods.QuestionAnswer.name, count: 2)
            .map { try $0.params(RPCMethods.QuestionAnswer.self) }
        XCTAssertEqual(answers.map(\.questionIndex), [0, 1])
        XCTAssertEqual(answers.map(\.optionIndex), [1, 0])
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(sentRPCs(RPCMethods.PermissionAnswer.name).count, 1, "no allow after the last part (a conflict in the engine)")
        deliver(wireSession(rev: 5, activity: .working), seq: 4)

        // A rejected question: permission.answer with deny.
        deliver(wireSession(rev: 6, activity: .waitingPermission, pending: question(toolUseID: "q-2")), seq: 5)
        try await waitUntil(3, "the second question opens") { state.sessions[sessionId]?.pendingPermissionToolUseId == "q-2" }
        dispatcher.pressQuestionCancel(in: sessionId)
        let deny = try await waitForSentRPCs(RPCMethods.PermissionAnswer.name, count: 2)[1].params(RPCMethods.PermissionAnswer.self)
        XCTAssertEqual(deny.decision, .deny)
        XCTAssertEqual(deny.requestID, "q-2")
        deliver(wireSession(rev: 7, activity: .working), seq: 6)

        // Cancelling: session.cancel, and the app's turn ends.
        dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
        let cancel = try await waitForSentRPCs(RPCMethods.SessionCancel.name, count: 1)[0]
        XCTAssertEqual(cancel.params?["session_id"], .string(engineId))

        XCTAssertEqual(sentRPCs(RPCMethods.SessionSend.name).count, 1, "no key went out as a prompt")
        assertNothingTyped()
        try await waitUntil(3, "one cancellation line") { infoMessages() == [L10n.chatStatusCancelled] }
    }

    /// A prompt the agent dropped on a cancel stays in the chat as
    /// cancelled, the cancel line shows once, a late answer shows after it and nothing is typed.
    func testADiscardedPromptStaysCancelledAndALateAnswerShowsAfterIt() async throws {
        let (_, provider) = try await openSession()
        deliver(wireSession(rev: 2, activity: .working), seq: 1)
        let messageId = try XCTUnwrap(provider.sendPrompt("hola", to: sessionId, isVoice: false))

        let itemId = try await waitForSentRPCs(RPCMethods.SessionSend.name, count: 1)[0]
            .params(RPCMethods.SessionSend.self).messageID
        func userMessages() -> [ChatMessage] { state.sessions[sessionId]?.messages.filter { $0.type == .user } ?? [] }
        XCTAssertEqual(userMessages().count, 1)

        dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
        _ = try await waitForSentRPCs(RPCMethods.SessionCancel.name, count: 1)
        XCTAssertEqual(userMessages().map(\.id), [messageId], "the app's cancel takes nothing out of the chat")

        func chat(_ item: ChatItem, seq: UInt64) { engine.current?.deliver(Frame(ChatUpsert(item: item), seq: seq)) }
        chat(ChatItem(id: itemId, sessionID: engineId, rev: 2, ts: 1, kind: .user,
                      user: ChatUser(text: "hola", voice: false, delivery: .discarded)), seq: 2)
        chat(ChatItem(id: "st-cancel", sessionID: engineId, rev: 1, ts: 2, kind: .status,
                      status: ChatStatus(code: .cancelled)), seq: 3)
        chat(ChatItem(id: "a-late", sessionID: engineId, rev: 1, ts: 3, kind: .assistant,
                      assistant: ChatAssistant(text: "Tarde")), seq: 4)
        try await waitUntil(3, "the late answer shows") {
            state.sessions[sessionId]?.messages.contains { $0.type == .assistant && $0.text == "Tarde" } == true
        }

        let messages = (state.sessions[sessionId]?.messages ?? []).filter { $0.type != .thinking }
        XCTAssertEqual(userMessages().map(\.id), [messageId], "the prompt stays, once")
        XCTAssertEqual(userMessages().first?.status, .cancelled, "a later answer does not deliver it")
        XCTAssertEqual(infoMessages().filter { $0 == L10n.chatStatusCancelled }.count, 1, "\(infoMessages())")
        let order = messages.compactMap { message -> String? in
            if message.type == .user { return "prompt" }
            if message.type == .info, message.text == L10n.chatStatusCancelled { return "cancelled" }
            if message.type == .assistant { return message.text }
            return nil
        }
        XCTAssertEqual(order, ["prompt", "cancelled", "Tarde"])
        assertNothingTyped()
    }

    // MARK: Background turns

    private var isBackgroundTurn: Bool { state.sessions[sessionId]?.isBackgroundTurn == true }

    /// A turn the engine opened is marked in `AppState`, working
    /// or compacting, and no cancel sends `session.cancel` or adds the «cancelled» line.
    func testABackgroundTurnIsMarkedAndNoCancelReachesTheEngine() async throws {
        _ = try await openSession()
        var rev: Int64 = 1
        for activity in [SessionActivity.working, .compacting] {
            rev += 1
            deliver(wireSession(rev: rev, activity: activity, origin: .background), seq: UInt64(rev))
            try await waitUntil(3, "the background turn shows while \(activity)") { isBackgroundTurn }
            try await waitUntil(3, "the session is processing") { state.sessions[sessionId]?.isProcessing == true }
            XCTAssertEqual(state.sessions[sessionId]?.isStoppableTurn, false, "no stop button while \(activity)")
            XCTAssertEqual(state.observedSession(for: sessionId).isBackgroundTurn, true, "what the chat and the bar read")

            dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
            dispatcher.onCancelExecution?(sessionId)
            try await Task.sleep(for: .milliseconds(100))
            XCTAssertTrue(sentRPCs(RPCMethods.SessionCancel.name).isEmpty, "\(activity)")
            XCTAssertFalse(infoMessages().contains(L10n.chatStatusCancelled), "\(infoMessages())")
            XCTAssertEqual(state.sessions[sessionId]?.isProcessing, true, "the turn goes on")

            rev += 1
            deliver(wireSession(rev: rev), seq: UInt64(rev))
            try await waitUntil(3, "the background turn ended") { !isBackgroundTurn }
            try await waitUntil(3, "the session is idle") { state.sessions[sessionId]?.isProcessing == false }
        }
        assertNothingTyped()
    }

    /// A prompt of this app makes the turn the user's at once,
    /// and stays so when the engine says `user`; a turn follows the engine's origin in its middle.
    func testAPromptMakesABackgroundTurnTheUsersAndCancelWorksAgain() async throws {
        _ = try await openSession()
        deliver(wireSession(rev: 2, activity: .working, origin: .background), seq: 2)
        try await waitUntil(3, "the background turn shows") { isBackgroundTurn }

        sendPrompt("hola", isVoice: false)
        XCTAssertFalse(isBackgroundTurn, "at once, before the engine says so")
        XCTAssertEqual(state.sessions[sessionId]?.isThinking, true)
        _ = try await waitForSentRPCs(RPCMethods.SessionSend.name, count: 1)
        deliver(wireSession(rev: 3, activity: .working, origin: .user), seq: 3)
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertFalse(isBackgroundTurn)
        XCTAssertEqual(state.sessions[sessionId]?.isStoppableTurn, true)

        dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
        _ = try await waitForSentRPCs(RPCMethods.SessionCancel.name, count: 1)

        // In the middle of a turn: to background (a peer's message), and back to the user.
        deliver(wireSession(rev: 4, activity: .working, origin: .user), seq: 4)
        deliver(wireSession(rev: 5, activity: .working, origin: .background), seq: 5)
        try await waitUntil(3, "the turn became background") { isBackgroundTurn }
        deliver(wireSession(rev: 6, activity: .working, origin: .user), seq: 6)
        try await waitUntil(3, "the turn became the user's") { !isBackgroundTurn }
    }

    /// Edge case: the Mac opens a session that already is in a background turn.
    func testASessionOpenedInABackgroundTurnShowsItFromTheStart() async throws {
        script.sessions = [wireSession(rev: 1, activity: .working, origin: .background)]
        _ = try await openSession()
        try await waitUntil(3, "the background turn shows") { isBackgroundTurn }
        dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(sentRPCs(RPCMethods.SessionCancel.name).isEmpty)
    }

    /// A prompt the agent had already read keeps its two ticks on a cancel.
    func testADeliveredPromptKeepsItsTicksOnACancel() async throws {
        let (_, provider) = try await openSession()
        let messageId = try XCTUnwrap(provider.sendPrompt("hola", to: sessionId, isVoice: false))

        let itemId = try await waitForSentRPCs(RPCMethods.SessionSend.name, count: 1)[0]
            .params(RPCMethods.SessionSend.self).messageID
        engine.current?.deliver(Frame(ChatUpsert(item: ChatItem(
            id: itemId, sessionID: engineId, rev: 2, ts: 1, kind: .user,
            user: ChatUser(text: "hola", voice: false, delivery: .delivered))), seq: 1))
        try await waitUntil(3, "the prompt is delivered") {
            state.sessions[sessionId]?.messages.first { $0.id == messageId }?.status == .delivered
        }
        dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
        engine.current?.deliver(Frame(ChatUpsert(item: ChatItem(
            id: "st-cancel", sessionID: engineId, rev: 1, ts: 2, kind: .status,
            status: ChatStatus(code: .cancelled))), seq: 2))
        try await waitUntil(3, "the cancel line shows") { infoMessages().contains(L10n.chatStatusCancelled) }
        XCTAssertEqual(state.sessions[sessionId]?.messages.first { $0.id == messageId }?.status, .delivered)
        XCTAssertEqual(infoMessages(), [L10n.chatStatusCancelled])
    }

    /// «Reintentar» of a prompt not sent: it goes again under the same message id, and leaves «No
    /// enviado»; a prompt that is not «No enviado» does not go again.
    func testRetryingAPromptNotSentSendsItAgainUnderItsId() async throws {
        let (_, provider) = try await openSession()
        script.failures = [RPCMethods.SessionSend.name: .internal]
        let messageId = try XCTUnwrap(provider.sendPrompt("hola", to: sessionId, isVoice: false))
        func status() -> MessageStatus? { state.sessions[sessionId]?.messages.first { $0.id == messageId }?.status }

        try await waitUntil(3, "the prompt is not sent") { status() == .failed }
        XCTAssertEqual(ThreadDeliveryMark(status() ?? .sent)?.retryTitle, L10n.retry)

        script.failures = [:]
        dispatcher.dispatch(.retryPrompt(sessionId: sessionId, messageId: messageId))
        let sent = try await waitForSentRPCs(RPCMethods.SessionSend.name, count: 2)
        // The wire writes the app's id in lower case, the same both times.
        XCTAssertEqual(try sent.map { try $0.params(RPCMethods.SessionSend.self).messageID.lowercased() },
                       [messageId.lowercased(), messageId.lowercased()])
        XCTAssertEqual(try sent[1].params(RPCMethods.SessionSend.self).text, "hola")
        XCTAssertNotEqual(status(), .failed)

        dispatcher.dispatch(.retryPrompt(sessionId: sessionId, messageId: messageId))
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(sentRPCs(RPCMethods.SessionSend.name).count, 2)
        assertNothingTyped()
    }

    func testSessionsOfTheAppAreNotTheEngines() async throws {
        _ = try await openSession()
        let other = UUID()
        XCTAssertNil(manager.engineHost?.list?.feed(for: other))
        dispatcher.dispatch(.sendPrompt(sessionId: other, text: "hola", isVoice: false))
        dispatcher.onRespondPermission?(other, true, false)
        dispatcher.onAnswerAskUserQuestion?(other, 0, 0)
        dispatcher.onCancelExecution?(other)
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertTrue(sentRPCs(RPCMethods.SessionSend.name).isEmpty)
        XCTAssertTrue(sentRPCs(RPCMethods.SessionCancel.name).isEmpty)
    }

    // MARK: Failures (edge cases)

    func testTypedAndDictatedPromptsDuringCloseEndTheWait() async throws {
        let (session, _) = try await openSession()
        state.updateSession(session.id) { $0.isClosing = true }
        var rejected: [UUID] = []
        let token = dispatcher.eventPublisher.sink { event in
            if case .promptNotSent = event.type, let id = event.sessionId { rejected.append(id) }
        }
        defer { token.cancel() }
        for voice in [false, true] {
            state.updateSession(sessionId) { $0.isProcessing = true }
            chat.showThinking(sessionId: sessionId)
            sendPrompt("hola", isVoice: voice)
            XCTAssertEqual(state.sessions[sessionId]?.isThinking, false)
            XCTAssertEqual(state.sessions[sessionId]?.isProcessing, false)
        }
        XCTAssertEqual(infoMessages(), Array(repeating: L10n.engineActionSessionNotRunning, count: 2))
        XCTAssertEqual(rejected, [sessionId, sessionId])
        XCTAssertTrue(sentRPCs(RPCMethods.SessionSend.name).isEmpty)
    }

    func testTypedAndDictatedPromptsAfterCloseStayWithTheirOrigin() async throws {
        let (session, _) = try await openSession()
        let config = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == sessionId })
        manager.finalizeSessionClose(session)
        let other = UUID()
        state.upsertSession(SessionSnapshot(id: other))
        state.activeSessionId = other
        state.updateSession(other) { $0.isProcessing = true }
        var rejected: [UUID] = []
        let token = dispatcher.eventPublisher.sink { event in
            if case .promptNotSent = event.type, let id = event.sessionId { rejected.append(id) }
        }
        defer { token.cancel() }
        XCTAssertNil(manager.sendLocalPrompt("typed", to: sessionId, isVoice: false))
        XCTAssertNil(manager.sendLocalPrompt("dictated", to: sessionId, isVoice: true))
        XCTAssertNil(state.sessions[sessionId])
        XCTAssertEqual(rejected, [sessionId, sessionId])
        XCTAssertEqual(state.sessions[other]?.isProcessing, true)
        let notices = state.messages(for: other)
        XCTAssertEqual(notices.count, 2)
        XCTAssertTrue(notices.allSatisfy { $0.type == .info && $0.text.contains(config.name) &&
            $0.text.contains(L10n.engineActionSessionNotRunning) })
        manager.launchSession(config)
        XCTAssertEqual(state.messages(for: sessionId).filter { $0.status == .failed }.map(\.text), ["typed", "dictated"])
        XCTAssertTrue(sentRPCs(RPCMethods.SessionSend.name).isEmpty)
    }

    func testLateSpeechWithoutAnotherChatShowsTheFailureOnReopen() async throws {
        let (session, _) = try await openSession()
        let config = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == sessionId })
        manager.finalizeSessionClose(session)
        XCTAssertNil(manager.selection.activeSessionId)
        XCTAssertNil(manager.sendLocalPrompt("late", to: sessionId, isVoice: true))
        manager.launchSession(config)
        let messages = state.messages(for: sessionId)
        XCTAssertEqual(messages.filter { $0.status == .failed }.map(\.text), ["late"])
        XCTAssertTrue(messages.contains { $0.type == .info && $0.text == L10n.engineActionSessionNotRunning })
        XCTAssertTrue(sentRPCs(RPCMethods.SessionSend.name).isEmpty)
    }

    func testActionsDuringCloseReportFailureAndOnlyRetryEndsAWait() async throws {
        let (session, _) = try await openSession()
        state.updateSession(session.id) { $0.isClosing = true }
        state.appendMessage(ChatMessage(id: "retry", text: "hola", type: .user, status: .failed), for: sessionId)
        var rejected: [String] = []
        let token = dispatcher.eventPublisher.sink { event in
            if case .promptNotSent(let id) = event.type { rejected.append(id) }
        }
        defer { token.cancel() }
        dispatcher.onRespondPermission?(sessionId, true, false)
        dispatcher.onAnswerAskUserQuestion?(sessionId, 0, 0)
        dispatcher.onCancelExecution?(sessionId)
        dispatcher.dispatch(.retryPrompt(sessionId: sessionId, messageId: "retry"))
        XCTAssertEqual(infoMessages(), Array(repeating: L10n.engineActionSessionNotRunning, count: 4))
        XCTAssertEqual(rejected, ["retry"])
        XCTAssertTrue(sentRPCs(RPCMethods.SessionSend.name).isEmpty)
    }

    func testAPromptToAStoppedSessionSaysSoAndEndsTheTurn() async throws {
        _ = try await openSession()
        try await Task.sleep(for: .milliseconds(50))
        // The engine answers `conflict` (ErrNotRunning) to a prompt for a session that does not run.
        script.failures = [RPCMethods.SessionSend.name: .conflict]
        sendPrompt("hola", isVoice: false)
        _ = try await waitForSentRPCs(RPCMethods.SessionSend.name, count: 1)
        try await waitUntil(3, "the chat says the session is not running") {
            infoMessages() == [L10n.engineActionSessionNotRunning]
        }
        try await waitUntil(3, "the turn ends") { state.sessions[sessionId]?.isProcessing == false }
        assertNothingTyped()
    }

    func testAnActionWithoutTheEngineSaysSo() async throws {
        _ = try await openSession()
        try await Task.sleep(for: .milliseconds(50))
        await client.disconnect()
        try await waitUntil(3, "offline") { manager.engineHost?.feed?.isAuthenticated == false }
        sendPrompt("hola", isVoice: false)
        XCTAssertEqual(state.messages(for: sessionId).last?.status, .queued)
        try await waitUntil(3, "the turn ends") { state.sessions[sessionId]?.isProcessing == false }

        dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
        try await waitUntil(3, "cancel reports offline") { infoMessages() == [L10n.engineActionNotConnected] }
        XCTAssertTrue(sentRPCs(RPCMethods.SessionSend.name).isEmpty)
        assertNothingTyped()
    }

    func testAnAnswerThatDoesNotLandOpensTheCardAgain() async throws {
        _ = try await openSession()
        let permission = PendingPermission(requestID: "r-tu-1", toolUseID: "tu-1", tool: "Bash", message: Self.permissionText, allowAlways: false)
        deliver(wireSession(rev: 2, activity: .waitingPermission, pending: permission), seq: 1)
        try await waitUntil(3, "the card opens") { state.sessions[sessionId]?.isWaitingPermission == true }

        // The pending prompt changed under the answer: a conflict, no message, and the card shows
        // what the engine holds until its next session.patch.
        script.failures = [RPCMethods.PermissionAnswer.name: .conflict]
        dispatcher.pressPermission(in: sessionId, granted: true, always: false)
        XCTAssertNotEqual(state.sessions[sessionId]?.isWaitingPermission, true, "the card closes on answering")
        _ = try await waitForSentRPCs(RPCMethods.PermissionAnswer.name, count: 1)
        try await waitUntil(3, "the card opens again") { state.sessions[sessionId]?.isWaitingPermission == true }
        XCTAssertEqual(state.sessions[sessionId]?.pendingPermissionToolUseId, "tu-1")
        XCTAssertTrue(infoMessages().isEmpty, "a conflict is not the user's to fix")

        // The engine resolves it: the card goes.
        deliver(wireSession(rev: 3, activity: .working), seq: 2)
        try await waitUntil(3, "the card closes") { state.sessions[sessionId]?.isWaitingPermission == false }

        // Without the engine, the answer says so and the card stays for when it is back.
        deliver(wireSession(rev: 4, activity: .waitingPermission, pending: question(toolUseID: "q-1")), seq: 3)
        try await waitUntil(3, "the question opens") { state.sessions[sessionId]?.pendingAskUserQuestion != nil }
        script.failures = [:]
        await client.disconnect()
        dispatcher.pressQuestionOption(1, in: sessionId)
        try await waitUntil(3, "the failed answer reports offline") {
            infoMessages() == [L10n.engineActionNotConnected]
        }
        try await waitUntil(3, "the question goes back to the engine's part") {
            state.sessions[sessionId]?.pendingAskUserQuestion?.currentIndex == 0
        }
        XCTAssertEqual(state.sessions[sessionId]?.isWaitingPermission, true)
        assertNothingTyped()
    }

    /// Voice on in the session, over an engine that refuses its answers. What it reads goes to the mock.
    private func voiceOn(asking pending: PendingPermission) async throws -> (VoiceConversationController, MockTTSService) {
        _ = try await openSession()
        let tts = MockTTSService()
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        let voice = try XCTUnwrap(dispatcher.voiceFSMAdapter?.controller(for: sessionId))
        for event in [.userActivatedVoice, .servicesReady, .readyToneCompleted] as [VoiceConversationEvent] { voice.send(event) }
        deliver(wireSession(rev: 2, activity: .waitingPermission, pending: pending), seq: 1)
        try await waitUntil(3, "it is read") { tts.spokenTexts.count == 1 }
        script.failures = [RPCMethods.PermissionAnswer.name: .internal, RPCMethods.QuestionAnswer.name: .internal]
        for event in [.ttsFinishedSpeaking, .readyToneCompleted] as [VoiceConversationEvent] { voice.send(event) }
        return (voice, tts)
    }

    private func say(_ text: String, to voice: VoiceConversationController) {
        for event in [.speechStarted, .speechEnded(audioSamples: []),
                      .transcriptionCompleted(text: text)] as [VoiceConversationEvent] { voice.send(event) }
    }

    func testAPermissionAnsweredByVoiceOrTouchThatDoesNotLandIsAskedAgain() async throws {
        let permission = PendingPermission(requestID: "r-1", toolUseID: "tu-1", tool: "Bash", message: Self.permissionText, allowAlways: false)
        let (voice, tts) = try await voiceOn(asking: permission)
        say("sí", to: voice)
        _ = try await waitForSentRPCs(RPCMethods.PermissionAnswer.name, count: 1)
        try await waitUntil(3, "it is read again") { tts.spokenTexts.count == 2 }
        dispatcher.pressPermission(in: sessionId, granted: true, always: false)
        _ = try await waitForSentRPCs(RPCMethods.PermissionAnswer.name, count: 2)
        try await waitUntil(3, "and again") { tts.spokenTexts.count == 3 }
        XCTAssertEqual(Set(tts.spokenTexts).count, 1)
        XCTAssertEqual(state.sessions[sessionId]?.pendingPermissionRequestId, "r-1")
    }

    func testAPartAnsweredByVoiceThatDoesNotLandIsAskedAgain() async throws {
        let (voice, tts) = try await voiceOn(asking: question(toolUseID: "q-1"))
        let first = try XCTUnwrap(tts.spokenTexts.first)
        say("no", to: voice)
        _ = try await waitForSentRPCs(RPCMethods.QuestionAnswer.name, count: 1)
        XCTAssertEqual(tts.spokenTexts.count, 2, "the second part")
        try await waitUntil(3, "voice goes back to the first") { voice.context.pendingQuestionPart == 0 }
        XCTAssertEqual(state.sessions[sessionId]?.pendingAskUserQuestion?.currentIndex, 0)
        XCTAssertFalse(tts.isSpeaking, "the second one is cut")
        voice.send(.ttsFinishedSpeaking)
        XCTAssertEqual(tts.spokenTexts.count, 3)
        XCTAssertEqual(tts.spokenTexts.last, first)
    }

    func testFailureTexts() {
        let conflict = EngineRPCError.engine(RPCError(code: .conflict, message: "x"))
        XCTAssertEqual(EngineActionKind.message(for: conflict, kind: .prompt), L10n.engineActionSessionNotRunning)
        XCTAssertEqual(EngineActionKind.message(for: conflict, kind: .cancel), L10n.engineActionSessionNotRunning)
        XCTAssertNil(EngineActionKind.message(for: conflict, kind: .permission))
        XCTAssertNil(EngineActionKind.message(for: conflict, kind: .question))
        XCTAssertEqual(EngineActionKind.message(for: EngineRPCError.timedOut, kind: .permission), L10n.engineActionNotConnected)
        let invalid = EngineRPCError.engine(RPCError(code: .invalidParams, message: "bad index"))
        XCTAssertEqual(EngineActionKind.message(for: invalid, kind: .question), L10n.engineActionFailed(reason: "bad index"))
        XCTAssertNil(EngineActionKind.message(for: invalid, kind: .prompt), "the engine's error item says it")
        // Both languages have the texts.
        for lang in ["es", "en"] {
            let bundle = try? XCTUnwrap(Bundle(for: MacOpenPanels.self).path(forResource: lang, ofType: "lproj").flatMap(Bundle.init(path:)))
            for key in ["engine_action_not_connected", "engine_action_session_not_running", "engine_action_failed"] {
                let text = bundle?.localizedString(forKey: key, value: "<missing>", table: nil)
                XCTAssertNotEqual(text, "<missing>", "\(lang): \(key)")
            }
        }
    }

    // MARK: Reconnection

    /// A command the engine clipped is asked for whole under its item's id, and its row takes the
    /// whole input while keeping what moved on meanwhile.
    func testAClippedCallTakesItsWholeInput() async throws {
        _ = try await openSession()
        func call(_ command: String, clipped: Bool, state: ChatToolState) -> ChatItem {
            ChatItem(id: "item-1", sessionID: engineId, rev: state == .running ? 1 : 2, ts: 0, kind: .tool,
                     tool: ChatTool(toolUseID: "tu-1", name: "Bash", input: ["command": .string(command)],
                                    inputTruncated: clipped ? true : nil, state: state, kind: .execute))
        }
        engine.current?.deliver(Frame(ChatUpsert(item: call("cat <<EOF…", clipped: true, state: .running)), seq: 1))
        engine.current?.deliver(Frame(ChatUpsert(item: call("cat <<EOF…", clipped: true, state: .succeeded)), seq: 2))
        func row() -> ChatMessage? { state.sessions[sessionId]?.messages.first { $0.id == "tu-1" } }
        try await waitUntil(3, "the call shows finished") { row()?.isComplete == true }
        XCTAssertEqual(row()?.clippedItem, "item-1")
        XCTAssertEqual(row().map { ChatThreadStep.tool(ChatThreadToolStep(call: $0, permission: nil, opensByDefault: false)).clippedItems }, ["item-1"])

        script.whole = call("cat <<EOF\nuno\nEOF", clipped: false, state: .running)
        try await state.observedSession(for: sessionId).loadWholeItem?("item-1")
        XCTAssertEqual(row()?.toolThread?.subject, "cat <<EOF\nuno\nEOF")
        XCTAssertEqual(row()?.isComplete, true)
        XCTAssertNil(row()?.clippedItem)
        XCTAssertEqual(sentRPCs(RPCMethods.ChatItem.name).count, 1)
    }

    func testAResyncThatRepeatsEventsRepeatsNothingInTheApp() async throws {
        _ = try await openSession()
        try await waitUntil(3, "the terminal subscribes") { !sentRPCs(RPCMethods.TerminalSubscribe.name).isEmpty }
        let permission = PendingPermission(requestID: "r-tu-1", toolUseID: "tu-1", tool: "Bash", message: Self.permissionText, allowAlways: false)
        let waiting = wireSession(rev: 2, activity: .waitingPermission, pending: permission)
        let answer = ChatItem(id: "a-1", sessionID: engineId, rev: 1, ts: 0, kind: .assistant,
                              assistant: ChatAssistant(text: "Recibido: hola"))
        // The answer of a turn, then a permission prompt of the next.
        engine.current?.deliver(Frame(ChatUpsert(item: answer), seq: 1))
        try await waitUntil(3, "the answer shows") {
            state.sessions[sessionId]?.messages.contains { $0.text == "Recibido: hola" } == true
        }
        deliver(waiting, seq: 2)
        try await waitUntil(3, "the card shows") { state.sessions[sessionId]?.isWaitingPermission == true }
        let messagesBefore = state.sessions[sessionId]?.messages.count ?? 0

        // The same engine: the client resyncs, and the replay repeats what the app already has.
        let first = engine.current
        engine.welcome = FakeEngine.makeWelcome(lastSeq: 4)
        engine.resyncResponder = { _ in
            [Frame(ChatUpsert(item: answer), seq: 3),
             Frame(SessionUpsert(session: waiting), seq: 4),
             Frame(ResyncComplete(lastSeq: 4, replayed: 2, gap: false))]
        }
        first?.cut()
        try await waitUntil(3, "a new connection") { engine.transports.count >= 2 && engine.current !== first }
        let second = engine.current
        try await waitUntil(3, "chat.watch again") { !sentRPCs(RPCMethods.ChatWatch.name, on: second).isEmpty }
        try await waitUntil(3, "terminal.subscribe again") { !sentRPCs(RPCMethods.TerminalSubscribe.name, on: second).isEmpty }
        try await Task.sleep(for: .milliseconds(100))

        XCTAssertEqual(state.sessions[sessionId]?.messages.count ?? 0, messagesBefore, "no line repeated in the chat")
        XCTAssertEqual(sentRPCs(RPCMethods.ChatWatch.name, on: second).count, 1, "one chat.watch per connection")
        XCTAssertTrue(sentRPCs(RPCMethods.ChatHistory.name, on: second).isEmpty, "nothing was lost: no catch-up")
        XCTAssertEqual(state.sessions[sessionId]?.queuedPermissions.count, 0, "no card repeated")
        XCTAssertEqual(state.sessions[sessionId]?.isWaitingPermission, true)

        // And the card still answers.
        dispatcher.pressPermission(in: sessionId, granted: true, always: false)
        let allow = try await waitForSentRPCs(RPCMethods.PermissionAnswer.name, count: 1)[0].params(RPCMethods.PermissionAnswer.self)
        XCTAssertEqual(allow.decision, .allow)
        assertNothingTyped()
    }

    func testAfterTheEngineRestartsTheProvidersLoadWatchAndSubscribeAgain() async throws {
        let (_, provider) = try await openSession()
        try await waitUntil(3, "the terminal subscribes") { !sentRPCs(RPCMethods.TerminalSubscribe.name).isEmpty }
        deliver(wireSession(rev: 2, activity: .working), seq: 1)
        try await waitUntil(3, "the turn shows") { state.sessions[sessionId]?.isProcessing == true }
        let messagesBefore = state.sessions[sessionId]?.messages.count ?? 0

        // The engine restarts: a new boot_id, the same session, its revisions numbered again.
        let first = engine.current
        script.sessions = [wireSession(rev: 1, activity: .working)]
        // The restarted engine's history of the chat: what the app shows of it.
        script.history = [ChatItem(id: "st-start", sessionID: engineId, rev: 1, ts: 0, kind: .status,
                                   status: ChatStatus(code: .sessionStarted, text: "startup"))]
        engine.welcome = FakeEngine.makeWelcome(bootID: "boot-2")
        first?.cut()
        try await waitUntil(3, "a new connection") { engine.transports.count >= 2 && engine.current !== first }
        let second = engine.current
        try await waitUntil(3, "session.list again") { !sentRPCs(RPCMethods.SessionList.name, on: second).isEmpty }
        try await waitUntil(3, "chat.watch again") { !sentRPCs(RPCMethods.ChatWatch.name, on: second).isEmpty }
        try await waitUntil(3, "terminal.subscribe again") { !sentRPCs(RPCMethods.TerminalSubscribe.name, on: second).isEmpty }
        try await Task.sleep(for: .milliseconds(100))

        // Same session, same state: nothing repeated in the app.
        XCTAssertEqual(state.sessions[sessionId]?.isProcessing, true)
        XCTAssertEqual(state.sessions[sessionId]?.messages.count ?? 0, messagesBefore, "no line repeated in the chat")
        XCTAssertEqual(manager.mounted.map(\.id), [sessionId])
        XCTAssertEqual(provider.session(sessionId)?.rev, 1)

        // The turn ends and a later prompt works.
        engine.current?.deliver(Frame(SessionPatch(sessionID: engineId, rev: 2, changes: SessionChanges(activity: .idle)), seq: 1))
        try await waitUntil(3, "the turn ends") { state.sessions[sessionId]?.isProcessing == false }
        sendPrompt("otra", isVoice: false)
        try await waitUntil(3, "session.send on the new connection") { !sentRPCs(RPCMethods.SessionSend.name, on: second).isEmpty }
        XCTAssertTrue(infoMessages().isEmpty, "\(infoMessages())")
        assertNothingTyped()
    }

    // MARK: The chat catches up on the Mac

    private func assistant(_ id: String, _ text: String, rev: Int64 = 1) -> ChatItem {
        ChatItem(id: id, sessionID: engineId, rev: rev, ts: 0, kind: .assistant, assistant: ChatAssistant(text: text))
    }

    private func chatTexts(_ type: KoeCode.MessageType) -> [String] {
        (state.sessions[sessionId]?.messages ?? []).filter { $0.type == type }.map(\.text)
    }

    private func after(_ rpc: RPC) -> String? {
        if case .string(let value)? = rpc.params?["after"] { return value }
        return nil
    }

    /// Cuts the connection; the next one answers its resync with `gap`.
    private func reconnect(gap: Bool) async throws -> EngineTransportDouble {
        engine.resyncResponder = { resync in [Frame(ResyncComplete(lastSeq: resync.lastSeq, replayed: 0, gap: gap))] }
        let first = engine.current
        first?.cut()
        try await waitUntil(3, "a new connection") { engine.current !== first && engine.current != nil }
        let next = try XCTUnwrap(engine.current)
        try await waitUntil(3, "chat.watch again") { !sentRPCs(RPCMethods.ChatWatch.name, on: next).isEmpty }
        return next
    }

    /// A gap loses chat items no event brings back. The open chat asks
    /// `chat.history` for them (the newest page while it has no cursor, then `after` it, page
    /// by page), shows each once and changes in its place the one that changed; none of it is
    /// read aloud or moves the session's state.
    func testAGapBringsTheChatItemsThatWereNotResentOnce() async throws {
        let tts = MockTTSService()
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        let (_, provider) = try await openSession()
        let messageId = try XCTUnwrap(provider.sendPrompt("hola", to: sessionId, isVoice: false))

        let itemId = try await waitForSentRPCs(RPCMethods.SessionSend.name, count: 1)[0]
            .params(RPCMethods.SessionSend.self).messageID
        let prompt = ChatItem(id: itemId, sessionID: engineId, rev: 1, ts: 0, kind: .user,
                              user: ChatUser(text: "hola", voice: false, delivery: .received))
        engine.current?.deliver(Frame(ChatUpsert(item: prompt), seq: 1))
        engine.current?.deliver(Frame(ChatUpsert(item: assistant("a-1", "Recibido: hola")), seq: 2))
        try await waitUntil(3, "the answer shows") { chatTexts(.assistant) == ["Recibido: hola"] }
        // The turn goes on in the engine across the gap.
        deliver(wireSession(rev: 2, activity: .working), seq: 3)
        try await waitUntil(3, "the turn shows") { state.sessions[sessionId]?.isProcessing == true }

        // What the engine holds after the gap: the prompt delivered, a cancel line and an answer.
        var delivered = prompt
        delivered.rev = 2
        delivered.user = ChatUser(text: "hola", voice: false, delivery: .delivered)
        script.history = [prompt, assistant("a-1", "Recibido: hola"), delivered,
                          ChatItem(id: "st-cancel", sessionID: engineId, rev: 1, ts: 0, kind: .status,
                                   status: ChatStatus(code: .cancelled)),
                          assistant("a-2", "Del hueco")]
        tts.speakCalled = nil
        let processingBefore = state.sessions[sessionId]?.isProcessing
        let second = try await reconnect(gap: true)
        try await waitUntil(3, "the missed answer shows") { chatTexts(.assistant).contains("Del hueco") }
        try await Task.sleep(for: .milliseconds(100))

        let watches = sentRPCs(RPCMethods.ChatWatch.name, on: second)
        XCTAssertEqual(watches.count, 1, "one chat.watch on the connection")
        XCTAssertEqual(watches.first?.params?["all"], .bool(true))
        let firstCatchUp = sentRPCs(RPCMethods.ChatHistory.name, on: second)
        XCTAssertEqual(firstCatchUp.count, 1)
        XCTAssertEqual(firstCatchUp.first?.params?["session_id"], .string(engineId))
        XCTAssertNil(after(try XCTUnwrap(firstCatchUp.first)), "no cursor yet: the newest page")
        XCTAssertEqual(chatTexts(.assistant), ["Recibido: hola", "Del hueco"], "each once, in order")
        XCTAssertEqual(chatTexts(.user), ["hola"])
        let shownPrompt = state.sessions[sessionId]?.messages.first { $0.type == .user }
        XCTAssertEqual(shownPrompt?.id, messageId, "under the app's id, in its place")
        XCTAssertEqual(shownPrompt?.status, .delivered)
        XCTAssertEqual(infoMessages(), [L10n.chatStatusCancelled], "the line shows, once")
        XCTAssertNil(tts.speakCalled, "a catch-up is not read aloud")
        XCTAssertEqual(state.sessions[sessionId]?.isProcessing, processingBefore, "the state is the session's")
        XCTAssertFalse(provider.needsChatCatchUp(sessionId))

        // A live repeat of what the catch-up brought repeats nothing.
        engine.current?.deliver(Frame(ChatUpsert(item: assistant("a-2", "Del hueco")), seq: 1))

        // Another gap: from the cursor, page by page.
        script.history += [assistant("a-3", "tres"), assistant("a-4", "cuatro")]
        script.pageSize = 1
        let third = try await reconnect(gap: true)
        try await waitUntil(3, "the second gap's answers show") { chatTexts(.assistant).count == 4 }
        try await Task.sleep(for: .milliseconds(100))
        let pages = sentRPCs(RPCMethods.ChatHistory.name, on: third)
        XCTAssertEqual(pages.map(after), ["5", "6"], "after the cursor it held, while has_more")
        XCTAssertEqual(chatTexts(.assistant), ["Recibido: hola", "Del hueco", "tres", "cuatro"])
        XCTAssertEqual(sentRPCs(RPCMethods.ChatWatch.name, on: third).count, 1)
        assertNothingTyped()
    }

    /// After the engine restarts (another `boot_id`) the open chat is the engine's
    /// history, nothing twice, plus the prompts of the Mac the engine does not hold yet.
    func testAfterTheEngineRestartsTheChatIsItsHistoryPlusTheUnconfirmedPrompts() async throws {
        let tts = MockTTSService()
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        let (_, provider) = try await openSession()
        engine.current?.deliver(Frame(ChatUpsert(item: assistant("a-1", "Recibido: hola", rev: 3)), seq: 1))
        try await waitUntil(3, "the answer shows") { chatTexts(.assistant) == ["Recibido: hola"] }
        state.appendMessageBeforeThinking(ChatMessage(id: "pendiente", text: "sin confirmar", type: .user, status: .sending),
                                          for: sessionId)

        // The restarted engine numbers revisions again, and has an answer the Mac never saw.
        script.sessions = [wireSession(rev: 1)]
        script.history = [assistant("a-1", "Recibido: hola"), assistant("a-2", "Nueva")]
        engine.welcome = FakeEngine.makeWelcome(bootID: "boot-2")
        tts.speakCalled = nil
        let first = engine.current
        first?.cut()
        try await waitUntil(3, "a new connection") { engine.current !== first && engine.current != nil }
        let second = try XCTUnwrap(engine.current)
        try await waitUntil(3, "the chat is the history") { chatTexts(.assistant) == ["Recibido: hola", "Nueva"] }
        try await Task.sleep(for: .milliseconds(100))

        let asked = sentRPCs(RPCMethods.ChatHistory.name, on: second)
        XCTAssertEqual(asked.count, 1)
        XCTAssertNil(after(try XCTUnwrap(asked.first)), "another run: its newest page")
        let shown = (state.sessions[sessionId]?.messages ?? []).filter { $0.type != .thinking }
        XCTAssertEqual(shown.map(\.text), ["Recibido: hola", "Nueva", "sin confirmar"])
        XCTAssertEqual(shown.last?.status, .sending)
        XCTAssertNil(tts.speakCalled, "a catch-up is not read aloud")
        XCTAssertEqual(state.sessions[sessionId]?.isProcessing, false)
        XCTAssertEqual(sentRPCs(RPCMethods.ChatWatch.name, on: second).count, 1)
        XCTAssertFalse(provider.needsChatCatchUp(sessionId))

        // The new run's live items: a repeat shows nothing, a new one shows once.
        engine.current?.deliver(Frame(ChatUpsert(item: assistant("a-2", "Nueva")), seq: 1))
        engine.current?.deliver(Frame(ChatUpsert(item: assistant("a-3", "En vivo")), seq: 2))
        try await waitUntil(3, "the live answer shows") { chatTexts(.assistant).contains("En vivo") }
        XCTAssertEqual(chatTexts(.assistant), ["Recibido: hola", "Nueva", "En vivo"])
    }

    /// A `chat.watch` or a catch-up that fails is tried again on the next connection or
    /// gap, and the chats then get what arrived meanwhile.
    func testAChatWatchOrACatchUpThatFailsIsTriedAgain() async throws {
        let (_, provider) = try await openSession()
        engine.current?.deliver(Frame(ChatUpsert(item: assistant("a-1", "Recibido: hola")), seq: 1))
        try await waitUntil(3, "the answer shows") { chatTexts(.assistant) == ["Recibido: hola"] }

        // A connection whose chat.watch fails: nothing is asked yet.
        script.history = [assistant("a-1", "Recibido: hola"), assistant("a-2", "Sin vigilar")]
        script.failures = [RPCMethods.ChatWatch.name: .unavailable]
        let second = try await reconnect(gap: false)
        try await waitUntil(3, "the host knows") { manager.engineHost?.feed?.chatWatchFailed == true }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(sentRPCs(RPCMethods.ChatWatch.name, on: second).count, 1)
        XCTAssertTrue(sentRPCs(RPCMethods.ChatHistory.name, on: second).isEmpty)

        // The next connection's watch goes through, but its catch-up fails: the chat stays pending.
        script.failures = [RPCMethods.ChatHistory.name: .unavailable]
        let third = try await reconnect(gap: false)
        try await waitUntil(3, "a catch-up is asked") { !sentRPCs(RPCMethods.ChatHistory.name, on: third).isEmpty }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(manager.engineHost?.feed?.chatWatchFailed, false)
        XCTAssertTrue(provider.needsChatCatchUp(sessionId))
        XCTAssertEqual(chatTexts(.assistant), ["Recibido: hola"])

        // And the one after that brings it, once.
        script.failures = [:]
        let fourth = try await reconnect(gap: false)
        try await waitUntil(3, "the missed answer shows") { chatTexts(.assistant).contains("Sin vigilar") }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(chatTexts(.assistant), ["Recibido: hola", "Sin vigilar"])
        XCTAssertEqual(sentRPCs(RPCMethods.ChatHistory.name, on: fourth).count, 1)
        XCTAssertEqual(sentRPCs(RPCMethods.ChatWatch.name, on: fourth).count, 1)
        XCTAssertFalse(provider.needsChatCatchUp(sessionId))
    }
}

extension MacOpenPanels {
    func connectTestActions(_ dispatcher: ActionDispatcher) {
        dispatcher.onSendPrompt = { [weak self] id, text, voice in
            self?.sendLocalPrompt(text, to: id, isVoice: voice)
        }
        dispatcher.onRespondPermission = { [weak self] id, granted, always in
            self?.engineHost?.list?.actionFeed(for: id)?.respondPermission(sessionId: id, granted: granted, always: always)
        }
        dispatcher.onAnswerAskUserQuestion = { [weak self] id, questionIndex, option in
            self?.engineHost?.list?.actionFeed(for: id)?.answerQuestion(sessionId: id, questionIndex: questionIndex, optionIndex: option)
        }
        dispatcher.onCancelExecution = { [weak self] id in self?.engineHost?.list?.actionFeed(for: id)?.cancel(sessionId: id) }
        dispatcher.onRetryPrompt = { [weak self] id, message in self?.engineHost?.list?.actionFeed(for: id, retry: message)?.retryPrompt(message, in: id) }
    }
}
