// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The smallest a session's panels are drawn, in points (`PanelMinimums`): a leaf's is its tab's,
/// a split's adds up along its axis; a divider stops at its neighbours' minimums; a panel splits
/// only when both halves fit.
final class PanelMinimumsTests: XCTestCase {
    private func assertSizes(_ sizes: [Double]?, _ expected: [Double], file: StaticString = #filePath, line: UInt = #line) {
        guard let sizes else { return XCTFail("no sizes", file: file, line: line) }
        XCTAssertEqual(sizes.count, expected.count, file: file, line: line)
        for (size, value) in zip(sizes, expected) {
            XCTAssertEqual(size, value, accuracy: 1e-9, file: file, line: line)
        }
    }

    private func leaf(_ tab: SessionTab, in layout: PanelLayout, file: StaticString = #filePath,
                      line: UInt = #line) throws -> PanelLeafID {
        try XCTUnwrap(layout.leafID(containing: tab), "no leaf shows \(tab)", file: file, line: line)
    }

    private func dividers(of layout: PanelLayout, in size: CGSize) -> [PanelDivider] {
        PanelPlacement.items(of: layout, in: CGRect(origin: .zero, size: size)).compactMap { item in
            if case .divider(let divider) = item { return divider }
            return nil
        }
    }

    private func frame(of tab: SessionTab, in layout: PanelLayout, size: CGSize) -> CGRect? {
        for case .leaf(let leaf, let frame) in PanelPlacement.items(of: layout, in: CGRect(origin: .zero, size: size))
        where leaf.active == tab {
            return frame
        }
        return nil
    }

    func testEachTabHasItsMinimum() {
        XCTAssertEqual(PanelMinimums.size(of: .agent), CGSize(width: 280, height: 200))
        XCTAssertEqual(PanelMinimums.size(of: .shell), CGSize(width: 240, height: 120))
        XCTAssertEqual(PanelMinimums.size(of: .files), CGSize(width: 200, height: 160))
        for tab in SessionTab.allCases {
            let size = PanelMinimums.size(of: tab)
            XCTAssertGreaterThan(size.width, 0, "\(tab)")
            XCTAssertGreaterThan(size.height, 0, "\(tab)")
        }
        XCTAssertEqual(PanelMinimums.size(of: .agentAlone), PanelMinimums.size(of: .agent), "a leaf's is its tab's")
    }

    /// The Mac's smallest window (900 × 600) with its widest sidebar (320) and the tab bar (44)
    /// leaves the panels 536 points across; the toolbar, the project bar and the chat bar take
    /// about 130 of the height. Any two tabs fit there side by side, and stacked.
    func testTheMacsSmallestWindowHoldsAnyTwoPanels() {
        let smallest = CGSize(width: 900 - 320 - 44, height: 600 - 130)
        for first in SessionTab.allCases {
            for second in SessionTab.allCases where second != first {
                var layout = PanelLayout(root: .leaf(PanelLeaf(id: 1, tabs: [first], active: first)), focus: 1)
                layout.split(second, beside: 1, edge: .right)
                let sideBySide = PanelMinimums.size(of: layout)
                XCTAssertLessThanOrEqual(sideBySide.width, smallest.width, "\(first) | \(second)")
                XCTAssertLessThanOrEqual(sideBySide.height, smallest.height, "\(first) | \(second)")
                layout = PanelLayout(root: .leaf(PanelLeaf(id: 1, tabs: [first], active: first)), focus: 1)
                layout.split(second, beside: 1, edge: .bottom)
                XCTAssertLessThanOrEqual(PanelMinimums.size(of: layout).height, smallest.height, "\(first) / \(second)")
            }
        }
    }

