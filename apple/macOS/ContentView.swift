// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import UniformTypeIdentifiers
import os

struct ContentView: View {
    @Environment(MacOSServices.self) var macOSServices
    @Environment(MacOpenPanels.self) var openPanels
    @Environment(VoiceServicesContainer.self) var voiceManager

    @State private var showingNewSession = false
    /// Each request of the home's «Create your first project» for the sidebar's «New project».
    @State private var newProjectRequests = 0
    /// The session the home's «Or just ask Koe» opens, on its chat once it is on screen.
    @State private var chatPendingFor: UUID?
    /// The remote project «New session» was opened in, from the sidebar's +.
    @State private var newSessionRemoteProject: EngineProjectRef?
    @AppStorage("showFSMDebug") private var showFSMDebug = false

    private var appState: AppState { macOSServices.appState }
    private var dispatch: (AppAction) -> Void { macOSServices.actionDispatcher.dispatch }

    /// A take being finished in the background (audio mix, video mux, export).

    private var recordingProgress = SessionRecordingProgress.shared

    /// What the detail column shows, read from the window's one navigation stack (`AppNavigation`),
    /// which is the only state of where you are.
    enum DetailView: Equatable {
        case terminal
        case settings
        /// A project without a root, so without a main session to show.
        case project(UUID)
    }
    /// The window's navigation stack: a session (or the home, or a project's page) and Settings on it.
    @State private var navigation: AppNavigationModel

    /// `navigation` is the window's stack; the app gives each window a new one, and the view
    /// captures give theirs to walk through Settings.
    init(navigation: AppNavigationModel = AppNavigationModel(layout: .wide)) {
        _navigation = State(initialValue: navigation)
    }
    private var currentDetailView: DetailView {
        if navigation.stack.isInSettings { return .settings }
        if case .project(let id) = navigation.stack.base { return .project(id) }
        return .terminal
    }
    /// The size the session's panels are drawn in, which says whether a panel can split
    /// (`SessionPanels`).
    @State private var panelsSize: CGSize = .zero
    /// Explicit keyboard handoffs, including a return to the same mounted panel.
    @State private var panelKeyboardRequests = 0
    /// Project tab to show once a session that is not on screen yet becomes
    /// the active one (its saved layout is restored first).
    @State private var pendingSessionTab: PendingSessionTab?
    /// Unsaved context drafts per project: the Contexto tab is rebuilt on
    /// every tab switch.
    @State private var projectContextDrafts: [UUID: ProjectContextDraft] = [:]
    /// Knowledge list selection and open entry editor per scope: a project's
    /// in its Contexto tab, the global one in Koe's Conocimiento tab.
    @State private var knowledgeBrowserStates: [KnowledgeScope: KnowledgeBrowserState] = [:]
    /// Project whose processes panel was opened empty to add its first process.
    @State private var emptyProcessesDockProjectId: UUID?
    /// Processes panel docked in the session, opened from the project bar chips.
    @AppStorage("sessionProcessesDockOpen") private var processesDockOpen = false
    @AppStorage("sessionProcessesDockHeight") private var processesDockHeight = 220.0
    @State private var processesDockSelection: UUID?
    /// Repository the Git tab preselects the next time it opens or this changes, set by the
    /// status bar's repositories popover. The Git tab clears it.
    @State private var pendingGitRepoRoot: URL?
    /// Commit the Git tab shows the next time it opens. GitDiffSplitView clears it.
    @State private var pendingGitCommit: String?
    /// The sidebar's sections: the one shown, and choosing one changes it in place.
    private var settingsSection: Binding<SettingsCategory> {
        Binding(get: { navigation.stack.section ?? .general },
                set: { navigation.stack.section($0) })
    }

    /// Back to the session on screen (or the home): Settings and a project's page leave.
    private func showSessionBase() {
        navigation.stack.select(shownSessionId.map { .session($0) } ?? .home)
    }

    /// The session the window draws under Settings, another engine's too.
    private var shownSessionId: UUID? { macOSServices.macEngines.shownSessionId }

    /// A link to a section of Settings, over what is on screen: back returns there.
    private func showSettings(_ category: SettingsCategory) {
        navigation.stack.push(.section(category))
    }


    /// The session shown, for the islands after its title; nil on settings and a project's page.
    private var shownSessionActions: SessionIslandActions? {
        guard currentDetailView == .terminal else { return nil }
        if let remote = macOSServices.macEngines.displayedRemoteSession {
            return SessionIslandActions(remote: remote, engines: macOSServices.macEngines, appState: appState)
        }
        return openPanels.activeSession.map(islandActions(of:))
    }

