// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Split view to show Git changes
// Sidebar with files + detail of the selected diff

import SwiftUI

extension SessionViewEngine {
    /// Nil for a refresh asked for offline or interrupted by a disconnect, whatever it gave.
    func readWorkingTree(_ load: () async throws -> (String?, GitChanges)) async rethrows -> (String?, GitChanges)? {
        guard isConnected else { return nil }
        do {
            let result = try await load()
            return isConnected ? result : nil
        } catch {
            if isConnected { throw error }
            return nil
        }
    }
}

/// What the diff view shows.
/// - `.workingTree`: the repository as it is now (staged, unstaged, untracked), editable.
/// - `.commit`: a commit of the history, read-only.
public enum GitDiffDisplayMode: Equatable {
    case workingTree
    case commit(sha: String)
}

/// Where the detail takes the two sides of the diff from: HEAD and the working tree, or
/// `<sha>^` and `<sha>`.
fileprivate enum DiffContentSource: Equatable {
    case workingTree
    case commit(sha: String)
}

/// The same backgrounds on both platforms. On iOS `.systemBackground` is pure black in dark mode,
/// while the Mac's `.textBackgroundColor` is a gray (about #1E1E1E) that matches Monaco's vs-dark
/// theme: these dynamic colors give that tone and keep white in light mode.
private enum GitPanelColor {
    static var textBackground: Color {
        #if os(macOS)
        Color(nsColor: .textBackgroundColor)
        #else
        Color(uiColor: UIColor { traits in
            traits.userInterfaceStyle == .dark ? .secondarySystemBackground : .systemBackground
        })
        #endif
    }

    static var windowBackground: Color {
        #if os(macOS)
        Color(nsColor: .windowBackgroundColor)
        #else
        // The background of `FileExplorerView`'s viewer: the tertiary one is a lighter gray that
        // stands out from the other panels.
        Color(uiColor: .secondarySystemBackground)
        #endif
    }

    /// The sidebar's background, the same as in `FileExplorerView`.
    static var sidebarBackground: Color {
        #if os(macOS)
        Color(nsColor: .controlBackgroundColor).opacity(0.5)
        #else
        Color(uiColor: .secondarySystemBackground).opacity(0.5)
        #endif
    }
}

/// The changed files in a sidebar and the selected file's diff beside it.
public struct GitDiffSplitView: View {
    private var engine = SessionViewEngine()
    /// Where the changes come from; the view does not know whether that is this machine or another.
    let dataSource: GitDiffDataSource
    /// The session's repositories. With several, the header has a picker to switch between them; when
    /// empty, the original path is the only one.
    let repositories: [WorkspaceRepo]
    /// The original path, used only when `repositories` is empty.
    private let fallbackPath: URL
    /// The session's working directory. Inside the active repository, but not at its root, it filters
    /// the view to the changes under that subfolder; a menu widens it to the whole repository.
    let sessionCwd: URL
    /// Repository the parent asks to show (a row clicked in the status bar's popover, say). The view
    /// takes it and sets the binding back to `nil`, so later changes do not trigger it again.
    @Binding var preferredRepoRoot: URL?
    /// Commit the parent asks to show; set back to `nil` once taken, like `preferredRepoRoot`.
    @Binding var preferredCommit: String?
    var onChangesCountUpdated: ((Int) -> Void)? = nil
    /// Session shown by the panel: the load task, the remembered repository and what is unsaved are its own.
    let sessionId: UUID

    /// Changes with the session, so it is asked for each time.
    private var edits: UnsavedEdits { EditorStateRegistry.shared.edits(for: sessionId) }

    @State private var activeRepoRoot: URL?
    /// The repository picked per session in a workspace with several. Outside the view's state, so it
    /// comes back when the user returns to that session.
    @MainActor private static var rememberedRepoRoots: [UUID: URL] = [:]
    /// Session whose repo the state below belongs to; differs from
    /// `sessionId` only between a session switch and its task restart.
    @State private var loadedSessionId: UUID?
    @State private var changes: GitChanges?
    /// Why the last load of the changes failed, until one does not. It shows only with no changes loaded.
    @State private var loadError: String?
    /// Selection by key, not by model: the detail resolves the current file
    /// from `changes`/`commitFiles`, so a refresh never invalidates it.
    @State private var selectedKey: GitFileKey?
    @State private var isLoading: Bool = true
    @State private var currentBranch: String?
    /// Watches the active repo and reloads it when its status moves. Restarted on a repo
    /// switch and stopped when the view goes away.
    @State private var watcher = GitChangesWatcher()
    /// How many times the changes were loaded: the file on screen is read again with each.
    @State private var refreshes = 0

    /// The save that found another program's changes: the user has to choose.
    @State private var conflict: GitWorkingFile?

    // Collapsible sections, expanded by default.
    @State private var isStagedExpanded: Bool = true
    @State private var isChangesExpanded: Bool = true  // Unstaged and untracked together

    /// Files column collapsed: the diff takes the whole width.
    @State private var isSidebarCollapsed: Bool = false

    // What is shown, and what belongs to a commit of the history.
    @State private var displayMode: GitDiffDisplayMode = .workingTree
    @State private var commitFiles: [DiffFile] = []
    @State private var commitSubjectText: String? = nil
    @State private var isCommitFilesExpanded: Bool = true

    /// Whether the view shows only the changes under the session's folder. It has an effect only when
    /// that folder is inside the active repository, and is remembered per folder.
    @State private var isScopeFilterEnabled: Bool = true

    /// Repository on screen; `fallbackPath` while none has been found.
    private var repositoryPath: URL {
        activeRepoRoot
            ?? repositories.first?.root
            ?? fallbackPath
    }

    // MARK: - Scope (the session's folder inside the repository)

    /// Path of the session's folder inside the active repository, with its trailing slash so
    /// `path.hasPrefix(scopePrefix)` matches whole folders. `nil` when the folder is the root or is
    /// outside the repository (a workspace folder that holds sibling repositories).
    private var scopePrefix: String? {
        let repo = WorkspaceRepo(name: "", root: repositoryPath)
        return repo.relativeScope(for: sessionCwd)
    }

    private var hasScope: Bool { scopePrefix != nil }

    /// There is a subfolder and the user has not asked for the whole repository. A commit is never
    /// filtered: it makes sense whole.
    private var isScopeActive: Bool {
        guard case .workingTree = displayMode else { return false }
        return hasScope && isScopeFilterEnabled
    }

    /// Whether a path, relative to the repository's root, is under the active scope. Without a scope
    /// every path is.
    private func matchesScope(_ path: String) -> Bool {
        guard let prefix = scopePrefix, isScopeActive else { return true }
        // `backend/` matches "backend/foo.swift" and "backend" itself.
        return path == String(prefix.dropLast()) || path.hasPrefix(prefix)
    }

    /// The working tree's changes, filtered by the scope.
    private var visibleChanges: GitChanges? {
        guard let c = changes else { return nil }
        guard isScopeActive else { return c }
        return GitChanges(
            staged: c.staged.filter { matchesScope($0.path) },
            unstaged: c.unstaged.filter { matchesScope($0.path) },
            untracked: c.untracked.filter { matchesScope($0.path) }
        )
    }

