// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
#if os(iOS)
@testable import iOS
#else
@testable import KoeCode
#endif

final class PanelKeyboardTests: XCTestCase {
    func testOnlyUserActivationTargetsTheResultingPanel() throws {
        let session = UUID()
        let name = "PanelKeyboardTests-\(session)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let store = PanelLayoutStore(defaults: defaults)
        let agent = PanelLayout.agentAlone.focus
        let cases: [(SessionPanelAction, PanelActionSource, SessionTab?)] = [
            (.split(.shell, edge: .right), .user, .shell),
            (.moveFocus(.left), .shortcut, .agent),
            (.show(.shell), .user, .shell),
            (.show(.shell), .user, .shell),
            (.focus(agent), .user, nil),
            (.drop(.files, on: .panel(agent, .center)), .user, .files),
            (.splitRoot(.web, edge: .bottom), .user, .web),
            (.closeFocusedPanel, .shortcut, .shell),
            (.show(.agent), .automatic, nil),
            (.placeWebPage(presentation: nil), .automatic, nil),
            (.closeWebPage, .automatic, nil)
        ]
        for (action, source, expected) in cases {
            store.apply(action, to: session, hiding: [], source: source)
            XCTAssertEqual(store.keyboardRequest?.tab, expected, "\(action)")
            if let expected {
                XCTAssertEqual(store.drawn(session, hiding: []).focusedTab, expected)
                XCTAssertEqual(store.keyboardRequest?.session, session)
            }
        }
    }
}
