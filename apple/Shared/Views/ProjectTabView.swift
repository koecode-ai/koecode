// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The project's own views as tabs of every session of the project: Plan, Sesiones (the
// project's sessions with their state, hidden while in `SessionTab.parked`) and
// Contexto (identity, root folder and the context injected into its sessions, followed
// by the project's knowledge base).
// MCP is the project's MCP servers: the Mac's editor, and on the iPad the same groups with only
// their switches.
// One view for macOS and iPad: each platform only brings its data source and
// what makes no sense on the other side.

import SwiftUI
#if os(macOS)
import AppKit
#endif

struct ProjectTabView: View {
    let projectId: UUID
    /// One of the project tabs (`SessionTab.isProjectTab`).
    let tab: SessionTab
    #if os(macOS)
    var openPanels: MacOpenPanels
    #endif
    let appState: AppState
    #if os(macOS)
    var onOpenSession: (SessionSnapshot) -> Void
    var onNewSession: () -> Void
    /// The MCP tab's way to the global servers, in Settings › Agents.
    var onEditUserServers: () -> Void = {}
    #else
    /// The engine whose catalogue names the sessions' agents.
    @Environment(HostConnection.self) private var host: HostConnection?
    var onOpenSession: (UUID) -> Void
    var onSaveContext: (String) -> Void
    var canSaveContext: Bool
    #endif
    /// Kept by the caller, not the editor: the tab is rebuilt on every tab
    /// switch and the unsaved draft must survive it.
    @Binding var contextDraft: ProjectContextDraft
    /// The Contexto tab's knowledge list and open editor, kept by the caller
    /// for the same reason as `contextDraft`.
    @Binding var knowledgeState: KnowledgeBrowserState
    #if os(macOS)
    @State private var showingRename = false
    @State private var showingImagePicker = false
    @State private var newName = ""
    @State private var iconPicker = ProjectIconPickerPresenter()
    /// Where the icon picker opens: beside the project's card (its context menu) or under the
    /// header's button.
    @State private var cardAnchor = ProjectIconPickerAnchor()
    @State private var buttonAnchor = ProjectIconPickerAnchor()
    #endif

    var body: some View {
        if let project {
            switch tab {
            #if os(macOS)
            case .plan:
                // Full width: the table of steps and the panel of a step's detail use all of it.
                PlanSectionView(projectId: projectId)
            #else
            case .plan:
                // The Mac's plans, sent while the tab is on screen.
                RemotePlanTabView(projectId: projectId)
                    .id(projectId)
            #endif
            case .sessions:
                ScrollView {
                    sessionsSection
                        .pageColumn()
                        .padding(.vertical, 20)
                }
            case .context:
                contextTab(project)
            #if os(macOS)
            case .mcp:
                ProjectMCPView(project: project, onEditUserServers: onEditUserServers)
                    .id(projectId)
            #else
            case .mcp:
                ProjectMCPView(project: project)
                    .id(projectId)
            #endif
            default:
                EmptyView()
            }
        }
    }

    // MARK: - Header

