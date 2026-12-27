// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The engine of the tests: the calls an answer makes, and the error it answers with.
private actor EngineDouble: AlertReplyEngine {
    private(set) var permissions: [PermissionAnswerParams] = []
    private(set) var questions: [QuestionAnswerParams] = []
    private(set) var decisions: [DecisionAnswerParams] = []
    var failure: Error?

    func fail(with error: Error?) { failure = error }

    func answerPermission(_ params: PermissionAnswerParams) async throws {
        if let failure { throw failure }
        permissions.append(params)
    }

    func answerQuestion(_ params: QuestionAnswerParams) async throws {
        if let failure { throw failure }
        questions.append(params)
    }

    func answerDecision(_ params: DecisionAnswerParams) async throws {
        if let failure { throw failure }
        decisions.append(params)
    }
}

private actor FailureCenter: AlertNotificationCenter {
    private(set) var added: [AlertNotification] = []
    func current() -> [PresentedAlertNotification] { [] }
    func add(_ notification: AlertNotification) { added.append(notification) }
    func remove(_ identifiers: [String]) {}
}

final class AlertRepliesTests: XCTestCase {
    private typealias Key = PushNotifications.Key

    private func alert(reason: AlertReason, reply: AlertReply?, session: String? = "s-1",
                       plan: String? = nil, decision: String? = nil, project: String? = nil) -> Alert {
        var alert = testAlert(reason: reason, session: session)
        alert.reply = reply
        alert.planID = plan
        alert.decisionID = decision
        alert.projectID = project
        return alert
    }

    private func notification(of alert: Alert) throws -> AlertNotification {
        try XCTUnwrap(PushNotifications.parts(of: alert, engineID: "eng-1", engineName: "Studio", subtitle: nil))
    }

    private func actions(_ category: AlertCategory) -> [String] { category.actions.map(\.identifier) }

    // MARK: Actions of each kind

    func testPermissionOffersAllowDenyAndOpen() throws {
        let n = try notification(of: alert(reason: .permission, reply: AlertReply(kind: .permission, requestID: "r-1")))
        XCTAssertEqual(n.category.identifier, AlertReplies.Category.permission)
        XCTAssertEqual(actions(n.category), [AlertReplies.Action.allow, AlertReplies.Action.deny, AlertReplies.Action.open])
        // Allow asks to unlock; Deny does not; Open brings the app.
        XCTAssertEqual(n.category.actions.map(\.needsUnlock), [true, false, false])
        XCTAssertEqual(n.category.actions.map(\.opensApp), [false, false, true])
        XCTAssertEqual(n.userInfo[Key.requestID], "r-1")
        XCTAssertEqual(n.userInfo[Key.replyKind], "permission")
    }

    func testQuestionOffersEachOptionAndOpen() throws {
        let reply = AlertReply(kind: .question, requestID: "q-1",
                               options: [AlertReplyOption(label: "8080"), AlertReplyOption(label: "3000")])
        let n = try notification(of: alert(reason: .question, reply: reply))
        XCTAssertTrue(n.category.identifier.hasPrefix(AlertReplies.Category.optionsPrefix))
        XCTAssertEqual(n.category.actions.map(\.title), ["8080", "3000", L10n.notificationOpen])
        XCTAssertEqual(actions(n.category), ["koe.alert.option.0", "koe.alert.option.1", AlertReplies.Action.open])
        XCTAssertEqual(n.category.actions.map(\.needsUnlock), [true, true, false])
        XCTAssertEqual(n.userInfo[Key.requestID], "q-1")
        // The same options give the same category, also in the extension.
        XCTAssertEqual(AlertReplies.category(for: reply).identifier, n.category.identifier)
    }

    func testQuestionWithoutOptionsAndOtherAlertsOnlyOpen() throws {
        for reply in [AlertReply(kind: .question, requestID: "q-1"), nil, AlertReply(kind: .unknown("vote"))] {
            let n = try notification(of: alert(reason: .question, reply: reply))
            XCTAssertEqual(n.category.identifier, AlertReplies.Category.openOnly)
            XCTAssertEqual(actions(n.category), [AlertReplies.Action.open])
        }
    }

    func testEscalationOffersItsOptionsOrDone() throws {
        let options = AlertReply(kind: .decision, options: [AlertReplyOption(label: "Approve the series", id: "approve_series"),
                                                            AlertReplyOption(label: "Not yet", id: "not_yet")])
        let n = try notification(of: alert(reason: .escalation, reply: options, decision: "d-1"))
        // The engine's own options are labelled in the device's language.
        XCTAssertEqual(n.category.actions.map(\.title),
                       [L10n.alertOptionApproveSeries, L10n.alertOptionNotYet, L10n.notificationOpen])
        let done = try notification(of: alert(reason: .escalation, reply: AlertReply(kind: .action), decision: "d-1"))
        XCTAssertEqual(actions(done.category), [AlertReplies.Action.done, AlertReplies.Action.open])
        XCTAssertEqual(done.category.actions.first?.needsUnlock, true)
    }

