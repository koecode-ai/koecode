// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// «Lo que te espera»: one engine's list follows `waiting.changed`, and the board reunites the
/// lists of every connected engine, newest first, with its counter, the engine's name when there
/// are several, and the escalations' answers sent to their own engine.
@MainActor
final class EngineWaitingTests: XCTestCase {
    func testSendingKeepsOptionHeight() {
        for recommended in [true, false] {
            for size in [DynamicTypeSize.large, .accessibility1] {
                let option = UserDecision.Option(label: "Use another payment provider for this project",
                                                 detail: recommended ? "Keep the current account" : nil)
                func height(sending: Bool) -> CGFloat {
                    let view = DecisionOptionLabel(option: option, recommended: recommended, sending: sending)
                        .frame(width: 300)
                        .dynamicTypeSize(size)
                    return NSHostingView(rootView: view).fittingSize.height
                }
                let before = height(sending: false)
                XCTAssertGreaterThan(before, 0)
                XCTAssertEqual(before, height(sending: true))
            }
        }
    }


    private func event(_ message: Message) -> EngineEvent {
        EngineEvent(seq: 1, message: message)
    }

    private func waiting(_ id: String, since: Int64, reason: AlertReason = .question,
                         decision: String? = nil) -> KoeWire.Alert {
        var alert = testAlert(id: id, reason: reason)
        alert.since = since
        alert.decisionID = decision
        return alert
    }

    private func list(_ engine: String, _ alerts: [KoeWire.Alert]) -> EngineWaitingList {
        EngineWaitingList(alerts: alerts, engineID: engine, engineName: engine.uppercased())
    }

    private let noAnswer: EngineWaitingBoard.Answerer = { _ in }
    /// An escalation's id as the engine writes it (a lower-case UUID).
    private let decision = UUID().uuidString.lowercased()

    // MARK: One engine's list

    func testAChangeReplacesTheWholeList() {
        var list = list("e", [waiting("a", since: 1)])
        let changed = [waiting("b", since: 2), waiting("a", since: 1)]
        XCTAssertEqual(list.apply(event(.waitingChanged(WaitingChanged(alerts: changed)))), .changed)
        XCTAssertEqual(list.alerts.map(\.id), ["b", "a"])
        XCTAssertEqual(list.apply(event(.waitingChanged(WaitingChanged(alerts: changed)))), .unchanged)
        XCTAssertEqual(list.apply(event(.waitingChanged(WaitingChanged(alerts: [])))), .changed)
        XCTAssertTrue(list.alerts.isEmpty, "a resolved item leaves without a reload")
    }

    func testBeforeTheFirstListAChangeAppliesNothing() {
        var list = EngineWaitingList()
        XCTAssertFalse(list.isLoaded)
        XCTAssertEqual(list.apply(event(.waitingChanged(WaitingChanged(alerts: [waiting("a", since: 1)])))), .unchanged)
        XCTAssertTrue(list.alerts.isEmpty)
    }

    // MARK: The bell

    /// The one rule of the bell: a session that finished unseen, or that is itself stopped by its
    /// permission, question or block. What Koe asks and a stopped plan ring no session, also when
    /// they name one, and what stands for several sessions has the bell of any of them.
    func testTheBellOfASession() {
        let session = UUID(), other = SessionSnapshot(id: UUID())
        let seen = SessionSnapshot(id: session)
        var finished = seen
        finished.agentFinishedWhileAway = true
        let cases: [(AlertReason?, SessionBellReason?)] = [
            (nil, nil), (.permission, .waiting), (.question, .waiting), (.blocked, .waiting),
            (.escalation, nil), (.planNeedsYou, nil), (.koeMessage, nil), (.unknown("new"), nil),
        ]
        for (reason, bell) in cases {
            let board = EngineWaitingBoard()
            let alerts: [KoeWire.Alert] = reason.map { reason -> [KoeWire.Alert] in
                var alert = waiting("a", since: 1, reason: reason, decision: reason == .escalation ? decision : nil)
                alert.sessionID = EngineID.wire(session)
                return [alert]
            } ?? []
            board.received(list("e", alerts), from: UUID(), answer: noAnswer)
            XCTAssertEqual(board.bell(of: [seen]), bell, "\(String(describing: reason))")
            XCTAssertEqual(board.bell(of: [other, seen]), bell, "\(String(describing: reason)), with another")
            XCTAssertEqual(board.bell(of: [finished]), bell ?? .finished, "\(String(describing: reason)), finished")
            XCTAssertNil(board.bell(of: [other]))
        }
    }

