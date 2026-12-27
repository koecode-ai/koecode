// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The pending permission's card in the work thread: where it goes (`ChatThread.rows`,
/// `ChatThread.cardBlockId`), what the session gives it (`ObservedSession.threadPendingPermission`),
/// and what each of its buttons sends (`AnswerPermissionAction`).
@MainActor
final class ThreadPermissionCardTests: XCTestCase {
    private static let start = Date(timeIntervalSince1970: 1_000)

    private static func at(_ seconds: TimeInterval) -> Date { start.addingTimeInterval(seconds) }

    private static let prompt = ChatMessage(id: "u1", text: "Instala msw", type: .user, timestamp: at(0))

    private static func bash(_ id: String, complete: Bool = false) -> ChatMessage {
        ChatMessage.toolCall(name: "Bash", inputJSON: #"{"command":"npm install --save-dev msw"}"#, id: id,
                             success: true, isComplete: complete, timestamp: at(5))
    }

    private static func item(_ permission: ThreadPermission, id: String = "p1") -> ChatMessage {
        .thread(ChatThreadItem(id: id, timestamp: at(6), payload: .permission(permission)))
    }

    private static let pending = ThreadPermission(requestId: "r-t1", tool: "Bash", toolUseId: "t1", message: "npm install --save-dev msw")

    private static func pendingBlock(_ blocks: [ChatThreadBlock]) -> ChatThreadPendingPermission? {
        for block in blocks {
            if case .permission(let pending) = block { return pending }
        }
        return nil
    }

    // MARK: Where the card goes

    func testAnEngineWithoutTheThreadGetsTheCardAtTheEndOfTheChat() throws {
        let rows = ChatThread.rows([Self.prompt], pending: Self.pending)
        XCTAssertEqual(rows.count, 2)
        XCTAssertEqual(rows.last?.id, ChatThread.sessionPermissionRowId)
        XCTAssertEqual(rows.last?.timestamp, Self.prompt.timestamp, "no time of its own for the turn's line")

        let blocks = ChatThread.blocks(of: rows, working: true)
        let card = try XCTUnwrap(Self.pendingBlock(blocks))
        XCTAssertNil(card.call)
        XCTAssertEqual(blocks.last?.id, ChatThread.sessionPermissionRowId, "the card ends the thread")
        XCTAssertFalse(blocks.contains { if case .meta = $0 { return true } else { return false } },
                       "a turn waiting on its permission has no «Trabajando»")
        XCTAssertEqual(ChatThread.cardBlockId(in: blocks, waiting: true), ChatThread.sessionPermissionRowId)

        // «Permiso requerido» with the tool and what it asks.
        let texts = ThreadPermissionPrompt(card)
        XCTAssertEqual(texts.title, L10n.permissionRequired)
        XCTAssertEqual(texts.tool, ToolHelper.displayName("Bash"))
        XCTAssertEqual(texts.message, "npm install --save-dev msw")
        XCTAssertNil(texts.command)
        XCTAssertNil(texts.diff)
    }

    func testTheSessionsPermissionTakesItsCallsPlaceWhenTheChatHasIt() throws {
        let blocks = ChatThread.blocks(of: [Self.prompt, Self.bash("t1")], pending: Self.pending, working: true)
        XCTAssertEqual(blocks, ChatThread.blocks(of: ChatThread.rows([Self.prompt, Self.bash("t1")], pending: Self.pending),
                                                 working: true))
        let card = try XCTUnwrap(Self.pendingBlock(blocks))
        XCTAssertEqual(card.call?.id, "t1")
        XCTAssertFalse(blocks.contains { if case .steps = $0 { return true } else { return false } },
                       "the call is not a step while its permission waits")
    }

    func testAnEnginesOwnItemIsLeftAsItIs() {
        let withItem = [Self.prompt, Self.bash("t1"), Self.item(Self.pending)]
        XCTAssertEqual(ChatThread.rows(withItem, pending: Self.pending), withItem)
        // The request is told by its id, also when the agent names no call.
        let unnamed = [Self.prompt, Self.item(ThreadPermission(requestId: "r-t1", tool: "Bash", message: "npm install"))]
        XCTAssertEqual(ChatThread.rows(unnamed, pending: Self.pending), unnamed)
        // Nothing pending: nothing added.
        XCTAssertEqual(ChatThread.rows(withItem, pending: nil), withItem)
        // An answered item is not the pending request.
        let answered = [Self.prompt, Self.item(ThreadPermission(requestId: "r-t0", tool: "Bash", toolUseId: "t0", message: "ls",
                                                                outcome: .allowed), id: "p0")]
        XCTAssertEqual(ChatThread.rows(answered, pending: Self.pending).last?.id, ChatThread.sessionPermissionRowId)
    }

