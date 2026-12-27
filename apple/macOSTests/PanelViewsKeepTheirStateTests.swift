// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Observation
import SwiftUI
import WebKit
import XCTest
@testable import KoeCode

/// A tab moved from one panel to another keeps its view: the agent's terminal, the shell and the
/// page are the session's own native views (`MacPanelResources.agent.terminalView`, `MacWebPage.webView`), which
/// the panels only place. Drawn off screen in the test host, as the window draws them
/// (`PanelTreeView`), moved with the model's operations, and in a window too small for them
/// (compact mode) and back.
@MainActor
final class PanelViewsKeepTheirStateTests: XCTestCase {
    @Observable
    final class Panels {
        var layout: PanelLayout

        init(_ layout: PanelLayout) {
            self.layout = layout
        }
    }

    struct Harness: View {
        let panels: Panels
        let session: MacPanelResources
        let page: MacWebPage

        var body: some View {
            PanelTreeView(layout: panels.layout, onResize: { _, _ in }, onFocus: { _ in }) { leaf in
                switch leaf.active {
                case .agent: TerminalContainerView(session: session.agent)
                case .shell: ShellTerminalView(session: session)
                case .web: MacWebPreviewView(page: page)
                default: Color.clear
                }
            }
        }
    }

    /// The views of one session in a window: the agent's terminal, the shell and a page loaded
    /// with a marker of its own, which a reload would lose.
    @MainActor
    final class Fixture {
        let session: MacPanelResources
        let page: MacWebPage
        let panels: Panels
        let window: NSWindow
        let hosting: NSHostingView<Harness>
        let agent: NSView
        let shell: NSView

        init(_ layout: PanelLayout) async throws {
            let config = SessionSnapshot(name: "Panels", workingDirectory: FileManager.default.temporaryDirectory, type: .agent)
            let client = EngineClient(configuration: FakeEngine().configuration())
            session = MacPanelResources(info: config, agent: MacTerminal(
                client: client, engineSessionId: config.id.uuidString, slot: .agent))
            page = try MacWebPage(url: XCTUnwrap(URL(string: "data:text/html,<p>page</p>")))
            panels = Panels(layout)
            hosting = NSHostingView(rootView: Harness(panels: panels, session: session, page: page))
            hosting.frame = CGRect(x: 0, y: 0, width: 1200, height: 800)
            window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.contentView = hosting
            agent = session.agent.terminalView
            shell = session.getOrCreateShell().terminalView
            settle()

            // Loaded: its document is the one asked for, whole.
            let deadline = Date().addingTimeInterval(10)
            var loaded = false
            while !loaded, Date() < deadline {
                try await Task.sleep(for: .milliseconds(50))
                let state = try? await page.webView.evaluateJavaScript(
                    "document.readyState === 'complete' && document.body.innerText") as? String
                loaded = !page.isLoading && state == "page"
            }
            XCTAssertTrue(loaded, "the page loaded")
            _ = try await page.webView.evaluateJavaScript("window.koeMarker = 42; 1")
        }

        func close() {
            page.webView.stopLoading()
            window.contentView = nil
        }

        func settle() {
            for _ in 0..<10 {
                RunLoop.main.run(until: Date().addingTimeInterval(0.03))
                hosting.layoutSubtreeIfNeeded()
            }
        }

        /// The window's content resized to `size`.
        func resize(to size: CGSize) {
            window.setContentSize(size)
            hosting.frame = CGRect(origin: .zero, size: size)
        }

        /// The same native views, all in the window, and the page not loaded again.
        func checkPlaced(_ step: String, file: StaticString = #filePath, line: UInt = #line) async throws {
            settle()
            XCTAssertTrue(session.agent.terminalView === agent, "the agent's terminal is the same view (\(step))", file: file, line: line)
            XCTAssertTrue(session.getOrCreateShell().terminalView === shell, "the shell is the same view (\(step))", file: file, line: line)
            XCTAssertTrue(agent.window === window, "the agent's terminal is in the window (\(step))", file: file, line: line)
            XCTAssertTrue(shell.window === window, "the shell is in the window (\(step))", file: file, line: line)
            XCTAssertTrue(page.webView.window === window, "the page is in the window (\(step))", file: file, line: line)
            let marker = try await page.webView.evaluateJavaScript("window.koeMarker") as? Int
            XCTAssertEqual(marker, 42, "the page did not load again (\(step))", file: file, line: line)
        }
    }

    func testSwitchSessionsInTheSamePanel() async throws {
        try TestHostIsolation.require()
        var layout = PanelLayout.agentAlone
        layout.split(.web, beside: 1, edge: .right)
        layout.split(.shell, beside: 1, edge: .bottom)
        let fixture = try await Fixture(layout)
        let config = SessionSnapshot(name: "Other", workingDirectory: FileManager.default.temporaryDirectory, type: .agent)
        let session = MacPanelResources(info: config, agent: MacTerminal(
            client: EngineClient(configuration: FakeEngine().configuration()), engineSessionId: config.id.uuidString, slot: .agent))
        let other = try MacWebPage(url: XCTUnwrap(URL(string: "data:text/html,other")))
        defer { fixture.close(); other.tearDown() }

        for (active, shown, hidden) in [(session, other, fixture.page), (fixture.session, fixture.page, other)] {
            fixture.hosting.rootView = Harness(panels: fixture.panels, session: active, page: shown)
            fixture.settle()
            XCTAssertTrue(active.getOrCreateShell().terminalView.window === fixture.window)
            XCTAssertTrue(shown.webView.window === fixture.window)
            XCTAssertNil(hidden.webView.window)
        }
        let marker = try await fixture.page.webView.evaluateJavaScript("window.koeMarker") as? Int
        XCTAssertEqual(marker, 42)
    }

