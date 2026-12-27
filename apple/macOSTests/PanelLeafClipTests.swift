// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import XCTest
@testable import KoeCode

/// A panel's view that is wider than its panel (a file tree of a fixed width in a panel at its
/// minimum) stays inside its panel: it starts at the panel's leading edge and is cut at its
/// trailing one, never drawn over the panel beside it.
@MainActor
final class PanelLeafClipTests: XCTestCase {
    private static let size = CGSize(width: 600, height: 200)

    func testAViewWiderThanItsPanelStaysInsideIt() throws {
        // The agent on the left, Files on the right: the right panel's view is three times its width.
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        let tree = PanelTreeView(layout: layout, onResize: { _, _ in }, onFocus: { _ in }) { leaf in
            if leaf.active == .files {
                HStack(spacing: 0) {
                    Color(red: 1, green: 0, blue: 0).frame(width: 100)
                    Color(red: 0, green: 1, blue: 0).frame(width: 800)
                }
            } else {
                Color.blue.panelSurface(.blue)
            }
        }
        let hosting = NSHostingView(rootView: tree.frame(width: Self.size.width, height: Self.size.height))
        hosting.frame = CGRect(origin: .zero, size: Self.size)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        defer { window.close() }
        hosting.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        hosting.layoutSubtreeIfNeeded()

        let items = PanelPlacement.items(of: layout, in: CGRect(origin: .zero, size: Self.size))
        let left = try XCTUnwrap(PanelPlacement.frame(of: layout.leaves[0].id, in: items))
        let right = try XCTUnwrap(PanelPlacement.frame(of: layout.leaves[1].id, in: items))

        let rep = try XCTUnwrap(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
        hosting.cacheDisplay(in: hosting.bounds, to: rep)
        let scale = CGFloat(rep.pixelsWide) / Self.size.width
        func color(at x: CGFloat) throws -> NSColor {
            let pixel = try XCTUnwrap(rep.colorAt(x: Int(x * scale), y: Int(Self.size.height / 2 * scale)))
            return try XCTUnwrap(pixel.usingColorSpace(.sRGB))
        }
        // The channel leads the others by far: the window's colour management moves pure colours
        // (a pure green reads back with half its red on a wide-gamut display), not which leads.
        func isMostly(_ color: NSColor, _ channel: KeyPath<NSColor, CGFloat>) -> Bool {
            color[keyPath: channel] > 0.6 && [\NSColor.redComponent, \.greenComponent, \.blueComponent]
                .filter { $0 != channel }.allSatisfy { color[keyPath: $0] < color[keyPath: channel] - 0.3 }
        }

        // The left panel shows its own view up to its trailing edge.
        XCTAssertTrue(isMostly(try color(at: left.minX + 10), \.blueComponent))
        XCTAssertTrue(isMostly(try color(at: left.maxX - 10), \.blueComponent))
        XCTAssertTrue(isMostly(try color(at: left.maxX - 2), \.blueComponent))
        // The right panel's view starts at the panel's leading edge…
        XCTAssertTrue(isMostly(try color(at: right.minX + 10), \.redComponent))
        // … and what does not fit is cut at its trailing edge.
        XCTAssertTrue(isMostly(try color(at: right.maxX - 10), \.greenComponent))
    }
}
