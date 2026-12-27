// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import XCTest
@testable import iOS

#if DEBUG
@MainActor
final class iPadSidebarTests: XCTestCase {
    /// The sidebar in a window of its own, with the demo's projects.
    private func mountSidebar(_ filter: SharedSessionListFilter) throws -> (AppState, UIWindow) {
        try SessionListWindow.mount(filter) { _ in
            iPadSidebarView(selectedProjectId: .constant(nil), deviceConnectionState: .disconnected, openSession: { _ in })
        }
    }

    /// The row of a project wears the bell while the row of one of its sessions does, so a project
    /// not entered says that it needs the person.
    func testAProjectRowHasTheBellOfItsSessions() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let saved = UserDefaults.standard.object(forKey: "sessionListFilter")
        defer { UserDefaults.standard.set(saved, forKey: "sessionListFilter") }
        let previous = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }.first
        let (state, window) = try mountSidebar(.projects)
        defer { window.isHidden = true; previous?.makeKey() }

        func bells() -> Int {
            AccessibilityProbe.elements(window).filter { SessionListWindow.bellLabels.contains($0.accessibilityLabel ?? "") }.count
        }
        func waitFor(_ count: Int, file: StaticString = #filePath, line: UInt = #line) async throws {
            for _ in 0..<250 where bells() != count { try await Task.sleep(for: .milliseconds(20)) }
            XCTAssertEqual(bells(), count, file: file, line: line)
        }
        for _ in 0..<250 where !AccessibilityProbe.elements(window)
            .contains(where: { $0.accessibilityLabel?.contains(DemoText.Names.recipes) == true }) {
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTAssertEqual(bells(), 0)
        state.updateSession(DemoContent.Ids.recipesApi) { $0.agentFinishedWhileAway = true }
        try await waitFor(1)
        state.updateSession(DemoContent.Ids.recipesApi) { $0.agentFinishedWhileAway = false }
        try await waitFor(0)
        let board = UUID()
        defer { EngineWaitingBoard.shared.forget(board) }
        for (reason, count) in SessionListWindow.waits {
            SessionListWindow.wait(DemoContent.Ids.recipesApi, for: reason, on: board)
            try await waitFor(count)
        }
    }

    /// In «Activas» two projects are as close as two sessions of one of them.
    func testActiveProjectsAreAsCloseAsTheirSessions() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let saved = UserDefaults.standard.object(forKey: "sessionListFilter")
        defer { UserDefaults.standard.set(saved, forKey: "sessionListFilter") }
        let previous = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }.first
        let (_, window) = try mountSidebar(.active)
        defer { window.isHidden = true; previous?.makeKey() }

        func cells(_ view: UIView) -> [UICollectionViewCell] {
            if let list = view as? UICollectionView { return list.visibleCells.sorted { $0.frame.minY < $1.frame.minY } }
            return view.subviews.flatMap(cells)
        }
        // The recipes project's two sessions, then the main session of each of the next two.
        let names = [DemoText.Names.recipes, DemoText.Names.recipesApi, DemoText.Names.shop, DemoText.Names.travel]
        func tops() -> [CGFloat] {
            let rows = cells(window)
            return names.compactMap { name in
                rows.first { cell in
                    AccessibilityProbe.elements(cell).contains { ($0.accessibilityLabel ?? "").components(separatedBy: ", ").contains(name) }
                }?.frame.minY
            }
        }
        for _ in 0..<250 where tops().count != names.count { try await Task.sleep(for: .milliseconds(20)) }
        let found = tops()
        XCTAssertEqual(found.count, names.count)
        let steps = zip(found.dropFirst(), found).map { $0 - $1 }
        for step in steps.dropFirst() { XCTAssertEqual(step, steps[0], accuracy: 1, "\(steps)") }
    }
}
#endif