    // MARK: The call each action makes

    private func respond(_ action: String, to alert: Alert, engine: EngineDouble,
                         center: FailureCenter = FailureCenter()) async throws -> AlertReplyResponder.Outcome {
        let n = try notification(of: alert)
        let responder = AlertReplyResponder(engine: { id in id == "eng-1" ? engine : nil }, center: center)
        return await responder.respond(action: action, title: n.title, userInfo: n.userInfo)
    }

    func testAllowAndDenySendPermissionAnswer() async throws {
        let engine = EngineDouble()
        let permission = alert(reason: .permission, reply: AlertReply(kind: .permission, requestID: "r-1"))
        let allowed = try await respond(AlertReplies.Action.allow, to: permission, engine: engine)
        let denied = try await respond(AlertReplies.Action.deny, to: permission, engine: engine)
        XCTAssertEqual(allowed, .answered)
        XCTAssertEqual(denied, .answered)
        let sent = await engine.permissions
        XCTAssertEqual(sent, [PermissionAnswerParams(sessionID: "s-1", requestID: "r-1", decision: .allow),
                              PermissionAnswerParams(sessionID: "s-1", requestID: "r-1", decision: .deny)])
    }

    func testOptionSendsQuestionAnswerWithQuestionID() async throws {
        let engine = EngineDouble()
        let reply = AlertReply(kind: .question, requestID: "q-1",
                               options: [AlertReplyOption(label: "a"), AlertReplyOption(label: "b")])
        let outcome = try await respond("koe.alert.option.1", to: alert(reason: .question, reply: reply), engine: engine)
        XCTAssertEqual(outcome, .answered)
        let sent = await engine.questions
        XCTAssertEqual(sent, [QuestionAnswerParams(sessionID: "s-1", requestID: "q-1", questionIndex: 0, optionIndex: 1)])
    }

    func testEscalationSendsDecisionAnswer() async throws {
        let engine = EngineDouble()
        let options = AlertReply(kind: .decision, options: [AlertReplyOption(label: "a"), AlertReplyOption(label: "b")])
        _ = try await respond("koe.alert.option.0", to: alert(reason: .escalation, reply: options, decision: "d-1"),
                              engine: engine)
        _ = try await respond(AlertReplies.Action.done,
                              to: alert(reason: .escalation, reply: AlertReply(kind: .action), decision: "d-2"),
                              engine: engine)
        let sent = await engine.decisions
        XCTAssertEqual(sent, [DecisionAnswerParams(decisionID: "d-1", optionIndex: 0),
                              DecisionAnswerParams(decisionID: "d-2")])
    }

    func testConflictShowsNoFailure() async throws {
        let engine = EngineDouble(), center = FailureCenter()
        await engine.fail(with: EngineRPCError.engine(RPCError(code: .conflict, message: "settled")))
        let outcome = try await respond(AlertReplies.Action.allow,
                                        to: alert(reason: .permission, reply: AlertReply(kind: .permission, requestID: "r-1")),
                                        engine: engine, center: center)
        XCTAssertEqual(outcome, .alreadySettled)
        let added = await center.added
        XCTAssertTrue(added.isEmpty)
    }

    func testRefusalOrUnreachableEngineShowsFailureThatOpens() async throws {
        let engine = EngineDouble(), center = FailureCenter()
        await engine.fail(with: EngineRPCError.engine(RPCError(code: .notFound, message: "gone")))
        let permission = alert(reason: .permission, reply: AlertReply(kind: .permission, requestID: "r-1"))
        let refused = try await respond(AlertReplies.Action.allow, to: permission, engine: engine, center: center)
        XCTAssertEqual(refused, .failed)
        // Another engine: none to call.
        let n = try notification(of: permission)
        var info = n.userInfo
        info[Key.engineID] = "eng-2"
        let unreachable = await AlertReplyResponder(engine: { _ in nil }, center: center)
            .respond(action: AlertReplies.Action.deny, title: n.title, userInfo: info)
        XCTAssertEqual(unreachable, .failed)
        let added = await center.added
        XCTAssertEqual(added.count, 2)
        let failure = try XCTUnwrap(added.first)
        XCTAssertEqual(failure.body, L10n.notificationAnswerFailed)
        XCTAssertEqual(actions(failure.category), [AlertReplies.Action.open])
        // Not an alert of the engine, so the presenter leaves it alone; it opens the session.
        XCTAssertNil(failure.userInfo[Key.alertID])
        XCTAssertNil(failure.userInfo[Key.engineID])
        XCTAssertEqual(AlertReplies.target(of: failure.userInfo), .session(engineID: "eng-1", sessionID: "s-1"))
    }

    // MARK: What a tap opens