    private func islandActions(of session: MacPanelResources) -> SessionIslandActions {
        SessionIslandActions(
            observed: appState.observedSession(for: session.id),
            island: PanelIsland(drawnPanels(of: session), in: panelsSize == .zero ? nil : panelsSize),
            onClear: { openPanels.actions.clearSession(session.id) },
            sendAgentTerminalChoice: { $0 ? session.agent.take() : session.agent.release() },
            onCloseTerminal: {
                openPanels.actions.panelLayouts.closeTerminal(of: session.id, hiding: hiddenTabs(of: session)) {
                    session.closeShell()
                }
            },
            onCloseWebPage: { closeWebPage(for: session) },
            onClosePanel: { perform(.closeFocusedPanel, on: session, source: .user) },
            isEnabled: macOSServices.engineService.state.isConnected
        )
    }

    /// The centre of the toolbar, islands together as Xcode's: on a session its title (its
    /// project and its session, each opening its actions), then the view button and clear context paired in one
    /// glass capsule (`SessionIslands`); elsewhere the page's plain title. The item's shared glass
    /// is hidden: it would hold both islands in one capsule.
    ///
    /// One stack holds the cases, as the iPad's bar: a bare `if` as an item's content makes it a new
    /// item each time the window is evaluated, which AppKit brings in growing from a fifth of its size,
    /// so the island stayed tiny while the window was resized.
    @ToolbarContentBuilder
    private var toolbarTitleItem: some ToolbarContent {
        ToolbarItem(placement: .principal) {
            HStack(spacing: 0) {
                if let actions = shownSessionActions {
                    SessionIslands(actions: actions) {
                        if let remote = macOSServices.macEngines.displayedRemoteSession {
                            MacRemoteTitleItem(selection: remote, engines: macOSServices.macEngines, appState: appState) { project in
                                newSessionRemoteProject = project
                                showingNewSession = true
                            }
                        } else if let session = openPanels.activeSession {
                            MacSessionTitleMenu(session: session, openPanels: openPanels,
                                                observed: appState.observedSession(for: session.id)) { projectId in
                                openPanels.sidebar.selectedProjectId = projectId
                                showingNewSession = true
                            }
                        }
                    }
                } else if currentDetailView == .settings {
                    SettingsIslandView(navigation: navigation, names: placeNames, backShortcut: "⌘[")
                } else {
                    WindowTitleItem(openPanels: openPanels, detailView: currentDetailView)
                }
            }
        }
        .sharedBackgroundVisibility(.hidden)
    }

    // MARK: - Detail View

    @ViewBuilder
    private var detailView: some View {
        ZStack {
            // A remote engine's session, drawn over its connection; the local ones below.
            if let remote = macOSServices.macEngines.displayedRemoteSession {
                MacRemoteSessionView(isVisible: currentDetailView == .terminal, selection: remote, engines: macOSServices.macEngines, appState: appState,
                                     dispatch: dispatch)
                    .environment(\.panelKeyboardRequest, panelKeyboardRequests)
                    .wakeVisibleSession(currentDetailView == .terminal ? remote.session : nil,
                                        on: macOSServices.macEngines.connection(for: remote.engine))
                    .opacity(currentDetailView == .terminal ? 1 : 0)
                    .allowsHitTesting(currentDetailView == .terminal)
            } else if let session = openPanels.activeSession {
                let host = openPanels.engineHost
                let visible = currentDetailView == .terminal && host?.isConnected == true
                let dormant = host?.session(session.id)?.dormant == true
                sessionContentView(session: session)
                    .wakeVisibleSession(visible && dormant ? EngineID.wire(session.id) : nil, client: host?.client)
                    .opacity(currentDetailView == .terminal ? 1 : 0)
                    .allowsHitTesting(currentDetailView == .terminal)
                    .focusedSceneValue(\.sessionPanels, panelsTarget(of: session))
            } else {
                // The welcome only once the engine said it holds no session; a neutral
                // state until it says, and its connection state when it cannot.
                Group {
                    switch NoSessionPlaceholder.mac(
                        engine: macOSServices.engineService.state,
                        listsLoaded: openPanels.sidebar.engineListsLoaded,
                        restoring: openPanels.sessionLaunch.isRestoring,
                        hasSessions: NoSessionPlaceholder.hasSomethingToPick(openPanels.sidebar.sessions,
                                                                         projects: openPanels.sidebar.projects)) {
                    case .loading:
                        ProgressView()
                            .controlSize(.small)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    case .unreachable:
                        EngineUnreachableView(service: macOSServices.engineService) {
                            navigation.stack.push(.engine(MacEngines.localKey))
                        }
                    case .pickSession:
                        ContentUnavailableView(L10n.selectSession, systemImage: "sidebar.left")
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    case .home:
                        MacHomeView(onNewProject: { newProjectRequests += 1 }, onAskKoe: askKoe)
                    }
                }
                .opacity(currentDetailView == .terminal ? 1 : 0)
                .allowsHitTesting(currentDetailView == .terminal)
            }

            // Settings over the session when it is on
            if currentDetailView == .settings {
                SettingsDetailView(category: navigation.stack.section ?? .general)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(SettingsBackKeys(returnsToSession: { currentDetailView == .terminal },
                                                 back: { navigation.stack.back() }))
            }

            // A project without a root has no main session yet: like settings,
            // this sits on top of the session content so live terminals stay
            // mounted.
            if case .project(let projectId) = currentDetailView,
               let project = openPanels.sidebar.projects.first(where: { $0.id == projectId }) {
                // The voice controls stay: talking to the active session must
                // not depend on which page is on screen.
                VStack(spacing: 0) {
                    Divider()
                    ProjectRootPromptView(project: project, openPanels: openPanels) { main in
                        openSession(main)
                    }
                    .id(projectId)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    MacSessionChatBar(
                        appState: appState,
                        observed: openPanels.selection.activeSessionId.map { appState.observedSession(for: $0) },
                        isConnected: macOSServices.engineService.presentation.liveState.isConnected,
                        dispatch: dispatch
                    )
                    .floatingLiveTranscript(appState.showsLiveTranscript)
                }
                .background(Color(NSColor.windowBackgroundColor))
            }

        }
    }

