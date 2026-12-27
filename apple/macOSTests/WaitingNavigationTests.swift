// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import XCTest
@testable import KoeCode

/// «Lo que te espera» as the apps show it: what each row says, where a tap goes, the escalation's
/// detail opened over the list, and «Siguiente que te necesita» walking the same list.
@MainActor
final class WaitingNavigationTests: XCTestCase {

    private let decision = UUID().uuidString.lowercased()
    private let noAnswer: EngineWaitingBoard.Answerer = { _ in }

    private func item(_ id: String, reason: AlertReason = .question, since: Int64 = 0, engine: String = "e",
                      session: String? = "s-1", plan: String? = nil, decision: String? = nil,
                      block: SessionBlockReason? = nil) -> WaitingItem {
        var alert = testAlert(id: id, reason: reason, session: session)
        alert.since = since
        alert.planID = plan
        alert.decisionID = decision
        alert.blockReason = block
        return WaitingItem(alert: alert, engineID: engine, engineName: engine.uppercased())
    }

    private func board(_ items: [WaitingItem]) -> EngineWaitingBoard {
        let board = EngineWaitingBoard()
        let byEngine = Dictionary(grouping: items, by: \.engineID)
        for (engine, items) in byEngine {
            board.received(EngineWaitingList(alerts: items.map(\.alert), engineID: engine, engineName: engine.uppercased()),
                           from: UUID(), answer: noAnswer)
        }
        return board
    }

    // MARK: The rows

    func testARowSaysWhyItWaitsWithTheBlocksReason() {
        let blocked = WaitingRowData(item("b", reason: .blocked, block: .usageLimit), namesEngines: false)
        XCTAssertEqual(blocked.reason, L10n.sessionBlockedWithReason(reason: L10n.blockReasonUsageLimit))
        XCTAssertEqual(blocked.kind, .session)
        XCTAssertEqual(WaitingRowData(item("b", reason: .blocked), namesEngines: false).reason, L10n.sessionBlocked)
        XCTAssertEqual(WaitingRowData(item("p", reason: .permission), namesEngines: false).reason, L10n.attentionPermission)
        XCTAssertEqual(WaitingRowData(item("q"), namesEngines: false).reason, L10n.attentionQuestion)
        XCTAssertEqual(WaitingRowData(item("q"), namesEngines: false).title, "Build")
    }

    func testAnEscalationAndAPlanAreToldApart() {
        let escalation = WaitingRowData(item("k", reason: .escalation, session: nil, decision: decision), namesEngines: false)
        XCTAssertEqual(escalation.kind, .escalation)
        let plan = WaitingRowData(item("p", reason: .planNeedsYou, session: nil, plan: "plan-1"), namesEngines: false)
        XCTAssertEqual(plan.kind, .plan)
        XCTAssertEqual(plan.reason, L10n.waitingReasonPlan)
    }

    /// An escalation's row is its alert as the engine words it: the topic as the title, then
    /// «Decide: …» or «Te toca: …» with the question; nothing of the app's own.
    func testAnEscalationShowsItsTopicAndTheEnginesBody() {
        func row(_ title: String, _ code: String, _ question: String, _ english: String) -> (WaitingRowData, Alert) {
            var alert = testAlert(id: code, reason: .escalation, family: .escalation, title: title,
                                  body: TextType(code: code, args: ["title": .string(question)], text: english + question),
                                  session: nil)
            alert.decisionID = decision
            return (WaitingRowData(WaitingItem(alert: alert, engineID: "e", engineName: "E"), namesEngines: false), alert)
        }
        let (choice, choiceAlert) = row("MCP por proyecto", "alert_decision", "¿Dónde se guardan?", "Decide: ")
        XCTAssertEqual(choice.title, "MCP por proyecto")
        XCTAssertEqual(choice.reason, PushAlertContentBuilder().build(choiceAlert)?.body)
        XCTAssertTrue(choice.reason.hasSuffix("¿Dónde se guardan?"), choice.reason)
        XCTAssertNotEqual(choice.reason, "¿Dónde se guardan?", "the engine's kind heads the question")
        XCTAssertNil(choice.detail)
        let (action, actionAlert) = row("Versión 2.2", "alert_action", "Reinicia la app del Mac", "Your turn: ")
        XCTAssertEqual(action.title, "Versión 2.2")
        XCTAssertEqual(action.reason, PushAlertContentBuilder().build(actionAlert)?.body)
        XCTAssertNotEqual(action.reason, choice.reason.replacingOccurrences(of: "¿Dónde se guardan?", with: "Reinicia la app del Mac"),
                          "a decision and an action are told apart by their label")
        XCTAssertNil(action.detail)
    }

