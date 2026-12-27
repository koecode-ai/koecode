// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A relay push as the extension and the app read it: opened with the device's keys, read as the
/// engine's payload, and dropped (with only a reason) when anything does not fit.
final class PushMessageTests: XCTestCase {
    private let device = PushTestDevice(engines: ["engine-a": "Estudio", "engine-b": "Portátil"])

    func testAnAlertOpensIntoItsPayload() throws {
        let message = try PushMessage.read(device.alert(pushPayloadJSON(session: "s-1")), keys: device.keys)
        guard case .alert(let payload) = message else { return XCTFail("\(message)") }
        XCTAssertEqual(payload.alert.id, "al-1")
        XCTAssertEqual(payload.engineID, "engine-a")
        XCTAssertEqual(payload.alert.reason, .question)
        XCTAssertEqual(payload.alert.family, .needsYou)
        XCTAssertEqual(payload.alert.body.code, "alert_question")
        XCTAssertEqual(payload.alert.sessionID, "s-1")
    }

    func testABackgroundPushIsAResolution() throws {
        let message = try PushMessage.read(device.resolved(#"{"v":2,"id":"al-1","engine_id":"engine-b"}"#, from: "engine-b"),
                                           keys: device.keys)
        XCTAssertEqual(message, .resolved(PushResolved(v: 2, id: "al-1", engineID: "engine-b")))
    }

    func testDrops() throws {
        func dropped(_ userInfo: [AnyHashable: Any], keys: (any PushKeyStore)? = nil, as reason: PushMessage.Dropped,
                     line: UInt = #line) {
            XCTAssertThrowsError(try PushMessage.read(userInfo, keys: keys ?? device.keys), line: line) {
                XCTAssertEqual($0 as? PushMessage.Dropped, reason, line: line)
            }
        }
        let aps: [String: Any] = ["alert": ["loc-key": "push_alert_fallback"]]
        dropped(["aps": aps], as: .noPayload)
        dropped(["aps": aps, "p": 5], as: .noPayload)
        dropped(["aps": aps, "p": "***"], as: .notBase64)
        dropped(device.alert(pushPayloadJSON()), keys: InMemoryPushKeyStore(), as: .noKeys)
        // Another device's push, or an engine this one forgot.
        let other = PushTestDevice()
        dropped(other.alert(pushPayloadJSON()), as: .undecryptable)
        let forgetful = PushTestDevice()
        let push = forgetful.alert(pushPayloadJSON())
        forgetful.keys.forget("engine-a")
        dropped(push, keys: forgetful.keys, as: .undecryptable)
        dropped(device.alert("not json"), as: .notJSON)
        dropped(device.alert(#"{"id":"x"}"#), as: .notJSON)
        dropped(device.alert(pushPayloadJSON(version: 1)), as: .unknownVersion)
        dropped(device.alert(#"{"v":2,"id":"x","engine_id":"engine-a"}"#), as: .notJSON)
        dropped(device.alert(pushPayloadJSON(id: "")), as: .noID)
        // engine-b's secret, writing as engine-a.
        dropped(device.alert(pushPayloadJSON(engine: "engine-a"), from: "engine-b"), as: .wrongEngine)
    }
}