    func testTheCardGoesInTheLastPendingBlockAndNowhereWhileNothingWaits() {
        let blocks = ChatThread.blocks(of: [
            Self.prompt,
            Self.item(ThreadPermission(requestId: "r-t0", tool: "Bash", toolUseId: "t0", message: "ls"), id: "p0"),
            Self.item(ThreadPermission(requestId: "r-t1", tool: "Bash", toolUseId: "t1", message: "npm install"), id: "p1"),
        ], working: true)
        XCTAssertEqual(ChatThread.cardBlockId(in: blocks, waiting: true), "p1")
        XCTAssertNil(ChatThread.cardBlockId(in: blocks, waiting: false), "its answer is on the way")
        XCTAssertNil(ChatThread.cardBlockId(in: ChatThread.blocks(of: [Self.prompt], working: true), waiting: true))
    }

    // MARK: What the session gives it

    private func session(_ change: (inout SessionSnapshot) -> Void) -> ObservedSession {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.messages = [Self.prompt, Self.bash("t1")]
        snapshot.isThinking = true
        snapshot.isWaitingPermission = true
        snapshot.pendingPermissionTool = "Bash"
        snapshot.pendingPermissionRequestId = "r-t1"
        snapshot.pendingPermissionToolUseId = "t1"
        snapshot.pendingPermissionMessage = "npm install --save-dev msw"
        change(&snapshot)
        let session = ObservedSession(id: snapshot.id)
        session.sync(from: snapshot)
        return session
    }

    func testTheSessionsPendingPermissionIsTheThreadsCard() throws {
        let session = session { $0.pendingPermissionOptions = PermissionCardTests.acpOptions }
        let pending = try XCTUnwrap(session.threadPendingPermission)
        XCTAssertEqual(pending.permission, ThreadPermission(requestId: "r-t1", tool: "Bash", toolUseId: "t1",
                                                            message: "npm install --save-dev msw",
                                                            options: PermissionCardTests.acpOptions))
        XCTAssertEqual(pending.card, session.permissionCard)
        XCTAssertEqual(pending.card.buttons.map(\.title),
                       ["Permitir una vez", "Permitir siempre «npm install»", "Rechazar", "Rechazar siempre"])
        XCTAssertEqual(Self.pendingBlock(ChatThreadTests.drawn(session))?.call?.id, "t1")
    }

    func testAQuestionAndNoRequestHaveNoCardInTheThread() {
        let question = session {
            $0.pendingPermissionTool = "AskUserQuestion"
            $0.pendingAskUserQuestion = AskUserQuestionData(questions: [])
        }
        XCTAssertNil(question.threadPendingPermission, "the question's card stays over the chat")
        XCTAssertNil(Self.pendingBlock(ChatThreadTests.drawn(question)))
        let none = session {
            $0.pendingPermissionTool = nil
            $0.isWaitingPermission = false
        }
        XCTAssertNil(none.threadPendingPermission)
        XCTAssertNil(Self.pendingBlock(ChatThreadTests.drawn(none)))
    }

    /// What the voice chose shows on the thread's card, by the option of its kind.
    func testTheThreadsCardHighlightsWhatTheVoiceChose() throws {
        let cases: [(PermissionResponseSelection, [PermissionChoice], String?)] = [
            (.allow, PermissionCardTests.acpOptions, "proceed_once"),
            (.always, PermissionCardTests.acpOptions, "proceed_always"),
            (.deny, PermissionCardTests.acpOptions, "cancel"),
            (.deny, PermissionCardTests.acpWithoutRejectOnce, "never"),
            (.none, PermissionCardTests.acpOptions, nil),
            (.always, PermissionCardTests.claudeCodeOptions, "allow_always"),
        ]
        for (selection, options, expected) in cases {
            let pending = try XCTUnwrap(session {
                $0.pendingPermissionOptions = options
                $0.voiceSelectedPermissionResponse = selection
            }.threadPendingPermission)
            XCTAssertEqual(pending.card.voiceHighlightedId, expected, "\(selection) over \(options)")
        }
    }

    // MARK: What each button sends

    /// Every button of the card, pressed: the session's `respondPermission` with the option's id
    /// and its kind's decision.
    func testEachButtonSendsItsOptionAndItsDecision() {
        let sessionId = UUID()
        var sent: [AppAction] = []
        let action = AnswerPermissionAction(sessionId: sessionId) { sent.append($0) }
        let cards = [
            PermissionCard(options: PermissionCardTests.acpOptions),
            PermissionCard(options: PermissionCardTests.claudeCodeOptions),
        ]
        for card in cards {
            for button in card.buttons { action.answer(button.answer, "r-1") }
        }
        XCTAssertEqual(sent, [
            .respondPermission(sessionId: sessionId, requestId: "r-1", granted: true, always: false, optionId: "proceed_once"),
            .respondPermission(sessionId: sessionId, requestId: "r-1", granted: true, always: true, optionId: "proceed_always"),
            .respondPermission(sessionId: sessionId, requestId: "r-1", granted: false, always: false, optionId: "cancel"),
            .respondPermission(sessionId: sessionId, requestId: "r-1", granted: false, always: false, optionId: "never"),
            .respondPermission(sessionId: sessionId, requestId: "r-1", granted: true, always: false, optionId: "allow_once"),
            .respondPermission(sessionId: sessionId, requestId: "r-1", granted: true, always: true, optionId: "allow_always"),
            .respondPermission(sessionId: sessionId, requestId: "r-1", granted: false, always: false, optionId: "reject_once"),
        ])
    }
}