    func testTheEngineIsNamedOnlyWithSeveral() {
        XCTAssertNil(WaitingRowData(item("q", engine: "mac"), namesEngines: false).engine)
        XCTAssertEqual(WaitingRowData(item("q", engine: "mac"), namesEngines: true).engine, "MAC")
    }

    func testTheCounterIsTheBoardsAndTheListIsNewestFirst() {
        let board = board([item("old", since: 10), item("new", since: 30, engine: "f"), item("mid", since: 20)])
        XCTAssertEqual(board.count, 3)
        XCTAssertEqual(board.items.map(\.alert.id), ["new", "mid", "old"])
        XCTAssertEqual(SharedSessionListFilter.inbox.accessibilityTitle(count: 3),
                       L10n.waitingAccessibilityCount(title: L10n.filterInboxSessions, count: 3))
        XCTAssertEqual(SharedSessionListFilter.inbox.accessibilityTitle(count: 0), L10n.filterInboxSessions)
    }

    // MARK: Where a tap goes

    func testATapOpensWhatItsNotificationWould() {
        XCTAssertEqual(WaitingNavigation.target(of: item("q", engine: "e", session: "s-9")),
                       .session(engineID: "e", sessionID: "s-9"))
        var plan = item("p", reason: .planNeedsYou, session: nil, plan: "plan-1")
        plan = WaitingItem(alert: { var a = plan.alert; a.projectID = "proj"; return a }(),
                           engineID: plan.engineID, engineName: plan.engineName)
        XCTAssertEqual(WaitingNavigation.target(of: plan), .plan(engineID: "e", planID: "plan-1", projectID: "proj"))
        XCTAssertEqual(WaitingNavigation.target(of: item("k", reason: .escalation, session: "s-1", decision: decision)),
                       .decision(engineID: "e", decisionID: decision))
    }

    func testASessionOrPlanGoesToThePlatformAndAnEscalationOpensItsDetail() {
        let navigation = WaitingNavigation()
        var opened: [AlertTarget] = []
        var listShown = 0
        navigation.opener = { opened.append($0) }
        navigation.showList = { listShown += 1 }

        navigation.open(item("q", session: "s-2"))
        XCTAssertEqual(opened, [.session(engineID: "e", sessionID: "s-2")])
        XCTAssertNil(navigation.escalation)

        let escalation = item("k", reason: .escalation, session: nil, decision: decision)
        navigation.open(escalation)
        XCTAssertEqual(opened.count, 1, "an escalation is not the platform's to open")
        XCTAssertEqual(listShown, 1)
        XCTAssertEqual(navigation.escalation, .init(engineID: "e", decisionID: decision))
        XCTAssertEqual(navigation.escalationItem(in: board([escalation]))?.id, escalation.id)
        XCTAssertNil(navigation.escalationItem(in: board([])), "an answered escalation closes its detail")
    }

    func testAnEscalationsNotificationOpensItsDetail() {
        let navigation = WaitingNavigation()
        navigation.open(.decision(engineID: "e", decisionID: decision.uppercased()))
        let escalation = item("k", reason: .escalation, session: nil, decision: decision)
        XCTAssertEqual(navigation.escalationItem(in: board([escalation]))?.id, escalation.id)
        XCTAssertNil(navigation.escalationItem(in: board([item("k", reason: .escalation, engine: "other",
                                                                 session: nil, decision: decision)])),
                     "the same id on another engine is another escalation")
    }

    // MARK: «Siguiente que te necesita»

    func testNextWalksTheListAndWrapsAround() {
        let items = [item("a"), item("b"), item("c")]
        XCTAssertNil(WaitingNavigation.next(in: [], after: nil))
        XCTAssertEqual(WaitingNavigation.next(in: items, after: nil)?.alert.id, "a")
        XCTAssertEqual(WaitingNavigation.next(in: items, after: items[0].id)?.alert.id, "b")
        XCTAssertEqual(WaitingNavigation.next(in: items, after: items[2].id)?.alert.id, "a")
        XCTAssertEqual(WaitingNavigation.next(in: items, after: "e/gone")?.alert.id, "a",
                       "an item that left the list starts from the top")
    }

