// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A session of an `.engine` project runs in the harness's engine with the fake claude, and
/// the app's real `MacOpenPanels`, `ActionDispatcher`, `AppState` and voice FSM drive it through
/// `HostSessionFeed`. Each action of the user is exactly one rpc of the app's client, and
/// nothing is typed anywhere.
@MainActor
extension EngineScenarios {
    func testBackgroundChatAndQueuedSendSurviveRestart() async throws {
        let rig = try await sessionRig()
        let (_, feed) = try await rig.open()
        let other = try await rig.other.call(RPCMethods.SessionCreate.self,
                                             .init(projectID: EngineID.wire(rig.project.id), name: "B")).session
        let b = try XCTUnwrap(EngineID.app(other.id))
        try await waitUntil(10, "both sessions share a feed") { rig.manager.engineHost?.list?.feed(for: b) === feed }
        rig.manager.selection.activeSessionId = b
        rig.sendPrompt("background", isVoice: false)
        try await rig.waitForReply("Received: background")
        XCTAssertEqual(rig.manager.selection.activeSessionId, b)
        XCTAssertFalse(rig.state.messages(for: b).contains { $0.text.contains("background") })
        try rig.harness.kill()
        try await waitUntil(10, "offline") { !feed.isAuthenticated }
        let queued = rig.sendPrompt("queued", isVoice: false)
        XCTAssertEqual(rig.messages(.user).first { $0.id == queued }?.status, .queued)
        try rig.harness.start()
        try await rig.waitForReply("Received: queued", within: 30)
        let sends = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 2)
        XCTAssertEqual(sends.last?.params["message_id"], .string(queued))
        XCTAssertEqual(rig.messages(.user).filter { $0.id == queued }.count, 1)
        XCTAssertEqual(rig.messages(.assistant).filter { $0.text == "Received: queued" }.count, 1)
        XCTAssertEqual(rig.events.filter { if case .agentResponse("Received: background", _) = $0 { true } else { false } }.count, 1)
        XCTAssertEqual(rig.manager.selection.activeSessionId, b)
    }

    // MARK: A turn

    /// A typed turn and a dictated one reach the chat; the dictated one
    /// carries `voice.language` and its reply goes to the TTS; a resent `message_id` is not
    /// run again and shows the prompt once.
    func testTypedAndDictatedTurnsReachTheChatAndTheVoice() async throws {
        let rig = try await sessionRig()
        _ = try await rig.open()

        // A typed prompt is one session.send, without voice.
        let start = rig.events.count
        let messageId = rig.sendPrompt("hola motor", isVoice: false)
        let send = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 1)[0]
        XCTAssertEqual(send.params["session_id"], .string(rig.engineId))
        XCTAssertEqual(send.params["text"], .string("hola motor"))
        XCTAssertEqual(send.params["message_id"], .string(messageId.lowercased()), "the chat's pending message id")
        XCTAssertNil(send.params["voice"], "a typed prompt carries no voice")
        try await rig.waitForReply("Received: hola motor")
        XCTAssertEqual(rig.messages(.user).filter { $0.text == "hola motor" }.count, 1, "the prompt shows once")
        let turn = rig.events(since: start)
        let started = turn.firstIndex(of: .processingStarted)
        let finished = turn.lastIndex(of: .processingFinished)
        XCTAssertNotNil(started, "processing: \(turn)")
        XCTAssertNotNil(finished, "idle again: \(turn)")
        if let started, let finished { XCTAssertLessThan(started, finished) }
        XCTAssertTrue(turn.contains { if case .agentResponse("Received: hola motor", _?) = $0 { true } else { false } }, "\(turn)")
        XCTAssertNil(rig.tts.speakCalled, "a typed turn is not read aloud")

        // The voice FSM on (no audio in a test host: its services are the mocks).
        let adapter = try XCTUnwrap(rig.dispatcher.voiceFSMAdapter)
        let voice = adapter.controller(for: rig.sessionId)
        adapter.setEnabled(true)
        XCTAssertTrue(voice.isEnabled)
        _ = voice.send(.userActivatedVoice)
        _ = voice.send(.servicesReady)
        _ = voice.send(.readyToneCompleted)
        XCTAssertEqual(voice.state, .listeningReady)

        // A dictated prompt: session.send with voice.language, the app's voice language
        // (its TTS language, English without one).
        rig.sendPrompt("y por voz", isVoice: true)
        let dictated = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 2)[1]
        XCTAssertEqual(dictated.params["text"], .string("y por voz"))
        XCTAssertEqual(dictated.params["voice"]?["language"], .string(try XCTUnwrap(rig.provider).voiceLanguage()))
        XCTAssertEqual(dictated.params["voice"]?["language"], .string("en"))
        try await waitUntil(15, "the TTS gets the reply") { rig.tts.speakCalled == "Received: y por voz" }
        XCTAssertTrue(rig.hasReply("Received: y por voz"))
        // Once the turn is over, the TTS speaks and ends (as SharedTTSService's isSpeaking
        // would say) and the ready tone plays (as FeedbackSounds would end it): the FSM goes
        // back to listening, its usual way.
        try await rig.waitForIdle()
        _ = voice.send(.ttsStartedSpeaking)
        XCTAssertEqual(voice.state, .speaking)
        _ = voice.send(.ttsFinishedSpeaking)
        _ = voice.send(.readyToneCompleted)
        XCTAssertEqual(voice.state, .listeningReady)

        // The same message_id again (a resend after a reconnection): the engine, which
        // is idempotent by message_id, does not type it again, and the app
        // shows the prompt once.
        let resentId = rig.sendPrompt("otra vez", isVoice: false)
        try await rig.waitForReply("Received: otra vez")
        let sends = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 3)
        XCTAssertEqual(sends[2].params["message_id"], .string(resentId.lowercased()))
        let typedBefore = rig.promptsTyped()
        let repliesBefore = rig.messages(.assistant).count
        _ = try await rig.other.call(RPCMethods.SessionSend.self,
                                     .init(sessionID: rig.engineId, messageID: resentId.lowercased(), text: "otra vez"),
                                     timeout: .seconds(10))
        // Time for a wrong second typing to show.
        try await Task.sleep(for: .seconds(1))
        try await rig.waitForIdle()
        XCTAssertEqual(rig.promptsTyped(), typedBefore, "the engine typed the resent prompt again")
        XCTAssertEqual(rig.messages(.assistant).count, repliesBefore, "the resent prompt got a reply")
        XCTAssertEqual(rig.messages(.user).filter { $0.text == "otra vez" }.count, 1, "the resent prompt shows once")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSend.name), 3, "the app sent nothing for it")
        XCTAssertTrue(rig.infoMessages().isEmpty, "\(rig.infoMessages())")
    }

    /// A prompt for a session another device closed starts it again: `session.send` answers its
    /// item, the engine starts the session (no `session.start` from the app), continuing its
    /// conversation, and types the prompt once its agent takes input. The app sends only the prompt.
    func testAPromptToAStoppedSessionStartsIt() async throws {
        let rig = try await sessionRig()
        try await rig.open()
        let typedBefore = rig.promptsTyped()

        // Another device closes it: the engine keeps it, stopped.
        _ = try await rig.other.call(RPCMethods.SessionClose.self, .init(sessionID: rig.engineId), timeout: .seconds(10))
        try await waitUntil(10, "the app sees it stopped") { rig.provider?.session(rig.sessionId)?.status == .stopped }

        XCTAssertNotNil(rig.session, "the session stays open in the app")
        rig.sendPrompt("¿hay alguien?", isVoice: false)
        let send = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 1)[0]
        guard case .result(let answer) = send.outcome else {
            return XCTFail("the engine's answer: \(send.outcome)")
        }
        XCTAssertNotNil(answer["item_id"], "the engine's answer: \(answer)")
        try await waitUntil(20, "the engine starts it again") {
            rig.provider?.session(rig.sessionId).map { $0.status != .stopped } ?? false
        }
        try await rig.waitForReply("Received: ¿hay alguien?")
        try await rig.waitForIdle()
        XCTAssertEqual(rig.promptsTyped(), typedBefore + 1, "the prompt reached the agent once")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionStart.name), 0, "the engine started it, not the app")
        XCTAssertEqual(rig.messages(.user).filter { $0.text == "¿hay alguien?" }.count, 1, "the prompt shows once")
        XCTAssertFalse(rig.infoMessages().contains(L10n.engineActionSessionNotRunning), "\(rig.infoMessages())")
    }

    // MARK: Permissions and questions

    /// The turns of the permission and question tests, in the order the test sends their prompts.
    static let permissionsScript = SessionAgentScript(turns: [
        SessionAgentScript.permission("Bash", command: "ls", then: [SessionAgentScript.say("Listado"), SessionAgentScript.stop]),
        SessionAgentScript.permission("Bash", command: "pwd", always: true,
                                 then: [SessionAgentScript.say("Siempre"), SessionAgentScript.stop]),
        SessionAgentScript.permission("Bash", command: "rm -rf /tmp/x",
                                 then: [SessionAgentScript.say("no debería llegar"), SessionAgentScript.stop]),
        SessionAgentScript.question(parts: 2),
        SessionAgentScript.question(parts: 2),
        SessionAgentScript.question(parts: 2),
        SessionAgentScript.echo,
    ])

    /// Allow, allow always and deny are each one `permission.answer` with the
    /// pending tool use; the card shows the engine's text through `EngineText.display` and
    /// «allow always» only when the engine offers it, and goes when the engine unsets it.
    func testAllowAllowAlwaysAndDenyAreThePermissionAnswer() async throws {
        let rig = try await sessionRig(script: Self.permissionsScript)
        try await rig.open()

        // Allow.
        var mark = rig.events.count
        rig.sendPrompt("lista", isVoice: false)
        var pending = try await waitForCard(rig, tool: "Bash", since: mark)
        XCTAssertFalse(pending.allowAlways)
        XCTAssertEqual(rig.snapshot?.pendingPermissionAllowAlways, false, "no «allow always» on the card")
        rig.dispatcher.pressPermission(in: rig.sessionId, granted: true, always: false)
        var answer = try await rig.rpcs.waitForRPCs(RPCMethods.PermissionAnswer.name, count: 1)[0]
        XCTAssertEqual(answer.params["decision"], .string("allow"))
        XCTAssertEqual(answer.params["request_id"], .string(pending.requestID))
        try await rig.waitForReply("Listado")
        XCTAssertEqual(rig.snapshot?.isWaitingPermission, false, "the card went")

        // Allow always.
        mark = rig.events.count
        rig.sendPrompt("dónde estoy", isVoice: false)
        pending = try await waitForCard(rig, tool: "Bash", since: mark)
        XCTAssertTrue(pending.allowAlways)
        XCTAssertEqual(rig.snapshot?.pendingPermissionAllowAlways, true, "«allow always» on the card")
        rig.dispatcher.pressPermission(in: rig.sessionId, granted: true, always: true)
        answer = try await rig.rpcs.waitForRPCs(RPCMethods.PermissionAnswer.name, count: 2)[1]
        XCTAssertEqual(answer.params["decision"], .string("allow_always"))
        XCTAssertEqual(answer.params["request_id"], .string(pending.requestID))
        try await rig.waitForReply("Siempre")
        XCTAssertTrue(rig.harness.fakeClaudeLog().contains(#"permission key "2""#), "the CLI's «always» option")

        // Deny: the turn takes the refusal's branch.
        mark = rig.events.count
        rig.sendPrompt("borra", isVoice: false)
        pending = try await waitForCard(rig, tool: "Bash", since: mark)
        rig.dispatcher.pressPermission(in: rig.sessionId, granted: false, always: false)
        answer = try await rig.rpcs.waitForRPCs(RPCMethods.PermissionAnswer.name, count: 3)[2]
        XCTAssertEqual(answer.params["decision"], .string("deny"))
        XCTAssertEqual(answer.params["request_id"], .string(pending.requestID))
        try await waitUntil(10, "the fake claude refused it") { rig.harness.fakeClaudeLog().contains("refused Bash") }
        try await rig.waitForIdle()
        XCTAssertFalse(rig.hasReply("no debería llegar"))

        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSend.name), 3)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.QuestionAnswer.name), 0)
        XCTAssertTrue(rig.infoMessages().isEmpty, "\(rig.infoMessages())")
    }

    /// A question of two parts is one `question.answer` per part and no
    /// `permission.answer`; rejecting one is `permission.answer` deny; and an answer the engine
    /// refuses with `conflict` (another device answered first) leaves the card where the engine
    /// is, so the question can still be finished.
    func testQuestionsAreAnsweredByPartsRejectedAndSurviveAConflict() async throws {
        let rig = try await sessionRig(script: Self.permissionsScript)
        try await rig.open()
        // The permission turns of the script go first, answered by another device.
        for (prompt, decision, reply) in [("lista", PermissionAnswerParamsDecision.allow, "Listado"),
                                          ("dónde estoy", .allowAlways, "Siempre"),
                                          ("borra", .deny, nil)] {
            rig.sendPrompt(prompt, isVoice: false)
            var pending: KoeWire.PendingPermission?
            try await waitUntil(15, "the permission of «\(prompt)»") {
                pending = try await rig.other.engineSession(rig.engineId)?.pendingPermission
                return pending != nil
            }
            let requestID = try XCTUnwrap(pending).requestID
            _ = try await rig.other.call(RPCMethods.PermissionAnswer.self,
                                         .init(sessionID: rig.engineId, requestID: requestID, decision: decision), timeout: .seconds(10))
            if let reply { try await rig.waitForReply(reply) } else { try await rig.waitForIdle() }
        }
        let permissionAnswers = rig.rpcs.count(RPCMethods.PermissionAnswer.name)
        XCTAssertEqual(permissionAnswers, 0)

        // Two parts, two question.answer with the part and the option.
        var mark = rig.events.count
        rig.sendPrompt("pregunta", isVoice: false)
        try await waitForQuestion(rig, since: mark)
        rig.dispatcher.pressQuestionOption(1, in: rig.sessionId)
        try await waitUntil(10, "the engine moves to the second part") {
            rig.provider?.session(rig.sessionId)?.pendingPermission?.question?.currentIndex == 1
        }
        XCTAssertEqual(rig.snapshot?.pendingAskUserQuestion?.currentIndex, 1)
        XCTAssertEqual(rig.snapshot?.isWaitingPermission, true, "the question stays open")
        rig.dispatcher.pressQuestionOption(0, in: rig.sessionId)
        let answers = try await rig.rpcs.waitForRPCs(RPCMethods.QuestionAnswer.name, count: 2)
        XCTAssertEqual(answers.map { $0.params["question_index"] }, [.int(0), .int(1)])
        XCTAssertEqual(answers.map { $0.params["option_index"] }, [.int(1), .int(0)])
        try await rig.waitForReply("Elegiste 2,1")
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PermissionAnswer.name), 0, "no allow after the last part")
        XCTAssertTrue(answers.allSatisfy { if case .result = $0.outcome { return true } else { return false } })

        // Rejecting the question after its first part is permission.answer deny.
        mark = rig.events.count
        rig.sendPrompt("otra pregunta", isVoice: false)
        try await waitForQuestion(rig, since: mark)
        rig.dispatcher.pressQuestionOption(0, in: rig.sessionId)
        try await waitUntil(10, "the engine moves to the second part") {
            rig.provider?.session(rig.sessionId)?.pendingPermission?.question?.currentIndex == 1
        }
        rig.dispatcher.pressQuestionCancel(in: rig.sessionId)
        let deny = try await rig.rpcs.waitForRPCs(RPCMethods.PermissionAnswer.name, count: 1)[0]
        XCTAssertEqual(deny.params["decision"], .string("deny"))
        try await waitUntil(10, "the fake claude refused it") { rig.harness.fakeClaudeLog().contains("refused AskUserQuestion") }
        try await rig.waitForIdle()
        XCTAssertEqual(rig.rpcs.count(RPCMethods.QuestionAnswer.name), 3)

        // Another device answers the first part while the app's card still shows it
        // (its session.patch on the way): the app's answer is a conflict, says nothing, and
        // the card goes to the part the engine is at, where the question can be finished.
        mark = rig.events.count
        rig.sendPrompt("tercera", isVoice: false)
        try await waitForQuestion(rig, since: mark)
        let third = try XCTUnwrap(rig.provider?.session(rig.sessionId)?.pendingPermission).requestID
        _ = try await rig.other.call(RPCMethods.QuestionAnswer.self,
                                     .init(sessionID: rig.engineId, requestID: third, questionIndex: 0, optionIndex: 0),
                                     timeout: .seconds(10))
        try await waitUntil(10, "the app hears of it") { rig.provider?.session(rig.sessionId)?.pendingPermission?.question?.currentIndex == 1 }
        rig.state.updateSession(rig.sessionId) { snapshot in
            snapshot.pendingAskUserQuestion?.currentIndex = 0
            snapshot.pendingAskUserQuestion?.answers = []
        }
        rig.dispatcher.pressQuestionOption(1, in: rig.sessionId)
        let stale = try await rig.rpcs.waitForRPCs(RPCMethods.QuestionAnswer.name, count: 4)[3]
        XCTAssertEqual(stale.params["question_index"], .int(0))
        XCTAssertTrue(SessionRPCLog.failed(stale, with: .conflict), "the engine's answer: \(stale.outcome)")
        try await waitUntil(10, "the card shows the engine's part") {
            rig.snapshot?.pendingAskUserQuestion?.currentIndex == 1 && rig.snapshot?.pendingAskUserQuestion?.answers == [0]
        }
        XCTAssertEqual(rig.snapshot?.isWaitingPermission, true, "the card is still open")
        XCTAssertTrue(rig.infoMessages().isEmpty, "a conflict is not the user's to fix: \(rig.infoMessages())")
        rig.dispatcher.pressQuestionOption(1, in: rig.sessionId)
        let last = try await rig.rpcs.waitForRPCs(RPCMethods.QuestionAnswer.name, count: 5)[4]
        XCTAssertEqual(last.params["question_index"], .int(1))
        XCTAssertEqual(last.params["option_index"], .int(1))
        try await rig.waitForReply("Elegiste 1,2")

        XCTAssertEqual(rig.rpcs.count(RPCMethods.PermissionAnswer.name), 1, "only the rejection")
        XCTAssertTrue(rig.infoMessages().isEmpty, "\(rig.infoMessages())")
    }

    // MARK: The terminal

    /// Bytes the agent prints: escapes, accents, CJK and an emoji (4 UTF-8 bytes), which the
    /// PTY may cut anywhere; they must reach the view and `the terminal stream` as they are. No line
    /// feed: the PTY itself turns «\n» into «\r\n» (ONLCR).
    static let terminalPayload = "\u{1b}[1mñandú → 日本語 😀\u{1b}[0m|fin"

    /// The terminal turns: the first reads three keys and prints each one back, then the
    /// payload; the next ones (a prompt typed in the terminal) print and answer.
    static let terminalScript = SessionAgentScript(turns: [
        [SessionAgentScript.print("\r\nescribe:\r\n")]
            + Array(repeating: SessionAgentScript.awaitKey(otherwise: [SessionAgentScript.print("eco<{{key}}>\r\n")]), count: 3)
            + [SessionAgentScript.print(terminalPayload), SessionAgentScript.say("tecleado"), SessionAgentScript.stop],
        [SessionAgentScript.print("\r\n● ok\r\n"), SessionAgentScript.say("Received: {{prompt}}"), SessionAgentScript.stop],
    ])

    /// Send actual AppKit key events through the window. Sending to the provider
    /// directly would miss a shell that had silently taken first responder.
    func testRestoredSplitWindowTypesIntoAgent() async throws {
        let rig = try await sessionRig(script: Self.terminalScript)
        try "PROMPT='shell> '\n".write(to: rig.harness.home.appendingPathComponent(".zshrc"),
                                       atomically: true, encoding: .utf8)
        let (session, _) = try await rig.open()
        let agent = TerminalOutputTap(session.agent)
        let shell = TerminalOutputTap(session.getOrCreateShell())
        var layout = PanelLayout.agentAlone
        let target = layout.focus
        layout.split(.shell, beside: target, edge: .top)
        layout.moveFocus(to: target)
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 900, height: 720),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        defer { window.close() }
        func restore() {
            let hosting = NSHostingView(rootView: PanelTreeView(layout: layout, onResize: { _, _ in },
                                                                 onFocus: { _ in }) { leaf in
                if leaf.active == .agent { TerminalContainerView(session: session.agent) }
                else { ShellTerminalView(session: session) }
            })
            hosting.frame = window.contentView!.bounds
            window.contentView = hosting
            hosting.layoutSubtreeIfNeeded()
        }
        restore()
        window.makeKeyAndOrderFront(nil)
        try await waitUntil(15, "the shell is ready") { shell.contains("shell> ") }
        XCTAssertTrue(window.firstResponder === session.agent.terminalView)
        let split = layout
        let hidden = session.getOrCreateShell()
        let shellSize = hidden.size
        layout = .agentAlone
        window.setContentSize(NSSize(width: 1440, height: 900))
        restore()
        XCTAssertTrue(window.firstResponder === session.agent.terminalView)
        XCTAssertEqual(hidden.size.cols, shellSize.cols)
        XCTAssertEqual(hidden.size.rows, shellSize.rows)
        XCTAssertEqual(hidden.terminals.consumerCount(sessionId: session.id, slot: .shell), 1)
        window.contentView = NSView(frame: window.contentView!.bounds)
        layout = split
        restore()
        XCTAssertTrue(session.getOrCreateShell() === hidden)
        rig.sendPrompt("teclea", isVoice: false)
        try await waitUntil(15, "the agent asks for keys") { agent.contains("escribe:") }
        window.resignKey()
        window.becomeKey()
        for (key, code): (String, UInt16) in [("a", 0), ("b", 11), ("c", 8)] {
            XCTAssertTrue(window.firstResponder === session.agent.terminalView)
            let event = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
                                                        timestamp: ProcessInfo.processInfo.systemUptime,
                                                        windowNumber: window.windowNumber, context: nil,
                                                        characters: key, charactersIgnoringModifiers: key,
                                                        isARepeat: false, keyCode: code))
            window.sendEvent(event)
            try await waitUntil(10, "agent echoes the key") { agent.contains("eco<\(key)>") }
        }
        XCTAssertFalse(shell.contains("abc"))
    }

    /// The agent's terminal is `terminal.subscribe` of the `agent` slot
    /// at the view's size and paints its buffer; the agent's output reaches the view and
    /// `the terminal stream` byte for byte (the same bytes another client of the engine gets); what
    /// the user types is `terminal.in` and comes back through the agent; a prompt typed in
    /// the terminal is a turn; a new size while another client drives is only `terminal.resize`,
    /// using the view takes the size back with `terminal.drive`, and another client's
    /// `terminal.driver` does not break it.
    func testTheAgentTerminalShowsTheEnginePTYAndTypesIntoIt() async throws {
        let rig = try await sessionRig(script: Self.terminalScript)
        let (session, provider) = try await rig.open()
        let terminal = session.agent
        let output = rig.agentOutput
        XCTAssertEqual(terminal.slot, .agent)
        let agentId = try XCTUnwrap(provider.session(rig.sessionId)?.agentSessionID)

        // One subscribe of the agent slot, at the view's size; its buffer (the agent's
        // banner) is painted and handed to the terminal stream.
        try await waitUntil(10, "the agent's terminal subscribed") { terminal.isSubscribed }
        let subscribe = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalSubscribe.name, count: 1)[0]
        XCTAssertEqual(subscribe.params["session_id"], .string(rig.engineId))
        XCTAssertEqual(subscribe.params["slot"], .string("agent"))
        XCTAssertEqual(subscribe.params["cols"], .int(Int64(terminal.size.cols)))
        XCTAssertEqual(subscribe.params["rows"], .int(Int64(terminal.size.rows)))
        XCTAssertGreaterThan(terminal.size.cols, 0)
        let banner = "fakeclaude \(agentId)"
        try await waitUntil(10, "the buffer is painted") { terminal.screenText.contains(banner) }
        XCTAssertTrue(output.contains(banner), "the terminal stream got the buffer")

        // Another client watches the same slot: what it gets is what the app gets.
        let watcher = try await TerminalWatcher.watch(rig.other, sessionId: rig.engineId, slot: "agent")

        // Keys typed in the view go to the agent's PTY, which prints them back.
        rig.sendPrompt("teclea", isVoice: false)
        try await waitUntil(15, "the agent asks for keys") { output.contains("escribe:") }
        for key in ["a", "b", "c"] {
            try rig.type(key, into: terminal)
            try await waitUntil(10, "the agent echoes «\(key)»") { output.contains("eco<\(key)>") }
        }
        try await rig.waitForReply("tecleado")
        let log = rig.harness.fakeClaudeLog()
        for key in ["a", "b", "c"] { XCTAssertTrue(log.contains(#"key "\#(key)""#), "the PTY got «\(key)»: \(log)") }

        // The turn's bytes, untouched and in order, in the terminal stream and on the screen,
        // and the same bytes the other client got.
        let payload = Data(Self.terminalPayload.utf8)
        XCTAssertNotNil(output.bytes.range(of: payload),
                        "the payload's bytes as the agent wrote them: \(String(reflecting: String(output.text.suffix(400))))")
        try await waitUntil(10, "the other client got the turn") { watcher.bytes.range(of: payload) != nil }
        let mine = try XCTUnwrap(output.bytes.slice(from: "escribe:", through: "|fin"))
        let theirs = try XCTUnwrap(watcher.bytes.slice(from: "escribe:", through: "|fin"))
        XCTAssertEqual(mine, theirs, "the app's bytes are the engine's")
        let screen = terminal.screenText
        for text in ["eco<a>", "eco<c>", "ñandú", "日本語"] {
            XCTAssertTrue(screen.contains(text), "the view shows «\(text)»: \(screen)")
        }

        // Another client opens the terminal; the view keeps working. A relayout of the Mac is
        // only terminal.resize, which the engine keeps: it never takes the terminal back from the
        // device where it is open. The Terminal button does (`take`), with terminal.drive at the
        // kept size, and the sizes after it are terminal.resize again.
        _ = try await rig.other.call(RPCMethods.TerminalDrive.self,
                                     .init(sessionID: rig.engineId, slot: "agent", cols: 70, rows: 20),
                                     timeout: .seconds(10))
        try await waitUntil(10, "the app hears another client drives") {
            terminal.driverClientId != nil && !terminal.drives
        }
        XCTAssertTrue(terminal.isSubscribed, "another driver does not break the view")
        // A relayout while another client drives does not take the size back: it is
        // terminal.resize, which the engine keeps for when the app drives again.
        let otherDriver = try XCTUnwrap(terminal.driverClientId)
        terminal.resize(cols: 100, rows: 30)
        let kept = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalResize.name, count: 1)[0]
        XCTAssertEqual(kept.params["slot"], .string("agent"))
        XCTAssertEqual(kept.params["cols"], .int(100))
        XCTAssertEqual(kept.params["rows"], .int(30))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalDrive.name), 0, "a relayout does not take the size back")
        XCTAssertFalse(terminal.drives)
        XCTAssertEqual(terminal.driverClientId, otherDriver)
        try await waitUntil(5, "the engine keeps the other client's size") {
            watcher.drivers.last.map { $0.driverClientID == otherDriver && $0.cols == 70 && $0.rows == 20 } ?? false
        }

        // The Terminal button takes it back: terminal.drive at the view's size.
        terminal.take()
        let drive = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalDrive.name, count: 1)[0]
        XCTAssertEqual(drive.params["slot"], .string("agent"))
        XCTAssertEqual(drive.params["cols"], .int(100))
        XCTAssertEqual(drive.params["rows"], .int(30))
        let appClient = try XCTUnwrap(terminal.clientId)
        try await waitUntil(10, "the engine's driver is the app at 100×30") {
            watcher.drivers.last.map { $0.driverClientID == appClient && $0.cols == 100 && $0.rows == 30 } ?? false
        }
        try await waitUntil(5, "the app knows it drives") { terminal.drives }
        terminal.resize(cols: 110, rows: 32)
        let resize = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalResize.name, count: 2)[1]
        XCTAssertEqual(resize.params["cols"], .int(110))
        XCTAssertEqual(resize.params["rows"], .int(32))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalDrive.name), 1)
        try await waitUntil(10, "the engine's terminal is 110×32") {
            watcher.drivers.last.map { $0.cols == 110 && $0.rows == 32 } ?? false
        }

        // A prompt typed in the agent's terminal is a turn of the session, with no rpc.
        let sends = rig.rpcs.count(RPCMethods.SessionSend.name)
        try rig.type("hola terminal\r", into: terminal)
        try await rig.waitForReply("Received: hola terminal")
        XCTAssertTrue(output.contains("● ok"), "the turn's output after the resize")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSend.name), sends, "typed, not sent")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalSubscribe.name), 1, "one subscription all along")
        XCTAssertTrue(terminal.isRunning)
    }

    /// The session's shell is the `shell` slot of the same engine session, a
    /// process of the engine (none here), typed into and resized like the agent's; when it
    /// exits, `terminal.closed` ends it as a local PTY's exit would, and the agent's terminal
    /// goes on.
    func testTheShellIsTheEngineShellSlotAndItsCloseEndsIt() async throws {
        let rig = try await sessionRig()
        // A login shell without a ~/.zshrc would start zsh's new-user menu.
        try "PROMPT='shell> '\n".write(to: rig.harness.home.appendingPathComponent(".zshrc"),
                                       atomically: true, encoding: .utf8)
        let (session, _) = try await rig.open()
        let agentTerminal = session.agent
        try await waitUntil(10, "the agent's terminal subscribed") { agentTerminal.isSubscribed }

        // GetOrCreateShell gives the shell slot of this engine session.
        let shell = session.getOrCreateShell()
        let terminal = shell
        XCTAssertEqual(terminal.slot, .shell)
        XCTAssertEqual(terminal.engineSessionId, rig.engineId)
        let output = TerminalOutputTap(terminal)
        try await waitUntil(15, "the shell subscribed") { terminal.isSubscribed }
        let subscribes = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalSubscribe.name, count: 2)
        XCTAssertEqual(subscribes[1].params["slot"], .string("shell"))
        XCTAssertEqual(subscribes[1].params["session_id"], .string(rig.engineId))
        try await waitUntil(15, "the shell's prompt") { output.contains("shell> ") }

        // The shell is a process of the engine.
        try rig.type("echo pid=$$ marca_$((6*7))\r", into: terminal)
        try await waitUntil(10, "the shell runs the command") { output.contains("marca_42") }
        let pidText = try XCTUnwrap(output.text.components(separatedBy: "pid=").last?
            .prefix { $0.isNumber })
        let pid = try XCTUnwrap(pid_t(pidText), "the shell's pid in «\(output.text)»")
        XCTAssertTrue(rig.harness.descendants().contains { $0.pid == pid }, "the shell (pid \(pid)) descends from the engine")
        XCTAssertNotEqual(pid, getpid())

        // Its size follows the view (it typed last, so it drives: terminal.resize).
        terminal.resize(cols: 90, rows: 25)
        try await waitUntil(10, "the shell's new size went out") {
            (rig.rpcs.calls(RPCMethods.TerminalResize.name) + rig.rpcs.calls(RPCMethods.TerminalDrive.name))
                .contains { $0.params["slot"] == .string("shell") && $0.params["cols"] == .int(90) && $0.params["rows"] == .int(25) }
        }
        try rig.type("stty size\r", into: terminal)
        try await waitUntil(10, "the shell's PTY is 90×25") { output.contains("25 90") }

        // The shell exits: terminal.closed ends its terminal and its session, and the
        // agent's terminal stays.
        try rig.type("exit\r", into: terminal)
        try await waitUntil(10, "terminal.closed ends the shell's terminal") { !terminal.isRunning }
        XCTAssertFalse(terminal.wantsSubscription)
        XCTAssertFalse(terminal.isSubscribed)
        try await waitUntil(5, "the shell's session ended as a PTY's exit") { !shell.isRunning }
        XCTAssertTrue(agentTerminal.isSubscribed, "the agent's terminal goes on")
        XCTAssertTrue(agentTerminal.isRunning)
        XCTAssertNotNil(rig.session, "the session stays open")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalUnsubscribe.name), 0)
    }

    // MARK: Lifecycle and restart

    /// The lifecycle turn, by prompt (every agent run counts its turns from one again):
    /// «trabaja» works until the cancel's Escape; any other is the default turn.
    static let lifecycleScript = SessionAgentScript(turns: [[
        ["prompt_cases": ["trabaja": [SessionAgentScript.say("trabajando")]
                            + SessionAgentScript.workUntilEscape(otherwise: [SessionAgentScript.say("no debería llegar"),
                                                                             SessionAgentScript.stop])],
         "default": SessionAgentScript.echo] as [String: Any],
    ]])

    /// Cancelling a turn is `session.cancel`; closing is `session.close`
    /// and lets go of the terminal; opening it again is `session.start`, which resumes the
    /// same agent session; clearing is `session.clear`, never a typed `/clear`, and the app
    /// takes the agent session the engine then reports. A prompt works after each.
    func testCancelCloseReopenAndClearAreTheEngineRPCs() async throws {
        let rig = try await sessionRig(script: Self.lifecycleScript)
        var (session, provider) = try await rig.open()
        let agentId = try XCTUnwrap(provider.session(rig.sessionId)?.agentSessionID)
        XCTAssertEqual(rig.agentStarts().count, 1)

        // Cancel a turn in progress.
        rig.sendPrompt("trabaja", isVoice: false)
        try await waitUntil(15, "the turn is working") {
            rig.hasReply("trabajando") && rig.snapshot?.isProcessing == true
        }
        var mark = rig.events.count
        rig.dispatcher.dispatch(.cancelExecution(sessionId: rig.sessionId))
        let cancel = try await rig.rpcs.waitForRPCs(RPCMethods.SessionCancel.name, count: 1)[0]
        XCTAssertEqual(cancel.params["session_id"], .string(rig.engineId))
        try await waitUntil(10, "the agent's turn interrupted by the engine's Escape") { rig.harness.fakeClaudeLog().contains("turn interrupted") }
        try await rig.waitForIdle()
        XCTAssertTrue(rig.events(since: mark).contains(.userCancelled), "\(rig.events(since: mark))")
        XCTAssertFalse(rig.hasReply("no debería llegar"))
        rig.sendPrompt("sigue", isVoice: false)
        try await rig.waitForReply("Received: sigue")

        // Close it from the app.
        let terminal = session.agent
        XCTAssertTrue(terminal.isSubscribed)
        rig.manager.closeSession(session)
        let close = try await rig.rpcs.waitForRPCs(RPCMethods.SessionClose.name, count: 1)[0]
        XCTAssertEqual(close.params["session_id"], .string(rig.engineId))
        try await waitUntil(10, "stopped in the engine") { try await rig.other.engineSession(rig.engineId)?.status == .stopped }
        try await waitUntil(10, "closed in the app") { rig.session == nil }
        try await waitUntil(10, "the app's mirror says stopped") {
            rig.manager.engineHost?.session(rig.sessionId)?.status == .stopped
        }
        XCTAssertTrue(rig.manager.sidebar.sessions.contains { $0.id == rig.sessionId }, "closed, not gone")
        XCTAssertFalse(terminal.wantsSubscription, "its terminal let go")
        XCTAssertFalse(terminal.isSubscribed)
        XCTAssertFalse(terminal.isRunning)

        // Open it again: session.start resumes the same agent session.
        mark = rig.events.count
        (session, provider) = try await rig.open()
        let start = try await rig.rpcs.waitForRPCs(RPCMethods.SessionStart.name, count: 1)[0]
        XCTAssertEqual(start.params["session_id"], .string(rig.engineId))
        XCTAssertEqual(provider.session(rig.sessionId)?.agentSessionID, agentId, "resumed, not new")
        XCTAssertEqual(rig.snapshot?.agentSessionId, agentId)
        XCTAssertEqual(rig.agentStarts().last.map { $0.contains("start --resume \(agentId)") }, true,
                       "the agent resumed its conversation: \(rig.agentStarts())")
        XCTAssertTrue(rig.events(since: mark).contains { event in
            if case .agentSessionStarted(let info) = event { return info.agentSessionId == agentId }
            return false
        }, "agentSessionStarted with the same agent session: \(rig.events(since: mark))")
        try await waitUntil(10, "its terminal is back") { session.agent.isSubscribed == true }
        rig.sendPrompt("de vuelta", isVoice: false)
        try await rig.waitForReply("Received: de vuelta")

        // Clear it: session.clear, nothing typed; the app takes the agent session the
        // engine reports after it.
        mark = rig.events.count
        let typed = rig.promptsTyped()
        let clears = rig.agentClears()
        rig.manager.actions.clearSession(rig.sessionId)
        let clear = try await rig.rpcs.waitForRPCs(RPCMethods.SessionClear.name, count: 1)[0]
        XCTAssertEqual(clear.params["session_id"], .string(rig.engineId))
        try await waitUntil(15, "the engine cleared the agent") { rig.agentClears() == clears + 1 }
        try await waitUntil(15, "running again") {
            rig.provider?.session(rig.sessionId)?.status == .running && rig.provider?.session(rig.sessionId)?.activity == .idle
        }
        let engineAfterClear = try await rig.other.engineSession(rig.engineId)
        let clearedId = try XCTUnwrap(engineAfterClear?.agentSessionID)
        try await waitUntil(10, "the app takes the engine's agent session") {
            rig.snapshot?.agentSessionId == clearedId
                && rig.manager.sidebar.sessions.first { $0.id == rig.sessionId }?.agentSessionId == clearedId
        }
        XCTAssertTrue(rig.events(since: mark).contains { event in
            if case .agentSessionStarted(let info) = event { return info.agentSessionId == clearedId }
            return false
        }, "\(rig.events(since: mark))")
        XCTAssertEqual(rig.promptsTyped(), typed, "no /clear typed")
        XCTAssertFalse(rig.harness.fakeClaudeLog().contains("/clear"))
        try await waitUntil(10, "its terminal is back") { session.agent.isSubscribed == true }
        rig.sendPrompt("tras limpiar", isVoice: false)
        try await rig.waitForReply("Received: tras limpiar")

        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSend.name), 4)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionCancel.name), 1)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionClose.name), 1)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionStart.name), 1)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionClear.name), 1)
        let errors = [L10n.engineActionNotConnected, L10n.engineActionSessionNotRunning]
        XCTAssertTrue(rig.infoMessages().allSatisfy { !errors.contains($0) }, "\(rig.infoMessages())")
    }

    /// Creating a session from the app is `session.create` and the app
    /// uses the engine's id; deleting it is `session.delete` and the app deletes nothing of
    /// its own; sessions another client creates or deletes come and go without a restart.
    func testSessionsAreCreatedAndDeletedInTheEngine() async throws {
        let rig = try await sessionRig()
        try await waitUntil(10, "the engine's session in the app") {
            rig.manager.sidebar.sessions.contains { $0.id == rig.sessionId }
        }
        let stored = SessionStore.shared.loadSessions()
        let root = try XCTUnwrap(rig.project.rootDirectory)

        // Create from the app.
        let localId = UUID()
        rig.manager.actions.createSession(config: SessionSnapshot(
            id: localId, name: "nueva", workingDirectory: URL(fileURLWithPath: root, isDirectory: true),
            type: .agent, projectId: rig.project.id))
        let create = try await rig.rpcs.waitForRPCs(RPCMethods.SessionCreate.name, count: 1)[0]
        XCTAssertEqual(create.params["project_id"], .string(EngineID.wire(rig.project.id)))
        XCTAssertEqual(create.params["name"], .string("nueva"))
        var created: KoeWire.Session?
        try await waitUntil(10, "the engine has it") {
            created = try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
                .sessions.first { $0.name == "nueva" }
            return created != nil
        }
        let createdId = try XCTUnwrap(created.flatMap { UUID(uuidString: $0.id) })
        XCTAssertNotEqual(createdId, localId, "the engine's id, not the app's")
        try await waitUntil(10, "the app shows it with the engine's id") {
            rig.manager.sidebar.sessions.contains { $0.id == createdId && $0.projectId == rig.project.id }
        }
        XCTAssertFalse(rig.manager.sidebar.sessions.contains { $0.id == localId })
        try await waitUntil(20, "it opens and runs") {
            rig.manager.mounted.contains { $0.id == createdId } &&
                rig.manager.engineHost?.session(createdId)?.status == .running
        }

        // Delete it from the app.
        let config = try XCTUnwrap(rig.manager.sidebar.sessions.first { $0.id == createdId })
        XCTAssertFalse(rig.manager.sidebar.isMainSession(config))
        rig.manager.actions.deleteSession(config)
        let delete = try await rig.rpcs.waitForRPCs(RPCMethods.SessionDelete.name, count: 1)[0]
        XCTAssertEqual(delete.params["session_id"], .string(EngineID.wire(createdId)))
        try await waitUntil(10, "gone from the engine") {
            try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
                .sessions.allSatisfy { $0.id.lowercased() != EngineID.wire(createdId) }
        }
        try await waitUntil(10, "gone from the app") {
            !rig.manager.sidebar.sessions.contains { $0.id == createdId }
                && !rig.manager.mounted.contains { $0.id == createdId }
                && rig.state.sessions[createdId] == nil
        }
        XCTAssertEqual(SessionStore.shared.loadSessions(), stored, "the app's store is untouched")
        XCTAssertTrue(FileManager.default.fileExists(atPath: root), "no folder deleted")

        // Another client's sessions come and go, open or not, with no rpc of the app.
        let theirs = try await rig.other.call(RPCMethods.SessionCreate.self,
                                              .init(projectID: EngineID.wire(rig.project.id), name: "de otro"),
                                              timeout: .seconds(10)).session
        let theirId = try XCTUnwrap(UUID(uuidString: theirs.id))
        try await waitUntil(10, "another client's session appears") {
            rig.manager.sidebar.sessions.first { $0.id == theirId }?.name == "de otro"
        }
        _ = try await rig.other.call(RPCMethods.SessionDelete.self, .init(sessionID: theirs.id), timeout: .seconds(10))
        try await waitUntil(10, "and disappears") { !rig.manager.sidebar.sessions.contains { $0.id == theirId } }

        try await rig.open()
        _ = try await rig.other.call(RPCMethods.SessionDelete.self, .init(sessionID: rig.engineId), timeout: .seconds(10))
        try await waitUntil(10, "an open session another client deletes closes and goes") {
            rig.session == nil && !rig.manager.sidebar.sessions.contains { $0.id == rig.sessionId }
        }

        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionCreate.name), 1)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionDelete.name), 1)
        XCTAssertEqual(SessionStore.shared.loadSessions(), stored, "the app's store is untouched")
    }

    /// The engine dies and comes back on the same data: the app reconnects,
    /// reloads (a new boot), shows the same sessions with the engine's state, its open
    /// terminal subscribes again, and a prompt works as before. The project's sessions are
    /// the engine's, by id: its main session, made with the project, the rig's and a second.
    func testTheEngineDiesAndTheAppComesBackToTheSameSessions() async throws {
        let rig = try await sessionRig()
        let second = try await rig.other.call(RPCMethods.SessionCreate.self,
                                              .init(projectID: EngineID.wire(rig.project.id), name: "segunda"),
                                              timeout: .seconds(10)).session
        let secondId = try XCTUnwrap(UUID(uuidString: second.id))
        let (session, provider) = try await rig.open()
        let terminal = session.agent
        try await waitUntil(10, "the terminal subscribed") { terminal.isSubscribed }
        rig.sendPrompt("antes", isVoice: false)
        try await rig.waitForReply("Received: antes")
        let agentId = try XCTUnwrap(provider.session(rig.sessionId)?.agentSessionID)

        func engineSessions() -> [SessionSnapshot] {
            rig.manager.sidebar.sessions.filter { $0.projectId == rig.project.id }.sorted { $0.id.uuidString < $1.id.uuidString }
        }
        // The project's sessions as the engine lists them, by id.
        let listed = try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            .filter { $0.projectID?.lowercased() == EngineID.wire(rig.project.id).lowercased() }
        let theEngines = Set(listed.compactMap { UUID(uuidString: $0.id) })
        XCTAssertTrue(theEngines.isSuperset(of: [rig.sessionId, secondId]), "the rig's session and the second: \(theEngines)")
        try await waitUntil(10, "the engine's sessions of the project in the app") {
            Set(engineSessions().map(\.id)) == theEngines
        }
        let before = engineSessions()
        let subscribes = rig.rpcs.count(RPCMethods.TerminalSubscribe.name)

        let lifecycle = LifecycleLog()
        await lifecycle.follow(rig.client)

        try rig.harness.kill()
        try await waitUntil(10, "the app sees the engine gone") {
            lifecycle.events.contains { if case .disconnected = $0 { return true } else { return false } }
        }
        try rig.harness.start()
        try await waitUntil(20, "the app reconnects and reloads") {
            lifecycle.events.contains(.reloadNeeded(.newBoot))
                && lifecycle.events.contains { if case .connected = $0 { return true } else { return false } }
        }

        // A dormant session is open without a live agent. Compare the new list with
        // this boot's state and check conversation continuity once the detail opens.
        let restored = try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            .filter { EngineID.app($0.id).map(theEngines.contains) == true }
        XCTAssertEqual(restored.count, theEngines.count)
        try await waitUntil(20, "the app has the restored engine list") {
            restored.allSatisfy { wire in
                guard let id = EngineID.app(wire.id), let row = rig.manager.engineHost?.session(id) else { return false }
                return row.status == wire.status && row.dormant == wire.dormant && row.agentSessionID == wire.agentSessionID
            }
        }
        let after = engineSessions()
        XCTAssertEqual(after.map(\.id), before.map(\.id), "the same sessions")
        XCTAssertEqual(after.map(\.name), before.map(\.name))
        XCTAssertEqual(after.map(\.agentSessionId), restored.sorted { $0.id < $1.id }.map(\.agentSessionID))
        XCTAssertNotNil(rig.state.sessions[rig.sessionId])
        XCTAssertTrue(rig.session === session, "the open session stays open")

        // This rig has no SwiftUI detail to request the visible session.
        if rig.manager.engineHost?.session(rig.sessionId)?.dormant == true {
            _ = try await rig.client.call(RPCMethods.SessionStart.self, .init(sessionID: rig.engineId, ifOpen: true))
        }
        try await waitUntil(20, "visible agent resumed") {
            rig.provider?.session(rig.sessionId)?.status == .running && rig.provider?.session(rig.sessionId)?.dormant != true
                && rig.provider?.session(rig.sessionId)?.activity == .idle && rig.provider?.session(rig.sessionId)?.agentSessionID == agentId
        }
        XCTAssertEqual(rig.provider?.session(rig.sessionId)?.agentSessionID, agentId, "the same agent session")
        try await waitUntil(10, "the terminal subscribed again") {
            terminal.isSubscribed && rig.rpcs.count(RPCMethods.TerminalSubscribe.name) > subscribes
        }

        rig.sendPrompt("después", isVoice: false)
        try await rig.waitForReply("Received: después")
        XCTAssertEqual(rig.messages(.user).filter { $0.text == "después" }.count, 1)
        let errors = [L10n.engineActionNotConnected, L10n.engineActionSessionNotRunning]
        XCTAssertTrue(rig.infoMessages().allSatisfy { !errors.contains($0) }, "\(rig.infoMessages())")
    }

    // MARK: Helpers

    /// Waits for a permission card of `tool` (no question) and checks it is the engine's
    /// pending prompt as the app shows it. Returns the engine's pending prompt.
    private func waitForCard(_ rig: SessionRig, tool: String, since mark: Int,
                             file: StaticString = #filePath, line: UInt = #line) async throws -> PendingPermission {
        try await waitUntil(15, "the \(tool) card") {
            rig.snapshot?.isWaitingPermission == true && rig.provider?.session(rig.sessionId)?.pendingPermission != nil
        }
        let pending = try XCTUnwrap(rig.provider?.session(rig.sessionId)?.pendingPermission, file: file, line: line)
        XCTAssertEqual(pending.tool, tool, file: file, line: line)
        XCTAssertNil(pending.question, file: file, line: line)
        let requests = rig.permissionRequests(since: mark)
        XCTAssertEqual(requests.count, 1, "one permissionRequested: \(requests)", file: file, line: line)
        XCTAssertEqual(requests.first?.message, EngineText.display(pending.message), file: file, line: line)
        XCTAssertEqual(requests.first?.allowAlways, pending.allowAlways, file: file, line: line)
        XCTAssertEqual(rig.snapshot?.pendingPermissionMessage, EngineText.display(pending.message), file: file, line: line)
        XCTAssertFalse(EngineText.display(pending.message).isEmpty, file: file, line: line)
        XCTAssertEqual(rig.snapshot?.pendingPermissionRequestId, pending.requestID, file: file, line: line)
        return pending
    }

    /// Waits for the two-part question's card.
    private func waitForQuestion(_ rig: SessionRig, since mark: Int,
                                 file: StaticString = #filePath, line: UInt = #line) async throws {
        try await waitUntil(15, "the question's card") {
            rig.snapshot?.pendingAskUserQuestion != nil && rig.provider?.session(rig.sessionId)?.pendingPermission?.question != nil
        }
        let question = try XCTUnwrap(rig.snapshot?.pendingAskUserQuestion, file: file, line: line)
        XCTAssertEqual(question.questions.count, 2, file: file, line: line)
        XCTAssertEqual(question.currentIndex, 0, file: file, line: line)
        XCTAssertEqual(question.questions.first?.question, "¿Pregunta 1?", file: file, line: line)
        XCTAssertEqual(rig.permissionRequests(since: mark).count, 1, file: file, line: line)
    }
}

