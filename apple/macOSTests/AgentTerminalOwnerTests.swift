// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// What the agent's view shows (`ObservedSession.showsChat`), by the rule of
/// `../engine/docs/protocol.md`, «Terminals: open on one device»: the session shows its terminal
/// when the engine says it is this device's, its chat otherwise; the user's Chat/Terminal press
/// shows at once until the engine says the same.
@MainActor
final class AgentTerminalOwnerTests: XCTestCase {
    private static let phone = "phone"
    private static let mac = "app:mac_app"

    private func snapshot(_ id: UUID, openOn: String?, device: String? = phone) -> SessionSnapshot {
        var snapshot = SessionSnapshot(id: id)
        snapshot.terminalDevice = device
        snapshot.agentTerminalOpenOn = openOn
        return snapshot
    }

    private func observed(openOn: String?, device: String? = phone) -> ObservedSession {
        let observed = ObservedSession(id: UUID())
        observed.sync(from: snapshot(observed.id, openOn: openOn, device: device))
        return observed
    }

    func testTheSameEngineStateAlwaysShowsTheSame() {
        for _ in 0..<3 {
            XCTAssertFalse(observed(openOn: Self.phone).showsChat, "this device's terminal")
            XCTAssertTrue(observed(openOn: Self.mac).showsChat, "another device's")
            XCTAssertTrue(observed(openOn: nil).showsChat, "nobody's")
        }
    }

    func testOpeningTheSessionAgainOrSyncingKeepsWhatItShows() {
        let session = observed(openOn: Self.phone)
        // Another view of it (the preview, the agent's view, another session and back) syncs the
        // same state: nothing changes.
        for _ in 0..<3 { session.sync(from: snapshot(session.id, openOn: Self.phone)) }
        XCTAssertFalse(session.showsChat)
        session.endAgentTerminalChoice()
        XCTAssertFalse(session.showsChat, "a reconnection keeps what the engine says")
    }

    func testTheTerminalButtonShowsAtOnceUntilTheEngineAgrees() {
        let session = observed(openOn: Self.mac)
        session.chooseAgentTerminal(true)
        XCTAssertFalse(session.showsChat, "at once")
        session.sync(from: snapshot(session.id, openOn: Self.mac))
        XCTAssertFalse(session.showsChat, "still in flight")
        session.sync(from: snapshot(session.id, openOn: Self.phone))
        XCTAssertFalse(session.showsChat, "the engine agrees")
        // Settled: the engine alone decides from here on.
        session.sync(from: snapshot(session.id, openOn: Self.mac))
        XCTAssertTrue(session.showsChat, "another device took it")
    }

    func testTheChatButtonLetsTheTerminalGo() {
        let session = observed(openOn: Self.phone)
        session.chooseAgentTerminal(false)
        XCTAssertTrue(session.showsChat)
        session.sync(from: snapshot(session.id, openOn: nil))
        XCTAssertTrue(session.showsChat, "nobody's now")
    }

    func testAChoiceTheEngineDidNotConfirmEndsWithTheConnection() {
        let session = observed(openOn: Self.mac)
        session.chooseAgentTerminal(true)
        session.endAgentTerminalChoice()
        XCTAssertTrue(session.showsChat, "the engine says it is the Mac's")
    }

    func testUntilTheEngineSaysTheChoiceGoesOverTheDevicesOwnView() {
        let session = observed(openOn: nil, device: nil)
        XCTAssertTrue(SessionDefaultView.prefersTerminal, "the Mac opens sessions in their terminal")
        XCTAssertFalse(session.showsChat, "the Mac's own view until the user chooses")
        session.chooseAgentTerminal(false)
        XCTAssertTrue(session.showsChat)
        session.chooseAgentTerminal(true)
        XCTAssertFalse(session.showsChat)
    }

    // MARK: Opening a session, while the engine has not answered

    func testOpeningASessionWaitsForTheEnginesAnswer() {
        XCTAssertTrue(SessionDefaultView.prefersTerminal)
        let session = observed(openOn: nil)
        session.viewAsked()
        XCTAssertTrue(session.isDecidingView)
        XCTAssertFalse(session.showsChat, "what goes around the agent's view is already the Mac's own view's")
        session.sync(from: snapshot(session.id, openOn: nil))
        XCTAssertTrue(session.isDecidingView, "another change of the session decides nothing")

        session.viewAnswered(terminal: true)
        XCTAssertFalse(session.isDecidingView)
        XCTAssertFalse(session.showsChat, "the terminal at once")
        session.sync(from: snapshot(session.id, openOn: Self.phone))
        session.sync(from: snapshot(session.id, openOn: Self.mac))
        XCTAssertTrue(session.showsChat, "settled: the engine alone decides")
    }

    func testTheEnginesChatAndAConnectionThatGoesShowTheChat() {
        let session = observed(openOn: Self.mac)
        session.viewAsked()
        session.viewAnswered(terminal: false)
        XCTAssertFalse(session.isDecidingView)
        XCTAssertTrue(session.showsChat)
    }

    func testTheSessionsOwnChangeEndsTheWaitToo() {
        let session = observed(openOn: nil)
        session.viewAsked()
        session.sync(from: snapshot(session.id, openOn: Self.phone))
        XCTAssertFalse(session.isDecidingView)
        XCTAssertFalse(session.showsChat)
        session.viewAnswered(terminal: true)
        session.sync(from: snapshot(session.id, openOn: nil))
        XCTAssertTrue(session.showsChat, "the answer left nothing behind")
    }

    func testTheUsersChoiceEndsTheWaitAndALateAnswerDoesNotUndoIt() {
        let session = observed(openOn: nil)
        session.viewAsked()
        session.chooseAgentTerminal(false)
        XCTAssertFalse(session.isDecidingView)
        XCTAssertTrue(session.showsChat)
        session.viewAnswered(terminal: true)
        XCTAssertTrue(session.showsChat)
    }

    func testASessionWhoseViewIsKnownNeverWaits() {
        let terminal = observed(openOn: Self.phone)
        terminal.viewAsked()
        XCTAssertFalse(terminal.isDecidingView, "its terminal is this device's: opening it keeps it")
        XCTAssertFalse(terminal.showsChat)
    }
}
