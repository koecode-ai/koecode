// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A tab dragged from the session's tab bar onto its panels, on the Mac and the iPad: one drop
// target over every panel, with the outer edge of them all (`PanelLayout.rootEdge`), the four edges
// and the centre of each (`PanelLayout.target`), and a preview of where the tab goes. What a drop does is one operation of the common model
// (`SessionPanelAction.drop`).
//
// The target covers the panels only while a tab is dragged (`SessionTabDragMonitor`): SwiftUI
// routes a drag to the frontmost drop destination under the pointer even when it does not accept
// the payload, so a target always there would swallow the drags of the panels below (the task
// board), and on the iPad their touches too. It stays mounted, at zero size, so the hosting view
// keeps the tab's type registered for a drag already under way.

import SwiftUI
import UniformTypeIdentifiers

/// A tab dragged over the panels: which one, and where, in `PanelTreeView`'s space.
struct PanelDragHover: Equatable {
    var tab: SessionTab
    var location: CGPoint
}

/// What dropping a tab at a point of the panels does, and the rectangle its preview covers.
struct PanelDropOffer: Equatable {
    /// The leaf and zone, or the whole side, the drop goes to (`SessionPanelAction.drop`).
    let target: PanelDropTarget
    /// The rectangle of the leaf that shows the tab in the layout the drop leaves, as it will be
    /// drawn, inset by a divider's thickness: on an edge, the new leaf's (half of the panel when
    /// the minimums allow it); on the outer edge, the new leaf's too, all along that side; on the
    /// centre, the panel the tab joins.
    let preview: CGRect

    /// `tab` dropped at `point` on `layout` drawn in `bounds` (`PanelPlacement.items`, minimums
    /// applied). With two panels or more, a point in the strip along the outer edge takes that whole
    /// side (`PanelLayout.rootEdge`), when the layout it leaves fits by its minimums
    /// (`PanelMinimums.canSplitRoot`, the check of the tab's menu) and is another one; if not, the
    /// strip does not count. Anywhere else, the panel under the point and its zone
    /// (`PanelLayout.target(at:among:)`). An edge
    /// where the two panels do not fit by their minimums is not offered (`PanelMinimums.canSplit`,
    /// the check of the tab's menu and the shortcuts): the point counts as the centre, so the
    /// preview always says what the drop does. None outside every panel (on a divider) and for a
    /// drop that would change nothing.
    init?(dropping tab: SessionTab, at point: CGPoint, on layout: PanelLayout, in bounds: CGRect) {
        guard let offer = Self.wholeSide(dropping: tab, at: point, on: layout, in: bounds)
                ?? Self.panel(dropping: tab, at: point, on: layout, in: bounds) else { return nil }
        self = offer
    }

    /// The whole side of the layout a point in the strip along the outer edge takes, if it can.
    private static func wholeSide(dropping tab: SessionTab, at point: CGPoint, on layout: PanelLayout,
                                  in bounds: CGRect) -> PanelDropOffer? {
        guard let edge = layout.rootEdge(at: point, in: bounds),
              PanelMinimums.canSplitRoot(layout, toward: edge, with: tab, size: bounds.size) else { return nil }
        return PanelDropOffer(dropping: tab, on: .root(edge), of: layout, in: bounds)
    }

    /// The zone of the panel under a point, its centre where an edge does not fit.
    private static func panel(dropping tab: SessionTab, at point: CGPoint, on layout: PanelLayout,
                              in bounds: CGRect) -> PanelDropOffer? {
        let frames = PanelPlacement.items(of: layout, in: bounds).compactMap { item -> PanelLeafFrame? in
            guard case .leaf(let leaf, let frame) = item else { return nil }
            return PanelLeafFrame(leaf: leaf.id, frame: frame)
        }
        guard case .panel(let leaf, var zone) = PanelLayout.target(at: point, among: frames) else { return nil }
        if let edge = zone.edge, !PanelMinimums.canSplit(leaf, toward: edge, with: tab, in: layout, size: bounds.size) {
            zone = .center
        }
        return PanelDropOffer(dropping: tab, on: .panel(leaf, zone), of: layout, in: bounds)
    }

