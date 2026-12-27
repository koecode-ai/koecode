// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreGraphics
import Foundation
import XCTest
@testable import KoeCode

/// The common table of panel layout cases (`../assets/panel-layout/cases.json`, read where it is,
/// never copied) against `PanelLayout`: each row is a layout, an operation and what it gives. Numbers
/// are compared with the README's tolerance, JSON objects with their keys in any order.
final class PanelLayoutCasesTests: XCTestCase {
    /// How many rows of each operation the table has: removing a row fails here, and adding one is
    /// a change every app's test takes in the same commit.
    private static let counts = [
        "normalize": 14, "decode": 7, "show": 5, "split": 10, "join": 5, "close": 6,
        "focus": 11, "resolve": 6, "placeWebPage": 9, "resize": 10, "frames": 5, "target": 12,
        "splitRoot": 18, "rootEdge": 17,
    ]
    /// The README's tolerance for numbers.
    private static let tolerance = 1e-9

    private typealias Row = [String: Any]

    private static func table() throws -> [Row] {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("assets/panel-layout/cases.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])
        return try XCTUnwrap(json["cases"] as? [Row])
    }

    private static func rows(_ op: String) throws -> [Row] {
        let rows = try table().filter { $0["op"] as? String == op }
        XCTAssertEqual(rows.count, counts[op], op)
        return rows
    }

    // MARK: The table itself

    func testTheTableHasEveryRowItHad() throws {
        let rows = try Self.table()
        let ops = rows.map { $0["op"] as? String ?? "" }
        XCTAssertEqual(Dictionary(grouping: ops, by: { $0 }).mapValues(\.count), Self.counts)
        let names = rows.map { "\($0["op"] ?? ""): \($0["name"] ?? "")" }
        XCTAssertEqual(Set(names).count, names.count, "a row named twice")
    }

    /// Every layout of the table reads and writes back as the same JSON.
    func testEveryLayoutOfTheTableWritesBackAsItReads() throws {
        for row in try Self.table() {
            for key in ["layout", "expected"] {
                guard let json = row[key] as? [String: Any], json["version"] != nil else { continue }
                let layout = try Self.layout(json)
                Self.assertSame(try Self.json(layout), json, "\(Self.label(row)) \(key)")
            }
        }
    }

    /// Normalizing a case's result changes nothing; the layouts the operations start from are
    /// normalized too, as every layout read or produced is.
    func testEveryResultIsNormalized() throws {
        for row in try Self.table() {
            if let expected = row["expected"] as? [String: Any], expected["version"] != nil {
                Self.assertSame(try Self.json(try Self.layout(expected).normalized()), expected, "\(Self.label(row)) expected")
            }
            let op = row["op"] as? String
            if op != "normalize", let layout = row["layout"] as? [String: Any] {
                Self.assertSame(try Self.json(try Self.layout(layout).normalized()), layout, "\(Self.label(row)) layout")
            }
        }
    }

    // MARK: Operations

    func testNormalize() throws {
        try check("normalize") { layout, _ in layout.normalized() }
    }

    func testDecode() throws {
        for row in try Self.rows("decode") {
            let text = try XCTUnwrap(row["json"] as? String)
            let decoded = PanelLayout.decoded(from: Data(text.utf8))
            if let expected = row["expected"] as? [String: Any] {
                Self.assertSame(try Self.json(try XCTUnwrap(decoded, Self.label(row))), expected, Self.label(row))
            } else {
                XCTAssertNil(decoded, Self.label(row))
            }
        }
    }

    func testShow() throws {
        try check("show") { layout, row in
            var layout = layout
            layout.show(try Self.tab(row["tab"]))
            return layout
        }
    }

    func testSplit() throws {
        try check("split") { layout, row in
            var layout = layout
            layout.split(try Self.tab(row["tab"]), beside: try Self.int(row["leaf"]),
                         edge: try XCTUnwrap(PanelEdge(rawValue: row["edge"] as? String ?? "")))
            return layout
        }
    }

    func testSplitRoot() throws {
        try check("splitRoot") { layout, row in
            var layout = layout
            layout.splitRoot(try Self.tab(row["tab"]), edge: try XCTUnwrap(PanelEdge(rawValue: row["edge"] as? String ?? "")))
            return layout
        }
    }

    func testJoin() throws {
        try check("join") { layout, row in
            var layout = layout
            layout.join(try Self.tab(row["tab"]), into: try Self.int(row["leaf"]))
            return layout
        }
    }

    func testClose() throws {
        try check("close") { layout, row in
            var layout = layout
            layout.close(try Self.int(row["leaf"]))
            return layout
        }
    }

    func testFocus() throws {
        try check("focus") { layout, row in
            var layout = layout
            if let direction = row["direction"] as? String {
                layout.moveFocus(try XCTUnwrap(PanelDirection(rawValue: direction)))
            } else {
                layout.moveFocus(to: try Self.int(row["leaf"]))
            }
            return layout
        }
    }

    /// The layout to draw, and the saved one unchanged by it.
    func testResolve() throws {
        try check("resolve") { layout, row in
            let hidden = try XCTUnwrap(row["hidden"] as? [String]).map { try Self.tab($0) }
            let resolved = layout.resolve(hidden: Set(hidden))
            Self.assertSame(try Self.json(layout), row["layout"] as Any, "\(Self.label(row)): the saved layout changed")
            return resolved
        }
    }

    func testPlaceWebPage() throws {
        try check("placeWebPage") { layout, row in
            var layout = layout
            layout.placeWebPage(presentation: row["presentation"] as? String)
            return layout
        }
    }

    /// A released divider's shares, on the split that holds the panels drawn.
    func testResize() throws {
        try check("resize") { layout, row in
            var layout = layout
            let path = try XCTUnwrap(row["path"] as? [NSNumber]).map(\.intValue)
            let sizes = try XCTUnwrap(row["sizes"] as? [NSNumber]).map(\.doubleValue)
            let hidden = try XCTUnwrap(row["hidden"] as? [String]).map { try Self.tab($0) }
            layout.resize(split: PanelSplitPath(indices: path), to: sizes, hidden: Set(hidden))
            return layout
        }
    }

    // MARK: Geometry

    func testFrames() throws {
        for row in try Self.rows("frames") {
            let layout = try Self.layout(try XCTUnwrap(row["layout"] as? [String: Any]))
            let container = try Self.rect(row["container"])
            let frames = layout.frames(in: container)
            let expected = try XCTUnwrap(row["expected"] as? [[String: Any]])
            Self.assertSame(frames.map { frame -> [String: Any] in
                ["leaf": frame.leaf, "x": frame.frame.minX, "y": frame.frame.minY,
                 "width": frame.frame.width, "height": frame.frame.height]
            }, expected, Self.label(row))
            XCTAssertEqual(frames.map(\.leaf), layout.leaves.map(\.id), "\(Self.label(row)): reading order")
            let area = frames.reduce(0.0) { $0 + Double($1.frame.width * $1.frame.height) }
            XCTAssertEqual(area, Double(container.width * container.height), accuracy: Self.tolerance,
                           "\(Self.label(row)): the leaves cover the container")
            for (index, a) in frames.enumerated() {
                XCTAssertTrue(container.contains(a.frame), "\(Self.label(row)): leaf \(a.leaf) outside")
                for b in frames[(index + 1)...] {
                    let overlap = a.frame.intersection(b.frame)
                    XCTAssertTrue(overlap.isNull || overlap.width * overlap.height == 0,
                                  "\(Self.label(row)): leaves \(a.leaf) and \(b.leaf) overlap")
                }
            }
        }
    }

    func testTarget() throws {
        for row in try Self.rows("target") {
            let layout = try Self.layout(try XCTUnwrap(row["layout"] as? [String: Any]))
            let point = try XCTUnwrap(row["point"] as? [String: Any])
            let target = layout.target(at: CGPoint(x: try Self.double(point["x"]), y: try Self.double(point["y"])),
                                       in: try Self.rect(row["container"]))
            if let expected = row["expected"] as? [String: Any] {
                XCTAssertEqual(target, PanelDropTarget(leaf: try Self.int(expected["leaf"]),
                                                       zone: try XCTUnwrap(PanelDropZone(rawValue: expected["zone"] as? String ?? ""))),
                               Self.label(row))
            } else {
                XCTAssertNil(target, Self.label(row))
            }
        }
    }

    func testRootEdge() throws {
        for row in try Self.rows("rootEdge") {
            let layout = try Self.layout(try XCTUnwrap(row["layout"] as? [String: Any]))
            let point = try XCTUnwrap(row["point"] as? [String: Any])
            let edge = layout.rootEdge(at: CGPoint(x: try Self.double(point["x"]), y: try Self.double(point["y"])),
                                       in: try Self.rect(row["container"]))
            if let expected = row["expected"] as? String {
                XCTAssertEqual(edge, try XCTUnwrap(PanelEdge(rawValue: expected)), Self.label(row))
            } else {
                XCTAssertNil(edge, Self.label(row))
            }
        }
    }

    // MARK: Helpers

    /// Runs `op`'s rows: the row's layout through `apply`, compared with its expected layout.
    private func check(_ op: String, _ apply: (PanelLayout, Row) throws -> PanelLayout) throws {
        for row in try Self.rows(op) {
            let layout = try Self.layout(try XCTUnwrap(row["layout"] as? [String: Any], Self.label(row)))
            let expected = try XCTUnwrap(row["expected"] as? [String: Any], Self.label(row))
            Self.assertSame(try Self.json(try apply(layout, row)), expected, Self.label(row))
        }
    }

    private static func label(_ row: Row) -> String {
        "\(row["op"] ?? ""): \(row["name"] ?? "")"
    }

    private static func layout(_ json: [String: Any]) throws -> PanelLayout {
        try JSONDecoder().decode(PanelLayout.self, from: JSONSerialization.data(withJSONObject: json))
    }

    private static func json(_ layout: PanelLayout) throws -> Any {
        try JSONSerialization.jsonObject(with: JSONEncoder().encode(layout))
    }

    private static func tab(_ value: Any?) throws -> SessionTab {
        try XCTUnwrap(SessionTab(rawValue: value as? String ?? ""), "tab \(value ?? "nil")")
    }

    private static func int(_ value: Any?) throws -> Int {
        try XCTUnwrap((value as? NSNumber)?.intValue, "integer \(value ?? "nil")")
    }

    private static func double(_ value: Any?) throws -> Double {
        try XCTUnwrap((value as? NSNumber)?.doubleValue, "number \(value ?? "nil")")
    }

    private static func rect(_ value: Any?) throws -> CGRect {
        let json = try XCTUnwrap(value as? [String: Any])
        return CGRect(x: try double(json["x"]), y: try double(json["y"]),
                      width: try double(json["width"]), height: try double(json["height"]))
    }

    /// Two JSON values alike: objects with the same keys in any order, arrays in the same order,
    /// numbers within the tolerance.
    private static func assertSame(_ actual: Any, _ expected: Any, _ message: String,
                                   file: StaticString = #filePath, line: UInt = #line) {
        if let difference = difference(actual, expected, at: "") {
            XCTFail("\(message): \(difference)\n  got      \(describe(actual))\n  expected \(describe(expected))",
                    file: file, line: line)
        }
    }

    private static func difference(_ actual: Any, _ expected: Any, at path: String) -> String? {
        switch (actual, expected) {
        case let (a as String, e as String):
            return a == e ? nil : "\(path): \(a) instead of \(e)"
        case let (a as NSNumber, e as NSNumber):
            return abs(a.doubleValue - e.doubleValue) <= tolerance ? nil : "\(path): \(a) instead of \(e)"
        case let (a as [Any], e as [Any]):
            guard a.count == e.count else { return "\(path): \(a.count) items instead of \(e.count)" }
            for (index, (x, y)) in zip(a, e).enumerated() {
                if let difference = difference(x, y, at: "\(path)[\(index)]") { return difference }
            }
            return nil
        case let (a as [String: Any], e as [String: Any]):
            guard Set(a.keys) == Set(e.keys) else { return "\(path): keys \(a.keys.sorted()) instead of \(e.keys.sorted())" }
            for key in e.keys.sorted() {
                if let difference = difference(a[key] as Any, e[key] as Any, at: "\(path).\(key)") { return difference }
            }
            return nil
        default:
            return "\(path): \(actual) instead of \(expected)"
        }
    }

    private static func describe(_ value: Any) -> String {
        guard JSONSerialization.isValidJSONObject(value),
              let data = try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]) else {
            return "\(value)"
        }
        return String(decoding: data, as: UTF8.self)
    }
}
