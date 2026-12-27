// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Client side of the Git viewer over the engine (iPad and Mac). Caches one
// data source (`EngineGitDiffDataSource`) per session; every operation is a
// `git.*` call to the engine (EngineGitDiffCalls.swift). The `git.changed`
// events the engine pushes when its watcher sees a real repo change are
// dispatched to the registered observers.
//
// Diffs arrive as raw `git diff` text and are parsed here with the shared
// `GitDiffParser`.

import Foundation

@MainActor
@Observable
public final class EngineGitDiffRegistry {

    @ObservationIgnored
    private var dataSources: [UUID: EngineGitDiffDataSource] = [:]

    @ObservationIgnored
    private let watches = EngineWatchTable()

    /// The engine the operations go to: `git.*` calls and `git.changed`
    /// events.
    @ObservationIgnored var engine: EngineClientProvider?

    /// Whether each session's folder holds a Git repository, as the engine last
    /// answered; a session it has not answered for is missing. The session's tabs
    /// read it (`SessionTabRules.hasGitRepository`).
    public private(set) var hasRepository: [UUID: Bool] = [:]

    public init() {}

    /// Everything belonged to the host being left.
    func reset() {
        dataSources.removeAll()
        watches.removeAll()
        hasRepository.removeAll()
    }

    /// Asks the engine once whether the session's folder holds a repository, for its tabs.
    public func lookUpRepository(for sessionId: UUID) async {
        guard hasRepository[sessionId] == nil else { return }
        _ = await engineRepositories(sessionId: sessionId)
    }

    func noteRepositories(_ found: Bool, for sessionId: UUID) {
        if hasRepository[sessionId] != found { hasRepository[sessionId] = found }
    }

    /// The repository of each live watcher, by session (one per watcher: watches count).
    func engineWatches() -> [UUID: [URL]] {
        Dictionary(grouping: watches.all.values, by: \.sessionId).mapValues { $0.map(\.url) }
    }

    /// Returns (or creates) the remote data source for a session.
    public func dataSource(for sessionId: UUID) -> EngineGitDiffDataSource {
        if let existing = dataSources[sessionId] {
            return existing
        }
        let source = EngineGitDiffDataSource(sessionId: sessionId, registry: self)
        dataSources[sessionId] = source
        return source
    }

    // MARK: - Repo changes (pushed by the engine)

    /// Dispatches a `git.changed` event to the session's observers watching
    /// that repo.
    public func handleGitStateChanged(sessionId: UUID, repoRoot: URL) {
        watches.tell(sessionId: sessionId, url: repoRoot)
    }

    func addWatcher(
        sessionId: UUID,
        repoRoot: URL,
        onChange: @escaping @MainActor () -> Void
    ) -> GitDiffWatchToken {
        let id = watches.add(sessionId: sessionId, url: repoRoot, onChange: onChange)
        return EngineWatchToken { [weak self] in
            Task { @MainActor [weak self] in
                guard let self, self.watches.remove(id) != nil else { return }
                // Each `git.watch` of the engine needs its own `git.unwatch`.
                await self.engineUnwatch(sessionId: sessionId, repoRoot: repoRoot)
            }
        }
    }
}

// MARK: - Data source

/// `GitDiffDataSource` over the engine: every operation is a call to the host's
/// engine. Repo URLs are paths on the host's filesystem; on a client without
/// those files (iPad, a remote host) they only work as identifiers.
@MainActor
public final class EngineGitDiffDataSource: GitDiffDataSource {

    let sessionId: UUID
    let registry: EngineGitDiffRegistry

    init(sessionId: UUID, registry: EngineGitDiffRegistry) {
        self.sessionId = sessionId
        self.registry = registry
    }

    public func repositories(workingDirectory: URL) async -> [WorkspaceRepo] {
        await engineRepositories()
    }

    public func currentBranch(repo: URL) async -> String? {
        await engineCurrentBranch(repo: repo)
    }

    public func loadAllChanges(repo: URL) async throws -> GitChanges {
        try await engineLoadAllChanges(repo: repo)
    }

    public func statusFingerprint(repo: URL) async -> String {
        await engineStatusFingerprint(repo: repo)
    }

    public func loadCommitChanges(sha: String, repo: URL) async -> [DiffFile] {
        await engineLoadCommitChanges(sha: sha, repo: repo)
    }

    public func commitSubject(sha: String, repo: URL) async -> String? {
        await engineCommitSubject(sha: sha, repo: repo)
    }

    public func fileContent(_ kind: GitFileContentKind, path: String, repo: URL) async -> GitFileContent {
        await engineFileContent(kind, path: path, repo: repo)
    }

    public func saveFileContent(path: String, repo: URL, content: String, replacing version: String?) async -> FileWriteOutcome {
        await engineSaveFileContent(path: path, repo: repo, content: content, replacing: version)
    }

    public func perform(_ action: GitDiffAction, repo: URL) async {
        await enginePerform(action, repo: repo)
    }

    public func commit(message: String, repo: URL) async throws -> String {
        try await engineCommit(message: message, repo: repo)
    }

    public func watchChanges(repo: URL, onChange: @escaping @MainActor () -> Void) -> GitDiffWatchToken? {
        // Register the local handler first so events that arrive while
        // `git.watch` travels to the host are not lost.
        let token = registry.addWatcher(sessionId: sessionId, repoRoot: repo, onChange: onChange)
        Task { await registry.engineWatch(sessionId: sessionId, repoRoot: repo) }
        return token
    }
}
