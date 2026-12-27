// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import XCTest
@testable import KoeCode

/// The Mac's chat while answers arrive, scrolled as the Mac scrolls it: the trackpad, the wheel and
/// VoiceOver, which reports no scroll phase. `EndMeter` looks at every turn of the run loop.
@MainActor
final class ChatFollowTests: XCTestCase {
    /// The active session's chat over the plan's bar, as the app's window reads and stacks them.
    private struct Pane: View {
        let state: AppState

        var body: some View {
            if let id = state.activeSessionId {
                let observed = state.observedSession(for: id)
                VStack(spacing: 0) {
                    SharedChatView(messages: observed.messages, isThinking: observed.isThinking, sessionId: id)
                        .id(id)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    if let plan = observed.planBar { ThreadPlanBarView(bar: plan) }
                }
            }
        }
    }

    private var window: NSWindow!
    private var chat: NSScrollView!
    private var talk: ChatConversation!

    override func tearDown() async throws {
        window?.orderOut(nil)
        window?.contentView = nil
        window = nil
        chat = nil
        talk = nil
    }

    func testNoFrameLeavesTheEndWhileAnswersStream() async throws {
        for count in [2, 40] {
            try await show(ChatConversation.rows(count))
            let meter = EndMeter(chat)
            for turn in 0..<2 { try await talk.stream(turn) }
            meter.checkFollowed("from \(count) rows")
        }
    }

    /// The call ends at any moment of the gesture. NSScrollView goes on to where the gesture was going.
    func testATouchWhileAToolRunsKeepsFollowing() async throws {
        for device in Device.allCases {
            try await show(ChatConversation.rows(40))
            for delay in stride(from: 0, to: 100, by: 12) {
                let id = "\(device)\(delay)"
                talk.upsert(talk.tool(id, .execute, done: false))
                try await talk.pause(120)
                scroll(device, .began, by: 5)
                try await talk.pause(delay)
                talk.upsert(talk.tool(id, .execute, done: true))
                try await talk.pause(16)
                scroll(device, .ended, by: 5)
                try await talk.pause(250)
                XCTAssertEqual(EndMeter.distance(chat), 0, accuracy: 1, "\(device), the call ended after \(delay) ms")
            }
            let meter = EndMeter(chat)
            try await talk.write("answer")
            meter.checkFollowed("\(device)")
        }
    }

    func testBackAtTheEndWhileItGrowsIsFollowed() async throws {
        try await show(ChatConversation.longRows(12))
        scroll(.trackpad, .began, by: 5)
        for _ in 0..<10 {
            try await talk.pause(16)
            scroll(.trackpad, .changed, by: 60)
        }
        scroll(.trackpad, .ended, by: 0)
        try await talk.pause(150)
        XCTAssertGreaterThan(EndMeter.distance(chat), 300)
        scroll(.trackpad, .began, by: -5)
        while EndMeter.distance(chat) > 1 {
            scroll(.trackpad, .changed, by: -60)
            try await talk.pause(16)
        }
        talk.upsert(ChatMessage(id: "block", text: ChatConversation.markdown, type: .assistant))
        try await talk.pause(60)
        scroll(.trackpad, .ended, by: 0)
        try await talk.pause(150)
        let meter = EndMeter(chat)
        try await talk.write("answer")
        meter.checkFollowed("the block arrived under the fingers")
    }

    func testVoiceOverLeavesTheEndAndComesBack() async throws {
        try await show(ChatConversation.longRows(16))
        let scroller = try XCTUnwrap(chat.verticalScroller)
        scroller.setAccessibilityValue(NSNumber(value: 0.5))
        try await talk.pause(400)
        let reading = chat.contentView.bounds.minY
        XCTAssertGreaterThan(EndMeter.distance(chat), chat.contentView.bounds.height)
        try await talk.write("answer")
        XCTAssertEqual(chat.contentView.bounds.minY, reading, accuracy: 1, "reading")
        scroller.setAccessibilityValue(NSNumber(value: 1))
        try await talk.pause(400)
        XCTAssertEqual(EndMeter.distance(chat), 0, accuracy: 1)
        let meter = EndMeter(chat)
        try await talk.write("next")
        meter.checkFollowed("back at the end")
    }