    private func header(_ project: PageProject) -> some View {
        HStack(alignment: .center, spacing: 12) {
            HStack(alignment: .center, spacing: 12) {
                projectIcon(project)
                VStack(alignment: .leading, spacing: 2) {
                    // Under the screen's header: the project's card, not a second title.
                    Text(project.name)
                        .font(.headline)
                    ProjectRootFolderRow(path: rootPath(of: project), singleLine: true) {
                        rootFolderAccessory(project)
                    }
                }
            }
            #if os(macOS)
            .projectIconPickerAnchor(cardAnchor)
            .contextMenu { appearanceMenuItems(project, anchor: cardAnchor) }
            #endif
            Spacer()
            #if os(macOS)
            Menu {
                appearanceMenuItems(project, anchor: buttonAnchor)
            } label: {
                Label(L10n.projectCustomize, systemImage: "paintpalette")
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
            .projectIconPickerAnchor(buttonAnchor)
            #endif
        }
        #if os(macOS)
        .projectRenameAlert(isPresented: $showingRename, name: $newName, project: project, openPanels: openPanels)
        .projectImageImporter(isPresented: $showingImagePicker, project: project, openPanels: openPanels)
        .onDisappear { iconPicker.close() }
        #if DEBUG
        .onReceive(NotificationCenter.default.publisher(for: ProjectIconPickerPresenter.openInHeaderForCaptures)) { note in
            if note.object as? UUID == project.id { openIconPicker(project, anchor: buttonAnchor) }
        }
        #endif
        #endif
    }

    // MARK: - Sessions

    private var sessionsSection: some View {
        let rows = sessionRows.filter { $0.id == mainSessionId } + sessionRows.filter { $0.id != mainSessionId }
        let runningCount = rows.filter(\.isRunning).count
        return VStack(alignment: .leading, spacing: 10) {
            HStack {
                if runningCount > 0 {
                    Text(L10n.projectSessionsRunning(count: runningCount))
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                #if os(macOS)
                Button(action: onNewSession) {
                    Label(L10n.newSession, systemImage: "plus")
                }
                .disabled(!localEngine.isConnected)
                #endif
            }
            if rows.isEmpty {
                Text(L10n.noSessions)
                    .foregroundStyle(.secondary)
                    .italic()
            } else {
                VStack(spacing: 0) {
                    ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                        if index > 0 {
                            Divider().padding(.leading, 36)
                        }
                        ProjectSessionRow(
                            data: row,
                            isMain: row.id == mainSessionId,
                            status: sessionStatus(row),
                            open: { openSession(row.id) }
                        )
                        #if os(macOS)
                        .disabled(!openPanels.canSelectSession(row.id, connected: localEngine.isConnected))
                        #endif
                    }
                }
                .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.04)))
                .clipShape(RoundedRectangle(cornerRadius: 10))
            }
        }
    }

    /// What the session is doing, in words, beside its dot.
    private func sessionStatus(_ row: SessionRowData) -> (text: String, isAttention: Bool) {
        guard row.isRunning, let snapshot = appState.sessions[row.id] else { return (L10n.inactive, false) }
        if snapshot.engineState != nil { return (snapshot.phaseText, snapshot.engineWait != nil) }
        if snapshot.isWaitingPermission { return (L10n.waitingPermission, true) }
        if snapshot.isBackgroundTurn { return (L10n.workingInBackground, false) }
        if snapshot.isCompacting { return (L10n.compactingContext, false) }
        if snapshot.isProcessing { return (L10n.processing, false) }
        if snapshot.hasActiveSubagents { return (L10n.subagentsWorking, false) }
        if snapshot.isSessionStarting { return (L10n.startingSession, false) }
        return (L10n.ready, false)
    }

    // MARK: - Context

    /// The project's identity and root folder over its context, the pinned
    /// first item of the project's knowledge base.
    private func contextTab(_ project: PageProject) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            ProjectScreenHeader(tab: .context)
            header(project)
            Divider()
            #if os(macOS)
            MacKnowledgeBrowser(
                scope: .project(projectId),
                state: $knowledgeState,
                pinned: KnowledgePinnedItem(
                    row: ProjectContextKnowledgeRow(context: project.context, isEditing: contextDraft.isEditing),
                    detail: contextPane(project)
                ),
                footnote: L10n.knowledgeGlobalFootnote
            )
            #else
            RemoteKnowledgeBrowser(
                scope: .project(projectId),
                state: $knowledgeState,
                pinned: KnowledgePinnedItem(
                    row: ProjectContextKnowledgeRow(context: project.context, isEditing: contextDraft.isEditing),
                    detail: contextPane(project)
                ),
                footnote: L10n.knowledgeGlobalFootnote
            )
            #endif
        }
        .pageColumn()
        .padding(.vertical, 20)
    }

    private func contextPane(_ project: PageProject) -> some View {
        ProjectContextPane(
            draft: $contextDraft,
            context: project.context,
            change: project.contextChange,
            canSave: canSaveContext,
            runningSessionCount: sessionRows.filter(\.isRunning).count,
            save: saveContext
        )
    }

    // MARK: - Platform data and actions

    #if os(macOS)
    private var localEngine = SessionViewEngine()
    private typealias PageProject = ProjectSummary

    private var project: ProjectSummary? {
        openPanels.sidebar.projects.first { $0.id == projectId }
    }

    private var sessions: [SessionSnapshot] {
        openPanels.sidebar.sessions.forProject(projectId)
    }

    private var mainSessionId: UUID? {
        project?.mainSessionId
    }

    private var sessionRows: [SessionRowData] {
        sessions.map { config in
            SessionRowData(
                id: config.id,
                name: config.name,
                path: config.workingDirectory.tildeAbbreviatedPath,
                isRunning: openPanels.sidebar.isRunning(config),
                isSelected: openPanels.selection.activeSessionId == config.id,
                snapshot: appState.sessions[config.id],
                agent: SessionRowAgent(config.agent, in: openPanels.actions.agentCatalogList)
            )
        }
    }

    private func openSession(_ id: UUID) {
        guard let config = sessions.first(where: { $0.id == id }) else { return }
        onOpenSession(config)
    }

    private func projectIcon(_ project: ProjectSummary) -> some View {
        ProjectIconView(
            iconName: project.projectIcon.rawValue,
            colorHex: project.projectColor.hexValue,
            customIconData: project.customIconData,
            size: 26
        )
    }

    private func rootPath(of project: ProjectSummary) -> String? {
        project.rootDirectory.map { URL(fileURLWithPath: $0).tildeAbbreviatedPath }
    }

    @ViewBuilder
    private func rootFolderAccessory(_ project: ProjectSummary) -> some View {
        if let root = project.rootDirectory {
            Button(L10n.showInFinder) {
                NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: root)])
            }
            .buttonStyle(.link)
        }
    }

    private func appearanceMenuItems(_ project: ProjectSummary, anchor: ProjectIconPickerAnchor) -> some View {
        ProjectAppearanceMenuItems(
            project: project,
            openPanels: openPanels,
            onRename: {
                newName = project.name
                showingRename = true
            },
            onChooseIcon: { openIconPicker(project, anchor: anchor) }
        )
    }

    private func openIconPicker(_ project: ProjectSummary, anchor: ProjectIconPickerAnchor) {
        iconPicker.open(beside: anchor, pastSidebar: false, state: ProjectIconPickerState(project: project)) {
            openPanels.actions.projectActions.applyIconChoice($0, to: project) { showingImagePicker = true }
        }
    }

    private var canSaveContext: Bool { true }

    private func saveContext(_ text: String) {
        guard let current = project else { return }
        openPanels.actions.projectActions.setProjectContext(current, context: text)
        // The engine keeps the cleaned text: show it now, also when cleaning left it equal
        // to the previous one, so the editor's onChange would not fire.
        contextDraft.load(ProjectSummary.sanitizedProjectContext(text))
    }
    #else
    private typealias PageProject = ProjectSummary

    private var project: ProjectSummary? {
        appState.projects.first { $0.id == projectId }
    }

    private var sessionRows: [SessionRowData] {
        appState.sortedSessions.forProject(projectId).map { snapshot in
            SessionRowData(
                id: snapshot.id,
                name: snapshot.name,
                path: snapshot.path,
                isRunning: snapshot.isRunning,
                isSelected: appState.activeSessionId == snapshot.id,
                snapshot: snapshot,
                agent: SessionRowAgent(snapshot.agent, in: host?.agentCatalog.list ?? EngineAgentCatalogList())
            )
        }
    }

    private func openSession(_ id: UUID) {
        onOpenSession(id)
    }

    private var mainSessionId: UUID? {
        project?.mainSessionId
    }

    private func projectIcon(_ project: ProjectSummary) -> some View {
        ProjectIconView(project: project, size: 26)
    }

    // The root is a path on the Mac: abbreviating it with `~` here would use
    // this device's home folder.
    private func rootPath(of project: ProjectSummary) -> String? {
        project.rootDirectory
    }

    private func rootFolderAccessory(_ project: ProjectSummary) -> some View {
        EmptyView()
    }

    private func saveContext(_ text: String) {
        onSaveContext(text)
    }
    #endif
}

