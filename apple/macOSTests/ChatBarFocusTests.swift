// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import XCTest
@testable import KoeCode

/// Return sends what the field holds and leaves the field with the keyboard: the next message is typed
/// right away, with no click back into the field.
@MainActor
final class ChatBarFocusTests: XCTestCase {
    func testTheFieldKeepsTheKeyboardAfterReturnSends() throws {
        try checkReturn(in: .inactive)
    }

    func testReturnKeepsTheKeyboardInVoiceChat() throws {
        try checkReturn(in: .capturing)
    }

    private func checkReturn(in phase: VoiceConversationState) throws {
        let appState = AppState()
        appState.voiceFSMState = phase
        appState.activeSessionId = UUID()
        var sent: [String] = []
        let bar = ChatBar(content: .field, showsChat: true, appState: appState, session: nil, drafts: ChatDrafts<UUID>(),
                          isConnected: true,
                          actions: ChatBarActions(send: { sent.append($0); return true }, toggleVoice: {},
                                                  dispatch: { _ in }))
        let window = Self.window(bar)
        defer { Self.discard(window) }
        let field = try XCTUnwrap(Self.textView(in: window.contentView), "the bar's field")
        XCTAssertTrue(window.makeFirstResponder(field))

        field.insertText("hola", replacementRange: field.selectedRange())
        Self.settle()
        field.doCommand(by: #selector(NSResponder.insertNewline(_:)))
        Self.settle()

        XCTAssertEqual(sent, ["hola"])
        XCTAssertEqual(appState.voiceFSMState, phase)
        let after = try XCTUnwrap(Self.textView(in: window.contentView))
        XCTAssertTrue(after === field, "the same text view: the field was not made anew")
        XCTAssertTrue(window.firstResponder === field, "the field keeps the keyboard")
        XCTAssertEqual(field.string, "")
    }

    func testTypedVoiceMessagesSkipOnlyPlaybackAndKeepDictationSeparate() {
        let state = AppState()
        let id = UUID()
        var sent: [Bool] = []
        var skips = 0
        for phase in [VoiceConversationState.inactive, .capturing, .speaking] {
            state.voiceFSMState = phase
            XCTAssertTrue(MacSessionChatBar.send("hola", in: state, to: id, submit: { text, session, voice in
                XCTAssertEqual(session, id)
                XCTAssertEqual(text, "hola")
                sent.append(voice)
                return true
            }, dispatch: { action in
                if case .skipTTS = action { skips += 1 } else { XCTFail("Unexpected voice action") }
            }))
            XCTAssertEqual(state.voiceFSMState, phase)
            XCTAssertEqual(skips, phase == .speaking ? 1 : 0)
        }
        XCTAssertEqual(sent, [false, true, true])
    }

    // MARK: - Helpers

    private static let size = CGSize(width: 600, height: 120)

    /// A window that keeps the frame it is given, off every screen.
    private final class OffScreenWindow: NSWindow {
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
        override var canBecomeKey: Bool { true }
    }

    private static func window(_ root: some View) -> NSWindow {
        let window = OffScreenWindow(contentRect: CGRect(origin: CGPoint(x: -30_000, y: -30_000), size: size),
                                     styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: root.frame(width: size.width, height: size.height))
        window.orderFront(nil)
        settle()
        return window
    }

    private static func discard(_ window: NSWindow) {
        window.contentView = nil
        window.close()
        RunLoop.current.run(until: Date().addingTimeInterval(0.05))
    }

    private static func settle() {
        for _ in 0..<10 { RunLoop.current.run(until: Date().addingTimeInterval(0.02)) }
    }

    private static func textView(in view: NSView?) -> NSTextView? {
        guard let view else { return nil }
        if let textView = view as? NSTextView { return textView }
        for subview in view.subviews {
            if let found = textView(in: subview) { return found }
        }
        return nil
    }
}
