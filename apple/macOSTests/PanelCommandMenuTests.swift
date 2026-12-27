// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import WebKit
import XCTest
@testable import KoeCode

/// The panels' shortcuts in the app: in the Window menu with their keys, no key used twice in the
/// menu bar, and after one the focused panel's view has the keyboard, wherever it was before.
@MainActor
final class PanelCommandMenuTests: XCTestCase {
    // MARK: - The menu bar

    /// Every item of the menu bar, submenus included.
    private static func items(of menu: NSMenu) -> [NSMenuItem] {
        menu.items.flatMap { item in [item] + (item.submenu.map(items(of:)) ?? []) }
    }

    /// The app's menu bar once SwiftUI has built it.
    private func mainMenu() throws -> NSMenu {
        let deadline = Date().addingTimeInterval(5)
        while Date() < deadline {
            if let menu = NSApp.mainMenu,
               Self.items(of: menu).contains(where: { $0.title == PanelCommand.focusRight.title }) {
                return menu
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        return try XCTUnwrap(NSApp.mainMenu)
    }

    func testTheWindowMenuHasThePanelCommandsWithTheirKeys() throws {
        try TestHostIsolation.require()
        let menu = try mainMenu()
        let windowMenu = try XCTUnwrap(NSApp.windowsMenu, "the app has a Window menu")
        for command in PanelCommand.allCases {
            let item = try XCTUnwrap(Self.items(of: menu).first { $0.title == command.title }, "\(command) in the menu bar")
            XCTAssertTrue(item.menu === windowMenu, "\(command) is in the Window menu")
            XCTAssertEqual(item.keyEquivalent, String(command.key.character), "\(command)'s key")
            XCTAssertEqual(item.keyEquivalentModifierMask.intersection(.deviceIndependentFlagsMask),
                           Self.flags(command.modifiers), "\(command)'s modifiers")
        }
    }

    /// No two items of the menu bar answer the same key, so each panel shortcut reaches its
    /// command (an uppercase key equivalent holds shift). With a window open and the menus
    /// updated, as when the user opens them: AppKit then adds «Close» and its alternate «Close
    /// All» to the Window menu, and an alternate without a key of its own answers its primary's
    /// with its own modifiers (⌥⌘W, the key of «Close panel»).
    func testNoKeyIsUsedTwiceInTheMenuBar() throws {
        try TestHostIsolation.require()
        let menu = try mainMenu()
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 300, height: 200),
                              styleMask: [.titled, .closable, .miniaturizable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.makeKeyAndOrderFront(nil)
        defer { window.orderOut(nil) }
        for item in menu.items {
            guard let submenu = item.submenu else { continue }
            submenu.update()
            submenu.delegate?.menuNeedsUpdate?(submenu)
        }
        RunLoop.main.run(until: Date().addingTimeInterval(0.3))
        let windowMenu = try XCTUnwrap(NSApp.windowsMenu)
        XCTAssertTrue(windowMenu.items.contains { $0.action == #selector(NSWindow.performClose(_:)) },
                      "AppKit's «Close» is in the Window menu: the menus were updated")
        XCTAssertFalse(windowMenu.items.contains { $0.action == NSSelectorFromString("closeAll:") },
                       "«Close All» is kept out of the app's one window")

        var seen: [String: String] = [:]
        var repeated: [String] = []
        var previous: NSMenuItem?
        for item in Self.items(of: menu) {
            defer { previous = item }
            var key = item.keyEquivalent
            if key.isEmpty, item.isAlternate, let primary = previous { key = primary.keyEquivalent }
            guard !key.isEmpty else { continue }
            var flags = item.keyEquivalentModifierMask.intersection([.command, .option, .control, .shift, .function])
            if key.lowercased() != key { flags.insert(.shift) }
            let name = "\(flags.rawValue)-\(key.lowercased())"
            if let other = seen[name] {
                repeated.append("«\(item.title)» and «\(other)»")
            } else {
                seen[name] = item.title
            }
        }
        XCTAssertEqual(repeated, [], "items with the same key")
    }

    private static func flags(_ modifiers: EventModifiers) -> NSEvent.ModifierFlags {
        var flags: NSEvent.ModifierFlags = []
        if modifiers.contains(.command) { flags.insert(.command) }
        if modifiers.contains(.option) { flags.insert(.option) }
        if modifiers.contains(.control) { flags.insert(.control) }
        if modifiers.contains(.shift) { flags.insert(.shift) }
        return flags
    }

    // MARK: - The keyboard follows a shortcut

    @Observable
    final class Panels {
        var layout: PanelLayout
        var keyboardRequests = 0
        var agentReady = true

        init(_ layout: PanelLayout) {
            self.layout = layout
        }

        /// What the Window menu's command does (`SessionPanelsTarget.perform`).
        func run(_ command: PanelCommand, file: StaticString = #filePath, line: UInt = #line) {
            let panels = SessionPanels(layout: layout, hidden: [], size: CGSize(width: 1200, height: 800))
            guard let action = command.action(in: panels) else {
                return XCTFail("\(command) is disabled", file: file, line: line)
            }
            layout = layout.applying(action)
            keyboardRequests += 1
        }
    }

    struct Harness: View {
        let panels: Panels
        let session: MacPanelResources
        let page: MacWebPage

        var body: some View {
            PanelTreeView(layout: panels.layout, onResize: { _, _ in }, onFocus: { _ in },
                          keyboardRequest: panels.keyboardRequests) { leaf in
                switch leaf.active {
                case .agent:
                    if panels.agentReady { TerminalContainerView(session: session.agent) }
                case .shell: ShellTerminalView(session: session)
                case .web: MacWebPreviewView(page: page)
                default: Color.clear
                }
            }
        }
    }

    func testReturningToSplitSessionRoutesKeysToFocusedPanel() throws {
        try TestHostIsolation.require()
        let config = SessionSnapshot(name: "Panels", workingDirectory: FileManager.default.temporaryDirectory, type: .agent)
        let client = EngineClient(configuration: FakeEngine().configuration())
        let session = MacPanelResources(info: config, agent: MacTerminal(
            client: client, engineSessionId: config.id.uuidString, slot: .agent))
        let page = try MacWebPage(url: XCTUnwrap(URL(string: "data:text/html,<p>page</p>")))
        defer { page.webView.stopLoading() }

        let agent = session.agent.terminalView
        let shell = session.getOrCreateShell().terminalView
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 1200, height: 800),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        defer { window.contentView = nil }
        for edge: PanelEdge in [.top, .bottom, .left, .right] {
            var layout = PanelLayout.agentAlone
            layout.split(.shell, beside: layout.focus, edge: edge)
            for tab: SessionTab in [.agent, .shell, .web] {
                if tab == .web { layout.split(.web, beside: layout.focus, edge: .right) }
                layout.moveFocus(to: try XCTUnwrap(layout.leafID(containing: tab)))
                let panels = Panels(layout)
                panels.agentReady = edge != .bottom
                let hosting = NSHostingView(rootView: Harness(panels: panels, session: session, page: page))
                hosting.frame = window.contentView!.bounds
                window.contentView = hosting
                settle(hosting)
                if !panels.agentReady {
                    XCTAssertEqual(window.firstResponder === shell, tab == .shell, "agent still starting")
                    panels.agentReady = true
                    settle(hosting)
                }
                let responder = window.firstResponder
                XCTAssertEqual(responder === agent, tab == .agent, "shell at \(edge), active \(tab)")
                XCTAssertEqual(responder === shell, tab == .shell, "shell at \(edge), active \(tab)")
                window.contentView = NSView(frame: hosting.frame)
            }
        }
    }

    /// The agent's terminal on the left, the page over the shell on the right, the keyboard in the
    /// terminal. Each shortcut leaves the keyboard in the view of the panel it focuses: the page
    /// after «Panel on the right», the shell after «Panel below», the terminal again after «Panel
    /// on the left»; and after «Close panel» on the shell, the page, which takes its place.
    func testAfterAShortcutTheFocusedPanelHasTheKeyboard() throws {
        try TestHostIsolation.require()
        let config = SessionSnapshot(name: "Panels", workingDirectory: FileManager.default.temporaryDirectory, type: .agent)
        let client = EngineClient(configuration: FakeEngine().configuration())
        let session = MacPanelResources(info: config, agent: MacTerminal(
            client: client, engineSessionId: config.id.uuidString, slot: .agent))
        let page = try MacWebPage(url: XCTUnwrap(URL(string: "data:text/html,<p>page</p>")))
        defer { page.webView.stopLoading() }

        var layout = PanelLayout.agentAlone
        layout.split(.web, beside: layout.focus, edge: .right)
        layout.split(.shell, beside: layout.focus, edge: .bottom)
        layout.moveFocus(to: try XCTUnwrap(layout.leafID(containing: .agent)))
        let panels = Panels(layout)

        let hosting = NSHostingView(rootView: Harness(panels: panels, session: session, page: page))
        hosting.frame = CGRect(x: 0, y: 0, width: 1200, height: 800)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }
        settle(hosting)

        let agent = session.agent.terminalView
        let shell = session.getOrCreateShell().terminalView
        XCTAssertTrue(window.makeFirstResponder(agent))

        func keyboard(isIn view: NSView, _ step: String, line: UInt = #line) {
            let responder = window.firstResponder as? NSView
            XCTAssertTrue(responder?.isDescendant(of: view) == true,
                          "\(step): the keyboard is in \(String(describing: responder))", line: line)
        }

        panels.run(.focusRight)
        settle(hosting)
        XCTAssertEqual(panels.layout.focusedTab, .web)
        keyboard(isIn: page.webView, "panel on the right")

        panels.run(.focusDown)
        settle(hosting)
        XCTAssertEqual(panels.layout.focusedTab, .shell)
        keyboard(isIn: shell, "panel below")

        window.makeFirstResponder(nil)
        panels.keyboardRequests += 1
        settle(hosting)
        keyboard(isIn: shell, "selecting the same session again")

        panels.run(.focusLeft)
        settle(hosting)
        XCTAssertEqual(panels.layout.focusedTab, .agent)
        keyboard(isIn: agent, "panel on the left")

        panels.run(.focusRight)
        panels.run(.focusDown)
        settle(hosting)
        keyboard(isIn: shell, "the shell again")
        let splitHeight = page.webView.bounds.height
        panels.run(.closePanel)
        settle(hosting)
        XCTAssertEqual(panels.layout.focusedTab, .web, "the page takes the shell's place")
        XCTAssertGreaterThan(page.webView.bounds.height, splitHeight)
        keyboard(isIn: page.webView, "close panel")
    }

    private func settle(_ hosting: NSView) {
        for _ in 0..<10 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
            hosting.layoutSubtreeIfNeeded()
        }
    }
}