#if os(macOS)
// MARK: - Project without a root

/// What entering a legacy project without a root shows: it has no main
/// session, so no tabs, until its folder is chosen.
struct ProjectRootPromptView: View {
    private var engine = SessionViewEngine()
    let project: ProjectSummary
    var openPanels: MacOpenPanels
    /// Called once the root is set and the main session exists.
    var onMainSessionCreated: (SessionSnapshot) -> Void

    var body: some View {
        VStack(spacing: 14) {
            ProjectIconView(
                iconName: project.projectIcon.rawValue,
                colorHex: project.projectColor.hexValue,
                customIconData: project.customIconData,
                size: 48
            )
            Text(project.name)
                .font(.title2.weight(.semibold))
            Text(L10n.selectProjectRootFolder)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 380)
            Button(L10n.chooseProjectRootFolder, action: chooseRootFolder)
                .disabled(!engine.isConnected)
                .controlSize(.large)
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func chooseRootFolder() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = true
        panel.prompt = L10n.choose
        panel.message = L10n.selectProjectRootFolder
        guard panel.runModal() == .OK, let url = panel.url else { return }
        let projectId = project.id
        Task {
            do {
                try await openPanels.actions.projectActions.setProjectRoot(project, directory: url)
            } catch {
                openPanels.actions.actionFailure = SessionActionFailure(title: L10n.projectRootChangeFailed, error: error)
            }
            if let updated = openPanels.sidebar.projects.first(where: { $0.id == projectId }),
               let main = openPanels.sidebar.mainSession(of: updated) {
                onMainSessionCreated(main)
            }
        }
    }
}
#endif

