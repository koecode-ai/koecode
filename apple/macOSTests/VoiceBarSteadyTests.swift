// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import WebKit
import XCTest
@testable import KoeCode

/// The ready tone as long as the app's, without sound.
@MainActor
private final class SilentReadyTone: FeedbackSounds {
    var length = 0.35
    override func playReadyTone(completion: @escaping () -> Void) {
        DispatchQueue.main.asyncAfter(deadline: .now() + length, execute: completion)
    }
}

/// The voice controls at the window's foot stay where they are when the window goes from one session to
/// another, with whatever each one shows above them: looked at in every frame the window draws, off screen.
@MainActor
final class VoiceBarSteadyTests: XCTestCase {
    private var rig: AppWindowRig!
    private var window: NSWindow!
    private var voice: FakeVoice!
    private var services: QuietVoiceServices!
    private var tts: SharedTTSService!
    private var sounds: SilentReadyTone!
    private var restore: [() -> Void] = []
    private var size = CGSize(width: 1280, height: 800)

    private let web = DemoContent.Ids.recipes
    private let koe = DemoContent.Ids.koe
    private let terminals = [("Koe", DemoContent.Ids.koe), ("shop", DemoContent.Ids.shop), ("travel", DemoContent.Ids.travel)]

    override func setUp() async throws {
        try await super.setUp()
        try TestHostIsolation.require()
        restore.append(AppWindowRig.cleanStore())
        RendererAwareTerminalView.drawsWithMetal = false
        restore.append { RendererAwareTerminalView.drawsWithMetal = true }

        AccessibilityProbe.setAssistiveAppAttached(true)
        restore.append { AccessibilityProbe.setAssistiveAppAttached(false) }
        rig = try AppWindowRig()
        voice = FakeVoice()
        tts = SharedTTSService(provider: voice)
        sounds = SilentReadyTone()
        services = QuietVoiceServices(audioCapture: SharedAudioCapture(), asrService: SharedASRService(), ttsService: tts,
                                      headphoneService: HeadphoneControlService(), feedbackSounds: sounds!)
        tts.audioCapture = voice
        rig.services.actionDispatcher.configureFSMServices(voiceManager: services, ttsService: tts, feedbackSounds: sounds!)
        for id in [web] + terminals.map(\.1) { terminal(id) }
        // The agent's page beside its terminal.
        let blank = try XCTUnwrap(URL(string: "about:blank"))
        rig.services.webPages.show(blank, for: web).webView.loadHTMLString("<body style='background:#446'>web</body>", baseURL: nil)
        var layout = PanelLayout.agentAlone
        layout.split(.web, beside: 1, edge: .right)
        rig.services.openPanels.actions.panelLayouts.set(layout, for: web)
    }

    override func tearDown() async throws {
        // Ordered out, or it stays a visible window of the test host for the rest of the run.
        window?.orderOut(nil)
        window?.contentViewController = nil
        window = nil
        tts?.stop()
        rig?.services.webPages.close(web)
        restore.reversed().forEach { $0() }
        rig = nil
        try await super.tearDown()
    }

    /// The session with its agent's terminal on screen, as the Terminal button leaves it.
    private func terminal(_ id: UUID) {
        rig.services.appState.updateSession(id) {
            $0.agentProvider = "claude_code"
            $0.agentCapabilities = nil
            $0.terminalDevice = "app:mac_app"
            $0.agentTerminalOpenOn = "app:mac_app"
            $0.isProcessing = false
            $0.isSessionReady = true
            $0.isWaitingPermission = false
        }
    }

    /// The window on `session`, voice off.
    private func show(_ session: UUID) {
        rig.services.openPanels.selection.activeSessionId = session
        window = AppWindowRig.layOutWindow(rig.window(), size: size, appearance: .darkAqua)
        // Beyond every screen and never active or key (as the view captures): nobody sees it, and the
        // window server composes every frame of it.
        window.setFrameOrigin(CGPoint(x: (NSScreen.screens.map(\.frame.maxX).max() ?? 0) + 2000, y: 0))
        window.orderBack(nil)
    }

    private func open(on session: UUID) async throws {
        show(session)
        rig.services.actionDispatcher.dispatch(.startVoiceMode)
        try await Task.sleep(for: .milliseconds(900))
        XCTAssertTrue(rig.services.appState.isVoiceReady, "\(rig.services.appState.voiceFSMState)")
        XCTAssertNotNil(controls(), "«Finalizar» on screen")
    }

    // MARK: What a frame shows

    /// «Finalizar» as it is laid out, from the window's bottom: where voice's controls are. Nil when the
    /// bar does not have them.
    private struct Place: Equatable, CustomStringConvertible {
        let bottom: Int
        let height: Int
        var description: String { "\(bottom)+\(height)" }
    }