    /// What dropping `tab` on `target` leaves; nil when it changes nothing.
    private init?(dropping tab: SessionTab, on target: PanelDropTarget, of layout: PanelLayout, in bounds: CGRect) {
        // A split and a join both leave the focus on the leaf that shows the tab.
        let dropped = layout.applying(.drop(tab, on: target))
        guard dropped != layout,
              let frame = PanelPlacement.frame(of: dropped.focus, in: PanelPlacement.items(of: dropped, in: bounds))
        else { return nil }
        self.target = target
        self.preview = frame.insetBy(dx: SessionSplit.dividerThickness, dy: SessionSplit.dividerThickness)
    }
}

/// A drag drawn without one, for the view captures (`SessionTabDragMonitor.seeded`): `tab` held
/// over `target`'s zone, a sixth of the panel in from that edge (its middle for the centre), or
/// halfway along the strip of the outer edge.
struct PanelDragSeed: Equatable {
    var tab: SessionTab
    var target: PanelDropTarget

    /// The hover over the panels laid out as `items`; none when the target's leaf is not drawn.
    func hover(in items: [PanelPlacement]) -> PanelDragHover? {
        let frame: CGRect
        let zone: PanelDropZone
        let depth: CGSize
        switch target {
        case .panel(let leaf, let leafZone):
            guard let drawn = PanelPlacement.frame(of: leaf, in: items) else { return nil }
            frame = drawn
            zone = leafZone
            depth = CGSize(width: drawn.width / 6, height: drawn.height / 6)
        case .root(let edge):
            // The panels' own container: what they cover together.
            frame = items.reduce(.null) { container, item in
                guard case .leaf(_, let drawn) = item else { return container }
                return container.union(drawn)
            }
            zone = PanelDropZone(edge)
            depth = CGSize(width: PanelLayout.rootEdgeWidth / 2, height: PanelLayout.rootEdgeWidth / 2)
        }
        let point: CGPoint
        switch zone {
        case .left: point = CGPoint(x: frame.minX + depth.width, y: frame.midY)
        case .right: point = CGPoint(x: frame.maxX - depth.width, y: frame.midY)
        case .top: point = CGPoint(x: frame.midX, y: frame.minY + depth.height)
        case .bottom: point = CGPoint(x: frame.midX, y: frame.maxY - depth.height)
        case .center: point = CGPoint(x: frame.midX, y: frame.midY)
        }
        return PanelDragHover(tab: tab, location: point)
    }
}

/// The drop target over a session's panels and its preview, drawn by `PanelTreeView` over them.
struct PanelDropOverlay: View {
    let layout: PanelLayout
    let size: CGSize
    let onDrop: (SessionTab, PanelDropTarget) -> Void

    @State private var hover: PanelDragHover?

    /// The drop target's size over panels of `size`: theirs while `monitor` follows a tab's drag
    /// or draws a seeded one, zero otherwise, so nothing but a tab's drag ever reaches it.
    static func targetSize(over size: CGSize, monitor: SessionTabDragMonitor) -> CGSize {
        monitor.isDragging || monitor.seeded != nil ? size : .zero
    }

    /// Where the preview is drawn for: the drag's last place over the panels laid out as `items`,
    /// or the seeded one; none once `monitor` says the drag is over, even when the system ended it
    /// without telling the target the drag left (a cancel over the panels).
    static func shownHover(_ hover: PanelDragHover?, monitor: SessionTabDragMonitor,
                           items: [PanelPlacement]) -> PanelDragHover? {
        guard monitor.isDragging || monitor.seeded != nil else { return nil }
        return hover ?? monitor.seeded?.hover(in: items)
    }

