// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The notification a push alert shows: the engine's `Alert`, its title written as it is and its
/// `alert_*` body rendered in Spanish. The expected Spanish is always what `EngineTextRenderer`
/// gives, never written here by hand.
final class PushAlertContentTests: XCTestCase {
    private let renderer = EngineTextRenderer()
    private lazy var spanish = PushAlertContentBuilder(renderer: renderer, language: "es", testAlertTitle: "Aviso de prueba")

    private func payload(_ alert: Alert) -> PushPayload {
        PushPayload(v: 2, engineID: "e", alert: alert)
    }

    func testTheTitleIsTheSessionAndTheBodyTheSpanishCode() throws {
        let alert = testAlert(title: "Weather API")
        let built = try XCTUnwrap(spanish.build(payload(alert)))
        XCTAssertEqual(built.title, "Weather API")
        XCTAssertEqual(built.body, renderer.render(alert.body, language: "es"))
        XCTAssertNotEqual(built.body, alert.body.text)
        XCTAssertTrue(built.body.contains("Which port?"), "the agent's words go untranslated")
        XCTAssertEqual(built.source, .catalog)
    }

    func testEveryReasonsBodyHasItsSpanishTemplate() throws {
        let bodies = [
            TextType(code: "alert_permission", args: ["request": .string("Bash: ls")], text: "Asks for permission: Bash: ls"),
            TextType(code: "alert_question_note", args: ["question": .string("Q?"), "note": .string("N")], text: "Asks: Q? Koe's note: N"),
            TextType(code: "alert_blocked", text: "Blocked: it needs you."),
            TextType(code: "alert_blocked_usage_limit", text: "Blocked by the agent's usage limit."),
            TextType(code: "alert_turn_ended", text: "Finished its turn."),
            TextType(code: "alert_plan_finished", text: "Plan completed. Review the branch and integrate it."),
            TextType(code: "alert_decision", args: ["title": .string("MQTT or HTTP?")], text: "Decide: MQTT or HTTP?"),
        ]
        for body in bodies {
            let built = try XCTUnwrap(spanish.build(payload(testAlert(body: body))), body.code)
            XCTAssertEqual(built.source, .catalog, body.code)
            // Some Spanish templates read as the English ones («Decide: …»): the catalog's words.
            XCTAssertEqual(built.body, renderer.render(body, language: "es"), body.code)
        }
    }

    func testTheTestAlertHasTheAppsTitle() throws {
        let body = TextType(code: "alerts_test_push", args: ["engine": .string("linux-box")], text: "x")
        let built = try XCTUnwrap(spanish.build(payload(testAlert(reason: .test, family: .informsYou, title: "Test alert", body: body))))
        XCTAssertEqual(built.title, "Aviso de prueba")
        XCTAssertEqual(built.body, renderer.render(body, language: "es"))
        XCTAssertTrue(built.body.contains("linux-box"))
        // The default is the app's localized title, and es.lproj has it.
        XCTAssertEqual(PushAlertContentBuilder().testAlertTitle, L10n.pushTestAlertTitle)
        let es = try XCTUnwrap(Bundle.main.path(forResource: "es", ofType: "lproj").flatMap(Bundle.init(path:)))
        XCTAssertEqual(es.localizedString(forKey: "push_test_alert_title", value: nil, table: nil), "Aviso de prueba")
        XCTAssertNotEqual(es.localizedString(forKey: "push_alert_fallback", value: nil, table: nil), "push_alert_fallback")
    }

    func testWhatDoesNotFitGivesTheEnginesEnglish() {
        let unknown = TextType(code: "future_code", args: ["x": .string("y")], text: "Some body")
        XCTAssertEqual(spanish.build(payload(testAlert(title: "T", body: unknown))),
                       PushAlertContent(title: "T", body: "Some body", source: .english))
        let missing = TextType(code: "alert_question", text: "Asks: Which port?")
        XCTAssertEqual(spanish.build(payload(testAlert(body: missing)))?.source, .english)
        var empty = testAlert(body: TextType(code: "future_code", text: ""))
        empty.title = TextType(code: "future_code", text: "")
        XCTAssertNil(spanish.build(payload(empty)))
    }

    func testInEnglishTheBodyIsTheEnginesOwnText() throws {
        let alert = testAlert()
        let built = try XCTUnwrap(PushAlertContentBuilder(renderer: renderer, language: "en").build(payload(alert)))
        XCTAssertEqual(built.body, alert.body.text)
    }
}
