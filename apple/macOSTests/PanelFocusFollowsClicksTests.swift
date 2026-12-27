// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import WebKit
import XCTest
@testable import KoeCode

/// The focus follows the user: a click anywhere in a panel gives it the focus, also one that the
/// panel's own AppKit view takes (the agent's terminal, the page), and the focus is saved with the
/// session's layout. Which panel a press lands in is `PanelPlacement.leaf(at:in:)`, from the same
/// rectangles the panels are drawn in.
@MainActor
final class PanelFocusFollowsClicksTests: XCTestCase {
    /// The agent on the left; the page over Files on the right, the focus on Files.
    private static var threePanels: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.web, beside: 1, edge: .right)
        layout.split(.files, beside: 2, edge: .bottom)
        return layout
    }

    private static let bounds = CGRect(x: 0, y: 0, width: 1200, height: 800)

    // MARK: - Which panel a press lands in

    func testAPressLandsInTheLeafWhoseRectangleHoldsIt() throws {
        let layout = Self.threePanels
        let items = PanelPlacement.items(of: layout, in: Self.bounds)
        for tab in [SessionTab.agent, .web, .files] {
            let id = try XCTUnwrap(layout.leafID(containing: tab))
            let frame = try XCTUnwrap(Self.frame(of: id, in: items))
            for point in [CGPoint(x: frame.midX, y: frame.midY),
                          CGPoint(x: frame.minX + 10, y: frame.minY + 10),
                          CGPoint(x: frame.maxX - 10, y: frame.maxY - 10)] {
                XCTAssertEqual(PanelPlacement.leaf(at: point, in: items), id, "\(tab) at \(point)")
            }
        }
        XCTAssertNil(PanelPlacement.leaf(at: CGPoint(x: -1, y: 10), in: items), "outside the panels")
    }

    /// A press on a divider, or within its drag area on either side of it, grabs the divider:
    /// it gives no panel the focus.
    func testAPressOnADividerFocusesNoPanel() throws {
        let items = PanelPlacement.items(of: Self.threePanels, in: Self.bounds)
        let dividers = items.compactMap { item -> PanelDivider? in
            if case .divider(let divider) = item { return divider }
            return nil
        }
        XCTAssertEqual(dividers.count, 2)
        let half = SessionSplit.dragArea / 2
        for divider in dividers {
            let center = CGPoint(x: divider.frame.midX, y: divider.frame.midY)
            let inside = half - 0.5
            let outside = half + 1
            let near = divider.axis == .horizontal
                ? [CGPoint(x: center.x - inside, y: center.y), CGPoint(x: center.x + inside, y: center.y)]
                : [CGPoint(x: center.x, y: center.y - inside), CGPoint(x: center.x, y: center.y + inside)]
            for point in [center] + near {
                XCTAssertNil(PanelPlacement.leaf(at: point, in: items), "on the divider at \(point)")
            }
            // Near one end of the divider, away from the other one.
            let beyond = divider.axis == .horizontal
                ? CGPoint(x: center.x + outside, y: divider.frame.minY + 20)
                : CGPoint(x: divider.frame.minX + 20, y: center.y + outside)
            XCTAssertNotNil(PanelPlacement.leaf(at: beyond, in: items), "past the drag area")
        }
    }

    /// In compact mode only the focused panel is drawn: a press anywhere is on it, never on a
    /// covered one.
    func testInCompactModeAPressIsOnTheFocusedPanel() throws {
        var layout = Self.threePanels
        layout.moveFocus(to: try XCTUnwrap(layout.leafID(containing: .web)))
        let small = CGRect(x: 0, y: 0, width: 400, height: 300)
        XCTAssertTrue(PanelMinimums.isCompact(layout, in: small.size))
        let items = PanelPlacement.items(of: layout, in: small)
        for point in [CGPoint(x: 10, y: 10), CGPoint(x: 200, y: 150), CGPoint(x: 390, y: 290)] {
            XCTAssertEqual(PanelPlacement.leaf(at: point, in: items), layout.focus)
        }
    }

    /// One panel: a press in it gives it the focus it already has.
    func testOnePanelHoldsEveryPress() {
        let items = PanelPlacement.items(of: .agentAlone, in: Self.bounds)
        XCTAssertEqual(PanelPlacement.leaf(at: CGPoint(x: 600, y: 400), in: items), PanelLayout.agentAlone.focus)
    }

    // MARK: - Clicks in a window

    private struct NativePanel: NSViewRepresentable {
        let view: NSView
        func makeNSView(context: Context) -> NSView { view }
        func updateNSView(_ view: NSView, context: Context) {}
    }

    func testDividerHitAreaBetweenNativePanels() throws {
        try TestHostIsolation.require()
        let terminal = RendererAwareTerminalView(frame: Self.bounds)
        let web = WKWebView(frame: Self.bounds)
        let editor = WKWebView(frame: Self.bounds)
        let chat = NSScrollView(frame: Self.bounds)
        let panels: [NSView] = [chat, terminal, web, editor]
        for horizontal in [true, false] {
            var layout = PanelLayout.agentAlone
            layout.split(.web, beside: 1, edge: horizontal ? .right : .bottom)
            let items = PanelPlacement.items(of: layout, in: Self.bounds)
            let line = try XCTUnwrap(items.compactMap { item -> CGRect? in
                if case .divider(let divider) = item { return divider.frame }
                return nil
            }.first)
            for index in panels.indices {
                let first = panels[index]
                let second = panels[(index + 1) % panels.count]
                let tree = PanelTreeView(layout: layout, onResize: { _, _ in }, onFocus: { _ in }) { leaf in
                    NativePanel(view: leaf.id == 1 ? first : second)
                }
                let hosting = NSHostingView(rootView: tree)
                hosting.frame = Self.bounds
                let window = NSWindow(contentRect: Self.bounds, styleMask: [.borderless], backing: .buffered, defer: false)
                window.contentView = hosting
                defer { window.contentView = nil }
                hosting.layoutSubtreeIfNeeded()
                let zone = try (-7...7).filter { offset in
                    let point = CGPoint(x: line.midX + (horizontal ? CGFloat(offset) : 0),
                                        y: line.midY + (horizontal ? 0 : CGFloat(offset)))
                    let hit = try XCTUnwrap(hitView(at: point, in: hosting))
                    return !hit.isDescendant(of: first) && !hit.isDescendant(of: second)
                }
                XCTAssertEqual(zone, Array(-5...5), "horizontal split: \(horizontal), pair: \(index)")
            }
        }
    }

    struct Harness: View {
        let store: PanelLayoutStore
        let sessionId: UUID
        let session: MacPanelResources
        let page: MacWebPage
        let files: FileExplorerDataSource
        let root: URL

        var body: some View {
            PanelTreeView(layout: store.drawn(sessionId, hiding: []), onResize: { _, _ in }, onFocus: { leaf in
                store.apply(.focus(leaf), to: sessionId, hiding: [])
            }) { leaf in
                switch leaf.active {
                case .agent: TerminalContainerView(session: session.agent)
                case .web: MacWebPreviewView(page: page)
                case .files: FileExplorerView(sessionId: sessionId, workingDirectory: root, dataSource: files)
                default: Color.clear
                }
            }
        }
    }

    /// A session with the agent's terminal, a page and Files in a window. A mouse-down sent to the
    /// window inside each panel, as the window server would, moves the saved focus to that panel,
    /// whichever view takes the click: the terminal and the page are AppKit views, which no
    /// SwiftUI gesture sees. A click on a divider leaves the focus where it was.
    func testAClickInAPanelGivesItTheSavedFocus() throws {
        try TestHostIsolation.require()
        let suite = "PanelFocusFollowsClicksTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = PanelLayoutStore(defaults: defaults)

        let config = SessionSnapshot(name: "Panels", workingDirectory: FileManager.default.temporaryDirectory, type: .agent)
        let client = EngineClient(configuration: FakeEngine().configuration())
        let session = MacPanelResources(info: config, agent: MacTerminal(
            client: client, engineSessionId: config.id.uuidString, slot: .agent))
        let page = try MacWebPage(url: XCTUnwrap(URL(string: "data:text/html,<p>page</p>")))
        defer { page.webView.stopLoading() }
        store.set(Self.threePanels, for: config.id)

        let hosting = NSHostingView(rootView: Harness(store: store, sessionId: config.id, session: session, page: page,
                                                      files: NoFiles(), root: FileManager.default.temporaryDirectory))
        hosting.frame = Self.bounds
        let window = NSWindow(contentRect: Self.bounds, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }
        settle(hosting)

        let layout = Self.threePanels
        let items = PanelPlacement.items(of: layout, in: Self.bounds)
        let agent = try XCTUnwrap(layout.leafID(containing: .agent))
        let web = try XCTUnwrap(layout.leafID(containing: .web))
        let files = try XCTUnwrap(layout.leafID(containing: .files))
        XCTAssertEqual(store.savedLayout(of: config.id).focus, files, "the last panel opened has the focus")

        // The clicks land in the panels' own views: the terminal and the page are AppKit views.
        func center(of leaf: PanelLeafID) throws -> CGPoint {
            let frame = try XCTUnwrap(Self.frame(of: leaf, in: items))
            return CGPoint(x: frame.midX, y: frame.midY)
        }
        XCTAssertTrue(try hitView(at: center(of: agent), in: hosting)?.isDescendant(of: session.agent.terminalView) == true,
                      "the click in the agent's panel goes to its terminal")
        XCTAssertTrue(try hitView(at: center(of: web), in: hosting)?.isDescendant(of: page.webView) == true,
                      "the click in the page's panel goes to the page")

        for (leaf, name) in [(agent, "the agent's terminal"), (web, "the page"), (files, "Files"), (agent, "the terminal again")] {
            try click(at: center(of: leaf), in: hosting)
            settle(hosting)
            XCTAssertEqual(store.savedLayout(of: config.id).focus, leaf, "a click in \(name) gives it the focus")
        }
        XCTAssertEqual(PanelLayout.decoded(from: try XCTUnwrap(
            (defaults.dictionary(forKey: PanelLayoutStore.defaultsKey) as? [String: Data])?[config.id.uuidString]))?.focus,
            agent, "the focus is written with the session's layout")

        // A click on a divider grabs it: the focus stays.
        let divider = try XCTUnwrap(items.compactMap { item -> CGRect? in
            if case .divider(let divider) = item { return divider.frame }
            return nil
        }.first)
        try click(at: CGPoint(x: divider.midX, y: divider.midY), in: hosting)
        settle(hosting)
        XCTAssertEqual(store.savedLayout(of: config.id).focus, agent, "a click on a divider moves no focus")

        // The layout is the same, only the focus moved.
        var expected = Self.threePanels
        expected.moveFocus(to: agent)
        XCTAssertEqual(store.savedLayout(of: config.id), expected)
    }

    // MARK: - Helpers

    private static func frame(of leaf: PanelLeafID, in items: [PanelPlacement]) -> CGRect? {
        for item in items {
            if case .leaf(let drawn, let frame) = item, drawn.id == leaf { return frame }
        }
        return nil
    }

    private func settle(_ hosting: NSView) {
        for _ in 0..<10 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
            hosting.layoutSubtreeIfNeeded()
        }
    }

    /// The view a click at `point` (in the panels' space) goes to.
    private func hitView(at point: CGPoint, in hosting: NSView) throws -> NSView? {
        let window = try XCTUnwrap(hosting.window)
        let inWindow = hosting.convert(point, to: nil)
        let frameView = try XCTUnwrap(window.contentView?.superview ?? window.contentView)
        return window.contentView?.hitTest(frameView.convert(inWindow, from: nil))
    }

    /// A mouse-down and its mouse-up at `point` (in the panels' space), posted to the app's event
    /// queue and dispatched as the app's run loop does, so they pass the local event monitors.
    private func click(at point: CGPoint, in hosting: NSView) throws {
        let window = try XCTUnwrap(hosting.window)
        let location = hosting.convert(point, to: nil)
        for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            let event = try XCTUnwrap(NSEvent.mouseEvent(
                with: type, location: location, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1))
            NSApp.postEvent(event, atStart: false)
        }
        let deadline = Date().addingTimeInterval(1)
        var dispatched = 0
        while dispatched < 2, Date() < deadline,
              let event = NSApp.nextEvent(matching: [.leftMouseDown, .leftMouseUp], until: Date().addingTimeInterval(0.1),
                                          inMode: .default, dequeue: true) {
            NSApp.sendEvent(event)
            dispatched += 1
        }
        XCTAssertEqual(dispatched, 2, "the click was dispatched")
    }
}

/// An empty folder.
private final class NoFiles: FileExplorerDataSource {
    func children(of directory: URL, depth: Int) async -> [FileExplorerNode] { [] }
    func readFile(at url: URL) async -> FileReadOutcome { .directory }
    func writeFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome { .saved() }
    func gitStatus(workingDirectory: URL, invalidate: Bool) async -> [URL: KoeCode.GitFileStatus]? { [:] }
    func watchChanges(workingDirectory: URL, onChange: @escaping @MainActor ([URL]) -> Void) -> FileExplorerWatchToken? {
        nil
    }
}
