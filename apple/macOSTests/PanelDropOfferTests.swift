// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// A tab dragged from the tab bar onto the Mac's panels (`PanelDropOffer`): one target over every
/// panel, the four edges and the centre of each as the common table's `target` reads them on the
/// rectangles actually drawn, an edge offered only when the two panels fit by their minimums, and
/// a preview that is exactly the rectangle of the leaf that shows the tab after the drop, inset by
/// a divider's thickness.
final class PanelDropOfferTests: XCTestCase {
    private static let large = CGRect(x: 0, y: 0, width: 1600, height: 1000)
    private static let margin = SessionSplit.dividerThickness
    private static let zones: [PanelDropZone] = [.left, .right, .top, .bottom, .center]

    /// Agent | Files.
    private static var two: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: layout.focus, edge: .right)
        return layout
    }

    /// Agent | (Web / Files).
    private static var three: PanelLayout {
        var layout = two
        layout.split(.web, beside: layout.focus, edge: .top)
        return layout
    }

    /// (Agent / Shell) | (Web / Files).
    private static var four: PanelLayout {
        var layout = three
        layout.moveFocus(to: layout.leafID(containing: .agent)!)
        layout.split(.shell, beside: layout.focus, edge: .bottom)
        return layout
    }

    /// Each leaf's rectangle as `PanelTreeView` draws it.
    private static func drawn(_ layout: PanelLayout, in bounds: CGRect) -> [PanelLeafID: CGRect] {
        var frames: [PanelLeafID: CGRect] = [:]
        for case .leaf(let leaf, let frame) in PanelPlacement.items(of: layout, in: bounds) {
            frames[leaf.id] = frame
        }
        return frames
    }

    /// A point of `frame` in `zone`: 5 points in from an edge, halfway along it; the middle for
    /// the centre.
    /// A point of a panel's zone, past the strip along the outer edge of them all.
    private static func point(in frame: CGRect, zone: PanelDropZone) -> CGPoint {
        switch zone {
        case .left: return CGPoint(x: frame.minX + 30, y: frame.midY)
        case .right: return CGPoint(x: frame.maxX - 30, y: frame.midY)
        case .top: return CGPoint(x: frame.midX, y: frame.minY + 30)
        case .bottom: return CGPoint(x: frame.midX, y: frame.maxY - 30)
        case .center: return CGPoint(x: frame.midX, y: frame.midY)
        }
    }

    // MARK: - The preview is the new leaf's rectangle

    /// With 1 to 4 panels, each zone of each panel: the target is that panel and zone, and the
    /// preview is the rectangle the table's drop leaves the tab's leaf in, as it will be drawn,
    /// with a divider's margin. For a tab off screen it also lies on the panel's side the zone
    /// names, half of it, or the whole panel for the centre.
    func testEachZoneOfEachPanelPreviewsTheLeafTheDropLeaves() throws {
        for layout in [PanelLayout.agentAlone, Self.two, Self.three, Self.four] {
            let frames = Self.drawn(layout, in: Self.large)
            for leaf in layout.leaves {
                let frame = try XCTUnwrap(frames[leaf.id])
                for zone in Self.zones {
                    let context = "\(layout.leaves.map(\.active)), \(leaf.active), \(zone)"
                    let offer = try XCTUnwrap(PanelDropOffer(dropping: .git, at: Self.point(in: frame, zone: zone),
                                                             on: layout, in: Self.large), context)
                    let target = PanelDropTarget(leaf: leaf.id, zone: zone)
                    XCTAssertEqual(offer.target, target, context)

                    let dropped = layout.applying(.drop(.git, on: target))
                    let leafAfter = try XCTUnwrap(dropped.leafID(containing: .git))
                    let after = try XCTUnwrap(Self.drawn(dropped, in: Self.large)[leafAfter])
                    XCTAssertEqual(offer.preview, after.insetBy(dx: Self.margin, dy: Self.margin), context)

                    // Within a divider: a split along its parent's axis joins the parent, whose
                    // dividers then share the room again.
                    let inner = frame.insetBy(dx: Self.margin, dy: Self.margin)
                    let slack = SessionSplit.dividerThickness
                    let half = { (length: CGFloat) in (length - SessionSplit.dividerThickness) / 2 - 2 * Self.margin }
                    switch zone {
                    case .center:
                        XCTAssertEqual(offer.preview, inner, context)
                    case .left, .right:
                        XCTAssertEqual(offer.preview.minY, inner.minY, context)
                        XCTAssertEqual(offer.preview.height, inner.height, context)
                        XCTAssertEqual(offer.preview.width, half(frame.width), accuracy: slack, context)
                        let side = zone == .left ? (offer.preview.minX, inner.minX) : (offer.preview.maxX, inner.maxX)
                        XCTAssertEqual(side.0, side.1, accuracy: slack, context)
                    case .top, .bottom:
                        XCTAssertEqual(offer.preview.minX, inner.minX, context)
                        XCTAssertEqual(offer.preview.width, inner.width, context)
                        XCTAssertEqual(offer.preview.height, half(frame.height), accuracy: slack, context)
                        let side = zone == .top ? (offer.preview.minY, inner.minY) : (offer.preview.maxY, inner.maxY)
                        XCTAssertEqual(side.0, side.1, accuracy: slack, context)
                    }
                }
            }
        }
    }

    /// The figures of one drop: Shell on the right edge of Files, in Agent | Files 1000 points
    /// wide. The shares become [0.5, 0.25, 0.25], so Shell is drawn from 750.5 and 249.5 wide.
    func testShellOnTheRightEdgeOfFiles() throws {
        let bounds = CGRect(x: 0, y: 0, width: 1000, height: 600)
        let files = try XCTUnwrap(Self.two.leafID(containing: .files))
        let offer = try XCTUnwrap(PanelDropOffer(dropping: .shell, at: CGPoint(x: 970, y: 300), on: Self.two, in: bounds))
        XCTAssertEqual(offer.target, PanelDropTarget(leaf: files, zone: .right))
        XCTAssertEqual(offer.preview, CGRect(x: 751.5, y: 1, width: 247.5, height: 598))
    }

    /// A tab that leaves another panel: the preview is where it ends up once its old panel has
    /// closed, not half of the panel it was dropped on as drawn now.
    func testATabFromAnotherPanelPreviewsWhereItEndsUp() throws {
        let agent = try XCTUnwrap(Self.two.leafID(containing: .agent))
        let frame = try XCTUnwrap(Self.drawn(Self.two, in: Self.large)[agent])
        let offer = try XCTUnwrap(PanelDropOffer(dropping: .files, at: Self.point(in: frame, zone: .bottom),
                                                 on: Self.two, in: Self.large))
        XCTAssertEqual(offer.target, PanelDropTarget(leaf: agent, zone: .bottom))
        // Agent over Files, across the whole width.
        XCTAssertEqual(offer.preview, CGRect(x: 1, y: 501.5, width: 1598, height: 497.5))
    }

    // MARK: - The outer edge

    private static let sides: [PanelEdge] = [.left, .right, .top, .bottom]

    /// A point `depth` in from `side` of `bounds`, `along` it (a share of its length).
    private static func point(on side: PanelEdge, of bounds: CGRect, along: CGFloat = 0.3, depth: CGFloat = 5) -> CGPoint {
        switch side {
        case .left: return CGPoint(x: bounds.minX + depth, y: bounds.minY + bounds.height * along)
        case .right: return CGPoint(x: bounds.maxX - depth, y: bounds.minY + bounds.height * along)
        case .top: return CGPoint(x: bounds.minX + bounds.width * along, y: bounds.minY + depth)
        case .bottom: return CGPoint(x: bounds.minX + bounds.width * along, y: bounds.maxY - depth)
        }
    }

    /// With 2, 3 and 4 panels, each side of them all, also over a divider that reaches it: the
    /// target is that whole side, and the preview is the new panel's rectangle after the drop, from
    /// side to side, with the usual margin.
    func testTheOuterEdgePreviewsTheWholeSide() throws {
        var stacked = PanelLayout.agentAlone
        stacked.split(.files, beside: stacked.focus, edge: .bottom)
        for layout in [Self.two, stacked, Self.three, Self.four] {
            for side in Self.sides {
                for along in [0.3, 0.5, 0.9] {
                    let context = "\(layout.leaves.map(\.active)), \(side), \(along)"
                    let offer = try XCTUnwrap(PanelDropOffer(dropping: .git, at: Self.point(on: side, of: Self.large, along: along),
                                                             on: layout, in: Self.large), context)
                    XCTAssertEqual(offer.target, .root(side), context)
                    var expected = layout
                    expected.splitRoot(.git, edge: side)
                    let dropped = layout.applying(.drop(.git, on: offer.target))
                    XCTAssertEqual(dropped, expected, context)
                    XCTAssertEqual(dropped.focusedTab, .git, context)
                    let after = try XCTUnwrap(Self.drawn(dropped, in: Self.large)[dropped.focus])
                    let margin = Self.margin
                    XCTAssertEqual(offer.preview, after.insetBy(dx: margin, dy: margin), context)
                    let inner = Self.large.insetBy(dx: margin, dy: margin)
                    switch side {
                    case .left, .right:
                        XCTAssertEqual(offer.preview.height, inner.height, context)
                        XCTAssertEqual(side == .left ? offer.preview.minX : offer.preview.maxX,
                                       side == .left ? inner.minX : inner.maxX, accuracy: 1e-9, context)
                    case .top, .bottom:
                        XCTAssertEqual(offer.preview.width, inner.width, context)
                        XCTAssertEqual(side == .top ? offer.preview.minY : offer.preview.maxY,
                                       side == .top ? inner.minY : inner.maxY, accuracy: 1e-9, context)
                    }
                }
            }
        }
    }

    /// Past the strip it is the panel's own edge, and with one panel there is no strip.
    func testTheStripEndsAndOnePanelHasNone() {
        let agent = Self.two.leafID(containing: .agent)!
        let target = { (layout: PanelLayout, point: CGPoint) in
            PanelDropOffer(dropping: .git, at: point, on: layout, in: Self.large)?.target
        }
        XCTAssertEqual(target(Self.two, Self.point(on: .left, of: Self.large, depth: 23)), .root(.left))
        XCTAssertEqual(target(Self.two, Self.point(on: .left, of: Self.large, depth: 24)), .panel(agent, .left))
        for side in Self.sides {
            XCTAssertEqual(target(.agentAlone, Self.point(on: side, of: Self.large)), .panel(1, PanelDropZone(side)), "\(side)")
        }
    }

    /// Where the side does not fit, in compact mode, or where the tab takes it already, the point
    /// goes by the panel below, as if there were no strip.
    func testASideThatCannotBeTakenLeavesThePanelBelow() throws {
        // The agent over Files, 520 wide: Git (240) beside the agent (280) needs 521.
        var stacked = PanelLayout.agentAlone
        stacked.split(.files, beside: stacked.focus, edge: .bottom)
        let narrow = CGRect(x: 0, y: 0, width: 520, height: 1000)
        let target = { (side: PanelEdge, bounds: CGRect) in
            PanelDropOffer(dropping: .git, at: Self.point(on: side, of: bounds), on: stacked, in: bounds)?.target
        }
        XCTAssertEqual(target(.right, narrow), .panel(1, .center))
        XCTAssertEqual(target(.right, CGRect(x: 0, y: 0, width: 521, height: 1000)), .root(.right))
        XCTAssertEqual(target(.bottom, narrow), .root(.bottom))

        let compact = CGRect(x: 0, y: 0, width: 400, height: 300)
        XCTAssertEqual(PanelDropOffer(dropping: .git, at: Self.point(on: .left, of: compact), on: Self.two, in: compact)?.target,
                       .panel(Self.two.focus, .center))

        // Files takes the whole right side already: its own panel's edge, so nothing.
        let files = { (side: PanelEdge) in
            PanelDropOffer(dropping: .files, at: Self.point(on: side, of: Self.large), on: Self.two, in: Self.large)?.target
        }
        XCTAssertNil(files(.right))
        XCTAssertEqual(files(.left), .root(.left))
        XCTAssertEqual(files(.bottom), .root(.bottom))
    }

    // MARK: - What is not offered

    /// An edge whose two panels do not fit by their minimums is not offered: the point counts as
    /// the centre, the same check as the tab's menu and the shortcuts (`PanelMinimums.canSplit`).
    func testAnEdgeThatDoesNotFitIsNotOffered() throws {
        let bounds = CGRect(x: 0, y: 0, width: 700, height: 600)
        let files = try XCTUnwrap(Self.two.leafID(containing: .files))
        let frame = try XCTUnwrap(Self.drawn(Self.two, in: bounds)[files])
        for zone in [PanelDropZone.left, .right] {
            XCTAssertFalse(PanelMinimums.canSplit(files, toward: zone.edge!, with: .git, in: Self.two, size: bounds.size))
            let offer = try XCTUnwrap(PanelDropOffer(dropping: .git, at: Self.point(in: frame, zone: zone), on: Self.two, in: bounds))
            XCTAssertEqual(offer.target, PanelDropTarget(leaf: files, zone: .center), "\(zone)")
            XCTAssertEqual(offer.preview, frame.insetBy(dx: Self.margin, dy: Self.margin), "\(zone)")
        }
        for zone in [PanelDropZone.top, .bottom] {
            XCTAssertTrue(PanelMinimums.canSplit(files, toward: zone.edge!, with: .git, in: Self.two, size: bounds.size))
            let offer = try XCTUnwrap(PanelDropOffer(dropping: .git, at: Self.point(in: frame, zone: zone), on: Self.two, in: bounds))
            XCTAssertEqual(offer.target, PanelDropTarget(leaf: files, zone: zone), "\(zone) fits")
        }
    }

    /// In compact mode only the focused panel is drawn, and it splits nowhere: any point of it is
    /// its centre.
    func testCompactModeOffersOnlyTheCentreOfTheFocusedPanel() throws {
        let bounds = CGRect(x: 0, y: 0, width: 400, height: 300)
        XCTAssertTrue(PanelMinimums.isCompact(Self.two, in: bounds.size))
        for zone in Self.zones {
            let offer = try XCTUnwrap(PanelDropOffer(dropping: .git, at: Self.point(in: bounds, zone: zone), on: Self.two, in: bounds))
            XCTAssertEqual(offer.target, PanelDropTarget(leaf: Self.two.focus, zone: .center), "\(zone)")
            XCTAssertEqual(offer.preview, bounds.insetBy(dx: Self.margin, dy: Self.margin), "\(zone)")
        }
    }

    /// No target where a drop would change nothing (a panel's only tab on its own focused panel),
    /// nor on a divider, nor outside the panels.
    func testNoTargetWhereTheDropChangesNothingOrOnADivider() throws {
        let alone = Self.drawn(.agentAlone, in: Self.large)[1]!
        for zone in Self.zones {
            XCTAssertNil(PanelDropOffer(dropping: .agent, at: Self.point(in: alone, zone: zone), on: .agentAlone, in: Self.large), "\(zone)")
        }
        // A tab on its own panel's centre only gives that panel the focus: nothing while it has it.
        var two = Self.two
        let agentLeaf = try XCTUnwrap(two.leafID(containing: .agent))
        let agent = try XCTUnwrap(Self.drawn(two, in: Self.large)[agentLeaf])
        XCTAssertEqual(PanelDropOffer(dropping: .agent, at: Self.point(in: agent, zone: .center), on: two, in: Self.large)?.target,
                       PanelDropTarget(leaf: agentLeaf, zone: .center))
        two.moveFocus(to: agentLeaf)
        XCTAssertNil(PanelDropOffer(dropping: .agent, at: Self.point(in: agent, zone: .center), on: two, in: Self.large))
        let divider = CGPoint(x: agent.maxX + SessionSplit.dividerThickness / 2, y: agent.midY)
        XCTAssertNil(PanelDropOffer(dropping: .git, at: divider, on: Self.two, in: Self.large), "on the divider")
        XCTAssertNil(PanelDropOffer(dropping: .git, at: CGPoint(x: -10, y: 10), on: Self.two, in: Self.large), "outside")
    }

    /// The target over drawn rectangles is the table's rule: over the shares' own rectangles it
    /// gives what `target(at:in:)` gives.
    func testTheTargetAmongFramesIsTheTablesRule() {
        let layout = Self.four
        let frames = layout.frames(in: Self.large)
        for x in stride(from: 0.0, through: 1600, by: 37) {
            for y in stride(from: 0.0, through: 1000, by: 41) {
                let point = CGPoint(x: x, y: y)
                XCTAssertEqual(PanelLayout.target(at: point, among: frames), layout.target(at: point, in: Self.large), "\(point)")
            }
        }
    }
}
