// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// Compact mode (`PanelMinimums.isCompact`, `PanelPlacement`): when a session's panels do not fit,
/// in either axis, only the focused one is drawn, whole, and the others stay mounted under it. The
/// saved layout does not change, and the tree is back as soon as it fits again.
final class PanelCompactModeTests: XCTestCase {
    /// The agent on the left, Files over the shell on the right, the focus on Files. It needs
    /// 280 + 1 + 240 across (the shell is the wider of the column) and 160 + 1 + 120 down (the
    /// column is taller than the agent's 200).
    private var threePanels: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        if let files = layout.leafID(containing: .files) {
            layout.split(.shell, beside: files, edge: .bottom)
            layout.moveFocus(to: files)
        }
        return layout
    }

    private func items(_ layout: PanelLayout, _ width: CGFloat, _ height: CGFloat) -> [PanelPlacement] {
        PanelPlacement.items(of: layout, in: CGRect(x: 0, y: 0, width: width, height: height))
    }

    /// Each item: a drawn leaf by its tab and size, a covered one in brackets, a divider as «|».
    private func drawn(_ items: [PanelPlacement]) -> [String] {
        items.map { item in
            switch item {
            case .leaf(let leaf, let frame): return "\(leaf.active.rawValue) \(Int(frame.width.rounded()))x\(Int(frame.height.rounded()))"
            case .covered(let leaf, _): return "(\(leaf.active.rawValue))"
            case .divider: return "|"
            }
        }
    }

    func testTheTreeIsCompactBelowItsMinimumInEitherAxis() {
        let layout = threePanels
        XCTAssertEqual(PanelMinimums.size(of: layout), CGSize(width: 521, height: 281))
        XCTAssertFalse(PanelMinimums.isCompact(layout, in: CGSize(width: 521, height: 281)))
        XCTAssertTrue(PanelMinimums.isCompact(layout, in: CGSize(width: 520, height: 281)))
        XCTAssertTrue(PanelMinimums.isCompact(layout, in: CGSize(width: 521, height: 280)))
        XCTAssertTrue(PanelMinimums.isCompact(layout, in: .zero))
    }

    func testAboveTheThresholdTheTreeIsDrawn() {
        XCTAssertEqual(drawn(items(threePanels, 1001, 601)),
                       ["agent 500x601", "|", "files 500x300", "|", "shell 500x300"])
        XCTAssertEqual(drawn(items(threePanels, 521, 281)),
                       ["agent 280x281", "|", "files 240x160", "|", "shell 240x120"])
    }

    /// Below it, the focused panel fills the container, without dividers; the others are still
    /// there, covered, with the same keys, so their views are the same ones.
    func testBelowTheThresholdOnlyTheFocusedPanelIsDrawn() {
        let layout = threePanels
        let compact = items(layout, 520, 600)
        XCTAssertEqual(drawn(compact), ["(agent)", "(shell)", "files 520x600"])
        XCTAssertEqual(drawn(items(layout, 900, 200)), ["(agent)", "(shell)", "files 900x200"])
        let keys = { (items: [PanelPlacement]) in Set(items.filter { !$0.isDivider }.map(\.id)) }
        XCTAssertEqual(keys(compact), keys(items(layout, 1001, 601)))
        var agent = layout
        agent.moveFocus(to: 1)
        XCTAssertEqual(drawn(items(agent, 520, 600)), ["(files)", "(shell)", "agent 520x600"])
    }

    /// A single panel is never compact: it is drawn whole, whatever the size.
    func testASinglePanelIsNeverCompact() {
        XCTAssertFalse(PanelMinimums.isCompact(.agentAlone, in: CGSize(width: 100, height: 100)))
        XCTAssertEqual(drawn(items(.agentAlone, 100, 100)), ["agent 100x100"])
    }

    /// No split fits where the layout does not fit already.
    func testNothingSplitsInCompactMode() throws {
        let layout = threePanels
        let files = try XCTUnwrap(layout.leafID(containing: .files))
        XCTAssertFalse(PanelMinimums.canSplit(files, toward: .bottom, with: .tasks, in: layout,
                                              size: CGSize(width: 520, height: 2000)))
        XCTAssertTrue(PanelMinimums.canSplit(files, toward: .bottom, with: .tasks, in: layout,
                                             size: CGSize(width: 521, height: 2000)))
    }

    /// Drawing in compact mode writes nothing: the store keeps the layout as it was. The tab bar
    /// still works (`show`): a tab in a covered panel gives it the focus, so it is the one drawn,
    /// and a tab off screen opens in the focused panel. When room comes back, the tree is drawn as
    /// before, with only what the user changed.
    func testTheSavedLayoutIsTheSameBeforeAndAfter() throws {
        let suite = "PanelCompactModeTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = PanelLayoutStore(defaults: defaults)
        let session = UUID()
        store.set(threePanels, for: session)
        let saved = defaults.dictionary(forKey: PanelLayoutStore.defaultsKey) as? [String: Data]
        let before = drawn(items(store.drawn(session, hiding: []), 1001, 601))

        _ = items(store.drawn(session, hiding: []), 400, 300)
        XCTAssertEqual(store.savedLayout(of: session), threePanels)
        XCTAssertEqual(defaults.dictionary(forKey: PanelLayoutStore.defaultsKey) as? [String: Data], saved)

        store.apply(.show(.shell), to: session, hiding: [])
        XCTAssertEqual(drawn(items(store.drawn(session, hiding: []), 400, 300)), ["(agent)", "(files)", "shell 400x300"])
        store.apply(.show(.git), to: session, hiding: [])
        XCTAssertEqual(drawn(items(store.drawn(session, hiding: []), 400, 300)), ["(agent)", "(files)", "git 400x300"])
        store.apply(.show(.files), to: session, hiding: [])
        XCTAssertEqual(drawn(items(store.drawn(session, hiding: []), 400, 300)), ["(agent)", "(git)", "files 400x300"])

        var expected = threePanels
        expected.show(.shell)
        expected.show(.git)
        expected.show(.files)
        XCTAssertEqual(store.savedLayout(of: session), expected, "only the tab bar's operations changed it")
        XCTAssertEqual(drawn(items(store.drawn(session, hiding: []), 1001, 601)),
                       before.map { $0 == "shell 500x300" ? "git 500x300" : $0 })
    }
}

private extension PanelPlacement {
    var isDivider: Bool {
        if case .divider = self { return true }
        return false
    }
}