    private func controls() -> Place? {
        guard let view = window.contentView,
              let button = AccessibilityProbe.element(named: L10n.finishVoiceMode, in: view) else { return nil }
        let frame = button.accessibilityFrame()
        return Place(bottom: Int(frame.minY - window.frame.minY), height: Int(frame.height))
    }

    /// The bar's height as drawn: from the window's bottom to the line on top of it, in the margin right
    /// of its controls.
    private func barHeight() -> Int? {
        guard let view = window.contentView else { return nil }
        let height: CGFloat = 300
        let rect = NSRect(x: view.bounds.maxX - 8, y: view.isFlipped ? view.bounds.maxY - height : 0, width: 8, height: height)
        guard let rep = view.bitmapImageRepForCachingDisplay(in: rect) else { return nil }
        view.cacheDisplay(in: rect, to: rep)
        let scale = rep.pixelsHigh / Int(height)
        func color(_ row: Int) -> NSColor? { rep.colorAt(x: rep.pixelsWide / 2, y: rep.pixelsHigh - 1 - row)?.usingColorSpace(.deviceRGB) }
        guard let base = color(2) else { return nil }
        for row in 3..<rep.pixelsHigh {
            guard let c = color(row) else { continue }
            let difference = abs(c.redComponent - base.redComponent) + abs(c.greenComponent - base.greenComponent)
                + abs(c.blueComponent - base.blueComponent)
            if difference > 0.03 { return row / scale }
        }
        return nil
    }

    private struct Frame {
        let time: Double
        let controls: Place?
        let barHeight: Int?
        let state: VoiceConversationState
        /// What the bar takes as voice starting: the voice button's spinner instead of voice's controls.
        let starting: Bool
    }

    /// What every frame the window commits shows while `act` takes effect: looked at after each turn of the
    /// main run loop, when SwiftUI has laid out and drawn.
    private func frames(for time: Double = 1.2, _ act: () -> Void) async throws -> [Frame] {
        let start = Date()
        var seen: [Frame] = []
        let observer = CFRunLoopObserverCreateWithHandler(nil, CFRunLoopActivity.beforeWaiting.rawValue, true, 3_000_000) { _, _ in
            MainActor.assumeIsolated {
                seen.append(Frame(time: Date().timeIntervalSince(start), controls: self.controls(), barHeight: self.barHeight(),
                                  state: self.rig.services.appState.voiceFSMState,
                                  starting: self.rig.services.appState.isVoiceInitializing))
            }
        }
        CFRunLoopAddObserver(CFRunLoopGetMain(), observer, .commonModes)
        defer { CFRunLoopRemoveObserver(CFRunLoopGetMain(), observer, .commonModes) }
        act()
        while Date().timeIntervalSince(start) < time { try await Task.sleep(for: .milliseconds(4)) }
        return seen
    }

    /// Goes to `session`: in no frame the controls leave their place nor the bar changes its height.
    private func go(_ what: String, to session: UUID, line: UInt = #line) async throws {
        let place = try XCTUnwrap(controls(), line: line), height = try XCTUnwrap(barHeight(), line: line)
        let seen = try await frames { rig.services.openPanels.selection.activeSessionId = session }
        var last = ""
        for frame in seen {
            let now = "controls \(frame.controls?.description ?? "none"), bar \(frame.barHeight ?? -1), voice \(frame.state)"
            if now != last { print("BAR \(what) \(Int(frame.time * 1000)) ms: \(now)") }
            last = now
        }
        let moved = seen.filter { $0.controls != place || $0.barHeight != height }
        XCTAssertTrue(moved.isEmpty, """
        \(what): from controls \(place) and bar \(height), \(moved.count) of \(seen.count) frames differ, \
        the first at \(Int((moved.first?.time ?? 0) * 1000)) ms: controls \(moved.first?.controls?.description ?? "none"), \
        bar \(moved.first?.barHeight ?? -1), voice \(moved.first.map { "\($0.state)" } ?? "")
        """, line: line)
    }

    private func layout(_ layout: PanelLayout, of session: UUID) { rig.services.openPanels.actions.panelLayouts.set(layout, for: session) }

    // MARK: Going to a session voice was never in

    /// The report: from a session with its page open to others on their terminal, voice on.
    func testFromAPageToTerminalsVoiceWasNeverIn() async throws {
        try await open(on: web)
        for (name, id) in terminals {
            try await go("page to \(name)", to: id)
            rig.services.openPanels.selection.activeSessionId = web
            try await Task.sleep(for: .milliseconds(300))
        }
    }

