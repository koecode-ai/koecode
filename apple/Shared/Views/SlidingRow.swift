// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A row that slides sideways in its place when it does not fit: the processes of the project bar, the tabs of
// the processes panel, and the code and the wide tables of a text.

import SwiftUI

/// Its content at its own width. What does not fit slides with a finger, a trackpad or a mouse's wheel, and
/// the end with more behind it fades out. What fits stays still, at `alignment`.
struct SlidingRow<Content: View>: View {
    var alignment: UnitPoint = .leading
    /// Whether a mouse's wheel over it slides it. Not inside something that scrolls down, which the wheel moves
    /// (with Shift, the system slides the row).
    var slidesWithWheel = true
    @ViewBuilder let content: Content

    /// Which ends have more of the row behind them.
    private struct Hidden: Equatable {
        var leading = false
        var trailing = false

        init() {}

        init(_ geometry: ScrollGeometry) {
            // A point of slack: a row laid out to fit can come out a fraction wider.
            leading = geometry.visibleRect.minX > 1
            trailing = geometry.visibleRect.maxX < geometry.contentSize.width - 1
        }
    }

    @State private var hidden = Hidden()
    private static var fadeWidth: CGFloat { 24 }

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            content
                #if os(macOS)
                .background { if slidesWithWheel { WheelSlidesSideways() } }
                #endif
        }
        .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
        // The system's blur where a scroll view meets the screen's edge: this row fades its own ends.
        .scrollEdgeEffectHidden(true, for: .all)
        .defaultScrollAnchor(alignment, for: .alignment)
        .onScrollGeometryChange(for: Hidden.self, of: Hidden.init) { _, now in hidden = now }
        .mask {
            HStack(spacing: 0) {
                fade(hidden.leading, from: .leading)
                Color.black
                fade(hidden.trailing, from: .trailing)
            }
        }
    }

    @ViewBuilder
    private func fade(_ isHidden: Bool, from edge: UnitPoint) -> some View {
        if isHidden {
            LinearGradient(colors: [.clear, .black], startPoint: edge, endPoint: edge == .leading ? .trailing : .leading)
                .frame(width: Self.fadeWidth)
        }
    }
}

#if os(macOS)
import AppKit

/// A mouse's wheel only turns up and down, and AppKit leaves a row that slides sideways still under it. This
/// view, in the row's content, hands the row's scroll view each turn of the wheel over it as a sideways one. A
/// trackpad, which scrolls both ways, is left to the system.
struct WheelSlidesSideways: NSViewRepresentable {
    func makeNSView(context: Context) -> WheelView { WheelView() }
    func updateNSView(_ view: WheelView, context: Context) {}

    final class WheelView: NSView {
        private var monitor: Any?

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            stop()
            guard window != nil else { return }
            monitor = NSEvent.addLocalMonitorForEvents(matching: .scrollWheel) { [weak self] event in
                self?.slide(event) == true ? nil : event
            }
        }

        private func stop() {
            if let monitor { NSEvent.removeMonitor(monitor) }
            monitor = nil
        }

        isolated deinit { stop() }

        private func slide(_ event: NSEvent) -> Bool {
            guard let row = enclosingScrollView, event.window === window else { return false }
            return slide(event, at: row.convert(event.locationInWindow, from: nil))
        }

        /// Whether the turn, at `point` of the row's scroll view, was over a row that does not fit, and slid it.
        func slide(_ event: NSEvent, at point: CGPoint) -> Bool {
            guard let row = enclosingScrollView, let content = row.documentView,
                  content.frame.width > row.contentView.bounds.width, row.bounds.contains(point),
                  let sideways = Self.sideways(event) else { return false }
            row.scrollWheel(with: sideways)
            return true
        }

        /// A wheel's vertical turn as a horizontal one; nil for any other scroll.
        static func sideways(_ event: NSEvent) -> NSEvent? {
            guard !event.hasPreciseScrollingDeltas, event.scrollingDeltaX == 0, event.scrollingDeltaY != 0,
                  let turn = event.cgEvent?.copy() else { return nil }
            let axes: [(CGEventField, CGEventField)] = [
                (.scrollWheelEventDeltaAxis1, .scrollWheelEventDeltaAxis2),
                (.scrollWheelEventPointDeltaAxis1, .scrollWheelEventPointDeltaAxis2),
                (.scrollWheelEventFixedPtDeltaAxis1, .scrollWheelEventFixedPtDeltaAxis2),
            ]
            let deltas = axes.map { turn.getIntegerValueField($0.0) }
            for (axis, delta) in zip(axes, deltas) {
                turn.setIntegerValueField(axis.0, value: 0)
                turn.setIntegerValueField(axis.1, value: delta)
            }
            return NSEvent(cgEvent: turn)
        }
    }
}
#endif
