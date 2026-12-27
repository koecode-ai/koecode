// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The menu of a tab in the session's tab bar, the same on the Mac and the iPad
/// (`SessionPanels.menu`): «Split» toward each edge of the focused panel and, for a tab on screen
/// with two panels or more, «Close panel». Each entry is the common table's `split` or `close`,
/// and it is disabled when that operation changes nothing or the panels do not fit by their
/// minimums.
final class SessionTabMenuTests: XCTestCase {
    private static let large = CGSize(width: 1600, height: 1000)

    /// Agent | Files.
    private static var two: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: layout.focus, edge: .right)
        return layout
    }

    /// Agent | (Web / Files).
    private static var three: PanelLayout {
        var layout = two
        layout.split(.web, beside: layout.focus, edge: .top)
        return layout
    }

    /// (Agent / Shell) | (Web / Files).
    private static var four: PanelLayout {
        var layout = three
        layout.moveFocus(to: layout.leafID(containing: .agent)!)
        layout.split(.shell, beside: layout.focus, edge: .bottom)
        return layout
    }

    private static func panels(_ layout: PanelLayout, focus tab: SessionTab? = nil,
                               size: CGSize = large) -> SessionPanels {
        var layout = layout
        if let tab { layout.moveFocus(to: layout.leafID(containing: tab)!) }
        return SessionPanels(layout: layout, hidden: [], size: size)
    }

    private static func kinds(_ entries: [SessionTabMenuEntry], enabled: Bool? = nil) -> [SessionTabMenuEntry.Kind] {
        entries.filter { enabled == nil || $0.isEnabled == enabled }.map(\.kind)
    }

    private static let splits: [SessionTabMenuEntry.Kind] = [.split(.left), .split(.right), .split(.top), .split(.bottom)]
    private static let sides: [SessionTabMenuEntry.Kind] = [.splitRoot(.left), .splitRoot(.right), .splitRoot(.top), .splitRoot(.bottom)]

    /// The «Whole window» submenu's entries; nil when the menu has none.
    private static func wholeWindow(_ menu: [SessionTabMenuEntry]) -> [SessionTabMenuEntry]? {
        menu.first { $0.kind == .wholeWindow }?.submenu
    }

    // MARK: - What the menu offers

    func testOnePanelOffersTheFourSplitsAndNoClose() {
        let panels = Self.panels(.agentAlone)
        XCTAssertEqual(panels.menu(for: .files), Self.splits.map { SessionTabMenuEntry(kind: $0, isEnabled: true) })
        XCTAssertEqual(Self.kinds(panels.menu(for: .agent)), Self.splits,
                       "a lone panel has nothing to close")
        XCTAssertEqual(Self.kinds(panels.menu(for: .agent), enabled: true), [],
                       "splitting a panel's only tab off it changes nothing")
    }

    func testATabOnScreenWithTwoPanelsOrMoreClosesItsPanel() {
        for layout in [Self.two, Self.three, Self.four] {
            for leaf in layout.leaves {
                let panels = Self.panels(layout, focus: leaf.active)
                for tab in layout.shownTabs {
                    let menu = panels.menu(for: tab)
                    XCTAssertEqual(menu.last, SessionTabMenuEntry(kind: .closePanel, isEnabled: true), "\(tab)")
                    XCTAssertEqual(Self.kinds(menu), Self.splits + [.wholeWindow, .closePanel])
                }
                XCTAssertEqual(Self.kinds(panels.menu(for: .git)), Self.splits + [.wholeWindow], "a tab off screen has no panel to close")
            }
        }
    }

    /// «Whole window», with two panels or more only: the four sides in order, each the table's
    /// `splitRoot`, enabled exactly when it changes the layout and the one it leaves fits.
    func testTheWholeWindowSubmenuIsTheTablesSplitRoot() throws {
        XCTAssertNil(Self.wholeWindow(Self.panels(.agentAlone).menu(for: .files)))
        for size in [Self.large, CGSize(width: 900, height: 500)] {
            for layout in [Self.two, Self.three, Self.four] {
                for leaf in layout.leaves {
                    let panels = Self.panels(layout, focus: leaf.active, size: size)
                    for tab in SessionTab.allCases {
                        let context = "\(tab), focus on \(leaf.active), \(size)"
                        let entries = try XCTUnwrap(Self.wholeWindow(panels.menu(for: tab)), context)
                        XCTAssertEqual(entries.map(\.kind), Self.sides, context)
                        for (entry, edge) in zip(entries, SessionTabMenuEntry.splitEdges) {
                            var expected = panels.layout
                            expected.splitRoot(tab, edge: edge)
                            let action = try XCTUnwrap(entry.kind.action(for: tab))
                            XCTAssertEqual(panels.layout.applying(action), expected, "\(edge) of \(context)")
                            let fits = PanelMinimums.canSplitRoot(panels.layout, toward: edge, with: tab, size: size)
                            XCTAssertEqual(entry.isEnabled, expected != panels.layout && fits, "\(edge) of \(context)")
                            XCTAssertEqual(entry.kind.title, SessionTabMenuEntry.Kind.split(edge).title)
                        }
                    }
                }
            }
        }
    }

    /// Agent | Files: Files takes the whole right side already. And where nothing fits, the submenu
    /// is disabled with its four sides.
    func testAWholeSideThatChangesNothingOrDoesNotFitIsDisabled() throws {
        let files = try XCTUnwrap(Self.wholeWindow(Self.panels(Self.two).menu(for: .files)))
        XCTAssertEqual(Self.kinds(files, enabled: false), [.splitRoot(.right)])
        // 280 + 1 + 200 + 1 + 240 across for Git beside them, 200 + 1 + 160 down for Git below.
        let fits = Self.panels(Self.two, size: CGSize(width: 722, height: 361)).menu(for: .git)
        XCTAssertEqual(Self.kinds(try XCTUnwrap(Self.wholeWindow(fits)), enabled: true), Self.sides)
        let tight = Self.panels(Self.two, size: CGSize(width: 721, height: 360)).menu(for: .git)
        XCTAssertEqual(Self.kinds(try XCTUnwrap(Self.wholeWindow(tight)), enabled: true), [])
        XCTAssertEqual(tight.first { $0.kind == .wholeWindow }?.isEnabled, false)
    }

    /// The focused panel splits, whichever it is: with the focus on each leaf of 1 to 4 panels,
    /// every entry is enabled exactly when the table's operation changes the layout and the
    /// panels fit, and doing it gives what the table gives.
    func testEachEntryIsTheTablesSplitOrCloseOnTheFocusedPanel() throws {
        for layout in [PanelLayout.agentAlone, Self.two, Self.three, Self.four] {
            for leaf in layout.leaves {
                let panels = Self.panels(layout, focus: leaf.active)
                for tab in SessionTab.allCases {
                    for entry in panels.menu(for: tab) {
                        var expected = panels.layout
                        switch entry.kind {
                        case .split(let edge):
                            expected.split(tab, beside: panels.layout.focus, edge: edge)
                            let fits = PanelMinimums.canSplit(panels.layout.focus, toward: edge, with: tab,
                                                              in: panels.layout, size: panels.size)
                            XCTAssertEqual(entry.isEnabled, expected != panels.layout && fits,
                                           "\(entry.kind) of \(tab), focus on \(leaf.active)")
                        case .wholeWindow, .splitRoot:
                            continue // testTheWholeWindowSubmenuIsTheTablesSplitRoot
                        case .closePanel:
                            expected.close(panels.layout.leafID(containing: tab)!)
                            XCTAssertTrue(entry.isEnabled)
                        }
                        let action = try XCTUnwrap(entry.kind.action(for: tab))
                        XCTAssertEqual(panels.layout.applying(action), expected,
                                       "\(entry.kind) of \(tab), focus on \(leaf.active)")
                    }
                }
            }
        }
    }

    func testEnabledEntriesForNewAndFocusedTabs() {
        for layout in [Self.two, Self.three, Self.four] {
            for leaf in layout.leaves {
                let panels = Self.panels(layout, focus: leaf.active)
                XCTAssertEqual(Self.kinds(panels.menu(for: .git), enabled: true), Self.splits + [.wholeWindow])
                XCTAssertEqual(Self.kinds(panels.menu(for: leaf.active), enabled: true), [.wholeWindow, .closePanel])
            }
        }
    }

    /// A tab another panel shows moves next to the focused one: the entry is enabled.
    func testATabInAnotherPanelMovesBesideTheFocusedOne() {
        let panels = Self.panels(Self.three, focus: .agent)
        XCTAssertEqual(Self.kinds(panels.menu(for: .files), enabled: true), Self.splits + [.wholeWindow, .closePanel])
        var expected = panels.layout
        expected.split(.files, beside: panels.layout.focus, edge: .bottom)
        XCTAssertEqual(panels.layout.applying(SessionTabMenuEntry.Kind.split(.bottom).action(for: .files)!), expected)
        XCTAssertEqual(expected.leaves.map(\.active), [.agent, .files, .web])
    }

    // MARK: - Minimums

    /// Two panels in 700 × 500: the agent's panel is about 350 wide, not enough for the agent
    /// (280) and Git (240) side by side, but tall enough for both stacked.
    func testASplitThatDoesNotFitIsDisabled() {
        let panels = Self.panels(Self.two, focus: .agent, size: CGSize(width: 700, height: 500))
        XCTAssertFalse(PanelMinimums.isCompact(panels.layout, in: panels.size))
        let menu = panels.menu(for: .git)
        XCTAssertEqual(Self.kinds(menu, enabled: true), [.split(.top), .split(.bottom), .wholeWindow])
        XCTAssertEqual(Self.kinds(menu, enabled: false), [.split(.left), .split(.right)])
    }

    /// In compact mode nothing splits; a panel on screen still closes.
    func testCompactModeSplitsNothing() {
        let size = CGSize(width: 400, height: 300)
        let panels = Self.panels(Self.three, focus: .web, size: size)
        XCTAssertTrue(PanelMinimums.isCompact(panels.layout, in: size))
        XCTAssertEqual(Self.kinds(panels.menu(for: .git), enabled: true), [])
        XCTAssertEqual(Self.wholeWindow(panels.menu(for: .git))?.contains(where: \.isEnabled), false)
        XCTAssertEqual(Self.kinds(panels.menu(for: .web), enabled: true), [.closePanel])
    }

    /// Before the panels are drawn their size is zero: nothing fits.
    func testBeforeThePanelsAreDrawnNothingSplits() {
        let panels = Self.panels(.agentAlone, size: .zero)
        XCTAssertEqual(Self.kinds(panels.menu(for: .files), enabled: true), [])
    }
}
