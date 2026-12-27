// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Project file explorer: a sidebar with the working directory tree and, beside it, the open files
// (Monaco for text, which can be edited and saved, and viewers for images, PDFs and the rest).

import SwiftUI
import os
#if canImport(UIKit)
import UIKit
#endif

public struct FileExplorerView: View {
    private var engine = SessionViewEngine()
    let sessionId: UUID
    let workingDirectory: URL
    /// Where the files come from; the view does not know whether that is this machine or another.
    let dataSource: FileExplorerDataSource
    /// iPhone layout: the tree and the open file take the whole width in turn
    /// instead of sharing it. `isSidebarCollapsed` says which one shows.
    let isCompact: Bool

    @Environment(\.colorScheme) private var colorScheme
    @State private var rootChildren: [FileExplorerNode] = []
    @State private var selectedURL: URL?
    @State private var expanded: Set<URL> = []
    @State private var fileContent: FileContentState = .empty
    @State private var sidebarWidth: CGFloat = 280
    /// Lets the panel jump to a line when the agent opens a file with `open_file`.
    @State private var monacoController = MonacoEditorController()
    /// Line to reveal once the selected file loads. Cleared when applied, so a theme change or a
    /// tree refresh does not apply it again.
    @State private var pendingRevealLine: Int?
    @State private var pendingRevealColumn: Int?
    @State private var pendingRevealEndLine: Int?
    @State private var pendingRevealEndColumn: Int?
    /// The text file mounted in Monaco. Kept through `.loading`, `.empty` and the rest so the
    /// editor is not torn down: it takes about a second to start.
    @State private var mounted: MountedText?
    private var mountedURL: URL? { mounted?.file }
    private var mountedContent: String { mounted?.text ?? "" }
    /// Changes whenever Monaco must be given `mountedContent`.
    private var mountedRevision: Int { mounted?.revision ?? 0 }
    /// The data source's change observer: reloads the open file and the expanded folders whoever
    /// changes them (the agent, a terminal command, another editor).
    @State private var watchToken: FileExplorerWatchToken?
    /// The file the viewer has, followed on its own: a change shows with or without a repository.
    @State private var shown: ShownFile?
    /// The file on its way to the viewer; the last one asked for is the one that arrives.
    @State private var loading: ShownFile?
    /// The tab with unsaved text the user is closing, and whether they are being asked about it.
    @State private var closing: URL?
    @State private var isAskingToClose = false
    /// Git status by file, which colors the names in the tree. Reloaded on appear and after each
    /// change the observer reports.
    @State private var gitStatus: [URL: GitFileStatus] = [:]
    /// Changes waiting for the next batched status refresh, that refresh, and
    /// the status load in flight.
    @State private var pendingGitChanges: [URL] = []
    @State private var gitRefreshTask: Task<Void, Never>?
    @State private var gitStatusTask: Task<Void, Never>?
    /// Editor state (cursor, selection, scroll) by file: saved when leaving a file and restored on
    /// coming back to it.
    @State private var savedViewStates: [URL: String] = [:]
    /// What the user has not saved in the session whose state the panel holds. It belongs to the
    /// session: it outlives the panel and session switches.
    @State private var edits: UnsavedEdits
    /// Markdown files shown formatted instead of as source.
    @State private var formattedFiles: Set<URL> = []
    /// The last formatted document prepared. Until a file's is here, what was on screen stays.
    @State private var formattedDocument: MarkdownFileDocument?
    /// Tabs of the open files, in the order they were opened.
    @State private var openTabs: [URL] = []
    /// The active tab: the last file shown. It differs from `selectedURL` when the user selects a
    /// folder in the tree, which is highlighted while the viewer keeps its tab.
    @State private var activeTabURL: URL?
    /// Tree collapsed: the editor takes the whole width.
    @State private var isSidebarCollapsed: Bool = false
    /// File Monaco was last mounted with. Switching to a session with no open
    /// file keeps the editor alive (emptied, behind the placeholder) instead
    /// of tearing it down: rebuilding Monaco costs about a second.
    @State private var editorHostURL: URL?
    /// Session switches still being applied. While non-zero the panel is
    /// covered, so the outgoing session's tree and file never show under the
    /// incoming session.
    @State private var pendingSessionSwitches = 0
    @State private var sessionSwitchTask: Task<Void, Never>?
    /// Selection set from a restored snapshot whose file is already in
    /// Monaco: `onChange(of: selectedURL)` must not load it again, or it would
    /// capture the outgoing editor state under the incoming file.
    @State private var restoredSelection: RestoredSelection?
    /// Quick Look previews of the open tabs, with their downloads and copies.
    @State private var previews = FilePreviewTabs()
    @Environment(\.projectPathsAreLocal) private var projectPathsAreLocal

    private struct RestoredSelection: Equatable {
        let url: URL?
    }

    /// What the explorer shows. One change handler sees both parts, so a
    /// session switch is never mistaken for a cwd change of the same session.
    private struct Target: Equatable {
        let sessionId: UUID
        let workingDirectory: URL
    }

    /// Shared by the tree's header and the tab strip, and the same as the other panels' headers, so
    /// the bars line up.
    private let toolbarHeight: CGFloat = PanelHeaderMetrics.height

    private var monacoTheme: String {
        colorScheme == .dark ? "vs-dark" : "vs-light"
    }

    /// Background of the viewer where Monaco is not drawing (placeholders, loading, binaries). On
    /// iOS it is the secondary background of the other panels, not `systemBackground`, which is pure
    /// black in dark mode.
    private var viewerBackground: Color {
        #if os(macOS)
        Color(nsColor: .textBackgroundColor)
        #else
        Color(uiColor: .secondarySystemBackground)
        #endif
    }

    /// Quick Look opens the project's file where it is only with the Mac's own engine: on the
    /// iPhone and the iPad the engine is always another machine.
    private var previewsReadPathsInPlace: Bool {
        #if os(macOS)
        projectPathsAreLocal
        #else
        false
        #endif
    }

    public init(
        sessionId: UUID,
        workingDirectory: URL,
        dataSource: FileExplorerDataSource,
        isCompact: Bool = false
    ) {
        self.sessionId = sessionId
        self.workingDirectory = workingDirectory
        self.dataSource = dataSource
        self.isCompact = isCompact

        // Starts from the session's saved snapshot. SwiftUI unmounts the view when the user goes to
        // another tab, which would otherwise lose the open file, the cursor and the expanded tree.
        let snap = EditorStateRegistry.shared.snapshot(for: sessionId)
            ?? EditorStateRegistry.ExplorerSnapshot()
        self._selectedURL = State(initialValue: snap.selectedURL)
        self._expanded = State(initialValue: snap.expanded)
        let edits = EditorStateRegistry.shared.edits(for: sessionId)
        let mounted = Self.mountedText(of: snap, edits)
        self._edits = State(initialValue: edits)
        self._mounted = State(initialValue: mounted)
        self._savedViewStates = State(initialValue: snap.savedViewStates)
        self._sidebarWidth = State(initialValue: snap.sidebarWidth)
        self._formattedFiles = State(initialValue: snap.formattedFiles)
        self._openTabs = State(initialValue: snap.openTabs)
        self._activeTabURL = State(initialValue: snap.activeTabURL)
        // Compact has nothing to show behind a hidden tree without an open file.
        self._isSidebarCollapsed = State(
            initialValue: snap.isSidebarCollapsed && !(isCompact && snap.openTabs.isEmpty)
        )
        self._editorHostURL = State(initialValue: snap.mountedURL)
        // Gives Monaco the mounted file's content on the first render, so it is not empty while
        // the file is read again.
        if let mounted {
            self._fileContent = State(initialValue: .text(mounted.text, mounted.file))
        }
    }

    /// The text of the file mounted in `snap`: the unsaved one, if any.
    private static func mountedText(of snap: EditorStateRegistry.ExplorerSnapshot, _ edits: UnsavedEdits) -> MountedText? {
        snap.mountedURL.map {
            edits.mount($0, text: snap.mountedContent, version: snap.mountedVersion, wasUnsaved: snap.isMountedUnsaved)
        }
    }

