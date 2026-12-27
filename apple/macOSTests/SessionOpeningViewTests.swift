// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// Opening a session in the app's whole window while its engine has not answered yet which view this
/// device shows it in (`session.open_view`): neither its chat nor its terminal is drawn until it does.
@MainActor
final class SessionOpeningViewTests: XCTestCase {
    private static let device = "app:mac_app"
    private static let shown = DemoContent.Ids.recipes
    private static let opened = DemoContent.Ids.recipesApi
    private static let said = "What the agent said in the chat"

    private var engine: FakeEngine!
    private var rig: AppWindowRig!
    private var window: NSWindow!
    private var restoreStore: (() -> Void)?

    private var appState: AppState { rig.services.appState }

    override func setUp() async throws {
        try await super.setUp()
        try TestHostIsolation.require()
        restoreStore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
    }

    override func tearDown() async throws {
        window?.contentViewController = nil
        window = nil
        rig = nil
        engine = nil
        AccessibilityProbe.setAssistiveAppAttached(false)
        restoreStore?()
        try await super.tearDown()
    }

    private nonisolated static func session(_ id: UUID, order: Int64, openOn: String?) -> KoeWire.Session {
        KoeWire.Session(id: id.uuidString.lowercased(), rev: 1, name: "session \(order)", kind: .agent,
                          path: "~/p", fullPath: "/tmp/p", sortOrder: order, isOrchestrator: false,
                          agentSessionID: "agent-\(order)", status: .running, activity: .idle,
                          activeSubagentIDs: [], holdingPeerMessage: false, agentTerminalOpenOn: openOn)
    }

