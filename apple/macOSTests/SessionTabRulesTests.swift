// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The tabs a session hides (`SessionTabRules`), the one rule of the Mac, the iPad and a remote
/// engine's sessions on the Mac (`ProjectPathActions.remoteUnavailableTabs`).
@MainActor
final class SessionTabRulesTests: XCTestCase {
    private func remote(hasProject: Bool, isKoe: Bool, hasGitRepository: Bool? = true,
                        hasWebPage: Bool = false) -> Set<SessionTab> {
        SessionTabRules(hasProject: hasProject, isKoe: isKoe, hasGitRepository: hasGitRepository,
                        hasWebPage: hasWebPage, unavailable: ProjectPathActions.remoteUnavailableTabs).hidden
    }

    func testARemoteProjectSessionHidesTheLocalOnlyTab() {
        let hidden = remote(hasProject: true, isKoe: false)
        XCTAssertTrue(hidden.contains(.mcp))
        XCTAssertTrue(hidden.contains(.web), "no page open")
        // The tabs that work on the engine of the project stay.
        for tab in [SessionTab.agent, .shell, .files, .git, .tasks, .plan, .context] {
            XCTAssertFalse(hidden.contains(tab), "\(tab) should be shown")
        }
        XCTAssertTrue(hidden.contains(.knowledge), "the global knowledge base is Koe's")
    }

    /// The agent of a remote engine opened a page: its Web tab shows, as a local session's.
    func testARemoteSessionShowsItsWebTabWhileItHasAPage() {
        XCTAssertFalse(ProjectPathActions.remoteUnavailableTabs.contains(.web))
        XCTAssertFalse(remote(hasProject: true, isKoe: false, hasWebPage: true).contains(.web))
        XCTAssertFalse(remote(hasProject: false, isKoe: false, hasWebPage: true).contains(.web))
    }

    func testARemoteSessionWithoutAProjectHasNoProjectTabs() {
        let hidden = remote(hasProject: false, isKoe: false)
        XCTAssertTrue(hidden.isSuperset(of: [.plan, .context, .tasks, .sessions, .mcp]))
        XCTAssertFalse(hidden.contains(.shell))
        XCTAssertFalse(hidden.contains(.files))
        XCTAssertFalse(hidden.contains(.git))
        XCTAssertFalse(hidden.contains(.agent))
    }

    func testARemoteKoeShowsItsEnginesKnowledge() {
        let hidden = remote(hasProject: false, isKoe: true)
        XCTAssertFalse(hidden.contains(.knowledge))
        XCTAssertFalse(hidden.contains(.shell))
        XCTAssertTrue(hidden.contains(.mcp))
    }

    /// Koe's folder is no repository and Koe has no project: its chat, its files (its memory
    /// and its reports), its terminal and the knowledge base, nothing else.
    func testKoeShowsChatFilesTerminalAndKnowledge() {
        let hidden = SessionTabRules(hasProject: false, isKoe: true, hasGitRepository: false,
                                     hasWebPage: false).hidden
        let shown = Set(SessionTab.allCases).subtracting(hidden)
        XCTAssertEqual(shown, [.agent, .files, .shell, .knowledge])
    }

    /// Git shows once the engine says the folder holds a repository, not before.
    func testGitWaitsForTheEnginesAnswer() {
        for (answer, hides) in [(Bool?.none, true), (false, true), (true, false)] {
            let hidden = SessionTabRules(hasProject: true, isKoe: false, hasGitRepository: answer,
                                         hasWebPage: false).hidden
            XCTAssertEqual(hidden.contains(.git), hides, "\(String(describing: answer))")
        }
    }

    /// What an app cannot offer stays hidden even where the session would show it.
    func testUnavailableTabsStayHidden() {
        let hidden = SessionTabRules(hasProject: true, isKoe: true, hasGitRepository: true, hasWebPage: true,
                                     unavailable: [.mcp, .plan]).hidden
        XCTAssertTrue(hidden.isSuperset(of: [.mcp, .plan]))
        XCTAssertFalse(hidden.contains(.web))
        XCTAssertFalse(hidden.contains(.context))
    }

    /// The agent tab is never hidden, so a hidden selection always has somewhere to fall back.
    func testTheAgentTabIsAlwaysShown() {
        for hasProject in [true, false] {
            for isKoe in [true, false] {
                XCTAssertFalse(SessionTabRules(hasProject: hasProject, isKoe: isKoe, hasGitRepository: nil,
                                               hasWebPage: false, unavailable: [.agent]).hidden.contains(.agent))
            }
        }
    }
}
