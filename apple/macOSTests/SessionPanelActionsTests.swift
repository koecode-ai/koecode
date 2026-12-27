// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// What the tab bar, its menu, the shortcuts, a drop on the panels and an agent's page do to a
/// session's panels (`SessionPanelAction`), the same on the Mac and the iPad: each gesture is one
/// operation of the common table, with the focus where that operation leaves it, from one to four
/// panels and with the focus on each of them.
///
/// A layout is written as its tree: `a | b` side by side, `a / b` stacked, the focused panel (where
/// a tap goes) marked with `*`.
final class SessionPanelActionsTests: XCTestCase {

    // MARK: Writing layouts

    /// One to four panels: the agent alone; the agent and Files side by side; Files over Git on
    /// the right; the agent over Tasks on the left. The focus on the panel `focused` in reading
    /// order.
    private func panels(_ count: Int, focused: Int = 0) -> PanelLayout {
        var layout = PanelLayout.agentAlone
        if count > 1 { layout.split(.files, beside: 1, edge: .right) }
        if count > 2 { layout.split(.git, beside: layout.leafID(containing: .files)!, edge: .bottom) }
        if count > 3 { layout.split(.tasks, beside: 1, edge: .bottom) }
        layout.moveFocus(to: layout.leaves[focused].id)
        return layout
    }

    /// Every layout of one to four panels, with the focus on each panel.
    private var everyLayout: [PanelLayout] {
        (1...4).flatMap { count in (0..<count).map { panels(count, focused: $0) } }
    }

    private func written(_ layout: PanelLayout) -> String {
        func draw(_ node: PanelNode, top: Bool) -> String {
            switch node {
            case .leaf(let leaf):
                return (leaf.id == layout.focus ? "*" : "") + leaf.active.rawValue
            case .split(let split):
                let inner = split.children.map { draw($0, top: false) }
                    .joined(separator: split.axis == .horizontal ? " | " : " / ")
                return top ? inner : "(\(inner))"
            }
        }
        return draw(layout.root, top: true)
    }

    private func check(_ layout: PanelLayout, _ actions: [SessionPanelAction], _ expected: String,
                       _ message: String = "", file: StaticString = #filePath, line: UInt = #line) {
        let result = actions.reduce(layout) { $0.applying($1) }
        XCTAssertEqual(written(result), expected, message, file: file, line: line)
        XCTAssertEqual(result, result.normalized(), "a layout the model writes", file: file, line: line)
    }

    private func check(_ layout: PanelLayout, _ action: SessionPanelAction, _ expected: String,
                       _ message: String = "", file: StaticString = #filePath, line: UInt = #line) {
        check(layout, [action], expected, message, file: file, line: line)
    }

    // MARK: What the tab bar shows

    /// The tab bar selects the focused panel's tab and accents the others', wherever the focused
    /// panel is.
    func testTheTabBarSelectsTheFocusedPanelsTabAndAccentsTheOthers() {
        let layout = panels(4, focused: 2)
        XCTAssertEqual(layout.focusedTab, .files)
        XCTAssertEqual(layout.otherPanelTabs, [.agent, .tasks, .git])
        XCTAssertEqual(layout.shownTabs, [.agent, .tasks, .files, .git])
        XCTAssertEqual(panels(1).otherPanelTabs, [])
        for layout in everyLayout {
            XCTAssertEqual(layout.focusedTab, layout.leaf(layout.focus)?.active)
            XCTAssertFalse(layout.otherPanelTabs.contains(layout.focusedTab))
            XCTAssertEqual(layout.otherPanelTabs.union([layout.focusedTab]), layout.shownTabs)
        }
    }

    // MARK: A click or a tap on a tab, and what the app opens by itself
    func testATabOffScreenOpensInTheFocusedPanel() {
        check(panels(1), .show(.files), "*files")
        check(panels(2), .show(.git), "*git | files")
        check(panels(2, focused: 1), .show(.git), "agent | *git")
        check(panels(3, focused: 2), .show(.tasks), "agent | (files / *tasks)")
        check(panels(4, focused: 1), .show(.shell), "(agent / *shell) | (files / git)")
    }

