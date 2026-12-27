// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The panels of a session's window as a tree of splits whose leaves show the session's tabs: one
// model for the Mac and the iPad, pure data (no view is read), saved per session and per device as
// versioned JSON. Its format and its cases are common to every app: ../assets/panel-layout
// (schema.json, cases.json and the README, which states the rules this file follows).

import CoreGraphics
import Foundation

/// A leaf's identity within its layout: a counter (the highest id plus one for a new leaf), never a
/// random value, so the same operation always gives the same layout.
public typealias PanelLeafID = Int

/// How a split lays out its children: `horizontal` side by side, left to right; `vertical` stacked,
/// top to bottom.
public enum PanelAxis: String, Codable {
    case horizontal
    case vertical
}

/// The side of a leaf, or of the whole layout, a split puts a tab on.
public enum PanelEdge: String, Codable {
    case left
    case right
    case top
    case bottom

    var axis: PanelAxis {
        switch self {
        case .left, .right: return .horizontal
        case .top, .bottom: return .vertical
        }
    }

    /// The new leaf comes before the split one in its split (left of it or above it).
    var isLeading: Bool { self == .left || self == .top }
}

/// Where the focus moves from its leaf.
public enum PanelDirection: String, Codable {
    case left
    case right
    case up
    case down
}

/// Where a dropped tab goes within a leaf: beside it, on one of its edges, or into it.
public enum PanelDropZone: String, Codable {
    case left
    case right
    case top
    case bottom
    case center

    init(_ edge: PanelEdge) {
        switch edge {
        case .left: self = .left
        case .right: self = .right
        case .top: self = .top
        case .bottom: self = .bottom
        }
    }

    /// The edge a split takes; nil for the center, which joins the leaf.
    public var edge: PanelEdge? {
        switch self {
        case .left: return .left
        case .right: return .right
        case .top: return .top
        case .bottom: return .bottom
        case .center: return nil
        }
    }
}

/// Where a dropped tab goes.
public enum PanelDropTarget: Equatable {
    /// A zone of a leaf, the one under the point (`PanelLayout.target(at:in:)`).
    case panel(PanelLeafID, PanelDropZone)
    /// A whole side of the layout (`PanelLayout.rootEdge(at:in:)`).
    case root(PanelEdge)

    public init(leaf: PanelLeafID, zone: PanelDropZone) {
        self = .panel(leaf, zone)
    }
}

/// A leaf's rectangle (`PanelLayout.frames(in:)`).
public struct PanelLeafFrame: Equatable {
    public let leaf: PanelLeafID
    public let frame: CGRect

    public init(leaf: PanelLeafID, frame: CGRect) {
        self.leaf = leaf
        self.frame = frame
    }
}

/// A panel: a group of tabs, one of them shown. The window shows one tab per leaf (the
/// session's tab bar is the only one), but the type keeps the group.
public struct PanelLeaf: Equatable {
    public var id: PanelLeafID
    public var tabs: [SessionTab]
    public var active: SessionTab

    public init(id: PanelLeafID, tabs: [SessionTab], active: SessionTab) {
        self.id = id
        self.tabs = tabs
        self.active = active
    }
}

/// Panels side by side or stacked. `sizes` are the children's shares of the split, fractions that
/// add up to 1: minimum sizes in points are the views', never the model's.
public struct PanelSplit: Equatable {
    public var axis: PanelAxis
    public var children: [PanelNode]
    public var sizes: [Double]

    public init(axis: PanelAxis, children: [PanelNode], sizes: [Double]) {
        self.axis = axis
        self.children = children
        self.sizes = sizes
    }

    /// The sizes as fractions that add up to 1: scaled when they do not, shared equally when they
    /// are not one positive number per child.
    var fractions: [Double] {
        let count = children.count
        guard count > 0 else { return [] }
        guard sizes.count == count, sizes.allSatisfy({ $0.isFinite && $0 > 0 }) else {
            return Array(repeating: 1 / Double(count), count: count)
        }
        let total = sizes.reduce(0, +)
        return sizes.map { $0 / total }
    }
}

