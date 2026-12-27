// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Abstraction of the Git viewer's data source. The views (`GitDiffSplitView` and friends) are
// identical on macOS and iOS, and on both the data comes from the engine: `EngineGitDiffDataSource`
// makes one `git.*` call per operation and parses the raw diffs with `GitDiffParser`.
//
// All operations are async: each one waits for the engine's response.

import Foundation

/// Which version of a file's content the diff viewer asks for.
public enum GitFileContentKind {
    /// The version in HEAD (the working tree's "before" side).
    case head
    /// The content in the working directory (the "after" side).
    case working
    /// The version in the commit's parent (`<sha>^:path`, the "before" side).
    case commitParent(sha: String)
    /// The version after the commit (`<sha>:path`, the "after" side).
    case commit(sha: String)
}

/// A file's text in one version.
public enum GitFileContent: Equatable, Sendable {
    /// `version` is what the working directory's file was at this read, for `saveFileContent`; nil
    /// for the other kinds and when the source gives none.
    case text(String, version: String? = nil)
    /// The file does not exist on that side: one added or deleted.
    case missing
    /// It could not be read, or it is too large.
    case unreadable

    var text: String? { if case .text(let text, _) = self { text } else { nil } }
    var version: String? { if case .text(_, let version) = self { version } else { nil } }
}

/// The changes to Git's state the view can ask for.
public enum GitDiffAction {
    case stageFile(path: String)
    case unstageFile(path: String)
    case stageAll(pathspec: String?)
    case unstageAll(pathspec: String?)
    case discardFile(path: String)
    case removeUntrackedFile(path: String)
    case discardAll(pathspec: String?)
}

/// What starting to watch a repository returns. The caller keeps it and calls `stop()` when the view
/// goes away or changes repository.
public protocol GitDiffWatchToken: AnyObject {
    func stop()
}

/// The Git viewer's data source. Implementations decide how to run the operations. Each `repo` is a
/// repository's root on the engine's computer; on another device it is only an identifier.
@MainActor
public protocol GitDiffDataSource: AnyObject {
    /// The Git repositories in the session's workspace.
    func repositories(workingDirectory: URL) async -> [WorkspaceRepo]

    /// The current branch; `nil` outside a repository.
    func currentBranch(repo: URL) async -> String?

    /// The working tree's changes by category. When they could not be read it throws, with the reason
    /// worded for the user: that is not a repository without changes.
    func loadAllChanges(repo: URL) async throws -> GitChanges

    /// Quick fingerprint of the repository's state, to skip redundant refreshes.
    func statusFingerprint(repo: URL) async -> String

    /// The files changed by a commit.
    func loadCommitChanges(sha: String, repo: URL) async -> [DiffFile]

    /// First line of a commit's message.
    func commitSubject(sha: String, repo: URL) async -> String?

    /// A file's content in the given version; `nil` if it does not exist there (a new file, one the
    /// commit deleted).
    func fileContent(_ kind: GitFileContentKind, path: String, repo: URL) async -> GitFileContent

    /// Writes edited content to the working tree; with `version`, only over that one.
    func saveFileContent(path: String, repo: URL, content: String, replacing version: String?) async -> FileWriteOutcome

    func perform(_ action: GitDiffAction, repo: URL) async

    /// Commits what is staged with `message` and returns the new commit's sha. A refusal
    /// (nothing staged, a hook, no git identity) throws with the reason worded for the user.
    func commit(message: String, repo: URL) async throws -> String

    /// Starts watching the repository. The handler runs on the main thread when Git's state may have
    /// changed; debouncing and comparing fingerprints are the caller's. Returns `nil` if this source
    /// cannot watch.
    func watchChanges(repo: URL, onChange: @escaping @MainActor () -> Void) -> GitDiffWatchToken?
}

/// When the viewer's Commit button may act: something staged and a message that is not blank.
/// The message goes to git trimmed, so a message of only spaces counts as empty.
public enum GitCommitRules {
    public static func message(_ raw: String) -> String? {
        raw.trimmedNonBlank
    }

    public static func canCommit(stagedCount: Int, message raw: String, isCommitting: Bool = false) -> Bool {
        stagedCount > 0 && message(raw) != nil && !isCommitting
    }
}

extension GitDiffDataSource {
    /// A repository's branch and working-tree changes, read in parallel: what the iPad viewer
    /// and the iPhone's Git screen load and reload.
    func workingTree(repo: URL) async throws -> (branch: String?, changes: GitChanges) {
        async let branch = currentBranch(repo: repo)
        async let changes = loadAllChanges(repo: repo)
        return try await (branch, changes)
    }
}

/// Keeps a Git view fresh from the data source's watch. A burst of changes (a checkout, an
/// agent writing many files) becomes one status check 200 ms after the last one, and the view
/// reloads only when that status moved: Git's own writes, such as `index.lock`, change nothing
/// the view shows.
@MainActor
final class GitChangesWatcher {
    private var token: GitDiffWatchToken?
    private var pending: Task<Void, Never>?
    /// The status of what the view shows. A view that reloads on its own (after a stage, say)
    /// records it with `record(_:)`, so the watch does not reload the same state again.
    /// Nil when what it shows is not known to be up to date.
    private var fingerprint: String?

    /// Starts watching `repo`, replacing any earlier watch. `isPaused` is asked on each change:
    /// a view showing a fixed snapshot, such as a commit, skips the reload.
    func watch(_ dataSource: GitDiffDataSource, repo: URL,
               isPaused: @escaping @MainActor () -> Bool = { false },
               reload: @escaping @MainActor () async -> Void) {
        stop()
        token = dataSource.watchChanges(repo: repo) { [weak self] in
            guard let self, !isPaused() else { return }
            self.pending?.cancel()
            self.pending = Task { [weak self] in
                try? await Task.sleep(for: .milliseconds(200))
                guard !Task.isCancelled else { return }
                let status = await dataSource.statusFingerprint(repo: repo)
                guard !Task.isCancelled, let self, status != self.fingerprint else { return }
                self.fingerprint = status
                await reload()
            }
        }
    }

    func stop() {
        pending?.cancel()
        pending = nil
        token?.stop()
        token = nil
    }

    func record(_ fingerprint: String) { self.fingerprint = fingerprint }

    /// Forgets the recorded status, so the next change reloads: another repository or session, or a load
    /// that failed.
    func forget() { fingerprint = nil }
}
