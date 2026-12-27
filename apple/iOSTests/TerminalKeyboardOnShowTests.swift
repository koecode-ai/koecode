// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import GameController
import UIKit
import XCTest
@testable import iOS

/// The agent's terminal coming on screen (its session shown, or its Terminal button) takes the
/// keyboard as the Mac's does, when a hardware keyboard is connected; without one the on-screen
/// keyboard stays away until a tap.
@MainActor
final class TerminalKeyboardOnShowTests: XCTestCase {
    func testOnlyTheAgentsTerminalAndOnlyWithAHardwareKeyboard() {
        let connected = HardwareKeyboard(center: NotificationCenter(), isConnected: true)
        let none = HardwareKeyboard(center: NotificationCenter(), isConnected: false)
        XCTAssertTrue(RemoteSwiftTermView.takesKeyboardOnShow(slot: .agent, keyboard: connected))
        XCTAssertFalse(RemoteSwiftTermView.takesKeyboardOnShow(slot: .agent, keyboard: none),
                       "without a hardware keyboard the on-screen one would come up unasked")
        XCTAssertFalse(RemoteSwiftTermView.takesKeyboardOnShow(slot: .shell, keyboard: connected))
        XCTAssertFalse(RemoteSwiftTermView.takesKeyboardOnShow(slot: .process, keyboard: connected))
    }

    func testFollowsTheKeyboardConnectingAndGoing() {
        let center = NotificationCenter()
        let keyboard = HardwareKeyboard(center: center, isConnected: false)
        center.post(name: .GCKeyboardDidConnect, object: nil)
        XCTAssertTrue(RemoteSwiftTermView.takesKeyboardOnShow(slot: .agent, keyboard: keyboard))
        center.post(name: .GCKeyboardDidDisconnect, object: nil)
        XCTAssertFalse(RemoteSwiftTermView.takesKeyboardOnShow(slot: .agent, keyboard: keyboard))
    }

    /// SwiftUI makes the terminal before it puts it in a window: the request waits for the window.
    func testARequestMadeOutOfAWindowIsTakenOnceInOne() {
        let (window, controller) = Self.window()
        defer { window.isHidden = true }
        let terminal = RendererAwareTerminalView(frame: controller.view.bounds)
        terminal.requestKeyboard()
        XCTAssertFalse(terminal.isFirstResponder)

        controller.view.addSubview(terminal)
        XCTAssertTrue(terminal.isFirstResponder, "the terminal took the keyboard on entering the window")
    }

    func testAutomaticAttachmentLeavesTheMessageFieldAlone() {
        let (window, controller) = Self.window()
        defer { window.isHidden = true }
        let field = UITextField(frame: controller.view.bounds)
        controller.view.addSubview(field)
        XCTAssertTrue(field.becomeFirstResponder())
        let terminal = RendererAwareTerminalView(frame: controller.view.bounds)
        terminal.requestKeyboard()
        controller.view.addSubview(terminal)
        XCTAssertTrue(field.isFirstResponder)
    }

    func testARequestInAWindowIsTakenAtOnce() {
        let (window, controller) = Self.window()
        defer { window.isHidden = true }
        let terminal = RendererAwareTerminalView(frame: controller.view.bounds)
        controller.view.addSubview(terminal)
        XCTAssertFalse(terminal.isFirstResponder, "entering a window alone takes nothing")

        terminal.requestKeyboard()
        XCTAssertTrue(terminal.isFirstResponder)
    }

    private static func window() -> (UIWindow, UIViewController) {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 600, height: 400))
        let controller = UIViewController()
        window.rootViewController = controller
        window.makeKeyAndVisible()
        return (window, controller)
    }
}