// MARK: - Session row

/// A session in the project's Sesiones tab: status dot, name and folder, its
/// status in words and a chevron, so the row reads as something to open.
private struct ProjectSessionRow: View {
    private var engine = SessionViewEngine()
    let data: SessionRowData
    private var dot: Color {
        if let presentation = engine.presentation, presentation.notice != nil { return presentation.liveState.color }
        return data.isRunning ? data.statusColor : Color.secondary.opacity(0.35)
    }

    var isMain = false
    let status: (text: String, isAttention: Bool)
    let open: () -> Void

    @State private var isHovered = false

    var body: some View {
        Button(action: open) {
            HStack(spacing: 12) {
                Circle()
                    .fill(dot)
                    .frame(width: 10, height: 10)
                    .frame(width: 12)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(data.name)
                            .fontWeight(.medium)
                            .foregroundStyle(data.isRunning ? Color.primary : Color.secondary)
                            .lineLimit(1)
                        if isMain {
                            Text(L10n.mainSessionBadge)
                                .font(.caption2.weight(.semibold))
                                .foregroundStyle(Color.accentColor)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 1)
                                .background(Capsule().fill(Color.accentColor.opacity(0.15)))
                        }
                    }
                    Text(data.path)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                Spacer(minLength: 12)
                if let bell = data.bell {
                    Image(systemName: "bell.badge.fill")
                        .font(.caption)
                        .foregroundStyle(.orange)
                        .accessibilityLabel(Text(bell.label))
                }
                Text(status.text)
                    .font(.callout)
                    .foregroundStyle(status.isAttention ? Color.orange : Color.secondary)
                    .lineLimit(1)
                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .background(isHovered || data.isSelected ? Color.primary.opacity(0.06) : Color.clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        #if os(macOS)
        .onHover { isHovered = $0 }
        #endif
    }
}

// MARK: - Context editor

/// Unsaved text of the context editor plus the stored context it started from.
/// Owned by whoever shows the editor, so the draft can outlive the editor view
/// and callers can tell whether there are unsaved changes.
struct ProjectContextDraft: Equatable {
    var text = ""
    private(set) var loaded: String?
    /// The Contexto tab's edit mode, kept here so it survives tab switches
    /// together with the text. The iPhone sheet is always editing and ignores it.
    var isEditing = false