    /// A session of another engine may have an alias here, and the same id on its own engine.
    func testTheBellIsOfTheSessionOfItsEngine() {
        let id = UUID(), engine = UUID()
        let here = SessionSnapshot(id: id), there = SessionSnapshot(id: EngineSessionAliases.alias(of: id, engine: engine))
        var alert = waiting("a", since: 1)
        alert.sessionID = EngineID.wire(id)
        let board = EngineWaitingBoard(), key = UUID()
        board.received(list("there", [alert]), from: key,
                       appSession: { EngineID.app($0).map { EngineSessionAliases.alias(of: $0, engine: engine) } }, answer: noAnswer)
        XCTAssertNil(board.bell(of: [here]))
        XCTAssertEqual(board.bell(of: [there]), .waiting)
        board.received(list("there", []), from: key, answer: noAnswer)
        XCTAssertNil(board.bell(of: [there]), "answered")
    }

    // MARK: The board

    func testTheBoardShowsTheNewestFirstWithItsCounter() {
        let board = EngineWaitingBoard()
        XCTAssertEqual(board.count, 0)
        XCTAssertFalse(board.isAvailable)
        board.received(list("e", [waiting("new", since: 30), waiting("mid", since: 20), waiting("old", since: 10)]),
                       from: UUID(), answer: noAnswer)
        XCTAssertTrue(board.isAvailable)
        XCTAssertEqual(board.count, 3)
        XCTAssertEqual(board.items.map(\.alert.id), ["new", "mid", "old"],
                       "the most recent on top, the oldest at the bottom")
        XCTAssertFalse(board.namesEngines, "a single engine is not named")
        XCTAssertEqual(board.items.first?.since, Date(timeIntervalSince1970: 0.03))
    }

    func testSeveralEnginesAreReunitedNewestFirstAndNamed() {
        let board = EngineWaitingBoard()
        board.received(list("a", [waiting("a2", since: 40), waiting("a1", since: 10)]), from: UUID(), answer: noAnswer)
        board.received(list("b", [waiting("b1", since: 25), waiting("x", since: 10)]), from: UUID(), answer: noAnswer)
        XCTAssertEqual(board.items.map(\.id), ["a/a2", "b/b1", "a/a1", "b/x"])
        XCTAssertTrue(board.namesEngines)
        XCTAssertEqual(board.items.map(\.engineName), ["A", "B", "A", "B"])
        XCTAssertEqual(board.count, 4)
    }

    func testTheSameAlertIDOnTwoEnginesIsTwoItems() {
        let board = EngineWaitingBoard()
        board.received(list("a", [waiting("same", since: 1)]), from: UUID(), answer: noAnswer)
        board.received(list("b", [waiting("same", since: 1)]), from: UUID(), answer: noAnswer)
        XCTAssertEqual(Set(board.items.map(\.id)), ["a/same", "b/same"])
    }

    func testAnEngineThatGoesAwayTakesItsItemsWithIt() {
        let board = EngineWaitingBoard()
        let first = UUID()
        board.received(list("a", [waiting("a1", since: 1)]), from: first, answer: noAnswer)
        board.received(list("b", [waiting("b1", since: 2)]), from: UUID(), answer: noAnswer)
        board.forget(first)
        XCTAssertEqual(board.items.map(\.id), ["b/b1"])
        XCTAssertFalse(board.namesEngines)
    }

