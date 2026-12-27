// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import XCTest
@testable import KoeCode

/// «What Koe did» shows a project's context changed by its main session, before and after.
final class ProjectContextLogTests: XCTestCase {
    func testTheWireItemCarriesBothTexts() throws {
        var wire = KoeWire.AutonomyLogItem(id: "log-ctx", at: 1_700_000_000_000, kind: .projectContext, needsLook: false)
        wire.sessionName = "KoeCode"
        wire.projectName = "KoeCode"
        wire.contextBefore = "One\nTwo"
        wire.contextAfter = "One\nThree"
        let item = try XCTUnwrap(EngineAutonomyLogWire.item(wire))
        XCTAssertEqual(item.kind, .projectContext)
        XCTAssertEqual(item.contextBefore, "One\nTwo")
        XCTAssertEqual(item.contextAfter, "One\nThree")
        XCTAssertEqual(AutonomyLogView.title(item), L10n.autonomyLogProjectContext(session: "KoeCode", project: "KoeCode"))
        XCTAssertTrue(AutonomyLogView.offersDisagree(item))
    }

    func testTheDiffMarksChangedLinesAndFoldsTheRest() throws {
        let before = (1...10).map { "line \($0)" }.joined(separator: "\n")
        var lines = (1...10).map { "line \($0)" }
        lines[7] = "line eight"
        lines.append("line 11")
        let diff = try XCTUnwrap(LineDiff.lines(from: before, to: lines.joined(separator: "\n"), context: 1))
        XCTAssertEqual(diff, [
            .init(kind: .folded(6), text: ""),
            .init(kind: .same, text: "line 7"),
            .init(kind: .removed, text: "line 8"),
            .init(kind: .added, text: "line eight"),
            .init(kind: .same, text: "line 9"),
            .init(kind: .same, text: "line 10"),
            .init(kind: .added, text: "line 11"),
        ])
    }

    func testAnEmptyBeforeIsAllAdded() throws {
        XCTAssertEqual(LineDiff.lines(from: "", to: "a\nb"), [.init(kind: .added, text: "a"), .init(kind: .added, text: "b")])
        XCTAssertEqual(LineDiff.lines(from: "a", to: ""), [.init(kind: .removed, text: "a")])
    }

    func testTooLongATextHasNoDiff() {
        let long = (0...LineDiff.maxLines).map(String.init).joined(separator: "\n")
        XCTAssertNil(LineDiff.lines(from: long, to: "x"))
    }

    func testTheTextsAreLocalized() {
        for key in ["autonomy_log_project_context", "autonomy_log_context_before", "autonomy_log_context_after",
                    "autonomy_log_context_empty", "autonomy_log_context_folded", "autonomy_log_unknown_project"] {
            XCTAssertNotEqual(String(localized: String.LocalizationValue(key)), key, key)
        }
    }
}
