// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The chat of the session the iPhone shows and what the
/// user does on a session, through `HostConnection` over TCP + mutual TLS. The phone's side is
/// the app's own `AppState`, `ActionDispatcher` and chat handler, wired by
/// `HostConnection.attach(dispatcher:)`; every rpc it sends is in `rpcs`. The test's own calls
/// (another device) go through a client of their own.
extension IOSClientScenarios {
    // MARK: Prompt

    /// A prompt through `onTranscriptionReady` is one `session.send` with a
    /// `message_id`; the chat has it once (its `chat.upsert` does not double it) and the
    /// script's reply, and the session goes through «processing» back to idle.
    @MainActor
    func testAPromptIsOneSessionSendAndShowsOnce() async throws {
        let rig = try await phoneRig()
        let s = rig.sessionIds[0]
        try await rig.show(s)
        let mark = rig.events.count

        rig.dispatcher.onTranscriptionReady?("hola", false)
        let send = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(send.params["session_id"], .string(EngineID.wire(s)))
        XCTAssertEqual(send.params["text"], .string("hola"))
        guard case .string(let messageId)? = send.params["message_id"] else {
            return XCTFail("no message_id: \(send.params)")
        }
        XCTAssertNotNil(UUID(uuidString: messageId))
        try await rig.waitForReply("Received: hola", in: s)

        let prompts = rig.messages(s, .user).filter { $0.text == "hola" }
        XCTAssertEqual(prompts.count, 1, "the prompt once: \(rig.messages(s, .user))")
        XCTAssertEqual(prompts.first?.id, messageId, "shown under its message_id")
        try await waitUntil(5, "the prompt delivered") {
            rig.messages(s, .user).first { $0.id == messageId }?.status == .delivered
        }
        XCTAssertEqual(rig.messages(s, .assistant).filter { $0.text == "Received: hola" }.count, 1)
        let events = rig.events(since: mark, in: s)
        let started = events.firstIndex(of: .processingStarted)
        let finished = events.lastIndex(of: .processingFinished)
        XCTAssertNotNil(started, "processing: \(events)")
        XCTAssertNotNil(finished, "back to idle: \(events)")
        if let started, let finished { XCTAssertLessThan(started, finished) }
        XCTAssertEqual(rig.snapshot(s)?.isProcessing, false)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSend.name), 1)
    }

    // MARK: Permissions

    /// A permission the script asks for is pending in `AppState` with the text of
    /// `EngineText.display`; allow, deny and allow always are each one `permission.answer`
    /// with the pending tool use, and the card goes.
    @MainActor
    func testPermissionsAreOnePermissionAnswerEach() async throws {
        let script = SessionAgentScript(turns: [
            SessionAgentScript.permission("Bash", command: "ls", then: [SessionAgentScript.say("Listado"), SessionAgentScript.stop]),
            SessionAgentScript.permission("Bash", command: "rm -rf /tmp/x",
                                     then: [SessionAgentScript.say("no debería llegar"), SessionAgentScript.stop]),
            SessionAgentScript.permission("Bash", command: "pwd", always: true,
                                     then: [SessionAgentScript.say("Siempre"), SessionAgentScript.stop]),
            SessionAgentScript.echo,
        ])
        let rig = try await phoneRig(script: script)
        let s = rig.sessionIds[0]
        try await rig.show(s)

        let cases: [(prompt: String, granted: Bool, always: Bool, decision: String, reply: String?)] = [
            ("lista", true, false, "allow", "Listado"),
            ("borra", false, false, "deny", nil),
            ("dónde estoy", true, true, "allow_always", "Siempre"),
        ]
        for (index, step) in cases.enumerated() {
            rig.dispatcher.onTranscriptionReady?(step.prompt, false)
            let pending = try await rig.waitForCard(in: s)
            XCTAssertNil(pending.question)
            let snapshot = try XCTUnwrap(rig.snapshot(s))
            XCTAssertEqual(snapshot.pendingPermissionTool, "Bash")
            XCTAssertEqual(snapshot.pendingPermissionRequestId, pending.requestID)
            XCTAssertEqual(snapshot.pendingPermissionMessage, EngineText.display(pending.message))
            XCTAssertFalse(EngineText.display(pending.message).isEmpty)
            XCTAssertEqual(snapshot.pendingPermissionAllowAlways, pending.allowAlways)

            rig.dispatcher.pressPermission(in: s, granted: step.granted, always: step.always)
            let answer = try await rig.rpcs.waitForRPCs(RPCMethods.PermissionAnswer.name, count: index + 1, from: "the phone")[index]
            XCTAssertEqual(answer.params["decision"], .string(step.decision))
            XCTAssertEqual(answer.params["request_id"], .string(pending.requestID))
            XCTAssertEqual(answer.params["session_id"], .string(EngineID.wire(s)))
            if let reply = step.reply {
                try await rig.waitForReply(reply, in: s)
            } else {
                try await waitUntil(10, "the fake claude refused it") { rig.engine.fakeClaudeLog().contains("refused Bash") }
                try await rig.waitForIdle(s)
                XCTAssertFalse(rig.hasReply("no debería llegar", in: s))
            }
            XCTAssertEqual(rig.snapshot(s)?.isWaitingPermission, false, "the card went")
            XCTAssertNil(rig.snapshot(s)?.pendingPermissionTool)
        }
        XCTAssertEqual(rig.rpcs.count(RPCMethods.QuestionAnswer.name), 0)
        XCTAssertTrue(rig.failureLines(in: s).isEmpty, "\(rig.failureLines(in: s))")
    }

    // MARK: Question

    /// A question of two parts answered with the app's own callbacks
    /// (`onAnswerAskUserQuestion`, then the dispatcher's own `onRespondPermission` after the
    /// last part) is one `question.answer` per part (KoeWire answers a part at a time) and no
    /// `permission.answer`; the question goes from `AppState`.
    @MainActor
    func testAQuestionOfSeveralPartsIsAnsweredByParts() async throws {
        let rig = try await phoneRig(script: SessionAgentScript(turns: [SessionAgentScript.question(parts: 2), SessionAgentScript.echo]))
        let s = rig.sessionIds[0]
        try await rig.show(s)

        rig.dispatcher.onTranscriptionReady?("pregunta", false)
        try await waitUntil(15, "the question's card") {
            rig.snapshot(s)?.pendingAskUserQuestion != nil
        }
        let question = try XCTUnwrap(rig.snapshot(s)?.pendingAskUserQuestion)
        XCTAssertEqual(question.questions.count, 2)
        XCTAssertEqual(question.questions.first?.question, "¿Pregunta 1?")
        XCTAssertEqual(question.currentIndex, 0)

        rig.dispatcher.pressQuestionOption(1, in: s)
        try await waitUntil(10, "the engine and the card at the second part") {
            let engine = try await rig.other.engineSession(EngineID.wire(s))
            return engine?.pendingPermission?.question?.currentIndex == 1
                && rig.snapshot(s)?.pendingAskUserQuestion?.currentIndex == 1
        }
        XCTAssertEqual(rig.snapshot(s)?.isWaitingPermission, true, "the question stays open")
        rig.dispatcher.pressQuestionOption(0, in: s)

        let answers = try await rig.rpcs.waitForRPCs(RPCMethods.QuestionAnswer.name, count: 2, from: "the phone")
        XCTAssertEqual(answers.map { $0.params["question_index"] }, [.int(0), .int(1)])
        XCTAssertEqual(answers.map { $0.params["option_index"] }, [.int(1), .int(0)])
        try await rig.waitForReply("Elegiste 2,1", in: s)
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PermissionAnswer.name), 0, "no allow after the last part")
        XCTAssertNil(rig.snapshot(s)?.pendingAskUserQuestion, "the question went")
        XCTAssertEqual(rig.snapshot(s)?.isWaitingPermission, false)
        XCTAssertTrue(rig.failureLines(in: s).isEmpty, "\(rig.failureLines(in: s))")
    }

    // MARK: Cancel

    /// Cancelling a working session (`cancelExecution`) is `session.cancel`; the chat
    /// shows the «cancelled» status line and the session goes back to idle.
    @MainActor
    func testCancelIsSessionCancelAndShowsTheLine() async throws {
        let rig = try await phoneRig(script: EngineScenarios.lifecycleScript)
        let s = rig.sessionIds[0]
        try await rig.show(s)

        rig.dispatcher.onTranscriptionReady?("trabaja", false)
        try await waitUntil(15, "the turn is working") {
            rig.hasReply("trabajando", in: s) && rig.snapshot(s)?.isProcessing == true
        }
        rig.dispatcher.dispatch(.cancelExecution(sessionId: s))
        let cancel = try await rig.rpcs.waitForRPCs(RPCMethods.SessionCancel.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(cancel.params["session_id"], .string(EngineID.wire(s)))
        try await waitUntil(10, "the agent's turn interrupted by the engine's Escape") { rig.engine.fakeClaudeLog().contains("turn interrupted") }
        try await rig.waitForIdle(s)
        try await waitUntil(5, "the cancelled line") {
            rig.messages(s, .info).contains { $0.text == L10n.chatStatusCancelled }
        }
        XCTAssertEqual(rig.messages(s, .info).filter { $0.text == L10n.chatStatusCancelled }.count, 1)
        XCTAssertFalse(rig.hasReply("no debería llegar", in: s))
    }

    // MARK: Voice catch-up

    @MainActor
    private func cutDuringVoiceTurn() async throws -> (IOSChatRig, UUID, VoiceConversationController) {
        let turn = [["sleep_ms": 1200] as [String: Any]] + SessionAgentScript.echo
        let rig = try await phoneRig(script: SessionAgentScript(turns: [turn, SessionAgentScript.echo]))
        let id = rig.sessionIds[0]
        try await rig.show(id)
        let adapter = try XCTUnwrap(rig.dispatcher.voiceFSMAdapter)
        let voice = adapter.controller(for: id)
        adapter.setEnabled(true)
        voice.send(.userActivatedVoice)
        voice.send(.servicesReady)
        voice.send(.readyToneCompleted)
        XCTAssertEqual(voice.state, .listeningReady)
        rig.dispatcher.onTranscriptionReady?("voice turn", true)
        try await waitUntil(10, "processing before the cut") { rig.snapshot(id)?.isProcessing == true }
        XCTAssertEqual(voice.state, .waitingForAgent)
        await rig.connection.disconnect()
        try await rig.waitForEngineIdle(id)
        XCTAssertNil(rig.tts.speakCalled)
        return (rig, id, voice)
    }

    @MainActor
    func testVoiceReplyAcrossDisconnect() async throws {
        let (rig, id, voice) = try await cutDuringVoiceTurn()
        _ = await rig.connection.connect()
        let reply = "Received: voice turn"
        try await rig.waitForReply(reply, in: id)
        try await waitUntil(5, "voice receives the missed reply") { rig.tts.speakCalled == reply }
        XCTAssertFalse(voice.context.isAgentProcessing)
        voice.send(.ttsStartedSpeaking)
        voice.send(.ttsFinishedSpeaking)
        voice.send(.readyToneCompleted)
        XCTAssertEqual(voice.state, .listeningReady)
        let histories = rig.rpcs.count(RPCMethods.ChatHistory.name)
        await rig.connection.disconnect()
        _ = await rig.connection.connect()
        try await waitUntil(5, "another history load") {
            rig.rpcs.count(RPCMethods.ChatHistory.name) > histories && !rig.appState.historyLoadingSessionIds.contains(id)
        }
        XCTAssertEqual(rig.tts.spokenTexts, [reply])
        XCTAssertEqual(rig.messages(id, .assistant).filter { $0.text == reply }.count, 1)
    }

    @MainActor
    func testVoiceCatchUpDoesNotReadAnotherTurn() async throws {
        let (rig, id, _) = try await cutDuringVoiceTurn()
        try await rig.otherSends("another turn", to: id)
        _ = await rig.connection.connect()
        try await rig.waitForReply("Received: another turn", in: id)
        XCTAssertEqual(rig.tts.spokenTexts, ["Received: voice turn"])
    }

    @MainActor
    func testVoiceCatchUpAfterDeactivationIsSilent() async throws {
        let (rig, id, voice) = try await cutDuringVoiceTurn()
        voice.send(.userDeactivatedVoice)
        _ = await rig.connection.connect()
        try await rig.waitForReply("Received: voice turn", in: id)
        XCTAssertEqual(voice.state, .inactive)
        XCTAssertTrue(rig.tts.spokenTexts.isEmpty)
    }

    // MARK: Switching the shown session

    /// With S shown, showing T is `chat.watch` with T alone and T's `chat.history`;
    /// T's chat has its messages, and S's `chat.upsert`s stop arriving while it is not shown.
    @MainActor
    func testShowingAnotherSessionWatchesAndLoadsItsChat() async throws {
        let rig = try await phoneRig(sessions: ["S", "T"])
        let s = rig.sessionIds[0]
        let t = rig.sessionIds[1]
        try await rig.show(s)
        let sWatch = try XCTUnwrap(rig.rpcs.calls(RPCMethods.ChatWatch.name).last)
        XCTAssertEqual(sWatch.params["session_ids"], .array([.string(EngineID.wire(s))]))

        // T talks while S is shown: its chat does not come.
        try await rig.otherSends("para T", to: t)
        XCTAssertTrue(rig.messages(t, .assistant).isEmpty, "T is not watched: \(rig.messages(t, .assistant))")

        let upserts = ChatUpsertLog()
        await upserts.follow(rig.connection.client)
        let watches = rig.rpcs.count(RPCMethods.ChatWatch.name)
        let histories = rig.rpcs.count(RPCMethods.ChatHistory.name)
        try await rig.show(t)
        let watch = try XCTUnwrap(rig.rpcs.calls(RPCMethods.ChatWatch.name).dropFirst(watches).first)
        XCTAssertEqual(watch.params["session_ids"], .array([.string(EngineID.wire(t))]))
        let history = try XCTUnwrap(rig.rpcs.calls(RPCMethods.ChatHistory.name).dropFirst(histories).first)
        XCTAssertEqual(history.params["session_id"], .string(EngineID.wire(t)))
        try await waitUntil(5, "T's chat loaded") {
            rig.hasReply("Received: para T", in: t) && rig.messages(t, .user).contains { $0.text == "para T" }
        }

        // S talks while T is shown: none of its chat.upsert reaches the phone.
        try await rig.otherSends("para S", to: s)
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertFalse(upserts.sessions.contains(EngineID.wire(s)), "S's chat still arrives: \(upserts.sessions)")
        XCTAssertFalse(rig.hasReply("Received: para S", in: s))

        // T's own chat keeps coming live.
        rig.dispatcher.onTranscriptionReady?("otra vez", false)
        try await rig.waitForReply("Received: otra vez", in: t)
        XCTAssertEqual(rig.messages(t, .user).filter { $0.text == "otra vez" }.count, 1)
    }

    /// What the user writes on the Mac (another client's `session.send`) shows on the phone
    /// that watches the session, live, as the user's own message: once, before the reply.
    @MainActor
    func testAPromptWrittenOnTheMacShowsAsTheUsers() async throws {
        let rig = try await phoneRig()
        let s = rig.sessionIds[0]
        try await rig.show(s)

        // The Mac's app: role mac_app over the socket, its prompt id as `EngineSessionCommands`.
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(100)
        let mac = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: rig.engine.socketPath),
            client: ClientInfo(kind: .macApp, deviceName: "Mac", appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing))
        addTeardownBlock { await mac.disconnect() }
        try await connectOrFail(mac, rig.engine)
        _ = try await mac.call(RPCMethods.SessionSend.self,
                               .init(sessionID: EngineID.wire(s),
                                     messageID: EngineSessionCommands.messageId(for: UUID().uuidString),
                                     text: "escrito en el Mac", voice: nil),
                               timeout: .seconds(10))
        try await waitUntil(15, "the Mac's prompt and its reply on the phone") {
            rig.hasReply("Received: escrito en el Mac", in: s)
                && rig.messages(s, .user).contains { $0.text == "escrito en el Mac" }
        }
        let prompts = rig.messages(s, .user).filter { $0.text == "escrito en el Mac" }
        XCTAssertEqual(prompts.count, 1, "the prompt once: \(rig.messages(s, .user))")
        let messages = rig.snapshot(s)?.messages ?? []
        let prompt = messages.firstIndex { $0.type == .user && $0.text == "escrito en el Mac" }
        let reply = messages.firstIndex { $0.type == .assistant && $0.text == "Received: escrito en el Mac" }
        if let prompt, let reply { XCTAssertLessThan(prompt, reply, "the prompt before its reply") }
    }

    // MARK: Restart

    /// With S's chat loaded, the engine restarts and S gets messages while the phone
    /// is cut off; once reconnected, S's chat has them, loaded with `chat.history` and
    /// `after`, each once.
    @MainActor
    func testTheChatCatchesUpAfterTheEngineRestarts() async throws {
        let rig = try await phoneRig()
        let s = rig.sessionIds[0]
        try await rig.show(s)
        rig.dispatcher.onTranscriptionReady?("antes", false)
        try await rig.waitForReply("Received: antes", in: s)

        // The cut: the phone goes, the engine restarts on the same data and port, and S
        // gets a turn from another device meanwhile.
        await rig.connection.disconnect()
        try rig.engine.kill()
        try rig.engine.start(reusingPort: true)
        try await ensureTCPListening(rig.engine)
        try await waitUntil(15, "the other device is back") { await rig.other.state.isConnected }
        // The engine reopens S by itself, and a start racing that reopening is a conflict.
        if try await rig.other.engineSession(EngineID.wire(s))?.status != .running {
            do {
                _ = try await rig.other.call(RPCMethods.SessionStart.self, .init(sessionID: EngineID.wire(s)),
                                             timeout: .seconds(10))
            } catch EngineRPCError.engine(let error) where error.code == .conflict {}
        }
        try await rig.waitForEngineIdle(s)
        try await rig.otherSends("durante", to: s)

        let histories = rig.rpcs.count(RPCMethods.ChatHistory.name)
        let state = await rig.connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        try await waitUntil(10, "the turn of the cut in S's chat") {
            rig.hasReply("Received: durante", in: s) && rig.messages(s, .user).contains { $0.text == "durante" }
        }
        let reloads = rig.rpcs.calls(RPCMethods.ChatHistory.name).dropFirst(histories)
        XCTAssertTrue(reloads.contains { if case .string? = $0.params["after"] { return true } else { return false } },
                      "chat.history with after: \(reloads.map(\.params))")
        try await Task.sleep(for: .milliseconds(300))
        let messages = rig.snapshot(s)?.messages ?? []
        XCTAssertEqual(Set(messages.map(\.id)).count, messages.count, "no message twice: \(messages.map(\.id))")
        XCTAssertEqual(rig.messages(s, .user).filter { $0.text == "durante" }.count, 1)
        XCTAssertEqual(rig.messages(s, .assistant).filter { $0.text == "Received: durante" }.count, 1)
        XCTAssertLessThanOrEqual(rig.messages(s, .assistant).filter { $0.text == "Received: antes" }.count, 1)

        // And the chat goes on live.
        rig.dispatcher.onTranscriptionReady?("después", false)
        try await rig.waitForReply("Received: después", in: s)
        XCTAssertEqual(rig.messages(s, .user).filter { $0.text == "después" }.count, 1)
    }

    // MARK: Close, clear

    /// Closing and clearing are `session.close` and `session.clear`, and `AppState` follows
    /// the engine.
    @MainActor
    func testCloseAndClearAreTheSessionRPCs() async throws {
        let rig = try await phoneRig(sessions: ["uno", "dos"])
        let first = rig.sessionIds[0]
        let second = rig.sessionIds[1]
        try await rig.show(second)

        // Clear: the engine clears the agent's context, nothing is typed, and AppState takes the
        // agent session the engine then reports.
        let clears = rig.agentClears()
        rig.connection.clearSession(second)
        let clear = try await rig.rpcs.waitForRPCs(RPCMethods.SessionClear.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(clear.params["session_id"], .string(EngineID.wire(second)))
        try await waitUntil(15, "the engine cleared the agent") { rig.agentClears() > clears }
        try await rig.waitForEngineIdle(second)
        let cleared = try await rig.other.engineSession(EngineID.wire(second))
        let clearedAgent = try XCTUnwrap(cleared?.agentSessionID)
        try await waitUntil(10, "AppState takes the engine's agent session") {
            rig.snapshot(second)?.agentSessionId == clearedAgent && rig.snapshot(second)?.isSessionReady == true
        }
        XCTAssertFalse(rig.engine.fakeClaudeLog().contains("/clear"), "no /clear typed")
        XCTAssertEqual(rig.appState.activeSessionId, second, "clearing stays on the session")

        // Close: stopped in the engine and in AppState, and the screen moves on.
        rig.connection.closeSession(second)
        let close = try await rig.rpcs.waitForRPCs(RPCMethods.SessionClose.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(close.params["session_id"], .string(EngineID.wire(second)))
        try await waitUntil(15, "stopped in the engine and in AppState") {
            try await rig.other.engineSession(EngineID.wire(second))?.status == .stopped && rig.snapshot(second)?.isRunning == false
        }
        XCTAssertEqual(rig.appState.activeSessionId, first, "the other running session is shown")
        XCTAssertNotNil(rig.snapshot(second), "closed, not gone")
        for method in [RPCMethods.SessionClose.name, RPCMethods.SessionClear.name] {
            XCTAssertEqual(rig.rpcs.count(method), 1, method)
        }
        // The app sends no «done» for a finished turn: the engine clears its waits.
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionDismiss.name), 0, "no session.dismiss")
    }

    // MARK: The rig

    /// An engine of the harness running the fake claude with `script`, a project P and its
    /// running sessions made by another device, and the phone connected over TCP with the
    /// app's `AppState`, `ActionDispatcher` and chat handler.
    @MainActor
    func phoneRig(script: SessionAgentScript = SessionAgentScript(), sessions names: [String] = ["agente"]) async throws -> IOSChatRig {
        let engine = try await startTCPEngine(try agentEngineOptions(script))
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)
        let project = try await createProject("P", on: engine, with: other)
        var ids: [UUID] = []
        for name in names {
            let session = try await createSession(name, in: project, with: other)
            ids.append(try XCTUnwrap(EngineID.app(session.id)))
        }
        try await waitUntil(20, "the sessions running and idle") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return ids.allSatisfy { id in
                list.contains { EngineID.app($0.id) == id && $0.status == .running && $0.activity == .idle }
            }
        }

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let rig = IOSChatRig(engine: engine, other: other, connection: connection, appState: appState, sessionIds: ids)
        await connection.client.setRPCObserver(rig.rpcs.observer)
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("not connected: \(state)\n\(engine.logSinceStart())") }
        try await waitUntil(10, "AppState has the running sessions") {
            ids.allSatisfy { appState.sessions[$0]?.isSessionReady == true && appState.sessions[$0]?.isProcessing == false }
        }
        return rig
    }
}