    /// Tree beside the viewer (Mac, iPad) or, in compact, one over the other.
    @ViewBuilder
    private var panels: some View {
        if isCompact {
            // The viewer stays mounted under the tree: rebuilding Monaco
            // costs about a second.
            ZStack {
                detail
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                if !isSidebarCollapsed {
                    sidebar
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(viewerBackground)
                        .transition(.move(edge: .leading))
                }
            }
        } else {
            HStack(spacing: 0) {
                // Collapsing animates the width, with the view still mounted and clipped: removing it
                // makes SwiftUI shrink it vertically instead of sliding it.
                sidebar
                    .frame(width: isSidebarCollapsed ? 0 : sidebarWidth)
                    .clipped()
                    .opacity(isSidebarCollapsed ? 0 : 1)
                if !isSidebarCollapsed {
                    Divider()
                }
                detail
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }

    public var body: some View {
        panels
        .overlay {
            if pendingSessionSwitches > 0 {
                viewerBackground
            }
        }
        .onAppear {
            Task { @MainActor in
                await loadRoot()
                // Nodes rebuilt from the snapshot have `children == nil`, so
                // the folders the user had open would show empty.
                if !expanded.isEmpty {
                    await ensureExpandedHierarchyLoaded(in: rootChildren, changed: [])
                }
            }
            startWatching()
            refreshGitStatus()
            EditorStateRegistry.shared.register(
                sessionId: sessionId,
                controller: monacoController,
                workingDirectory: workingDirectory,
                openFile: mountedURL
            )
            // An `open_file` request that arrived while the panel was not mounted (the user was
            // on the agent's tab, say) is handled now.
            if let pending = EditorStateRegistry.shared.takePendingOpen(sessionId: sessionId) {
                handleOpenRequest(pending)
            } else {
                showRestoredFile()
            }
        }
        .onDisappear {
            stopWatching()
            stopShowing()
            cancelGitStatusRefresh()
            persistSnapshot()
            sessionSwitchTask?.cancel()
            EditorStateRegistry.shared.unregister(sessionId: sessionId, controller: monacoController)
            // Closing the panel stops its downloads and removes its copies.
            previews.closeAll()
        }
        .onChange(of: Target(sessionId: sessionId, workingDirectory: workingDirectory)) { old, new in
            if old.sessionId != new.sessionId {
                beginSessionSwitch(from: old.sessionId, to: new.sessionId)
                return
            }
            stopWatching()
            stopShowing()
            cancelGitStatusRefresh()
            previews.closeAll()
            selectedURL = nil
            expanded.removeAll()
            mount(nil)
            fileContent = .empty
            gitStatus = [:]
            formattedFiles.removeAll()
            formattedDocument = nil
            openTabs = []
            activeTabURL = nil
            Task { await loadRoot() }
            startWatching()
            refreshGitStatus()
            EditorStateRegistry.shared.register(
                sessionId: sessionId,
                controller: monacoController,
                workingDirectory: workingDirectory,
                openFile: nil
            )
        }
        // Saved as it changes, not only when the panel goes away: SwiftUI may
        // mount the session's next panel before this one disappears.
        .onChange(of: currentSnapshot) { persistSnapshot() }
        .onChange(of: pendingSessionSwitches) { persistSnapshot() }
        .onChange(of: mountedURL) { _, newValue in
            if let newValue { editorHostURL = newValue }
            EditorStateRegistry.shared.updateOpenFile(sessionId: sessionId, url: newValue)
        }
        .onChange(of: discardedRevision, initial: true) { _, discarded in
            if discarded != nil { refreshMountedFile() }
        }
        .onChange(of: selectedURL) { _, newValue in
            if let restored = restoredSelection {
                restoredSelection = nil
                if restored.url == newValue { return }
            }
            loadContent(for: newValue)
        }
        .onReceive(NotificationCenter.default.publisher(for: .openFileRequested)) { notification in
            // During a session switch the request stays in the registry: the
            // switch would overwrite it with the incoming snapshot, and picks
            // it up when it finishes.
            guard let request = notification.userInfo?["request"] as? OpenFileRequest,
                  request.sessionId == sessionId,
                  pendingSessionSwitches == 0 else { return }
            // Taken from the registry so `onAppear` does not handle it again if the panel is
            // mounted anew.
            _ = EditorStateRegistry.shared.takePendingOpen(sessionId: sessionId)
            handleOpenRequest(request)
        }
        .overwriteAlert(presenting: conflict) { url in
            edits.keepEditing(url)
            saveFile(url: url, overwrites: true)
        } keepEditing: { url in
            edits.keepEditing(url)
        }
        .alert(closing.map { L10n.filesUnsavedTitle(file: $0.lastPathComponent) } ?? "",
               isPresented: $isAskingToClose, presenting: closing) { url in
            Button(L10n.save) { saveAndClose(url) }
            Button(L10n.filesDiscard, role: .destructive) { closeTab(url) }
            Button(L10n.cancel, role: .cancel) {}
        } message: { _ in
            Text(L10n.filesUnsavedMessage)
        }
    }

    /// The file on screen whose save found another program's changes. The question of any other
    /// waits until its tab is shown.
    private var conflict: URL? {
        guard pendingSessionSwitches == 0, !isAskingToClose, let url = activeTabURL else { return nil }
        return edits.conflicts.contains(url) ? url : nil
    }

    // MARK: - Sidebar (tree)

    /// Compact header of the tree: root folder, reload and collapse. The panel has no `PanelHeader`:
    /// its split and close controls are in the session's tab bar.
    private var sidebarHeader: some View {
        HStack(spacing: 6) {
            Image(systemName: "folder")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            Text(workingDirectory.lastPathComponent)
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer()
            Button {
                refreshTree()
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
            .help(L10n.filesRescan)
            if !isCompact || !openTabs.isEmpty {
                sidebarToggleButton
            }
        }
        .padding(.horizontal, 10)
        .frame(height: toolbarHeight)
    }

    /// Collapses or expands the tree. It is in the tree's header or, while the tree is collapsed, at
    /// the start of the tab strip.
    @ViewBuilder
    private var sidebarToggleButton: some View {
        if isCompact {
            compactPanelSwitchButton
        } else {
            Button {
                withAnimation(.easeInOut(duration: 0.15)) {
                    isSidebarCollapsed.toggle()
                }
            } label: {
                Image(systemName: "sidebar.left")
                    .font(.system(size: 12))
                    .foregroundStyle(isSidebarCollapsed ? Color.accentColor : Color.secondary)
            }
            .buttonStyle(.plain)
            .help(L10n.filesToggleTree)
        }
    }

    /// Compact: back to the tree from the file, or on to the open file from
    /// the tree. A finger-sized target, unlike the pointer-sized toggle.
    private var compactPanelSwitchButton: some View {
        Button {
            withAnimation(.easeInOut(duration: 0.15)) {
                isSidebarCollapsed.toggle()
            }
        } label: {
            Image(systemName: isSidebarCollapsed ? "chevron.left" : "doc.text")
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(Color.accentColor)
                .frame(minWidth: 36, minHeight: toolbarHeight)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(isSidebarCollapsed ? L10n.filesBackToTree : L10n.filesShowOpenFile)
    }

    /// Compact: a tapped file takes the whole width. The row calls this on
    /// every tap, so the file already selected shows again too.
    private func showFileInCompact(_ url: URL) {
        selectedURL = url
        withAnimation(.easeInOut(duration: 0.15)) {
            isSidebarCollapsed = true
        }
    }

    private var sidebar: some View {
        VStack(spacing: 0) {
            sidebarHeader
            Divider()
            if rootChildren.isEmpty {
                emptyTree
            } else {
                List(selection: $selectedURL) {
                    ForEach(rootChildren) { node in
                        FileNodeRow(
                            node: node,
                            expanded: $expanded,
                            selectedURL: $selectedURL,
                            gitStatus: gitStatus,
                            dataSource: dataSource,
                            isCompact: isCompact,
                            onFileTap: isCompact ? { showFileInCompact($0) } : nil
                        )
                    }
                    // The path bar's divider is the line above the first row.
                    .listSectionSeparator(isCompact ? .hidden : .automatic, edges: .top)
                }
                .modifier(TreeListStyle(isCompact: isCompact))
                .scrollContentBackground(.hidden)
            }
        }
        #if os(macOS)
        .background(Color(NSColor.controlBackgroundColor).opacity(0.5))
        #else
        .background(Color(uiColor: .secondarySystemBackground).opacity(0.5))
        #endif
    }

    private var emptyTree: some View {
        VStack(spacing: 10) {
            Spacer()
            Image(systemName: "folder.badge.questionmark")
                .font(.system(size: 28))
                .foregroundStyle(.tertiary)
            Text(L10n.filesEmptyFolder)
                .font(.caption)
                .foregroundStyle(.secondary)
            Spacer()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding(.horizontal, 12)
    }

    // MARK: - Detail (viewer)

    /// The viewer. Monaco is mounted once, with the first text file, and reused by changing its
    /// content and language: a new WKWebView takes about a second to start. The states without text
    /// (folder, binary, loading) are drawn over the editor, and the tab strip above it all.
    @ViewBuilder
    private var detail: some View {
        VStack(spacing: 0) {
            // Also without tabs while the tree is collapsed: the button that brings it back is here.
            if !openTabs.isEmpty || isSidebarCollapsed {
                editorTabBar
                Divider()
            }
            if let url = activeTabURL, let error = edits.saveErrors[url] {
                SaveErrorBanner(message: error)
                    .background(viewerBackground)
                Divider()
            }
            editorArea
        }
    }

    /// The strip of open files: one tab each, the active one highlighted, an orange dot on those with
    /// unsaved text.
    private var editorTabBar: some View {
        HStack(spacing: 0) {
            if isSidebarCollapsed {
                sidebarToggleButton
                    .padding(.leading, isCompact ? 2 : 10)
            }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 2) {
                    ForEach(openTabs, id: \.self) { url in
                        editorTab(for: url)
                    }
                }
                .padding(.horizontal, 6)
                .frame(height: toolbarHeight)
            }
            #if os(iOS)
            // The strip is a bar, not the screen's content: pushed on the iPhone it is the first
            // scroll view under the navigation bar, which would draw its edge effect over it.
            .scrollEdgeEffectHidden(isCompact, for: .top)
            #endif
            if case .text(_, let url) = fileContent, MarkdownFilePreview.supports(url) {
                let formatted = formattedFiles.contains(url)
                let action = formatted ? L10n.filesShowSource : L10n.filesShowMarkdown
                Button {
                    if formatted { stopFormatting(url) } else { formattedFiles.insert(url) }
                } label: {
                    Image(systemName: formatted ? "chevron.left.forwardslash.chevron.right" : "eye")
                        .frame(minWidth: 32, minHeight: toolbarHeight)
                }
                .buttonStyle(.plain).accessibilityLabel(action).help(action).padding(.trailing, 6)
            }
            #if os(iOS)
            // Touch devices need a button to save: they may have no ⌘S.
            if let mounted = mountedURL, edits.files.contains(mounted) {
                Button {
                    saveMountedFile()
                } label: {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 15))
                        .foregroundStyle(Color.accentColor)
                }
                .buttonStyle(.plain)
                .disabled(!engine.isConnected)
                .accessibilityLabel(L10n.save)
                .padding(.trailing, 10)
            }
            #endif
        }
        .frame(height: toolbarHeight)
        .background(viewerBackground.opacity(0.6))
    }

    private func editorTab(for url: URL) -> some View {
        let isActive = url == activeTabURL
        return HStack(spacing: 5) {
            Text(url.lastPathComponent)
                .font(.system(size: 12, weight: isActive ? .medium : .regular))
                .foregroundStyle(isActive ? Color.primary : Color.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
                .frame(maxWidth: 160)
            if edits.files.contains(url) {
                UnsavedFileDot()
            }
            Button {
                askToClose(url)
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 8, weight: .semibold))
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.close)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .background(
            RoundedRectangle(cornerRadius: 5)
                .fill(isActive ? Color.secondary.opacity(0.18) : Color.clear)
        )
        .contentShape(Rectangle())
        .onTapGesture {
            // The `onChange` of `selectedURL` loads the content and moves the tree's highlight.
            selectedURL = url
        }
        .contextMenu {
            Button(L10n.close) { askToClose(url) }
        }
    }

    private func addTab(_ url: URL) {
        guard !openTabs.contains(url) else { return }
        openTabs.append(url)
    }

    /// The user closes a tab: with unsaved text, they say first what to do with it.
    private func askToClose(_ url: URL) {
        guard edits.files.contains(url) else { return closeTab(url) }
        closing = url
        isAskingToClose = true
    }

    /// Closes the tab once its text is saved. When it cannot be, the tab stays and shows why.
    private func saveAndClose(_ url: URL) {
        guard edits.files.contains(url) else { return closeTab(url) }
        let edits = edits
        saveFile(url: url) { outcome in
            // Another session took the panel, or there is more unsaved text.
            guard edits === self.edits else { return }
            if case .saved = outcome {
                if !edits.files.contains(url) { closeTab(url) }
            } else {
                selectedURL = url
            }
        }
    }

    /// Closes a tab, dropping its unsaved text and its editor state. If it was the active one, its
    /// nearest neighbor becomes active; with none left, the viewer empties.
    private func closeTab(_ url: URL) {
        guard let index = openTabs.firstIndex(of: url) else { return }
        openTabs.remove(at: index)
        stopFormatting(url)
        previews.close(url)
        edits.discard(url)
        savedViewStates.removeValue(forKey: url)
        // Unmounted when Monaco holds the closed file, even if its tab was not the visible one (an
        // image was, say), so a later state capture does not bring its entries back.
        if mountedURL == url {
            mount(nil)
            editorHostURL = nil
        }
        guard activeTabURL == url else { return }
        activeTabURL = nil
        stopShowing()
        if openTabs.isEmpty {
            fileContent = .empty
            if selectedURL == url { selectedURL = nil }
            if isCompact { isSidebarCollapsed = false }
        } else {
            selectedURL = openTabs[min(index, openTabs.count - 1)]
        }
    }

    /// `url` goes back to its text. Its document goes too: the text may change before the next one.
    private func stopFormatting(_ url: URL) {
        formattedFiles.remove(url)
        if formattedDocument?.source.url == url { formattedDocument = nil }
    }

    /// What the formatted view of the file on screen has to show, if that is how it is shown.
    private var formattedSource: MarkdownFileDocument.Source? {
        guard case .text(_, let url) = fileContent, formattedFiles.contains(url) else { return nil }
        return .init(url: url, text: edits.text(of: url) ?? mountedContent)
    }

    /// The document that covers the editor. It stays while another file is on its way.
    private var shownDocument: MarkdownFileDocument? {
        guard let document = formattedDocument, formattedFiles.contains(document.source.url) else { return nil }
        switch fileContent {
        case .text(_, let url): return url == document.source.url ? document : nil
        case .loading: return mountedURL == document.source.url ? document : nil
        default: return nil
        }
    }

    @ViewBuilder
    private var editorArea: some View {
        if isCompact {
            // The iPhone's file reaches the screen's bottom edge, as any scrolling content does:
            // the home indicator's area is the editor's own space after the last line.
            // The reader reaches the edge too, or the inset it reads would be none.
            GeometryReader { proxy in
                editorStack(bottomInset: proxy.safeAreaInsets.bottom)
                    .ignoresSafeArea(.container, edges: .bottom)
            }
            .ignoresSafeArea(.container, edges: .bottom)
        } else {
            editorStack(bottomInset: 0)
        }
    }

    private func editorStack(bottomInset: CGFloat) -> some View {
        ZStack {
            if let url = mountedURL ?? editorHostURL {
                MonacoEditorView(
                    content: mountedContent,
                    revision: mountedRevision,
                    config: MonacoConfig(
                        language: MonacoConfig.languageForFile(url.lastPathComponent),
                        theme: monacoTheme,
                        lineNumbers: true,
                        minimap: false,
                        readOnly: mounted?.isDiscarded == true,
                        fontSize: 13,
                        overviewRuler: !isCompact,
                        bottomPadding: 8 + Int(bottomInset.rounded())
                    ),
                    controller: monacoController,
                    viewStateJSON: savedViewStates[url],
                    onSave: { _, revision in
                        // A kept-alive editor holds no file of this session.
                        // Nothing typed is nothing to save.
                        guard let mounted, revision == mountedRevision,
                              edits.files.contains(mounted.file) else { return }
                        saveFile(url: mounted.file)
                    },
                    onModified: { text, revision in
                        // An edit of a text that is no longer the editor's
                        // must not land in the file that took its place.
                        guard let mounted, revision == mountedRevision else { return }
                        edits.edit(mounted, text: text)
                    }
                )
                .disabled(shownDocument != nil)
                .accessibilityHidden(shownDocument != nil)
            }

            if let document = shownDocument {
                MarkdownFilePreview(document: document, editor: monacoController)
                    .id(document.source.url).background(viewerBackground)
            }
            overlayForState
        }
        .task(id: formattedSource) {
            guard let source = formattedSource, formattedDocument?.source != source else { return }
            let document = await MarkdownFileDocument.prepare(source)
            if !Task.isCancelled { formattedDocument = document }
        }
    }

    @ViewBuilder
    private var overlayForState: some View {
        switch fileContent {
        case .empty:
            placeholder(icon: "doc.text", message: L10n.filesSelectFileHint)
                .background(viewerBackground)

        case .directory:
            placeholder(icon: "folder", message: L10n.filesFolderSelectedHint)
                .background(viewerBackground)

        case .loading:
            // Over a mounted file, a small spinner in the corner leaves the previous content visible;
            // with nothing mounted, it is centered.
            if mountedURL == nil {
                VStack {
                    Spacer()
                    ProgressView()
                    Spacer()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(viewerBackground)
            } else {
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
            }

        case .binary(let bytes):
            placeholder(
                icon: "doc.zipper",
                message: L10n.filesBinaryFile(size: formatBytes(bytes))
            )
            .background(viewerBackground)

        case .tooLarge(let bytes):
            placeholder(
                icon: "exclamationmark.triangle",
                message: L10n.filesTooLarge(size: formatBytes(bytes))
            )
            .background(viewerBackground)

        case .unreadable:
            placeholder(
                icon: "xmark.octagon",
                message: L10n.filesUnreadable
            )
            .background(viewerBackground)

        case .text:
            // Monaco is showing the content, so nothing covers it. The pending reveal is applied here,
            // once the mounted content is up to date.
            Color.clear
                .allowsHitTesting(false)
                .onAppear { applyPendingRevealIfAny() }

        case .image(let data, let url):
            ImagePreviewView(data: data, url: url)
                .background(viewerBackground)

        case .preview(let url):
            previewPane(for: url)
                .background(viewerBackground)
        }
    }

    /// A tab shown with a viewer (PDFKit or Quick Look): its download, the preview, or a notice with
    /// «Show preview» after a cancel or a failure.
    @ViewBuilder
    private func previewPane(for url: URL) -> some View {
        switch previews.entry(for: url)?.state {
        case .downloading(let received, let total) where total >= FilePreviewTabs.progressThreshold:
            downloadProgress(for: url, received: received, total: total)
        case .downloading, nil:
            ProgressView()
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .ready(let file, let revision):
            switch FilePreviewViewer.viewer(for: file) {
            case .pdf:
                PDFPreview(fileURL: file)
                    .id(revision)
            case .quickLook, nil:
                QuickLookPreview(fileURL: file)
                    .id(revision)
            }
        case .stopped(let failed):
            previewNotice(for: url, failed: failed)
        case .unreadable:
            placeholder(icon: "xmark.octagon", message: L10n.filesUnreadable)
        }
    }

    private func downloadProgress(for url: URL, received: Int64, total: Int64) -> some View {
        let progress = L10n.filesPreviewProgress(received: formatBytes(Int(received)), total: formatBytes(Int(total)))
        return VStack(spacing: 12) {
            Text(url.lastPathComponent)
                .font(.callout.weight(.medium))
                .lineLimit(1)
                .truncationMode(.middle)
            ProgressView(value: Double(min(received, total)), total: Double(max(total, 1)))
                .frame(maxWidth: 280)
                .accessibilityLabel(L10n.filesPreviewDownloading(name: url.lastPathComponent))
                .accessibilityValue(progress)
            Text(progress)
                .font(.caption.monospacedDigit())
                .foregroundStyle(.secondary)
                .accessibilityHidden(true)
            Button(L10n.cancel) {
                previews.cancel(url)
            }
            .accessibilityLabel(L10n.filesCancelDownload)
        }
        .padding(.horizontal, 24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func previewNotice(for url: URL, failed: Bool) -> some View {
        VStack(spacing: 12) {
            switch previews.entry(for: url)?.notice {
            case .tooLarge(let bytes):
                placeholderContent(icon: "exclamationmark.triangle", message: L10n.filesTooLarge(size: formatBytes(bytes)))
            case .binary(let bytes):
                placeholderContent(icon: "doc.zipper", message: L10n.filesBinaryFile(size: formatBytes(bytes)))
            case nil:
                EmptyView()
            }
            if failed {
                Text(L10n.filesPreviewDownloadFailed)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            Button(L10n.filesShowPreview) {
                previews.retry(url, source: dataSource)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// Reveals the pending line or range once the file is loaded, when the `.text` overlay appears.
    private func applyPendingRevealIfAny() {
        guard let line = pendingRevealLine else { return }
        let column = pendingRevealColumn ?? 1
        monacoController.reveal(
            startLine: line,
            startColumn: column,
            endLine: pendingRevealEndLine,
            endColumn: pendingRevealEndColumn
        )
        pendingRevealLine = nil
        pendingRevealColumn = nil
        pendingRevealEndLine = nil
        pendingRevealEndColumn = nil
    }

    /// Writes what is unsaved of `url` through the data source. The change observers of this panel and of
    /// the Git viewer see the write and refresh on their own. If it fails, the reason shows above the
    /// editor and the text stays there, unsaved.
    private func saveFile(url: URL, overwrites: Bool = false,
                          ended: @escaping @MainActor (FileWriteOutcome) -> Void = { _ in }) {
        guard engine.isConnected else {
            let failure = L10n.engineDataWriteFailed(reason: L10n.knowledgeRemoteNoConnection)
            edits.saveFailed(url, message: failure)
            return ended(.failed(message: failure))
        }
        // The panel may show another session when the answer arrives.
        let source = dataSource
        edits.save(url, overwrites: overwrites) { text, version in
            await source.writeFile(at: url, content: text, replacing: version)
        } ended: { outcome in
            switch outcome {
            case .saved: break
            case .changed:
                Logger.ui.info("\(url.path, privacy: .public) changed since it was read: not saved")
            case .failed:
                Logger.ui.error("Fallo al guardar \(url.path, privacy: .public)")
            }
            ended(outcome)
        }
    }

    /// Saves the mounted file, from the button in the tab strip. ⌘S inside the editor arrives through
    /// `onSave` instead.
    private func saveMountedFile() {
        if let mountedURL { saveFile(url: mountedURL) }
    }

    private func placeholder(icon: String, message: String) -> some View {
        VStack(spacing: 12) {
            placeholderContent(icon: icon, message: message)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    @ViewBuilder
    private func placeholderContent(icon: String, message: String) -> some View {
        Image(systemName: icon)
            .font(.system(size: 40))
            .foregroundStyle(.tertiary)
        Text(message)
            .font(.callout)
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
            .padding(.horizontal, 24)
    }

    // MARK: - State transitions

    @MainActor
    private func loadRoot() async {
        let scanned = await dataSource.children(of: workingDirectory, depth: 0)
        if let merged = FileExplorerNode.reusing(current: rootChildren, scanned: scanned) {
            rootChildren = merged
        }
    }

    // MARK: - State persistence

    /// Keeps the panel's state in the shared registry, so it survives SwiftUI unmounting the view on
    /// a tab change.
    @MainActor
    private func persistSnapshot() {
        // A pending session switch hands the outgoing state over itself;
        // persisting now would file it under the incoming session.
        guard pendingSessionSwitches == 0 else { return }
        EditorStateRegistry.shared.storeSnapshot(currentSnapshot, for: sessionId)
    }

    private var currentSnapshot: EditorStateRegistry.ExplorerSnapshot {
        var snapshot = EditorStateRegistry.ExplorerSnapshot()
        snapshot.selectedURL = selectedURL
        snapshot.expanded = expanded
        snapshot.mountedURL = mountedURL
        // What the editor has, also when it is unsaved: a save on its way may
        // end once the panel is gone, and then this is the file's text.
        snapshot.mountedContent = mountedContent
        snapshot.mountedVersion = mounted?.version
        // Discarded, it still is what was unsaved, until the file is read.
        snapshot.isMountedUnsaved = mounted.map { $0.isDiscarded || edits.files.contains($0.file) } ?? false
        snapshot.savedViewStates = savedViewStates
        snapshot.sidebarWidth = sidebarWidth
        snapshot.formattedFiles = formattedFiles
        snapshot.openTabs = openTabs
        snapshot.activeTabURL = activeTabURL
        snapshot.isSidebarCollapsed = isSidebarCollapsed
        return snapshot
    }

    /// Loads a session's saved state into the mounted panel. Mirrors what
    /// `init` seeds for a fresh view; the tree is reloaded by the caller.
    @MainActor
    private func apply(_ snap: EditorStateRegistry.ExplorerSnapshot, edits incoming: UnsavedEdits) {
        // The file is put straight into Monaco below; only a selection that
        // is not the mounted file (an image, say) still needs loading.
        if snap.selectedURL != selectedURL,
           snap.selectedURL == nil || snap.selectedURL == snap.mountedURL {
            restoredSelection = RestoredSelection(url: snap.selectedURL)
        }
        selectedURL = snap.selectedURL
        expanded = snap.expanded
        edits = incoming
        savedViewStates = snap.savedViewStates
        mount(Self.mountedText(of: snap, incoming))
        sidebarWidth = snap.sidebarWidth
        formattedFiles = snap.formattedFiles
        formattedDocument = nil
        openTabs = snap.openTabs
        activeTabURL = snap.activeTabURL
        isSidebarCollapsed = snap.isSidebarCollapsed
        fileContent = mountedURL.map { .text(mountedContent, $0) } ?? .empty
        rootChildren = []
        gitStatus = [:]
        pendingRevealLine = nil
        pendingRevealColumn = nil
        pendingRevealEndLine = nil
        pendingRevealEndColumn = nil
    }

    /// The Mac reuses this view across sessions (an `.id` would rebuild
    /// Monaco), so a session change swaps the panel state by hand. Switches
    /// are chained: each one starts from the state the previous one left.
    @MainActor
    private func beginSessionSwitch(from oldSessionId: UUID, to newSessionId: UUID) {
        pendingSessionSwitches += 1
        let previous = sessionSwitchTask
        sessionSwitchTask = Task { @MainActor in
            await previous?.value
            defer { pendingSessionSwitches -= 1 }
            stopWatching()
            stopShowing()
            isAskingToClose = false
            // The outgoing session's downloads stop and its copies go: the incoming one never
            // sees another session's progress.
            previews.closeAll()
            // A batched refresh still pending would paint the outgoing
            // session's Git status over the incoming one.
            cancelGitStatusRefresh()
            EditorStateRegistry.shared.unregister(sessionId: oldSessionId, controller: monacoController)
            // Monaco still holds the outgoing file: read its cursor before the
            // incoming state replaces it.
            await captureViewState()
            let incoming = EditorStateRegistry.shared.handOverSnapshot(
                currentSnapshot,
                from: oldSessionId,
                to: newSessionId
            )
            apply(incoming, edits: EditorStateRegistry.shared.edits(for: newSessionId))
            // The panel went away mid-switch: state is handed over, but no
            // watcher or registration may outlive it.
            guard !Task.isCancelled else { return }
            await loadRoot()
            if !expanded.isEmpty {
                await ensureExpandedHierarchyLoaded(in: rootChildren, changed: [])
            }
            guard !Task.isCancelled else { return }
            startWatching()
            refreshGitStatus()
            EditorStateRegistry.shared.register(
                sessionId: newSessionId,
                controller: monacoController,
                workingDirectory: workingDirectory,
                openFile: mountedURL
            )
            if let pending = EditorStateRegistry.shared.takePendingOpen(sessionId: newSessionId) {
                handleOpenRequest(pending)
            } else if shown == nil, loading == nil {
                // Otherwise the change of `selectedURL` is loading it.
                showRestoredFile()
            }
        }
    }

    /// Asks Monaco for the cursor and the scroll in the mounted file, to restore them when it is
    /// shown again.
    @MainActor
    private func captureViewState() async {
        guard let url = mountedURL else { return }
        if let state = await monacoController.saveViewState() {
            savedViewStates[url] = state
        }
    }

    // MARK: - Filesystem watcher

    private func startWatching() {
        guard watchToken == nil else { return }
        watchToken = dataSource.watchChanges(workingDirectory: workingDirectory) { urls in
            handleFileSystemChanges(urls)
        }
    }

    private func stopWatching() {
        watchToken?.stop()
        watchToken = nil
    }

    /// Handles the change observer's events: reads the open file again if it changed, and rescans
    /// the expanded folders where something changed.
    ///
    /// No URLs means the source only knows that something under the folder changed (the
    /// engine's `git.changed`): the open file and every expanded folder are read again.
    @MainActor
    private func handleFileSystemChanges(_ urls: [URL]) {
        guard !urls.isEmpty else {
            refreshMountedFile()
            if let active = activeTabURL { previews.fileChanged(active, source: dataSource) }
            let everything = Set(expanded.map(\.standardized)).union([workingDirectory.standardized])
            Task { await refreshExpandedDirs(changed: everything) }
            scheduleGitStatusRefresh(changed: [])
            return
        }
        let standardizedURLs = Set(urls.map { $0.standardized })

        // 1) The file open in Monaco.
        if let mounted = mountedURL,
           standardizedURLs.contains(mounted.standardized) {
            refreshMountedFile()
        }

        // The file in preview shows its new version. A tab not in view drops its copy instead
        // and downloads the new version when it is shown again.
        for url in previews.entries.keys where standardizedURLs.contains(url.standardized) {
            if url == activeTabURL {
                previews.fileChanged(url, source: dataSource)
            } else {
                previews.close(url)
            }
        }

        // 2) Expanded folders whose content may have changed: "/foo/bar/baz.swift" affects
        //    "/foo/bar". The event's own URLs count too, in case a folder was renamed or deleted.
        var affectedDirs: Set<URL> = []
        for url in standardizedURLs {
            affectedDirs.insert(url.deletingLastPathComponent().standardized)
            affectedDirs.insert(url)
        }

        Task { await refreshExpandedDirs(changed: affectedDirs) }

        // Any change on disk may alter the Git status. The Git viewer follows its own changes.
        scheduleGitStatusRefresh(changed: urls)
    }

    /// Batches the observer's changes into one status refresh per window, so a build or an
    /// `npm install` does not run git once per event. New changes do not reset the window, so a long
    /// storm still refreshes.
    @MainActor
    private func scheduleGitStatusRefresh(changed urls: [URL]) {
        pendingGitChanges.append(contentsOf: urls)
        guard gitRefreshTask == nil else { return }
        gitRefreshTask = Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(500))
            guard !Task.isCancelled else { return }
            gitRefreshTask = nil
            let changed = pendingGitChanges
            pendingGitChanges = []
            let root = workingDirectory
            loadGitStatus { await dataSource.refreshGitStatus(workingDirectory: root, changed: changed) }
        }
    }

    private func cancelGitStatusRefresh() {
        gitRefreshTask?.cancel()
        gitRefreshTask = nil
        pendingGitChanges = []
        gitStatusTask?.cancel()
        gitStatusTask = nil
    }

    /// Reloads the Git status of the whole project through the data source.
    @MainActor
    private func refreshGitStatus() {
        let root = workingDirectory
        loadGitStatus { await dataSource.gitStatus(workingDirectory: root, invalidate: false) }
    }

    /// The load is a cancellable task because a session or root change
    /// (A→B→A) must drop a result still on its way; `workingDirectory` read
    /// after the await would be this view value's, not the current one.
    @MainActor
    private func loadGitStatus(_ load: @escaping @MainActor () async -> [URL: GitFileStatus]?) {
        gitStatusTask?.cancel()
        gitStatusTask = Task { @MainActor in
            // One that could not be read leaves the colours there were.
            guard let status = await load(), !Task.isCancelled else { return }
            assignGitStatus(status)
        }
    }

    /// Every row reads `gitStatus`, so reassigning an identical map would
    /// re-render the whole tree for nothing.
    @MainActor
    private func assignGitStatus(_ status: [URL: GitFileStatus]) {
        guard status != gitStatus else { return }
        gitStatus = status
    }

    // MARK: - The file on screen, up to date

    private func stopShowing() {
        shown?.stop()
        shown = nil
        loading?.stop()
        loading = nil
    }

    /// The panel is back with its state: what the editor has may be old by now, so its file is
    /// followed and read again. An image or a preview, which the state does not keep, loads.
    @MainActor
    private func showRestoredFile() {
        guard let active = activeTabURL else { return }
        if active == mountedURL {
            Task { await followMountedFile(active) }
        } else if active == selectedURL {
            loadContent(for: active)
        }
    }

    @MainActor
    private func followMountedFile(_ url: URL) async {
        let file = startLoading(url)
        await file.follow(in: dataSource, onChange: refresh)
        guard loading === file else { return }
        show(file)
        refresh(file)
    }

    /// `url` is the file wanted on screen from now on; one still on its way is not.
    private func startLoading(_ url: URL) -> ShownFile {
        loading?.stop()
        let file = ShownFile(url)
        loading = file
        return file
    }

    /// `file` takes the place of the one on screen, which nobody follows any more.
    private func show(_ file: ShownFile) {
        loading = nil
        if shown !== file { shown?.stop() }
        shown = file
    }

    /// `git.changed`: the engine may not follow the file itself (an older one, a folder moved from
    /// further up).
    private func refreshMountedFile() {
        guard let file = shown, file.url == mountedURL else { return }
        if file.isReading { file.hasChanged = true } else { refresh(file) }
    }

    /// The file on screen may have changed: it is read again, one read at a time, and shown if it
    /// is another. What the user has not saved stays, whatever the read says: an engine that
    /// started again, for example, refuses a file outside the folder until the agent opens it again.
    @MainActor
    private func refresh(_ file: ShownFile) {
        guard shown === file else { return }
        let url = file.url
        if let entry = previews.entry(for: url), entry.state != .unreadable {
            file.isReading = false
            file.hasChanged = false
            previews.fileChanged(url, source: dataSource)
            return
        }
        file.isReading = true
        file.hasChanged = false
        let saves = edits.saves(of: url)
        Task { @MainActor in
            let result = await dataSource.readFile(at: url)
            guard shown === file else { return }
            finishReading(file)
            // It is back: its preview starts again.
            if result != .unreadable { previews.close(url) }
            if let mounted, mounted.file == url {
                guard !edits.files.contains(url) else { return }
                // A save ended meanwhile: this read may be from before it.
                guard edits.saves(of: url) == saves else { return refresh(file) }
                // Comparing the texts keeps the panel from loading again what it just saved.
                if case .text(let content, let version) = result {
                    if mounted.isDiscarded || content != mounted.text {
                        mount(edits.mount(url, text: content, version: version))
                    } else {
                        edits.read(mounted, version: version)
                    }
                    fileContent = .text(content, url)
                    return
                }
            }
            switch result {
            // No connection is no news of the file.
            case .unreadable where !engine.isConnected: return
            case .directory: display(.unreadable, of: url)
            default: display(result, of: url)
            }
        }
    }

    /// The read of `file` is here; a change told while it was on its way is read now.
    private func finishReading(_ file: ShownFile) {
        file.isReading = false
        guard file.hasChanged else { return }
        file.hasChanged = false
        Task { @MainActor in refresh(file) }
    }

    /// Rescans the expanded folders in `changed`, so files the agent adds or deletes show in the
    /// tree.
    ///
    /// A rescan keeps the existing node of every entry still there
    /// (`FileExplorerNode.reusing`), so expanded branches stay loaded and only
    /// the directories in `changed` (or never loaded) go back to disk.
    @MainActor
    private func refreshExpandedDirs(changed: Set<URL>) async {
        if changed.contains(workingDirectory.standardized) {
            await loadRoot()
        }
        await ensureExpandedHierarchyLoaded(in: rootChildren, changed: changed)
    }

    /// Walks the tree and makes sure every expanded branch has its children
    /// loaded. A branch is reloaded when the directory itself is among the
    /// observer's changes or was never loaded (a new node, or a tree just
    /// restored from the snapshot).
    @MainActor
    private func ensureExpandedHierarchyLoaded(
        in nodes: [FileExplorerNode],
        changed: Set<URL>
    ) async {
        for node in nodes where node.isDirectory {
            guard expanded.contains(node.url) else {
                // Rescans reuse nodes, so a collapsed branch would keep its old
                // children forever: forget a touched one and let the next
                // expand load it.
                if node.children != nil, Self.subtree(of: node.url, touchedBy: changed) {
                    node.children = nil
                }
                continue
            }
            if node.children == nil || changed.contains(node.url.standardized) {
                await node.reloadChildren(using: dataSource)
            }
            if let children = node.children {
                await ensureExpandedHierarchyLoaded(in: children, changed: changed)
            }
        }
    }

    private static func subtree(of directory: URL, touchedBy changed: Set<URL>) -> Bool {
        let dir = directory.standardized
        let prefix = dir.path + "/"
        return changed.contains { $0 == dir || $0.path.hasPrefix(prefix) }
    }

    /// Handles an `open_file` request: expands the tree down to the file (one outside the session's
    /// folder is not in it), selects it and reveals the requested line, if any. A file already
    /// selected is read again, unless the editor has unsaved changes to it.
    @MainActor
    private func handleOpenRequest(_ request: OpenFileRequest) {
        Task { await expandPath(to: request.fileURL) }

        let targetURL = request.fileURL.standardized
        // The agent has just opened it: the session can reach it again.
        edits.clearSaveError(of: targetURL)
        if isCompact { isSidebarCollapsed = true }

        if selectedURL == targetURL, mountedURL == targetURL, edits.files.contains(targetURL) {
            // Unsaved changes: reveal without reloading.
            if let line = request.line {
                monacoController.reveal(
                    startLine: line,
                    startColumn: request.column ?? 1,
                    endLine: request.endLine,
                    endColumn: request.endColumn
                )
            }
            // The session reaches it again, so the engine can follow it.
            Task { await followMountedFile(targetURL) }
        } else {
            // Kept until the editor has loaded the content.
            pendingRevealLine = request.line
            pendingRevealColumn = request.column
            pendingRevealEndLine = request.endLine
            pendingRevealEndColumn = request.endColumn
            if selectedURL == targetURL {
                previews.fileChanged(targetURL, source: dataSource)
                loadContent(for: targetURL)
            } else {
                selectedURL = targetURL
            }
        }
    }

    /// Expands every parent folder down to `fileURL`, loading the children not loaded yet.
    @MainActor
    private func expandPath(to fileURL: URL) async {
        let rootPath = workingDirectory.standardized.path
        let targetPath = fileURL.standardized.path
        guard targetPath.hasPrefix(rootPath + "/") else { return }

        let relative = String(targetPath.dropFirst(rootPath.count))
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        let components = relative.split(separator: "/").map(String.init)
        // The last component is the file: only the folders before it are expanded.
        guard components.count > 1 else { return }

        var currentNodes = rootChildren
        var currentURL = workingDirectory
        for dir in components.dropLast() {
            currentURL = currentURL.engineChild(dir, isDirectory: true)
            let standardized = currentURL.standardized
            guard let node = currentNodes.first(where: { $0.url.standardized == standardized }),
                  node.isDirectory else { return }
            expanded.insert(node.url)
            await node.loadChildrenIfNeeded(using: dataSource)
            currentNodes = node.children ?? []
        }
    }

    private func refreshTree() {
        Task { @MainActor in
            await loadRoot()
            // Rescans the expanded folders too, to show outside changes without losing the user's
            // place in the tree.
            await rebuildExpandedSubtrees(in: rootChildren)
        }
    }

    @MainActor
    private func rebuildExpandedSubtrees(in nodes: [FileExplorerNode]) async {
        for node in nodes where node.isDirectory {
            // Reused collapsed branches would otherwise survive the refresh.
            guard expanded.contains(node.url) else {
                node.children = nil
                continue
            }
            await node.reloadChildren(using: dataSource)
            if let children = node.children {
                await rebuildExpandedSubtrees(in: children)
            }
        }
    }

    private func loadContent(for url: URL?) {
        // One task on the main actor captures the outgoing file's state and then loads the new one,
        // so Monaco does not get the new content before giving the old file's view state.
        Task { @MainActor in await performLoadContent(for: url) }
    }

    @MainActor
    private func performLoadContent(for url: URL?) async {
        // 1) Capture the cursor and the scroll while Monaco still has the outgoing file.
        await captureViewState()

        // 2) Load the new file. The data source tells folder, image, text and binary apart. An
        // image leaves `mountedURL` and `mountedContent` alone, so Monaco keeps the text file
        // underneath and going back to it needs no cold start.
        guard let url else {
            if openTabs.isEmpty {
                fileContent = .empty
                stopShowing()
            }
            return
        }
        guard selectedURL == url else { return }
        let file = startLoading(url)

        // A tab that has its preview shows it again without downloading, unless it changed.
        if let entry = previews.entry(for: url) {
            if entry.state == .unreadable {
                previews.close(url)
            } else {
                previews.cancelDownloads(except: url)
                fileContent = .preview(url)
                activeTabURL = url
                addTab(url)
                await file.follow(in: dataSource, onChange: refresh)
                guard loading === file else { return }
                show(file)
                refresh(file)
                return
            }
        }

        let previousContent = fileContent
        fileContent = .loading
        // Followed first and read afterwards: no change falls between the two.
        await file.follow(in: dataSource, onChange: refresh)
        guard loading === file, selectedURL == url else { return }
        let result = await dataSource.readFile(at: url)
        guard loading === file, selectedURL == url else { return }

        // A file shown formatted arrives with its document, so its text does not flash first.
        if case .text(let content, _) = result, formattedFiles.contains(url) {
            let document = await MarkdownFileDocument.prepare(.init(url: url, text: edits.text(of: url) ?? content))
            guard loading === file, selectedURL == url else { return }
            formattedDocument = document
        }

        // A folder leaves the file on screen where it is.
        if result == .directory {
            file.stop()
            loading = nil
        } else {
            show(file)
            finishReading(file)
        }

        // Opening another file stops a download in flight; selecting a folder does not.
        if result != .directory {
            previews.cancelDownloads(except: url)
        }

        // The editor already has this file with unsaved changes, perhaps typed while the read was
        // on its way: it stays as it is.
        if let mounted, mounted.file == url, edits.files.contains(url) {
            showEditor(of: url)
            return
        }

        if result == .directory {
            // Selecting a folder only moves the highlight; the viewer keeps its active tab and what
            // it had before the spinner. If that was another load in flight (quick clicks), it is
            // rebuilt from the mounted file, so the spinner does not stay forever.
            if case .loading = previousContent {
                if let mounted = mountedURL {
                    fileContent = .text(mountedContent, mounted)
                } else {
                    fileContent = .empty
                }
            } else {
                fileContent = previousContent
            }
        } else {
            display(result, of: url)
        }
    }

    /// Shows what a read of `url` gave, which is no folder.
    @MainActor
    private func display(_ result: FileReadOutcome, of url: URL) {
        // Unsaved text shows instead of the content on disk.
        if case .text(let content, let version) = result {
            showText(edits.mount(url, text: content, version: version))
            return
        }
        if result == .unreadable || result == .directory, edits.files.contains(url) {
            showText(edits.mount(url, text: "", version: nil))
            return
        }
        // The editor does not keep under it a text the file no longer has.
        if mountedURL == url { mount(nil) }
        switch result {
        case .image(let data):
            fileContent = .image(data, url)
            activeTabURL = url
            addTab(url)
        case .binary(let bytes):
            showPreviewOrNotice(url, notice: .binary(bytes: bytes))
        case .tooLarge(let bytes):
            showPreviewOrNotice(url, notice: .tooLarge(bytes: bytes))
        case .unreadable, .directory, .text:
            fileContent = .unreadable
        }
    }

    /// Shows `text` in its file's tab. If Monaco already has it, it is not handed over again.
    @MainActor
    private func showText(_ text: MountedText) {
        if let mounted, mounted.file == text.file, !mounted.isDiscarded, mounted.text == text.text {
            edits.read(mounted, version: text.version)
        } else {
            mount(text)
        }
        showEditor(of: text.file)
    }

    /// Shows the editor with what it has: the mounted file, `url`.
    @MainActor
    private func showEditor(of url: URL) {
        fileContent = .text(mountedContent, url)
        activeTabURL = url
        addTab(url)
    }

    /// Hands `text` to Monaco, or leaves it without a file.
    private func mount(_ text: MountedText?) {
        mounted = text
    }

    /// The mounted text's revision, once what was unsaved of its file was discarded in Git: it is read again.
    private var discardedRevision: Int? { mounted?.isDiscarded == true ? mountedRevision : nil }

    /// A binary or too large file goes to its viewer in its own tab when it has one
    /// (`FilePreviewViewer`). Otherwise it shows its notice, and no byte is asked for.
    @MainActor
    private func showPreviewOrNotice(_ url: URL, notice: FilePreviewTabs.Notice) {
        guard FilePreviewViewer.viewer(for: url) != nil else {
            fileContent = switch notice {
            case .binary(let bytes): .binary(bytes: bytes)
            case .tooLarge(let bytes): .tooLarge(bytes: bytes)
            }
            return
        }
        previews.open(url, notice: notice, local: previewsReadPathsInPlace, source: dataSource)
        fileContent = .preview(url)
        activeTabURL = url
        addTab(url)
    }

    private func formatBytes(_ bytes: Int) -> String {
        let formatter = ByteCountFormatter()
        formatter.countStyle = .file
        return formatter.string(fromByteCount: Int64(bytes))
    }

    // MARK: - Content state

    private enum FileContentState: Equatable {
        case empty
        case directory
        case loading
        case text(String, URL)
        case image(Data, URL)
        case binary(bytes: Int)
        case tooLarge(bytes: Int)
        case unreadable
        /// A file shown with Quick Look; `previews` holds its state.
        case preview(URL)
    }
}

// MARK: - Row

/// The tree's list: a sidebar beside the viewer, a plain list in compact. On the iPhone a
/// sidebar list is drawn inset grouped, with tall rows, wide margins and a gap above; the plain
/// one keeps the system's margins and separators, with rows of the usual 44 points.
private struct TreeListStyle: ViewModifier {
    let isCompact: Bool

    func body(content: Content) -> some View {
        if isCompact {
            content
                .listStyle(.plain)
                .environment(\.defaultMinListRowHeight, 44)
        } else {
            content.listStyle(.sidebar)
        }
    }
}

/// A row of the tree, which nests its children's rows. Its own `DisclosureGroup` instead of
/// `OutlineGroup`, whose children must be known before drawing: here they load on expanding.
private struct FileNodeRow: View {
    let node: FileExplorerNode
    @Binding var expanded: Set<URL>
    @Binding var selectedURL: URL?
    let gitStatus: [URL: GitFileStatus]
    let dataSource: FileExplorerDataSource
    /// The iPhone's list: rows in the body's text style, which follows Dynamic Type, as the
    /// system's lists; beside the viewer, the small rows of a sidebar.
    var isCompact = false
    /// Compact layout only: the explorer shows the file on every tap. Nil
    /// leaves the selection to the List, as on the Mac and the iPad.
    var onFileTap: ((URL) -> Void)? = nil
    @Environment(\.projectPathsAreLocal) private var projectPathsAreLocal

    private var isExpanded: Bool { expanded.contains(node.url) }
    private var status: GitFileStatus? { gitStatus[node.url.standardized] }

    var body: some View {
        row
            // Compact: the rows on the tree's own background, as its header.
            .listRowBackground(isCompact ? Color.clear : nil)
    }

    @ViewBuilder
    private var row: some View {
        if node.isDirectory {
            DisclosureGroup(
                isExpanded: Binding(
                    get: { isExpanded },
                    set: { newValue in setExpanded(newValue) }
                )
            ) {
                if let children = node.children {
                    ForEach(children) { child in
                        FileNodeRow(
                            node: child,
                            expanded: $expanded,
                            selectedURL: $selectedURL,
                            gitStatus: gitStatus,
                            dataSource: dataSource,
                            isCompact: isCompact,
                            onFileTap: onFileTap
                        )
                    }
                }
            } label: {
                // A folder does not open as a file does, so a click anywhere on its row expands or
                // collapses it. The full-width frame leaves no dead area between the name and the
                // chevron.
                label
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(Rectangle())
                    .onTapGesture {
                        // The gesture takes the click and the List never moves the selection.
                        selectedURL = node.url
                        setExpanded(!isExpanded)
                    }
                    .tag(Optional(node.url))
                    .contextMenu { contextMenuContent }
            }
        } else if let onFileTap {
            label
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
                .onTapGesture { onFileTap(node.url) }
                .tag(Optional(node.url))
                .contextMenu { contextMenuContent }
        } else {
            label
                .tag(Optional(node.url))
                .contextMenu { contextMenuContent }
        }
    }

    /// Expands or collapses the folder without the List's default animation, in which the new rows
    /// fall from the top of the list to their place.
    private func setExpanded(_ newValue: Bool) {
        var transaction = Transaction()
        transaction.disablesAnimations = true
        withTransaction(transaction) {
            if newValue {
                expanded.insert(node.url)
                Task { await node.loadChildrenIfNeeded(using: dataSource) }
            } else {
                expanded.remove(node.url)
            }
        }
    }

    /// The menu of files and folders: show in Finder, open with the default app, copy the paths.
    @ViewBuilder
    private var contextMenuContent: some View {
        #if os(macOS)
        // A remote engine's file is a path on that machine, not on this one.
        if projectPathsAreLocal {
            Button(L10n.showInFinder) {
                NSWorkspace.shared.activateFileViewerSelecting([node.url])
            }
            Button(L10n.filesOpenWithDefaultApp) {
                NSWorkspace.shared.open(node.url)
            }
            Divider()
        }
        Button(L10n.filesCopyFullPath) {
            let pb = NSPasteboard.general
            pb.clearContents()
            pb.setString(node.url.path, forType: .string)
        }
        Button(L10n.filesCopyName) {
            let pb = NSPasteboard.general
            pb.clearContents()
            pb.setString(node.url.lastPathComponent, forType: .string)
        }
        #else
        // iOS has no Finder or default app: only the copy actions, which also make sense for a
        // remote file.
        Button(L10n.filesCopyFullPath) {
            UIPasteboard.general.string = node.url.path
        }
        Button(L10n.filesCopyName) {
            UIPasteboard.general.string = node.url.lastPathComponent
        }
        #endif
    }

    @ViewBuilder
    private var label: some View {
        if isCompact {
            // The list's own label: the icon in a column of its own, the separators from the name.
            Label { name } icon: { iconView }
                .font(.body)
        } else {
            HStack(spacing: 6) {
                iconView
                    .frame(width: 16, height: 16)
                name
                    .font(.system(size: 12))
            }
        }
    }

    private var name: some View {
        Text(node.name)
            .foregroundStyle(textColor)
            .strikethrough(status == .deleted, color: gitStatusColor)
            .lineLimit(1)
            .truncationMode(.middle)
    }

    /// The icon in the row's text size.
    private var iconFont: Font {
        isCompact ? .body : .system(size: 12)
    }

    /// The name's color by Git status; the default one for a file without status.
    private var textColor: Color {
        guard !node.isDirectory else { return .primary }
        return gitStatusColor ?? .primary
    }

    private var gitStatusColor: Color? {
        switch status {
        case .untracked, .added:
            return Color.green
        case .modified:
            return Color.orange
        case .deleted:
            return Color.red
        case .renamed:
            return Color.blue
        case .conflicted:
            return Color.red
        case .ignored, .none:
            return nil
        }
    }

    @ViewBuilder
    private var iconView: some View {
        let icon = FileIconProvider.icon(for: node.url, isDirectory: node.isDirectory, isExpanded: isExpanded)
        switch icon {
        case .system(let name):
            Image(systemName: name)
                .font(iconFont)
                .foregroundStyle(node.isDirectory ? Color.accentColor : .secondary)
        case .custom(let name):
            FileIconImage(name: name, font: iconFont)
        }
    }
}

/// A bundled SVG icon. Without the image (always on iOS, where UIImage does not decode SVG) it
/// shows the system's generic document.
private struct FileIconImage: View {
    let name: String
    /// The size of the symbol shown when the image is missing.
    let font: Font

    var body: some View {
        #if os(macOS)
        if let nsImage = FileIconCache.image(named: name) {
            Image(nsImage: nsImage)
                .resizable()
                .interpolation(.high)
                .aspectRatio(contentMode: .fit)
        } else {
            Image(systemName: "doc")
                .font(font)
                .foregroundStyle(.secondary)
        }
        #else
        Image(systemName: "doc")
            .font(font)
            .foregroundStyle(.secondary)
        #endif
    }
}

// MARK: - Image viewer

/// Basic image viewer: the image centered over a checkerboard that shows its transparency, with
/// its dimensions, size, type and zoom controls in the bar below.
struct ImagePreviewView: View {
    let data: Data
    let url: URL
    var chat = false
    @State private var fittedScale: CGFloat = 1

    static func fittedSize(_ pixels: CGSize, in bounds: CGSize) -> CGSize {
        guard pixels.width > 0, pixels.height > 0 else { return .zero }
        let scale = min(bounds.width / pixels.width, bounds.height / pixels.height)
        return CGSize(width: pixels.width * scale, height: pixels.height * scale)
    }

    private var currentZoom: CGFloat { chat && fitMode ? fittedScale : zoom }

    @ViewBuilder private var sizedCanvas: some View {
        let canvas = imageCanvas.frame(maxWidth: .infinity, maxHeight: .infinity)
        #if os(macOS)
        if chat, pixelSize.width > 0, pixelSize.height > 0 {
            let screen = NSScreen.main?.visibleFrame.size ?? CGSize(width: 900, height: 700)
            let bounds = CGSize(width: screen.width * 0.9, height: screen.height * 0.82)
            let size = Self.fittedSize(pixelSize, in: bounds)
            canvas.frame(width: size.width, height: size.height)
        } else {
            canvas
        }
        #else
        canvas
        #endif
    }

    @State private var fitMode: Bool = true
    /// Zoom in free mode; unused while the image is fitted.
    @State private var zoom: CGFloat = 1.0
    /// Zoom when a pinch starts. The gesture's accumulated factor applies to this fixed base, so
    /// repeated short gestures do not jump.
    @State private var pinchStartZoom: CGFloat?

    #if os(macOS)
    private var platformImage: NSImage? { NSImage(data: data) }
    private var pixelSize: CGSize {
        guard let platformImage else { return .zero }
        if let rep = platformImage.representations.first, rep.pixelsWide > 0 {
            return CGSize(width: rep.pixelsWide, height: rep.pixelsHigh)
        }
        return platformImage.size
    }
    private func imageView(_ img: NSImage) -> Image { Image(nsImage: img) }
    #else
    private var platformImage: UIImage? { UIImage(data: data) }
    private var pixelSize: CGSize {
        guard let platformImage else { return .zero }
        if chat {
            return CGSize(width: platformImage.size.width * platformImage.scale,
                          height: platformImage.size.height * platformImage.scale)
        }
        if let cg = platformImage.cgImage {
            return CGSize(width: cg.width, height: cg.height)
        }
        return platformImage.size
    }
    private func imageView(_ img: UIImage) -> Image { Image(uiImage: img) }
    #endif

    private var infoBarBackground: Color {
        #if os(macOS)
        Color(nsColor: .windowBackgroundColor).opacity(0.5)
        #else
        Color(uiColor: .secondarySystemBackground).opacity(0.5)
        #endif
    }

    var body: some View {
        let pixels = chat ? pixelSize : .zero
        VStack(spacing: 0) {
            sizedCanvas
                .onGeometryChange(for: CGFloat.self) { geometry in
                    pixels.width > 0 ? Self.fittedSize(pixels, in: geometry.size).width / pixels.width : 1
                } action: { scale in
                    if scale > 0 { fittedScale = scale }
                }
                .clipped()
                .gesture(
                    MagnificationGesture(minimumScaleDelta: 0.02)
                        .onChanged { value in
                            if pinchStartZoom == nil {
                                pinchStartZoom = fitMode ? fittedScale : zoom
                                fitMode = false
                            }
                            let base = pinchStartZoom ?? 1.0
                            zoom = min(16, max(0.1, base * value))
                        }
                        .onEnded { _ in
                            pinchStartZoom = nil
                        }
                )
            infoBar
        }
    }

    /// The image: fitted to the panel in proportion or, zoomed freely, in a scroll view.
    @ViewBuilder
    private var imageCanvas: some View {
        if let platformImage {
            if fitMode {
                imageView(platformImage)
                    .resizable()
                    .interpolation(.high)
                    .aspectRatio(contentMode: .fit)
                    .background { CheckerboardBackground() }
                    .frame(maxWidth: chat ? .infinity : pixelSize.width,
                           maxHeight: chat ? .infinity : pixelSize.height)
                    .padding(chat ? 0 : 16)
            } else {
                ScrollView([.horizontal, .vertical]) {
                    let width = pixelSize.width * zoom
                    let height = pixelSize.height * zoom
                    ZStack {
                        CheckerboardBackground()
                        imageView(platformImage)
                            .resizable()
                            .interpolation(.high)
                    }
                    .frame(width: width, height: height)
                    .padding(24)
                }
            }
        } else {
            VStack(spacing: 8) {
                Image(systemName: "photo")
                    .font(.system(size: 40))
                    .foregroundStyle(.tertiary)
                Text(L10n.filesImageUnavailable)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var infoBar: some View {
        HStack(spacing: 12) {
            if platformImage != nil {
                Text("\(Int(pixelSize.width)) × \(Int(pixelSize.height)) px")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            ViewThatFits(in: .horizontal) {
                Text(formatBytes(data.count))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize()
                Color.clear.frame(width: 0, height: 0)
            }

            Spacer()

            zoomControls

            Text(url.pathExtension.uppercased())
                .font(.caption2)
                .foregroundStyle(.secondary)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(
                    RoundedRectangle(cornerRadius: 4)
                        .fill(Color.secondary.opacity(0.15))
                )
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(infoBarBackground)
    }

    private var zoomControls: some View {
        HStack(spacing: 2) {
            Button {
                zoom = max(0.1, currentZoom / 1.25)
                fitMode = false
            } label: {
                Image(systemName: "minus.magnifyingglass")
                    .font(.system(size: 12))
            }
            .buttonStyle(.plain)
            .help(L10n.filesZoomOut)

            Button {
                zoom = min(16, currentZoom * 1.25)
                fitMode = false
            } label: {
                Image(systemName: "plus.magnifyingglass")
                    .font(.system(size: 12))
            }
            .buttonStyle(.plain)
            .help(L10n.filesZoomIn)

            Divider().frame(height: 12).padding(.horizontal, 4)

            Button {
                fitMode = true
            } label: {
                Text(L10n.filesZoomFit)
                    .font(.caption)
                    .fontWeight(fitMode ? .semibold : .regular)
                    .foregroundStyle(fitMode ? Color.accentColor : Color.secondary)
            }
            .buttonStyle(.plain)
            .help(L10n.filesZoomFitHelp)

            Button {
                fitMode = false
                zoom = 1.0
            } label: {
                Text("100%")
                    .font(.caption)
                    .fontWeight(!fitMode && zoom == 1.0 ? .semibold : .regular)
                    .foregroundStyle(!fitMode && zoom == 1.0 ? Color.accentColor : Color.secondary)
            }
            .buttonStyle(.plain)
            .help(L10n.filesZoomActualSize)
        }
    }

    private func formatBytes(_ bytes: Int) -> String {
        let formatter = ByteCountFormatter()
        formatter.countStyle = .file
        return formatter.string(fromByteCount: Int64(bytes))
    }
}

/// The checkerboard of image editors, which shows the transparent areas. Drawn with Canvas, which
/// costs less than stacking many small views.
private struct CheckerboardBackground: View {
    var tileSize: CGFloat = 12

    var body: some View {
        Canvas { context, size in
            // Two grays that work in light and dark: neither is pure white or black.
            let light = Color(white: 0.92)
            let dark = Color(white: 0.82)

            let cols = Int(ceil(size.width / tileSize)) + 1
            let rows = Int(ceil(size.height / tileSize)) + 1

            // The light background first, so only half of the squares are drawn.
            context.fill(Path(CGRect(origin: .zero, size: size)), with: .color(light))

            var darkPath = Path()
            for row in 0..<rows {
                for col in 0..<cols where (row + col) % 2 == 1 {
                    let rect = CGRect(
                        x: CGFloat(col) * tileSize,
                        y: CGFloat(row) * tileSize,
                        width: tileSize,
                        height: tileSize
                    )
                    darkPath.addRect(rect)
                }
            }
            context.fill(darkPath, with: .color(dark))
        }
        .drawingGroup()
    }
}
