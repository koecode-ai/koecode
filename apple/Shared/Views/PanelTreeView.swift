// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A session's panels drawn from its layout (`PanelLayout`), on the Mac and the iPad: each leaf with
// the view of its active tab, each split with its draggable dividers (`SessionSplit`).

import SwiftUI

extension EnvironmentValues {
    /// Nil outside a session's panel tree.
    @Entry var isFocusedPanel: Bool?
}

#if os(macOS)
/// A panel's body can have a different background from its toolbar. Only extend
/// the surface that actually meets the divider, leaving its controls inset.
private struct PanelSurface: PreferenceKey {
    let color: Color
    let bounds: Anchor<CGRect>

    static var defaultValue: PanelSurface? { nil }
    static func reduce(value: inout PanelSurface?, nextValue: () -> PanelSurface?) {
        if let next = nextValue() { value = next }
    }
}

extension View {
    func panelSurface(_ color: Color) -> some View {
        anchorPreference(key: PanelSurface.self, value: .bounds) { PanelSurface(color: color, bounds: $0) }
    }
}
#endif

/// Draws any panel layout: a split of any number of children, splits within splits to any depth.
/// No panel is drawn below its minimum (`PanelMinimums`), and a divider stops where either of its
/// neighbours would go below theirs. A divider released gives `onResize` the split's place in `layout`
/// (`PanelSplitPath`) and its children's new shares, once; while it moves, the shares being dragged
/// live in this view.
///
/// The views are drawn side by side in one layer, each tab's view keyed by its tab and put in its
/// leaf's rectangle, rather than nested split in split: a tab that moves to another panel, or whose
/// panel moves in the tree as others split or close around it, keeps its view and everything it
/// holds (a terminal, a page, a file tree's selection). The dividers go between the views in the
/// order nested stacks would draw them, so each one's drag area lies under the panel after it.
///
/// In compact mode (`PanelMinimums.isCompact`), when the layout does not fit, only the focused
/// panel is drawn, whole, without dividers. The others stay mounted under it, invisible and out of
/// reach of the pointer and VoiceOver, so they come back with the layout as they were.
///
/// A click or a tap anywhere in a drawn panel, also one its view takes for itself (a terminal, a
/// page, a text field, a list), gives `onFocus` that panel's leaf (`PanelPressTracker`,
/// `PanelPlacement.leaf(at:in:)`). Terminals read the same selection as the border through
/// `isFocusedPanel`. A keyboard shortcut can also target other content through `keyboardRequest`.
///
/// Each divider is one accessibility element, on the Mac and the iPad: it names the panels on
/// both sides, says the share of the one before it in percent and moves 5 % with VoiceOver's
/// adjustable action, within the minimums, written once through `onResize` as a drag's release.
/// On the Mac it never takes the keyboard's focus.
///
/// With two panels or more on screen, the focused one has a thin frame on its four sides, 1 pt of
/// the accent colour at half its opacity, as the desktop draws it (`PanelPlacement.focusBorder`):
/// over its edges, inside its rectangle, so it never covers a divider, and the panel's view keeps
/// its size. Half the accent still tells it from the divider in dark mode, which is grey. None
/// with one panel, nor in compact mode.
///
/// With `onDrop` (the Mac and the iPad), a tab dragged from the tab bar over the panels has one
/// drop target over all of them, with their outer edge, the four edges and the centre of each, and a
/// preview of the panel it will take (`PanelDropOverlay`, `PanelDropOffer`). Without it the panels take no tab.
struct PanelTreeView<Leaf: View>: View {
    let layout: PanelLayout
    let onResize: (_ split: PanelSplitPath, _ sizes: [Double]) -> Void
    let onFocus: (PanelLeafID) -> Void
    let keyboardRequest: Int
    let onDrop: ((SessionTab, PanelDropTarget) -> Void)?
    let leaf: (PanelLeaf) -> Leaf

    @GestureState private var dragged: PanelDrag?
    /// The coordinate space the dividers' drags are read in.
    @State private var space = UUID()

    init(layout: PanelLayout, onResize: @escaping (_ split: PanelSplitPath, _ sizes: [Double]) -> Void,
         onFocus: @escaping (PanelLeafID) -> Void, keyboardRequest: Int = 0,
         onDrop: ((SessionTab, PanelDropTarget) -> Void)? = nil,
         @ViewBuilder leaf: @escaping (PanelLeaf) -> Leaf) {
        self.layout = layout
        self.onResize = onResize
        self.onFocus = onFocus
        self.keyboardRequest = keyboardRequest
        self.onDrop = onDrop
        self.leaf = leaf
    }