    /// The same to sessions on their chat, with a draft of several lines in their field.
    func testFromAPageToChatsWithALongDraftVoiceWasNeverIn() async throws {
        for (_, id) in terminals {
            rig.services.appState.updateSession(id) { $0.agentTerminalOpenOn = "ipad" }
            rig.services.chatDrafts.setDraft(Array(repeating: "una línea", count: 5).joined(separator: "\n"), for: id)
        }
        try await open(on: web)
        for (name, id) in terminals {
            try await go("page to \(name)'s chat", to: id)
            rig.services.openPanels.selection.activeSessionId = web
            try await Task.sleep(for: .milliseconds(300))
        }
    }

    func testVoiceChatKeepsTheDraftEditable() async throws {
        rig.services.appState.updateSession(koe) { $0.agentTerminalOpenOn = "ipad" }
        rig.services.chatDrafts.setDraft("Revisa este cambio", for: koe)
        try await open(on: koe)
        func containsDraft(_ view: NSView) -> Bool {
            if let text = view as? NSTextView, text.isEditable, text.string == "Revisa este cambio" { return true }
            return view.subviews.contains(where: containsDraft)
        }
        let view = try XCTUnwrap(window.contentView)
        XCTAssertTrue(containsDraft(view))
    }

    // MARK: Turning voice on

    func testVoiceHandoffSpinner() throws {
        show(web)
        let dispatcher = rig.services.actionDispatcher
        let state = rig.services.appState
        let adapter = try XCTUnwrap(dispatcher.voiceFSMAdapter)
        adapter.onHandoffRequest = { true }

        // The Mac toggles, the iPhone starts. Both must update the bar before
        // returning, without taking the audio until the other device releases it.
        dispatcher.dispatch(.toggleVoiceMode)
        XCTAssertTrue(state.isVoiceInitializing)
        XCTAssertEqual(state.voiceFSMState, .inactive)

        dispatcher.dispatch(.toggleVoiceMode)
        XCTAssertFalse(state.isVoiceInitializing)
        adapter.handoffResponseReceived()
        XCTAssertEqual(state.voiceFSMState, .inactive)

        dispatcher.dispatch(.startVoiceMode)
        XCTAssertTrue(state.isVoiceInitializing)
        XCTAssertEqual(state.voiceFSMState, .inactive)
        adapter.handoffResponseReceived()
        XCTAssertTrue(state.isVoiceInitializing)
        XCTAssertEqual(state.voiceFSMState, .initializing)

        dispatcher.dispatch(.stopVoiceMode)
        XCTAssertFalse(state.isVoiceInitializing)
    }

    /// Voice turned on by hand from off: while it starts, until its ready tone ends, the bar keeps the voice
    /// button with its spinner and no voice controls; then they come.
    func testTurningVoiceOnShowsTheSpinnerWhileItStarts() async throws {
        show(web)
        let seen = try await frames { rig.services.actionDispatcher.dispatch(.startVoiceMode) }
        let starting = seen.filter { $0.state == .initializing }
        XCTAssertFalse(starting.isEmpty, "voice goes through initializing")
        for frame in starting {
            XCTAssertTrue(frame.starting, "the spinner at \(Int(frame.time * 1000)) ms")
            XCTAssertNil(frame.controls, "no voice controls at \(Int(frame.time * 1000)) ms")
        }
        XCTAssertEqual(seen.last?.state, .listeningReady)
        XCTAssertNotNil(seen.last?.controls, "«Finalizar» once voice listens")
    }

    // MARK: Between sessions voice is already in

    private func between(_ what: String, line: UInt = #line) async throws {
        try await open(on: web)
        rig.services.openPanels.selection.activeSessionId = koe
        try await Task.sleep(for: .milliseconds(1000))
        try await go("\(what), to the page", to: web, line: line)
        try await go("\(what), to the terminal", to: koe, line: line)
    }

    func testBetweenAPageBesideTheTerminalAndATerminal() async throws { try await between("page beside") }

    func testBetweenAWholePageAndATerminal() async throws {
        var whole = PanelLayout.agentAlone
        whole.join(.web, into: 1)
        layout(whole, of: web)
        try await between("whole page")
    }

    func testBetweenAPageBesideTheChatAndATerminal() async throws {
        rig.services.appState.updateSession(web) { $0.agentTerminalOpenOn = "ipad" }
        try await between("page beside the chat")
    }

    func testBetweenAPageAndATerminalInASmallWindow() async throws {
        size = CGSize(width: 900, height: 420)
        try await between("small window")
    }

    func testBetweenAPageAndATerminalWithBothAgentsWorking() async throws {
        for id in [web, koe] {
            rig.services.appState.updateSession(id) { $0.isProcessing = true }
            rig.services.actionDispatcher.processEvent(.processingStarted(sessionId: id))
        }
        try await between("working")
    }
}
