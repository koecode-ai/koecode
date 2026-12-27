// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The smallest a session's panel can be drawn, in points, on the Mac and the iPad: one table per
// tab, and what follows from it for a whole layout. The common panel model (`PanelLayout`) knows
// shares only; the sizes in points are the views', so they live here, next to the views that
// draw the layout (`PanelPlacement`, `PanelTreeView`).

import CoreGraphics

/// The minimum sizes of a session's panels, and the decisions that follow from them. Every caller
/// asks here: the layout (`PanelPlacement`), the dividers (`SessionSplit.sizes(_:draggingDividerAfter:to:length:minimums:)`),
/// compact mode (`isCompact`) and whether a panel (`canSplit`) or the whole layout (`canSplitRoot`)
/// can be split, for the tab bar's menu, the keyboard shortcuts and a tab dragged onto the panels
/// alike.
enum PanelMinimums {
    /// The smallest `tab` stays usable at: the agent fits its chat's field and a terminal's
    /// prompt, the shell a few lines, the lists and trees a few rows. With the Mac's smallest
    /// window and its widest sidebar, the agent and any other tab still fit side by side.
    static func size(of tab: SessionTab) -> CGSize {
        switch tab {
        case .agent: return CGSize(width: 280, height: 200)
        case .shell: return CGSize(width: 240, height: 120)
        case .files, .tasks: return CGSize(width: 200, height: 160)
        case .git, .web, .plan, .sessions, .context, .mcp, .knowledge: return CGSize(width: 240, height: 160)
        }
    }

    /// A leaf's minimum is its active tab's. A split's is its children's added up along its axis,
    /// with a divider between each two (`SessionSplit.dividerThickness`), and the largest of them
    /// across it.
    static func size(of node: PanelNode) -> CGSize {
        switch node {
        case .leaf(let leaf):
            return size(of: leaf.active)
        case .split(let split):
            let children = split.children.map { size(of: $0) }
            let dividers = SessionSplit.dividerThickness * CGFloat(max(0, children.count - 1))
            let widths = children.map(\.width)
            let heights = children.map(\.height)
            return split.axis == .horizontal
                ? CGSize(width: widths.reduce(0, +) + dividers, height: heights.max() ?? 0)
                : CGSize(width: widths.max() ?? 0, height: heights.reduce(0, +) + dividers)
        }
    }

    /// The minimum of the whole layout: its root's.
    static func size(of layout: PanelLayout) -> CGSize {
        size(of: layout.root)
    }

    /// Compact mode: `layout`, of more than one panel, does not fit in `container` in either axis.
    /// The window then draws only the focused panel, whole, without dividers (`PanelPlacement`);
    /// the layout stays as it is and comes back as soon as it fits. The rule takes the container's
    /// size and nothing else: no timers, no margin to leave it.
    static func isCompact(_ layout: PanelLayout, in container: CGSize) -> Bool {
        layout.leaves.count > 1 && !fits(layout, in: container)
    }

    /// Whether the layout's minimum fits in `container` in both axes.
    private static func fits(_ layout: PanelLayout, in container: CGSize) -> Bool {
        let minimum = size(of: layout)
        return minimum.width <= container.width && minimum.height <= container.height
    }

    /// Whether `tab` can open in a new panel on `edge` of the panel drawn in `frame`, which shows
    /// `active`: the two panels' minimums fit side by side along the edge's axis, with a divider,
    /// and each fits across it. By size alone: whether the split changes anything is the model's
    /// (`PanelLayout.split` leaves the layout as it is when it would not).
    static func canSplit(_ frame: CGRect, showing active: SessionTab, with tab: SessionTab, toward edge: PanelEdge) -> Bool {
        let kept = size(of: active)
        let added = size(of: tab)
        let divider = SessionSplit.dividerThickness
        switch edge.axis {
        case .horizontal:
            return frame.width >= kept.width + added.width + divider && frame.height >= max(kept.height, added.height)
        case .vertical:
            return frame.height >= kept.height + added.height + divider && frame.width >= max(kept.width, added.width)
        }
    }

    /// Whether `tab` can open in a new panel on `edge` of `leaf`, with `layout` (the one drawn)
    /// in a container of `size`: `canSplit(_:showing:with:toward:)` on the leaf's rectangle as it
    /// is drawn, minimums applied (`PanelPlacement.items`). Never in compact mode, where the
    /// layout does not fit already, nor for a leaf the layout does not have.
    static func canSplit(_ leaf: PanelLeafID, toward edge: PanelEdge, with tab: SessionTab,
                         in layout: PanelLayout, size: CGSize) -> Bool {
        guard !isCompact(layout, in: size) else { return false }
        let items = PanelPlacement.items(of: layout, in: CGRect(origin: .zero, size: size))
        for case .leaf(let drawn, let frame) in items where drawn.id == leaf {
            return canSplit(frame, showing: drawn.active, with: tab, toward: edge)
        }
        return false
    }
    /// Whether `tab` can open in a new panel on the whole `edge` of `layout` (the one drawn) in a
    /// container of `size`: the layout it leaves (`PanelLayout.splitRoot`) fits by its panels'
    /// minimums. Never in compact mode, where the layout does not fit already. By size alone, as
    /// `canSplit`: whether it changes anything is the model's.
    static func canSplitRoot(_ layout: PanelLayout, toward edge: PanelEdge, with tab: SessionTab, size: CGSize) -> Bool {
        guard !isCompact(layout, in: size) else { return false }
        var after = layout
        after.splitRoot(tab, edge: edge)
        return fits(after, in: size)
    }
}