public indirect enum PanelNode: Equatable {
    case split(PanelSplit)
    case leaf(PanelLeaf)
}

/// A split's place in a layout: the index of the child to go into at each level, from the root.
public struct PanelSplitPath: Hashable {
    public var indices: [Int] = []

    public init(indices: [Int] = []) {
        self.indices = indices
    }

    func appending(_ index: Int) -> PanelSplitPath {
        PanelSplitPath(indices: indices + [index])
    }
}

/// The panels of a session's window: a tree of splits and leaves, and the leaf with the focus, where
/// a tab picked in the tab bar opens. Every operation ends in `normalized()`, so each arrangement has
/// one way to be written.
public struct PanelLayout: Equatable {
    public static let version = 1

    public var root: PanelNode
    public var focus: PanelLeafID

    public init(root: PanelNode, focus: PanelLeafID) {
        self.root = root
        self.focus = focus
    }

    /// A new session's layout, and the one of a session whose saved layout cannot be read: the
    /// agent alone.
    public static let agentAlone = alone(.agent)
    /// A session whose one panel is on its shell.
    public static let shellAlone = alone(.shell)

    private static func alone(_ tab: SessionTab) -> PanelLayout {
        PanelLayout(root: .leaf(PanelLeaf(id: 1, tabs: [tab], active: tab)), focus: 1)
    }

    /// The layout saved as `data`, normalized; nil when it is not version 1 or not a layout at all
    /// (the reader starts from `agentAlone`). Older formats are not read.
    public static func decoded(from data: Data) -> PanelLayout? {
        (try? JSONDecoder().decode(PanelLayout.self, from: data))?.normalized()
    }

    // MARK: Reading

    /// The leaves in reading order: depth first, each split's children in order.
    public var leaves: [PanelLeaf] { root.leaves }

    public func leaf(_ id: PanelLeafID) -> PanelLeaf? {
        leaves.first { $0.id == id }
    }

    /// The leaf that shows `tab`, if any.
    public func leafID(containing tab: SessionTab) -> PanelLeafID? {
        leaves.first { $0.tabs.contains(tab) }?.id
    }

    private var nextLeafID: PanelLeafID {
        (leaves.map(\.id).max() ?? 0) + 1
    }

    // MARK: Normalizing

    /// The layout with its rules kept: each tab in one leaf at most (the first in reading order), a
    /// leaf's active tab among its tabs, one id per leaf; no leaf without tabs, its space to the
    /// child before it (after it when it was the first) and the focus to that child's nearest leaf;
    /// a split with one child replaced by the child, and a child with its parent's axis flattened
    /// into it with its share split in proportion; sizes adding up to 1; the focus on a leaf that
    /// exists (the first, when it names none); the agent alone when no leaf is left.
    public func normalized() -> PanelLayout {
        var seenTabs = Set<SessionTab>()
        var seenIDs = Set<PanelLeafID>()
        var nextID = nextLeafID
        let deduplicated = root.mappingLeaves { leaf in
            var leaf = leaf
            leaf.tabs = leaf.tabs.filter { seenTabs.insert($0).inserted }
            if !leaf.tabs.contains(leaf.active), let first = leaf.tabs.first {
                leaf.active = first
            }
            if !seenIDs.insert(leaf.id).inserted {
                leaf.id = nextID
                seenIDs.insert(nextID)
                nextID += 1
            }
            return leaf
        }
        var heir: PanelLeafID?
        guard let root = deduplicated.pruned(focus: focus, heir: &heir) else { return .agentAlone }
        var layout = PanelLayout(root: root, focus: focus)
        if layout.leaf(focus) == nil {
            layout.focus = heir ?? root.firstLeafID
        }
        return layout
    }

    // MARK: Operations

    /// A tab picked in the tab bar: activated where it is, or put in the focused leaf in place of
    /// the tab it showed, which goes back to the tab bar. Its leaf takes the focus.
    public mutating func show(_ tab: SessionTab) {
        join(tab, into: leafID(containing: tab) ?? focus)
    }