    @ViewBuilder
    private func sessionContentView(session: MacPanelResources) -> some View {
        VStack(spacing: 0) {
            Divider()
            HStack(spacing: 0) {
                SessionTabBarContainer(
                    session: session,
                    openPanels: openPanels,
                    selectedTab: Binding(
                        get: { drawnPanels(of: session).focusedTab },
                        set: { tab in perform(.show(tab), on: session, source: .user) }
                    ),
                    secondaryTabs: drawnPanels(of: session).otherPanelTabs,
                    panels: panels(of: session),
                    onPanelAction: { action in perform(action, on: session, source: .user) },
                    onDebugTapped: { showFSMDebug.toggle() },
                    isDebugActive: showFSMDebug,
                    onTipsTapped: {
                        GuideNavigation.shared.open()
                    }
                )
                Divider()
                // The chat bar is outside sessionTabContent, with a life of its own: fewer
                // EXC_BAD_ACCESS in button gestures while sessions change or the Mac wakes.
                VStack(spacing: 0) {
                    sessionTabContent(session: session)
                    // The foot: the project bar, then the chat bar at the very bottom. What is said
                    // floats over both while another tab is on screen.
                    VStack(spacing: 0) {
                        ProjectBarContainer(
                            session: session,
                            openPanels: openPanels,
                            dockOpen: $processesDockOpen,
                            dockHeight: $processesDockHeight,
                            dockSelection: $processesDockSelection,
                            emptyDockProjectId: $emptyProcessesDockProjectId,
                            isActive: currentDetailView == .terminal,
                            onOpenMainSession: { project, tab in openMainSession(of: project, on: tab) },
                            onOpenPlanTab: {
                                showSessionBase()
                                perform(.show(.plan), on: session)
                            }
                        )
                        MacSessionChatBar(
                            appState: appState,
                            observed: appState.observedSession(for: session.id),
                            isConnected: macOSServices.engineService.presentation.liveState.isConnected,
                            dispatch: dispatch,
                            showsField: !showsAgentTerminal(of: session), showsChat: showsChat(of: session)
                        )
                    }
                    .floatingLiveTranscript(!showsChat(of: session) && appState.showsLiveTranscript)
                }
                if showFSMDebug {
                    Divider()
                    DebugPanelView(
                        voiceAdapter: macOSServices.voiceFSMAdapter,
                        sessionId: session.id,
                        audioController: macOSServices.shared.audioCapture.routeController,
                        aggregator: macOSServices.fsmDebugAggregator,
                        onClose: { showFSMDebug = false }
                    )
                    .transition(.move(edge: .trailing))
                }
            }
            .animation(.easeInOut(duration: 0.2), value: showFSMDebug)
        }
    }

