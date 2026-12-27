// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The app's terminals draw with Metal, with no setting to turn it off: the
// value the old Advanced switch stored is ignored. Without a Metal device
// SwiftTerm keeps its Core Graphics drawing.

import Testing
import AppKit
import Metal
import SwiftTerm
@testable import KoeCode

@Suite("Terminal renderer")
@MainActor
struct TerminalRendererTests {
    /// The key the removed «Render with Metal» switch stored.
    private static let oldSettingKey = "terminalUseMetal"

    private func makeWindow() -> NSWindow {
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 400, height: 300),
            styleMask: [.titled], backing: .buffered, defer: true
        )
        window.isReleasedWhenClosed = false
        return window
    }

    private func makeTerminal() -> RendererAwareTerminalView {
        let terminal = RendererAwareTerminalView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        // Not kept among the recent ones once it leaves the window.
        terminal.keepsMetalOffWindow = false
        return terminal
    }

    /// Waits for SwiftTerm to let Metal go: it retries while a frame is being prepared.
    private func waitUntil(_ condition: () -> Bool) async throws {
        for _ in 0..<40 where !condition() {
            try await Task.sleep(for: .milliseconds(50))
        }
    }

    @Test("Ending a live resize commits the final grid without waiting for another frame")
    func finalGridAfterLiveResize() {
        let terminal = makeTerminal()
        terminal.setFrameSize(NSSize(width: 650, height: 410))
        let expected = terminal.terminalDimensions

        // At full-screen exit AppKit has restored the frame, but SwiftTerm can still
        // have the full-screen grid until its next render pass.
        terminal.viewWillStartLiveResize()
        terminal.resize(cols: 240, rows: 100)
        terminal.viewDidEndLiveResize()

        #expect(terminal.terminalDimensions.cols == expected.cols)
        #expect(terminal.terminalDimensions.rows == expected.rows)
    }

    @Test("In a window it draws with Metal, even with the old switch stored off")
    func metalInWindow() {
        let defaults = UserDefaults.standard
        let saved = defaults.object(forKey: Self.oldSettingKey)
        defaults.set(false, forKey: Self.oldSettingKey)
        defer {
            if let saved { defaults.set(saved, forKey: Self.oldSettingKey) } else {
                defaults.removeObject(forKey: Self.oldSettingKey)
            }
        }
        let window = makeWindow()
        let terminal = makeTerminal()
        #expect(!terminal.isUsingMetalRenderer)

        window.contentView!.addSubview(terminal)
        // Without a Metal device SwiftTerm refuses it and the terminal keeps Core Graphics.
        #expect(terminal.isUsingMetalRenderer == (MTLCreateSystemDefaultDevice() != nil))
        terminal.removeFromSuperview()
    }

    @Test("Out of any window, and not kept among the recent ones, it lets Metal go")
    func coreGraphicsOffWindow() async throws {
        let window = makeWindow()
        let terminal = makeTerminal()
        window.contentView!.addSubview(terminal)
        terminal.removeFromSuperview()
        try await waitUntil { !terminal.isUsingMetalRenderer }
        #expect(!terminal.isUsingMetalRenderer)
    }

    @Test("With Metal turned off, as the capture tests do, it draws with Core Graphics")
    func coreGraphicsForCaptures() {
        RendererAwareTerminalView.drawsWithMetal = false
        defer { RendererAwareTerminalView.drawsWithMetal = true }
        let window = makeWindow()
        let terminal = makeTerminal()
        window.contentView!.addSubview(terminal)
        #expect(!terminal.isUsingMetalRenderer)
        terminal.removeFromSuperview()
    }
}
