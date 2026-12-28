// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// `EngineSessionTranslator`: the `AppEvent`s of an engine
/// session's states and chat items, without repeats.
final class EngineSessionTranslatorTests: XCTestCase {
    static let appId = UUID()
    static let engineId = appId.uuidString.lowercased()

    static func session(rev: Int64, status: SessionStatus = .running, activity: SessionActivity = .idle,
                        agentSessionID: String? = "agent-1", turnOrigin: TurnOrigin? = nil,
                        pending: PendingPermission? = nil) -> KoeWire.Session {
        KoeWire.Session(id: engineId, rev: rev, name: "S", kind: .agent, path: "~/p", fullPath: "/tmp/p",
                          sortOrder: 0, isOrchestrator: false, agentSessionID: agentSessionID,
                          status: status, activity: activity, turnOrigin: turnOrigin,
                          activeSubagentIDs: [], pendingPermission: pending, holdingPeerMessage: false)
    }

    static func item(_ id: String, rev: Int64 = 1, kind: ChatItemKind, user: ChatUser? = nil,
                     assistant: ChatAssistant? = nil, tool: ChatTool? = nil, status: ChatStatus? = nil,
                     permission: ChatPermission? = nil, error: ChatError? = nil) -> ChatItem {
        ChatItem(id: id, sessionID: engineId, rev: rev, ts: 0, kind: kind, user: user, assistant: assistant,
                 tool: tool, permission: permission, status: status, error: error)
    }

    static let permissionText = TextType(code: "not_a_known_code_for_tests", text: "Allow Bash: ls")

    private func types(_ events: [AppEvent]) -> [AppEventType] {
        XCTAssertTrue(events.allSatisfy { $0.sessionId == Self.appId })
        return events.map(\.type)
    }

    // MARK: A turn