/// The phone's side of a scenario and what it needs to check it.
@MainActor
final class IOSChatRig {
    let engine: EngineHarness
    let other: EngineClient
    let connection: HostConnection
    let appState: AppState
    let dispatcher: ActionDispatcher
    let chat: ChatEventHandler
    let tts: MockTTSService
    /// Every rpc the phone sent.
    let rpcs = SessionRPCLog()
    let sessionIds: [UUID]

    /// Every `AppEvent` that went through the dispatcher, in order.
    private(set) var events: [AppEvent] = []
    private var subscription: AnyCancellable?

    init(engine: EngineHarness, other: EngineClient, connection: HostConnection, appState: AppState,
         sessionIds: [UUID]) {
        self.engine = engine
        self.other = other
        self.connection = connection
        self.appState = appState
        self.sessionIds = sessionIds
        dispatcher = ActionDispatcher(state: appState)
        chat = ChatEventHandler(appState: appState)
        dispatcher.chatEventHandler = chat
        tts = MockTTSService()
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        connection.attach(dispatcher: dispatcher)
        subscription = dispatcher.eventPublisher.sink { [weak self] event in
            MainActor.assumeIsolated { self?.events.append(event) }
        }
    }

    func events(since index: Int, in sessionId: UUID) -> [AppEventType] {
        events.dropFirst(index).filter { $0.sessionId == sessionId }.map(\.type)
    }