    var body: some View {
        GeometryReader { geo in
            let items = PanelPlacement.items(of: layout, in: CGRect(origin: .zero, size: geo.size), dragged: dragged)
            ZStack(alignment: .topLeading) {
                ForEach(items) { item in
                    switch item {
                    // One branch for drawn and covered leaves: a leaf that turns covered keeps its view.
                    case .leaf(let panel, let frame), .covered(let panel, let frame):
                        // A view wider or taller than its panel (a file tree of its own width in a
                        // panel at its minimum) starts at the panel's corner and is cut at its
                        // edges, never drawn over the panel beside it.
                        let content = SessionSplit.contentFrame(frame, in: geo.size)
                        leaf(panel)
                            #if os(macOS)
                            .environment(\.panelKeyboardRequest, keyboardRequest)
                            #endif
                            .environment(\.isFocusedPanel, panel.id == layout.focus && !item.isCovered)
                            .frame(width: content.width, height: content.height, alignment: .topLeading)
                            .clipped()
                            #if os(macOS)
                            .backgroundPreferenceValue(PanelSurface.self) { surface in
                                if let surface, content != frame {
                                    GeometryReader { proxy in
                                        let bounds = proxy[surface.bounds]
                                        let top = bounds.minY <= 0 ? frame.minY - content.minY : bounds.minY
                                        surface.color
                                            .frame(width: frame.width, height: frame.maxY - content.minY - top)
                                            .offset(x: frame.minX - content.minX, y: top)
                                            .allowsHitTesting(false)
                                    }
                                }
                            }
                            #endif
                            .offset(x: content.minX, y: content.minY)
                            .opacity(item.isCovered ? 0 : 1)
                            .allowsHitTesting(!item.isCovered)
                            .accessibilityHidden(item.isCovered)
                    case .divider(let divider):
                        // Placements interleave leaves and dividers. The following leaf
                        // must not take the second half of the divider's hit area.
                        dividerView(divider).zIndex(1)
                    }
                }
                if let border = PanelPlacement.focusBorder(of: layout.focus, in: items) {
                    Rectangle()
                        .strokeBorder(Color.accentColor.opacity(PanelPlacement.focusBorderOpacity),
                                      lineWidth: PanelPlacement.focusBorderWidth)
                        .frame(width: border.width, height: border.height)
                        .offset(x: border.minX, y: border.minY)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                }
                // Last, over the border: the preview shows whole.
                if let onDrop {
                    PanelDropOverlay(layout: layout, size: geo.size, onDrop: onDrop).zIndex(2)
                }
            }
            .frame(width: geo.size.width, height: geo.size.height, alignment: .topLeading)
            .background {
                PanelPressTracker(onPress: { point in
                    if let pressed = PanelPlacement.leaf(at: point, in: items) { onFocus(pressed) }
                }, keyboardRequest: keyboardRequest, focusedFrame: PanelPlacement.frame(of: layout.focus, in: items))
            }
        }
        .coordinateSpace(name: space)
    }

    private func dividerView(_ divider: PanelDivider) -> some View {
        let horizontal = divider.axis == .horizontal
        let target = divider.dragFrame
        return Color.clear
            .frame(width: target.width, height: target.height)
            .overlay {
                Rectangle()
                    .fill(Self.separatorColor)
                    .frame(width: divider.frame.width, height: divider.frame.height)
            }
            .contentShape(Rectangle())
            .gesture(
                DragGesture(coordinateSpace: .named(space))
                    .updating($dragged) { value, state, _ in
                        state = PanelDrag(split: divider.split, sizes: divider.sizes(at: value.location))
                    }
                    .onEnded { value in
                        onResize(divider.split, divider.sizes(at: value.location))
                    }
            )
            .modifier(DividerPointer(axis: horizontal ? .horizontal : .vertical))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(divider.accessibilityLabel)
            .accessibilityValue(divider.accessibilityValue)
            .accessibilityAdjustableAction { direction in
                let steps: Int
                switch direction {
                case .increment: steps = 1
                case .decrement: steps = -1
                @unknown default: return
                }
                if let sizes = divider.sizes(stepping: steps) { onResize(divider.split, sizes) }
            }
            .offset(x: target.minX, y: target.minY)
    }

