// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import UIKit
import XCTest
@testable import iOS

/// The iPad's Esc in Settings (`SettingsBackKeyRule`), asked of a real window: it goes back unless
/// a text field has the keyboard or an alert or a sheet is over the window.
@MainActor
final class SettingsBackKeyTests: XCTestCase {
    private var window: UIWindow!

    override func setUp() async throws {
        try await super.setUp()
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        window = UIWindow(windowScene: scene)
        window.rootViewController = UIViewController()
        window.makeKeyAndVisible()
    }

    override func tearDown() async throws {
        window.isHidden = true
        window = nil
        try await super.tearDown()
    }

    func testEscapeIsOffInATextField() throws {
        XCTAssertTrue(window.settingsBackKeyGoesBack)
        let field = UITextField(frame: CGRect(x: 20, y: 100, width: 200, height: 40))
        try XCTUnwrap(window.rootViewController).view.addSubview(field)
        XCTAssertTrue(window.settingsBackKeyGoesBack, "a field without the keyboard")
        XCTAssertTrue(field.becomeFirstResponder())
        XCTAssertFalse(window.settingsBackKeyGoesBack)
        field.resignFirstResponder()
        XCTAssertTrue(window.settingsBackKeyGoesBack)
    }

    func testEscapeIsOffUnderAnAlert() throws {
        let root = try XCTUnwrap(window.rootViewController)
        root.present(UIAlertController(title: "Alert", message: nil, preferredStyle: .alert), animated: false)
        XCTAssertFalse(window.settingsBackKeyGoesBack)
        root.dismiss(animated: false)
    }
}