    /// The session's chat is on screen, in any of its panes: what is said in voice mode shows there,
    /// and floats over the session's foot otherwise.
    private func showsChat(of session: MacPanelResources) -> Bool {
        drawnPanels(of: session).shownTabs.contains(.agent)
            && appState.observedSession(for: session.id).showsChat
    }

    /// The Agent tab shows the agent's terminal, in any of the panes: the chat bar then has no field, since the
    /// terminal has its own input.
    private func showsAgentTerminal(of session: MacPanelResources) -> Bool {
        drawnPanels(of: session).shownTabs.contains(.agent)
            && !appState.observedSession(for: session.id).showsChat
    }

    /// The session's panels, drawn from its saved layout without the tabs it hides.
    private func sessionTabContent(session: MacPanelResources) -> some View {
        PanelTreeView(layout: drawnPanels(of: session), onResize: { split, sizes in
            openPanels.actions.panelLayouts.resize(session.id, split: split, to: sizes, hiding: hiddenTabs(of: session))
        }, onFocus: { leaf in
            // Settings or a project's page drawn over the session: the press is theirs.
            guard currentDetailView == .terminal else { return }
            perform(.focus(leaf), on: session)
        }, keyboardRequest: panelKeyboardRequests, onDrop: { tab, target in
            perform(.drop(tab, on: target), on: session, source: .user)
        }) { leaf in
            renderTab(leaf.active, session: session)
        }
        .onGeometryChange(for: CGSize.self, of: \.size) { panelsSize = $0 }
    }

    /// The tabs the session hides (`SessionTabRules`).
    private func hiddenTabs(of session: MacPanelResources) -> Set<SessionTab> {
        SessionTabBarContainer.hiddenTabs(for: session, project: project(of: session),
                                          hasWebPage: macOSServices.webPages.page(for: session.id) != nil)
    }

    /// The session's panels as they are drawn (`PanelLayoutStore.drawn`).
    private func drawnPanels(of session: MacPanelResources) -> PanelLayout {
        openPanels.actions.panelLayouts.drawn(session.id, hiding: hiddenTabs(of: session))
    }

    /// The session's panels as its tab bar's menu and the shortcuts see them.
    private func panels(of session: MacPanelResources) -> SessionPanels {
        SessionPanels(layout: drawnPanels(of: session), hidden: hiddenTabs(of: session), size: panelsSize)
    }

    /// The session's panels for the Window menu's shortcuts (`SessionPanelCommandButtons`): none
    /// while Settings or a project's page is drawn over them. A shortcut also gives the keyboard
    /// to the panel it leaves focused.
    private func panelsTarget(of session: MacPanelResources) -> SessionPanelsTarget? {
        guard currentDetailView == .terminal else { return nil }
        return SessionPanelsTarget(panels: panels(of: session)) { action in
            perform(action, on: session, source: .shortcut)
            if openPanels.actions.panelLayouts.keyboardRequest?.source == .shortcut {
                panelKeyboardRequests += 1
            }
        }
    }

    /// A gesture on the session's panels, saved in its layout (`SessionPanelAction`).
    private func perform(_ action: SessionPanelAction, on session: MacPanelResources, source: PanelActionSource = .automatic) {
        openPanels.actions.panelLayouts.apply(action, to: session.id, hiding: hiddenTabs(of: session), source: source)
    }

    // The panels have no split buttons: the split is managed from the session's tab bar.
    @ViewBuilder
    private func renderTab(_ tab: SessionTab, session: MacPanelResources) -> some View {
        // Explicit zero minimums: the window measures its minimum size at the
        // panel's narrowest width, where a `fixedSize(vertical:)` text (the
        // Contexto tab's explanation) wraps letter by letter and would demand
        // a window taller than the screen, pushing the whole layout off it.
        tabBody(tab, session: session)
            .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
    }