    func testTapAndOpenOpenWhatTheAlertNames() async throws {
        let engine = EngineDouble()
        let session = alert(reason: .turnEnded, reply: nil)
        let tapped = try await respond(AlertReplies.tapAction, to: session, engine: engine)
        XCTAssertEqual(tapped, .open(.session(engineID: "eng-1", sessionID: "s-1")))
        let plan = alert(reason: .planNeedsYou, reply: nil, session: "s-1", plan: "p-1", project: "pr-1")
        let opened = try await respond(AlertReplies.Action.open, to: plan, engine: engine)
        XCTAssertEqual(opened, .open(.plan(engineID: "eng-1", planID: "p-1", projectID: "pr-1")))
        let escalation = alert(reason: .escalation, reply: AlertReply(kind: .action), session: nil, decision: "d-1")
        let openedEscalation = try await respond(AlertReplies.Action.open, to: escalation, engine: engine)
        XCTAssertEqual(openedEscalation, .open(.decision(engineID: "eng-1", decisionID: "d-1")))
        let dismissed = try await respond(AlertReplies.dismissAction, to: escalation, engine: engine)
        XCTAssertEqual(dismissed, .none)
        let nothingSent = await engine.decisions
        XCTAssertTrue(nothingSent.isEmpty)
    }

    // MARK: Answering with the app in the background

    /// What the app does around answers in the background: the connections brought up, the
    /// background tasks, and each let-go.
    @MainActor
    private final class WakeLog {
        var events: [String] = []
        var connected: Set<String> = []

        func operations() -> AlertReplyWake.Operations {
            AlertReplyWake.Operations(
                bringUp: { [unowned self] id in
                    events.append("up \(id)")
                    connected.insert(id)
                },
                letGo: { [unowned self] in
                    events.append("let go")
                    connected.removeAll()
                },
                beginBackgroundTask: { [unowned self] in
                    events.append("task")
                    return { [unowned self] in events.append("task ends") }
                })
        }
    }

    /// The responder as the iPhone sets it up: the engine's connection, closed in the
    /// background, comes up for the answer and closes again when it is through.
    @MainActor
    private func backgroundResponder(_ log: WakeLog, engine: EngineDouble,
                                     center: FailureCenter = FailureCenter()) -> AlertReplyResponder {
        let wake = AlertReplyWake(log.operations())
        return AlertReplyResponder(
            engine: { id in
                await MainActor.run { () -> (any AlertReplyEngine)? in
                    wake.begin(engineID: id)
                    return log.connected.contains(id) ? engine : nil
                }
            },
            center: center,
            finished: { _ in await MainActor.run { wake.end() } })
    }

    @MainActor
    func testAnswerInTheBackgroundConnectsItsEngineAndLetsGoWhenThrough() async throws {
        let log = WakeLog(), engine = EngineDouble()
        let permission = alert(reason: .permission, reply: AlertReply(kind: .permission, requestID: "r-1"))
        let n = try notification(of: permission)
        let outcome = await backgroundResponder(log, engine: engine)
            .respond(action: AlertReplies.Action.allow, title: n.title, userInfo: n.userInfo)
        XCTAssertEqual(outcome, .answered)
        let sent = await engine.permissions
        XCTAssertEqual(sent, [PermissionAnswerParams(sessionID: "s-1", requestID: "r-1", decision: .allow)])
        XCTAssertEqual(log.events, ["task", "up eng-1", "let go", "task ends"])
        XCTAssertTrue(log.connected.isEmpty)
    }

    @MainActor
    func testFailedAnswerInTheBackgroundAlsoLetsGo() async throws {
        let log = WakeLog(), engine = EngineDouble(), center = FailureCenter()
        await engine.fail(with: EngineRPCError.notConnected)
        let permission = alert(reason: .permission, reply: AlertReply(kind: .permission, requestID: "r-1"))
        let n = try notification(of: permission)
        let outcome = await backgroundResponder(log, engine: engine, center: center)
            .respond(action: AlertReplies.Action.deny, title: n.title, userInfo: n.userInfo)
        XCTAssertEqual(outcome, .failed)
        XCTAssertEqual(log.events, ["task", "up eng-1", "let go", "task ends"])
        // What only opens brings nothing up.
        let opened = await backgroundResponder(log, engine: engine)
            .respond(action: AlertReplies.Action.open, title: n.title, userInfo: n.userInfo)
        XCTAssertEqual(opened, .open(.session(engineID: "eng-1", sessionID: "s-1")))
        XCTAssertEqual(log.events.count, 4)
    }

    @MainActor
    func testOverlappingAnswersShareOneTaskAndLetGoOnce() {
        let log = WakeLog()
        let wake = AlertReplyWake(log.operations())
        wake.begin(engineID: "eng-1")
        wake.begin(engineID: "eng-2")
        wake.end()
        XCTAssertEqual(log.events, ["task", "up eng-1", "up eng-2"])
        wake.end()
        wake.end()
        XCTAssertEqual(log.events, ["task", "up eng-1", "up eng-2", "let go", "task ends"])
        // A later answer starts again.
        wake.begin(engineID: "eng-1")
        wake.end()
        XCTAssertEqual(log.events.suffix(4), ["task", "up eng-1", "let go", "task ends"])
    }
}