    func snapshot(_ sessionId: UUID) -> SessionSnapshot? { appState.sessions[sessionId] }

    func messages(_ sessionId: UUID, _ type: KoeCode.MessageType) -> [ChatMessage] {
        (snapshot(sessionId)?.messages ?? []).filter { $0.type == type }
    }

    func hasReply(_ text: String, in sessionId: UUID) -> Bool {
        messages(sessionId, .assistant).contains { $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == text }
    }

    /// The chat's lines that say an action failed.
    func failureLines(in sessionId: UUID) -> [String] {
        let failures = [L10n.engineActionNotConnected, L10n.engineActionSessionNotRunning]
        return messages(sessionId, .info).map(\.text).filter { text in
            failures.contains(text) || text.hasPrefix(L10n.engineActionFailed(reason: "").trimmingCharacters(in: .whitespaces))
        }
    }

    /// Shows the session, as tapping it in the list does, and waits for its chat to load.
    func show(_ sessionId: UUID) async throws {
        let histories = rpcs.calls(RPCMethods.ChatHistory.name).count
        connection.selectSession(sessionId)
        XCTAssertEqual(appState.activeSessionId, sessionId)
        try await waitUntil(10, "the chat of the shown session loads") {
            self.rpcs.calls(RPCMethods.ChatHistory.name).dropFirst(histories)
                .contains { $0.params["session_id"] == .string(EngineID.wire(sessionId)) }
                && !self.appState.historyLoadingSessionIds.contains(sessionId)
        }
        try await Task.sleep(for: .milliseconds(100))
    }