    /// A tab another panel shows is activated there, and that panel takes the focus: nothing moves.
    func testATabOnScreenTakesTheFocusWhereItIs() {
        check(panels(2), .show(.files), "agent | *files")
        check(panels(3, focused: 2), .show(.agent), "*agent | (files / git)")
        check(panels(4), .show(.git), "(agent / tasks) | (files / *git)")
        check(panels(4, focused: 3), .show(.git), "(agent / tasks) | (files / *git)")
    }

    /// A file an agent opens shows Files with the table's `show`: where another panel shows it,
    /// that panel takes the focus; where the focused panel already shows it, nothing changes.
    func testAFileAnAgentOpensShowsFilesWhereItIs() {
        check(panels(2), .show(.files), "agent | *files")
        check(panels(3, focused: 2), .show(.files), "agent | (*files / git)")
        check(panels(4), .show(.files), "(agent / tasks) | (*files / git)")
        check(panels(3, focused: 1), .show(.files), "agent | (*files / git)")
        XCTAssertEqual(panels(3, focused: 1).applying(.show(.files)), panels(3, focused: 1))
        check(panels(1), .show(.files), "*files")
    }

    // MARK: «Split» from the menu and the shortcuts
    func testSplittingIsTheTablesSplitOfTheFocusedPanel() {
        check(panels(1), .split(.files, edge: .left), "*files | agent")
        check(panels(2, focused: 1), .split(.git, edge: .bottom), "agent | (files / *git)")
        check(panels(3, focused: 0), .split(.tasks, edge: .top), "(*tasks / agent) | (files / git)")
        check(panels(3), .split(.git, edge: .right), "agent | *git | files", "a tab on screen moves")
        check(panels(1), .split(.agent, edge: .right), "*agent", "a panel's only tab off itself changes nothing")
    }

    // MARK: ⌘-click

    func testCommandClickOpensBesideTheFocusedPanel() {
        check(panels(1), .toggleBeside(.files), "agent | *files")
        check(panels(2, focused: 1), .toggleBeside(.git), "agent | files | *git")
        check(panels(3, focused: 1), .toggleBeside(.tasks), "agent | ((files | *tasks) / git)")
        check(panels(1), .toggleBeside(.agent), "*agent", "the focused panel's only tab stays")
    }

    /// ⌘-click on a tab another panel shows closes that panel (`close`): the focus goes to the
    /// panel that takes its space.
    func testCommandClickOnATabAnotherPanelShowsClosesIt() {
        check(panels(2), .toggleBeside(.files), "*agent")
        check(panels(3), .toggleBeside(.git), "agent | *files")
        check(panels(4, focused: 2), .toggleBeside(.tasks), "*agent | (files / git)")
    }

    func testTwoCommandClicksCloseWhatTheFirstOpened() {
        check(panels(1), [.toggleBeside(.files), .focus(1), .toggleBeside(.files)], "*agent")
    }

    // MARK: «Close panel»

    /// «Close panel» on a tab on screen, or from the keyboard on the focused one, is the table's
    /// `close`: the focus to the panel that takes its space; the last panel does not close.
    func testClosingAPanelIsTheTablesClose() {
        check(panels(1), .closeFocusedPanel, "*agent")
        check(panels(2), .closeFocusedPanel, "*files")
        check(panels(3, focused: 1), .closeFocusedPanel, "agent | *git")
        check(panels(4, focused: 3), .closePanel(showing: .agent), "*tasks | (files / git)")
        check(panels(2), .closePanel(showing: .shell), "*agent | files", "a tab off screen closes nothing")
    }

    // MARK: The focus

