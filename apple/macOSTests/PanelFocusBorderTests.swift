// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreGraphics
import XCTest
@testable import KoeCode

/// The focused panel's border (`PanelPlacement.focusBorder`): 1 pt of the accent at half its
/// opacity, drawn with two panels or more, on the rectangle the focused panel is drawn in, so it lies over the panel's own edges and never
/// over a divider; none with one panel, nor in compact mode.
final class PanelFocusBorderTests: XCTestCase {
    private let bounds = CGRect(x: 0, y: 0, width: 1200, height: 800)

    /// The agent on the left; Files over Tasks on the right.
    private var three: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        layout.split(.tasks, beside: layout.leaves[1].id, edge: .bottom)
        return layout
    }

    /// Three levels: the agent on the left; on the right Files over Tasks beside Contexto.
    private var four: PanelLayout {
        var layout = three
        layout.split(.context, beside: layout.leaves[2].id, edge: .right)
        return layout
    }

    /// The frame is the one the desktop draws: 1 pt of the accent at half its opacity.
    func testTheBorderIsOnePointOfHalfTheAccent() {
        XCTAssertEqual(PanelPlacement.focusBorderWidth, 1)
        XCTAssertEqual(PanelPlacement.focusBorderOpacity, 0.5)
    }

    func testOnePanelHasNoBorder() {
        let items = PanelPlacement.items(of: .agentAlone, in: bounds)
        XCTAssertNil(PanelPlacement.focusBorder(of: PanelLayout.agentAlone.focus, in: items))
    }

    /// With two, three or four panels and the focus on each one, the border is the focused
    /// panel's rectangle: inside the panels' space, over no divider.
    func testTheBorderIsTheFocusedPanelsRectangle() throws {
        var two = PanelLayout.agentAlone
        two.split(.files, beside: 1, edge: .right)
        for layout in [two, three, four] {
            for leaf in layout.leaves {
                var focused = layout
                focused.moveFocus(to: leaf.id)
                let items = PanelPlacement.items(of: focused, in: bounds)
                let border = try XCTUnwrap(PanelPlacement.focusBorder(of: focused.focus, in: items),
                                           "\(layout.leaves.count) panels, the focus on \(leaf.active)")
                XCTAssertEqual(border, frame(of: leaf.id, in: items), "on \(leaf.active)'s rectangle")
                XCTAssertTrue(bounds.contains(border), "inside the panels' space")
                for divider in dividers(in: items) {
                    let overlap = border.intersection(divider)
                    XCTAssertTrue(overlap.isNull || overlap.width * overlap.height == 0,
                                  "over no divider (\(leaf.active), divider at \(divider))")
                }
            }
        }
    }

    /// The border follows the focus, nested in any level, and not the panel's place: with the
    /// focus on Contexto, the last panel, it is Contexto's rectangle.
    func testTheBorderFollowsTheFocusToANestedPanel() throws {
        let layout = four
        let context = try XCTUnwrap(layout.leafID(containing: .context))
        XCTAssertEqual(layout.focus, context, "the panel split last has the focus")
        let items = PanelPlacement.items(of: layout, in: bounds)
        let border = try XCTUnwrap(PanelPlacement.focusBorder(of: layout.focus, in: items))
        let agent = try XCTUnwrap(frame(of: try XCTUnwrap(layout.leafID(containing: .agent)), in: items))
        XCTAssertGreaterThan(border.minX, agent.maxX, "on the right, not on the agent")
        XCTAssertGreaterThan(border.minY, 0, "below Files")
        XCTAssertEqual(border.maxX, bounds.maxX, accuracy: 0.01)
        XCTAssertEqual(border.maxY, bounds.maxY, accuracy: 0.01)
    }

    /// In compact mode only the focused panel is drawn, whole: no border.
    func testCompactModeHasNoBorder() {
        let small = CGRect(x: 0, y: 0, width: 400, height: 300)
        XCTAssertTrue(PanelMinimums.isCompact(four, in: small.size))
        let items = PanelPlacement.items(of: four, in: small)
        XCTAssertNil(PanelPlacement.focusBorder(of: four.focus, in: items))
        // The same layout with room: the border is back.
        XCTAssertNotNil(PanelPlacement.focusBorder(of: four.focus, in: PanelPlacement.items(of: four, in: bounds)))
    }

    // MARK: - Helpers

    private func frame(of leaf: PanelLeafID, in items: [PanelPlacement]) -> CGRect? {
        for item in items {
            if case .leaf(let drawn, let frame) = item, drawn.id == leaf { return frame }
        }
        return nil
    }

    private func dividers(in items: [PanelPlacement]) -> [CGRect] {
        items.compactMap { item in
            if case .divider(let divider) = item { return divider.frame }
            return nil
        }
    }
}