    func waitForReply(_ reply: String, in sessionId: UUID, within seconds: Double = 15) async throws {
        try await waitUntil(seconds, "the reply «\(reply)»") { self.hasReply(reply, in: sessionId) }
        try await waitForIdle(sessionId, within: seconds)
    }

    /// Until the turn ended in the engine and in `AppState`.
    func waitForIdle(_ sessionId: UUID, within seconds: Double = 15) async throws {
        try await waitUntil(seconds, "the turn ends") {
            let engine = try await self.other.engineSession(EngineID.wire(sessionId))
            return engine?.activity == .idle && self.snapshot(sessionId)?.isProcessing == false
                && self.snapshot(sessionId)?.isWaitingPermission == false
        }
    }

    func waitForEngineIdle(_ sessionId: UUID) async throws {
        try await waitUntil(20, "the session running and idle in the engine") {
            let session = try await self.other.engineSession(EngineID.wire(sessionId))
            return session?.status == .running && session?.activity == .idle
        }
    }

    /// The pending permission once both the engine and `AppState` have it.
    func waitForCard(in sessionId: UUID) async throws -> PendingPermission {
        var pending: PendingPermission?
        try await waitUntil(15, "the permission card") {
            pending = try await self.other.engineSession(EngineID.wire(sessionId))?.pendingPermission
            return pending != nil && self.snapshot(sessionId)?.isWaitingPermission == true
                && self.snapshot(sessionId)?.pendingPermissionRequestId == pending?.requestID
        }
        return try XCTUnwrap(pending)
    }

