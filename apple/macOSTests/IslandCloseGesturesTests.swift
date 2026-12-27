// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The island's crosses on the session's saved panels (`PanelLayoutStore.closeTerminal` and
/// `closeWebPage`), as the Mac and the iPad call them: «Cerrar terminal» closes the shell in the
/// engine (here a double that records it) and its panel, the agent taking its place when it was
/// the only one; «Cerrar la página» closes the page and takes it out of the layout.
final class IslandCloseGesturesTests: XCTestCase {
    private var suiteName = ""
    private var defaults: UserDefaults!
    private let session = UUID()

    override func setUpWithError() throws {
        suiteName = "IslandCloseGesturesTests-\(UUID().uuidString)"
        defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
    }

    /// The engine's side of the gesture: what was closed there, in order.
    private final class EngineDouble {
        var closed: [String] = []
        func closeShell() { closed.append("shell") }
        func closePage() { closed.append("page") }
    }

    /// The agent on the left and `tab` on the right, with the focus.
    private func agentBeside(_ tab: SessionTab) -> PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(tab, beside: 1, edge: .right)
        return layout
    }

    func testClosingTheTerminalBesideTheAgentClosesTheShellAndItsPanel() throws {
        let store = PanelLayoutStore(defaults: defaults)
        let before = agentBeside(.shell)
        store.set(before, for: session)
        XCTAssertEqual(store.savedLayout(of: session).focusedTab, .shell)
        let engine = EngineDouble()

        store.closeTerminal(of: session, hiding: [], stopShell: engine.closeShell)

        XCTAssertEqual(engine.closed, ["shell"], "the shell stops in the engine")
        let after = store.savedLayout(of: session)
        XCTAssertEqual(after.leaves.count, 1, "its panel closed")
        XCTAssertEqual(after.focusedTab, .agent)
        XCTAssertFalse(after.shownTabs.contains(.shell))
    }

    func testClosingTheTerminalAloneLeavesTheAgentInItsPlace() throws {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(PanelLayout(root: .leaf(PanelLeaf(id: 1, tabs: [.shell], active: .shell)), focus: 1), for: session)
        let engine = EngineDouble()

        store.closeTerminal(of: session, hiding: [], stopShell: engine.closeShell)

        XCTAssertEqual(engine.closed, ["shell"])
        let after = store.savedLayout(of: session)
        XCTAssertEqual(after.leaves.count, 1, "the last panel does not close")
        XCTAssertEqual(after.focusedTab, .agent, "the agent takes the shell's place")
        XCTAssertEqual(after.leaves.first?.tabs, [.agent])
    }

    func testClosingThePageClosesItAndTakesItOutOfTheLayout() throws {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(agentBeside(.web), for: session)
        let engine = EngineDouble()

        store.closeWebPage(of: session, hiding: [], closePage: engine.closePage)

        XCTAssertEqual(engine.closed, ["page"], "the page closes, without asking")
        let after = store.savedLayout(of: session)
        XCTAssertEqual(after, .agentAlone, "the page's panel went with it")
        XCTAssertFalse(after.leaves.flatMap(\.tabs).contains(.web))
    }

    func testClosingTheOnlyPanelsPageLeavesTheAgent() throws {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(PanelLayout(root: .leaf(PanelLeaf(id: 1, tabs: [.web], active: .web)), focus: 1), for: session)

        store.closeWebPage(of: session, hiding: [], closePage: {})

        let after = store.savedLayout(of: session)
        XCTAssertEqual(after.leaves.count, 1)
        XCTAssertNotEqual(after.focusedTab, .web)
    }
}
