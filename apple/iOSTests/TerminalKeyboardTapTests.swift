// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftTerm
import UIKit
import UIKit.UIGestureRecognizerSubclass
import XCTest
@testable import iOS

/// A tap on the agent's terminal gives it the keyboard also when its program tracks the mouse
/// (Qwen Code and OpenCode turn on DECSET 1002 and 1006). SwiftTerm hands such a tap to the program
/// as a click and leaves the keyboard away, so on the iPad nothing typed reached Qwen Code: the
/// engine got only the clicks. The tap still reaches the program as a click.
@MainActor
final class TerminalKeyboardTapTests: XCTestCase {
    func testATapOnAProgramThatTracksTheMouseBringsTheKeyboard() throws {
        let (window, terminal) = Self.terminalInWindow()
        defer { window.isHidden = true }
        let tap = try XCTUnwrap(Self.keyboardTap(of: terminal), "the terminal has its keyboard tap once in a window")
        XCTAssertFalse(tap.cancelsTouchesInView, "the tap still reaches SwiftTerm, which hands it to the program")

        // What Qwen Code writes when it starts: button-event tracking with SGR reports.
        terminal.feed(text: "\u{1b}[?1002h\u{1b}[?1006h")
        let tracking = expectation(description: "the program tracks the mouse")
        DispatchQueue.main.async { tracking.fulfill() }
        wait(for: [tracking], timeout: 2)
        XCTAssertTrue(terminal.programTracksMouse)
        XCTAssertFalse(terminal.isFirstResponder)

        terminal.tapped(EndedTap())
        XCTAssertTrue(terminal.isFirstResponder, "a tap left the keyboard away: nothing typed would reach the agent")
    }

    func testOverAProgramThatDoesNotTrackTheMouseSwiftTermsOwnTapDoes() {
        let (window, terminal) = Self.terminalInWindow()
        defer { window.isHidden = true }
        XCTAssertFalse(terminal.programTracksMouse)
        terminal.tapped(EndedTap())
        XCTAssertFalse(terminal.isFirstResponder, "SwiftTerm's first tap brings the keyboard by itself there")
    }

    func testThePromptStopsTrackingTheMouse() {
        let (window, terminal) = Self.terminalInWindow()
        defer { window.isHidden = true }
        terminal.feed(text: "\u{1b}[?1002h\u{1b}[?1006h\u{1b}[?1002l")
        let settled = expectation(description: "the mode reached the view")
        DispatchQueue.main.async { settled.fulfill() }
        wait(for: [settled], timeout: 2)
        XCTAssertFalse(terminal.programTracksMouse)
    }

    // MARK: - Helpers

    /// A tap that has ended, as the gesture system hands it to its action.
    private final class EndedTap: UITapGestureRecognizer {
        override var state: UIGestureRecognizer.State {
            get { .ended }
            set {}
        }
    }

    private static func terminalInWindow() -> (UIWindow, RendererAwareTerminalView) {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 600, height: 400))
        let controller = UIViewController()
        window.rootViewController = controller
        window.makeKeyAndVisible()
        let terminal = RendererAwareTerminalView(frame: controller.view.bounds)
        controller.view.addSubview(terminal)
        return (window, terminal)
    }

    private static func keyboardTap(of terminal: UIView) -> UITapGestureRecognizer? {
        terminal.gestureRecognizers?.compactMap { $0 as? UITapGestureRecognizer }
            .first { $0.numberOfTapsRequired == 1 && !$0.cancelsTouchesInView }
    }
}
