// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import GameController
import SwiftTerm
import XCTest
@testable import iOS

/// The terminal's row of keys (Esc, Ctrl, the arrows, the function keys) is
/// for the on-screen keyboard: with a hardware keyboard connected it goes,
/// and it comes back when the keyboard does.
@MainActor
final class HardwareKeyboardTests: XCTestCase {
    func testFollowsGameControllersNotifications() {
        let center = NotificationCenter()
        let keyboard = HardwareKeyboard(center: center, isConnected: false)
        var changes = 0
        let observer = center.addObserver(forName: HardwareKeyboard.didChange, object: keyboard, queue: nil) { _ in
            changes += 1
        }
        defer { center.removeObserver(observer) }

        center.post(name: .GCKeyboardDidConnect, object: nil)
        XCTAssertTrue(keyboard.isConnected)
        center.post(name: .GCKeyboardDidConnect, object: nil)
        XCTAssertEqual(changes, 1, "a second connect is no change")
        center.post(name: .GCKeyboardDidDisconnect, object: nil)
        XCTAssertFalse(keyboard.isConnected)
        XCTAssertEqual(changes, 2)
    }

    func testTerminalKeysOnlyWithoutHardwareKeyboard() throws {
        let center = NotificationCenter()
        let keyboard = HardwareKeyboard(center: center, isConnected: false)
        let terminal = SwiftTerm.TerminalView(frame: CGRect(x: 0, y: 0, width: 400, height: 300))
        let keys = try XCTUnwrap(terminal.inputAccessoryView, "SwiftTerm gives every terminal its row of keys")

        let bar = TerminalKeysBar(terminal: terminal, keyboard: keyboard)
        XCTAssertTrue(terminal.inputAccessoryView === keys, "no hardware keyboard: the row stays")

        center.post(name: .GCKeyboardDidConnect, object: nil)
        XCTAssertNil(terminal.inputAccessoryView, "a hardware keyboard has those keys")

        center.post(name: .GCKeyboardDidDisconnect, object: nil)
        XCTAssertTrue(terminal.inputAccessoryView === keys, "the same row comes back")
        withExtendedLifetime(bar) {}
    }

    func testTerminalOpenedWithHardwareKeyboardHasNoRow() {
        let keyboard = HardwareKeyboard(center: NotificationCenter(), isConnected: true)
        let terminal = SwiftTerm.TerminalView(frame: CGRect(x: 0, y: 0, width: 400, height: 300))
        let bar = TerminalKeysBar(terminal: terminal, keyboard: keyboard)
        XCTAssertNil(terminal.inputAccessoryView)
        withExtendedLifetime(bar) {}
    }
}
