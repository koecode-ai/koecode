// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Switching session sometimes left the terminal without focus and the keys
// beeped: SwiftUI asks for focus in `updateNSView`, before it mounts the
// terminal's container, and the request found the view out of any window.
// The terminal now keeps the request until it enters one.

import Testing
import AppKit
import SwiftTerm
@testable import KoeCode

@Suite("Terminal focus asked for before the view is in a window")
@MainActor
struct TerminalFocusTests {
    private func makeWindow() -> NSWindow {
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 400, height: 300),
            styleMask: [.titled], backing: .buffered, defer: true
        )
        window.isReleasedWhenClosed = false
        return window
    }

    private func makeTerminal(in container: NSView) -> RendererAwareTerminalView {
        let terminal = RendererAwareTerminalView(frame: container.bounds)
        // Not kept among the recent ones once the test drops it.
        terminal.keepsMetalOffWindow = false
        container.addSubview(terminal)
        return terminal
    }

    @Test("In a window it takes focus right away")
    func focusInWindow() {
        let window = makeWindow()
        let terminal = makeTerminal(in: window.contentView!)
        #expect(terminal.requestFocus())
        #expect(window.firstResponder === terminal)
        terminal.removeFromSuperview()
    }

    @Test("Asked while its container is not mounted yet, it takes focus on entering the window")
    func focusOnAttach() {
        let window = makeWindow()
        let container = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let terminal = makeTerminal(in: container)

        #expect(!terminal.requestFocus())
        #expect(window.firstResponder !== terminal)

        window.contentView!.addSubview(container)
        #expect(window.firstResponder === terminal)
        container.removeFromSuperview()
    }

    @Test("The request is served once: coming back to the window later does not steal focus")
    func focusOnAttachOnlyOnce() {
        let window = makeWindow()
        let container = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let terminal = makeTerminal(in: container)
        terminal.requestFocus()
        window.contentView!.addSubview(container)

        container.removeFromSuperview()
        #expect(window.firstResponder !== terminal)
        window.contentView!.addSubview(container)
        #expect(window.firstResponder !== terminal)
        container.removeFromSuperview()
    }

    @Test("An agent arriving late leaves the field editor or sheet alone")
    func editingDuringAttach() {
        let window = makeWindow()
        let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 100, height: 24))
        window.contentView!.addSubview(field)
        window.makeKeyAndOrderFront(nil)
        defer { window.close() }
        #expect(window.makeFirstResponder(field))
        let editor = window.firstResponder
        let container = NSView(frame: window.contentView!.bounds)
        let terminal = makeTerminal(in: container)
        terminal.requestFocus()
        window.contentView!.addSubview(container)
        #expect(window.firstResponder === editor)
        window.makeFirstResponder(nil)
        let sheet = makeWindow()
        window.beginSheet(sheet)
        defer { window.endSheet(sheet) }
        #expect(!terminal.requestFocus())
        #expect(window.firstResponder !== terminal)
    }

    private func click(_ terminal: RendererAwareTerminalView, in window: NSWindow) -> NSEvent {
        let point = terminal.convert(NSPoint(x: terminal.bounds.midX, y: terminal.bounds.midY), to: nil)
        return NSEvent.mouseEvent(with: .leftMouseDown, location: point, modifierFlags: [],
                                  timestamp: 0, windowNumber: window.windowNumber, context: nil,
                                  eventNumber: 0, clickCount: 1, pressure: 1)!
    }

    @Test("A click in the terminal takes focus back after another view took it")
    func clickTakesFocusBack() {
        let window = makeWindow()
        let other = NSTextField(frame: NSRect(x: 0, y: 0, width: 50, height: 20))
        window.contentView!.addSubview(other)
        let terminal = makeTerminal(in: window.contentView!)
        terminal.requestFocus()
        window.makeFirstResponder(other)
        #expect(window.firstResponder !== terminal)

        // What AppKit does when the hit view is the Metal surface: no focus change, and the
        // event reaches the terminal up the responder chain.
        terminal.mouseDown(with: click(terminal, in: window))
        #expect(window.firstResponder === terminal)
        terminal.removeFromSuperview()
    }

    @Test("With Metal the clicked view is the drawing surface, which takes no focus by itself")
    func metalSurfaceIsTheHitView() throws {
        let window = makeWindow()
        let terminal = makeTerminal(in: window.contentView!)
        guard (try? terminal.setUseMetal(true)) != nil, terminal.isUsingMetalRenderer else { return }
        // hitTest takes a point in the superview's coordinates: the content view's.
        let hit = try #require(terminal.hitTest(NSPoint(x: terminal.frame.midX, y: terminal.frame.midY)))
        #expect(hit !== terminal)
        #expect(!hit.acceptsFirstResponder)
        try? terminal.setUseMetal(false)
        terminal.removeFromSuperview()
    }

    @Test("A request made in a container that never reached a window does not carry over to the next one")
    func staleRequestDropped() {
        let window = makeWindow()
        let neverMounted = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let terminal = makeTerminal(in: neverMounted)
        terminal.requestFocus()

        let mounted = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        mounted.addSubview(terminal)
        window.contentView!.addSubview(mounted)
        #expect(window.firstResponder !== terminal)
        mounted.removeFromSuperview()
    }
}