    private static var separatorColor: Color {
        #if os(macOS)
        Color(NSColor.separatorColor)
        #else
        Color(.separator)
        #endif
    }
}

/// A divider being dragged: its split and the shares it leaves while it moves.
struct PanelDrag: Equatable {
    let split: PanelSplitPath
    let sizes: [Double]
}

/// The line between two children of a split, and what a drag of it does.
struct PanelDivider: Equatable {
    let split: PanelSplitPath
    /// The divider after child `index` of its split.
    let index: Int
    let axis: PanelAxis
    /// The 1-point line.
    let frame: CGRect
    /// The split's shares as drawn, its start along its axis and its length.
    let shown: [Double]
    let start: CGFloat
    let length: CGFloat
    /// Each child's minimum along the split's axis, in points (`PanelMinimums`).
    let minimums: [CGFloat]
    /// The tabs of the panels on each side: of the child before the divider and of the one after.
    let before: [SessionTab]
    let after: [SessionTab]

    var dragFrame: CGRect {
        axis == .horizontal
            ? frame.insetBy(dx: -SessionSplit.reach, dy: 0)
            : frame.insetBy(dx: 0, dy: -SessionSplit.reach)
    }

    /// How far VoiceOver's adjustable action moves the divider: a share of the split.
    static let accessibilityStep = 0.05

    /// The split's shares for a drag at `location` (in the tree's space).
    func sizes(at location: CGPoint) -> [Double] {
        let position = (axis == .horizontal ? location.x : location.y) - start
        return SessionSplit.sizes(shown, draggingDividerAfter: index, to: position, length: length,
                                  minimums: minimums) ?? shown
    }

    /// The split's shares after `steps` of VoiceOver's adjustable action (+1 an increment, -1 a
    /// decrement): the divider moved by `accessibilityStep` of the split's room, as a drag would
    /// move it, so only its two neighbours change and neither goes below its minimum. Nil when
    /// it cannot move that way, so nothing is written.
    func sizes(stepping steps: Int) -> [Double]? {
        let room = SessionSplit.available(length, children: shown.count)
        let step = CGFloat(steps) * CGFloat(Self.accessibilityStep) * room
        let at = (axis == .horizontal ? frame.minX : frame.minY) + step
        let sizes = sizes(at: CGPoint(x: at, y: at))
        // Compared with a tolerance: a divider at a minimum gives back its shares rounded anew.
        return zip(sizes, shown).allSatisfy({ abs($0 - $1) < 1e-9 }) ? nil : sizes
    }

    /// VoiceOver's name for the divider: the panels on each side, by their tabs' names.
    var accessibilityLabel: String {
        L10n.panelDividerLabel(before: before.map(\.label).joined(separator: ", "),
                               after: after.map(\.label).joined(separator: ", "))
    }

    /// VoiceOver's value: the share of the split the child before the divider takes, in percent.
    var accessibilityValue: String {
        L10n.panelDividerValue(percent: Int((shown[index] * 100).rounded()))
    }
}

/// What `PanelTreeView` draws, in drawing order: each leaf with its rectangle, keyed by its tab, and
/// each divider, keyed by its split and place.
enum PanelPlacement: Identifiable, Equatable {
    case leaf(PanelLeaf, CGRect)
    /// A leaf kept mounted but not drawn, under the focused one: the others in compact mode.
    case covered(PanelLeaf, CGRect)
    case divider(PanelDivider)

    enum Key: Hashable {
        case tab(SessionTab)
        case divider(PanelSplitPath, Int)
    }

    var id: Key {
        switch self {
        case .leaf(let leaf, _), .covered(let leaf, _): return .tab(leaf.active)
        case .divider(let divider): return .divider(divider.split, divider.index)
        }
    }

    var isCovered: Bool {
        if case .covered = self { return true }
        return false
    }

    /// The width of the focused panel's frame: 1 pt, on its four sides.
    static let focusBorderWidth: CGFloat = 1
    /// The opacity of the accent colour the frame is drawn in: half, a quiet mark that the
    /// divider beside it does not hide.
    static let focusBorderOpacity: Double = 0.5

