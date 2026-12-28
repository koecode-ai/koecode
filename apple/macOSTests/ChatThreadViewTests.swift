// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// The chat's work thread drawn (`ChatThreadViews.swift`, the same views on the iPhone and the
/// iPad), read and pressed as VoiceOver would.
@MainActor
final class ChatThreadViewTests: XCTestCase {
    private var window: NSWindow?

    override func setUp() async throws {
        try await super.setUp()
        AccessibilityProbe.setAssistiveAppAttached(true)
    }

    override func tearDown() async throws {
        window?.contentView = nil
        window = nil
        AccessibilityProbe.setAssistiveAppAttached(false)
        try await super.tearDown()
    }

    func testOpeningLongChatBuildsOnlyTheLastPage() throws {
        var built: Set<String> = []
        ChatThreadBlockView.didBuild = { built.insert($0) }
        defer { ChatThreadBlockView.didBuild = nil }
        let messages = (0..<300).map { ChatMessage(id: "m\($0)", text: "Prompt \($0)", type: .user) }
        let view = host(SharedChatView(messages: messages))
        XCTAssertEqual(built, Set((280..<300).map { "m\($0)" }))
        func scrollView(in node: NSView) -> NSScrollView? {
            if let scroll = node as? NSScrollView { return scroll }
            return node.subviews.compactMap { scrollView(in: $0) }.first
        }
        let scroll = try XCTUnwrap(scrollView(in: view))
        let document = try XCTUnwrap(scroll.documentView)
        XCTAssertEqual(scroll.documentVisibleRect.maxY, document.bounds.height, accuracy: 1)
        scroll.contentView.scroll(to: CGPoint(x: 0, y: 40))
        scroll.reflectScrolledClipView(scroll.contentView)
        let remaining = document.bounds.height - scroll.documentVisibleRect.minY
        settle(view)
        XCTAssertEqual(document.bounds.height - scroll.documentVisibleRect.minY, remaining, accuracy: 1)
        XCTAssertEqual(built, Set((260..<300).map { "m\($0)" }))
    }

    func testStepIconColorsInBothAppearances() {
        for scheme in [ColorScheme.light, .dark] {
            XCTAssertEqual(ThreadStepState.running.iconColor(in: scheme), .blue)
            XCTAssertEqual(ThreadStepState.failed.iconColor(in: scheme), .red)
            let green = ThreadStepState.succeeded.iconColor(in: scheme)
            XCTAssertEqual(green, scheme == .light ? Color.green.mix(with: .black, by: 0.25) : .green)
        }
    }

    private static let failedOutput = "FAIL busqueda.test.ts"

    private func command(_ id: String, _ subject: String, success: Bool, output: String, exitCode: Int,
                         complete: Bool = true) -> ChatMessage {
        let thread = ToolThreadData(kind: .execute, locations: [],
                                    output: ThreadToolOutput(text: output, truncated: false, exitCode: exitCode, signal: nil),
                                    durationMs: 2000, subject: subject)
        return ChatMessage.toolCall(name: "Bash", inputJSON: nil, id: id, success: success, isComplete: complete,
                                    diffData: nil, thread: thread, timestamp: Date(timeIntervalSince1970: 1_797_240_780))
    }

