// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreGraphics
import Foundation
import XCTest
@testable import KoeCode

/// The common table of the title's island (`../assets/panel-layout/island.json`, read where it is,
/// never copied) against `PanelIsland`: each tab's own actions, and each case, a layout drawn in a
/// container and the island it gives.
final class PanelIslandCasesTests: XCTestCase {
    /// How many cases the table has: removing one fails here, and adding one is a change the
    /// desktop's test (`panelIsland.test.ts`) takes in the same commit.
    private static let rows = 42

    private static func table() throws -> [String: Any] {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("assets/panel-layout/island.json")
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])
    }

    func testEveryTabHasTheActionsOfTheTable() throws {
        let tabs = try XCTUnwrap(Self.table()["tabs"] as? [String: [String]])
        XCTAssertEqual(Set(tabs.keys), Set(SessionTab.allCases.map(\.rawValue)))
        for tab in SessionTab.allCases {
            XCTAssertEqual(IslandTabAction.of(tab).map(\.rawValue), tabs[tab.rawValue], tab.rawValue)
        }
    }

    func testEveryCaseGivesTheIslandOfTheTable() throws {
        let cases = try XCTUnwrap(Self.table()["cases"] as? [[String: Any]])
        XCTAssertEqual(cases.count, Self.rows)
        let names = cases.compactMap { $0["name"] as? String }
        XCTAssertEqual(Set(names).count, Self.rows, "a case named twice")
        for row in cases {
            let name = row["name"] as? String ?? "?"
            let json = try XCTUnwrap(row["layout"] as? [String: Any], name)
            let layout = try JSONDecoder().decode(PanelLayout.self, from: JSONSerialization.data(withJSONObject: json))
            let container = (row["container"] as? [String: Double]).map { CGSize(width: $0["width"] ?? 0, height: $0["height"] ?? 0) }
            let expected = try XCTUnwrap(row["expected"] as? [String: Any], name)
            let island = PanelIsland(layout, in: container)
            XCTAssertEqual(island.tab.rawValue, expected["tab"] as? String, name)
            XCTAssertEqual(island.icon?.rawValue, expected["icon"] as? String, name)
            XCTAssertEqual(island.actions.map(\.rawValue), expected["actions"] as? [String], name)
            XCTAssertEqual(island.closePanel, expected["closePanel"] as? Bool, name)
            XCTAssertEqual(island.hasCapsule, expected["icon"] is String
                || !(expected["actions"] as? [String] ?? []).isEmpty
                || expected["closePanel"] as? Bool == true, name)
        }
    }
}
