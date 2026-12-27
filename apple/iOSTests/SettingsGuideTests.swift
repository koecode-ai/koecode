// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import iOS

/// The «?» of each Settings section opens the page of the bundled guide about that section, Recording's
/// (only on iPhone and iPad) among them.
@MainActor
final class SettingsGuideTests: XCTestCase {
    func testEverySettingsSectionOpensItsOwnPage() {
        let pages = Dictionary(uniqueKeysWithValues: SettingsCategory.allCases.map { ($0, $0.guidePage.rawValue) })
        XCTAssertEqual(pages, [
            .general: "general", .account: "account", .conversation: "conversation",
            .notifications: "notifications", .recording: "recording", .engines: "engines", .agent: "agents",
            .mcp: "mcp", .help: "help",
        ])
        for page in SettingsCategory.allCases.map(\.guidePage) {
            XCTAssertNotNil(page.markdown, "the bundled guide has no text for \(page.rawValue)")
        }
    }
}
