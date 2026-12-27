// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import UIKit
import XCTest
@testable import iOS

/// The iPad's tab bar as the Mac's: a tab's menu splits the focused panel toward each edge and
/// closes a tab's panel, and ⌘-click with a hardware keyboard toggles it beside the focused panel.
/// What the menu offers and what each gesture does to the panels is common (SessionTabMenuTests
/// and SessionPanelActionsTests on the Mac).
@MainActor
final class iPadTabBarTests: XCTestCase {
    func testCommandClickTogglesTheTabBesideTheFocusedPanel() {
        var shown = 0
        var actions: [SessionPanelAction] = []
        let tab = SharedTabButton(tab: .files, isSelected: false,
                                  action: { shown += 1 },
                                  onPanelAction: { actions.append($0) })
        tab.click(commandHeld: TabClickGesture.commandHeld([.command]))
        tab.click(commandHeld: TabClickGesture.commandHeld([.command, .shift]))
        tab.click(commandHeld: TabClickGesture.commandHeld([]))
        tab.click(commandHeld: TabClickGesture.commandHeld([.alternate]))
        XCTAssertEqual(actions, [.toggleBeside(.files), .toggleBeside(.files)])
        XCTAssertEqual(shown, 2)
    }

    func testTheMenuSplitsTheFocusedPanelAndClosesATabsPanel() {
        var layout = PanelLayout.agentAlone
        layout.split(.git, beside: layout.focus, edge: .right)
        let panels = SessionPanels(layout: layout, hidden: [], size: CGSize(width: 1100, height: 800))
        var actions: [SessionPanelAction] = []
        let tab = SharedTabButton(tab: .git, isSelected: true, menu: panels.menu(for: .git),
                                  action: {}, onPanelAction: { actions.append($0) })
        XCTAssertEqual(tab.menu.map(\.kind), [.split(.left), .split(.right), .split(.top), .split(.bottom), .wholeWindow, .closePanel])
        XCTAssertEqual(tab.menu.filter(\.isEnabled).map(\.kind), [.wholeWindow, .closePanel],
                       "Git alone in the focused panel: splitting it off changes nothing")
        tab.perform(.splitRoot(.bottom))
        tab.perform(.closePanel)
        XCTAssertEqual(actions, [.splitRoot(.git, edge: .bottom), .closePanel(showing: .git)])
    }
}