    var hasChanges: Bool {
        trimmedText != (loaded ?? "")
    }

    /// Whether `context` is no longer what the draft started from: someone
    /// else saved while the user was editing.
    func isStale(against context: String?) -> Bool {
        (loaded ?? "") != (context ?? "")
    }

    private var trimmedText: String {
        text.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    mutating func load(_ context: String?) {
        loaded = context
        text = context ?? ""
    }

    // Until the stored value comes back through the editor's `context`:
    // only the engine knows how it cleans the text.
    mutating func markSaved() {
        load(trimmedText)
    }
}

/// The Contexto tab's body (macOS and iPad): the context rendered as Markdown,
/// an explicit edit mode, what the context is for and its last change.
struct ProjectContextPane: View {
    @Binding var draft: ProjectContextDraft
    let context: String?
    let change: ProjectContextChange?
    var canSave = true
    /// For the note after saving: these sessions keep the old context.
    var runningSessionCount = 0
    let save: (String) -> Void

    /// Running sessions at the moment of the last save in this view.
    @State private var savedWithRunning: Int?
    @State private var confirmingDiscard = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            titleRow
            Text(L10n.projectContextExplanation)
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if let change {
                ProjectContextChangeLine(change: change)
            }
            if let savedWithRunning, !draft.isEditing {
                savedNote(running: savedWithRunning)
            }
            if draft.isEditing {
                editor
            } else if let context {
                ScrollView {
                    MarkdownDocumentView(text: context)
                        .padding(16)
                }
                .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.04)))
                .frame(maxHeight: .infinity, alignment: .top)
            } else {
                emptyState
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .onAppear {
            guard !draft.hasChanges else { return }
            draft.load(context)
        }
        .onChange(of: context) { _, newValue in
            // Pick up edits made meanwhile (e.g. by the orchestrator) unless the
            // user has unsaved changes of their own.
            guard !draft.hasChanges else { return }
            draft.load(newValue)
        }
        .confirmationDialog(L10n.projectContextDiscardTitle, isPresented: $confirmingDiscard) {
            Button(L10n.projectContextDiscard, role: .destructive, action: discard)
            Button(L10n.projectContextKeepEditing, role: .cancel) {}
        }
    }

    private var titleRow: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(L10n.projectContext)
                .font(.headline)
            Spacer()
            if draft.isEditing {
                Button(L10n.cancel) {
                    if draft.hasChanges {
                        confirmingDiscard = true
                    } else {
                        discard()
                    }
                }
                .keyboardShortcut(.cancelAction)
                Button(L10n.save, action: commit)
                    .keyboardShortcut("s", modifiers: .command)
                    .buttonStyle(.borderedProminent)
                    .disabled(!draft.hasChanges || !canSave)
            } else if context != nil {
                Button(action: beginEditing) {
                    Label(L10n.edit, systemImage: "pencil")
                }
                .disabled(!canSave)
            }
        }
    }

    @ViewBuilder
    private var editor: some View {
        if draft.isStale(against: context) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundStyle(.orange)
                Text(L10n.projectContextChangedWhileEditing)
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 8)
                Button(L10n.projectContextUseNew) {
                    draft.load(context)
                }
            }
        }
        // The editor scrolls by itself and takes the remaining height.
        TextEditor(text: $draft.text)
            .font(.body)
            .scrollContentBackground(.hidden)
            .padding(8)
            .background(RoundedRectangle(cornerRadius: 8).fill(Color.primary.opacity(0.05)))
            .frame(minHeight: 180, maxHeight: .infinity)
        let limit = ProjectSummary.maxContextLength
        let length = draft.text.trimmingCharacters(in: .whitespacesAndNewlines).count
        HStack {
            if length > limit {
                Text(L10n.projectContextTooLong(limit: limit))
                    .foregroundStyle(.orange)
            }
            Spacer()
            Text(L10n.projectContextLength(count: length, limit: limit))
                .monospacedDigit()
                .foregroundStyle(length > limit ? Color.orange : Color.secondary)
        }
        .font(.caption)
    }

    private var emptyState: some View {
        VStack(spacing: 10) {
            Image(systemName: "doc.text")
                .font(.system(size: 32))
                .foregroundStyle(.tertiary)
            Text(L10n.projectContextEmptyTitle)
                .font(.headline)
            Text(L10n.projectContextEmptyMessage)
                .font(.callout)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 420)
                .fixedSize(horizontal: false, vertical: true)
            Button(L10n.projectContextWrite, action: beginEditing)
                .buttonStyle(.borderedProminent)
                .disabled(!canSave)
                .padding(.top, 4)
        }
        .padding(24)
        .frame(maxWidth: .infinity)
        .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.04)))
    }

    private func savedNote(running: Int) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: "checkmark.circle.fill")
                .foregroundStyle(.green)
            Text(running == 0 ? L10n.projectContextSaved
                 : running == 1 ? L10n.projectContextSavedOneRunning
                 : L10n.projectContextSavedRunning(count: running))
                .fixedSize(horizontal: false, vertical: true)
        }
        .font(.callout)
    }

    private func beginEditing() {
        if !draft.hasChanges {
            draft.load(context)
        }
        savedWithRunning = nil
        draft.isEditing = true
    }

    private func discard() {
        draft.load(context)
        draft.isEditing = false
    }

    private func commit() {
        guard draft.hasChanges, canSave else { return }
        let text = draft.text
        draft.markSaved()
        draft.isEditing = false
        savedWithRunning = runningSessionCount
        save(text)
    }
}