    var body: some View {
        let bounds = CGRect(origin: .zero, size: size)
        let monitor = SessionTabDragMonitor.shared
        let shown = Self.shownHover(hover, monitor: monitor, items: PanelPlacement.items(of: layout, in: bounds))
        let offer = shown.flatMap {
            PanelDropOffer(dropping: $0.tab, at: $0.location, on: layout, in: bounds)
        }
        ZStack(alignment: .topLeading) {
            if let offer {
                RoundedRectangle(cornerRadius: 6)
                    .fill(Color.accentColor.opacity(0.18))
                    .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(Color.accentColor.opacity(0.7), lineWidth: 2))
                    .frame(width: offer.preview.width, height: offer.preview.height)
                    .offset(x: offer.preview.minX, y: offer.preview.minY)
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
            }
            // Over the preview, so the preview never stands between the drag and its target. The
            // shape makes the clear target take a touch's drop on the iPad; it covers nothing while
            // no tab is dragged, since the target then measures zero.
            let target = Self.targetSize(over: size, monitor: monitor)
            Color.clear
                .frame(width: target.width, height: target.height)
                .contentShape(Rectangle())
                .onDrop(of: [.koeSessionTab], delegate: PanelDropDelegate(
                    layout: layout, bounds: bounds, hover: $hover, onDrop: onDrop))
        }
        .frame(width: size.width, height: size.height, alignment: .topLeading)
        .animation(.easeInOut(duration: 0.12), value: offer?.preview)
        // The next drag starts from nothing, not from where this one was last seen.
        .onChange(of: monitor.isDragging) { _, dragging in
            if !dragging { hover = nil }
        }
    }
}

/// Follows a tab dragged over the panels and drops it. The tab comes from the drag's start
/// (`SessionTabDragMonitor.draggedTab`), since a payload cannot be read before the drop, and is
/// kept with the hover, so the drop uses the tab its preview was drawn for.
private struct PanelDropDelegate: DropDelegate {
    let layout: PanelLayout
    let bounds: CGRect
    @Binding var hover: PanelDragHover?
    let onDrop: (SessionTab, PanelDropTarget) -> Void

    private var draggedTab: SessionTab? {
        hover?.tab ?? SessionTabDragMonitor.shared.draggedTab
    }

    func validateDrop(info: DropInfo) -> Bool {
        info.hasItemsConforming(to: [.koeSessionTab]) && draggedTab != nil
    }

    func dropEntered(info: DropInfo) {
        follow(info)
    }

    func dropUpdated(info: DropInfo) -> DropProposal? {
        DropProposal(operation: follow(info) == nil ? .forbidden : .move)
    }

    func dropExited(info: DropInfo) {
        hover = nil
    }

    func performDrop(info: DropInfo) -> Bool {
        defer { hover = nil }
        guard let tab = draggedTab, let offer = offer(of: tab, at: info.location) else { return false }
        onDrop(tab, offer.target)
        return true
    }

    @discardableResult
    private func follow(_ info: DropInfo) -> PanelDropOffer? {
        guard let tab = draggedTab else { return nil }
        let moved = PanelDragHover(tab: tab, location: info.location)
        if hover != moved { hover = moved }
        return offer(of: tab, at: info.location)
    }

    private func offer(of tab: SessionTab, at point: CGPoint) -> PanelDropOffer? {
        PanelDropOffer(dropping: tab, at: point, on: layout, in: bounds)
    }
}

/// Whether a session tab is being dragged, and which, so the drop target only covers the panels
/// during that drag: one state for the Mac and the iPad.
@MainActor
@Observable
public final class SessionTabDragMonitor {
    public static let shared = SessionTabDragMonitor()

    public private(set) var isDragging = false
    public private(set) var draggedTab: SessionTab?
    /// A drag the view captures draw without one: its preview shows as if the tab were held there.
    var seeded: PanelDragSeed?

    #if os(macOS)
    /// The tab's `onDrag` closure, when the drag starts. SwiftUI has no drag-end callback on the
    /// Mac: the button state is polled until the mouse is released.
    public func dragDidBegin(_ tab: SessionTab) {
        draggedTab = tab
        guard !isDragging else { return }
        isDragging = true
        Task { @MainActor in
            while NSEvent.pressedMouseButtons & 1 != 0 {
                try? await Task.sleep(for: .milliseconds(100))
            }
            isDragging = false
            draggedTab = nil
        }
    }
    #else
    /// The iPad: the drag's beginning and end come from the system, through the tab's drag
    /// interaction (`SessionTabDragSource`): its session begins once the tab is lifted and moved,
    /// so a long press that only opens the tab's menu begins nothing.
    func dragSessionWillBegin(_ tab: SessionTab) {
        draggedTab = tab
        isDragging = true
    }

    /// The session has ended: dropped, cancelled or dropped where nothing takes it.
    func dragSessionDidEnd() {
        isDragging = false
        draggedTab = nil
    }
    #endif
}
