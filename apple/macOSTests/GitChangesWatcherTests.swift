// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The watch that keeps the iPad's Git viewer and the iPhone's Git screen fresh: a burst of
/// changes becomes one status check, and the view reloads only when that status moved.
@MainActor
final class GitChangesWatcherTests: XCTestCase {
    private let repo = URL(fileURLWithPath: "/tmp/repo", isDirectory: true)

    func testOnlyTheMatchingUnicodeRepositoryReloads() {
        let registry = EngineGitDiffRegistry()
        let id = UUID()
        var reloads = 0
        let token = registry.addWatcher(sessionId: id, repoRoot: URL(enginePath: "/é", isDirectory: true)) {
            reloads += 1
        }
        defer { token.stop() }
        registry.handleGitStateChanged(sessionId: id, repoRoot: URL(enginePath: "/e\u{301}"))
        XCTAssertEqual(reloads, 0)
        registry.handleGitStateChanged(sessionId: id, repoRoot: URL(enginePath: "/é"))
        XCTAssertEqual(reloads, 1)
    }

    func testBurstReloadsOnce() async throws {
        let source = WatchSource()
        let watcher = GitChangesWatcher()
        var reloads = 0
        watcher.watch(source, repo: repo) { reloads += 1 }

        source.status = "a"
        for _ in 0..<5 { source.fire() }
        try await Task.sleep(for: .milliseconds(500))

        XCTAssertEqual(reloads, 1)
        XCTAssertEqual(source.statusReads, 1)
        watcher.stop()
    }

    func testUnchangedStatusDoesNotReload() async throws {
        let source = WatchSource()
        let watcher = GitChangesWatcher()
        var reloads = 0
        watcher.watch(source, repo: repo) { reloads += 1 }
        // The view loaded this state itself, after the user's own action.
        source.status = "a"
        watcher.record("a")

        source.fire()
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(reloads, 0)

        source.status = "b"
        source.fire()
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(reloads, 1)

        watcher.forget()
        source.fire()
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(reloads, 2)
        watcher.stop()
    }

    func testPausedAndStoppedWatchesDoNotReload() async throws {
        let source = WatchSource()
        let watcher = GitChangesWatcher()
        var reloads = 0
        source.paused = true
        watcher.watch(source, repo: repo, isPaused: { source.paused }) { reloads += 1 }
        source.status = "a"

        source.fire()
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(reloads, 0)

        source.paused = false
        source.fire()
        watcher.stop()
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(reloads, 0)
        XCTAssertTrue(source.stopped)
    }
}

@MainActor
private final class WatchSource: GitDiffDataSource {
    var status = ""
    var paused = false
    var statusReads = 0
    var stopped = false
    private var onChange: (@MainActor () -> Void)?

    func fire() { onChange?() }

    func statusFingerprint(repo: URL) async -> String {
        statusReads += 1
        return status
    }

    func watchChanges(repo: URL, onChange: @escaping @MainActor () -> Void) -> GitDiffWatchToken? {
        self.onChange = onChange
        return Token { [weak self] in
            self?.stopped = true
            self?.onChange = nil
        }
    }

    func repositories(workingDirectory: URL) async -> [WorkspaceRepo] { [] }
    func currentBranch(repo: URL) async -> String? { nil }
    func loadAllChanges(repo: URL) async -> GitChanges { GitChanges(staged: [], unstaged: [], untracked: []) }
    func loadCommitChanges(sha: String, repo: URL) async -> [DiffFile] { [] }
    func commitSubject(sha: String, repo: URL) async -> String? { nil }
    func fileContent(_ kind: GitFileContentKind, path: String, repo: URL) async -> GitFileContent { .missing }
    func saveFileContent(path: String, repo: URL, content: String, replacing version: String?) async -> FileWriteOutcome { .saved() }
    func perform(_ action: GitDiffAction, repo: URL) async {}
    func commit(message: String, repo: URL) async throws -> String { "" }

    private final class Token: GitDiffWatchToken {
        let onStop: () -> Void
        init(onStop: @escaping () -> Void) { self.onStop = onStop }
        func stop() { onStop() }
    }
}
