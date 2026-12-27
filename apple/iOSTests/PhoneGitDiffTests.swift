// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit
import XCTest
@testable import iOS

/// A new file open in the iPhone's Git shows what the agent writes in it.
@MainActor
final class PhoneGitDiffTests: XCTestCase {
    func testAnOpenNewFileFollowsTheAgent() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let source = Source()
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 400, height: 600))
        window.rootViewController = UIHostingController(rootView: PhoneGitDiffView(
            ref: PhoneGitFileRef(untracked: "notes.txt"), repo: URL(fileURLWithPath: "/recetas", isDirectory: true), dataSource: source))
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        func shows(_ line: String) async throws -> Bool {
            for _ in 0..<250 {
                if AccessibilityProbe.elements(window).contains(where: { $0.accessibilityLabel == line }) { return true }
                try await Task.sleep(for: .milliseconds(20))
            }
            return false
        }
        var isShown = try await shows("+first")
        XCTAssertTrue(isShown)
        source.text = "second"
        source.onChange?()
        isShown = try await shows("+second")
        XCTAssertTrue(isShown)
    }
}

@MainActor
private final class Source: GitDiffDataSource {
    var text = "first"
    var onChange: (@MainActor () -> Void)?

    func fileContent(_ kind: GitFileContentKind, path: String, repo: URL) async -> GitFileContent { .text(text, version: text) }
    func statusFingerprint(repo: URL) async -> String { text }

    func watchChanges(repo: URL, onChange: @escaping @MainActor () -> Void) -> GitDiffWatchToken? {
        self.onChange = onChange
        return Token()
    }

    func repositories(workingDirectory: URL) async -> [WorkspaceRepo] { [] }
    func currentBranch(repo: URL) async -> String? { nil }
    func loadAllChanges(repo: URL) async -> GitChanges { GitChanges(staged: [], unstaged: [], untracked: []) }
    func loadCommitChanges(sha: String, repo: URL) async -> [DiffFile] { [] }
    func commitSubject(sha: String, repo: URL) async -> String? { nil }
    func saveFileContent(path: String, repo: URL, content: String, replacing version: String?) async -> FileWriteOutcome { .saved() }
    func perform(_ action: GitDiffAction, repo: URL) async {}
    func commit(message: String, repo: URL) async throws -> String { "" }

    private final class Token: GitDiffWatchToken {
        func stop() {}
    }
}
