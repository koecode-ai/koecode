// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Client side of the file explorer over the engine (iPad and Mac). Caches one
// data source (`EngineFileExplorerDataSource`) per session; every operation is
// a `files.*` call to the engine (EngineFileExplorerCalls.swift).
// The tree follows the `git.changed` of the session's repositories, and the open file its own
// `files.changed` (`files.watch`), in a repository or not.

import Foundation

@MainActor
@Observable
public final class EngineFileExplorerRegistry {

    @ObservationIgnored
    private var dataSources: [UUID: EngineFileExplorerDataSource] = [:]

    /// The engine the operations go to: `files.*` and `git.status` calls.
    @ObservationIgnored var engine: EngineClientProvider?
    /// The same host's Git registry: its watches tell the tree when the folder changed.
    @ObservationIgnored weak var gitDiffs: EngineGitDiffRegistry?
    /// The open files followed for changes.
    @ObservationIgnored let watches = EngineWatchTable()

    public init() {}

    /// Everything belonged to the host being left.
    func reset() {
        dataSources.removeAll()
        watches.removeAll()
    }

    /// Returns (or creates) the remote data source for a session.
    public func dataSource(for sessionId: UUID) -> EngineFileExplorerDataSource {
        if let existing = dataSources[sessionId] {
            return existing
        }
        let source = EngineFileExplorerDataSource(sessionId: sessionId, registry: self)
        dataSources[sessionId] = source
        return source
    }
}

// MARK: - Data source

/// `FileExplorerDataSource` over the engine: every operation is a call to the
/// host's engine. Its URLs are paths on the host's filesystem; on a client
/// without those files (iPad, a remote host) they only work as identifiers.
@MainActor
public final class EngineFileExplorerDataSource: FileExplorerDataSource {

    let sessionId: UUID
    let registry: EngineFileExplorerRegistry

    init(sessionId: UUID, registry: EngineFileExplorerRegistry) {
        self.sessionId = sessionId
        self.registry = registry
    }

    public func children(of directory: URL, depth: Int) async -> [FileExplorerNode] {
        await engineChildren(of: directory, depth: depth)
    }

    public func readFile(at url: URL) async -> FileReadOutcome {
        await engineReadFile(at: url)
    }

    public func readRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome {
        await engineReadRange(at: url, offset: offset, length: length)
    }

    public func writeFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome {
        await engineWriteFile(at: url, content: content, replacing: version)
    }

    public func watchFile(_ url: URL, onChange: @escaping @MainActor () -> Void) async -> FileExplorerWatchToken? {
        await registry.watchFile(url, sessionId: sessionId, onChange: onChange)
    }

    public func gitStatus(workingDirectory: URL, invalidate: Bool) async -> [URL: GitFileStatus]? {
        await engineGitStatus()
    }

    /// A `git.changed` names a repository, not files: the handler gets no URLs, which the
    /// view reads as «anything under the folder may have changed». A folder outside any
    /// repository is not followed.
    public func watchChanges(
        workingDirectory: URL,
        onChange: @escaping @MainActor ([URL]) -> Void
    ) -> FileExplorerWatchToken? {
        guard let gitDiffs = registry.gitDiffs else { return nil }
        let git = gitDiffs.dataSource(for: sessionId)
        let token = RepoChangesWatchToken()
        token.start = Task { @MainActor [weak token] in
            let repos = await git.repositories(workingDirectory: workingDirectory)
            guard let token, !Task.isCancelled else { return }
            token.repoTokens = repos.compactMap { repo in
                git.watchChanges(repo: repo.root) { onChange([]) }
            }
        }
        return token
    }
}

/// The `git.watch` of each repository of the folder; stopping it before they are known
/// cancels them.
@MainActor
private final class RepoChangesWatchToken: FileExplorerWatchToken {
    var start: Task<Void, Never>?
    var repoTokens: [GitDiffWatchToken] = []

    nonisolated init() {}

    nonisolated func stop() {
        MainActor.assumeIsolated {
            start?.cancel()
            repoTokens.forEach { $0.stop() }
            repoTokens = []
        }
    }
}
