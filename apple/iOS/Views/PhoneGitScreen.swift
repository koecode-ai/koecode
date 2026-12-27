// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Git on the iPhone, pushed from the chat's ⋯ menu. The iPad's split viewer is too wide for a
// phone, so this is a list: staged changes and the rest, each file opening its diff in one
// column that wraps long lines. It reads and acts through the same `GitDiffDataSource` as the
// iPad (one `git.*` call to the engine per operation) and commits with the shared bar.

import SwiftUI

struct PhoneGitScreen: View {
    let sessionId: UUID
    let session: ObservedSession
    let host: HostConnection

    @State private var repos: [WorkspaceRepo]?
    @State private var repo: URL?
    @State private var changes: GitChanges?
    /// Why the last load of the changes failed, until one does not. It shows only with no changes loaded.
    @State private var loadError: String?
    @State private var branch: String?
    @State private var watcher = GitChangesWatcher()
    @State private var discarding: DiscardTarget?

    /// A file the user asked to discard, waiting for the confirmation.
    private struct DiscardTarget: Identifiable {
        let path: String
        let isUntracked: Bool
        var id: String { path }
    }

    private var dataSource: EngineGitDiffDataSource { host.gitDiffs.dataSource(for: sessionId) }

    var body: some View {
        AdaptiveScreen(branch ?? L10n.sessionTabGit) {
            content
                .navigationDestination(for: PhoneGitFileRef.self) { ref in
                    if let repo {
                        PhoneGitDiffView(ref: ref, repo: repo, dataSource: dataSource)
                    }
                }
                .toolbar {
                    ToolbarItemGroup(placement: .primaryAction) {
                        if let repos, repos.count > 1 {
                            repoPicker(repos).disabled(!host.isConnected)
                        }
                        Button {
                            Task { await refresh() }
                        } label: {
                            Image(systemName: "arrow.clockwise")
                        }
                        .disabled(!host.isConnected)
                        .accessibilityLabel(L10n.gitReload)
                    }
                }
        }
        .task(id: host.isConnected) {
            if host.isConnected { await loadRepos() } else { stopWatching() }
        }
        .onDisappear { stopWatching() }
        .confirmationDialog(
            discarding.map { L10n.gitDiscardConfirmTitle(file: ($0.path as NSString).lastPathComponent) } ?? "",
            isPresented: Binding(get: { discarding != nil }, set: { if !$0 { discarding = nil } }),
            titleVisibility: .visible,
            presenting: discarding
        ) { target in
            Button(target.isUntracked ? L10n.gitDeleteFile : L10n.gitDiscardChanges, role: .destructive) {
                perform(target.isUntracked ? .removeUntrackedFile(path: target.path) : .discardFile(path: target.path))
            }
            Button(L10n.cancel, role: .cancel) {}
        } message: { _ in
            Text(L10n.gitDiscardConfirmMessage)
        }
    }