    /// `tab` dropped on the center of `target`: it leaves its leaf (closing it if it empties) and
    /// takes the place of the target's active tab, which goes back to the tab bar; the target
    /// takes the focus.
    public mutating func join(_ tab: SessionTab, into target: PanelLeafID) {
        guard leaf(target) != nil else { return }
        root = root.mappingLeaves { leaf in
            var leaf = leaf
            if leaf.id == target {
                if !leaf.tabs.contains(tab) {
                    if let index = leaf.tabs.firstIndex(of: leaf.active) {
                        leaf.tabs[index] = tab
                    } else {
                        leaf.tabs.append(tab)
                    }
                }
                leaf.active = tab
            } else {
                leaf.tabs.removeAll { $0 == tab }
            }
            return leaf
        }
        focus = target
        self = normalized()
    }

    /// `tab` in a new leaf on `edge` of `target`, with half of the target's space; it leaves the leaf
    /// it was in (closing it if it empties) and the new leaf takes the focus. Splitting a leaf's only
    /// tab off that leaf changes nothing.
    public mutating func split(_ tab: SessionTab, beside target: PanelLeafID, edge: PanelEdge) {
        guard let targetLeaf = leaf(target), targetLeaf.tabs != [tab] else { return }
        let added = PanelLeaf(id: nextLeafID, tabs: [tab], active: tab)
        root = root.removingTabs { $0 == tab }.replacingLeaf(target) { $0.halved(with: added, on: edge) }
        focus = added.id
        self = normalized()
    }

    /// `tab` in a new leaf on the whole `edge` of the layout, with half of its space; the other leaves
    /// share the other half in the proportion they had. The tab leaves the leaf it was in (closing
    /// it if it empties) and the new leaf takes the focus. The only tab of a leaf that already takes
    /// that whole side changes nothing.
    public mutating func splitRoot(_ tab: SessionTab, edge: PanelEdge) {
        guard root.leaf(takingWhole: edge)?.tabs != [tab] else { return }
        let added = PanelLeaf(id: nextLeafID, tabs: [tab], active: tab)
        root = root.removingTabs { $0 == tab }.halved(with: added, on: edge)
        focus = added.id
        self = normalized()
    }

    /// The panel closed: its leaf leaves the tree with its tabs (they stay in the tab bar), its space
    /// goes to the child before it (after it when it was the first) and the focus to that child's
    /// nearest leaf. The last leaf does not close.
    public mutating func close(_ target: PanelLeafID) {
        guard leaves.count > 1, leaf(target) != nil else { return }
        root = root.mappingLeaves { leaf in
            var leaf = leaf
            if leaf.id == target { leaf.tabs = [] }
            return leaf
        }
        focus = target
        self = normalized()
    }

    /// The focus on `target`, when the layout has it.
    public mutating func moveFocus(to target: PanelLeafID) {
        guard leaf(target) != nil else { return }
        focus = target
    }

    /// The focus on the leaf next to the focused one toward `direction`: of the leaves that share
    /// that side of its rectangle, the one that shares the most of it, the first in reading order
    /// on a tie. Without one the focus stays.
    public mutating func moveFocus(_ direction: PanelDirection) {
        let boxes = root.boxes(in: PanelBox(minX: 0, minY: 0, maxX: 1, maxY: 1))
        guard let from = boxes.first(where: { $0.leaf == focus }) else { return }
        var best: (leaf: PanelLeafID, shared: Double)?
        for box in boxes where box.leaf != from.leaf {
            let touches: Bool
            let shared: Double
            switch direction {
            case .left, .right:
                touches = direction == .right ? box.minX == from.maxX : box.maxX == from.minX
                shared = min(box.maxY, from.maxY) - max(box.minY, from.minY)
            case .up, .down:
                touches = direction == .down ? box.minY == from.maxY : box.maxY == from.minY
                shared = min(box.maxX, from.maxX) - max(box.minX, from.minX)
            }
            if touches, shared > 0, shared > best?.shared ?? 0 {
                best = (box.leaf, shared)
            }
        }
        if let best { focus = best.leaf }
    }

