// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The divider between a session's panels (`SessionSplit`), the Mac's and the iPad's: a drag
/// stops where either of its neighbours would go below its minimum (`PanelMinimums`).
final class SessionSplitTests: XCTestCase {
    func testThePointerTakesTheDragNearTheLine() {
        XCTAssertEqual(SessionSplit.dragArea, 11)
    }

    private func assertSizes(_ sizes: [Double]?, _ expected: [Double], file: StaticString = #filePath, line: UInt = #line) {
        guard let sizes else { return XCTFail("no sizes", file: file, line: line) }
        XCTAssertEqual(sizes.count, expected.count, file: file, line: line)
        for (size, value) in zip(sizes, expected) {
            XCTAssertEqual(size, value, accuracy: 1e-9, file: file, line: line)
        }
    }

    /// Two children 1000 points long, a divider between them: the divider goes where the pointer
    /// is, from the first's minimum (280) to where the second keeps its own (240).
    func testADragOfTwoChildrenStopsAtTheirMinimums() {
        let minimums: [CGFloat] = [280, 240]
        let expected: [(CGFloat, Double)] = [(-40, 0.28), (10, 0.28), (300, 0.3), (500, 0.5), (700, 0.7),
                                             (990, 0.76), (2000, 0.76)]
        for (position, first) in expected {
            assertSizes(SessionSplit.sizes([0.5, 0.5], draggingDividerAfter: 0, to: position, length: 1001,
                                           minimums: minimums), [first, 1 - first])
        }
        XCTAssertNil(SessionSplit.sizes([0.5, 0.5], draggingDividerAfter: 0, to: 10, length: 0, minimums: minimums),
                     "no size yet: the shares stay")
        XCTAssertNil(SessionSplit.sizes([0.5, 0.5], draggingDividerAfter: 0, to: 10, length: 401, minimums: minimums),
                     "the two cannot both have their minimums")
    }

    /// A divider shares only its two neighbours' space: the third child keeps its share.
    func testADividerOfThreeChildrenMovesOnlyItsNeighbours() {
        // 1002 points: 1000 for the children, one for each divider. The second child starts at
        // 251 (the first child's 250 and a divider); it and the third have 750 between them.
        let sizes = [0.25, 0.25, 0.5]
        let minimums: [CGFloat] = [200, 200, 200]
        assertSizes(SessionSplit.sizes(sizes, draggingDividerAfter: 1, to: 251 + 375, length: 1002, minimums: minimums),
                    [0.25, 0.375, 0.375])
        // It stops at each neighbour's minimum.
        assertSizes(SessionSplit.sizes(sizes, draggingDividerAfter: 1, to: 260, length: 1002, minimums: minimums),
                    [0.25, 0.2, 0.55])
        assertSizes(SessionSplit.sizes(sizes, draggingDividerAfter: 1, to: 2000, length: 1002, minimums: minimums),
                    [0.25, 0.55, 0.2])
        // The first divider leaves the last child as it was.
        assertSizes(SessionSplit.sizes(sizes, draggingDividerAfter: 0, to: 200, length: 1002, minimums: minimums),
                    [0.2, 0.3, 0.5])
        XCTAssertNil(SessionSplit.sizes(sizes, draggingDividerAfter: 2, to: 100, length: 1002, minimums: minimums))
    }

    /// Shares that would leave a child below its minimum are drawn with the minimum, the room
    /// taken from the others in proportion to what each has above its own.
    func testSharesBelowAMinimumShowAtIt() {
        assertSizes(SessionSplit.shown([0.1, 0.9], minimums: [280, 240], length: 1001), [0.28, 0.72])
        assertSizes(SessionSplit.shown([0.95, 0.05], minimums: [160, 120], length: 601), [0.8, 0.2])
        // The middle one's 50 points go up to 200: the first gives 300/550 of the 150, the last
        // 250/550.
        assertSizes(SessionSplit.shown([0.5, 0.05, 0.45], minimums: [200, 200, 200], length: 1002),
                    [(500 - 150.0 * 300 / 550) / 1000, 0.2, (450 - 150.0 * 250 / 550) / 1000])
        assertSizes(SessionSplit.shown([0.25, 0.25, 0.5], minimums: [200, 200, 200], length: 1002), [0.25, 0.25, 0.5])
        // When they cannot all fit, the shares stay (compact mode draws the layout then).
        assertSizes(SessionSplit.shown([0.1, 0.9], minimums: [280, 240], length: 401), [0.1, 0.9])
    }

