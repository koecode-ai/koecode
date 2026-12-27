// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit
import XCTest
@testable import iOS

/// The iPad's title island: each part opens its actions in a popover under it, never the system's
/// menu, which on iPadOS 26 opens over the island out of its glass and covers it whole.
@MainActor
final class iPadSessionTitleTests: XCTestCase {
    func testATitlePartOpensAPopoverNotTheSystemMenu() {
        let part = Text("Recetas").titlePartMenu(help: "Acciones") {
            Button("Nueva sesión") {}
        }
        XCTAssertEqual(contextMenuInteractions(in: part), 0)
    }

    /// The check above can see a system menu: SwiftUI's `Menu` is one.
    func testTheSystemMenuIsSeen() {
        let menu = Menu {
            Button("Nueva sesión") {}
        } label: {
            Text("Recetas")
        }
        XCTAssertGreaterThan(contextMenuInteractions(in: menu), 0)
    }

    /// The context menu interactions in the views of `view`, hosted in a window and laid out.
    private func contextMenuInteractions(in view: some View) -> Int {
        let host = UIHostingController(rootView: view)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 400, height: 200))
        window.rootViewController = host
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        host.view.layoutIfNeeded()
        func count(_ view: UIView) -> Int {
            view.interactions.filter { $0 is UIContextMenuInteraction }.count
                + view.subviews.reduce(0) { $0 + count($1) }
        }
        return count(host.view)
    }
}
