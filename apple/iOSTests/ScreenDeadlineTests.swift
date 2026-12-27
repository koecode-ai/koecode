// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import GameController
import XCTest
@testable import iOS

@MainActor
final class ScreenDeadlineTests: XCTestCase {
    func testHardwareKeyboardReportsOnlyKeyDown() {
        let keyboard = HardwareKeyboard(center: NotificationCenter(), isConnected: false)
        var inputs = 0
        keyboard.onKeyDown = { inputs += 1 }
        keyboard.keyChanged(.keyA, pressed: true)
        keyboard.keyChanged(.keyA, pressed: false)
        keyboard.keyChanged(.escape, pressed: true)
        XCTAssertEqual(inputs, 2)
    }

    func testInputExtendsButForegroundingDoesNot() {
        var time = ContinuousClock.now
        var deadline = ScreenDeadline { time }
        XCTAssertEqual(deadline.remaining(.system, active: true), .zero)
        for choice in ScreenDuration.allCases where choice.rawValue > 0 {
            deadline.input()
            time += .seconds(90)
            deadline.input()
            time += .seconds(choice.rawValue * 60 - 1)
            XCTAssertEqual(deadline.remaining(choice, active: false), .zero)
            XCTAssertEqual(deadline.remaining(choice, active: true), .seconds(1))
            time += .seconds(1)
            XCTAssertEqual(deadline.remaining(choice, active: true), .zero)
        }
        XCTAssertGreaterThan(deadline.remaining(.always, active: true), .zero)
        XCTAssertEqual(deadline.remaining(.always, active: false), .zero)
    }
}