    /// The layout to draw: this one without the tabs the session hides (`SessionTabRules.hidden`),
    /// normalized. This one stays as it is, so a tab hidden for a while is back in its place when
    /// it shows again.
    public func resolve(hidden: Set<SessionTab>) -> PanelLayout {
        var layout = self
        layout.root = root.removingTabs(where: hidden.contains)
        return layout.normalized()
    }

    /// Where the Web tab goes when an agent opens a page (`open_webview`), with its `presentation`
    /// (`split`, `fullscreen`, or none; a value it does not know counts as none). A page already on
    /// screen stays where it is, unless the agent asks for it whole: then it goes to the agent's
    /// leaf. A page off screen goes to the agent's leaf, or beside it on the right for `split`. The
    /// agent's leaf is the one showing the agent, or the focused one when no leaf does. The page's
    /// leaf takes the focus, as when the user puts it there.
    public mutating func placeWebPage(presentation: String?) {
        let agentLeaf = leafID(containing: .agent) ?? focus
        if let webLeaf = leafID(containing: .web) {
            join(.web, into: presentation == "fullscreen" ? agentLeaf : webLeaf)
        } else if presentation == "split" {
            split(.web, beside: agentLeaf, edge: .right)
        } else {
            join(.web, into: agentLeaf)
        }
    }

    /// The shares a released divider left: `sizes` (scaled to add up to 1) for the children of the
    /// split at `path` of the layout drawn, this one resolved without the `hidden` tabs. They are
    /// written on this layout's split that holds the drawn children: the first, a split before its
    /// children, with the drawn split's axis and each drawn child's first leaf in another of its
    /// children, in the same order. Those children share the space they had as `sizes` say, and
    /// the others (holding only hidden tabs) keep theirs. Unchanged when `path` names no split,
    /// when `sizes` is not one positive number per child, or when no split holds them so (a hidden
    /// tab took a whole level away): the drawn shares then come back to the saved ones.
    public mutating func resize(split path: PanelSplitPath, to sizes: [Double], hidden: Set<SessionTab>) {
        guard let drawn = resolve(hidden: hidden).split(at: path), sizes.count == drawn.children.count,
              sizes.allSatisfy({ $0.isFinite && $0 > 0 }) else { return }
        let total = sizes.reduce(0, +)
        var written = false
        let resized = root.settingShares(sizes.map { $0 / total }, axis: drawn.axis,
                                         holding: drawn.children.map(\.firstLeafID), written: &written)
        guard written else { return }
        root = resized
        self = normalized()
    }

    /// The split at `path`, if there is one.
    public func split(at path: PanelSplitPath) -> PanelSplit? {
        var node = root
        for index in path.indices {
            guard case .split(let split) = node, split.children.indices.contains(index) else { return nil }
            node = split.children[index]
        }
        guard case .split(let split) = node else { return nil }
        return split
    }

    // MARK: Geometry

    /// Each leaf's rectangle within `container`, in reading order, from the sizes alone: together
    /// they cover the container without overlapping.
    public func frames(in container: CGRect) -> [PanelLeafFrame] {
        root.boxes(in: PanelBox(container)).map { box in
            PanelLeafFrame(leaf: box.leaf, frame: CGRect(x: box.minX, y: box.minY,
                                                         width: box.maxX - box.minX, height: box.maxY - box.minY))
        }
    }

    /// Where a tab dropped at `point` goes, with the leaves laid out in `container` (y grows down):
    /// the first leaf in reading order whose rectangle holds the point, and the edge the point is
    /// nearer to than a third of the leaf's side along it, the nearest when two are (left, right,
    /// top, bottom on a tie), or the center. Nil for a point outside every leaf.
    public func target(at point: CGPoint, in container: CGRect) -> PanelDropTarget? {
        Self.target(at: point, in: root.boxes(in: PanelBox(container)))
    }