    /// A short thread sits at the bottom: the space over it becomes content, so the row opens downwards.
    func testOpeningAToolInAShortChatKeepsItsHeaderInPlace() async throws {
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        try await show(ChatConversation.rows(2))
        talk.upsert(talk.tool("test", .execute, done: true))
        try await talk.pause(300)
        func header() throws -> AnyObject {
            try XCTUnwrap(AccessibilityProbe.button(containing: "npm test", in: XCTUnwrap(window.contentView)))
        }
        // It fails, so it starts open.
        XCTAssertTrue(try header().accessibilityPerformPress?() ?? false)
        try await talk.pause(300)
        let closed = try header().accessibilityFrame?().maxY ?? 0
        for state in ["open", "closed"] {
            XCTAssertTrue(try header().accessibilityPerformPress?() ?? false)
            try await talk.pause(300)
            XCTAssertEqual(try header().accessibilityFrame?().maxY ?? 0, closed, accuracy: 1, state)
        }
        let meter = EndMeter(chat)
        try await talk.write("answer")
        meter.checkFollowed("closed, the end is on screen")
    }

    // MARK: - The hand

    private enum Device: CaseIterable { case wheel, trackpad }

    /// A gesture's event, `by` points up. A wheel has no phases: each event is a gesture.
    private func scroll(_ device: Device, _ phase: CGScrollPhase, by points: Int32) {
        guard device == .trackpad || phase == .began,
              let event = CGEvent(scrollWheelEvent2Source: nil, units: device == .wheel ? .line : .pixel, wheelCount: 1,
                                  wheel1: device == .wheel ? points.signum() : points, wheel2: 0, wheel3: 0) else { return }
        if device == .trackpad {
            event.setIntegerValueField(.scrollWheelEventScrollPhase, value: Int64(phase.rawValue))
        }
        NSEvent(cgEvent: event).map(chat.scrollWheel)
    }

    // MARK: - The screen

    /// A working session's chat with `messages`, in a window that nobody sees: in front and
    /// clear, since macOS animates nothing in a covered one.
    private func show(_ messages: [ChatMessage]) async throws {
        window?.orderOut(nil)
        let state = AppState(), session = UUID()
        state.upsertSession(SessionSnapshot(id: session))
        state.updateSession(session) { $0.messages = messages; $0.isProcessing = true; $0.isThinking = true }
        state.activeSessionId = session
        talk = ChatConversation(state: state, session: session)
        window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 760, height: 540), styleMask: [.titled],
                          backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        let host = NSHostingView(rootView: Pane(state: state))
        window.contentView = host
        window.orderFrontRegardless()
        try await talk.pause(300)
        func scrollView(in view: NSView) -> NSScrollView? {
            (view as? NSScrollView) ?? view.subviews.lazy.compactMap { scrollView(in: $0) }.first
        }
        chat = try XCTUnwrap(scrollView(in: host))
        XCTAssertEqual(EndMeter.distance(chat), 0, accuracy: 1, "opened at the end")
    }
}

/// How far the chat is from its end each time the run loop has laid it out and is about to wait.
@MainActor
private final class EndMeter {
    private var observer: CFRunLoopObserver?
    private var samples = 0
    private var off: [Int] = []

    init(_ chat: NSScrollView) {
        // After Core Animation's own observer, which lays out.
        observer = CFRunLoopObserverCreateWithHandler(nil, CFRunLoopActivity.beforeWaiting.rawValue, true, .max) { [weak self] _, _ in
            MainActor.assumeIsolated {
                self?.samples += 1
                let distance = Self.distance(chat)
                if abs(distance) > 1 { self?.off.append(Int(distance)) }
            }
        }
        CFRunLoopAddObserver(CFRunLoopGetMain(), observer, .commonModes)
    }

    static func distance(_ chat: NSScrollView) -> CGFloat {
        (chat.documentView?.frame.height ?? 0) - chat.contentView.bounds.maxY
    }

    /// The chat was at its end every time since the meter started.
    func checkFollowed(_ what: String, line: UInt = #line) {
        CFRunLoopObserverInvalidate(observer)
        XCTAssertGreaterThan(samples, 15, "\(what): the chat was measured", line: line)
        XCTAssertTrue(off.isEmpty, "\(what): off the end \(off.count) times of \(samples), at most by \(off.max() ?? 0)", line: line)
    }
}