    func testAClickInAPanelGivesItTheFocus() {
        for layout in everyLayout {
            for leaf in layout.leaves {
                let focused = layout.applying(.focus(leaf.id))
                XCTAssertEqual(focused.focus, leaf.id)
                XCTAssertEqual(focused.root, layout.root, "nothing else changes")
            }
        }
    }

    func testTheFocusMovesToTheNextPanel() {
        check(panels(4), .moveFocus(.right), "(agent / tasks) | (*files / git)")
        check(panels(4, focused: 3), .moveFocus(.left), "(agent / *tasks) | (files / git)")
        check(panels(4), .moveFocus(.down), "(agent / *tasks) | (files / git)")
        check(panels(4), .moveFocus(.up), "(*agent / tasks) | (files / git)")
    }

    // MARK: A drop on the panels

    /// A tab dropped on an edge of a panel is the table's `split` there, on its center its `join`:
    /// the panel it lands in takes the focus.
    func testADropIsTheTablesSplitOrJoin() {
        let files = panels(2).leafID(containing: .files)!
        check(panels(2), .drop(.git, on: PanelDropTarget(leaf: files, zone: .bottom)), "agent | (files / *git)")
        check(panels(2), .drop(.git, on: PanelDropTarget(leaf: files, zone: .center)), "agent | *git")
        check(panels(2), .drop(.agent, on: PanelDropTarget(leaf: files, zone: .right)), "files | *agent")
    }

    /// A tab dropped on the outer edge of the panels is the table's `splitRoot`.
    func testADropOnTheOuterEdgeIsTheTablesSplitRoot() {
        check(panels(2), .drop(.git, on: .root(.bottom)), "(agent | files) / *git")
    }

    // MARK: The agent's page

    func testAPageWithoutARequestTakesTheAgentsPanel() {
        check(panels(1), .placeWebPage(presentation: nil), "*web", "whole, not half of the session")
    }

    func testAPageAskedFullscreenTakesTheAgentsPanel() {
        var layout = panels(1)
        layout.split(.web, beside: 1, edge: .right)
        layout.moveFocus(to: 1)
        check(layout, .placeWebPage(presentation: "fullscreen"), "*web", "it leaves its panel")
    }

    /// The page goes where the table's `placeWebPage` puts it, beside the agent's panel when it
    /// asks for a split, and its panel takes the focus as the table says: the focus is only the
    /// model's, and the keyboard stays where the user left it.
    func testAPageIsTheTablesPlaceWebPage() {
        for layout in everyLayout {
            for presentation in [nil, "split", "fullscreen"] {
                let placed = layout.applying(.placeWebPage(presentation: presentation))
                XCTAssertEqual(placed.focusedTab, .web)
            }
        }
        check(panels(1), .placeWebPage(presentation: "split"), "agent | *web")
        check(panels(2, focused: 1), .placeWebPage(presentation: "split"), "agent | *web | files")
        check(panels(2, focused: 1), .placeWebPage(presentation: nil), "*web | files")
    }

    /// The page gone, the layout is what the session draws without it (`resolve`): its panel
    /// closes, the focus to the panel that takes its space when the page had it, and alone the
    /// agent comes back.
    func testClosingThePageClosesItsPanel() {
        func withPage(_ layout: PanelLayout, at index: Int) -> PanelLayout {
            var layout = layout
            layout.join(.web, into: layout.leaves[index].id)
            return layout
        }
        check(withPage(panels(2), at: 0), .closeWebPage, "*files")
        check(withPage(panels(1), at: 0), .closeWebPage, "*agent", "alone, the agent comes back")
        check(withPage(panels(3), at: 2), .closeWebPage, "agent | *files")
        var focusElsewhere = withPage(panels(3), at: 2)
        focusElsewhere.moveFocus(to: 1)
        check(focusElsewhere, .closeWebPage, "*agent | files", "the focus stays where it was")
        check(panels(2), .closeWebPage, "*agent | files")
        for layout in everyLayout {
            XCTAssertEqual(layout.applying(.closeWebPage), layout.resolve(hidden: [.web]))
        }
    }