    func testEachChildGetsItsShareOfTheSpaceLeftByTheDividers() {
        XCTAssertEqual(SessionSplit.lengths([0.5, 0.5], length: 1001), [500, 500])
        XCTAssertEqual(SessionSplit.lengths([0.25, 0.25, 0.5], length: 1002), [250, 250, 500])
    }

    // MARK: Laying out the tree

    /// Each item's rectangle, to a hundredth of a point.
    private func frames(_ items: [PanelPlacement]) -> [String] {
        func text(_ frame: CGRect) -> String {
            let values = [frame.minX, frame.minY, frame.width, frame.height].map { ($0 * 100).rounded() / 100 }
            return "\(values[0]),\(values[1]) \(values[2])x\(values[3])"
        }
        return items.map { item in
            switch item {
            case .leaf(let leaf, let frame):
                return "\(leaf.active.rawValue) \(text(frame))"
            case .covered(let leaf, let frame):
                return "(\(leaf.active.rawValue)) \(text(frame))"
            case .divider(let divider):
                return "| \(text(divider.frame))"
            }
        }
    }

    /// Two panels are laid out as two stacks did: the first's share of the room the divider
    /// leaves, the divider, the second.
    func testTwoPanelsAreLaidOutAsBefore() {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        XCTAssertEqual(frames(PanelPlacement.items(of: layout, in: CGRect(x: 0, y: 0, width: 1001, height: 600))),
                       ["agent 0.0,0.0 500.0x600.0", "| 500.0,0.0 1.0x600.0", "files 501.0,0.0 500.0x600.0"])
        XCTAssertEqual(frames(PanelPlacement.items(of: .agentAlone, in: CGRect(x: 0, y: 0, width: 1001, height: 600))),
                       ["agent 0.0,0.0 1001.0x600.0"])
    }

    /// Three panels in two levels, in the order nested stacks draw them; a split being dragged
    /// is laid out with the drag's shares, none below its minimum: Git keeps its 160 points.
    func testATreeIsLaidOutInDrawingOrder() {
        let layout = threePanels
        XCTAssertEqual(frames(PanelPlacement.items(of: layout, in: CGRect(x: 0, y: 0, width: 1001, height: 601))),
                       ["agent 0.0,0.0 500.0x601.0", "| 500.0,0.0 1.0x601.0",
                        "git 501.0,0.0 500.0x300.0", "| 501.0,300.0 500.0x1.0", "tasks 501.0,301.0 500.0x300.0"])
        let dragged = PanelDrag(split: PanelSplitPath(indices: [1]), sizes: [0.2, 0.8])
        XCTAssertEqual(frames(PanelPlacement.items(of: layout, in: CGRect(x: 0, y: 0, width: 1001, height: 601),
                                                   dragged: dragged)),
                       ["agent 0.0,0.0 500.0x601.0", "| 500.0,0.0 1.0x601.0",
                        "git 501.0,0.0 500.0x160.0", "| 501.0,160.0 500.0x1.0", "tasks 501.0,161.0 500.0x440.0"])
    }