    @ViewBuilder
    private func tabBody(_ tab: SessionTab, session: MacPanelResources) -> some View {
        switch tab {
        case .agent:
            VStack(spacing: 0) {
                HStack(spacing: 0) {
                    // The agent is the session's base: its header is the status bar.
                    AgentStatusHeader(
                        session: session,
                        appState: appState,
                        subscriptionUsage: openPanels.engineHost?.subscriptionUsage,
                        dispatch: dispatch,
                        onTapBranch: { repoRoot in
                            if let repoRoot { pendingGitRepoRoot = repoRoot }
                            perform(.show(.git), on: session)
                        }
                    )
                }
                .frame(height: PanelHeaderMetrics.height)
                .background(Color(NSColor.controlBackgroundColor).opacity(0.5))
                Divider()
                agentTabBody(session: session)
            }

        case .tasks:
            SessionTasksView(sessionId: session.id)
                .id(session.id)

        case .git:
            let gitRepoPath = session.repos.first?.root ?? session.workingDirectory
            GitDiffSplitView(
                repositoryPath: gitRepoPath,
                dataSource: macOSServices.gitFiles.gitDiffs.dataSource(for: session.id),
                repositories: session.repos,
                sessionCwd: session.workingDirectory,
                sessionId: session.id,
                preferredRepoRoot: $pendingGitRepoRoot,
                preferredCommit: $pendingGitCommit,
                onChangesCountUpdated: { _ in
                    // The session counts its own repositories; this signal refreshes them after a
                    // change made in this view (stage, unstage, discard).
                    Task { await session.refreshGitChangesCount() }
                }
            )
            // The view picks its repo, watcher and scope preference once, in
            // its first `.task`/init: without a new identity, switching
            // sessions with this tab open would keep showing the previous repo.
            .id(GitPanelIdentity(sessionId: session.id, repoPath: gitRepoPath))

        case .files:
            FileExplorerView(
                sessionId: session.id,
                workingDirectory: session.workingDirectory,
                dataSource: macOSServices.gitFiles.fileExplorers.dataSource(for: session.id)
            )

        case .shell:
            let shell = session.getOrCreateShell()
            ShellTerminalView(session: session)
                .terminalOpenElsewhere(shell.away) { shell.take() }

        case .web:
            // The page an agent opened with open_webview; the tab is hidden without one.
            if let page = macOSServices.webPages.page(for: session.id) {
                MacWebPreviewView(page: page)
            }

        case .plan, .sessions, .context, .mcp:
            if let projectId = openPanels.sidebar.project(of: session)?.id {
                ProjectTabView(
                    projectId: projectId,
                    tab: tab,
                    openPanels: openPanels,
                    appState: appState,
                    onOpenSession: { openSession($0) },
                    onNewSession: {
                        openPanels.sidebar.selectedProjectId = projectId
                        showingNewSession = true
                    },
                    onEditUserServers: {
                        UserDefaults.standard.set(MacEngines.localKey.uuidString, forKey: "agentsSettingsEngine")
                        showSettings(.mcp)
                    },
                    contextDraft: Binding(
                        get: { projectContextDrafts[projectId] ?? ProjectContextDraft() },
                        set: { projectContextDrafts[projectId] = $0 }
                    ),
                    knowledgeState: knowledgeBrowserState(.project(projectId))
                )
            }

        case .knowledge:
            GlobalKnowledgeTabView(state: knowledgeBrowserState(.global))
        }
    }

    private func knowledgeBrowserState(_ scope: KnowledgeScope) -> Binding<KnowledgeBrowserState> {
        Binding(
            get: { knowledgeBrowserStates[scope] ?? KnowledgeBrowserState() },
            set: { knowledgeBrowserStates[scope] = $0 }
        )
    }

    /// An agent opened a page for the session on screen: its Web tab goes where the rule every
    /// app shares puts it (`PanelLayout.placeWebPage`). Another session's page waits in that
    /// session's rail.
    private func showWebPage(_ request: AppState.WebViewRequest) {
        guard let sessionId = request.sessionId, sessionId == openPanels.selection.activeSessionId,
              let session = openPanels.mounted.first(where: { $0.id == sessionId }) else { return }
        perform(.placeWebPage(presentation: request.presentation), on: session)
    }

    /// The island's «Cerrar la página»: the page goes, and the panels that showed it with it.
    private func closeWebPage(for session: MacPanelResources) {
        openPanels.actions.panelLayouts.closeWebPage(of: session.id, hiding: hiddenTabs(of: session)) {
            macOSServices.closeWebPage(session.id)
        }
    }

    @ViewBuilder
    private func agentTabBody(session: MacPanelResources) -> some View {
        agentContentArea(session: session)
    }