    // MARK: Through the store

    private var suiteName = ""
    private var defaults: UserDefaults!

    override func setUpWithError() throws {
        suiteName = "SessionPanelActionsTests-\(UUID().uuidString)"
        defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
    }

    private func hidden(hasPage: Bool, hasGit: Bool = true) -> Set<SessionTab> {
        SessionTabRules(hasProject: true, isKoe: false, hasGitRepository: hasGit, hasWebPage: hasPage).hidden
    }

    /// Closing the page acts on what is saved: the page goes from the screen first (the tab is
    /// hidden without a page), and the next page is placed as a new one.
    func testClosingThePageTakesItOutOfTheSavedLayout() {
        let store = PanelLayoutStore(defaults: defaults)
        let session = UUID()
        store.apply(.placeWebPage(presentation: "split"), to: session, hiding: hidden(hasPage: true))
        XCTAssertEqual(written(store.drawn(session, hiding: hidden(hasPage: true))), "agent | *web")
        XCTAssertEqual(written(store.drawn(session, hiding: hidden(hasPage: false))), "*agent")
        store.apply(.closeWebPage, to: session, hiding: hidden(hasPage: false))
        XCTAssertEqual(written(store.savedLayout(of: session)), "*agent")
        store.apply(.placeWebPage(presentation: nil), to: session, hiding: hidden(hasPage: true))
        XCTAssertEqual(written(store.drawn(session, hiding: hidden(hasPage: true))), "*web")
    }

    /// The user's case: Koe's page open, the user on the Terminal tab, another session and back:
    /// placing the page on each show brought it back over the terminal. Each session keeps its
    /// panels.
    func testComingBackToASessionKeepsTheTabTheUserWasOn() {
        let store = PanelLayoutStore(defaults: defaults)
        let koe = UUID(), other = UUID()
        var arrivals = WebPageArrivals()
        func show(_ session: UUID, hasPage: Bool) {
            if arrivals.shows(session, hasPage: hasPage) {
                store.apply(.placeWebPage(presentation: nil), to: session, hiding: hidden(hasPage: hasPage))
            }
        }
        func main(_ session: UUID) -> SessionTab {
            store.drawn(session, hiding: hidden(hasPage: session == koe)).focusedTab
        }

        show(koe, hasPage: true)
        XCTAssertEqual(main(koe), .web, "a page open at launch is placed the first time")
        store.apply(.show(.shell), to: koe, hiding: hidden(hasPage: true))
        show(other, hasPage: false)
        store.apply(.toggleBeside(.files), to: other, hiding: hidden(hasPage: false))
        show(koe, hasPage: true)
        XCTAssertEqual(main(koe), .shell, "back on Koe, still on the terminal")
        XCTAssertEqual(written(store.drawn(other, hiding: hidden(hasPage: false))), "agent | *files",
                       "the other session keeps its split")

        // The agent opens a page again: it is placed, on screen or on the next show.
        if arrivals.agentAsked(for: koe, onScreen: koe, hasPage: true) {
            store.apply(.placeWebPage(presentation: nil), to: koe, hiding: hidden(hasPage: true))
        }
        XCTAssertEqual(main(koe), .web)
        store.apply(.show(.shell), to: koe, hiding: hidden(hasPage: true))
        show(other, hasPage: false)
        if arrivals.agentAsked(for: koe, onScreen: other, hasPage: true) {
            store.apply(.placeWebPage(presentation: nil), to: koe, hiding: hidden(hasPage: true))
        }
        show(koe, hasPage: true)
        XCTAssertEqual(main(koe), .web)
    }