    func testMovingATabBetweenPanelsKeepsItsNativeView() async throws {
        try TestHostIsolation.require()
        // The agent on the left, the shell over the page on the right.
        var layout = PanelLayout.agentAlone
        layout.split(.shell, beside: 1, edge: .right)
        layout.split(.web, beside: 2, edge: .bottom)
        let fixture = try await Fixture(layout)
        defer { fixture.close() }
        let panels = fixture.panels
        func checkPlaced(_ step: String, file: StaticString = #filePath, line: UInt = #line) async throws {
            try await fixture.checkPlaced(step, file: file, line: line)
        }
        try await checkPlaced("at first")

        // The agent dropped on the shell's right edge, then on its left edge, at a point of the
        // shell's panel as the window draws it, past the strip along the outer edge
        // (`PanelDropOffer`, the Mac's drop target): it
        // leaves its panel for a new one at another level of the tree, and back.
        func dropAgent(on zone: PanelDropZone) throws {
            let shell = try XCTUnwrap(panels.layout.leafID(containing: .shell))
            let bounds = fixture.hosting.bounds
            let items = PanelPlacement.items(of: panels.layout, in: bounds)
            let frame = try XCTUnwrap(PanelPlacement.frame(of: shell, in: items))
            let point = CGPoint(x: zone == .left ? frame.minX + 30 : frame.maxX - 30, y: frame.midY)
            let offer = try XCTUnwrap(PanelDropOffer(dropping: .agent, at: point, on: panels.layout, in: bounds))
            XCTAssertEqual(offer.target, PanelDropTarget(leaf: shell, zone: zone))
            panels.layout = panels.layout.applying(.drop(.agent, on: offer.target))
        }
        try dropAgent(on: .right)
        XCTAssertEqual(panels.layout.leaves.map(\.active), [.shell, .agent, .web])
        try await checkPlaced("dropped on the shell's right edge")
        try dropAgent(on: .left)
        XCTAssertEqual(panels.layout.leaves.map(\.active), [.agent, .shell, .web])
        try await checkPlaced("dropped on the shell's left edge")

        // The page to a panel of its own on the left, then the shell under it: other levels.
        var moved = panels.layout
        moved.split(.web, beside: try XCTUnwrap(moved.leafID(containing: .agent)), edge: .left)
        panels.layout = moved
        XCTAssertEqual(panels.layout.leaves.map(\.active), [.web, .agent, .shell])
        try await checkPlaced("the page on the left")
        moved.split(.shell, beside: try XCTUnwrap(moved.leafID(containing: .web)), edge: .bottom)
        panels.layout = moved
        XCTAssertEqual(panels.layout.leaves.map(\.active), [.web, .shell, .agent])
        try await checkPlaced("the shell under the page")

        // Closing a panel around them: the shell's.
        moved.close(try XCTUnwrap(moved.leafID(containing: .shell)))
        moved.split(.shell, beside: try XCTUnwrap(moved.leafID(containing: .agent)), edge: .bottom)
        panels.layout = moved
        try await checkPlaced("a panel closed and opened again")
    }

    /// A window too small for the panels draws only the focused one (compact mode), and the
    /// panels come back when it grows: the agent's terminal, the shell and the page keep their
    /// views all along, and the page does not load again.
    func testCompactModeAndBackKeepsTheNativeViews() async throws {
        try TestHostIsolation.require()
        // The agent on the left, the shell over the page on the right, the focus on the page.
        var layout = PanelLayout.agentAlone
        layout.split(.shell, beside: 1, edge: .right)
        layout.split(.web, beside: 2, edge: .bottom)
        let fixture = try await Fixture(layout)
        defer { fixture.close() }
        let small = CGSize(width: 400, height: 300)
        let large = CGSize(width: 1200, height: 800)
        XCTAssertTrue(PanelMinimums.isCompact(layout, in: small))
        XCTAssertFalse(PanelMinimums.isCompact(layout, in: large))
        try await fixture.checkPlaced("at first")

        fixture.resize(to: small)
        try await fixture.checkPlaced("compact, the page drawn")
        XCTAssertEqual(fixture.page.webView.frame.width, small.width, accuracy: 1, "the page fills the window")
        fixture.resize(to: large)
        try await fixture.checkPlaced("the panels back")
        XCTAssertLessThan(fixture.page.webView.frame.width, large.width, "the page is back in its panel")

        // The focus on the agent: it is the one drawn while the window is small.
        fixture.panels.layout.moveFocus(to: 1)
        fixture.resize(to: small)
        try await fixture.checkPlaced("compact, the agent drawn")
        fixture.resize(to: large)
        try await fixture.checkPlaced("the panels back again")
        XCTAssertEqual(fixture.panels.layout.leaves.map(\.active), [.agent, .shell, .web], "the layout is as it was")
    }
}
