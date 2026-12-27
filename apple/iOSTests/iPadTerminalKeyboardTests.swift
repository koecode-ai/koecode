// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import GameController
import SwiftUI
import UIKit
import XCTest
@testable import iOS

/// The iPad's window with a terminal on screen and the on-screen keyboard up: one rule for every
/// tab. The session's foot (the project bar and the chat bar) rises with the keyboard, and the
/// panels share what is left above it: a terminal does not discount the keyboard by itself.
///
/// The whole window (`iPadContentView`) over the demo's sessions and the system's own keyboard, in
/// a window at least as wide as an iPad, so it runs on the iPhone's simulator too.
@MainActor
final class iPadTerminalKeyboardTests: XCTestCase {
    /// Kept to the end of the process, as the app keeps its own (`ScreenshotDemoStorageTests.kept`).
    private static var kept: [Any] = []
    private var window: UIWindow!

    override func tearDown() async throws {
        window?.endEditing(true)
        window?.isHidden = true
        window = nil
    }

    func testRestoringShellAboveAgentWithHardwareKeyboard() async throws {
        let keyboard = HardwareKeyboard.shared
        let connected = keyboard.isConnected
        defer { keyboard.center.post(name: connected ? .GCKeyboardDidConnect : .GCKeyboardDidDisconnect, object: nil) }
        keyboard.center.post(name: .GCKeyboardDidConnect, object: nil)
        try await show([.agent, .shell], edge: .top)
        let terminals = views(RendererAwareTerminalView.self).sorted { frame(of: $0).minY < frame(of: $1).minY }
        XCTAssertEqual(terminals.count, 2)
        XCTAssertTrue(try XCTUnwrap(terminals.first).isFirstResponder)
        XCTAssertFalse(try XCTUnwrap(terminals.last).isFirstResponder)
    }