/// "Changed 2 hours ago by the orchestrator". Only what the Mac recorded: a
/// change without a known author shows just the date.
struct ProjectContextChangeLine: View {
    let change: ProjectContextChange

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { timeline in
            Text(text(now: timeline.date))
                .font(.caption)
                .foregroundStyle(.secondary)
                .help(change.date.formatted(date: .abbreviated, time: .shortened))
        }
    }

    private func text(now: Date) -> String {
        // The Mac's clock may be ahead of this device's: never "in 1 minute".
        let formatter = RelativeDateTimeFormatter()
        formatter.dateTimeStyle = .named
        let when = formatter.localizedString(for: min(change.date, now), relativeTo: now)
        switch change.source {
        case .user: return L10n.projectContextChangedByUser(when: when)
        case .orchestrator: return L10n.projectContextChangedByOrchestrator(when: when)
        case .session:
            if let name = change.sessionName {
                return L10n.projectContextChangedBySession(when: when, session: name)
            }
            return L10n.projectContextChanged(when: when)
        case nil: return L10n.projectContextChanged(when: when)
        }
    }
}

extension View {
    /// Content of every tab: the whole width with the page's side margins.
    func pageColumn() -> some View {
        padding(.horizontal, 24)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

#if DEBUG && os(iOS)
@MainActor
private func previewState(project: ProjectSummary, sessions: [SessionSnapshot], activeSessionId: UUID?) -> AppState {
    let state = AppState()
    state.projects = [project]
    for (index, var session) in sessions.enumerated() {
        session.sortOrder = index
        state.sessions[session.id] = session
    }
    state.activeSessionId = activeSessionId
    return state
}

#Preview("Project with root, context and sessions") {
    let project = ProjectSummary(
        id: UUID(),
        name: "KoeCode",
        color: "purple",
        icon: "waveform",
        rootDirectory: "/Users/demo/Proyectos/koe",
        context: "App de voz.\nCliente: interno.\n\nÁrbol 🌳 «comillas»"
    )
    let sessions = [
        SessionSnapshot(id: UUID(), name: "App", path: "~/Proyectos/koe/App", isRunning: true, type: "claude_code", projectId: project.id),
        SessionSnapshot(id: UUID(), name: "daemon", path: "~/Proyectos/koe/daemon", isRunning: false, type: "claude_code", projectId: project.id),
        SessionSnapshot(id: UUID(), name: "web", path: "~/Proyectos/koe/web", isRunning: false, type: "claude_code", projectId: project.id),
    ]
    let state = previewState(project: project, sessions: sessions, activeSessionId: sessions[1].id)
    return ProjectTabView(projectId: project.id, tab: .sessions, appState: state, onOpenSession: { _ in }, onSaveContext: { _ in }, canSaveContext: true, contextDraft: .constant(ProjectContextDraft()), knowledgeState: .constant(KnowledgeBrowserState()))
        .background(Color(.secondarySystemBackground))
}

#Preview("Empty project") {
    let project = ProjectSummary(id: UUID(), name: "Atlas", color: "green", icon: "globe")
    let state = previewState(project: project, sessions: [], activeSessionId: nil)
    return ProjectTabView(projectId: project.id, tab: .context, appState: state, onOpenSession: { _ in }, onSaveContext: { _ in }, canSaveContext: true, contextDraft: .constant(ProjectContextDraft()), knowledgeState: .constant(KnowledgeBrowserState()))
        .background(Color(.secondarySystemBackground))
}

