// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftTerm
import UIKit
import XCTest
@testable import iOS

/// The terminal shows its cursor on the iPad and the iPhone as on the Mac: the app's look
/// (`RendererAwareTerminalView.applyAppearance`) is the same on every platform, and SwiftTerm's cursor
/// follows the first responder. A clear cursor would leave nothing to say where typing goes.
@MainActor
final class TerminalCursorTests: XCTestCase {
    func testTheCursorIsDrawnInAVisibleColor() {
        let terminal = RendererAwareTerminalView(frame: CGRect(x: 0, y: 0, width: 600, height: 400))
        terminal.applyAppearance()
        var alpha: CGFloat = 0
        terminal.caretColor.getRed(nil, green: nil, blue: nil, alpha: &alpha)
        XCTAssertGreaterThan(alpha, 0, "a clear cursor hides where typing goes")
    }

    func testTheCursorFollowsTheFocus() {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 600, height: 400))
        let controller = UIViewController()
        window.rootViewController = controller
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        let terminal = RendererAwareTerminalView(frame: controller.view.bounds)
        terminal.applyAppearance()
        controller.view.addSubview(terminal)

        XCTAssertTrue(terminal.caretViewTracksFocus, "blinking with the keyboard, a hollow box without it, as on the Mac")
        terminal.requestKeyboard()
        XCTAssertTrue(terminal.isFirstResponder, "the focus the cursor follows is the first responder")
        _ = terminal.resignFirstResponder()
        XCTAssertFalse(terminal.isFirstResponder)
    }
}