// MARK: The engine's alert of a permission

/// The notification centre of the alert scenario: what is up, by identifier.
private actor ScenarioAlertCenter: AlertNotificationCenter {
    private(set) var up: [String: AlertNotification] = [:]
    private(set) var added: [AlertNotification] = []

    func current() -> [PresentedAlertNotification] {
        up.values.map {
            PresentedAlertNotification(identifier: $0.identifier,
                                       engineID: $0.userInfo[PushNotifications.Key.engineID],
                                       alertID: $0.userInfo[PushNotifications.Key.alertID])
        }
    }

    func add(_ notification: AlertNotification) {
        up[notification.identifier] = notification
        added.append(notification)
    }

    func remove(_ identifiers: [String]) {
        for id in identifiers { up[id] = nil }
    }
}

@MainActor
extension EngineScenarios {
    /// A session's permission is the engine's alert: the app's presenter shows it once, with Allow,
    /// Deny and Open; Allow from the notification is one `permission.answer` to the session's
    /// engine, without opening anything, and the action ends when the engine answers; the turn
    /// goes on, and the engine's `alert.removed` takes the notification down.
    func testAPermissionAlertAnsweredFromItsNotificationIsWithdrawn() async throws {
        let rig = try await sessionRig(script: Self.permissionsScript)

        // The app's alert path: a client, its feed and the presenter.
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(100)
        let alerts = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: rig.harness.socketPath),
            client: ClientInfo(kind: .macApp, deviceName: "alerts", appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing))
        addTeardownBlock { await alerts.disconnect() }
        let alertRPCs = SessionRPCLog()
        await alerts.setRPCObserver(alertRPCs.observer)
        let connected = await alerts.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        let center = ScenarioAlertCenter()
        let presenter = EngineAlertPresenter(center: center, shown: ShownAlerts(storage: InMemoryShownAlertsStorage()),
                                             builder: PushAlertContentBuilder(language: "en"))
        let feed = EngineAlertFeed(engine: { alerts }) { list in
            await presenter.present(list, namesEngine: false)
        }
        addTeardownBlock { @MainActor in feed.stop() }

        _ = try await rig.open()
        rig.sendPrompt("lista", isVoice: false)
        var shown: AlertNotification?
        try await waitUntil(20, "the permission's notification") {
            shown = await center.up.values.first { $0.category.identifier == AlertReplies.Category.permission }
            return shown != nil
        }
        let notification = try XCTUnwrap(shown)
        let alertID = try XCTUnwrap(notification.userInfo[PushNotifications.Key.alertID])
        XCTAssertEqual(notification.userInfo[PushNotifications.Key.sessionID], rig.engineId)
        XCTAssertEqual(notification.category.actions.map(\.identifier),
                       [AlertReplies.Action.allow, AlertReplies.Action.deny, AlertReplies.Action.open])
        var added = await center.added
        XCTAssertEqual(added.filter { $0.userInfo[PushNotifications.Key.alertID] == alertID }.count, 1,
                       "one notification for the alert")

        // Allow, from the notification: the responder ends when the engine has answered.
        let responder = AlertReplyResponder(engine: { _ in alerts }, center: center)
        let outcome = await responder.respond(action: AlertReplies.Action.allow, title: notification.title,
                                              userInfo: notification.userInfo)
        XCTAssertEqual(outcome, .answered)
        let answer = try XCTUnwrap(alertRPCs.calls(RPCMethods.PermissionAnswer.name).first,
                                   "the permission.answer went before the action ended")
        XCTAssertEqual(answer.params["session_id"], .string(rig.engineId))
        XCTAssertEqual(answer.params["decision"], .string("allow"))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PermissionAnswer.name), 0, "the app's session did not answer")
        try await rig.waitForReply("Listado")

        try await waitUntil(15, "the engine withdrew the permission's notification") {
            await !center.up.values.contains { $0.userInfo[PushNotifications.Key.alertID] == alertID }
        }
        added = await center.added
        XCTAssertFalse(added.contains { $0.threadIdentifier == "answer-failed" }, "no failure notification")
        XCTAssertEqual(added.filter { $0.userInfo[PushNotifications.Key.alertID] == alertID }.count, 1)
    }
}