    /// A prompt from another device, and its turn to the end in the engine.
    func otherSends(_ text: String, to sessionId: UUID) async throws {
        _ = try await other.call(RPCMethods.SessionSend.self,
                                 .init(sessionID: EngineID.wire(sessionId), messageID: UUID().uuidString.lowercased(),
                                       text: text, voice: nil),
                                 timeout: .seconds(10))
        try await waitUntil(15, "the other device's turn ends") {
            let page = try await self.other.call(RPCMethods.ChatHistory.self, .init(sessionID: EngineID.wire(sessionId)),
                                                 timeout: .seconds(5))
            guard page.items.contains(where: { $0.assistant?.text == "Received: \(text)" }) else { return false }
            return try await self.other.engineSession(EngineID.wire(sessionId))?.activity == .idle
        }
    }

    /// The fake claude's start lines, one per agent run of any session.
    /// The contexts the fake claude cleared in its process (session.clear, no restart).
    func agentClears() -> Int {
        engine.fakeClaudeLog().components(separatedBy: "\n").filter { $0.contains(" cleared ") }.count
    }
}

/// The sessions whose `chat.upsert` reached a client, from when it is followed on.
@MainActor
final class ChatUpsertLog {
    private(set) var sessions: Set<String> = []

    func follow(_ client: EngineClient) async {
        let stream = await client.events([.chatUpsert])
        // The stream ends with the client (the test's teardown stops it).
        Task { @MainActor [weak self] in
            for await event in stream {
                guard let self else { return }
                if case .chatUpsert(let upsert) = event.message { self.sessions.insert(upsert.item.sessionID.lowercased()) }
            }
        }
    }
}