    @ViewBuilder
    private func agentContentArea(session: MacPanelResources) -> some View {
        // An agent without a terminal (`pty_terminal`) only has its chat, wherever the Agent
        // tab is drawn (main pane or split), and the shared switch stays as the user left it.
        // A retiring panel may still evaluate after selection has moved. Its content and
        // mode must come from the same session, even during the opacity transition.
        let observed = appState.observedSession(for: session.id)
        if observed.isDecidingView {
            AgentViewOpeningView()
        } else if observed.showsChat {
            AgentChatPane(observed: observed, appState: appState, dispatch: dispatch,
                          onViewTerminal: { islandActions(of: session).chooseAgentTerminal(true) })
                .transition(.opacity)
        } else {
            // The native terminal lives in MacPanelResources. Remount only the selected
            // surface so hidden terminals do not keep drawing or holding Metal drawables.
            TerminalContainerView(session: session.agent)
                .panelSurface(Color(nsColor: session.agent.backgroundColor))
                .id(session.id)
                .transition(.opacity)
        }
    }

    /// The places of the stack by name, for Settings' island: the session, a project, an engine,
    /// an agent.
    private var placeNames: NavigationPlaceNames {
        NavigationPlaceNames(openPanels: openPanels, engines: macOSServices.macEngines)
    }

    /// A project's page has a button back to the session; Settings has its back button in its
    /// island (`SettingsIslandView`), and a session's own controls are beside its title
    /// (`toolbarTitleItem`).
    @ViewBuilder
    private var toolbarActionButtons: some View {
        if case .project = currentDetailView {
            Button {
                showSessionBase()
            } label: {
                Image(systemName: "xmark.circle")
            }
            .help(L10n.close)
        }
    }