    @ViewBuilder
    private var content: some View {
        if let repos, repos.isEmpty {
            ContentUnavailableView {
                Label(L10n.gitNoRepository, systemImage: "arrow.triangle.branch")
            } actions: {
                Button(L10n.retry) {
                    self.repos = nil
                    Task { await loadRepos() }
                }
                .disabled(!host.isConnected)
            }
        } else if let changes {
            if changes.totalCount == 0 {
                ContentUnavailableView(L10n.gitNoChanges, systemImage: "checkmark.circle",
                                       description: Text(L10n.gitDirectoryClean))
            } else {
                list(changes)
            }
        } else if let loadError {
            ContentUnavailableView {
                Label(L10n.sessionTabGit, systemImage: "exclamationmark.triangle")
            } description: {
                Text(loadError)
            } actions: {
                Button(L10n.retry) { Task { await refresh() } }
                    .disabled(!host.isConnected)
            }
        } else {
            ProgressView(L10n.loading)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func list(_ changes: GitChanges) -> some View {
        List {
            if !changes.staged.isEmpty {
                Section(L10n.gitStagedChanges) {
                    ForEach(changes.staged) { file in
                        NavigationLink(value: PhoneGitFileRef(file: file, side: .staged)) {
                            fileRow(path: file.path, status: file.status)
                        }
                        .swipeActions(edge: .trailing) {
                            Button(L10n.gitUnstage) { perform(.unstageFile(path: file.path)) }
                                .disabled(!host.isConnected)
                                .tint(.orange)
                        }
                    }
                }
            }
            if !changes.unstaged.isEmpty || !changes.untracked.isEmpty {
                Section(L10n.gitChanges) {
                    ForEach(changes.unstaged) { file in
                        NavigationLink(value: PhoneGitFileRef(file: file, side: .unstaged)) {
                            fileRow(path: file.path, status: file.status)
                        }
                        .swipeActions(edge: .leading) {
                            Button(L10n.gitStage) { perform(.stageFile(path: file.path)) }
                                .disabled(!host.isConnected)
                                .tint(.green)
                        }
                        .swipeActions(edge: .trailing) {
                            Button(L10n.gitDiscardChanges, role: .destructive) {
                                discarding = DiscardTarget(path: file.path, isUntracked: false)
                            }
                            .disabled(!host.isConnected)
                        }
                    }
                    ForEach(changes.untracked) { file in
                        NavigationLink(value: PhoneGitFileRef(untracked: file.path)) {
                            fileRow(path: file.path, status: .added)
                        }
                        .swipeActions(edge: .leading) {
                            Button(L10n.gitStage) { perform(.stageFile(path: file.path)) }
                                .disabled(!host.isConnected)
                                .tint(.green)
                        }
                        .swipeActions(edge: .trailing) {
                            Button(L10n.gitDeleteFile, role: .destructive) {
                                discarding = DiscardTarget(path: file.path, isUntracked: true)
                            }
                            .disabled(!host.isConnected)
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .safeAreaInset(edge: .bottom) {
            if let repo {
                GitCommitBar(stagedCount: changes.staged.count) { message in
                    _ = try await dataSource.commit(message: message, repo: repo)
                    await refresh()
                }
                .disabled(!host.isConnected)
                .id(repo)
                .background(.bar)
            }
        }
    }

    private func fileRow(path: String, status: DiffFile.FileStatus) -> some View {
        HStack(spacing: 10) {
            Image(systemName: status.icon)
                .foregroundStyle(status.color)
            VStack(alignment: .leading, spacing: 2) {
                Text((path as NSString).lastPathComponent)
                    .lineLimit(1)
                let folder = (path as NSString).deletingLastPathComponent
                if !folder.isEmpty {
                    Text(folder)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.head)
                }
            }
        }
    }

    private func repoPicker(_ repos: [WorkspaceRepo]) -> some View {
        Menu {
            Picker(L10n.gitSwitchRepository, selection: Binding(
                get: { repo },
                set: { if let root = $0 { switchRepo(to: root) } }
            )) {
                ForEach(repos) { item in
                    Text(item.name).tag(Optional(item.root))
                }
            }
        } label: {
            Image(systemName: "square.stack.3d.up")
        }
        .accessibilityLabel(L10n.gitSwitchRepository)
    }

    // MARK: Loading

    private func loadRepos() async {
        let found = await dataSource.repositories(workingDirectory: URL(enginePath: session.fullPath, isDirectory: true))
        guard host.isConnected else { return }
        repos = found
        if let repo {
            // Back from a file's diff, pushed over this screen: watch again, and show what the
            // diff may have changed.
            watcher.watch(dataSource, repo: repo) { await refresh() }
            await refresh()
        } else if let first = found.first {
            switchRepo(to: first.root)
        }
    }

    private func switchRepo(to root: URL) {
        guard root != repo else { return }
        stopWatching()
        repo = root
        changes = nil
        loadError = nil
        branch = nil
        watcher.forget()
        watcher.watch(dataSource, repo: root) { await refresh() }
        Task { await refresh() }
    }

    private func refresh() async {
        guard host.isConnected, let repo else { return }
        let loadedBranch: String?, loadedChanges: GitChanges
        do {
            (loadedBranch, loadedChanges) = try await dataSource.workingTree(repo: repo)
        } catch {
            guard host.isConnected, repo == self.repo else { return }
            // What was loaded stays, and the next change on disk loads again.
            loadError = L10n.engineDataFailed(reason: error.localizedDescription)
            watcher.forget()
            return
        }
        // A late answer for the repository the user left is dropped.
        guard host.isConnected, repo == self.repo else { return }
        loadError = nil
        if loadedBranch != branch { branch = loadedBranch }
        if loadedChanges != changes { changes = loadedChanges }
        // The state on screen, so the watch does not reload it again after the user's own action.
        let fingerprint = await dataSource.statusFingerprint(repo: repo)
        guard host.isConnected, repo == self.repo else { return }
        watcher.record(fingerprint)
    }

    private func perform(_ action: GitDiffAction) {
        guard host.isConnected, let repo else { return }
        Task {
            await dataSource.perform(action, repo: repo)
            await refresh()
        }
    }

    private func stopWatching() {
        watcher.stop()
    }
}

// MARK: - Diff

/// A file of the list, by value, for the navigation stack.
struct PhoneGitFileRef: Hashable {
    enum Side: Hashable { case staged, unstaged, untracked }

    let path: String
    let side: Side
    let file: DiffFile?

    init(file: DiffFile, side: Side) {
        self.path = file.path
        self.side = side
        self.file = file
    }

    init(untracked path: String) {
        self.path = path
        self.side = .untracked
        self.file = nil
    }
}

/// One file's diff in a single column: hunk headers and lines that wrap to the phone's width
/// instead of scrolling sideways. An untracked file shows its whole content as added.
struct PhoneGitDiffView: View {
    let ref: PhoneGitFileRef
    let repo: URL
    let dataSource: GitDiffDataSource

    @State private var untrackedLines: [String]?
    @State private var isUnreadable = false
    @State private var watcher = GitChangesWatcher()

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if let file = ref.file {
                    ForEach(file.hunks) { hunk in
                        Text(hunk.header)
                            .font(.caption.monospaced())
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(Color.secondary.opacity(0.1))
                        ForEach(hunk.lines) { line in
                            row(line.type.prefix + line.content, type: line.type)
                        }
                    }
                } else if isUnreadable {
                    Text(L10n.filesUnreadable)
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity)
                        .padding()
                } else if let untrackedLines {
                    ForEach(Array(untrackedLines.enumerated()), id: \.offset) { _, line in
                        row("+" + line, type: .addition)
                    }
                } else {
                    ProgressView()
                        .frame(maxWidth: .infinity)
                        .padding()
                }
            }
        }
        .navigationTitle((ref.path as NSString).lastPathComponent)
        .navigationBarTitleDisplayMode(.inline)
        .task {
            guard ref.side == .untracked else { return }
            watcher.watch(dataSource, repo: repo) { await readUntracked() }
            await readUntracked()
        }
        .onDisappear { watcher.stop() }
    }

    private func readUntracked() async {
        let content = await dataSource.fileContent(.working, path: ref.path, repo: repo)
        guard !Task.isCancelled else { return }
        isUnreadable = content == .unreadable
        untrackedLines = (content.text ?? "").components(separatedBy: "\n")
    }

    private func row(_ text: String, type: DiffLine.LineType) -> some View {
        Text(text)
            .font(.caption.monospaced())
            .foregroundStyle(type == .addition ? Color.green : type == .deletion ? Color.red : Color.primary)
            .frame(maxWidth: .infinity, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 10)
            .padding(.vertical, 1)
            .background(type.backgroundColor)
    }
}