    /// Each tab's view is keyed by its tab: moving it to another panel keeps it.
    func testEachViewIsKeyedByItsTab() {
        let layout = threePanels
        let git = layout.leafID(containing: .git) ?? 0
        let moved = layout.applying(.drop(.agent, on: PanelDropTarget(leaf: git, zone: .right)))
        func tabKeys(_ layout: PanelLayout) -> Set<PanelPlacement.Key> {
            Set(PanelPlacement.items(of: layout, in: CGRect(x: 0, y: 0, width: 1001, height: 601)).map(\.id)
                .filter { if case .tab = $0 { return true } else { return false } })
        }
        XCTAssertNotEqual(moved.leaves.map(\.active), layout.leaves.map(\.active), "the agent moved")
        XCTAssertTrue(tabKeys(layout).contains(.tab(.agent)))
        XCTAssertEqual(tabKeys(layout), tabKeys(moved), "the same views, in other places")
    }

    /// A divider's drag reads the position along its split, from the split's start.
    func testADividerDragsItsOwnSplit() throws {
        let items = PanelPlacement.items(of: threePanels, in: CGRect(x: 0, y: 0, width: 1001, height: 601))
        let dividers = items.compactMap { item -> PanelDivider? in
            if case .divider(let divider) = item { return divider }
            return nil
        }
        let stacked = try XCTUnwrap(dividers.last)
        XCTAssertEqual(stacked.split, PanelSplitPath(indices: [1]))
        assertSizes(stacked.sizes(at: CGPoint(x: 700, y: 0.4 * 600)), [0.4, 0.6])
        assertSizes(dividers[0].sizes(at: CGPoint(x: 0.3 * 1000, y: 50)), [0.3, 0.7])
    }

    // MARK: Writing the shares back

    /// The agent on the left, Git over Tasks on the right.
    private var threePanels: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.git, beside: 1, edge: .right)
        layout.split(.tasks, beside: 2, edge: .bottom)
        return layout
    }

    private func sizes(of layout: PanelLayout, at path: [Int]) -> [Double]? {
        layout.split(at: PanelSplitPath(indices: path))?.sizes
    }

    private func resized(_ layout: PanelLayout, _ sizes: [Double], at path: [Int],
                         hidden: Set<SessionTab> = []) -> PanelLayout {
        var layout = layout
        layout.resize(split: PanelSplitPath(indices: path), to: sizes, hidden: hidden)
        return layout
    }

    func testAReleasedDividerWritesItsSplitsShares() {
        let layout = threePanels
        let columns = resized(layout, [0.7, 0.3], at: [])
        assertSizes(sizes(of: columns, at: []), [0.7, 0.3])
        assertSizes(sizes(of: columns, at: [1]), [0.5, 0.5])
        let stacked = resized(layout, [0.4, 0.6], at: [1])
        assertSizes(sizes(of: stacked, at: []), [0.5, 0.5])
        assertSizes(sizes(of: stacked, at: [1]), [0.4, 0.6])
    }

    /// With Git hidden the right column shows Tasks alone: the divider drawn is the saved one
    /// between the agent and the column, and the column keeps Git over Tasks.
    func testADividerDrawnWithoutAHiddenTabWritesTheSavedSplit() {
        let layout = threePanels
        let drawn = layout.resolve(hidden: [.git])
        XCTAssertEqual(drawn.leaves.map(\.tabs), [[.agent], [.tasks]])
        let written = resized(layout, [0.6, 0.4], at: [], hidden: [.git])
        assertSizes(sizes(of: written, at: []), [0.6, 0.4])
        assertSizes(sizes(of: written, at: [1]), [0.5, 0.5])
        XCTAssertEqual(written.leaves.map(\.tabs), [[.agent], [.git], [.tasks]])
    }

    /// Three side by side with the middle one hidden: the two drawn share the space they had.
    func testTheHiddenChildKeepsItsShare() {
        var layout = PanelLayout.agentAlone
        layout.split(.git, beside: 1, edge: .right)
        layout.split(.files, beside: 2, edge: .right)
        assertSizes(sizes(of: layout, at: []), [0.5, 0.25, 0.25])
        let written = resized(layout, [0.5, 0.5], at: [], hidden: [.git])
        assertSizes(sizes(of: written, at: []), [0.375, 0.25, 0.375])
    }
}
