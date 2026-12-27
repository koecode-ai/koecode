// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import XCTest
@testable import iOS

#if DEBUG
@MainActor
final class iPhoneSessionListTests: XCTestCase {
    /// A session whose agent finished while the person was away has the bell on its row, and so
    /// does the row of its project, until the session is seen; one that waits, until it is answered.
    func testTheRowsOfASessionAndItsProjectHaveTheBell() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let saved = UserDefaults.standard.object(forKey: "sessionListFilter")
        defer { UserDefaults.standard.set(saved, forKey: "sessionListFilter") }
        let previous = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }.first
        defer { previous?.makeKey() }

        // «Proyectos» shows the project's row, «Activas» the session's own.
        for (filter, name) in [(SharedSessionListFilter.projects, DemoText.Names.recipes), (.active, DemoText.Names.recipesApi)] {
            let (state, window) = try SessionListWindow.mount(filter) {
                SessionSelectionView(host: $0, selectedProjectId: .constant(nil))
            }
            defer { window.isHidden = true }

            func rows() -> [String] { AccessibilityProbe.elements(window).compactMap(\.accessibilityLabel) }
            func belled() -> [String] { 
                rows().filter { row in SessionListWindow.bellLabels.contains(where: row.contains) }
            }
            func waitUntil(_ done: () -> Bool) async throws {
                for _ in 0..<250 where !done() { try await Task.sleep(for: .milliseconds(20)) }
            }
            try await waitUntil { rows().contains { $0.contains(name) } }
            XCTAssertEqual(belled(), [])

            state.updateSession(DemoContent.Ids.recipesApi) { $0.agentFinishedWhileAway = true }
            try await waitUntil { !belled().isEmpty }
            XCTAssertEqual(belled().count, 1, "\(filter): \(rows())")
            XCTAssertTrue(belled().first?.contains(name) == true, "\(filter): \(rows())")

            state.activeSessionId = DemoContent.Ids.recipesApi
            try await waitUntil { belled().isEmpty }
            XCTAssertEqual(belled(), [])

            let board = UUID()
            defer { EngineWaitingBoard.shared.forget(board) }
            for (reason, count) in SessionListWindow.waits {
                SessionListWindow.wait(DemoContent.Ids.recipesApi, for: reason, on: board)
                try await waitUntil { belled().count == count }
                XCTAssertEqual(belled().count, count, "\(filter), \(reason): \(rows())")
                XCTAssertTrue(belled().allSatisfy { $0.contains(name) }, "\(filter), \(reason): \(rows())")
            }
        }
    }
}
#endif