    func testAnEngineThatDoesNotServeTheListIsTakenOut() {
        let board = EngineWaitingBoard()
        let key = UUID()
        board.received(list("a", [waiting("a1", since: 1)]), from: key, answer: noAnswer)
        board.received(EngineWaitingList(), from: key, answer: noAnswer)
        XCTAssertTrue(board.items.isEmpty)
        XCTAssertFalse(board.isAvailable)
    }

    func testANewListOfTheSameEngineReplacesItsItems() {
        let board = EngineWaitingBoard()
        let key = UUID()
        board.received(list("a", [waiting("a1", since: 1), waiting("a2", since: 2)]), from: key, answer: noAnswer)
        board.received(list("a", [waiting("a2", since: 2)]), from: key, answer: noAnswer)
        XCTAssertEqual(board.items.map(\.id), ["a/a2"])
    }

    // MARK: Escalations

    final class Answers: @unchecked Sendable {
        private let lock = NSLock()
        private var _calls: [DecisionAnswerParams] = []
        var calls: [DecisionAnswerParams] { lock.withLock { _calls } }
        var answer: EngineWaitingBoard.Answerer {
            { [self] params in lock.withLock { _calls.append(params) } }
        }
    }

    func testAnEscalationIsAnsweredOnItsOwnEngine() async throws {
        let board = EngineWaitingBoard()
        let onA = Answers()
        let onB = Answers()
        board.received(list("a", [waiting("q", since: 1)]), from: UUID(), answer: onA.answer)
        board.received(list("b", [waiting("esc", since: 2, reason: .escalation, decision: decision)]),
                       from: UUID(), answer: onB.answer)
        let item = try XCTUnwrap(board.items.first { $0.isEscalation })
        XCTAssertEqual(item.decisionID, UUID(uuidString: decision))

        try await board.answer(item, optionIndex: 1, text: "")
        XCTAssertTrue(onA.calls.isEmpty)
        XCTAssertEqual(onB.calls, [DecisionAnswerParams(decisionID: decision, optionIndex: 1, text: nil)])

        try await board.answer(item, optionIndex: nil, text: "use the staging one")
        XCTAssertEqual(onB.calls.last, DecisionAnswerParams(decisionID: decision, text: "use the staging one"))
    }

    func testOnlyAnEscalationIsAnswered() async throws {
        let board = EngineWaitingBoard()
        let answers = Answers()
        board.received(list("a", [waiting("q", since: 1)]), from: UUID(), answer: answers.answer)
        try await board.answer(XCTUnwrap(board.items.first), optionIndex: 0, text: nil)
        XCTAssertTrue(answers.calls.isEmpty, "a question is answered in its session, not here")
    }

    func testAnAnswerToAnEngineThatWentAwayFails() async throws {
        let board = EngineWaitingBoard()
        let key = UUID()
        board.received(list("a", [waiting("esc", since: 1, reason: .escalation,
                                          decision: decision)]),
                       from: key, answer: noAnswer)
        let item = try XCTUnwrap(board.items.first)
        board.forget(key)
        do {
            try await board.answer(item, optionIndex: 0, text: nil)
            XCTFail("the answer cannot reach a gone engine")
        } catch {
            XCTAssertEqual(error as? EngineWaitingError, .engineGone)
        }
    }

    func testARefusedAnswerThrows() async throws {
        struct Refused: Error {}
        let board = EngineWaitingBoard()
        board.received(list("a", [waiting("esc", since: 1, reason: .escalation,
                                          decision: decision)]),
                       from: UUID(), answer: { _ in throw Refused() })
        let item = try XCTUnwrap(board.items.first)
        do {
            try await board.answer(item, optionIndex: 0, text: nil)
            XCTFail("a refused answer is not taken as given")
        } catch {
            XCTAssertTrue(error is Refused)
        }
        XCTAssertEqual(board.count, 1, "the item stays until the engine's list says otherwise")
    }
}