    func testOpenNextOpensEachItemInTurn() {
        let navigation = WaitingNavigation()
        var opened: [AlertTarget] = []
        navigation.opener = { opened.append($0) }
        let board = board([item("a", since: 2, session: "s-a"), item("b", since: 1, session: "s-b")])
        navigation.openNext(in: board)
        navigation.openNext(in: board)
        navigation.openNext(in: board)
        XCTAssertEqual(opened, [.session(engineID: "e", sessionID: "s-a"),
                                .session(engineID: "e", sessionID: "s-b"),
                                .session(engineID: "e", sessionID: "s-a")])
    }

    // MARK: The escalation's detail

    func testTheDetailTakesWordsOnlyWhenTheEscalationDoes() {
        var choose = UserDecision(kind: .decision, title: "Port", context: "Which?", createdAt: Date())
        choose.answerKind = .choose
        XCTAssertTrue(EscalationDetailView.takesText(choose))
        var done = UserDecision(kind: .action, title: "Sign", context: "", createdAt: Date())
        done.answerKind = .done
        XCTAssertFalse(EscalationDetailView.takesText(done))
    }

    func testAnswerShowsTheChoiceOnceUntilAcknowledgedAndAllowsRetryAfterFailure() async throws {
        let board = EngineWaitingBoard()
        let sent = SentAnswers()
        let escalation = item("k", reason: .escalation, decision: decision)
        let detail = UserDecision(kind: .decision, title: "Port", context: "Which?", createdAt: Date())
        let source = UUID()
        let list = EngineWaitingList(alerts: [escalation.alert], engineID: "e", engineName: "E")
        board.received(list, from: source) { params in
            await sent.add(params)
            throw EngineWaitingError.engineGone
        }
        let answer = EscalationAnswer()
        var closed = false
        let first = try XCTUnwrap(answer.send(.option(1), item: escalation, decision: detail,
                                              text: "draft", board: board) { closed = true })
        XCTAssertTrue(answer.sending)
        XCTAssertEqual(answer.attempt?.choice, .option(1))
        XCTAssertNil(answer.send(.option(0), item: escalation, decision: detail, text: "", board: board) { closed = true })
        await first.value
        XCTAssertFalse(closed)
        XCTAssertFalse(answer.sending)
        XCTAssertEqual(answer.attempt?.failed, true)
        XCTAssertEqual(answer.attempt?.choice, .option(1))

        let key = WaitingNavigation.EscalationKey(engineID: "e", decisionID: decision)
        board.forget(source)
        XCTAssertEqual(answer.retained(for: key, in: board)?.decision, detail)
        board.received(.init(alerts: [], engineID: "e", engineName: "E"), from: source, answer: noAnswer)
        XCTAssertNil(answer.retained(for: key, in: board), "a fresh empty list confirms the decision is gone")

        board.received(list, from: source) { params in await sent.add(params) }
        let retry = try XCTUnwrap(answer.send(.words, item: escalation, decision: detail,
                                              text: "draft", board: board) { closed = true })
        XCTAssertFalse(closed)
        XCTAssertEqual(answer.attempt?.choice, .words)
        XCTAssertEqual(answer.attempt?.failed, false)
        await retry.value
        XCTAssertTrue(closed)
        let calls = await sent.all
        XCTAssertEqual(calls, [.init(decisionID: decision, optionIndex: 1), .init(decisionID: decision, text: "draft")])
    }

    func testAnAnswerGoesToTheItemsEngine() async throws {
        let board = EngineWaitingBoard()
        let sent = SentAnswers()
        let escalation = item("k", reason: .escalation, session: nil, decision: decision)
        board.received(EngineWaitingList(alerts: [escalation.alert], engineID: "e", engineName: "E"),
                       from: UUID(), answer: { params in await sent.add(params) })
        try await board.answer(escalation, optionIndex: 1, text: nil)
        let answers = await sent.all
        XCTAssertEqual(answers.map(\.decisionID), [decision])
        XCTAssertEqual(answers.first?.optionIndex, 1)
    }
}

private actor SentAnswers {
    private(set) var all: [DecisionAnswerParams] = []
    func add(_ params: DecisionAnswerParams) { all.append(params) }
}