    /// The window on a session whose terminal is the Mac's, with another one nobody has opened, on
    /// an engine that leaves every `session.open_view` unanswered.
    private func openWindow(navigation: AppNavigationModel = AppNavigationModel(layout: .wide)) async throws {
        let engine = FakeEngine()
        self.engine = engine
        var welcome = FakeEngine.makeWelcome()
        welcome.terminalDevice = Self.device
        engine.welcome = welcome
        let sessions = [Self.session(Self.shown, order: 0, openOn: Self.device), Self.session(Self.opened, order: 1, openOn: nil)]
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: sessions))
            case RPCMethods.SessionOpenView.name:
                return nil
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        let client = EngineClient(configuration: engine.configuration(rpcTimeout: .seconds(30)))
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        addTeardownBlock { await client.disconnect() }
        rig = try AppWindowRig()
        let manager = rig.services.openPanels
        // The engine's sessions alone, launched from its list.
        manager.unmountAll()
        manager.engineHost = EngineSessionHost { client }
        try await waitUntil(5, "the engine's sessions run in the app") {
            Set(manager.mounted.map(\.id)) == [Self.shown, Self.opened]
        }
        appState.updateSession(Self.opened) { $0.messages.append(ChatMessage(text: Self.said, isUser: false, timestamp: Date())) }
        manager.selection.activeSessionId = Self.shown
        window = AppWindowRig.layOutWindow(rig.window(navigation: navigation), size: CGSize(width: 1280, height: 800), appearance: .darkAqua)
        XCTAssertTrue(drawsTerminal(of: Self.shown), "the session on screen shows its terminal")
    }

    private func click(_ view: NSView) throws {
        let target = try XCTUnwrap(view.window)
        let location = view.convert(NSPoint(x: view.bounds.midX, y: view.bounds.midY), to: nil)
        for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            NSApp.postEvent(try XCTUnwrap(NSEvent.mouseEvent(
                with: type, location: location, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: target.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)), atStart: false)
        }
        let down = try XCTUnwrap(NSApp.nextEvent(matching: .leftMouseDown, until: .distantPast,
                                                inMode: .default, dequeue: true))
        NSApp.sendEvent(down)
    }

    private struct CloseButton: View {
        let panels: MacOpenPanels
        let current: MacPanelResources

        var body: some View {
            if panels.activeSession === current {
                Button(L10n.closeSession) { panels.closeSession(current) }
                    .frame(width: 180, height: 48)
            }
        }
    }

    func testClosingFromAButtonRemovesItsPanelAndSelectsTheNextOne() async throws {
        try await openWindow()
        window.makeKeyAndOrderFront(nil)
        defer { window.orderOut(nil) }
        let panels = rig.services.openPanels
        let current = try XCTUnwrap(panels.activeSession)
        let button = NSHostingView(rootView: CloseButton(panels: panels, current: current))
        let menu = NSPanel(contentRect: NSRect(x: 0, y: 0, width: 180, height: 48),
                           styleMask: [.titled], backing: .buffered, defer: false)
        menu.contentView = button
        menu.center()
        window.addChildWindow(menu, ordered: .above)
        menu.makeKeyAndOrderFront(nil)
        defer {
            window.removeChildWindow(menu)
            menu.orderOut(nil)
        }
        try await settle()
        try click(button)
        try await waitUntil(5, "the next session selected") {
            panels.activeSession?.id == Self.opened && self.appState.sessions[Self.shown] == nil
        }
        XCTAssertEqual(panels.mounted.map(\.id), [Self.opened])
    }

    func testClickingTheOpenSessionReturnsTheKeyboardFromTheSidebar() async throws {
        UserDefaults.standard.set(SharedSessionListFilter.active.rawValue, forKey: "sessionListFilter")
        try await openWindow()
        window.makeKeyAndOrderFront(nil)
        defer { window.orderOut(nil) }
        func findRow(_ view: NSView) -> NSTableRowView? {
            if let row = view as? NSTableRowView, AccessibilityProbe.contains(text: "session 0", in: row) { return row }
            return view.subviews.lazy.compactMap(findRow).first
        }
        let row = try XCTUnwrap(findRow(window.contentView!))
        try await settle()
        window.makeFirstResponder(nil)
        try click(row)
        try await settle()
        XCTAssertTrue(window.firstResponder === rig.services.openPanels.activeSession?.agent.terminalView,
                      "keyboard in \(String(describing: window.firstResponder)), row selected \(row.isSelected)")
        XCTAssertTrue(openViews().isEmpty)
    }

    func testReturningToTheSameSessionRestoresTheKeyboard() async throws {
        let navigation = AppNavigationModel(layout: .wide)
        try await openWindow(navigation: navigation)
        window.identifier = NSUserInterfaceItemIdentifier(KoeCodeApp.mainWindowID)
        window.makeKeyAndOrderFront(nil)
        defer { window.orderOut(nil) }
        let terminal = try XCTUnwrap(rig.services.openPanels.activeSession?.agent.terminalView)
        navigation.stack.open()
        try await settle()
        window.makeFirstResponder(nil)
        navigation.stack.close()
        try await settle()
        XCTAssertTrue(window.firstResponder === terminal, "back from Settings")

        window.makeFirstResponder(nil)
        let sheet = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 300, height: 100),
                             styleMask: [.titled], backing: .buffered, defer: false)
        let name = NSTextField(frame: sheet.contentView!.bounds)
        sheet.contentView!.addSubview(name)
        window.beginSheet(sheet, completionHandler: nil)
        sheet.makeFirstResponder(name)
        try await settle()
        XCTAssertTrue(sheet.firstResponder === name.currentEditor())
        window.endSheet(sheet)
        try await settle()
        XCTAssertTrue(window.firstResponder === terminal, "after editing the session name")

        // Home removes the session subtree. Bring back the same native terminal.
        let manager = rig.services.openPanels
        let sessions = manager.mounted
        manager.unmountAll()
        navigation.stack.select(.home)
        try await settle()
        XCTAssertNil(terminal.window)
        for panel in sessions { manager.mount(panel) }
        navigation.stack.select(.session(Self.shown))
        try await settle()
        XCTAssertTrue(window.firstResponder === terminal, "returning from Home")
    }

    private func drawsTerminal(of id: UUID) -> Bool {
        rig.services.openPanels.mounted.first { $0.id == id }?.agent.terminalView.window === window
    }

    private var drawsChat: Bool {
        window.contentView.map { AccessibilityProbe.contains(text: Self.said, in: $0) } ?? false
    }

    private func openViews() -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.SessionOpenView.name { return rpc }
            return nil
        }
    }

    /// The user opens the session nobody had; returns the call the engine holds.
    private func open() async throws -> RPC {
        rig.services.openPanels.selection.activeSessionId = Self.opened
        try await waitUntil(3, "session.open_view") { !openViews().isEmpty }
        try await settle()
        return openViews()[0]
    }

    private var transport: EngineTransportDouble { engine.transports.last! }

    private func settle() async throws {
        try await Task.sleep(for: .milliseconds(300))
    }

    func testNeitherViewIsDrawnUntilTheEngineGivesTheTerminal() async throws {
        try await openWindow()
        let call = try await open()
        XCTAssertFalse(drawsChat, "the chat flashes before the terminal")
        XCTAssertFalse(drawsTerminal(of: Self.opened), "nor the terminal, which may not be the Mac's")

        // The answer comes before the session's own change is read: the terminal, and no chat meanwhile.
        transport.deliver(Frame(RPCResult(id: call.id, RPCMethods.SessionOpenView.self,
                                          result: SessionOpenViewResult(view: .terminal))))
        try await settle()
        XCTAssertFalse(drawsChat, "the chat flashes between the answer and the session's change")
        XCTAssertTrue(drawsTerminal(of: Self.opened))

        transport.deliver(Frame(SessionPatch(sessionID: Self.opened.uuidString.lowercased(), rev: 2,
                                             changes: SessionChanges(agentTerminalOpenOn: Self.device)), seq: 1))
        try await settle()
        XCTAssertTrue(drawsTerminal(of: Self.opened))

        // Settled: from here on the engine's word alone decides.
        transport.deliver(Frame(SessionPatch(sessionID: Self.opened.uuidString.lowercased(), rev: 3,
                                             changes: SessionChanges(agentTerminalOpenOn: "phone")), seq: 2))
        try await waitUntil(3, "another device took it: its chat") { drawsChat }
    }

    func testTheChatIsDrawnWhenTheEngineSaysTheChat() async throws {
        try await openWindow()
        let call = try await open()
        XCTAssertFalse(drawsChat)
        transport.deliver(Frame(RPCResult(id: call.id, RPCMethods.SessionOpenView.self,
                                          result: SessionOpenViewResult(view: .chat))))
        try await waitUntil(3, "the chat") { drawsChat }
        XCTAssertFalse(drawsTerminal(of: Self.opened))
    }

    /// A connection that goes is an answer too: what the engine last said, the chat of a session
    /// whose terminal is nobody's.
    func testAConnectionThatGoesEndsTheWait() async throws {
        try await openWindow()
        _ = try await open()
        XCTAssertFalse(drawsChat)
        transport.cut()
        try await waitUntil(3, "the chat") { drawsChat }
    }
}