#Preview("Long root and 8000-character context") {
    let paragraph = "Un párrafo de contexto con acentos, eñes y emoji 🌳 que se repite para llenar la pestaña. "
    let context = String(String(repeating: paragraph + "\n", count: 100).prefix(7_999)) + "Ω"
    let project = ProjectSummary(
        id: UUID(),
        name: "Proyecto con un nombre bastante largo para Dynamic Type",
        color: "orange",
        icon: "folder.fill",
        rootDirectory: "/Users/demo/Library/Application Support/Café/proyecto-con-un-nombre-muy-largo",
        context: context
    )
    let state = previewState(project: project, sessions: [], activeSessionId: nil)
    return ProjectTabView(projectId: project.id, tab: .context, appState: state, onOpenSession: { _ in }, onSaveContext: { _ in }, canSaveContext: true, contextDraft: .constant(ProjectContextDraft()), knowledgeState: .constant(KnowledgeBrowserState()))
        .background(Color(.secondarySystemBackground))
}

#Preview("Context pane – read mode") {
    @Previewable @State var draft = ProjectContextDraft()
    ProjectContextPane(
        draft: $draft,
        context: "# KoeCode\n\nApp de voz para **Claude Code**.\n\n- Cliente: interno\n- Partes: `App`, `daemon`, `web`",
        change: ProjectContextChange(date: Date().addingTimeInterval(-7_200), source: .orchestrator),
        runningSessionCount: 2,
        save: { _ in }
    )
    .pageColumn()
    .padding(.vertical, 20)
    .background(Color(.secondarySystemBackground))
}

#Preview("Context pane – empty, disconnected") {
    @Previewable @State var draft = ProjectContextDraft()
    ProjectContextPane(draft: $draft, context: nil, change: nil, canSave: false, save: { _ in })
        .pageColumn()
        .padding(.vertical, 20)
        .background(Color(.secondarySystemBackground))
}
#endif
