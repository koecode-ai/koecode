// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import XCTest
@testable import KoeCode

/// The panels' keyboard shortcuts (`PanelCommand`), the one table the Mac's and the iPad's Window
/// menus draw: exactly these keys, each the common table's `focus(direction)`, `split` or `close`,
/// enabled when it does something.
final class PanelCommandTests: XCTestCase {
    private static let large = CGSize(width: 1600, height: 1000)

    /// (Agent / Shell) | (Web / Files), the focus on the agent.
    private static var four: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: layout.focus, edge: .right)
        layout.split(.web, beside: layout.focus, edge: .top)
        layout.moveFocus(to: layout.leafID(containing: .agent)!)
        layout.split(.shell, beside: layout.focus, edge: .bottom)
        layout.moveFocus(to: layout.leafID(containing: .agent)!)
        return layout
    }

    private static func panels(_ layout: PanelLayout, hidden: Set<SessionTab> = [], size: CGSize = large) -> SessionPanels {
        SessionPanels(layout: layout, hidden: hidden, size: size)
    }

    // MARK: - The keys

    func testTheCommandsAndTheirKeysAreExactlyThese() {
        let keys = PanelCommand.allCases.map { command in
            "\(command) \(Self.describe(command.modifiers))\(Self.describe(command.key))"
        }
        XCTAssertEqual(keys, [
            "focusLeft ⌥⌘←", "focusRight ⌥⌘→", "focusUp ⌥⌘↑", "focusDown ⌥⌘↓",
            "splitRight ⌃⌥⌘→", "splitDown ⌃⌥⌘↓",
            "closePanel ⌥⌘W",
        ])
    }

    func testNoTwoCommandsShareAKeyAndNoneIsADigit() {
        let keys = PanelCommand.allCases.map { Self.describe(command: $0) }
        XCTAssertEqual(Set(keys).count, keys.count)
        for command in PanelCommand.allCases {
            XCTAssertFalse(command.key.character.isNumber, "no ⌘1…⌘9: \(command)")
        }
    }

    func testEachCommandHasItsTitle() {
        XCTAssertEqual(PanelCommand.allCases.map(\.title), [
            L10n.panelFocusLeft, L10n.panelFocusRight, L10n.panelFocusUp, L10n.panelFocusDown,
            L10n.panelSplitRight, L10n.panelSplitDown, L10n.tabContextClosePanel,
        ])
    }

    // MARK: - Moving the focus

    /// With the focus on each leaf of four panels, a focus command is enabled exactly when the
    /// table's `focus(direction)` moves it, and does that.
    func testAFocusCommandIsTheTablesFocusDirection() {
        let directions: [PanelCommand: PanelDirection] = [.focusLeft: .left, .focusRight: .right,
                                                          .focusUp: .up, .focusDown: .down]
        let base = Self.four
        for leaf in base.leaves {
            var layout = base
            layout.moveFocus(to: leaf.id)
            for (command, direction) in directions {
                var expected = layout
                expected.moveFocus(direction)
                let action = command.action(in: Self.panels(layout))
                if expected == layout {
                    XCTAssertNil(action, "\(command) from \(leaf.active)")
                } else {
                    XCTAssertEqual(action, .moveFocus(direction), "\(command) from \(leaf.active)")
                    XCTAssertEqual(layout.applying(try XCTUnwrap(action)), expected)
                }
            }
        }
        // From the agent (top left): right to the page, down to the shell.
        let fromAgent = Self.panels(base)
        XCTAssertEqual(base.applying(PanelCommand.focusRight.action(in: fromAgent)!).focusedTab, .web)
        XCTAssertEqual(base.applying(PanelCommand.focusDown.action(in: fromAgent)!).focusedTab, .shell)
        XCTAssertNil(PanelCommand.focusLeft.action(in: fromAgent))
        XCTAssertNil(PanelCommand.focusUp.action(in: fromAgent))
    }

    func testOnePanelMovesNoFocusAndClosesNothing() {
        let panels = Self.panels(.agentAlone)
        for command in [PanelCommand.focusLeft, .focusRight, .focusUp, .focusDown, .closePanel] {
            XCTAssertNil(command.action(in: panels), "\(command)")
        }
    }

    // MARK: - Splitting

    /// «Split» opens the first tab of the tab bar that no panel shows, without the hidden ones,
    /// in a new panel on that side of the focused one.
    func testSplitOpensTheFirstTabOffScreenBesideTheFocusedPanel() throws {
        let alone = Self.panels(.agentAlone)
        XCTAssertEqual(PanelCommand.splitRight.action(in: alone), .split(.files, edge: .right))
        XCTAssertEqual(PanelCommand.splitDown.action(in: alone), .split(.files, edge: .bottom))

        let hidingFiles = Self.panels(.agentAlone, hidden: [.files])
        XCTAssertEqual(PanelCommand.splitRight.action(in: hidingFiles), .split(.tasks, edge: .right))

        // Four panels show the agent, the shell, the page and Files: Tasks is next.
        let four = Self.panels(Self.four)
        let action = try XCTUnwrap(PanelCommand.splitRight.action(in: four))
        XCTAssertEqual(action, .split(.tasks, edge: .right))
        var expected = Self.four
        expected.split(.tasks, beside: expected.focus, edge: .right)
        XCTAssertEqual(Self.four.applying(action), expected)
        XCTAssertEqual(expected.focusedTab, .tasks, "the new panel takes the focus")
    }

    func testSplitIsDisabledWithNoTabLeft() {
        let allButAgent = Set(SessionTab.allCases).subtracting([.agent])
        let panels = Self.panels(.agentAlone, hidden: allButAgent)
        XCTAssertNil(panels.firstTabOffScreen)
        XCTAssertNil(PanelCommand.splitRight.action(in: panels))
        XCTAssertNil(PanelCommand.splitDown.action(in: panels))
    }

    /// The same check as the menu and the drag (`PanelMinimums.canSplit`): the agent alone in
    /// 500 × 300 holds Files beside it (280 + 1 + 200) but not under it (200 + 1 + 160).
    func testSplitIsDisabledWhenItDoesNotFit() {
        let panels = Self.panels(.agentAlone, size: CGSize(width: 500, height: 300))
        XCTAssertEqual(PanelCommand.splitRight.action(in: panels), .split(.files, edge: .right))
        XCTAssertNil(PanelCommand.splitDown.action(in: panels))
        XCTAssertNil(PanelCommand.splitRight.action(in: Self.panels(.agentAlone, size: .zero)))
    }

    // MARK: - Closing

    func testCloseClosesTheFocusedPanel() {
        let base = Self.four
        for leaf in base.leaves {
            var layout = base
            layout.moveFocus(to: leaf.id)
            XCTAssertEqual(PanelCommand.closePanel.action(in: Self.panels(layout)), .closeFocusedPanel)
            var expected = layout
            expected.close(leaf.id)
            XCTAssertEqual(layout.applying(.closeFocusedPanel), expected, "focus on \(leaf.active)")
        }
    }

    // MARK: - Helpers

    private static func describe(command: PanelCommand) -> String {
        describe(command.modifiers) + describe(command.key)
    }

    static func describe(_ modifiers: EventModifiers) -> String {
        var text = ""
        if modifiers.contains(.control) { text += "⌃" }
        if modifiers.contains(.option) { text += "⌥" }
        if modifiers.contains(.shift) { text += "⇧" }
        if modifiers.contains(.command) { text += "⌘" }
        return text
    }

    static func describe(_ key: KeyEquivalent) -> String {
        switch key.character {
        case KeyEquivalent.leftArrow.character: return "←"
        case KeyEquivalent.rightArrow.character: return "→"
        case KeyEquivalent.upArrow.character: return "↑"
        case KeyEquivalent.downArrow.character: return "↓"
        default: return String(key.character).uppercased()
        }
    }
}