    /// The same rule as `target(at:in:)` over rectangles the caller has: the leaves as a view
    /// draws them, which may differ from the shares alone (minimum sizes, dividers). A point
    /// between two of them, on a divider, is in none.
    static func target(at point: CGPoint, among frames: [PanelLeafFrame]) -> PanelDropTarget? {
        target(at: point, in: frames.map { frame in
            var box = PanelBox(frame.frame)
            box.leaf = frame.leaf
            return box
        })
    }

    private static func target(at point: CGPoint, in boxes: [PanelBox]) -> PanelDropTarget? {
        let x = Double(point.x)
        let y = Double(point.y)
        guard let box = boxes.first(where: { $0.holds(x: x, y: y) }) else { return nil }
        let edge = box.nearestEdge(x: x, y: y, withinWidth: (box.maxX - box.minX) / 3, height: (box.maxY - box.minY) / 3)
        return PanelDropTarget(leaf: box.leaf, zone: edge.map { PanelDropZone($0) } ?? .center)
    }

    /// The width of the strip along the container's edges where a dropped tab takes a whole side of
    /// the layout (`rootEdge(at:in:)`), in points.
    public static let rootEdgeWidth = 24.0

    /// The side of the whole layout, laid out in `container`, a tab dropped at `point` takes: the
    /// container's edge the point is nearer to than `rootEdgeWidth`, the nearest when two are (left,
    /// right, top, bottom on a tie), also over a divider that reaches the edge. Nil away from the
    /// edges, outside the container and with one panel, whose edges are the layout's already.
    public func rootEdge(at point: CGPoint, in container: CGRect) -> PanelEdge? {
        let x = Double(point.x)
        let y = Double(point.y)
        let box = PanelBox(container)
        guard leaves.count > 1, box.holds(x: x, y: y) else { return nil }
        return box.nearestEdge(x: x, y: y, withinWidth: Self.rootEdgeWidth, height: Self.rootEdgeWidth)
    }
}

/// A leaf's rectangle by its edges: two leaves that touch share the same edge value, computed once
/// by the split between them, so adjacency is an exact comparison.
struct PanelBox {
    var leaf: PanelLeafID = 0
    var minX: Double
    var minY: Double
    var maxX: Double
    var maxY: Double

    init(leaf: PanelLeafID = 0, minX: Double, minY: Double, maxX: Double, maxY: Double) {
        self.leaf = leaf
        self.minX = minX
        self.minY = minY
        self.maxX = maxX
        self.maxY = maxY
    }

    init(_ rect: CGRect) {
        self.init(minX: Double(rect.minX), minY: Double(rect.minY), maxX: Double(rect.maxX), maxY: Double(rect.maxY))
    }

    /// Whether the point is in the rectangle, its edges included.
    func holds(x: Double, y: Double) -> Bool {
        minX <= x && x <= maxX && minY <= y && y <= maxY
    }

    /// The edge the point is nearest to of those it is nearer to than `width` (left and right) or
    /// `height` (top and bottom), strictly: left, right, top, bottom on a tie. Nil when none is.
    func nearestEdge(x: Double, y: Double, withinWidth width: Double, height: Double) -> PanelEdge? {
        let edges: [(edge: PanelEdge, distance: Double, reach: Double)] = [
            (.left, x - minX, width), (.right, maxX - x, width),
            (.top, y - minY, height), (.bottom, maxY - y, height),
        ]
        var nearest: (edge: PanelEdge, distance: Double)?
        for edge in edges where edge.distance < edge.reach && edge.distance < nearest?.distance ?? .infinity {
            nearest = (edge.edge, edge.distance)
        }
        return nearest?.edge
    }
}

extension PanelNode {
    var leaves: [PanelLeaf] {
        switch self {
        case .leaf(let leaf): return [leaf]
        case .split(let split): return split.children.flatMap(\.leaves)
        }
    }

    var firstLeafID: PanelLeafID {
        switch self {
        case .leaf(let leaf): return leaf.id
        case .split(let split): return split.children.first?.firstLeafID ?? 0
        }
    }