    /// Staged files outside the active scope, to warn about them: Git's index is one for the whole
    /// repository, so a commit takes them too.
    private var stagedOutsideScopeCount: Int {
        guard isScopeActive, let c = changes else { return 0 }
        return c.staged.filter { !matchesScope($0.path) }.count
    }

    /// Text of the scope button, such as "backend/".
    private var scopeLabel: String {
        scopePrefix ?? ""
    }

    /// The path as the user sees it: relative to the session's folder while the scope is active.
    private func displayPath(_ path: String) -> String {
        guard let prefix = scopePrefix, isScopeActive, path.hasPrefix(prefix) else {
            return path
        }
        let stripped = String(path.dropFirst(prefix.count))
        return stripped.isEmpty ? "." : stripped
    }

    public init(
        repositoryPath: URL,
        dataSource: GitDiffDataSource,
        repositories: [WorkspaceRepo] = [],
        sessionCwd: URL? = nil,
        sessionId: UUID,
        preferredRepoRoot: Binding<URL?> = .constant(nil),
        preferredCommit: Binding<String?> = .constant(nil),
        onChangesCountUpdated: ((Int) -> Void)? = nil
    ) {
        self.dataSource = dataSource
        self.sessionId = sessionId
        self.fallbackPath = repositoryPath
        self.repositories = repositories
        // Without a folder there is no scope: it is the root itself.
        self.sessionCwd = sessionCwd ?? repositoryPath
        self._preferredRepoRoot = preferredRepoRoot
        self._preferredCommit = preferredCommit
        self.onChangesCountUpdated = onChangesCountUpdated
        let key = Self.scopePrefKey(for: sessionCwd ?? repositoryPath)
        if let stored = UserDefaults.standard.object(forKey: key) as? Bool {
            self._isScopeFilterEnabled = State(initialValue: stored)
        }
    }

    /// UserDefaults key of the scope filter. By folder, so two sessions on different subfolders keep
    /// their own preference.
    private static func scopePrefKey(for cwd: URL) -> String {
        "gitScopeFilter.\(cwd.standardized.path)"
    }

    public var body: some View {
        HStack(spacing: 0) {
            // Collapsing animates the width, with the view still mounted and clipped, so it slides as
            // in FileExplorerView.
            sidebar
                .frame(width: isSidebarCollapsed ? 0 : 280)
                .background(GitPanelColor.sidebarBackground)
                .clipped()
                .opacity(isSidebarCollapsed ? 0 : 1)

            if !isSidebarCollapsed {
                Divider()
            }

            detailView
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(GitPanelColor.textBackground)
        }
        .task(id: sessionId) {
            if activeRepoRoot == nil || loadedSessionId != sessionId {
                startSession()
                // Used up once applied, so a later click on the same repository gets through.
                if preferredRepoRoot != nil { preferredRepoRoot = nil }
            }
            if let sha = preferredCommit {
                preferredCommit = nil
                await switchToCommit(sha: sha)
            } else {
                await loadChanges()
            }
            ensureWatcher()
        }
        .onChange(of: engine.isConnected) { _, connected in
            if connected == false {
                stopWatching()
            } else if displayMode == .workingTree {
                ensureWatcher()
                Task { await refreshChanges() }
            }
        }
        .onChange(of: preferredRepoRoot) { _, new in
            guard let new else { return }
            if new != activeRepoRoot { switchRepo(to: new) }
            preferredRepoRoot = nil
        }
        .onChange(of: preferredCommit) { _, new in
            guard let new else { return }
            preferredCommit = nil
            Task { await switchToCommit(sha: new) }
        }
        .onDisappear { stopWatching() }
        .overwriteAlert(presenting: openConflict) { file in
            conflict = nil
            save(file, overwrites: true)
        } keepEditing: { file in
            conflict = nil
            file.edits.keepEditing(file.url)
        }
    }

    // MARK: - Sidebar

    private var sidebar: some View {
        VStack(spacing: 0) {
            sidebarHeader
            if case .commit = displayMode {
                commitModeBanner
            }
            if stagedOutsideScopeCount > 0 {
                stagedOutsideScopeBanner
            }
            Divider()

            if isLoading {
                loadingView
            } else if case .commit = displayMode {
                if commitFiles.isEmpty {
                    emptyCommitView
                } else {
                    commitFilesList
                }
            } else if changes == nil, let loadError {
                loadErrorView(loadError)
            } else if let changes = changes, changes.totalCount == 0 {
                emptyView
            } else if isScopeActive, visibleChangesCount == 0 {
                emptyScopeView
            } else {
                filesList
            }

            // Commit what is staged, in the whole repository: the index is one for all of it
            // (the banner above warns when the scope hides some of it).
            if case .workingTree = displayMode, let changes {
                Divider()
                GitCommitBar(stagedCount: changes.staged.count) { message in
                    _ = try await dataSource.commit(message: message, repo: repositoryPath)
                    await refreshChanges()
                }
                .disabled(!engine.isConnected)
                .id(repositoryPath)
            }
        }
    }