    /// Where the focused panel's border goes: the rectangle `focus` is drawn in, when two panels
    /// or more are drawn. None with one panel, nor in compact mode, where only the focused panel
    /// is drawn. The border lies inside that rectangle, so it never covers a divider.
    static func focusBorder(of focus: PanelLeafID, in items: [PanelPlacement]) -> CGRect? {
        var drawn = 0
        var focused: CGRect?
        for item in items {
            guard case .leaf(let leaf, let frame) = item else { continue }
            drawn += 1
            if leaf.id == focus { focused = frame }
        }
        return drawn > 1 ? focused : nil
    }

    /// The rectangle `leaf` is drawn in; none when it is covered or not in the layout.
    static func frame(of leaf: PanelLeafID, in items: [PanelPlacement]) -> CGRect? {
        for item in items {
            if case .leaf(let drawn, let frame) = item, drawn.id == leaf { return frame }
        }
        return nil
    }

    /// The panel a press at `point` (in the tree's space) lands in: the drawn leaf whose rectangle
    /// holds it. None on a divider's drag area, where the press grabs the divider, nor on a
    /// covered leaf, which is never under the pointer.
    static func leaf(at point: CGPoint, in items: [PanelPlacement]) -> PanelLeafID? {
        for item in items {
            guard case .divider(let divider) = item else { continue }
            if divider.dragFrame.contains(point) { return nil }
        }
        for item in items {
            if case .leaf(let leaf, let frame) = item, frame.contains(point) { return leaf.id }
        }
        return nil
    }

    /// The layout laid out in `bounds`: each split's children one after another along its axis,
    /// with a 1-point divider between each two (`SessionSplit.lengths`), none below its minimum
    /// (`SessionSplit.shown` with `PanelMinimums`); a split being dragged with the shares of the drag.
    /// In compact mode (`PanelMinimums.isCompact`) the focused leaf alone fills `bounds`, last,
    /// over the others, covered, and no divider is drawn.
    static func items(of layout: PanelLayout, in bounds: CGRect, dragged: PanelDrag? = nil) -> [PanelPlacement] {
        if PanelMinimums.isCompact(layout, in: bounds.size) {
            let focused = layout.leaf(layout.focus)?.id ?? layout.root.firstLeafID
            let leaves = layout.leaves
            return leaves.filter { $0.id != focused }.map { .covered($0, bounds) }
                + leaves.filter { $0.id == focused }.map { .leaf($0, bounds) }
        }
        return items(of: layout.root, in: bounds, path: PanelSplitPath(), dragged: dragged)
    }

    private static func items(of node: PanelNode, in bounds: CGRect, path: PanelSplitPath,
                              dragged: PanelDrag?) -> [PanelPlacement] {
        switch node {
        case .leaf(let leaf):
            return [.leaf(leaf, bounds)]
        case .split(let split):
            let horizontal = split.axis == .horizontal
            let base = dragged?.split == path && dragged?.sizes.count == split.children.count
                ? dragged!.sizes : split.fractions
            let length = horizontal ? bounds.width : bounds.height
            let minimums = split.children.map { child in
                let minimum = PanelMinimums.size(of: child)
                return horizontal ? minimum.width : minimum.height
            }
            let shown = SessionSplit.shown(base, minimums: minimums, length: length)
            let lengths = SessionSplit.lengths(shown, length: length)
            let start = horizontal ? bounds.minX : bounds.minY
            var items: [PanelPlacement] = []
            var offset = start
            for (index, child) in split.children.enumerated() {
                if index > 0 {
                    let line = horizontal
                        ? CGRect(x: offset, y: bounds.minY, width: SessionSplit.dividerThickness, height: bounds.height)
                        : CGRect(x: bounds.minX, y: offset, width: bounds.width, height: SessionSplit.dividerThickness)
                    items.append(.divider(PanelDivider(split: path, index: index - 1, axis: split.axis, frame: line,
                                                       shown: shown, start: start, length: length,
                                                       minimums: minimums,
                                                       before: split.children[index - 1].leaves.map(\.active),
                                                       after: child.leaves.map(\.active))))
                    offset += SessionSplit.dividerThickness
                }
                let frame = horizontal
                    ? CGRect(x: offset, y: bounds.minY, width: lengths[index], height: bounds.height)
                    : CGRect(x: bounds.minX, y: offset, width: bounds.width, height: lengths[index])
                items += Self.items(of: child, in: frame, path: path.appending(index), dragged: dragged)
                offset += lengths[index]
            }
            return items
        }
    }
}
