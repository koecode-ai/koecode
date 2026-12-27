// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import XCTest
@testable import KoeCode

@MainActor
final class EngineNoticesTests: XCTestCase {
    private func notice(_ level: EngineNoticeLevel, session: String? = nil) -> EngineNotice {
        EngineNotice(level: level, message: TextType(code: "unknown_code", text: "It failed"), sessionID: session)
    }

    func testANoticeKeepsItsLevelItsEngineAndItsSession() {
        let notices = EngineNotices()
        notices.show(notice(.warning, session: "s-1"), engineID: "e", engineName: "Studio")
        notices.show(notice(.error), engineID: "e", engineName: "Studio")
        notices.show(notice(.init(rawValue: "later")), engineID: "f", engineName: "Laptop")

        XCTAssertEqual(notices.notices.map(\.level), [.warning, .error, .info])
        XCTAssertEqual(notices.notices.map(\.sessionID), ["s-1", nil, nil])
        XCTAssertEqual(notices.notices.map(\.engineName), ["Studio", "Studio", "Laptop"])
        XCTAssertEqual(notices.notices.map(\.text), ["It failed", "It failed", "It failed"])
    }

    func testClosingOneLeavesTheOthers() {
        let notices = EngineNotices()
        notices.show(notice(.info), engineID: "e", engineName: "Studio")
        notices.show(notice(.error), engineID: "e", engineName: "Studio")
        notices.dismiss(notices.notices[0].id)
        XCTAssertEqual(notices.notices.map(\.level), [.error])
    }

    func testANoticeGoesByItself() async {
        let notices = EngineNotices(duration: .milliseconds(1))
        notices.show(notice(.info), engineID: "e", engineName: "Studio")
        let gone = expectation(description: "the notice went")
        Task {
            while !notices.notices.isEmpty { await Task.yield() }
            gone.fulfill()
        }
        await fulfillment(of: [gone], timeout: 10)
    }
}