    /// Shown while the scope is active and there are staged files outside the subfolder, which a commit
    /// from here would take. Its button shows the whole repository.
    private var stagedOutsideScopeBanner: some View {
        HStack(spacing: 6) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.caption2)
                .foregroundColor(.orange)
            Text(L10n.gitScopeStagedOutside(count: stagedOutsideScopeCount))
                .font(.caption2)
                .foregroundColor(.primary)
                .lineLimit(2)
            Spacer(minLength: 4)
            Button {
                setScopeEnabled(false)
            } label: {
                Text(L10n.gitScopeShowAll)
                    .font(.caption2)
                    .fontWeight(.medium)
                    .foregroundColor(.accentColor)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 3)
                    .background(Capsule().fill(Color.accentColor.opacity(0.12)))
            }
            .buttonStyle(.plain)
            .help(L10n.gitScopeShowAll)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(Color.orange.opacity(0.08))
    }

    /// Empty state of an active scope: it says so when other folders do have changes.
    private var emptyScopeView: some View {
        VStack(spacing: 12) {
            Image(systemName: "folder")
                .font(.title)
                .foregroundColor(.secondary)
            Text(L10n.gitScopeNoChangesInFolder)
                .font(.headline)
            if let c = changes, c.totalCount > 0 {
                Text(L10n.gitScopeHintCheckRepo)
                    .font(.caption)
                    .foregroundColor(.secondary)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 16)
                Button {
                    setScopeEnabled(false)
                } label: {
                    Text(L10n.gitScopeShowAll)
                        .font(.caption)
                        .fontWeight(.medium)
                }
                .buttonStyle(.borderless)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// Says that a commit of the history is on screen, with a button back to the working tree.
    @ViewBuilder
    private var commitModeBanner: some View {
        if case .commit(let sha) = displayMode {
            HStack(spacing: 6) {
                Image(systemName: "clock.arrow.circlepath")
                    .font(.caption2)
                    .foregroundColor(.accentColor)
                VStack(alignment: .leading, spacing: 1) {
                    Text(L10n.gitCommitTitle(sha: String(sha.prefix(7))))
                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                    if let subject = commitSubjectText, !subject.isEmpty {
                        Text(subject)
                            .font(.caption2)
                            .foregroundColor(.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
                Button {
                    Task { await switchToWorkingTree() }
                } label: {
                    HStack(spacing: 3) {
                        Image(systemName: "arrow.uturn.left")
                            .font(.system(size: 9, weight: .semibold))
                        Text(L10n.gitWorkingTree)
                            .font(.caption2)
                            .fontWeight(.medium)
                    }
                    .foregroundColor(.accentColor)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 3)
                    .background(Capsule().fill(Color.accentColor.opacity(0.12)))
                }
                .buttonStyle(.plain)
                .help(L10n.gitBackToWorkingTree)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(Color.accentColor.opacity(0.06))
        }
    }

    private var sidebarHeader: some View {
        PanelHeader(
            icon: "arrow.triangle.branch",
            title: headerTitle
        ) {
            if repositories.count > 1 {
                repoPicker.disabled(!engine.isConnected)
            }
            if hasScope {
                scopeToggle
            }
            Button(action: { Task { await refreshChanges() } }) {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 11))
                    .frame(width: 20, height: 20)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!engine.isConnected)
            .help(L10n.gitReload)
            sidebarToggleButton
        }
    }

    /// Collapses or expands the files column. It is in the sidebar's header or, while collapsed, in the
    /// detail's, as in FileExplorerView.
    private var sidebarToggleButton: some View {
        Button {
            withAnimation(.easeInOut(duration: 0.15)) {
                isSidebarCollapsed.toggle()
            }
        } label: {
            Image(systemName: "sidebar.left")
                .font(.system(size: 12))
                .foregroundStyle(isSidebarCollapsed ? Color.accentColor : Color.secondary)
                .frame(width: 20, height: 20)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(L10n.gitToggleSidebar)
    }

    /// The current scope ("backend/" or the whole repository) and a menu to change it. Shown only when
    /// the session's folder is inside the repository.
    private var scopeToggle: some View {
        Menu {
            Section(L10n.gitScopeMenuHeader) {
                Button {
                    setScopeEnabled(true)
                } label: {
                    if isScopeFilterEnabled {
                        Label(scopeLabel, systemImage: "checkmark")
                    } else {
                        Text(scopeLabel)
                    }
                }
                Button {
                    setScopeEnabled(false)
                } label: {
                    if !isScopeFilterEnabled {
                        Label(L10n.gitScopeAllRepo, systemImage: "checkmark")
                    } else {
                        Text(L10n.gitScopeAllRepo)
                    }
                }
            }
        } label: {
            HStack(spacing: 3) {
                Image(systemName: isScopeFilterEnabled ? "folder.fill" : "folder")
                    .font(.system(size: 10, weight: .semibold))
                Text(isScopeFilterEnabled ? scopeLabel : L10n.gitScopeAllRepo)
                    .font(.caption2)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Image(systemName: "chevron.down")
                    .font(.system(size: 8, weight: .semibold))
            }
            .foregroundColor(isScopeFilterEnabled ? .accentColor : .secondary)
            .padding(.horizontal, 5)
            .frame(height: 20)
            .frame(maxWidth: 140)
            .background(
                Capsule().fill(
                    isScopeFilterEnabled ? Color.accentColor.opacity(0.12) : Color.secondary.opacity(0.10)
                )
            )
            .contentShape(Rectangle())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .help(isScopeFilterEnabled ? L10n.gitScopeMenuHeader : L10n.gitScopeAllRepo)
    }

    private func setScopeEnabled(_ enabled: Bool) {
        guard enabled != isScopeFilterEnabled else { return }
        isScopeFilterEnabled = enabled
        UserDefaults.standard.set(enabled, forKey: Self.scopePrefKey(for: sessionCwd))
        // The selected file may be hidden by the new filter, and toggling it does not change
        // `changes`.
        reselectForCurrentFilter()
    }

    /// Moves the selection off a file the filter hides.
    private func reselectForCurrentFilter() {
        let reselected = visibleChanges?.reselect(selectedKey)
        if reselected != selectedKey { selectedKey = reselected }
    }

    private var visibleChangesCount: Int {
        visibleChanges?.totalCount ?? 0
    }

    private var headerTitle: String {
        if repositories.count > 1 {
            let name = repositories.first(where: { $0.root == repositoryPath })?.name ?? "…"
            return "\(name) · \(currentBranch ?? "…")"
        }
        return currentBranch ?? "…"
    }

    private var repoPicker: some View {
        Menu {
            ForEach(repositories) { repo in
                Button {
                    switchRepo(to: repo.root)
                } label: {
                    if repo.root == repositoryPath {
                        Label(repo.name, systemImage: "checkmark")
                    } else {
                        Text(repo.name)
                    }
                }
            }
        } label: {
            HStack(spacing: 2) {
                Image(systemName: "folder")
                    .font(.system(size: 10))
                Image(systemName: "chevron.down")
                    .font(.system(size: 8, weight: .semibold))
            }
            .foregroundColor(.secondary)
            .padding(.horizontal, 4)
            .frame(height: 20)
            .contentShape(Rectangle())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .help(L10n.gitSwitchRepository)
    }

    /// Points the panel at the current session's repo and drops everything
    /// loaded for the previous one, so no stale rows survive a session switch.
    private func startSession() {
        stopWatching()
        // An explicit request (status bar click) wins, then the session's
        // previous choice while that repo is still in the workspace.
        let remembered = Self.rememberedRepoRoots[sessionId]
            .flatMap { root in repositories.contains { $0.root == root } ? root : nil }
        let root = preferredRepoRoot ?? remembered ?? repositories.first?.root ?? fallbackPath
        activeRepoRoot = root
        loadedSessionId = sessionId
        Self.rememberedRepoRoots[sessionId] = root
        selectedKey = nil
        currentBranch = nil
        changes = nil
        loadError = nil
        commitFiles = []
        commitSubjectText = nil
        displayMode = .workingTree
        watcher.forget()
        // `init` only seeds this once per view identity; the next session
        // may have its own stored preference.
        isScopeFilterEnabled = UserDefaults.standard
            .object(forKey: Self.scopePrefKey(for: sessionCwd)) as? Bool ?? true
    }

    private func switchRepo(to root: URL) {
        guard root != activeRepoRoot else { return }
        activeRepoRoot = root
        Self.rememberedRepoRoots[sessionId] = root
        selectedKey = nil
        currentBranch = nil
        changes = nil
        loadError = nil
        commitFiles = []
        commitSubjectText = nil
        displayMode = .workingTree
        watcher.forget()
        Task { await loadChanges() }
        ensureWatcher()
    }

    // MARK: - Change watcher

    /// Starts (or restarts) watching the active repo through the data source: an engine
    /// `git.watch`, whose `git.changed` events reach the watcher. Commit mode shows a fixed
    /// snapshot, so changes on disk do not reload it.
    private func ensureWatcher() {
        guard let root = activeRepoRoot else {
            stopWatching()
            return
        }
        watcher.watch(dataSource, repo: root, isPaused: {
            if case .workingTree = displayMode { return false }
            return true
        }, reload: { await refreshChanges() })
    }

    private func stopWatching() {
        watcher.stop()
    }

    /// Loads the diff of a commit of the history, read-only, and drops the working tree's state.
    private func switchToCommit(sha: String) async {
        displayMode = .commit(sha: sha)
        changes = nil
        selectedKey = nil
        commitFiles = []
        commitSubjectText = nil
        isLoading = true

        async let branchTask = dataSource.currentBranch(repo: repositoryPath)
        async let filesTask = dataSource.loadCommitChanges(sha: sha, repo: repositoryPath)
        async let subjectTask = dataSource.commitSubject(sha: sha, repo: repositoryPath)

        currentBranch = await branchTask
        let files = await filesTask
        commitSubjectText = await subjectTask
        commitFiles = files
        selectedKey = files.first.map { GitFileKey(section: .commit, path: $0.path) }
        isLoading = false
    }

    /// Goes back from a commit to the working tree, from the banner's button.
    private func switchToWorkingTree() async {
        guard displayMode != .workingTree else { return }
        displayMode = .workingTree
        commitFiles = []
        commitSubjectText = nil
        selectedKey = nil
        await loadChanges()
    }

    private var loadingView: some View {
        VStack(spacing: 12) {
            ProgressView()
            Text(L10n.loading)
                .font(.caption)
                .foregroundColor(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var emptyCommitView: some View {
        VStack(spacing: 12) {
            Image(systemName: "questionmark.circle")
                .font(.title)
                .foregroundColor(.secondary)
            Text(L10n.gitCommitNoVisibleChanges)
                .font(.headline)
            Text(L10n.gitCommitNoVisibleChangesHint)
                .font(.caption)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 16)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var commitFilesList: some View {
        List(selection: $selectedKey) {
            Section {
                if isCommitFilesExpanded {
                    ForEach(commitFiles) { file in
                        CommitFileRow(file: file)
                            .equatable()
                            .tag(GitFileKey(section: .commit, path: file.path))
                    }
                }
            } header: {
                SectionHeader(
                    title: L10n.gitCommitFiles,
                    count: commitFiles.count,
                    color: .accentColor,
                    isExpanded: $isCommitFilesExpanded
                )
            }
        }
        // `.inset` paints its own background over the panel's (pure black on iOS in dark mode,
        // bluish on macOS); `.sidebar` with a hidden scroll background does not.
        .listStyle(.sidebar)
        .scrollContentBackground(.hidden)
    }

    private func loadErrorView(_ message: String) -> some View {
        ContentUnavailableView {
            Label(L10n.sessionTabGit, systemImage: "exclamationmark.triangle")
        } description: {
            Text(message)
                .textSelection(.enabled)
        } actions: {
            Button(L10n.retry) { Task { await loadChanges() } }
                .disabled(!engine.isConnected)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var emptyView: some View {
        VStack(spacing: 12) {
            Image(systemName: "checkmark.circle")
                .font(.title)
                .foregroundColor(.green)

            Text(L10n.gitNoChanges)
                .font(.headline)

            Text(L10n.gitDirectoryClean)
                .font(.caption)
                .foregroundColor(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var changesCount: Int {
        (visibleChanges?.unstaged.count ?? 0) + (visibleChanges?.untracked.count ?? 0)
    }

    private var filesList: some View {
        List(selection: $selectedKey) {
            if let changes = visibleChanges {
                if !changes.staged.isEmpty {
                    Section {
                        if isStagedExpanded {
                            ForEach(changes.staged) { file in
                                StagedFileRow(
                                    file: file,
                                    pathPrefix: scopePrefixIfActive,
                                    onUnstage: { unstageFile(file.path) }
                                )
                                .equatable()
                                .tag(GitFileKey(section: .staged, path: file.path))
                            }
                        }
                    } header: {
                        SectionHeader(
                            title: L10n.gitStagedChanges,
                            count: changes.staged.count,
                            color: .green,
                            isExpanded: $isStagedExpanded,
                            onUnstageAll: unstageAll
                        )
                    }
                }

                // Unstaged and untracked together, as in VS Code.
                if changesCount > 0 {
                    Section {
                        if isChangesExpanded {
                            ForEach(changes.unstaged) { file in
                                ChangeFileRow(
                                    file: file,
                                    pathPrefix: scopePrefixIfActive,
                                    onStage: { stageFile(file.path) },
                                    onDiscard: { discardFile(file.path) }
                                )
                                .equatable()
                                .tag(GitFileKey(section: .unstaged, path: file.path))
                            }
                            ForEach(changes.untracked) { file in
                                UntrackedFileRow(
                                    file: file,
                                    pathPrefix: scopePrefixIfActive,
                                    onStage: { stageFile(file.path) },
                                    onDiscard: { discardUntrackedFile(file.path) }
                                )
                                .equatable()
                                .tag(GitFileKey(section: .untracked, path: file.path))
                            }
                        }
                    } header: {
                        SectionHeader(
                            title: L10n.gitChanges,
                            count: changesCount,
                            color: .orange,
                            isExpanded: $isChangesExpanded,
                            onStageAll: stageAll,
                            onDiscardAll: discardAllChanges
                        )
                    }
                }
            }
        }
        // `.sidebar` for the same reason as the commit's file list.
        .listStyle(.sidebar)
        .scrollContentBackground(.hidden)
    }

    /// Prefix the rows cut from their paths; `nil` while the scope is inactive.
    private var scopePrefixIfActive: String? {
        isScopeActive ? scopePrefix : nil
    }

    // MARK: - Git Actions

    private func stageFile(_ path: String) {
        Task {
            await dataSource.perform(.stageFile(path: path), repo: repositoryPath)
            await refreshChanges()
        }
    }

    private func unstageFile(_ path: String) {
        Task {
            await dataSource.perform(.unstageFile(path: path), repo: repositoryPath)
            await refreshChanges()
        }
    }

    private func stageAll() {
        Task {
            await dataSource.perform(.stageAll(pathspec: scopePrefixIfActive), repo: repositoryPath)
            await refreshChanges()
        }
    }

    private func unstageAll() {
        Task {
            await dataSource.perform(.unstageAll(pathspec: scopePrefixIfActive), repo: repositoryPath)
            await refreshChanges()
        }
    }

    private func discardFile(_ path: String) { discard(.discardFile(path: path), [path]) }

    private func discardUntrackedFile(_ path: String) { discard(.removeUntrackedFile(path: path), [path]) }

    private func discardAllChanges() {
        let discarded = (visibleChanges?.unstaged.map(\.path) ?? []) + (visibleChanges?.untracked.map(\.path) ?? [])
        discard(.discardAll(pathspec: scopePrefixIfActive), discarded)
    }

    private func discard(_ action: GitDiffAction, _ paths: [String]) {
        // The panel may show another repository, or another session, by the end.
        let (source, repo, edits) = (dataSource, repositoryPath, edits)
        Task {
            await edits.discard(paths, of: repo, by: action, in: source)
            await refreshChanges()
        }
    }

    // MARK: - Detail View

    /// While the sidebar is collapsed, the button that expands it goes in the detail's header.
    private var detailHeaderAccessory: AnyView? {
        isSidebarCollapsed ? AnyView(sidebarToggleButton) : nil
    }

    @ViewBuilder
    private var detailView: some View {
        if let file = selectedDiffFile {
            GitDiffDetailView(
                file: file,
                repositoryPath: repositoryPath,
                dataSource: dataSource,
                source: detailSource,
                refreshes: refreshes,
                headerAccessory: detailHeaderAccessory,
                edits: edits,
                onSave: { save($0) }
            )
        } else if let key = selectedKey, let file = changes?.untrackedFile(for: key) {
            UntrackedDetailView(file: file, repositoryPath: repositoryPath, dataSource: dataSource, refreshes: refreshes,
                                headerAccessory: detailHeaderAccessory, edits: edits, onSave: { save($0) })
        } else {
            emptyDetailView
        }
    }

    private func save(_ file: GitWorkingFile, overwrites: Bool = false) {
        guard engine.isConnected else {
            file.edits.saveFailed(file.url, message: L10n.engineDataWriteFailed(reason: L10n.knowledgeRemoteNoConnection))
            return
        }
        file.edits.save(file.url, overwrites: overwrites) { text, version in
            await file.source.saveFileContent(path: file.path, repo: file.repo, content: text, replacing: version)
        } ended: { outcome in
            switch outcome {
            case .saved: Task { await refreshChanges() }
            // Another session's question waits for its file to be saved again there.
            case .changed: if file.edits === edits { conflict = file }
            // The detail shows `saveErrors`.
            case .failed: break
            }
        }
    }

    /// The question still to answer: Files may have asked it, about the same file.
    private var openConflict: GitWorkingFile? {
        conflict.flatMap { $0.edits.conflicts.contains($0.url) ? $0 : nil }
    }

    private var selectedDiffFile: DiffFile? {
        guard let key = selectedKey else { return nil }
        if key.section == .commit {
            return commitFiles.first { $0.path == key.path }
        }
        return changes?.diffFile(for: key)
    }

    private var detailSource: DiffContentSource {
        switch displayMode {
        case .workingTree: return .workingTree
        case .commit(let sha): return .commit(sha: sha)
        }
    }

    private var emptyDetailView: some View {
        VStack(spacing: 16) {
            Image(systemName: "doc.text.magnifyingglass")
                .font(.system(size: 48))
                .foregroundColor(.secondary.opacity(0.5))

            Text(L10n.gitSelectFile)
                .font(.headline)
                .foregroundColor(.secondary)

            Text(L10n.gitSelectFileHint)
                .font(.caption)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        // With no file selected there is no detail header for the expand button, so it is drawn
        // where it would be.
        .overlay(alignment: .topLeading) {
            if isSidebarCollapsed {
                sidebarToggleButton
                    .padding(.leading, 12)
                    .padding(.top, (PanelHeaderMetrics.height - 20) / 2)
            }
        }
    }

    // MARK: - Loading

    private func loadChanges() async {
        let repo = repositoryPath
        isLoading = true
        await refreshChanges()
        // A stale load of the previous repo must not hide the new one's spinner.
        if repo == repositoryPath { isLoading = false }
    }

    /// Reloads the changes without a spinner.
    private func refreshChanges() async {
        let repo = repositoryPath
        let loaded: (String?, GitChanges)?
        do {
            loaded = try await engine.readWorkingTree { try await dataSource.workingTree(repo: repo) }
        } catch {
            guard repo == repositoryPath else { return }
            // What was loaded stays, and the next change on disk loads again.
            loadError = L10n.engineDataFailed(reason: error.localizedDescription)
            watcher.forget()
            return
        }
        guard let (newBranch, newChanges) = loaded else { return }
        // A session or repo switch while git ran: these results belong to the
        // previous repo and must not land in the new one.
        guard repo == repositoryPath else { return }
        loadError = nil
        if newBranch != currentBranch { currentBranch = newBranch }
        // No animation and no write when nothing changed: the refresh runs after every agent
        // edit, and animating a full row replacement each time makes the list stutter.
        if newChanges != changes { changes = newChanges }
        refreshes += 1

        // Keys survive a refresh, so this only moves the selection when the
        // selected file left its section (staged/unstaged) or the repo.
        let reselected = visibleChanges?.reselect(selectedKey)
        if reselected != selectedKey { selectedKey = reselected }

        // The total is not filtered by the scope: the listeners follow the repository's state, not
        // the partial view.
        onChangesCountUpdated?(newChanges.totalCount)

        // Kept in step with what was just loaded. Otherwise a stage or unstage from this view, which
        // already calls `refreshChanges`, would refresh again when the watcher saw `.git/index` change.
        let fingerprint = await dataSource.statusFingerprint(repo: repo)
        guard repo == repositoryPath else { return }
        watcher.record(fingerprint)
    }
}

// MARK: - Section Header

private struct GitCommandAvailability: ViewModifier {
    private var engine = SessionViewEngine()

    func body(content: Content) -> some View {
        content.disabled(!engine.isConnected)
    }
}

private struct SectionHeader: View {
    let title: String
    let count: Int
    let color: Color
    var isExpanded: Binding<Bool>? = nil
    var onStageAll: (() -> Void)? = nil
    var onUnstageAll: (() -> Void)? = nil
    var onDiscardAll: (() -> Void)? = nil

    @State private var isHovered = false

    /// The Mac shows the action buttons on hover; a finger has no hover, so on iOS they always show.
    private var actionsVisible: Bool {
        #if os(macOS)
        isHovered
        #else
        true
        #endif
    }

    var body: some View {
        HStack(spacing: 6) {
            if let isExpanded = isExpanded {
                Image(systemName: "chevron.right")
                    .font(.caption2)
                    .foregroundColor(.secondary)
                    .rotationEffect(.degrees(isExpanded.wrappedValue ? 90 : 0))
                    .animation(.easeInOut(duration: 0.2), value: isExpanded.wrappedValue)
                    .frame(width: 10)
            }

            Text("\(count)")
                .font(.caption2)
                .fontWeight(.bold)
                .foregroundColor(.white)
                .padding(.horizontal, 5)
                .padding(.vertical, 1)
                .background(color)
                .clipShape(Capsule())

            Text(title)
                .font(.caption)
                .fontWeight(.semibold)
                .textCase(.uppercase)
                .foregroundColor(.secondary)

            Spacer()

            HStack(spacing: 4) {
                if let onDiscardAll = onDiscardAll {
                    Button(action: onDiscardAll) {
                        Image(systemName: "arrow.uturn.backward")
                            .font(.caption)
                            .foregroundColor(.orange)
                            .frame(width: 22, height: 22)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.gitDiscardAllChanges)
                }

                if let onStageAll = onStageAll {
                    Button(action: onStageAll) {
                        Image(systemName: "plus")
                            .font(.caption)
                            .foregroundColor(.green)
                            .frame(width: 22, height: 22)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.gitStageAll)
                }

                if let onUnstageAll = onUnstageAll {
                    Button(action: onUnstageAll) {
                        Image(systemName: "minus")
                            .font(.caption)
                            .foregroundColor(.red)
                            .frame(width: 22, height: 22)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.gitUnstageAll)
                }
            }
            .modifier(GitCommandAvailability())
            .opacity(actionsVisible ? 1 : 0)
        }
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
        .onTapGesture {
            if let isExpanded = isExpanded {
                withAnimation(.easeInOut(duration: 0.2)) {
                    isExpanded.wrappedValue.toggle()
                }
            }
        }
    }
}

// MARK: - Staged File Row (with an unstage button)

private struct StagedFileRow: View, Equatable {
    let file: DiffFile
    var pathPrefix: String? = nil
    let onUnstage: () -> Void
    @State private var isHovered = false

    /// Closures are left out: they only capture the path, which is compared,
    /// so a refresh that changes another file skips this row's body.
    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.file == rhs.file && lhs.pathPrefix == rhs.pathPrefix
    }

    /// The Mac shows the action buttons on hover; a finger has no hover, so on iOS they always show.
    private var actionsVisible: Bool {
        #if os(macOS)
        isHovered
        #else
        true
        #endif
    }

    private var isDeleted: Bool { file.status == .deleted }

    var body: some View {
        HStack(spacing: 6) {
            VStack(alignment: .leading, spacing: 1) {
                Text(file.fileName)
                    .fontWeight(.medium)
                    .lineLimit(1)
                    .strikethrough(isDeleted, color: .secondary)
                    .foregroundColor(isDeleted ? .secondary : .primary)

                let dir = file.directoryPath(relativeTo: pathPrefix)
                if !dir.isEmpty {
                    Text(dir)
                        .font(.caption2)
                        .foregroundColor(.secondary.opacity(0.7))
                        .lineLimit(1)
                        .strikethrough(isDeleted, color: .secondary.opacity(0.5))
                }
            }

            Spacer()

            Button(action: onUnstage) {
                Image(systemName: "minus")
                    .font(.caption)
                    .foregroundColor(.red)
                    .frame(width: 22, height: 22)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(L10n.gitUnstage)
            .modifier(GitCommandAvailability())
            .opacity(actionsVisible ? 1 : 0)

            Text(file.status.rawValue)
                .font(.system(.caption, design: .monospaced))
                .fontWeight(.semibold)
                .foregroundColor(file.status.color)
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
    }
}

// MARK: - Change File Row (with a stage button)

private struct ChangeFileRow: View, Equatable {
    let file: DiffFile
    var pathPrefix: String? = nil
    let onStage: () -> Void
    var onDiscard: (() -> Void)? = nil
    @State private var isHovered = false

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.file == rhs.file && lhs.pathPrefix == rhs.pathPrefix
    }

    /// The Mac shows the action buttons on hover; a finger has no hover, so on iOS they always show.
    private var actionsVisible: Bool {
        #if os(macOS)
        isHovered
        #else
        true
        #endif
    }

    private var isDeleted: Bool { file.status == .deleted }

    var body: some View {
        HStack(spacing: 6) {
            VStack(alignment: .leading, spacing: 1) {
                Text(file.fileName)
                    .fontWeight(.medium)
                    .lineLimit(1)
                    .strikethrough(isDeleted, color: .secondary)
                    .foregroundColor(isDeleted ? .secondary : .primary)

                let dir = file.directoryPath(relativeTo: pathPrefix)
                if !dir.isEmpty {
                    Text(dir)
                        .font(.caption2)
                        .foregroundColor(.secondary.opacity(0.7))
                        .lineLimit(1)
                        .strikethrough(isDeleted, color: .secondary.opacity(0.5))
                }
            }

            Spacer()

            HStack(spacing: 2) {
                if let onDiscard = onDiscard {
                    Button(action: onDiscard) {
                        Image(systemName: "arrow.uturn.backward")
                            .font(.caption)
                            .foregroundColor(.orange)
                            .frame(width: 22, height: 22)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.gitDiscardChanges)
                }

                Button(action: onStage) {
                    Image(systemName: "plus")
                        .font(.caption)
                        .foregroundColor(.green)
                        .frame(width: 22, height: 22)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.gitAddToStage)
            }
            .modifier(GitCommandAvailability())
            .opacity(actionsVisible ? 1 : 0)

            Text(file.status.rawValue)
                .font(.system(.caption, design: .monospaced))
                .fontWeight(.semibold)
                .foregroundColor(file.status.color)
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
    }
}

// MARK: - Untracked File Row (with a stage button)

private struct UntrackedFileRow: View, Equatable {
    let file: GitUntrackedFile
    var pathPrefix: String? = nil
    let onStage: () -> Void
    var onDiscard: (() -> Void)? = nil
    @State private var isHovered = false

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.file == rhs.file && lhs.pathPrefix == rhs.pathPrefix
    }

    /// The Mac shows the action buttons on hover; a finger has no hover, so on iOS they always show.
    private var actionsVisible: Bool {
        #if os(macOS)
        isHovered
        #else
        true
        #endif
    }

    var body: some View {
        HStack(spacing: 6) {
            VStack(alignment: .leading, spacing: 1) {
                Text(file.fileName)
                    .fontWeight(.medium)
                    .lineLimit(1)

                let dir = file.directoryPath(relativeTo: pathPrefix)
                if !dir.isEmpty {
                    Text(dir)
                        .font(.caption2)
                        .foregroundColor(.secondary.opacity(0.7))
                        .lineLimit(1)
                }
            }

            Spacer()

            HStack(spacing: 2) {
                if let onDiscard = onDiscard {
                    Button(action: onDiscard) {
                        Image(systemName: "arrow.uturn.backward")
                            .font(.caption)
                            .foregroundColor(.orange)
                            .frame(width: 22, height: 22)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.gitDeleteFile)
                }

                Button(action: onStage) {
                    Image(systemName: "plus")
                        .font(.caption)
                        .foregroundColor(.green)
                        .frame(width: 22, height: 22)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.gitAddToStage)
            }
            .modifier(GitCommandAvailability())
            .opacity(actionsVisible ? 1 : 0)

            Text("U")
                .font(.system(.caption, design: .monospaced))
                .fontWeight(.semibold)
                .foregroundColor(.green)
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
    }
}

/// Over the editor, when what it was to show could not be read.
private struct GitUnreadableNotice: View {
    var body: some View {
        VStack(spacing: 12) {
            Image(systemName: "xmark.octagon")
                .font(.system(size: 40))
                .foregroundStyle(.tertiary)
            Text(L10n.filesUnreadable)
                .font(.callout)
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(GitPanelColor.textBackground)
    }
}

// MARK: - Diff Detail View (Monaco)

private struct GitDiffDetailView: View {
    private var engine = SessionViewEngine()
    let file: DiffFile
    let repositoryPath: URL
    let dataSource: GitDiffDataSource
    var source: DiffContentSource = .workingTree
    let refreshes: Int
    /// Extra view at the start of the header (the button that expands a collapsed sidebar).
    var headerAccessory: AnyView? = nil
    let edits: UnsavedEdits
    let onSave: (GitWorkingFile) -> Void

    @Environment(\.colorScheme) private var colorScheme
    @State private var originalContent = GitFileContent.missing
    @State private var modified = GitEditorText()
    /// How many times the file was read again: discarded with its text on screen, or the engine was back
    /// with it unreadable, or still being read, which may fail for the cut.
    @State private var rereads = 0
    @State private var isLoading: Bool = true
    /// What was read last, on screen until the next file is: only another one shows that it is loading.
    @State private var shownKey: String?
    @State private var navigator = DiffNavigator()
    @State private var currentDiffIndex: Int = -1
    @State private var totalDiffs: Int = 0
    /// Language of the file on screen. Set once its content has loaded, so the highlighting does not
    /// change before the text does.
    @State private var displayedLanguage: String = "plaintext"

    private var monacoTheme: String {
        colorScheme == .dark ? "vs-dark" : "vs-light"
    }

    private var fileURL: URL { repositoryPath.appendingPathComponent(file.path) }

    /// Without one of its sides, the other would show as all new or all gone. What is unsaved shows anyway.
    private var isUnreadable: Bool { modified.isUnreadable || (originalContent == .unreadable && !isUnsaved) }

    private var isUnsaved: Bool { source == .workingTree && edits.files.contains(fileURL) }

    /// Path and source together, so changing commit or going back to the working tree reloads the
    /// detail.
    private var fileKey: String {
        switch source {
        case .workingTree: return "wt|\(file.path)"
        case .commit(let sha): return "commit|\(sha)|\(file.path)"
        }
    }

    /// A commit's files do not change with the working tree.
    private var loadKey: String { "\(rereads)|\(source == .workingTree ? refreshes : 0)|\(fileKey)" }

    var body: some View {
        VStack(spacing: 0) {
            fileHeader
            Divider()
            if source == .workingTree, let error = edits.saveErrors[fileURL] {
                SaveErrorBanner(message: error)
                Divider()
            }
            ZStack {
                if shownKey != nil {
                    MonacoDiffView(
                        original: originalContent.text ?? "",
                        modified: modified.text,
                        revision: modified.revision,
                        config: MonacoConfig(
                            language: displayedLanguage,
                            theme: monacoTheme,
                            lineNumbers: true,
                            minimap: false,
                            readOnly: !modified.isEditable || isUnreadable,
                            fontSize: 13
                        ),
                        navigator: navigator,
                        onSave: { _, revision in modified.fileToSave(revision: revision).map(onSave) },
                        onModified: { modified.edited($0, revision: $1) }
                    )
                    if isUnreadable { GitUnreadableNotice() }
                }

                if isLoading, shownKey != fileKey {
                    if shownKey != nil {
                        // A small spinner in the corner: the previous content stays visible until the
                        // new one arrives.
                        VStack {
                            HStack {
                                Spacer()
                                ProgressView()
                                    .controlSize(.small)
                                    .padding(8)
                            }
                            Spacer()
                        }
                        .allowsHitTesting(false)
                    } else {
                        VStack {
                            Spacer()
                            ProgressView()
                            Text(L10n.loading)
                                .font(.caption)
                                .foregroundColor(.secondary)
                                .padding(.top, 8)
                            Spacer()
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
            }
        }
        .background(GitPanelColor.textBackground)
        .task(id: loadKey) {
            if shownKey != fileKey { resetNavigation() }
            await loadContent()
        }
        .onChange(of: modified.discardedRevision) { _, discarded in
            if discarded != nil { rereads += 1 }
        }
        .onChange(of: engine.isConnected) { _, connected in
            if connected, isLoading || modified.isUnreadable || originalContent == .unreadable { rereads += 1 }
        }
    }

    private func resetNavigation() {
        currentDiffIndex = -1
        totalDiffs = 0
        navigator.reset()
    }

    private func loadContent() async {
        isLoading = true
        let before = (originalContent, modified.revision)

        switch source {
        case .workingTree:
            let shown = GitWorkingFile(path: file.path, repo: repositoryPath, edits: edits, source: dataSource)
            let (working, original) = await shown.read { [dataSource, path = file.path, repositoryPath] in
                await dataSource.fileContent(.head, path: path, repo: repositoryPath)
            }
            // The user is on another file by now.
            guard !Task.isCancelled else { return }
            originalContent = original
            modified.show(working, of: shown)
        case .commit(let sha):
            // For a rename, the content before it is under `oldPath`.
            let parentPath = file.oldPath ?? file.path
            async let originalTask = dataSource.fileContent(.commitParent(sha: sha), path: parentPath, repo: repositoryPath)
            async let modifiedTask = dataSource.fileContent(.commit(sha: sha), path: file.path, repo: repositoryPath)
            let (original, committed) = await (originalTask, modifiedTask)
            guard !Task.isCancelled else { return }
            originalContent = original
            modified.showReadOnly(committed)
        }

        if before != (originalContent, modified.revision) { resetNavigation() }
        displayedLanguage = MonacoConfig.languageForFile(file.path)
        shownKey = fileKey
        isLoading = false
    }

    private func goToNext() {
        Task {
            let info = await navigator.next()
            currentDiffIndex = info.index
            totalDiffs = info.total
        }
    }

    private func goToPrevious() {
        Task {
            let info = await navigator.previous()
            currentDiffIndex = info.index
            totalDiffs = info.total
        }
    }

    private var fileHeader: some View {
        HStack(spacing: 8) {
            if let headerAccessory {
                headerAccessory
            }

            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 5) {
                    Text(file.path)
                        .font(.system(.callout, design: .monospaced))
                        .lineLimit(1)
                    if isUnsaved { UnsavedFileDot() }
                }

                if let oldPath = file.oldPath {
                    Text(L10n.gitRenamedFrom(path: oldPath))
                        .font(.caption2)
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                }
            }

            Spacer()

            // Diff navigation
            HStack(spacing: 4) {
                Button(action: goToPrevious) {
                    Image(systemName: "chevron.up")
                        .font(.system(size: 11, weight: .semibold))
                        .frame(width: 24, height: 20)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.gitPreviousChange)

                if totalDiffs > 0 {
                    Text("\(currentDiffIndex + 1)/\(totalDiffs)")
                        .font(.system(.caption, design: .monospaced))
                        .foregroundColor(.secondary)
                        .frame(minWidth: 32)
                }

                Button(action: goToNext) {
                    Image(systemName: "chevron.down")
                        .font(.system(size: 11, weight: .semibold))
                        .frame(width: 24, height: 20)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.gitNextChange)
            }

            HStack(spacing: 12) {
                if file.additions > 0 {
                    Text("+\(file.additions)")
                        .font(.system(.caption, design: .monospaced))
                        .fontWeight(.semibold)
                        .foregroundColor(.green)
                }
                if file.deletions > 0 {
                    Text("-\(file.deletions)")
                        .font(.system(.caption, design: .monospaced))
                        .fontWeight(.semibold)
                        .foregroundColor(.red)
                }
            }
        }
        .padding(.horizontal, 12)
        .frame(height: PanelHeaderMetrics.height)
        .background(GitPanelColor.windowBackground)
    }
}

// MARK: - Untracked Detail View

private struct UntrackedDetailView: View {
    private var engine = SessionViewEngine()
    let file: GitUntrackedFile
    let repositoryPath: URL
    let dataSource: GitDiffDataSource
    let refreshes: Int
    /// Extra view at the start of the header (the button that expands a collapsed sidebar).
    var headerAccessory: AnyView? = nil
    let edits: UnsavedEdits
    let onSave: (GitWorkingFile) -> Void

    @Environment(\.colorScheme) private var colorScheme
    @State private var content = GitEditorText()
    /// How many times the file was read again: discarded with its text on screen, or the engine was back
    /// with it unreadable, or still being read, which may fail for the cut.
    @State private var rereads = 0
    @State private var isLoading = true
    /// What was read last, on screen until the next file is: only another one shows that it is loading.
    @State private var shownKey: String?
    @State private var displayedLanguage: String = "plaintext"

    private var monacoTheme: String {
        colorScheme == .dark ? "vs-dark" : "vs-light"
    }

    private var fileURL: URL { repositoryPath.appendingPathComponent(file.path) }
    private var fileKey: String { file.path }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                if let headerAccessory {
                    headerAccessory
                }

                HStack(spacing: 5) {
                    Text(file.path)
                        .font(.system(.callout, design: .monospaced))
                        .lineLimit(1)
                    if edits.files.contains(fileURL) { UnsavedFileDot() }
                }

                Spacer()

                Text(L10n.gitNewFile)
                    .font(.system(.caption, design: .monospaced))
                    .fontWeight(.semibold)
                    .foregroundColor(.green)
            }
            .padding(.horizontal, 12)
            .frame(height: PanelHeaderMetrics.height)
            .background(GitPanelColor.windowBackground)

            Divider()

            if let error = edits.saveErrors[fileURL] {
                SaveErrorBanner(message: error)
                Divider()
            }

            ZStack {
                if shownKey != nil {
                    MonacoEditorView(
                        content: content.text,
                        revision: content.revision,
                        config: MonacoConfig(
                            language: displayedLanguage,
                            theme: monacoTheme,
                            lineNumbers: true,
                            minimap: false,
                            readOnly: !content.isEditable,
                            fontSize: 13
                        ),
                        onSave: { _, revision in content.fileToSave(revision: revision).map(onSave) },
                        onModified: { content.edited($0, revision: $1) }
                    )
                    if content.isUnreadable { GitUnreadableNotice() }
                }
                if isLoading, shownKey != fileKey {
                    if shownKey != nil {
                        VStack {
                            HStack {
                                Spacer()
                                ProgressView()
                                    .controlSize(.small)
                                    .padding(8)
                            }
                            Spacer()
                        }
                        .allowsHitTesting(false)
                    } else {
                        VStack {
                            Spacer()
                            ProgressView()
                            Spacer()
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
            }
        }
        .background(GitPanelColor.textBackground)
        .onChange(of: content.discardedRevision) { _, discarded in
            if discarded != nil { rereads += 1 }
        }
        .onChange(of: engine.isConnected) { _, connected in
            if connected, isLoading || content.isUnreadable { rereads += 1 }
        }
        .task(id: "\(rereads)|\(refreshes)|\(fileKey)") {
            isLoading = true
            let shown = GitWorkingFile(path: file.path, repo: repositoryPath, edits: edits, source: dataSource)
            let working = await shown.read()
            guard !Task.isCancelled else { return }
            content.show(working, of: shown)
            displayedLanguage = MonacoConfig.languageForFile(file.path)
            shownKey = fileKey
            isLoading = false
        }
    }
}

// MARK: - Hunk View

private struct HunkView: View {
    let hunk: DiffHunk

    var body: some View {
        LazyVStack(alignment: .leading, spacing: 0) {
            Text(hunk.header)
                .font(.system(.caption, design: .monospaced))
                .foregroundColor(.secondary)
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.secondary.opacity(0.1))

            ForEach(hunk.lines) { line in
                DiffLineRow(line: line)
            }
        }
    }
}

// MARK: - Diff Line Row

private struct DiffLineRow: View {
    let line: DiffLine

    var body: some View {
        HStack(spacing: 0) {
            Text(lineNumbers)
                .font(.system(.caption, design: .monospaced))
                .foregroundColor(.secondary)
                .frame(width: 80, alignment: .trailing)
                .padding(.trailing, 8)

            Text(line.type.prefix + line.content)
                .font(.system(.body, design: .monospaced))
                .foregroundColor(lineColor)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 1)
        .padding(.horizontal, 4)
        .background(backgroundColor)
        .drawingGroup()
    }

    private var lineNumbers: String {
        let old = line.oldLineNumber.map { String(format: "%4d", $0) } ?? "    "
        let new = line.newLineNumber.map { String(format: "%4d", $0) } ?? "    "
        return "\(old) \(new)"
    }

    private var lineColor: Color {
        switch line.type {
        case .addition: return .green
        case .deletion: return .red
        case .context, .empty: return .primary
        }
    }

    private var backgroundColor: Color {
        switch line.type {
        case .addition: return Color.green.opacity(0.15)
        case .deletion: return Color.red.opacity(0.15)
        case .context, .empty: return .clear
        }
    }
}

// MARK: - Commit File Row (no actions)

private struct CommitFileRow: View, Equatable {
    let file: DiffFile

    private var isDeleted: Bool { file.status == .deleted }

    var body: some View {
        HStack(spacing: 6) {
            VStack(alignment: .leading, spacing: 1) {
                Text(file.fileName)
                    .fontWeight(.medium)
                    .lineLimit(1)
                    .strikethrough(isDeleted, color: .secondary)
                    .foregroundColor(isDeleted ? .secondary : .primary)

                if !file.directoryPath.isEmpty {
                    Text(file.directoryPath)
                        .font(.caption2)
                        .foregroundColor(.secondary.opacity(0.7))
                        .lineLimit(1)
                        .strikethrough(isDeleted, color: .secondary.opacity(0.5))
                }
            }

            Spacer()

            Text(file.status.rawValue)
                .font(.system(.caption, design: .monospaced))
                .fontWeight(.semibold)
                .foregroundColor(file.status.color)
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
    }
}

// MARK: - DiffFile Extensions

extension DiffFile {
    var directoryPath: String {
        let dir = (path as NSString).deletingLastPathComponent
        return dir.isEmpty ? "/" : dir
    }

    /// The folder shown to the user, without `prefix` when the path is under the scope: relative to the
    /// session's folder.
    func directoryPath(relativeTo prefix: String?) -> String {
        guard let prefix, !prefix.isEmpty, path.hasPrefix(prefix) else {
            return directoryPath
        }
        let stripped = String(path.dropFirst(prefix.count))
        let dir = (stripped as NSString).deletingLastPathComponent
        return dir.isEmpty ? "." : dir
    }
}

extension GitUntrackedFile {
    func directoryPath(relativeTo prefix: String?) -> String {
        guard let prefix, !prefix.isEmpty, path.hasPrefix(prefix) else {
            return directoryPath
        }
        let stripped = String(path.dropFirst(prefix.count))
        let dir = (stripped as NSString).deletingLastPathComponent
        return dir.isEmpty ? "." : dir
    }
}