    func testTurnGoesProcessingThenIdleWithTheAnswerFirst() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 1))),
                       [.agentSessionStarted(info: AgentStartInfo(agentSessionId: "agent-1"))])
        t.noteSent(engineMessageId: "AAAA0000-0000-0000-0000-000000000001", appMessageId: "APP-1")

        let user = ChatUser(text: "hola", voice: false, delivery: .received)
        XCTAssertEqual(types(t.apply(chatItem: Self.item("aaaa0000-0000-0000-0000-000000000001", kind: .user, user: user))), [],
                       "a prompt this app sent is already in the chat")
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, activity: .working, turnOrigin: .user))),
                       [.processingStarted])
        var delivered = user
        delivered.delivery = .delivered
        XCTAssertEqual(types(t.apply(chatItem: Self.item("aaaa0000-0000-0000-0000-000000000001", rev: 2, kind: .user, user: delivered))),
                       [.userMessageAck(messageId: "APP-1", status: .processing)])
        XCTAssertEqual(types(t.apply(chatItem: Self.item("r1", kind: .assistant, assistant: ChatAssistant(text: "Recibido: hola")))),
                       [.agentResponse(text: "Recibido: hola", itemId: "r1")])
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 3))), [.processingFinished])
    }

    func testRepeatsGiveNothing() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1))
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, activity: .working))), [.processingStarted])
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, activity: .working))), [], "same rev")
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 1))), [], "older rev")
        let answer = Self.item("r1", rev: 3, kind: .assistant, assistant: ChatAssistant(text: "x"))
        XCTAssertEqual(types(t.apply(chatItem: answer)), [.agentResponse(text: "x", itemId: "r1")])
        XCTAssertEqual(types(t.apply(chatItem: answer)), [])
        XCTAssertEqual(types(t.apply(chatItem: Self.item("r1", rev: 4, kind: .assistant, assistant: ChatAssistant(text: "x")))), [],
                       "a later revision of the same answer is not spoken again")
    }

    func testAForeignPromptIsShownOnceWithItsOwnId() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        let user = ChatUser(text: "desde el iPhone", voice: true, delivery: .received, deviceName: "iPhone")
        XCTAssertEqual(types(t.apply(chatItem: Self.item("m1", kind: .user, user: user))),
                       [.userMessage(text: "desde el iPhone", messageId: "m1", source: .ios, isVoice: true)])
        var delivered = user
        delivered.delivery = .delivered
        XCTAssertEqual(types(t.apply(chatItem: Self.item("m1", rev: 2, kind: .user, user: delivered))),
                       [.userMessageAck(messageId: "m1", status: .processing)])
    }

    func testABackgroundTurnIsMarked() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1))
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, activity: .working, turnOrigin: .background))),
                       [.turnOriginChanged(background: true), .backgroundTurnStarted, .processingStarted])
    }

    /// Whose turn it is follows the engine on every change, also in the
    /// middle of a turn, while compacting and on the first state of a session.
    func testTheTurnsOriginIsFollowedOnEveryChange() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 1, activity: .working, turnOrigin: .background)))
            .filter { $0 != .agentSessionStarted(info: AgentStartInfo(agentSessionId: "agent-1", source: nil, model: nil)) },
                       [.turnOriginChanged(background: true), .backgroundTurnStarted, .processingStarted],
                       "a session met in a background turn")
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, activity: .working, turnOrigin: .user))),
                       [.turnOriginChanged(background: false)])
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 3, activity: .working, turnOrigin: .background))),
                       [.turnOriginChanged(background: true)], "no second backgroundTurnStarted: the voice's is the turn's start")
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 4, activity: .compacting, turnOrigin: .background))),
                       [.compactingStarted])
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 5, activity: .waitingPermission, turnOrigin: .background))).first,
                       .turnOriginChanged(background: false), "a turn that waits for the user is not background")
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 6, activity: .compacting, turnOrigin: .background))).first,
                       .turnOriginChanged(background: true))
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 7))),
                       [.turnOriginChanged(background: false), .compactingFinished, .processingFinished])
    }

    func testToolsStartAndFinishOnce() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        let running = ChatTool(toolUseID: "tu1", name: "Bash", input: ["command": .string("ls")], state: .running)
        let started = types(t.apply(chatItem: Self.item("tu1", kind: .tool, tool: running)))
        guard case .toolStarted(let tool)? = started.first, started.count == 1 else { return XCTFail("\(started)") }
        XCTAssertEqual(tool.name, "Bash")
        XCTAssertEqual(tool.toolUseId, "tu1")
        XCTAssertEqual(tool.startedAt, Date(timeIntervalSince1970: 0))
        XCTAssertEqual(tool.input, #"{"command":"ls"}"#)
        var done = running
        done.state = .failed
        let finished = types(t.apply(chatItem: Self.item("tu1", rev: 2, kind: .tool, tool: done)))
        guard case .toolFinished(let f, let success)? = finished.first, finished.count == 1 else { return XCTFail("\(finished)") }
        XCTAssertEqual(f.toolUseId, "tu1")
        XCTAssertFalse(success)
        XCTAssertEqual(types(t.apply(chatItem: Self.item("tu1", rev: 3, kind: .tool, tool: done))), [])
    }

    // MARK: Tool calls the engine approved on its own

    /// Three calls the engine approved on its own and one permission the user answered: one
    /// card, the answered one, and three marked calls. A call without `approval` (the
    /// answered one) carries no mark.
    func testAutoApprovedCallsGiveNoCardAndCarryTheMark() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        var events = t.apply(session: Self.session(rev: 1, activity: .working))
        for (index, approval) in [ToolApproval.auto, .always, .unknown("later")].enumerated() {
            let id = "auto\(index)"
            var tool = ChatTool(toolUseID: id, name: "Bash", input: ["command": .string("ls")], state: .running,
                                approval: approval)
            events += t.apply(chatItem: Self.item(id, kind: .tool, tool: tool))
            tool.state = .succeeded
            events += t.apply(chatItem: Self.item(id, rev: 2, kind: .tool, tool: tool))
        }
        let pending = PendingPermission(requestID: "r-asked", toolUseID: "asked", tool: "Bash", message: Self.permissionText, allowAlways: true)
        events += t.apply(session: Self.session(rev: 2, activity: .waitingPermission, pending: pending))
        events += t.apply(chatItem: Self.item("perm-asked", kind: .permission, permission: ChatPermission(
            requestID: "r-asked", tool: "Bash", message: Self.permissionText, toolUseID: "asked", outcome: .allowedAlways)))
        events += t.apply(session: Self.session(rev: 3, activity: .working))
        events += t.apply(chatItem: Self.item("asked", kind: .tool, tool: ChatTool(
            toolUseID: "asked", name: "Bash", input: ["command": .string("rm x")], state: .succeeded)))

        let all = types(events)
        let cards = all.filter { if case .permissionRequested = $0 { return true }; return false }
        XCTAssertEqual(cards, [.permissionRequested(permission: PermissionInfo(
            requestId: "r-asked", tool: "Bash", toolUseId: "asked", message: EngineText.display(Self.permissionText), allowAlways: true))])
        XCTAssertTrue(all.contains(.permissionResponded(requestId: "r-asked", granted: true, always: true)), "the answered card as today")
        let finished: [ToolInfo] = all.compactMap { if case .toolFinished(let tool, _) = $0 { return tool }; return nil }
        XCTAssertEqual(finished.filter(\.autoApproved).map(\.toolUseId), ["auto0", "auto1", "auto2"])
        XCTAssertEqual(finished.filter { !$0.autoApproved }.map(\.toolUseId), ["asked"])
        let started: [ToolInfo] = all.compactMap { if case .toolStarted(let tool) = $0 { return tool }; return nil }
        XCTAssertTrue(started.allSatisfy(\.autoApproved))
    }

    // MARK: Permissions and questions

    func testPermissionCardUsesTheEngineTextAndAllowAlways() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1, activity: .working))
        let pending = PendingPermission(requestID: "r-tu1", toolUseID: "tu1", tool: "Bash", message: Self.permissionText, allowAlways: false)
        let events = types(t.apply(session: Self.session(rev: 2, activity: .waitingPermission, pending: pending)))
        XCTAssertEqual(events, [.permissionRequested(permission: PermissionInfo(
            requestId: "r-tu1", tool: "Bash", toolUseId: "tu1", message: EngineText.display(Self.permissionText), allowAlways: false))])
        XCTAssertEqual(EngineText.display(Self.permissionText), "Allow Bash: ls", "an unknown code shows the engine's text")

        // Answered elsewhere (the terminal, another client): the card goes away.
        _ = t.apply(chatItem: Self.item("perm-tu1", kind: .permission, permission: ChatPermission(
            requestID: "r-tu1", tool: "Bash", message: Self.permissionText, toolUseID: "tu1", outcome: .denied)))
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 3, activity: .working))),
                       [.permissionResponded(requestId: "r-tu1", granted: false, always: false)])
    }

    func testALocalAnswerIsNotRespondedTwice() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1, activity: .working))
        let pending = PendingPermission(requestID: "r-tu1", toolUseID: "tu1", tool: "Bash", message: Self.permissionText, allowAlways: true)
        _ = t.apply(session: Self.session(rev: 2, activity: .waitingPermission, pending: pending))
        t.noteAnsweredLocally("r-tu1")
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 3, activity: .working))), [])
    }

    func testALateFailureReopensOnlyThePromptItAnswered() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        func pending(_ id: String) -> PendingPermission {
            PendingPermission(requestID: id, tool: "Bash", message: Self.permissionText, allowAlways: true)
        }
        _ = t.apply(session: Self.session(rev: 1, activity: .waitingPermission, pending: pending("first")))
        t.noteAnsweredLocally("first")
        _ = t.apply(session: Self.session(rev: 2, activity: .waitingPermission, pending: pending("second")))
        t.noteAnsweredLocally("second")
        XCTAssertNil(t.forgetLocalAnswer(to: "first"), "it waits no more")
        XCTAssertTrue(t.isPendingPermissionAnsweredLocally)
        XCTAssertEqual(t.forgetLocalAnswer(to: "second")?.requestId, "second")
        XCTAssertFalse(t.isPendingPermissionAnsweredLocally)
    }

    func testQuestionWithSeveralParts() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1, activity: .working))
        let question = Question(questions: [
            QuestionItem(question: "¿Uno?", header: "A", options: [QuestionOption(label: "sí"), QuestionOption(label: "no")]),
            QuestionItem(question: "¿Dos?", options: [QuestionOption(label: "x", description: "equis")]),
        ], currentIndex: 0, answers: [])
        let pending = PendingPermission(requestID: "r-q1", toolUseID: "q1", tool: "AskUserQuestion", message: Self.permissionText,
                                        allowAlways: false, question: question)
        let events = types(t.apply(session: Self.session(rev: 2, activity: .waitingPermission, pending: pending)))
        guard case .permissionRequested(let info)? = events.first, events.count == 1 else { return XCTFail("\(events)") }
        XCTAssertEqual(info.askUserQuestion?.questions.count, 2)
        XCTAssertEqual(info.askUserQuestion?.questions[0].header, "A")
        XCTAssertEqual(info.askUserQuestion?.questions[1].options[0].description, "equis")

        var next = question
        next.currentIndex = 1
        next.answers = [0]
        var nextPending = pending
        nextPending.question = next
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 3, activity: .waitingPermission, pending: nextPending))), [],
                       "the next part of the same question is not a new card")
    }

    // MARK: Lifecycle

    func testCancelledStatusCancelsTheTurn() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        XCTAssertEqual(types(t.apply(chatItem: Self.item("s1", kind: .status, status: ChatStatus(code: .cancelled)))),
                       [.userCancelled])
    }

    /// The newest revision of a prompt says its mark, a discarded one too.
    func testADiscardedPromptIsAcknowledgedAsDiscarded() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        let engineId = UUID().uuidString.lowercased()
        t.noteSent(engineMessageId: engineId, appMessageId: "app-1")
        func user(_ rev: Int64, _ delivery: ChatUserDelivery) -> ChatItem {
            Self.item(engineId, rev: rev, kind: .user, user: ChatUser(text: "hola", voice: false, delivery: delivery))
        }
        XCTAssertEqual(types(t.apply(chatItem: user(1, .received))), [])
        XCTAssertEqual(types(t.apply(chatItem: user(2, .discarded))),
                       [.userMessageAck(messageId: "app-1", status: .discarded)])
        XCTAssertEqual(types(t.apply(chatItem: user(3, .discarded))), [], "the same mark again says nothing")
        XCTAssertEqual(types(t.apply(chatItem: user(4, .delivered))),
                       [.userMessageAck(messageId: "app-1", status: .processing)], "the engine changed it again")
        XCTAssertEqual(types(t.apply(chatItem: user(5, .unknown("later")))),
                       [.userMessageAck(messageId: "app-1", status: .received)], "an unknown value is a sent prompt")

        // Another device's prompt, discarded: shown, then marked.
        let foreign = Self.item("other", kind: .user,
                                user: ChatUser(text: "adiós", voice: false, delivery: .discarded, deviceName: "iPad"))
        XCTAssertEqual(types(t.apply(chatItem: foreign)),
                       [.userMessage(text: "adiós", messageId: "other", source: .ios, isVoice: false),
                        .userMessageAck(messageId: "other", status: .discarded)])
    }

    func testClearAdoptsTheNewAgentSessionWithItsSource() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1))
        _ = t.apply(chatItem: Self.item("s1", kind: .status, status: ChatStatus(code: .sessionStarted, text: "clear")))
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, agentSessionID: "agent-2"))),
                       [.agentSessionStarted(info: AgentStartInfo(agentSessionId: "agent-2", source: "clear"))])
    }

    func testStoppingEndsTheTurnAndTheAgentSession() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1, activity: .working))
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, status: .stopped))),
                       [.processingFinished, .agentSessionEnded(reason: nil)])
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 3, status: .running))),
                       [.agentSessionStarted(info: AgentStartInfo(agentSessionId: "agent-1"))],
                       "started again with the same agent session")
    }

    func testFolderTrustAndDialogsAreNotIdle() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 1))
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 2, activity: .waitingFolderTrust))),
                       [.processingStarted, .folderTrustPending(isPending: true)])
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 3, activity: .waitingDialog))),
                       [.folderTrustPending(isPending: false)])
        XCTAssertEqual(types(t.apply(session: Self.session(rev: 4))), [.processingFinished])
    }

    func testReloadAppliesWhateverTheRevAndOnlyTheDifference() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        _ = t.apply(session: Self.session(rev: 9, activity: .working))
        XCTAssertEqual(types(t.reload(session: Self.session(rev: 0, activity: .working))), [],
                       "a restarted engine numbers revisions again; nothing changed")
        XCTAssertEqual(types(t.reload(session: Self.session(rev: 0, status: .stopped))),
                       [.processingFinished, .agentSessionEnded(reason: nil)])
    }

    @MainActor
    func testTerminalFallbackIsAnAppNotice() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        let text = TextType(code: "agent_terminal_unavailable", args: ["agent": .string("GitHub Copilot CLI")],
                            text: "Could not open the GitHub Copilot CLI terminal. The session continues without it.")
        let item = Self.item("fallback", kind: .error, error: ChatError(message: text))
        let events = types(t.apply(chatItem: item))
        guard case .peerMessage(let notice)? = events.first else { return XCTFail("Expected an app notice") }
        XCTAssertEqual(notice.peerName, L10n.appName)
        XCTAssertEqual(notice.text, EngineText.display(text))
        XCTAssertEqual(types(t.apply(chatItem: item)), [])
        XCTAssertEqual(HostSessionFeed.messages(for: [item]).first?.text, notice.text)
    }

    func testAnErrorItemIsTheAnswer() {
        var t = EngineSessionTranslator(appSessionId: Self.appId)
        let text = TextType(code: "not_a_known_code_for_tests", text: "rate limited")
        XCTAssertEqual(types(t.apply(chatItem: Self.item("e1", kind: .error, error: ChatError(message: text)))),
                       [.agentResponse(text: "rate limited", itemId: "e1")])
    }
}
