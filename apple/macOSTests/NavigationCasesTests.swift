// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The common table of the navigation stack (`../assets/navigation/cases.json`, read where it is,
/// never copied) against `AppNavigation`: each row is a stack, an operation and the stack it gives.
final class NavigationCasesTests: XCTestCase {
    /// How many rows of each layout the table has: removing a row fails here, and adding one is a
    /// change every app's test takes in the same commit.
    private static let counts = ["wide": 23, "phone": 13]

    private typealias Row = [String: Any]

    private static func table() throws -> [Row] {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("assets/navigation/cases.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])
        XCTAssertEqual(json["version"] as? Int, 1)
        return try XCTUnwrap(json["cases"] as? [Row])
    }

    func testTheTableHasEveryRowItHad() throws {
        let rows = try Self.table()
        let layouts = rows.map { $0["layout"] as? String ?? "" }
        XCTAssertEqual(Dictionary(grouping: layouts, by: { $0 }).mapValues(\.count), Self.counts)
        let names = rows.map { "\($0["layout"] ?? ""): \($0["name"] ?? "")" }
        XCTAssertEqual(Set(names).count, names.count, "a row named twice")
    }

    func testEveryRowOfTheTable() throws {
        var ids = Ids()
        for row in try Self.table() {
            let name = row["name"] as? String ?? "?"
            let layout = try XCTUnwrap(AppNavigation.Layout(rawValue: row["layout"] as? String ?? ""), name)
            let last = try Self.section(row["lastSection"] as? String ?? "general")
            var stack = try Self.stack(row["before"], layout: layout, lastSection: last, ids: &ids)
            let arg = row["arg"] as? [String: Any]
            switch row["op"] as? String {
            case "open": stack.open()
            case "back": stack.back()
            case "section":
                guard case .section(let category)? = try Self.route(XCTUnwrap(arg, name), ids: &ids) else {
                    return XCTFail("\(name): section takes a section")
                }
                stack.section(category)
            case "push": stack.push(try XCTUnwrap(Self.route(XCTUnwrap(arg, name), ids: &ids), name))
            case "up": stack.up(try XCTUnwrap(Self.route(XCTUnwrap(arg, name), ids: &ids), name))
            case "select": stack.select(try Self.base(XCTUnwrap(arg, name), ids: &ids))
            default: XCTFail("\(name): unknown op \(row["op"] ?? "")")
            }
            let lastAfter = try (row["lastSectionAfter"] as? String).map(Self.section) ?? last
            let expected = try Self.stack(row["after"], layout: layout, lastSection: lastAfter, ids: &ids)
            XCTAssertEqual(stack, expected, name)
        }
    }

    // MARK: Reading the table

    /// The table's labels and this app's ids: the same label is the same id.
    private struct Ids {
        private var uuids: [String: UUID] = [:]
        mutating func uuid(_ label: String) -> UUID {
            if let id = uuids[label] { return id }
            let id = UUID()
            uuids[label] = id
            return id
        }
    }

    private static func section(_ name: String) throws -> SettingsCategory {
        // The table names sections as every app does; Apple's Agents is `agent`.
        try XCTUnwrap(SettingsCategory(rawValue: name == "agents" ? "agent" : name), "section \(name)")
    }

    private static func stack(_ value: Any?, layout: AppNavigation.Layout, lastSection: SettingsCategory,
                              ids: inout Ids) throws -> AppNavigation {
        let entries = try XCTUnwrap(value as? [[String: Any]])
        let base = try Self.base(XCTUnwrap(entries.first), ids: &ids)
        let settings = try entries.dropFirst().map { try XCTUnwrap(Self.route($0, ids: &ids), "not a Settings entry") }
        return AppNavigation(layout: layout, base: base, settings: settings, lastSection: lastSection)
    }

    private struct NotABase: Error { let entry: String }

    private static func base(_ entry: [String: Any], ids: inout Ids) throws -> NavigationBase {
        switch entry["kind"] as? String {
        case "home": return .home
        case "koe": return .koe
        case "session": return .session(ids.uuid(try XCTUnwrap(entry["id"] as? String)))
        default: throw NotABase(entry: "\(entry)")
        }
    }

    private static func route(_ entry: [String: Any], ids: inout Ids) throws -> SettingsRoute? {
        let id = entry["id"] as? String
        switch entry["kind"] as? String {
        case "root": return .root
        case "section": return .section(try section(XCTUnwrap(id)))
        case "engine": return .engine(ids.uuid(try XCTUnwrap(id)))
        case "license": return .license(try XCTUnwrap(id))
        default: return nil
        }
    }
}
