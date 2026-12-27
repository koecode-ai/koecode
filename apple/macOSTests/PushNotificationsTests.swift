// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import UserNotifications
import XCTest
@testable import KoeCode

/// The notification a push becomes, and which delivered notifications each withdrawal takes.
final class PushNotificationsTests: XCTestCase {
    private func payload(id: String = "al-1", engine: String = "e1", reason: AlertReason = .question,
                         session: String? = "s-1") -> PushPayload {
        PushPayload(v: 2, engineID: engine, alert: testAlert(id: id, reason: reason, session: session))
    }

    func testTheContentCarriesItsIdentityAndNotTheCiphertext() throws {
        let original = UNMutableNotificationContent()
        original.body = "Tienes un aviso nuevo."
        original.userInfo = ["p": "ciphertext", "aps": ["mutable-content": 1]]
        let content = try XCTUnwrap(PushNotifications.content(for: payload(), engineName: "Estudio", original: original))
        XCTAssertEqual(content.title, "Build")
        XCTAssertEqual(content.body, PushAlertContentBuilder().build(payload())?.body)
        XCTAssertEqual(content.threadIdentifier, "push/e1")
        XCTAssertNotNil(content.sound)
        XCTAssertNil(content.userInfo["p"])
        XCTAssertEqual(PushNotifications.identity(of: content)?.alertID, "al-1")
        XCTAssertEqual(PushNotifications.identity(of: content)?.kind, "question")
        XCTAssertEqual(PushNotifications.session(of: content)?.sessionID, "s-1")
        XCTAssertNil(PushNotifications.session(of: try XCTUnwrap(
            PushNotifications.content(for: payload(session: nil), engineName: "Estudio", original: original))))
    }

    func testPushAndLocalAlertsUseTheSameSoundGroup() throws {
        for (family, reason, informational) in [(AlertFamily.needsYou, AlertReason.permission, false),
                                               (.escalation, .escalation, false),
                                               (.informsYou, .planFinished, true),
                                               (.informsYou, .koeMessage, true),
                                               (.informsYou, .turnEnded, true)] {
            let alert = testAlert(reason: reason, family: family)
            let parts = try XCTUnwrap(PushNotifications.parts(of: alert, engineID: "e", engineName: "Studio", subtitle: nil))
            XCTAssertEqual(parts.informational, informational)
        }
    }

    func testNoTitleOfItsOwnTakesTheEnginesName() throws {
        var alert = testAlert(id: "a", body: TextType(code: "future", text: "Body"))
        alert.title = TextType(code: "future", text: "")
        let p = PushPayload(v: 2, engineID: "e1", alert: alert)
        let content = try XCTUnwrap(PushNotifications.content(for: p, engineName: "Estudio", original: UNNotificationContent()))
        XCTAssertEqual(content.title, "Estudio")
        XCTAssertEqual(content.body, "Body")
    }

    func testWithdrawalsTakeOnlyWhatTheyName() throws {
        func item(_ id: String, _ p: PushPayload) throws -> (identifier: String, content: UNNotificationContent) {
            (id, try XCTUnwrap(PushNotifications.content(for: p, engineName: "x", original: UNNotificationContent())))
        }
        let local = UNMutableNotificationContent()
        local.userInfo = ["sessionId": "s"]
        let delivered = [
            try item("1", payload(id: "a", engine: "e1", reason: .escalation)),
            try item("2", payload(id: "b", engine: "e1", reason: .question)),
            try item("3", payload(id: "a", engine: "e2", reason: .escalation)),
            ("4", local as UNNotificationContent),
        ]
        XCTAssertEqual(PushNotifications.matching(delivered) { engine, alert, _ in engine == "e1" && alert == "a" }, ["1"])
        XCTAssertEqual(PushNotifications.matching(delivered) { engine, _, kind in engine == "e1" && kind == AlertReason.escalation.rawValue }, ["1"])
        XCTAssertEqual(PushNotifications.matching(delivered) { engine, _, _ in engine == "e1" }, ["1", "2"])
        XCTAssertEqual(PushNotifications.matching(delivered) { _, _, _ in true }, ["1", "2", "3"], "only the relay's")
    }
}
