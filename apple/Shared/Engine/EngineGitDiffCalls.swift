// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

// The Git tab of a host on the engine: each operation of
// `EngineGitDiffDataSource` is one `git.*` call scoped to the session
// (no connection, a refusal or a timeout read as empty or failed; `git.changes` throws). A watch is one `git.watch`
// of this connection, and its `git.changed` events reach the watchers; the engine forgets a
// connection's watches when it closes, so they are sent again after each reconnection. The
// app's `GitFileStatus` and `GitChanges` shadow KoeWire's here.

extension EngineGitDiffRegistry: EngineCalling {
    /// `git.changed`: the session's watchers of that repository refresh.
    /// `engine` names the connection's engine when the device has several (its sessions'
    /// aliases, `EngineSessionAliases`).
    func handleEngineGitChanged(_ changed: GitChanged, engine: UUID? = nil) {
        guard let sessionId = changed.sessionID.flatMap({ EngineSessionAliases.shared.local($0, engine: engine) })
        else { return }
        handleGitStateChanged(sessionId: sessionId, repoRoot: URL(enginePath: changed.repoRoot, isDirectory: true))
    }

    /// A new connection has none of the old one's watches: each watcher's is sent again, and
    /// each refreshes once for what changed while the connection was down.
    func engineReconnected() {
        for (sessionId, repoRoots) in engineWatches() {
            for repoRoot in repoRoots {
                Task { await self.engineWatch(sessionId: sessionId, repoRoot: repoRoot) }
            }
            for repoRoot in Set(repoRoots.map { $0.standardized }) {
                handleGitStateChanged(sessionId: sessionId, repoRoot: repoRoot)
            }
        }
    }

    func engineWatch(sessionId: UUID, repoRoot: URL) async {
        _ = await engineCall(RPCMethods.GitWatch.self,
                             .init(sessionID: EngineID.wire(sessionId), repoRoot: repoRoot.path)).value
    }

    func engineUnwatch(sessionId: UUID, repoRoot: URL) async {
        _ = await engineCall(RPCMethods.GitUnwatch.self,
                             .init(sessionID: EngineID.wire(sessionId), repoRoot: repoRoot.path)).value
    }

    /// The session's repositories, as `git.repos` answers; nil when the engine did not
    /// answer. An answer also says whether the folder holds one (`hasRepository`).
    func engineRepositories(sessionId: UUID) async -> [WorkspaceRepo]? {
        guard let result = await engineCall(
            RPCMethods.GitRepos.self, .init(sessionID: EngineID.wire(sessionId))).value else { return nil }
        noteRepositories(!result.repos.isEmpty, for: sessionId)
        return result.repos.map { WorkspaceRepo(name: $0.name, root: URL(enginePath: $0.root, isDirectory: true)) }
    }
}

extension EngineGitDiffDataSource {
    var engineSessionID: String { EngineID.wire(sessionId) }

    func engineRepositories() async -> [WorkspaceRepo] {
        await registry.engineRepositories(sessionId: sessionId) ?? []
    }

    func engineCurrentBranch(repo: URL) async -> String? {
        await registry.engineCall(RPCMethods.GitBranch.self,
                                  .init(sessionID: engineSessionID, repoRoot: repo.path)).value?.branch
    }

    func engineLoadAllChanges(repo: URL) async throws -> GitChanges {
        let result = try await registry.engineCall(
            RPCMethods.GitChanges.self, .init(sessionID: engineSessionID, repoRoot: repo.path)).get()
        // The engine sends git's raw output: the shared parser reads it.
        return GitChanges(staged: GitDiffParser.parseDiff(result.stagedDiff),
                          unstaged: GitDiffParser.parseDiff(result.unstagedDiff),
                          untracked: result.untracked.map { GitUntrackedFile(path: $0) })
    }

    func engineStatusFingerprint(repo: URL) async -> String {
        await registry.engineCall(RPCMethods.GitFingerprint.self,
                                  .init(sessionID: engineSessionID, repoRoot: repo.path)).value?.fingerprint ?? ""
    }

    func engineLoadCommitChanges(sha: String, repo: URL) async -> [DiffFile] {
        guard let result = await registry.engineCall(
            RPCMethods.GitCommitDiff.self, .init(sessionID: engineSessionID, repoRoot: repo.path, sha: sha)).value else {
            return []
        }
        return GitDiffParser.parseDiff(result.diff)
    }

    func engineCommitSubject(sha: String, repo: URL) async -> String? {
        await registry.engineCall(RPCMethods.GitCommitSubject.self,
                                  .init(sessionID: engineSessionID, repoRoot: repo.path, sha: sha)).value?.subject
    }

    func engineFileContent(_ kind: GitFileContentKind, path: String, repo: URL) async -> GitFileContent {
        let wireKind: GitContentKind
        var sha: String?
        switch kind {
        case .head: wireKind = .head
        case .working: wireKind = .working
        case .commitParent(let commit): wireKind = .commitParent; sha = commit
        case .commit(let commit): wireKind = .commit; sha = commit
        }
        guard let result = await registry.engineCall(RPCMethods.GitContent.self, .init(
            sessionID: engineSessionID, repoRoot: repo.path, path: path, kind: wireKind, sha: sha)).value,
              result.tooLarge != true else { return .unreadable }
        return result.content.map { .text($0, version: result.version) } ?? .missing
    }

    func engineSaveFileContent(path: String, repo: URL, content: String, replacing version: String?) async -> FileWriteOutcome {
        switch await registry.engineCall(RPCMethods.GitSave.self, .init(
            sessionID: engineSessionID, repoRoot: repo.path, path: path, content: content, ifVersion: version)) {
        case .success(let result): return .saved(version: result.version)
        case .failure(let error): return .refused(error)
        }
    }

    func enginePerform(_ action: GitDiffAction, repo: URL) async {
        let kind: GitActionKind
        var path: String?
        var pathspec: String?
        switch action {
        case .stageFile(let file): kind = .stage; path = file
        case .unstageFile(let file): kind = .unstage; path = file
        case .stageAll(let spec): kind = .stageAll; pathspec = spec
        case .unstageAll(let spec): kind = .unstageAll; pathspec = spec
        case .discardFile(let file): kind = .discard; path = file
        case .removeUntrackedFile(let file): kind = .removeUntracked; path = file
        case .discardAll(let spec): kind = .discardAll; pathspec = spec
        }
        _ = await registry.engineCall(RPCMethods.GitAction.self, .init(
            sessionID: engineSessionID, repoRoot: repo.path, action: kind, path: path, pathspec: pathspec)).value
    }

    /// `git.commit`: a failure is thrown, because the user has to see
    /// why git refused (a hook, no identity) and keep the message to try again.
    func engineCommit(message: String, repo: URL) async throws -> String {
        let result = await registry.engineCall(RPCMethods.GitCommit.self, .init(
            sessionID: engineSessionID, repoRoot: repo.path, message: message))
        return try result.get().sha
    }
}
