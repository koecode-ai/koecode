// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import XCTest
@testable import iOS

@MainActor
final class SubscriptionUsageTests: XCTestCase {
    func testCopilotMonthlyWindow() throws {
        let label = TextType(code: "usage_window_monthly", text: "monthly")
        let window = UsageWindow(id: "monthly", label: label, usedPercent: 37, resetsAt: 1_800_000_000_000, reportedAt: 1)
        let usage = SubscriptionUsage(agentID: "copilot", windows: [window])
        let renderer = EngineTextRenderer()
        for (language, expected) in [("en", "monthly"), ("es", "mensual")] {
            let line = try XCTUnwrap(SubscriptionUsageLine.make(usage: usage, warning: nil) {
                renderer.render($0, language: language)
            })
            let row = try XCTUnwrap(line.windows.first)
            XCTAssertEqual(row.label, expected)
            XCTAssertEqual(row.percent, 37)
            XCTAssertEqual(row.resetsAt, Date(timeIntervalSince1970: 1_800_000_000))
        }
    }
}