    /// The agent on the left; on the right Files over the shell beside Git. Shell | Git: 240 + 1 +
    /// 240 across, the taller one's 160 down. Files over them: the wider 481 across, 160 + 1 + 160
    /// down. The whole: 280 + 1 + 481 across, the taller 321 down.
    func testAThreeLevelTreesMinimumAddsUpAlongEachSplit() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        layout.split(.shell, beside: try leaf(.files, in: layout), edge: .bottom)
        layout.split(.git, beside: try leaf(.shell, in: layout), edge: .right)
        guard case .split(let root) = layout.root, case .split(let column) = root.children[1],
              case .split(let row) = column.children[1] else {
            return XCTFail("three levels: \(layout.root)")
        }
        XCTAssertEqual(PanelMinimums.size(of: .split(row)), CGSize(width: 481, height: 160))
        XCTAssertEqual(PanelMinimums.size(of: .split(column)), CGSize(width: 481, height: 321))
        XCTAssertEqual(PanelMinimums.size(of: layout), CGSize(width: 762, height: 321))
    }

    /// The agent, Files and Git side by side in 1000 points (and two dividers): a divider gives
    /// room only between its two neighbours, and stops where one of them reaches its minimum.
    func testADragInAThreeChildSplitStopsAtTheNeighboursMinimum() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        layout.split(.git, beside: try leaf(.files, in: layout), edge: .right)
        XCTAssertEqual(layout.split(at: PanelSplitPath())?.sizes, [0.5, 0.25, 0.25])
        let size = CGSize(width: 1002, height: 600)
        let lines = dividers(of: layout, in: size)
        XCTAssertEqual(lines.count, 2)
        // Between Files (200 at least) and Git (240): the agent keeps its half.
        assertSizes(lines[1].sizes(at: CGPoint(x: 0, y: 300)), [0.5, 0.2, 0.3])
        assertSizes(lines[1].sizes(at: CGPoint(x: 2000, y: 300)), [0.5, 0.26, 0.24])
        // Between the agent (280) and Files: Git keeps its quarter.
        assertSizes(lines[0].sizes(at: CGPoint(x: 0, y: 300)), [0.28, 0.47, 0.25])
        assertSizes(lines[0].sizes(at: CGPoint(x: 2000, y: 300)), [0.55, 0.2, 0.25])
    }

    /// A neighbour that is a split stops the divider at the split's minimum: Files over the shell
    /// is 240 wide at least, the shell's width.
    func testANeighbourThatIsASplitStopsAtItsMinimum() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        layout.split(.shell, beside: try leaf(.files, in: layout), edge: .bottom)
        let line = try XCTUnwrap(dividers(of: layout, in: CGSize(width: 1001, height: 600)).first)
        XCTAssertEqual(line.split, PanelSplitPath())
        assertSizes(line.sizes(at: CGPoint(x: 2000, y: 300)), [0.76, 0.24])
    }

    /// A panel is never drawn below its minimum: Files saved at a tenth of 1000 points is drawn
    /// 200 wide.
    func testAPanelIsDrawnAtLeastAtItsMinimum() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        XCTAssertTrue(layout.resizing(to: [0.9, 0.1]))
        let size = CGSize(width: 1001, height: 600)
        XCTAssertEqual(frame(of: .files, in: layout, size: size), CGRect(x: 801, y: 0, width: 200, height: 600))
        XCTAssertEqual(frame(of: .agent, in: layout, size: size), CGRect(x: 0, y: 0, width: 800, height: 600))
        XCTAssertEqual(layout.split(at: PanelSplitPath())?.sizes, [0.9, 0.1], "the saved shares stay")
    }

    /// The agent alone splits to the right when both minimums fit across (280 + 1 + 200 for
    /// Files), and down when both fit down (200 + 1 + 120 for the shell); each must also fit the
    /// other way.
    func testSplittingDependsOnTheSize() {
        let layout = PanelLayout.agentAlone
        XCTAssertTrue(PanelMinimums.canSplit(1, toward: .right, with: .files, in: layout, size: CGSize(width: 481, height: 600)))
        XCTAssertFalse(PanelMinimums.canSplit(1, toward: .right, with: .files, in: layout, size: CGSize(width: 480, height: 600)))
        XCTAssertTrue(PanelMinimums.canSplit(1, toward: .left, with: .files, in: layout, size: CGSize(width: 481, height: 600)))
        XCTAssertTrue(PanelMinimums.canSplit(1, toward: .bottom, with: .shell, in: layout, size: CGSize(width: 600, height: 321)))
        XCTAssertFalse(PanelMinimums.canSplit(1, toward: .top, with: .shell, in: layout, size: CGSize(width: 600, height: 320)))
        XCTAssertFalse(PanelMinimums.canSplit(1, toward: .bottom, with: .shell, in: layout, size: CGSize(width: 239, height: 600)),
                       "each must fit across too")
        XCTAssertFalse(PanelMinimums.canSplit(7, toward: .right, with: .files, in: layout, size: CGSize(width: 1000, height: 600)),
                       "no such leaf")
    }

    /// The check works on the rectangles as drawn: Files saved at a tenth is drawn 200 wide, so
    /// Tasks (200 wide) fits under it and the shell (240) does not; drawn from the saved share
    /// alone it would be 100 wide and fit nothing.
    func testSplittingLooksAtTheDrawnRectangles() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        XCTAssertTrue(layout.resizing(to: [0.9, 0.1]))
        let files = try leaf(.files, in: layout)
        let size = CGSize(width: 1001, height: 600)
        XCTAssertTrue(PanelMinimums.canSplit(files, toward: .bottom, with: .tasks, in: layout, size: size))
        XCTAssertFalse(PanelMinimums.canSplit(files, toward: .bottom, with: .shell, in: layout, size: size))
        XCTAssertFalse(PanelMinimums.canSplit(files, toward: .right, with: .tasks, in: layout, size: size))
        XCTAssertTrue(PanelMinimums.canSplit(1, toward: .right, with: .tasks, in: layout, size: size))
        let drawn = try XCTUnwrap(frame(of: .files, in: layout, size: size))
        XCTAssertTrue(PanelMinimums.canSplit(drawn, showing: .files, with: .tasks, toward: .top))
    }

    /// The whole side of the panels splits when the layout it leaves fits by its minimums: the
    /// agent (280 × 200) over Files (200 × 160) with Git (240 × 160) beside them, or below. Never
    /// in compact mode, even where the layout it leaves would fit.
    func testSplittingTheWholeSideDependsOnTheLayoutItLeaves() {
        var stacked = PanelLayout.agentAlone
        stacked.split(.files, beside: 1, edge: .bottom)
        let canSplit = { (edge: PanelEdge, tab: SessionTab, width: CGFloat, height: CGFloat) in
            PanelMinimums.canSplitRoot(stacked, toward: edge, with: tab, size: CGSize(width: width, height: height))
        }
        XCTAssertTrue(canSplit(.right, .git, 521, 361))
        XCTAssertFalse(canSplit(.left, .git, 520, 361))
        XCTAssertTrue(canSplit(.bottom, .git, 280, 522))
        XCTAssertFalse(canSplit(.top, .git, 280, 521))
        // Files leaves its panel: beside the agent it needs 481 across. Compact at 360 down.
        XCTAssertTrue(canSplit(.right, .files, 481, 361))
        XCTAssertTrue(PanelMinimums.isCompact(stacked, in: CGSize(width: 481, height: 360)))
        XCTAssertFalse(canSplit(.right, .files, 481, 360), "compact mode")
        XCTAssertFalse(canSplit(.right, .git, 0, 0), "not drawn yet")
    }
}

private extension PanelLayout {
    /// The root split's shares set to `sizes`; false without a root split.
    mutating func resizing(to sizes: [Double]) -> Bool {
        guard case .split(var split) = root else { return false }
        split.sizes = sizes
        root = .split(split)
        return true
    }
}
