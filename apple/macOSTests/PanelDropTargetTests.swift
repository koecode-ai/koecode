// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The drop target over a session's panels measures zero while no tab is dragged, so the panels
/// below get every click, scroll and drag of their own; the Mac and the iPad share the rule
/// (`PanelDropOverlay.targetSize`). The iPad's drag beginning and end are in iPadTabDragTests.
@MainActor
final class PanelDropTargetTests: XCTestCase {
    private let panels = CGSize(width: 1200, height: 800)

    func testWithoutADragTheTargetMeasuresZero() {
        XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: SessionTabDragMonitor()), .zero)
    }

    func testASeededDragCoversThePanelsAndClearingItEndsIt() {
        let monitor = SessionTabDragMonitor()
        monitor.seeded = PanelDragSeed(tab: .git, target: PanelDropTarget(leaf: PanelLayout.agentAlone.focus, zone: .bottom))
        XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: monitor), panels)
        monitor.seeded = nil
        XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: monitor), .zero)
    }

    /// A drag the system ended without the target hearing that it left draws no preview.
    func testNoPreviewOnceTheDragIsOver() {
        let monitor = SessionTabDragMonitor()
        let layout = PanelLayout.agentAlone
        let items = PanelPlacement.items(of: layout, in: CGRect(origin: .zero, size: panels))
        let stale = PanelDragHover(tab: .git, location: CGPoint(x: 600, y: 700))
        XCTAssertNil(PanelDropOverlay.shownHover(stale, monitor: monitor, items: items))

        let seed = PanelDragSeed(tab: .git, target: PanelDropTarget(leaf: layout.focus, zone: .bottom))
        monitor.seeded = seed
        XCTAssertEqual(PanelDropOverlay.shownHover(nil, monitor: monitor, items: items), seed.hover(in: items))
        XCTAssertEqual(PanelDropOverlay.shownHover(stale, monitor: monitor, items: items), stale)
    }

    /// A drag seeded on a whole side is held within the strip along that edge of the panels.
    func testASeedOnAWholeSideIsHeldInTheStrip() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: layout.focus, edge: .bottom)
        let bounds = CGRect(origin: .zero, size: panels)
        for edge in [PanelEdge.left, .right, .top, .bottom] {
            let seed = PanelDragSeed(tab: .git, target: .root(edge))
            let hover = try XCTUnwrap(seed.hover(in: PanelPlacement.items(of: layout, in: bounds)))
            XCTAssertEqual(PanelDropOffer(dropping: .git, at: hover.location, on: layout, in: bounds)?.target, .root(edge))
        }
    }
}