    var lastLeafID: PanelLeafID {
        switch self {
        case .leaf(let leaf): return leaf.id
        case .split(let split): return split.children.last?.lastLeafID ?? 0
        }
    }

    func contains(leaf id: PanelLeafID) -> Bool {
        leaves.contains { $0.id == id }
    }

    /// This node with `shares` written on its first split, itself before its children, along
    /// `axis` that has each of `leaves` in another child, in order (`PanelLayout.resize`).
    func settingShares(_ shares: [Double], axis: PanelAxis, holding leaves: [PanelLeafID],
                       written: inout Bool) -> PanelNode {
        guard !written, case .split(var split) = self else { return self }
        let indices = leaves.compactMap { leaf in split.children.firstIndex { $0.contains(leaf: leaf) } }
        if split.axis == axis, indices.count == leaves.count, zip(indices, indices.dropFirst()).allSatisfy({ $0 < $1 }) {
            var sizes = split.fractions
            let space = indices.reduce(0) { $0 + sizes[$1] }
            for (index, share) in zip(indices, shares) {
                sizes[index] = share * space
            }
            split.sizes = sizes
            written = true
            return .split(split)
        }
        split.children = split.children.map { $0.settingShares(shares, axis: axis, holding: leaves, written: &written) }
        return .split(split)
    }

    func mappingLeaves(_ transform: (PanelLeaf) -> PanelLeaf) -> PanelNode {
        switch self {
        case .leaf(let leaf):
            return .leaf(transform(leaf))
        case .split(var split):
            split.children = split.children.map { $0.mappingLeaves(transform) }
            return .split(split)
        }
    }

    func removingTabs(where isRemoved: (SessionTab) -> Bool) -> PanelNode {
        mappingLeaves { leaf in
            var leaf = leaf
            leaf.tabs.removeAll(where: isRemoved)
            return leaf
        }
    }

    func replacingLeaf(_ id: PanelLeafID, with replacement: (PanelNode) -> PanelNode) -> PanelNode {
        switch self {
        case .leaf(let leaf):
            return leaf.id == id ? replacement(self) : self
        case .split(var split):
            split.children = split.children.map { $0.replacingLeaf(id, with: replacement) }
            return .split(split)
        }
    }

    /// This node and `leaf` on its `edge`, half of the space each, in a split of their own:
    /// normalizing flattens it into a parent, or with this node, on the same axis.
    func halved(with leaf: PanelLeaf, on edge: PanelEdge) -> PanelNode {
        .split(PanelSplit(axis: edge.axis, children: edge.isLeading ? [.leaf(leaf), self] : [self, .leaf(leaf)],
                          sizes: [0.5, 0.5]))
    }

    /// The leaf that takes the whole `edge` of this node, normalized, by itself: the node when it is
    /// a leaf, or its child at that end when it is split along the edge's axis.
    func leaf(takingWhole edge: PanelEdge) -> PanelLeaf? {
        switch self {
        case .leaf(let leaf):
            return leaf
        case .split(let split):
            guard split.axis == edge.axis, let end = edge.isLeading ? split.children.first : split.children.last,
                  case .leaf(let leaf) = end else { return nil }
            return leaf
        }
    }