    /// The user's case on the iPad: Koe's page open, the user on the Files tab, and Koe opens a
    /// page again. The engine clears the session's page before `webview.open`, and the device
    /// publishes it again after: that clearing may reach the iPad after the agent's request, or in
    /// the same drawing. Whatever the order, the page ends up in front, as the iPad's view does
    /// (`iPadContentView`: the request, the page that goes, the page that comes).
    func testTheAgentsPageComesToTheFrontWhateverTheOrderOfTheEnginesClearing() {
        enum Step { case asked, went, came }
        let orders: [String: [Step]] = [
            "the clearing first": [.went, .came, .asked],
            "the request, then the clearing": [.asked, .went, .came],
            "the clearing in the request's drawing": [.went, .asked, .came],
        ]
        for (name, steps) in orders {
            let store = PanelLayoutStore(defaults: defaults)
            let koe = UUID()
            var arrivals = WebPageArrivals()
            var hasPage = true
            func place() { store.apply(.placeWebPage(presentation: nil), to: koe, hiding: hidden(hasPage: hasPage)) }
            if arrivals.shows(koe, hasPage: true) { place() }
            store.apply(.show(.files), to: koe, hiding: hidden(hasPage: true))
            XCTAssertEqual(store.drawn(koe, hiding: hidden(hasPage: true)).focusedTab, .files, name)
            for step in steps {
                switch step {
                case .asked:
                    if arrivals.agentAsked(for: koe, onScreen: koe, hasPage: hasPage) { place() }
                case .went:
                    hasPage = false
                    arrivals.pageWent(koe)
                    store.apply(.closeWebPage, to: koe, hiding: hidden(hasPage: false))
                case .came:
                    hasPage = true
                    if arrivals.shows(koe, hasPage: true) { place() }
                }
            }
            XCTAssertEqual(store.drawn(koe, hiding: hidden(hasPage: true)).focusedTab, .web, name)
        }
    }

    /// The user's case on the iPad: Koe's page in front, and Koe opens another. The engine leaves
    /// the session's page until the device publishes the new one, so the page never goes: the
    /// agent's request finds the Web panel on screen and the panels stay as they are, beside the
    /// agent or alone; the new page loads in that panel.
    func testANewPageWithTheWebOnScreenChangesNoPanel() {
        for (name, presentation) in [("beside the agent", "split"), ("alone", "fullscreen")] {
            let store = PanelLayoutStore(defaults: defaults)
            let koe = UUID()
            var arrivals = WebPageArrivals()
            if arrivals.agentAsked(for: koe, onScreen: koe, hasPage: true) {
                store.apply(.placeWebPage(presentation: presentation), to: koe, hiding: hidden(hasPage: true))
            }
            let before = store.drawn(koe, hiding: hidden(hasPage: true))
            XCTAssertEqual(before.focusedTab, .web, name)
            if arrivals.agentAsked(for: koe, onScreen: koe, hasPage: true) {
                store.apply(.placeWebPage(presentation: nil), to: koe, hiding: hidden(hasPage: true))
            }
            XCTAssertEqual(written(store.drawn(koe, hiding: hidden(hasPage: true))), written(before), name)
        }
    }

    /// A gesture acts on what is drawn: hiding Git saves nothing, and with Git hidden a tap
    /// changes the one panel on screen.
    func testGesturesActOnWhatIsDrawn() {
        let store = PanelLayoutStore(defaults: defaults)
        let session = UUID()
        store.apply(.toggleBeside(.git), to: session, hiding: hidden(hasPage: false))
        store.apply(.focus(1), to: session, hiding: hidden(hasPage: false))
        XCTAssertEqual(written(store.drawn(session, hiding: hidden(hasPage: false, hasGit: false))), "*agent")
        XCTAssertEqual(written(store.savedLayout(of: session)), "*agent | git", "hiding saves nothing")
        store.apply(.show(.agent), to: session, hiding: hidden(hasPage: false, hasGit: false))
        XCTAssertEqual(written(store.savedLayout(of: session)), "*agent | git", "a gesture that changes nothing saves nothing")
        store.apply(.show(.files), to: session, hiding: hidden(hasPage: false, hasGit: false))
        XCTAssertEqual(written(store.savedLayout(of: session)), "*files")
    }
}
