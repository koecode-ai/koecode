// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// How the dividers between a session's panels move, on the Mac and the iPad (`PanelTreeView`
// draws them), within the panels' minimums (`PanelMinimums`).

import SwiftUI

/// How a session's dividers move, the same on the Mac and the iPad: no child of a split goes below
/// its minimum in points (`PanelMinimums`).
enum SessionSplit {
    /// The width of the area that takes the drag, wider than the 1-point line: a pointer's on
    /// the Mac, the 44 points a finger needs on the iPad.
    static var dragArea: CGFloat {
        #if os(macOS)
        11
        #else
        44
        #endif
    }

    /// The thickness of the line between two panels.
    static let dividerThickness: CGFloat = 1
    static var reach: CGFloat { (dragArea - dividerThickness) / 2 }

    /// Keep native scroll bars and edge controls clear of the mouse target.
    /// Only interior edges border a divider. The iPad keeps its larger touch overlay.
    static func contentFrame(_ frame: CGRect, in size: CGSize) -> CGRect {
        #if os(macOS)
        let left = frame.minX > 0 ? reach : 0
        let top = frame.minY > 0 ? reach : 0
        let right = size.width - frame.maxX >= dividerThickness ? reach : 0
        let bottom = size.height - frame.maxY >= dividerThickness ? reach : 0
        return CGRect(x: frame.minX + left, y: frame.minY + top,
                      width: frame.width - left - right, height: frame.height - top - bottom)
        #else
        return frame
        #endif
    }

    /// The room a split `length` long leaves its `count` children, its dividers taken off.
    static func available(_ length: CGFloat, children count: Int) -> CGFloat {
        max(0, length - dividerThickness * CGFloat(max(0, count - 1)))
    }

    /// The children's shares as they are drawn along a split `length` long: each child that its
    /// share would leave below its minimum (`minimums`, in points, one per child) gets its minimum,
    /// and the room it takes comes from the others, each giving in proportion to what it has above
    /// its own. Unchanged when every child fits already, and when they cannot all fit (compact
    /// mode draws the layout then, `PanelMinimums.isCompact`).
    static func shown(_ sizes: [Double], minimums: [CGFloat], length: CGFloat) -> [Double] {
        let room = Double(available(length, children: sizes.count))
        guard room > 0, minimums.count == sizes.count,
              minimums.reduce(0, +) <= CGFloat(room) else { return sizes }
        var lengths = sizes.map { $0 * room }
        let floors = minimums.map(Double.init)
        let deficit = zip(lengths, floors).reduce(0) { $0 + max(0, $1.1 - $1.0) }
        guard deficit > 0 else { return sizes }
        let spare = zip(lengths, floors).reduce(0) { $0 + max(0, $1.0 - $1.1) }
        for index in lengths.indices {
            if lengths[index] < floors[index] {
                lengths[index] = floors[index]
            } else if spare > 0 {
                lengths[index] -= deficit * (lengths[index] - floors[index]) / spare
            }
        }
        return lengths.map { $0 / room }
    }

    /// Each child's length along a split `length` long, its dividers taken off.
    static func lengths(_ sizes: [Double], length: CGFloat) -> [CGFloat] {
        let room = available(length, children: sizes.count)
        return sizes.map { room * CGFloat($0) }
    }

    /// The children's shares after the divider after child `index` is dragged to `position`
    /// (from the split's start) along a split `length` long: only that child and the next one
    /// change, the divider going to the position as far as neither of them goes below its minimum
    /// (`minimums`, in points, one per child); the others keep their shares. Nil while the split
    /// has no size yet, and when the two cannot both have their minimums.
    static func sizes(_ sizes: [Double], draggingDividerAfter index: Int, to position: CGFloat,
                      length: CGFloat, minimums: [CGFloat]) -> [Double]? {
        let room = available(length, children: sizes.count)
        guard room > 0, minimums.count == sizes.count,
              sizes.indices.contains(index), sizes.indices.contains(index + 1) else { return nil }
        let lengths = lengths(sizes, length: length)
        let start = lengths[..<index].reduce(0, +) + dividerThickness * CGFloat(index)
        let pair = lengths[index] + lengths[index + 1]
        let lowest = minimums[index]
        let highest = pair - minimums[index + 1]
        guard lowest <= highest else { return nil }
        let first = min(max(position - start, lowest), highest)
        var sizes = sizes
        sizes[index] = Double(first / room)
        sizes[index + 1] = Double((pair - first) / room)
        return sizes
    }
}

/// What the pointer does over the divider: the resize cursor, the system's own on each platform.
/// On the Mac SwiftUI's resize pointer; on the iPad, with a trackpad or a mouse, the
/// pointer turns into a bar along the line with an arrow on each side (`DividerPointerRegion`).
struct DividerPointer: ViewModifier {
    let axis: Axis

    func body(content: Content) -> some View {
        #if os(macOS)
        content.pointerStyle(axis == .horizontal ? .columnResize : .rowResize)
        #else
        content.overlay(DividerPointerRegion(axis: axis))
        #endif
    }
}

#if os(iOS)
import UIKit

/// The divider's pointer on the iPad. SwiftUI has no resize pointer on iOS (`pointerStyle` is the
/// Mac's and visionOS's), so a UIKit pointer interaction gives it, as the system draws its own:
/// a beam along the divider with an arrow on each side, pointing the ways it moves.
struct DividerPointerRegion: UIViewRepresentable {
    let axis: Axis

    func makeCoordinator() -> DividerPointerDelegate { DividerPointerDelegate(axis: axis) }

    func makeUIView(context: Context) -> DividerPointerView {
        let view = DividerPointerView()
        view.backgroundColor = .clear
        view.isAccessibilityElement = false
        view.addInteraction(UIPointerInteraction(delegate: context.coordinator))
        return view
    }

    func updateUIView(_ view: DividerPointerView, context: Context) {
        context.coordinator.axis = axis
    }
}

/// The view under the pointer's interaction. It answers the pointer's hover and nothing else: a
/// finger's or a click's touches go on to the divider's drag below, as they did before it.
final class DividerPointerView: UIView {
    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        guard event?.type == .hover else { return nil }
        return super.hitTest(point, with: event)
    }
}

/// The resize pointer over the whole drag area.
@MainActor
final class DividerPointerDelegate: NSObject, UIPointerInteractionDelegate {
    var axis: Axis

    init(axis: Axis) {
        self.axis = axis
    }

    func pointerInteraction(_ interaction: UIPointerInteraction, regionFor request: UIPointerRegionRequest,
                            defaultRegion: UIPointerRegion) -> UIPointerRegion? {
        defaultRegion
    }

    func pointerInteraction(_ interaction: UIPointerInteraction, styleFor region: UIPointerRegion) -> UIPointerStyle? {
        Self.style(for: axis)
    }

    /// A beam the length of a line of text, along the divider, and an arrow on each side: left and
    /// right over a divider between panels side by side, up and down over one between stacked ones.
    static func style(for axis: Axis) -> UIPointerStyle {
        let length: CGFloat = 18
        let style: UIPointerStyle
        switch axis {
        case .horizontal:
            style = UIPointerStyle(shape: .verticalBeam(length: length), constrainedAxes: [])
            style.accessories = [.arrow(.left), .arrow(.right)]
        case .vertical:
            style = UIPointerStyle(shape: .horizontalBeam(length: length), constrainedAxes: [])
            style.accessories = [.arrow(.top), .arrow(.bottom)]
        }
        return style
    }
}
#endif
