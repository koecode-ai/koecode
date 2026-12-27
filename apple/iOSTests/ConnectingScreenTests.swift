// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import iOS

@MainActor
final class ConnectingScreenTests: XCTestCase {
    private func state(_ reasons: [EngineConnectionNotice.Reason?], hasNetwork: Bool = true) -> ConnectingState {
        ConnectingState(reasons.enumerated().map { ConnectingEngine(id: UUID(), name: "E\($0.offset)", reason: $0.element) },
                        hasNetwork: hasNetwork)
    }

    /// One engine is named and says its own cause; several fail only together, and say a cause
    /// only when one piece of advice serves them all.
    func testStateOfTheEngines() {
        let cases: [([EngineConnectionNotice.Reason?], ConnectingState, EngineConnectionNotice.Action?)] = [
            ([], .connecting(engine: nil), nil),
            ([nil], .connecting(engine: "E0"), nil),
            ([nil, nil], .connecting(engine: nil), nil),
            ([.unreachable, nil], .connecting(engine: nil), nil),
            ([.pairAgain, nil], .connecting(engine: nil), nil),
            ([.unreachable], .failed(engine: "E0", reason: .unreachable), .retry),
            ([.pairAgain], .failed(engine: "E0", reason: .pairAgain), .pairAgain),
            ([.updateEngine], .failed(engine: "E0", reason: .updateEngine), .retry),
            ([.updateApp], .failed(engine: "E0", reason: .updateApp), .updateApp),
            ([.unreachable, .unreachable], .failed(engine: nil, reason: .unreachable), .retry),
            ([.updateApp, .updateApp], .failed(engine: nil, reason: .updateApp), .updateApp),
            ([.pairAgain, .pairAgain], .failed(engine: nil, reason: nil), .retry),
            ([.unreachable, .pairAgain], .failed(engine: nil, reason: nil), .retry),
        ]
        for (reasons, expected, action) in cases {
            XCTAssertEqual(state(reasons), expected)
            XCTAssertEqual(expected.action, action)
            XCTAssertEqual(state(reasons, hasNetwork: false), .noNetwork)
        }
    }
}
