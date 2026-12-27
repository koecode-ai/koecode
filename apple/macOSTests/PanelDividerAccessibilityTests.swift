// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The divider between two panels for VoiceOver, on the Mac and the iPad (`PanelDivider`): it
/// names the panels on both sides, says the share of the one before it in percent, and its
/// adjustable action moves it 5 % of the split, within both neighbours' minimums, writing the
/// shares once through the same `resize` a drag's release uses.
final class PanelDividerAccessibilityTests: XCTestCase {
    private static let bounds = CGRect(x: 0, y: 0, width: 1000, height: 600)

    /// Agent | Files.
    private static var two: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: layout.focus, edge: .right)
        return layout
    }

    private static func dividers(_ layout: PanelLayout, in bounds: CGRect = bounds) -> [PanelDivider] {
        PanelPlacement.items(of: layout, in: bounds).compactMap {
            if case .divider(let divider) = $0 { return divider }
            return nil
        }
    }

    private func assertShares(_ actual: [Double]?, _ expected: [Double], _ message: String = "",
                              file: StaticString = #filePath, line: UInt = #line) {
        guard let actual else { return XCTFail("no shares: \(message)", file: file, line: line) }
        XCTAssertEqual(actual.count, expected.count, message, file: file, line: line)
        for (a, e) in zip(actual, expected) {
            XCTAssertEqual(a, e, accuracy: 1e-9, message, file: file, line: line)
        }
    }

    // MARK: - The adjustable step

    func testAStepMovesTheDividerFivePercentOfTheSplit() throws {
        let divider = try XCTUnwrap(Self.dividers(Self.two).first)
        assertShares(divider.sizes(stepping: 1), [0.55, 0.45], "increment")
        assertShares(divider.sizes(stepping: -1), [0.45, 0.55], "decrement")
    }

    /// Stepping stops at the neighbours' minimums: Files 200 points on the right, the agent 280
    /// on the left, of the 999 points the split leaves its two children; then nothing is written.
    func testStepsStopAtTheMinimums() throws {
        var layout = Self.two
        var written: [[Double]] = []
        func step(_ steps: Int) throws -> Bool {
            let divider = try XCTUnwrap(Self.dividers(layout).first)
            guard let sizes = divider.sizes(stepping: steps) else { return false }
            written.append(sizes)
            layout.resize(split: divider.split, to: sizes, hidden: [])
            return true
        }
        var increments = 0
        while increments < 30, try step(1) { increments += 1 }
        XCTAssertEqual(increments, 6, "0.50 → 0.55 … 0.75, then 0.799 at Files' minimum")
        let room = 999.0
        assertShares(written.last, [799 / room, 200 / room], "Files at its minimum")
        let split = try XCTUnwrap(layout.split(at: PanelSplitPath()))
        assertShares(split.sizes, [799 / room, 200 / room], "what the layout keeps")

        var decrements = 0
        while decrements < 30, try step(-1) { decrements += 1 }
        XCTAssertEqual(decrements, 11, "0.799 → 0.749 … 0.299, then 0.280 at the agent's minimum")
        assertShares(written.last, [280 / room, 719 / room], "the agent at its minimum")
    }

    /// In a split of three, 2000 points wide so no minimum stops it, a step changes only the
    /// divider's two neighbours.
    func testAStepChangesOnlyItsTwoNeighbours() throws {
        var layout = Self.two
        layout.split(.git, beside: layout.focus, edge: .right)
        let split = try XCTUnwrap(layout.split(at: PanelSplitPath()))
        XCTAssertEqual(split.sizes, [0.5, 0.25, 0.25])
        let dividers = Self.dividers(layout, in: CGRect(x: 0, y: 0, width: 2000, height: 600))
        XCTAssertEqual(dividers.count, 2)
        assertShares(dividers[0].sizes(stepping: 1), [0.55, 0.2, 0.25], "the first divider")
        assertShares(dividers[1].sizes(stepping: -1), [0.5, 0.2, 0.3], "the second divider")
    }

    /// What a step gives is written once, through the store's `resize`, as a drag's release.
    func testAStepIsWrittenThroughTheStoresResize() throws {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "PanelDividerAccessibilityTests"))
        defaults.removePersistentDomain(forName: "PanelDividerAccessibilityTests")
        defer { defaults.removePersistentDomain(forName: "PanelDividerAccessibilityTests") }
        let store = PanelLayoutStore(defaults: defaults)
        let session = UUID()
        store.set(Self.two, for: session)
        let divider = try XCTUnwrap(Self.dividers(store.drawn(session, hiding: [])).first)
        let sizes = try XCTUnwrap(divider.sizes(stepping: 1))
        store.resize(session, split: divider.split, to: sizes, hiding: [])
        let saved = try XCTUnwrap(store.savedLayout(of: session).split(at: PanelSplitPath()))
        assertShares(saved.sizes, [0.55, 0.45])
    }

    // MARK: - What VoiceOver reads

    func testTheLabelNamesBothSidesAndTheValueIsAPercent() throws {
        var layout = Self.two
        layout.split(.tasks, beside: layout.focus, edge: .bottom)
        // Agent | (Files / Tasks): the outer divider and the one inside the right column.
        let dividers = Self.dividers(layout)
        XCTAssertEqual(dividers.map(\.before), [[.agent], [.files]])
        XCTAssertEqual(dividers.map(\.after), [[.files, .tasks], [.tasks]])
        XCTAssertEqual(dividers[0].accessibilityLabel,
                       L10n.panelDividerLabel(before: SessionTab.agent.label,
                                              after: "\(SessionTab.files.label), \(SessionTab.tasks.label)"))
        XCTAssertEqual(dividers[1].accessibilityLabel,
                       L10n.panelDividerLabel(before: SessionTab.files.label, after: SessionTab.tasks.label))
        XCTAssertEqual(dividers[0].accessibilityValue, L10n.panelDividerValue(percent: 50))
        let moved = try XCTUnwrap(dividers[0].sizes(stepping: -1))
        layout.resize(split: dividers[0].split, to: moved, hidden: [])
        XCTAssertEqual(Self.dividers(layout)[0].accessibilityValue, L10n.panelDividerValue(percent: 45))
    }
}