    private func host(_ chat: some View) -> NSView {
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 700, height: 600), styleMask: [.titled],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let host = NSHostingView(rootView: chat.frame(width: 700, height: 600))
        window.contentView = host
        self.window = window
        settle(host)
        return host
    }

    private func settle(_ host: NSView) {
        for _ in 0..<10 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            host.layoutSubtreeIfNeeded()
        }
    }

    private func press(_ text: String, in host: NSView, file: StaticString = #filePath, line: UInt = #line) throws {
        let found = try XCTUnwrap(AccessibilityProbe.button(containing: text, in: host), "the button «\(text)»", file: file, line: line)
        XCTAssertTrue(found.accessibilityPerformPress?() ?? false, file: file, line: line)
        settle(host)
    }

    /// The working line's text before its duration.
    private var workingPrefix: String {
        let marker = "\u{1}"
        return L10n.threadWorking(duration: marker).components(separatedBy: marker)[0]
    }

    func testACPTitleReplacesCommandAndKeepsSpokenAction() throws {
        let call = ChatMessage.toolCall(name: "Run tests", inputJSON: nil, id: "x", success: true, isComplete: true,
            thread: ToolThreadData(kind: .execute, output: ThreadToolOutput(text: "ok", truncated: false, exitCode: 0, signal: nil),
                                   subject: "npm test"))
        let view = host(SharedChatView(messages: [call], usesACPToolTitles: true))
        let control = try XCTUnwrap(AccessibilityProbe.button(containing: "Run tests", in: view))
        let label = control.accessibilityLabel?() ?? nil ?? ""
        XCTAssertTrue(label.contains(L10n.threadStepRan))
        XCTAssertFalse(label.contains("npm test"))
    }

    func testOnlyClippedCommandsOpenWithoutOutput() throws {
        let long = "find " + String(repeating: "Sources/", count: 25) + " -type f"
        let messages = [command("short", "pwd", success: true, output: "", exitCode: 0),
                        command("long", long, success: true, output: "", exitCode: 0)]
        let view = host(SharedChatView(messages: messages))
        XCTAssertNil(AccessibilityProbe.button(containing: "pwd", in: view))
        try press("find", in: view)
        XCTAssertTrue(AccessibilityProbe.contains(text: "$ " + long, in: view))
    }

    func testOpeningAnotherRowKeepsTheFailedOutputClosed() throws {
        let messages = [command("good", "swift build", success: true, output: "Build complete", exitCode: 0),
                        command("bad", "npm test", success: false, output: Self.failedOutput, exitCode: 1)]
        let host = host(SharedChatView(messages: messages, isThinking: false))
        XCTAssertTrue(AccessibilityProbe.contains(text: Self.failedOutput, in: host), "the failed command's output starts open")

        try press("npm test", in: host)
        XCTAssertFalse(AccessibilityProbe.contains(text: Self.failedOutput, in: host), "the user closed it")

        try press("swift build", in: host)
        XCTAssertFalse(AccessibilityProbe.contains(text: "$ swift build", in: host))
        XCTAssertNotNil(AccessibilityProbe.button(containing: "npm test", in: host))
        XCTAssertFalse(AccessibilityProbe.contains(text: Self.failedOutput, in: host), "the output stays closed")
        XCTAssertTrue(AccessibilityProbe.contains(text: "Build complete", in: host))
    }

    func testAStartingSessionLeadsToItsTerminalWithAndWithoutConversation() throws {
        for messages in [[], [ChatMessage(id: "m", text: "Prompt", type: .user)]] {
            var opened = 0
            let starting = host(SharedChatView(messages: messages, isStarting: true, onViewTerminal: { opened += 1 }))
            XCTAssertTrue(AccessibilityProbe.contains(text: L10n.startingSession, in: starting))
            try press(L10n.viewTerminal, in: starting)
            XCTAssertEqual(opened, 1)

            let withoutTerminal = host(SharedChatView(messages: messages, isStarting: true))
            XCTAssertTrue(AccessibilityProbe.contains(text: L10n.startingSession, in: withoutTerminal))
            XCTAssertNil(AccessibilityProbe.button(containing: L10n.viewTerminal, in: withoutTerminal))

            let started = host(SharedChatView(messages: messages, onViewTerminal: { opened += 1 }))
            XCTAssertFalse(AccessibilityProbe.contains(text: L10n.startingSession, in: started))
            XCTAssertNil(AccessibilityProbe.button(containing: L10n.viewTerminal, in: started))
        }
    }

    func testBackgroundActivityFollowsWorkAndReducedMotion() {
        func indicators(_ view: NSView) -> Int {
            (view is NSProgressIndicator ? 1 : 0) + view.subviews.reduce(0) { $0 + indicators($1) }
        }
        XCTAssertEqual(indicators(host(BackgroundTurnLine.line(reduceMotion: false))), 1)
        let reduced = host(BackgroundTurnLine.line(reduceMotion: true))
        XCTAssertEqual(indicators(reduced), 0)
        XCTAssertTrue(AccessibilityProbe.contains(text: L10n.workingInBackground, in: reduced))
        let idle = host(SharedChatView(messages: [], isBackgroundTurn: true))
        XCTAssertEqual(indicators(idle), 0)
        XCTAssertFalse(AccessibilityProbe.contains(text: L10n.workingInBackground, in: idle))
    }

    func testABackgroundTurnShowsItsOwnLineAfterItsSteps() throws {
        let messages = [command("one", "swift build", success: true, output: "ok", exitCode: 0),
                        command("two", "npm test", success: true, output: "ok", exitCode: 0, complete: false)]
        let background = host(SharedChatView(messages: messages, isThinking: true, isBackgroundTurn: true))
        XCTAssertTrue(AccessibilityProbe.contains(text: L10n.workingInBackground, in: background))
        XCTAssertFalse(AccessibilityProbe.contains(text: workingPrefix, in: background), "no clock of the user's in the card")

        let own = host(SharedChatView(messages: messages, isThinking: true))
        XCTAssertTrue(AccessibilityProbe.contains(text: workingPrefix, in: own))
        XCTAssertFalse(AccessibilityProbe.contains(text: L10n.workingInBackground, in: own))
    }
}