    func testSplittingToShellHandsItTheHardwareKeyboard() async throws {
        let keyboard = HardwareKeyboard.shared
        let connected = keyboard.isConnected
        defer { keyboard.center.post(name: connected ? .GCKeyboardDidConnect : .GCKeyboardDidDisconnect, object: nil) }
        keyboard.center.post(name: .GCKeyboardDidConnect, object: nil)
        let panels = try await show([.agent])
        let agent = try terminal()
        XCTAssertTrue(agent.isFirstResponder)
        panels.apply(.split(.shell, edge: .right), to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        let shell = try XCTUnwrap(views(RendererAwareTerminalView.self).first { $0 !== agent })
        XCTAssertTrue(shell.isFirstResponder)

        panels.apply(.show(.agent), to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        XCTAssertTrue(agent.isFirstResponder)
        panels.apply(.show(.shell), to: DemoContent.Ids.recipes, hiding: [])
        try await settled()
        XCTAssertTrue(agent.isFirstResponder, "automatic navigation leaves the keyboard alone")
        panels.apply(.show(.shell), to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        XCTAssertTrue(shell.isFirstResponder, "pressing the selected tab returns the keyboard")
        panels.apply(.moveFocus(.left), to: DemoContent.Ids.recipes, hiding: [], source: .shortcut)
        try await settled()
        XCTAssertTrue(agent.isFirstResponder)
        panels.apply(.drop(.shell, on: .root(.left)), to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        XCTAssertTrue(shell.isFirstResponder, "the terminal that moved is still mounted")
        panels.apply(.closeFocusedPanel, to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        XCTAssertTrue(agent.isFirstResponder)

        keyboard.center.post(name: .GCKeyboardDidDisconnect, object: nil)
        agent.resignFirstResponder()
        panels.apply(.split(.shell, edge: .right), to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        XCTAssertFalse(views(RendererAwareTerminalView.self).contains { $0.isFirstResponder })
        panels.apply(.closeFocusedPanel, to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        XCTAssertFalse(agent.isFirstResponder)
        panels.apply(.drop(.shell, on: .root(.right)), to: DemoContent.Ids.recipes, hiding: [], source: .user)
        try await settled()
        XCTAssertEqual(views(RendererAwareTerminalView.self).count, 2)
        XCTAssertFalse(views(RendererAwareTerminalView.self).contains { $0.isFirstResponder })
    }

    func testUnderAShellTheFootRisesAndTheTerminalTakesWhatIsLeft() async throws {
        try await show([.shell])
        try await checkKeyboard(share: 1)
    }

    func testTheAgentsTerminalIsNoDifferent() async throws {
        try await show([.agent])
        try await checkKeyboard(share: 1, hasField: false)
    }

    func testATerminalOverAnotherPanelGivesUpOnlyItsHalf() async throws {
        try await show([.shell, .tasks], edge: .bottom)
        try await checkKeyboard(share: 0.5)
    }

    func testATerminalUnderAnotherPanelGivesUpOnlyItsHalf() async throws {
        try await show([.tasks, .shell], edge: .bottom)
        try await checkKeyboard(share: 0.5)
    }

    func testATerminalBesideAnotherPanelTakesWhatIsLeft() async throws {
        try await show([.tasks, .shell], edge: .right)
        try await checkKeyboard(share: 1)
    }

    /// The keyboard comes up over the terminal and goes. `share` is the part of the keyboard's height the
    /// terminal's panel gives up; `hasField`, whether the chat bar shows its field (not over the agent's terminal).
    private func checkKeyboard(share: CGFloat, hasField: Bool = true) async throws {
        let terminal = try terminal()
        // The agent's takes the keyboard on coming on screen where the simulator says it has a hardware one.
        if terminal.isFirstResponder {
            try await waitForKeyboard(UIResponder.keyboardDidHideNotification) { terminal.resignFirstResponder() }
        }
        let before = frame(of: terminal)
        var heights: [CGFloat] = []
        let observation = terminal.observe(\.frame) { view, _ in
            MainActor.assumeIsolated {
                if heights.last != view.frame.height { heights.append(view.frame.height) }
            }
        }
        defer { observation.invalidate() }

        let keyboard = try await waitForKeyboard(UIResponder.keyboardDidShowNotification) { terminal.becomeFirstResponder() }
        let covered = window.frame.maxY - keyboard.minY
        XCTAssertGreaterThan(covered, 100, "the on-screen keyboard is up")
        let after = frame(of: terminal)
        XCTAssertEqual(before.height - after.height, covered * share, accuracy: 1)
        XCTAssertLessThanOrEqual(after.maxY, keyboard.minY)
        XCTAssertEqual(after.width, before.width)
        let field = views(ChatBarTextView.FieldTextView.self).first
        XCTAssertEqual(field != nil, hasField)
        if let field {
            XCTAssertLessThanOrEqual(frame(of: field).maxY, keyboard.minY, "the chat bar is under the keyboard")
            XCTAssertGreaterThanOrEqual(frame(of: field).minY, after.maxY, "the chat bar is under the panels")
        }
        XCTAssertTrue(terminal.isFirstResponder)
        // Once, at its final size: each size is a redraw of the program on the engine.
        XCTAssertEqual(heights.count, 1, "the terminal went through \(heights)")

        try await waitForKeyboard(UIResponder.keyboardDidHideNotification) { terminal.resignFirstResponder() }
        XCTAssertEqual(frame(of: terminal), before)
        XCTAssertEqual(heights.count, 2, "the terminal went through \(heights)")
    }

    // MARK: - Helpers

    /// The iPad's window on the demo's open session, with `tabs` in panels along `edge` and every terminal of
    /// the session this device's.
    @discardableResult
    private func show(_ tabs: [SessionTab], edge: PanelEdge = .right) async throws -> PanelLayoutStore {
        let app = AppServices()
        Self.kept.append(app)
        let services = app.ios, state = services.appState, session = DemoContent.Ids.recipes
        DemoContent.fill(state, recipesWorking: false)
        state.activeSessionId = session
        state.observedSession(for: session).chooseAgentTerminal(tabs.contains(.agent))
        var layout = PanelLayout.agentAlone
        layout.join(tabs[0], into: layout.focus)
        for tab in tabs.dropFirst() { layout.split(tab, beside: layout.focus, edge: edge) }
        services.panelLayouts.set(layout, for: session)

        let identity = try ScreenshotDemo.makeCertificateService().identityCreatingIfAbsent(commonName: "KoeCode test", hasPairings: false)
        let host = HostConnection(configuration: .init(primary: EngineTCPEndpoint(host: "127.0.0.1", port: 1),
                                                       identity: EngineDeviceIdentity(identity), trust: .pinned(Data()),
                                                       client: HostConnection.deviceClientInfo()),
                                  appState: state)
        host.showsConnectedForScreenshots = true
        Self.kept.append(host)

        let root = iPadContentView()
            .environment(host).environment(host.projectData).environment(host.fileExplorers)
            .environment(host.gitDiffs).environment(host.autonomyLog)
            .environment(app.shared).environment(app.shared.ttsService).environment(app.shared.voiceManager)
            .environment(app.shared.chatEventHandler).environment(app.shared.feedbackSounds)
            .environment(app.shared.certificateService).environment(app.shared.macBrowser)
            .environment(CloudSettingsService.shared)
            .environment(services).environment(services.macRegistry).environment(services.pairingFlow)
            .environment(state).environment(services.actionDispatcher)
            .environment(services.liveActivityManager).environment(services.annotationService)
            .environment(services.liveVideoSourceManager).environment(services.network)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let controller = UIHostingController(rootView: root)
        controller.traitOverrides.horizontalSizeClass = .regular
        window = UIWindow(windowScene: scene)
        let screen = scene.screen.bounds
        window.frame = CGRect(x: 0, y: 0, width: max(834, screen.width), height: screen.height)
        window.rootViewController = controller
        window.makeKeyAndVisible()
        try await settled()
        return services.panelLayouts
    }

    /// Does `action` and waits for the keyboard's `notification` and the layout after it. Returns the
    /// keyboard's frame on the screen.
    @discardableResult
    private func waitForKeyboard(_ notification: Notification.Name, after action: () -> Bool) async throws -> CGRect {
        var frame = CGRect.null
        let done = expectation(forNotification: notification, object: nil) { note in
            frame = note.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect ?? .null
            return true
        }
        XCTAssertTrue(action())
        await fulfillment(of: [done], timeout: 10)
        try await settled()
        return frame
    }

    /// The terminal is on screen and its frame has stopped changing.
    private func settled() async throws {
        var last = CGRect.null, still = 0
        for _ in 0..<200 where still < 10 {
            try await Task.sleep(for: .milliseconds(50))
            let now = views(RendererAwareTerminalView.self).first.map(frame(of:)) ?? .null
            still = now == last && !now.isNull ? still + 1 : 0
            last = now
        }
        XCTAssertGreaterThanOrEqual(still, 10, "no terminal on screen, or it never stopped moving")
    }

    private func terminal() throws -> RendererAwareTerminalView {
        try XCTUnwrap(views(RendererAwareTerminalView.self).first, "a terminal on screen")
    }

    private func frame(of view: UIView) -> CGRect { view.convert(view.bounds, to: nil) }

    private func views<V: UIView>(_ type: V.Type) -> [V] {
        func all(_ view: UIView) -> [V] { (view as? V).map { [$0] } ?? view.subviews.flatMap(all) }
        return all(window)
    }
}
