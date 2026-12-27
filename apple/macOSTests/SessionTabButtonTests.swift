// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// A tab of the session's bar (`SharedTabButton`), the same on the Mac and the iPad: a click
/// shows it, ⌘-click opens it beside the focused panel or closes the other panel that shows it
/// (`toggleBeside`), and each entry of its menu is that entry's gesture on the tab. What the menu
/// offers is SessionTabMenuTests'.
@MainActor
final class SessionTabButtonTests: XCTestCase {
    private var shown: [SessionTab] = []
    private var actions: [SessionPanelAction] = []

    private func button(menu: [SessionTabMenuEntry] = []) -> SharedTabButton {
        SharedTabButton(tab: .files, isSelected: false, menu: menu,
                        action: { self.shown.append(.files) },
                        onPanelAction: { self.actions.append($0) })
    }

    func testCommandClickTogglesTheTabBesideTheFocusedPanel() {
        button().click(commandHeld: true)
        button().click(commandHeld: false)
        XCTAssertEqual(actions, [.toggleBeside(.files)])
        XCTAssertEqual(shown, [.files])
    }

    func testEachMenuEntryIsItsGestureOnTheTab() {
        let panels = SessionPanels(layout: .agentAlone, hidden: [], size: CGSize(width: 1600, height: 1000))
        let tab = button(menu: panels.menu(for: .files))
        tab.menu.map(\.kind).forEach(tab.perform)
        tab.perform(.closePanel)
        XCTAssertEqual(actions, [.split(.files, edge: .left), .split(.files, edge: .right),
                                 .split(.files, edge: .top), .split(.files, edge: .bottom),
                                 .closePanel(showing: .files)])
        XCTAssertEqual(shown, [])
    }

    /// The «Whole window» submenu's entries are their gestures too; the submenu itself does nothing.
    func testEachEntryOfTheWholeWindowSubmenuIsItsGesture() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.git, beside: layout.focus, edge: .right)
        let panels = SessionPanels(layout: layout, hidden: [], size: CGSize(width: 1600, height: 1000))
        let tab = button(menu: panels.menu(for: .files))
        let whole = try XCTUnwrap(tab.menu.first { $0.kind == .wholeWindow })
        tab.perform(whole.kind)
        XCTAssertEqual(actions, [])
        whole.submenu.map(\.kind).forEach(tab.perform)
        XCTAssertEqual(actions, [.splitRoot(.files, edge: .left), .splitRoot(.files, edge: .right),
                                 .splitRoot(.files, edge: .top), .splitRoot(.files, edge: .bottom)])
    }
}