    var body: some View {
        NavigationSplitView {
            MacSidebarView(
                openPanels: openPanels,
                currentMode: currentDetailView,
                settingsSection: settingsSection,
                onSettingsTapped: {
                    navigation.stack.open()
                },
                onSessionTapped: showSessionBase,
                onSessionReselected: { panelKeyboardRequests += 1 },
                onNewSession: { remoteProject in
                    newSessionRemoteProject = remoteProject
                    showingNewSession = true
                },
                onShowProject: { projectId in
                    openPanels.sidebar.selectedProjectId = projectId
                    navigation.stack.select(.project(projectId))
                },
                newProjectRequests: newProjectRequests
            )
            .navigationSplitViewColumnWidth(min: 200, ideal: 240, max: 320)
        } detail: {
            detailView
        }
        .onChange(of: currentDetailView) { _, detail in
            if detail == .terminal { panelKeyboardRequests += 1 }
        }
        .onReceive(NotificationCenter.default.publisher(for: NSWindow.didEndSheetNotification)) { note in
            guard currentDetailView == .terminal, let window = note.object as? NSWindow,
                  KoeCodeApp.isMainWindow(window) else { return }
            panelKeyboardRequests += 1
        }
        .navigationTitle("")
        .toolbarBackground(.hidden, for: .windowToolbar)
        .toolbar {
            toolbarTitleItem

            ToolbarItemGroup(placement: .primaryAction) {
                toolbarActionButtons
            }
        }
        .frame(minWidth: 900, minHeight: 600)
        .appBackground()
        .overlay(alignment: .bottom) {
            if recordingProgress.isProcessing {
                HStack(spacing: 8) {
                    ProgressView()
                        .scaleEffect(0.7)
                    Text(L10n.savingTakeProgress)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .modifier(GlassEffectCapsuleModifier())
                .padding(.bottom, 12)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(.easeInOut(duration: 0.25), value: recordingProgress.isProcessing)
        .engineNotices()
        .onAppear {
            setupVoiceManager()
            navigation.stack.rebase(session: shownSessionId)
        }
        // The one notice when remote engines are out of view that it had not told of.
        .alert(L10n.enginesHiddenTitle, isPresented: Binding(
            get: { macOSServices.macEngines.registry.hiddenEnginesNotice },
            set: { if !$0 { macOSServices.macEngines.registry.acknowledgeHiddenEngines() } })) {
            Button(L10n.ok) { macOSServices.macEngines.registry.acknowledgeHiddenEngines() }
        } message: {
            Text(L10n.enginesHiddenMessageComputer)
        }
        .onChange(of: appState.pendingWebView) { _, request in
            guard let request else { return }
            appState.pendingWebView = nil
            showWebPage(request)
        }
        .onChange(of: activeSessionPage) { before, now in
            // The page went (closed from another device): out of the session's layout too, so that
            // the next one is placed as a new page.
            guard before.hasPage, !now.hasPage, before.session == now.session,
                  let session = openPanels.activeSession, session.id == now.session else { return }
            perform(.closeWebPage, on: session)
        }
        .onReceive(NotificationCenter.default.publisher(for: .openAlertTargetRequested)) { notification in
            if let target = notification.userInfo?["target"] as? AlertTarget { openAlertTarget(target) }
        }
        .onReceive(NotificationCenter.default.publisher(for: .selectSessionRequested)) { notification in
            // An agent's `open_session` or `create_session`: the session on screen, as a tap does.
            guard let id = notification.userInfo?["sessionId"] as? UUID,
                  let session = openPanels.sidebar.sessions.first(where: { $0.id == id }) else { return }
            openSession(session)
        }
        .waitingEscalationSheet()
        .onReceive(NotificationCenter.default.publisher(for: .openFileRequested)) { notification in
            // An agent opens a file in the session on screen: Files is the table's `show`, which
            // activates it where it is and gives that panel the focus, or opens it in the focused
            // panel. The file explorer then expands its tree and reveals the line. A remote
            // engine's session on screen shows its Files tab.
            guard let request = notification.userInfo?["request"] as? OpenFileRequest else { return }
            if macOSServices.macEngines.displayedRemoteSession?.session == request.sessionId {
                macOSServices.macEngines.shownRemoteTab = .files
                return
            }
            guard let session = openPanels.activeSession, request.sessionId == session.id else { return }
            perform(.show(.files), on: session)
        }
        // A disconnect keeps the navigation base. Closing a session changes it.
        .onChange(of: shownSessionId) { _, newId in
            navigation.stack.rebase(session: newId)
        }
        .onChange(of: openPanels.selection.activeSessionId) { oldId, newId in
            // The user changed the session on screen: the engine hears it (`session.open_view`).
            // Not the one the app starts on: starting again asks for nothing.
            if let newId, currentDetailView == .terminal, macOSServices.macEngines.displayedRemoteSession == nil { openPanels.showSession(newId) }
            voiceManager.clearLastTranscription()
            if let newId {
                showSessionBase()
                applyPendingSessionTab(for: newId)
            }
            if let newId, chatPendingFor == newId, let session = openPanels.activeSession {
                // «Or just ask Koe» is the user choosing Koe's chat.
                chatPendingFor = nil
                appState.observedSession(for: newId).chooseAgentTerminal(false)
                session.agent.release()
            }
        }
        .onChange(of: processesDockOpen) { _, isOpen in
            if !isOpen { emptyProcessesDockProjectId = nil }
        }
        .onChange(of: openPanels.sidebar.projects.map(\.id)) { _, ids in
            if case .project(let projectId) = currentDetailView, !ids.contains(projectId) {
                showSessionBase()
            }
        }
        .sheet(isPresented: $showingNewSession, onDismiss: { newSessionRemoteProject = nil }) {
            let engines = macOSServices.macEngines
            let shown = currentDetailView == .terminal ? engines.displayedRemoteSession : nil
            NewSessionView(openPanels: openPanels,
                           projectId: newSessionRemoteProject == nil ? openPanels.sidebar.selectedProjectId : nil,
                           engines: engines, remoteProject: newSessionRemoteProject,
                           selectedEngine: shown?.engine,
                           selectedProject: shown.flatMap { engines.remoteProject(of: $0)?.id },
                           onShowAgents: {
                               showSettings(.agent)
                           },
                           onRemoteCreated: { engine, sessionId in
                               engines.openSession(sessionId, engine: engine)
                               showSessionBase()
                           }) { config, agent, model in
                openPanels.actions.createSession(config: config, agent: agent, model: model)
            }
        }
        // Around everything the window shows: the toolbar and the sheets take the environment of
        // where their modifier is, not the one inside it.
        .modifier(MacNoticeDestinations(engines: macOSServices.macEngines))
        .environment(\.appNavigation, navigation)
    }

    private func project(of session: MacPanelResources) -> ProjectSummary? {
        openPanels.sidebar.project(of: session)
    }

    /// The session on screen, and whether it has a page an agent opened.
    private var activeSessionPage: SessionPage {
        let id = openPanels.selection.activeSessionId
        return SessionPage(session: id, hasPage: id.map { macOSServices.webPages.page(for: $0) != nil } ?? false)
    }

    /// The home's «Or just ask Koe»: Koe's session on its chat, with the request typed in it for
    /// the user to send. Koe is every engine's; if the app has not heard of it yet, the engine
    /// gives it first (`koe.ensure`, as Koe's band does).
    private func askKoe(_ request: String) {
        let open = { (koe: SessionSnapshot) in
            macOSServices.chatDrafts.setDraft(request, for: koe.id)
            chatPendingFor = koe.id
            openSession(koe)
        }
        if let koe = openPanels.sidebar.sessions.orchestrator {
            open(koe)
            return
        }
        Task { @MainActor in
            // A refusal is the band's to show (`engineKoeError`).
            guard let koe = try? await openPanels.ensureEngineKoe() else { return }
            open(koe)
        }
    }

    /// Brings a session on screen, launching it if needed.
    private func openSession(_ config: SessionSnapshot) {
        openPanels.selectSession(config)
        showSessionBase()
    }

    /// What a notification of an engine's alert names: its session's chat on its engine (Koe's
    /// chat for a message of Koe's), its plan in the main session's Plan tab, or its escalation.
    private func openAlertTarget(_ target: AlertTarget) {
        switch target {
        case .session(let engineID, let sessionID):
            if macOSServices.isLocalEngine(engineID) {
                guard let id = EngineSessionAliases.shared.local(sessionID, engine: nil),
                      let session = openPanels.sidebar.sessions.first(where: { $0.id == id }) else { return }
                openSession(session)
            } else if let mac = macOSServices.macEngines.registry.visibleMacs.first(where: { $0.engineId == engineID }),
                      let id = EngineSessionAliases.shared.local(sessionID, engine: mac.id) {
                macOSServices.macEngines.openSession(id, engine: mac.id)
                showSessionBase()
            }
        case .plan(let engineID, let planID, let projectID):
            // A remote engine's plan shows in its session's own view, which has no tab to pick.
            guard macOSServices.isLocalEngine(engineID), let planId = UUID(uuidString: planID),
                  let projectId = projectID.flatMap(EngineID.app),
                  let project = openPanels.sidebar.projects.first(where: { $0.id == projectId }) else { return }
            macOSServices.selectPlan(id: planId, inProject: projectId)
            openMainSession(of: project, on: .plan)
        case .decision:
            // Its detail in «Lo que te espera».
            WaitingNavigation.shared.open(target)
        case .engine:
            break
        }
    }

    /// The project bar's way into the project: its main session, on `tab`.
    /// From another session the tab waits until the main one is on screen.
    private func openMainSession(of project: ProjectSummary, on tab: SessionTab) {
        guard let main = openPanels.sidebar.mainSession(of: project) else {
            openPanels.sidebar.selectedProjectId = project.id
            navigation.stack.select(.project(project.id))
            return
        }
        openPanels.sidebar.selectedProjectId = project.id
        if let active = openPanels.activeSession, active.id == main.id {
            showSessionBase()
            perform(.show(tab), on: active)
        } else {
            pendingSessionTab = PendingSessionTab(sessionId: main.id, tab: tab)
            openSession(main)
        }
    }

    /// Applies `pendingSessionTab` once its session is the active one.
    private func applyPendingSessionTab(for sessionId: UUID) {
        guard let pending = pendingSessionTab, pending.sessionId == sessionId,
              let session = openPanels.activeSession, session.id == sessionId else { return }
        pendingSessionTab = nil
        perform(.show(pending.tab), on: session)
    }

    private func setupVoiceManager() {
        // Prompts go through onSendPrompt, set in MacOSServices.configureActionDispatcher().
    }
}

private struct SessionPage: Equatable {
    let session: UUID?
    let hasPage: Bool
}

private struct GitPanelIdentity: Hashable {
    let sessionId: UUID
    let repoPath: URL
}

// MARK: - Close Session Confirmation Modifier

extension View {
    func closeSessionConfirmation(isPresented: Binding<Bool>, onClose: @escaping () -> Void) -> some View {
        self.confirmationDialog(L10n.closeSession, isPresented: isPresented) {
            Button(L10n.closeSession, role: .destructive) {
                onClose()
            }
            Button(L10n.cancel, role: .cancel) {}
        } message: {
            Text(L10n.closeSessionProcessingConfirm)
        }
    }
}

extension NavigationPlaceNames {
    /// The Mac's names. An engine's is the one its row in Settings › Engines has, this computer's
    /// (`MacSessionActions.localEngineDisplayName`) and the remote ones' alike.
    @MainActor init(openPanels: MacOpenPanels, engines: MacEngines) {
        self.init(
            session: { id in
                openPanels.activeSession?.id == id ? openPanels.actions.title(id) : engines.remoteSessionName(of: id)
            },
            project: { id in openPanels.sidebar.projects.first(where: { $0.id == id })?.name },
            engine: { id in
                let local = openPanels.actions.localEngineDisplayName
                return id == MacEngines.localKey ? local
                    : engines.remoteRows(localName: local).first(where: { $0.id == id })?.name
            }
        )
    }
}

#Preview {
    ContentView()
}