    /// The node without its empty leaves, its splits reduced and flattened and its sizes adding up
    /// to 1; nil when no leaf is left. A child that is gone gives its space to the child before it
    /// (after it when it was the first); when it held `focus`, `heir` becomes that child's leaf
    /// nearest to it.
    func pruned(focus: PanelLeafID, heir: inout PanelLeafID?) -> PanelNode? {
        guard case .split(let split) = self else {
            if case .leaf(let leaf) = self, leaf.tabs.isEmpty { return nil }
            return self
        }
        var kept: [(node: PanelNode, size: Double)] = []
        // The space of the leading children that are gone, for the first child kept.
        var orphaned = 0.0
        var orphanedFocus = false
        for (child, size) in zip(split.children, split.fractions) {
            if let node = child.pruned(focus: focus, heir: &heir) {
                if kept.isEmpty, orphanedFocus { heir = node.firstLeafID }
                kept.append((node, kept.isEmpty ? size + orphaned : size))
            } else if let last = kept.indices.last {
                kept[last].size += size
                if child.contains(leaf: focus) { heir = kept[last].node.lastLeafID }
            } else {
                orphaned += size
                orphanedFocus = orphanedFocus || child.contains(leaf: focus)
            }
        }
        var children: [PanelNode] = []
        var sizes: [Double] = []
        for (node, size) in kept {
            if case .split(let inner) = node, inner.axis == split.axis {
                children += inner.children
                sizes += inner.sizes.map { $0 * size }
            } else {
                children.append(node)
                sizes.append(size)
            }
        }
        switch children.count {
        case 0: return nil
        case 1: return children[0]
        default: return .split(PanelSplit(axis: split.axis, children: children, sizes: sizes))
        }
    }

    /// The leaves' rectangles within `container`, in reading order. A child's far edge is computed
    /// from the running total of the sizes, and the last child's is the split's own, so neighbours
    /// share an edge value exactly and no gap is left.
    func boxes(in container: PanelBox) -> [PanelBox] {
        switch self {
        case .leaf(let leaf):
            var box = container
            box.leaf = leaf.id
            return [box]
        case .split(let split):
            let horizontal = split.axis == .horizontal
            let low = horizontal ? container.minX : container.minY
            let high = horizontal ? container.maxX : container.maxY
            var boxes: [PanelBox] = []
            var start = low
            var total = 0.0
            for (index, (child, size)) in zip(split.children, split.fractions).enumerated() {
                total += size
                let end = index == split.children.count - 1 ? high : low + (high - low) * total
                var box = container
                if horizontal {
                    box.minX = start
                    box.maxX = end
                } else {
                    box.minY = start
                    box.maxY = end
                }
                boxes += child.boxes(in: box)
                start = end
            }
            return boxes
        }
    }
}

// MARK: JSON

extension PanelLayout: Codable {
    private enum CodingKeys: String, CodingKey {
        case version, root, focus
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let version = try container.decode(Int.self, forKey: .version)
        guard version == Self.version else {
            throw DecodingError.dataCorruptedError(forKey: .version, in: container,
                                                   debugDescription: "panel layout version \(version)")
        }
        self.init(root: try container.decode(PanelNode.self, forKey: .root),
                  focus: try container.decode(PanelLeafID.self, forKey: .focus))
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(Self.version, forKey: .version)
        try container.encode(root, forKey: .root)
        try container.encode(focus, forKey: .focus)
    }
}

extension PanelNode: Codable {
    private enum CodingKeys: String, CodingKey {
        case type, axis, children, sizes, id, tabs, active
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let type = try container.decode(String.self, forKey: .type)
        switch type {
        case "split":
            self = .split(PanelSplit(axis: try container.decode(PanelAxis.self, forKey: .axis),
                                     children: try container.decode([PanelNode].self, forKey: .children),
                                     sizes: try container.decode([Double].self, forKey: .sizes)))
        case "leaf":
            self = .leaf(PanelLeaf(id: try container.decode(PanelLeafID.self, forKey: .id),
                                   tabs: try container.decode([SessionTab].self, forKey: .tabs),
                                   active: try container.decode(SessionTab.self, forKey: .active)))
        default:
            throw DecodingError.dataCorruptedError(forKey: .type, in: container,
                                                   debugDescription: "panel node type \(type)")
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        switch self {
        case .split(let split):
            try container.encode("split", forKey: .type)
            try container.encode(split.axis, forKey: .axis)
            try container.encode(split.children, forKey: .children)
            try container.encode(split.sizes, forKey: .sizes)
        case .leaf(let leaf):
            try container.encode("leaf", forKey: .type)
            try container.encode(leaf.id, forKey: .id)
            try container.encode(leaf.tabs, forKey: .tabs)
            try container.encode(leaf.active, forKey: .active)
        }
    }
}
