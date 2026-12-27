// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

final class BackgroundConnectionRuleTests: XCTestCase {
    func testDeniedAssertionLetsGoAndTheForegroundBringsBack() {
        var rule = BackgroundConnectionRule()
        XCTAssertEqual(rule.scene(inBackground: true), .letGo)
        XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
    }

    func testTheBackgroundWithVoiceKeepsTheConnections() {
        var rule = BackgroundConnectionRule()
        XCTAssertNil(rule.need(true))
        XCTAssertNil(rule.scene(inBackground: true))
        XCTAssertTrue(rule.holdsConnections)
    }

    /// The case that left the app suspended with its connection and tunnel open: the user left
    /// while the agent's reply was read aloud, and the reading ended in the background. Nothing
    /// decided again, and iOS suspended the app with the sockets open.
    func testVoiceEndingInTheBackgroundLetsGo() {
        var rule = BackgroundConnectionRule()
        _ = rule.need(true)
        XCTAssertNil(rule.scene(inBackground: true))
        XCTAssertEqual(rule.need(false), .letGo)
        XCTAssertFalse(rule.holdsConnections)
        XCTAssertNil(rule.need(false), "once")
    }

    func testVoiceStartingAgainInTheBackgroundBringsThemUp() {
        var rule = BackgroundConnectionRule()
        XCTAssertEqual(rule.scene(inBackground: true), .letGo)
        XCTAssertEqual(rule.need(true), .bringUp)
        XCTAssertNil(rule.need(true))
    }

    /// In the foreground the need changes nothing: the connections stay up.
    func testTheNeedChangesNothingInTheForeground() {
        var rule = BackgroundConnectionRule()
        XCTAssertNil(rule.need(true))
        XCTAssertNil(rule.need(false))
        XCTAssertTrue(rule.holdsConnections)
    }

    /// Every return to the foreground brings them up, also one with nothing let go: it is the
    /// user's way to try again after a failure.
    func testForegroundWithoutGraceBringsThemUp() {
        var rule = BackgroundConnectionRule()
        XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
        _ = rule.need(true)
        XCTAssertNil(rule.scene(inBackground: true))
        XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
    }

    func testRepeatedSwitchesIgnoreThePreviousDeadline() {
        var rule = BackgroundConnectionRule()
        var now = ContinuousClock.now
        for _ in 0..<4 {
            XCTAssertNil(rule.scene(inBackground: true, start: now))
            now += .seconds(29)
            XCTAssertNil(rule.tick(now))
            XCTAssertTrue(rule.keepsPreview)
            XCTAssertTrue(rule.needsTask)
            XCTAssertEqual(rule.scene(inBackground: false), .wakeRetries)
            XCTAssertFalse(rule.needsTask)
        }
        XCTAssertNil(rule.tick(now + .seconds(30)))
    }

    func testDuplicateBackgroundDoesNotPostponeShutdown() {
        var rule = BackgroundConnectionRule()
        let now = ContinuousClock.now
        XCTAssertNil(rule.scene(inBackground: true, start: now))
        XCTAssertNil(rule.scene(inBackground: true, start: now + .seconds(10)))
        XCTAssertEqual(rule.tick(now + .seconds(30)), .letGo)
        XCTAssertFalse(rule.keepsPreview)
        XCTAssertNil(rule.expire())
        XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
    }

    func testAudioCanStartAndFinishDuringGraceOrOutliveIt() {
        for continues in [true, false] {
            var rule = BackgroundConnectionRule()
            let now = ContinuousClock.now
            XCTAssertNil(rule.scene(inBackground: true, start: now))
            XCTAssertNil(rule.need(true))
            if !continues { XCTAssertNil(rule.need(false)) }
            XCTAssertEqual(rule.tick(now + .seconds(31)), continues ? nil : .letGo)
            XCTAssertFalse(rule.keepsPreview)
            XCTAssertFalse(rule.needsTask)
            XCTAssertEqual(rule.need(false), continues ? .letGo : nil)
        }
    }

    func testReplySharesGraceAndCannotExtendSystemExpiration() {
        for replyEndsFirst in [true, false] {
            var rule = BackgroundConnectionRule()
            XCTAssertNil(rule.scene(inBackground: true, start: .now))
            rule.beginReply(backgroundLaunch: true)
            if replyEndsFirst { XCTAssertNil(rule.endReply()) }
            XCTAssertTrue(rule.needsTask)
            XCTAssertEqual(rule.expire(), .letGo)
            XCTAssertFalse(rule.needsTask)
            XCTAssertNil(rule.endReply())
            XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
        }
    }

    func testPendingAnswerFinishesAfterGrace() {
        var rule = BackgroundConnectionRule()
        let now = ContinuousClock.now
        XCTAssertNil(rule.scene(inBackground: true, start: now))
        rule.beginReply(backgroundLaunch: true)
        XCTAssertNil(rule.tick(now + .seconds(30)))
        XCTAssertFalse(rule.keepsPreview)
        XCTAssertTrue(rule.needsTask)
        XCTAssertEqual(rule.endReply(), .letGo)
    }
}
