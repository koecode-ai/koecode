// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Main view for iPad with NavigationSplitView.
// Similar to the macOS interface but working as a remote client.

import os
import SwiftUI

struct iPadContentView: View {

    // MARK: - Environment

    @Environment(HostConnection.self) private var host
    @Environment(iOSServices.self) private var services
    @Environment(AppState.self) private var appState
    @Environment(ActionDispatcher.self) private var actionDispatcher
    @Environment(VoiceServicesContainer.self) private var voiceManager
    @Environment(SharedTTSService.self) private var ttsService
    @Environment(ChatEventHandler.self) private var chatEventHandler
    @Environment(MacRegistry.self) private var macRegistry
    @Environment(LiveVideoSourceManager.self) private var liveVideoSourceManager

    // MARK: - State

    /// Where you are: the app's one navigation stack (`AppNavigation`), which iOS's ContentView holds.
    @Environment(\.appNavigation) private var navigation
    /// The on-screen keyboard is up: a tap on the conversation puts it down.
    @State private var isKeyboardVisible = false
    /// The split view's columns: the system's choice, except in the demo scenes that hide the
    /// sidebar so the session's panels fit side by side in portrait.
    @State private var columnVisibility: NavigationSplitViewVisibility = {
        #if DEBUG
        if ScreenshotDemo.homeWithoutKoe { return .detailOnly }
        return ScreenshotDemo.work != nil || ScreenshotDemo.scene == .accountMenu || ScreenshotDemo.scene == .settings || ScreenshotDemo.scene == .home ? .all : ScreenshotDemo.hidesSidebar ? .detailOnly : .automatic
        #else
        return .automatic
        #endif
    }()
    @State private var selectedProjectId: UUID? = {
        #if DEBUG
        ScreenshotDemo.initialProjectId
        #else
        nil
        #endif
    }()
    /// Project tab to show once a session that is not on screen yet becomes
    /// the active one.
    @State private var pendingSessionTab: PendingSessionTab?
    /// The size the session's panels are drawn in, which says whether a panel can split
    /// (`SessionPanels`).
    @State private var panelsSize: CGSize = .zero
    /// Grows with each panel shortcut: the focused panel's view then takes the keyboard.
    @State private var panelKeyboardRequests = 0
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
    @State private var serverHost: String = ""

    @State private var showFSMDebug = false

    /// The project of the title's «Nueva sesión», while its sheet is open.
    @State private var newSessionProjectId: UUID?
    /// The stopped session whose agent terminal the user switched to:
    /// `HostConnection.openAgentTerminal` is starting it, so its terminal shows before it runs.
    @State private var sessionStartedForTerminal: UUID?
    /// A link's preview in a sheet (`AppState.pendingLinkPreview`).
    @State private var linkPreview: AppState.WebViewRequest?
    /// The usage view, for «/usage» typed in the chat.
    @State private var isUsagePresented: Bool = {
        #if DEBUG
        ScreenshotDemo.showsUsage
        #else
        false
        #endif
    }()

    // MARK: - Computed Properties

    /// The focused panel's tab, from the session's saved layout; setting one shows it as a tap on
    /// the tab bar does (`SessionPanelAction.show`).
    private var selectedSessionTab: SessionTab {
        get { drawnPanels.focusedTab }
        nonmutating set { perform(.show(newValue)) }
    }

    /// The open session's panels as they are drawn: its saved layout without the tabs it leaves.
    private var drawnPanels: PanelLayout {
        guard let id = appState.activeSessionId else { return .agentAlone }
        return services.panelLayouts.drawn(id, hiding: tabsToLeave)
    }

    /// The open session's panels as its tab bar's menu and the shortcuts see them.
    private var sessionPanels: SessionPanels {
        SessionPanels(layout: drawnPanels, hidden: hiddenTabs, size: panelsSize)
    }

    /// A gesture on the open session's panels, saved in its layout (`SessionPanelAction`).
    private func perform(_ action: SessionPanelAction, source: PanelActionSource = .automatic) {
        guard let id = appState.activeSessionId else { return }
        perform(action, on: id, source: source)
    }

    private func perform(_ action: SessionPanelAction, on session: UUID, source: PanelActionSource = .automatic) {
        services.panelLayouts.apply(action, to: session, hiding: tabsToLeave, source: source)
    }

    /// The screenshot scene that opens the status bar's usage popover.
    private static var showsUsageInitially: Bool {
        #if DEBUG
        ScreenshotDemo.showsUsagePopover
        #else
        false
        #endif
    }

    /// Per-session projection of the active session. `appState.activeSession`
    /// observes the whole `sessions` dictionary, so every update of any
    /// session re-evaluated the split view (sidebar, toolbar, status bar,
    /// voice bar); the projection only fires when a field of THIS session
    /// changes. Nothing in `body` may read `appState.sessions`,
    /// `sortedSessions` or `activeSession` directly.
    private var activeSession: ObservedSession? {
        appState.activeSessionId.map { appState.observedSession(for: $0) }
    }

    /// Project of the active session, for the status bar chips.
    private var activeProject: ProjectSummary? {
        guard let projectId = activeSession?.projectId else { return nil }
        return appState.projects.first { $0.id == projectId }
    }

    /// The project bar's way into the project: its main session, on `tab`.
    /// From another session the tab waits until the main one is on screen.
    private func openMainSession(of project: ProjectSummary, on tab: SessionTab) {
        guard let mainId = project.mainSessionId, appState.sessions[mainId] != nil else { return }
        if appState.activeSessionId == mainId {
            navigation.stack.select(.session(mainId))
            perform(.show(tab))
        } else {
            pendingSessionTab = PendingSessionTab(sessionId: mainId, tab: tab)
            openSession(mainId)
        }
    }

    private func toggleProcessesDock(on processId: UUID) {
        if processesDockOpen, processesDockSelection == processId {
            processesDockOpen = false
        } else {
            processesDockSelection = processId
            processesDockOpen = true
        }
    }

    private var deviceConnectionState: DeviceConnectionState {
        let engine = sessionHost
        let state = engine.presentation.liveState
        let name = services.engineName(engine.engineId)
        let status = engine.presentation.notice?.reason == nil ? state.text : L10n.engineOffline
        return .engine(name: name, status: status, color: state.color, attempting: state.isAttempting)
    }

    private var currentSessionTitleData: SessionTitleData? {
        guard let session = activeSession else { return nil }
        // `name` is read before the `hasSnapshot` check on purpose: the flag
        // is not observed, the name is, and both land in the same sync, so
        // the title refreshes when a session selected ahead of its snapshot
        // (MCP open_session) finally arrives.
        let name = session.name
        guard session.hasSnapshot else { return nil }
        return titleData(id: session.id, name: name, projectId: session.projectId, isKoe: session.isOrchestrator,
                         hasKoeFootprint: session.hasKoeFootprint)
    }

    private func titleData(id: UUID, name: String, projectId: UUID?, isKoe: Bool,
                           hasKoeFootprint: Bool) -> SessionTitleData {
        let project = projectId.flatMap { projectId in
            appState.projects.first { $0.id == projectId }
        }
        return SessionTitleData(
            id: id,
            name: name,
            projectId: project?.id,
            projectName: project?.name,
            projectIconName: project?.icon,
            projectColorHex: projectColorHex(for: project?.color),
            projectCustomIconData: project?.customIconData,
            isKoe: isKoe,
            hasKoeFootprint: hasKoeFootprint
        )
    }

    private func projectColorHex(for colorName: String?) -> String? {
        guard let name = colorName else { return nil }
        switch name {
        case "blue": return "#007AFF"
        case "purple": return "#AF52DE"
        case "pink": return "#FF2D55"
        case "red": return "#FF3B30"
        case "orange": return "#FF9500"
        case "yellow": return "#FFCC00"
        case "green": return "#34C759"
        case "teal": return "#5AC8FA"
        case "gray": return "#8E8E93"
        default: return "#007AFF"
        }
    }

    private var navigationTitle: String {
        if navigation.stack.isInSettings {
            return L10n.settings
        }
        if let session = activeSession, session.hasSnapshot {
            return session.name
        }
        return L10n.appName
    }

    // MARK: - Body

    var body: some View {
        mainContentView
    }

    // MARK: - Main Content

    @ViewBuilder
    private var mainContentView: some View {
        NavigationSplitView(columnVisibility: $columnVisibility) {
            // Sidebar
            iPadSidebarView(
                selectedProjectId: $selectedProjectId,
                deviceConnectionState: deviceConnectionState,
                openSession: openSession
            )
            .navigationSplitViewColumnWidth(min: 240, ideal: 280, max: 360)
        } detail: {
            NavigationStack {
                detailView
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        toolbarContent
                    }
            }
            // Only the container region (the home indicator), on every tab: the system lifts the
            // session's foot above the on-screen keyboard and the panels share what is left over
            // it, a terminal as any other.
            .ignoresSafeArea(.container, edges: .bottom)
        }
        // The guide, over the window: every way into it opens this one sheet.
        .guideSheet()
        .sheet(isPresented: Binding(get: { newSessionProjectId != nil },
                                    set: { if !$0 { newSessionProjectId = nil } })) {
            if let projectId = newSessionProjectId {
                NewSessionSheet(host: connection(forProject: projectId), initialProjectId: projectId,
                                onCreated: openSession)
            }
        }
        .sheet(isPresented: $isUsagePresented) {
            UsageScreen(session: activeSession, engine: sessionHost)
        }
        // A link to a page of the engine's computer (`EngineLinkOpener`): its own preview over
        // the session, which leaves the session's web panel and the engine's web view alone.
        .onChange(of: appState.pendingLinkPreview?.id) { _, _ in
            guard let request = appState.pendingLinkPreview else { return }
            appState.pendingLinkPreview = nil
            linkPreview = request
        }
        .sheet(item: $linkPreview) { request in
            let engine = request.engineId.flatMap { services.activeHost.connections[$0] } ?? sessionHost
            // Registered for no session: the agent's web view tools act on the session's panel.
            WebPreviewScreen(url: request.url, sessionId: nil, engine: engine, preview: SessionWebPreview(engine: engine))
                .presentationSizing(.page)
        }
        // «Abrir en Archivos» of the chat: the session's Files panel, as a tap on its tab does;
        // its explorer opens the file the action left pending.
        .environment(\.showSessionFiles, ShowSessionFiles { sessionId in perform(.show(.files), on: sessionId) })
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
            isKeyboardVisible = true
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
            isKeyboardVisible = false
        }
        // A project of another engine: its page acts on that engine.
        .onChange(of: selectedProjectId) { _, projectId in
            if let projectId { services.activeHost.focus(projectOf: projectId) }
        }
        .onChange(of: processesDockOpen) { _, isOpen in
            if !isOpen { emptyProcessesDockProjectId = nil }
        }
        .onChange(of: appState.forcedTerminalClose) { _, event in
            guard let event = event,
                  let selectedId = appState.activeSessionId,
                  event.sessionId == selectedId else { return }

            withAnimation(.easeInOut(duration: 0.2)) {
                if event.slot == .agent {
                    // Its terminal closed: the session shows its chat until it runs again.
                    sessionStartedForTerminal = nil
                } else if event.slot == .shell && selectedSessionTab == .shell {
                    selectedSessionTab = .agent
                }
            }
        }
        .onChange(of: appState.runningSessionIds) { _, running in
            if let id = sessionStartedForTerminal, running.contains(id) { sessionStartedForTerminal = nil }
        }
        .onAppear {
            navigation.stack.rebase(session: appState.activeSessionId)
            // The session on screen when the view appears: its page is placed only the first time
            // it shows since the app started (`WebPageArrivals`), not each time the view is built.
            if let id = appState.activeSessionId { placePageIfDue(showing: id) }
        }
        .onChange(of: activeSessionPage) { before, now in
            // The page went (closed from another device, or cleared by the engine before the
            // agent's next page): out of the session's layout too, and the next one is placed as a
            // new page (`WebPageArrivals.pageWent`).
            guard before.hasPage, !now.hasPage, before.session == now.session, let id = now.session else { return }
            appState.webPageArrivals.pageWent(id)
            perform(.closeWebPage, on: id)
        }
        .onChange(of: activeSession?.webViewURL) { _, newURL in
            guard newURL != nil else { return }
            // A page reaching the session on screen (at launch, the engine's state after the
            // view) is placed only as `WebPageArrivals` says: switching session changes this
            // value too, and coming back to a session must not move its panels.
            if let id = appState.activeSessionId { placePageIfDue(showing: id) }
        }
        .onChange(of: appState.pendingWebView?.id) { _, newId in
            // The agent's request (`open_webview`, a new id each time, also for the same URL):
            // placed now for the session on screen, or when its session next shows.
            guard newId != nil, let request = appState.pendingWebView,
                  let sessionId = request.sessionId ?? appState.activeSessionId else { return }
            if appState.webPageArrivals.agentAsked(for: sessionId, onScreen: appState.activeSessionId,
                                                   hasPage: appState.sessions[sessionId]?.webViewURL != nil) {
                applyWebviewPresentation(forSession: sessionId)
            }
        }
        // The agent's `open_file`: its session on screen with its Files panel, whose explorer
        // opens the file the request left pending, as «Abrir en Archivos» of the chat.
        .onChange(of: appState.pendingFiles?.id) { _, _ in
            guard let request = appState.pendingFiles else { return }
            appState.pendingFiles = nil
            if appState.activeSessionId != request.sessionId || navigation.stack.isInSettings {
                openSession(request.sessionId)
            }
            perform(.show(.files), on: request.sessionId)
        }
        .task(id: appState.activeSessionId) {
            guard let id = appState.activeSessionId else { return }
            await sessionHost.gitDiffs.lookUpRepository(for: id)
        }
        // Opening the session that is already on screen (from a notification, by an agent): Settings
        // gives way to it too.
        .onChange(of: services.activeHost.sessionsOpened) { _, _ in
            navigation.stack.follow(session: appState.activeSessionId)
        }
        .onChange(of: appState.activeSessionId) { _, newId in
            // Whoever changed it (a new session, a notification, the engine, closing it).
            navigation.stack.follow(session: newId)
            // Each session shows its own panels, as it left them.
            if let pending = pendingSessionTab, pending.sessionId == newId {
                pendingSessionTab = nil
                selectedSessionTab = pending.tab
            }
            // Its page only when its agent asked for it while another session was on screen,
            // or the first time it shows since the app started: coming back to a session keeps
            // the tab the user was on (`WebPageArrivals`).
            if let newId { placePageIfDue(showing: newId) }
        }
    }

    // MARK: - Detail View

    @ViewBuilder
    private var detailView: some View {
        if navigation.stack.isInSettings {
            // Settings
            iPadSettingsDetailView(page: navigation.stack.top ?? .section(.general))
                .environment(\.settingsInIsland, true)
        } else if appState.activeSessionId != nil {
            sessionView
                .environment(sessionHost)
                .focusedSceneValue(\.sessionPanels, SessionPanelsTarget(panels: sessionPanels) { action in
                    perform(action, source: .shortcut)
                    if HardwareKeyboard.shared.isConnected,
                       let request = services.panelLayouts.keyboardRequest,
                       !request.tab.hasPanelKeyboardTarget {
                        panelKeyboardRequests += 1
                    }
                })
        } else {
            // Empty state
            emptyStateView
        }
    }

    @ViewBuilder
    private var sessionView: some View {
        VStack(spacing: 0) {
            Divider()

            HStack(spacing: 0) {
                SharedSessionTabBar(
                    selectedTab: Binding(
                        get: { selectedSessionTab },
                        set: { tab in perform(.show(tab), source: .user) }
                    ),
                    secondaryTabs: drawnPanels.otherPanelTabs,
                    hiddenTabs: hiddenTabs,
                    badgeCounts: planBadge,
                    panels: sessionPanels,
                    onPanelAction: { action in perform(action, source: .user) },
                    onDebugTapped: { showFSMDebug.toggle() },
                    isDebugActive: showFSMDebug
                )
                .followsPlans(of: activeProject?.id) { connection(forProject: $0).projectData }

                Divider()

                // The session's panels: a tab dragged from the bar drops on any panel's edges or
                // centre, as on the Mac.
                sessionTabContent
                    .frame(maxWidth: .infinity, maxHeight: .infinity)

                if showFSMDebug {
                    Divider()
                    DebugPanelView(
                        voiceAdapter: actionDispatcher.voiceFSMAdapter,
                        sessionId: activeSession?.id,
                        audioController: voiceManager.audioCapture.routeController,
                        onClose: { showFSMDebug = false }
                    )
                    .transition(.move(edge: .trailing))
                }
            }
            .animation(.easeInOut(duration: 0.2), value: showFSMDebug)

            // The foot: the project bar, then the chat bar at the very bottom. What is said floats
            // over both while another tab is on screen.
            VStack(spacing: 0) {
                if let sessionId = appState.activeSessionId, let project = activeProject {
                    if processesDockOpen, !project.processes.isEmpty || emptyProcessesDockProjectId == project.id {
                        RemoteProjectProcessesView(
                            project: project,
                            selection: $processesDockSelection,
                            isExpanded: $processesDockOpen,
                            height: $processesDockHeight
                        )
                        .environment(connection(forProject: project.id))
                    }
                    Divider()
                    ProjectBarView(
                        sessionId: sessionId,
                        name: project.name,
                        icon: ProjectIconView(project: project, size: 13),
                        plans: project.openPlans,
                        processes: project.processes,
                        onOpenProject: { openMainSession(of: project, on: .agent) },
                        onOpenPlan: { number in
                            if let number {
                                connection(forProject: project.id).projectData.planSelection.request(number: number, in: project.id)
                            }
                            perform(.show(.plan))
                        },
                        onOpenProcess: { toggleProcessesDock(on: $0) },
                        onAddProcess: {
                            emptyProcessesDockProjectId = project.id
                            processesDockSelection = nil
                            processesDockOpen = true
                        },
                        onToggleProcess: { processId in
                            guard let process = project.processes.first(where: { $0.id == processId }) else { return }
                            let actions = connection(forProject: project.id).projectData.processActions(projectId: project.id) { _ in }
                            if process.state.isAlive { actions.stop(processId) } else { actions.start(processId) }
                        },
                        shownProcessId: processesDockOpen ? processesDockSelection : nil,
                        isEnabled: connection(forProject: project.id).isConnected
                    )
                    .padding(.trailing, 32) // Room for the iPadOS resize handle
                }

                // The session's chat bar at the very bottom, on every tab: the
                // field, to write to the agent from any tab, except over the agent's terminal, which has
                // its own input: then only the stop and voice.
                Divider()
                ChatBar(content: detailShowsAgentTerminal ? .voiceOnly : .field, appState: appState,
                        session: activeSession,
                        drafts: services.chatDrafts, isConnected: sessionHost.presentation.liveState.isConnected,
                        actions: inputActions.chatBarActions,
                        // On the foot's opaque background, as on the Mac: the field's surface.
                        floats: false)
                    // The whole width, as the project bar above it: room on the right for the
                    // window's resize handle in the bottom right corner (32 with the bar's own).
                    .padding(.trailing, 20)
                    // At the screen's bottom edge: the first swipe up from it is the app's, and iPadOS
                    // needs a second one to go home («Where it shows»). On the bar, not on the window's
                    // root, so it adds to the edges SwiftUI defers by itself instead of replacing them.
                    .defersSystemGestures(on: .bottom)
                    .overlay(alignment: liveVideoSourceManager.bubbleSize.alignment) {
                        // The live video's preview, a level above the tabs:
                        // shown as soon as a source is chosen, lifted by hand over the iPad's content.
                        if FeatureFlags.liveVideoSourceEnabled && liveVideoSourceManager.activeKind != nil {
                            LiveVideoSourceBubble(manager: liveVideoSourceManager)
                                .offset(y: -(liveVideoSourceManager.bubbleSize.size(forScreen: UIScreen.ofApp?.bounds ?? .zero).height + 20))
                        }
                    }
            }
            .floatingLiveTranscript(!detailShowsChat && appState.showsLiveTranscript, inset: 32)
        }
        .background(Color(.secondarySystemBackground))
    }

    /// The session's panels, drawn from its saved layout as on the Mac (`PanelTreeView`).
    private var sessionTabContent: some View {
        let layout = drawnPanels
        let request = services.panelLayouts.keyboardRequest
        return PanelTreeView(layout: layout, onResize: { split, sizes in
            guard let id = appState.activeSessionId else { return }
            services.panelLayouts.resize(id, split: split, to: sizes, hiding: tabsToLeave)
        }, onFocus: { leaf in
            perform(.focus(leaf))
        }, keyboardRequest: panelKeyboardRequests, onDrop: { tab, target in
            perform(.drop(tab, on: target), source: .user)
        }) { leaf in
            tabBody(leaf.active)
                .environment(\.panelKeyboardRequest,
                             request?.session == appState.activeSessionId && request?.tab == leaf.active
                                 && leaf.id == layout.focus ? request : nil)
        }
        .onGeometryChange(for: CGSize.self, of: \.size) { panelsSize = $0 }
    }

    // A detached panel closes from its tab's context menu, as on the Mac.
    @ViewBuilder
    private func tabBody(_ tab: SessionTab) -> some View {
        switch tab {
        case .agent:
            VStack(spacing: 0) {
                // No «View full usage»: Claude Code's /usage is a panel of its terminal, which the
                // chat cannot show; the bar's detail is the iPad's whole usage view, every agent's
                // subscription and the session's tokens, as the iPhone's usage screen.
                SharedStatusBarView(appState: appState, observedSession: activeSession,
                                    subscriptionUsage: sessionHost.subscriptionUsage,
                                    usageDetail: { [activeSession, sessionHost] in
                                        AnyView(UsagePopover(session: activeSession, engine: sessionHost))
                                    },
                                    showsUsageInitially: Self.showsUsageInitially)
                    .frame(height: PanelHeaderMetrics.height)
                    .background(Color(.secondarySystemBackground).opacity(0.8))
                Divider()
                if isDecidingAgentView {
                    AgentViewOpeningView()
                } else if showsAgentTerminal {
                    agentTerminalView
                        .transition(.opacity)
                } else {
                    chatView
                        .transition(.opacity)
                }
            }

        case .shell:
            shellPlaceholder

        case .tasks:
            tasksPanel

        case .git:
            // The Mac's view on a data source that asks the engine. It needs `fullPath`, the
            // real absolute path on the engine's computer.
            if let snapshot = activeSession, !snapshot.fullPath.isEmpty {
                RemoteGitPanel(
                    sessionId: snapshot.id,
                    workingDirectory: URL(enginePath: snapshot.fullPath, isDirectory: true),
                    dataSource: sessionHost.gitDiffs.dataSource(for: snapshot.id)
                )
                .id(snapshot.id)
            } else {
                gitUnavailableView
            }

        case .files:
            // The Mac's view on a data source that asks the engine. It needs `fullPath`:
            // `path` comes shortened with ~ and cannot be used in requests.
            if let snapshot = activeSession, !snapshot.fullPath.isEmpty {
                FileExplorerView(
                    sessionId: snapshot.id,
                    workingDirectory: URL(enginePath: snapshot.fullPath, isDirectory: true),
                    dataSource: filesDataSource(for: snapshot.id)
                )
                .id(snapshot.id)
            } else {
                // No absolute path yet (the session list has not arrived).
                VStack(spacing: 16) {
                    Image(systemName: "folder.badge.questionmark")
                        .font(.system(size: 48))
                        .foregroundColor(.secondary)
                    Text(L10n.filesUnavailable)
                        .font(.caption)
                        .foregroundStyle(.tertiary)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 32)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }

        case .web:
            if let snapshot = activeSession,
               let url = snapshot.webViewURL {
                // Closing it is the island's («Cerrar la página», `closeWebPage`).
                // The engine keeps the agent's URL, which loads as it is: the engine's port
                // mirror serves its localhost on this device.
                let preview = snapshot.preview(on: sessionHost)
                iPadWebPreviewView(
                    url: sessionHost.deviceEffects.loadedURL(url),
                    title: snapshot.webViewTitle,
                    sessionId: snapshot.id,
                    engine: sessionHost, preview: preview
                )
                .id(ObjectIdentifier(preview))
            } else {
                EmptyView()
            }

        case .knowledge:
            RemoteGlobalKnowledgeView(state: knowledgeBrowserState(.global))
                .background(Color(.secondarySystemBackground))

        case .plan, .sessions, .context, .mcp:
            if let project = activeProject {
                ProjectTabView(
                    projectId: project.id,
                    tab: tab,
                    appState: appState,
                    onOpenSession: { openSession($0) },
                    onSaveContext: { context in
                        connection(forProject: project.id).setProjectContext(context, for: project.id)
                    },
                    canSaveContext: connection(forProject: project.id).isConnected,
                    contextDraft: Binding(
                        get: { projectContextDrafts[project.id] ?? ProjectContextDraft() },
                        set: { projectContextDrafts[project.id] = $0 }
                    ),
                    knowledgeState: knowledgeBrowserState(.project(project.id))
                )
                // Its plan, board and knowledge read the project's engine, not the focused one.
                .environment(connection(forProject: project.id).projectData)
                .background(Color(.secondarySystemBackground))
            }
        }
    }


    /// A session shows: its page is placed if `WebPageArrivals` says it is due.
    private func placePageIfDue(showing id: UUID) {
        if appState.webPageArrivals.shows(id, hasPage: appState.sessions[id]?.webViewURL != nil) {
            applyWebviewPresentation(forSession: id)
        }
    }

    /// Shows the session's page where the shared rule puts it (`PanelLayout.placeWebPage`), then
    /// drops the agent's request so that it is not applied again.
    private func applyWebviewPresentation(forSession id: UUID) {
        let mode = appState.sessions[id]?.webViewPresentation
        perform(.placeWebPage(presentation: mode), on: id)
        if mode != nil {
            appState.updateSession(id) { $0.webViewPresentation = nil }
        }
    }

    private func knowledgeBrowserState(_ scope: KnowledgeScope) -> Binding<KnowledgeBrowserState> {
        Binding(
            get: { knowledgeBrowserStates[scope] ?? KnowledgeBrowserState() },
            set: { knowledgeBrowserStates[scope] = $0 }
        )
    }

    /// The open session's tabs, by the rule every app shares (`SessionTabRules`).
    private var sessionTabRules: SessionTabRules {
        // Memoised rows: reading `sessions` here would redraw the split view on every event.
        let isKoe = appState.activeSessionId != nil && appState.sessionListRows.orchestrator?.id == appState.activeSessionId
        return SessionTabRules(
            hasProject: activeProject != nil,
            isKoe: isKoe,
            hasGitRepository: appState.activeSessionId.flatMap { sessionHost.gitDiffs.hasRepository[$0] },
            hasWebPage: activeSession?.webViewURL != nil
        )
    }

    private var hiddenTabs: Set<SessionTab> {
        sessionTabRules.hidden
    }

    /// The number on the Plan tab: what waits for the person in the project's plans.
    private var planBadge: [SessionTab: Int] {
        activeProject.map { [.plan: connection(forProject: $0.id).projectData.planStopsForPerson(inProject: $0.id)] } ?? [:]
    }

    /// The session on screen, and whether it has a page an agent opened.
    private var activeSessionPage: SessionPage {
        SessionPage(session: appState.activeSessionId, hasPage: activeSession?.webViewURL != nil)
    }

    /// The tabs the panels leave: Git only once the engine said the folder has no repository, so
    /// a session on the Git tab keeps it while the engine answers.
    private var tabsToLeave: Set<SessionTab> {
        var rules = sessionTabRules
        if rules.hasGitRepository == nil { rules.hasGitRepository = true }
        return rules.hidden
    }

    /// The connection of the engine a session lives in. The focused engine (`host`) follows the
    /// project chosen in the sidebar, which may be another engine's while this session stays
    /// open in the detail: its chat, Git, files, terminals and web act on its own engine.
    private func connection(forSession sessionId: UUID) -> HostConnection {
        services.activeHost.connection(forSession: sessionId) ?? host
    }

    /// The connection of the engine a project lives in: the open session's project stays on its
    /// engine while the sidebar focuses another one.
    private func connection(forProject projectId: UUID) -> HostConnection {
        services.activeHost.connection(forProject: projectId) ?? sessionHost
    }

    /// The connection of the open session's engine.
    private var sessionHost: HostConnection {
        appState.activeSessionId.map(connection(forSession:)) ?? host
    }

    /// The files of a session's Archivos tab: its engine's, or the made-up ones of a capture.
    private func filesDataSource(for sessionId: UUID) -> FileExplorerDataSource {
        #if DEBUG
        if let demo = ScreenshotDemo.filesDataSource { return demo }
        #endif
        return sessionHost.fileExplorers.dataSource(for: sessionId)
    }

    /// Whether the agent's chat is on screen in the session's panels: what is said in voice mode
    /// shows there, and floats over the session's foot otherwise.
    private var detailShowsChat: Bool {
        let shown = drawnPanels.shownTabs
        return shown.contains(.agent) && !showsAgentTerminal
    }

    /// Whether the agent's terminal is on screen in the session's panels: the chat bar has no field
    /// then, since the terminal has its own input.
    private var detailShowsAgentTerminal: Bool {
        let shown = drawnPanels.shownTabs
        return shown.contains(.agent) && showsAgentTerminal
    }

    /// The agent's terminal shows when it is this device's (`ObservedSession.agentTerminalIsHere`)
    /// and the session runs, or is starting because the user pressed Terminal on it: a stopped
    /// session shows its chat.
    private var showsAgentTerminal: Bool {
        guard let id = appState.activeSessionId else { return false }
        guard !appState.observedSession(for: id).showsChat else { return false }
        return appState.runningSessionIds.contains(id) || sessionStartedForTerminal == id
    }

    /// The engine has not said yet whether the session just opened shows its terminal here
    /// (`ObservedSession.isDecidingView`); a stopped one shows its chat whatever it says.
    private var isDecidingAgentView: Bool {
        guard let id = appState.activeSessionId else { return false }
        return appState.observedSession(for: id).isDecidingView && appState.runningSessionIds.contains(id)
    }

    /// The user's Chat/Terminal button, after the session shows the choice: the terminal comes to
    /// this device (and a stopped session starts, the one action that does), or lets it go.
    private func sendAgentTerminalChoice(_ terminal: Bool, sessionId id: UUID) {
        let engine = connection(forSession: id)
        guard terminal else {
            sessionStartedForTerminal = nil
            engine.terminals.letGo(sessionId: id, slot: .agent)
            return
        }
        engine.terminals.take(sessionId: id, slot: .agent)
        if !appState.runningSessionIds.contains(id) {
            sessionStartedForTerminal = id
            sessionHost.openAgentTerminal(id)
        }
    }

    /// What the islands after the title act on: the session shown, on its own engine.
    private func islandActions(for session: ObservedSession) -> SessionIslandActions {
        let id = session.id
        let engine = connection(forSession: id)
        let drawn = id == appState.activeSessionId ? drawnPanels : .agentAlone
        return SessionIslandActions(
            observed: session,
            island: PanelIsland(drawn, in: panelsSize == .zero ? nil : panelsSize),
            onClear: {
                engine.clearSession(id)
                chatEventHandler.clearMessages(sessionId: id)
            },
            sendAgentTerminalChoice: { sendAgentTerminalChoice($0, sessionId: id) },
            onCloseTerminal: {
                services.panelLayouts.closeTerminal(of: id, hiding: tabsToLeave) {
                    // The shell's PTY closes on its engine; the local subscription goes by its
                    // count, as every consumer's does (the shell's view still holds one).
                    engine.terminals.close(sessionId: id, slot: .shell)
                    engine.terminals.release(sessionId: id, slot: .shell)
                }
            },
            onCloseWebPage: { closeWebPage(of: id, on: engine) },
            onClosePanel: { perform(.closeFocusedPanel, on: id, source: .user) },
            isEnabled: engine.isConnected
        )
    }

    /// The island's «Cerrar la página»: the page goes on every device, and out of the layout.
    private func closeWebPage(of id: UUID, on engine: HostConnection) {
        services.panelLayouts.closeWebPage(of: id, hiding: tabsToLeave) {
            appState.updateSession(id) { snap in
                snap.webViewURL = nil
                snap.webViewTitle = nil
            }
            // To the engine, which tells the other devices.
            engine.closeWebView(sessionId: id)
        }
    }

    @ViewBuilder
    private var agentTerminalView: some View {
        remoteTerminalContent(slot: .agent)
    }

    @ViewBuilder
    private var shellPlaceholder: some View {
        remoteTerminalContent(slot: .shell)
    }

    @ViewBuilder
    private func remoteTerminalContent(slot: TerminalSlot) -> some View {
        if let sessionId = appState.activeSessionId {
            RemoteTerminalView(sessionId: sessionId, slot: slot)
                .environment(sessionHost)
                .id(sessionId)
        } else {
            VStack(spacing: 16) {
                Image(systemName: "apple.terminal")
                    .font(.system(size: 48))
                    .foregroundColor(.secondary)

                Text(L10n.agentTerminal)
                    .font(.title3)
                    .foregroundColor(.secondary)

                Text(L10n.selectSession)
                    .font(.caption)
                    .foregroundStyle(.tertiary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// The session's task board, the same one as the Mac's tab, on a remote
    /// store kept in sync with the engine.
    @ViewBuilder
    private var tasksPanel: some View {
        if let sessionId = appState.activeSessionId {
            SessionTaskBoardView(sessionId: sessionId)
                .id(sessionId)
        } else {
            VStack(spacing: 16) {
                Image(systemName: "checklist")
                    .font(.system(size: 48))
                    .foregroundColor(.secondary)
                Text(L10n.tasks)
                    .font(.title3)
                    .foregroundColor(.secondary)
                Text(L10n.selectSession)
                    .font(.caption)
                    .foregroundStyle(.tertiary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// Shown while the session has no `fullPath` yet (the session list has not arrived).
    private var gitUnavailableView: some View {
        VStack(spacing: 16) {
            Image(systemName: "arrow.triangle.branch")
                .font(.system(size: 48))
                .foregroundColor(.secondary)

            Text(L10n.gitUnavailable)
                .font(.caption)
                .foregroundStyle(.tertiary)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 24)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    @ViewBuilder
    private var chatView: some View {
        if let sessionId = appState.activeSessionId {
            SessionChatWrapper(
                sessionId: sessionId,
                appState: appState,
                host: sessionHost,
                voiceManager: voiceManager,
                actionDispatcher: actionDispatcher,
                drafts: services.chatDrafts,
                isKeyboardVisible: isKeyboardVisible,
                actions: inputActions,
                showsBar: false,
                onViewTerminal: {
                    islandActions(for: appState.observedSession(for: sessionId)).chooseAgentTerminal(true)
                }
            )
        }
    }

    @ViewBuilder
    private var emptyStateView: some View {
        let placeholder = NoSessionPlaceholder.resolve(
            engines: services.activeHost.listsStates,
            hasSessions: appState.hasSessionsBesideKoe || !appState.projects.isEmpty
        )
        Group {
            switch placeholder {
            case .home where appState.isLoadingSessions, .loading:
                ProgressView()
            case .unreachable:
                EngineUnreachablePlaceholder(connection: services.activeHost.unreachableConnection ?? host)
            case .pickSession:
                ContentUnavailableView(L10n.selectSession, systemImage: "sidebar.left")
            case .home:
                MobileEmptySessions()
                    .safeAreaInset(edge: .bottom) {
                        if columnVisibility != .all {
                            MobileKoeBand(host: host, openSession: openSession)
                                .frame(maxWidth: 480).padding(.bottom, 20)
                        }
                    }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(.secondarySystemBackground))
    }

    // MARK: - Toolbar

    @ToolbarContentBuilder
    private var toolbarContent: some ToolbarContent {
        // The session's islands in the centre, as the Mac's: its title, then the view and clear
        // context in one capsule. Elsewhere, the page's plain title.
        ToolbarItem(placement: .principal) {
            HStack(spacing: 6) {
                // Debug capture of the state machines' transitions is on.
                if appState.fsmDebugCaptureEnabled {
                    Image(systemName: "ladybug.fill")
                        .font(.system(size: 11))
                        .foregroundStyle(.orange)
                }
                if let titleData = currentSessionTitleData, let session = activeSession, !navigation.stack.isInSettings {
                    SessionIslands(actions: islandActions(for: session)) {
                        IPadSessionTitleMenu(title: titleData, session: session,
                                             host: connection(forSession: session.id)) { projectId in
                            newSessionProjectId = projectId
                        }
                    }
                } else if navigation.stack.isInSettings {
                    SettingsIslandView(navigation: navigation, names: placeNames)
                } else {
                    Text(navigationTitle)
                        .fontWeight(.medium)
                }
            }
        }
        // The islands draw their own glass; the bar's shared one would hold them in one capsule.
        .sharedBackgroundVisibility(.hidden)

        ToolbarItemGroup(placement: .navigationBarTrailing) {
            if navigation.stack.isInSettings {
                Button {
                    GuideNavigation.shared.open()
                } label: {
                    Image(systemName: "book")
                }
                .accessibilityLabel(L10n.guideOpen)
                // Leaving Settings is its island's back button (and Esc).
            }
            // On a session, the focused panel's actions are the island's («Cerrar terminal» among
            // them); closing the session is in its title's menu, as on the Mac.
        }
    }

    /// The places of the stack by name, for Settings' island: the session and an engine.
    private var placeNames: NavigationPlaceNames {
        let appState = appState
        let macRegistry = macRegistry
        return NavigationPlaceNames(
            session: { id in appState.sessions[id]?.name },
            engine: { id in macRegistry.macs.first(where: { $0.id == id })?.name }
        )
    }

    // MARK: - Actions

    /// Tapping any session, in the sidebar or on the project page, brings the
    /// detail back to the session view, even if it was already the active one.
    private func openSession(_ sessionId: UUID) {
        connection(forSession: sessionId).selectSession(sessionId)
        navigation.stack.select(.session(sessionId))
    }

    /// The iPad has no Live Activity and no reconnection tone.
    private var inputActions: SessionInputActions {
        SessionInputActions(
            host: sessionHost,
            appState: appState,
            actionDispatcher: actionDispatcher,
            showUsage: { isUsagePresented = true }
        )
    }
}

// MARK: - iPad Settings Detail View

/// The page on top of the window's stack. Each one is drawn in the detail itself, under the one
/// bar that has Settings' island, and not pushed on its `NavigationStack`: a pushed page brings its
/// own bar, without the island.
private struct iPadSettingsDetailView: View {
    let page: SettingsRoute
    @Environment(SharedTTSService.self) var ttsService

    var body: some View {
        switch page {
        case .section(let category):
            SettingsCategoryView(category: category)
        case .engine(let id):
            MacDetailView(macId: id)
                .pushedScreen()
                // Another engine's page starts with its own addresses.
                .id(id)
        case .licenses:
            LicensesView()
        case .license(let id):
            if let notice = ThirdPartyNotices.bundled().first(where: { $0.id == id }) {
                LicenseDetailView(notice: notice)
            }
        case .root:
            EmptyView() // The phone's list of sections.
        }
    }
}

// MARK: - iOS Help Settings View

struct iOSHelpSettingsView: View {
    @Environment(\.settingsInIsland) private var inIsland

    var body: some View {
        Form {
            Section {
                SettingsVersionRow()
            } header: {
                Label("KoeCode", systemImage: "info.circle")
            }
            Section {
                if inIsland {
                    Button(L10n.guideOpen) { GuideNavigation.shared.open() }
                    Button(L10n.whatsNewMenu) { GuideNavigation.shared.open(.whatsNew) }
                } else {
                    NavigationLink(L10n.guideOpen) {
                        GuideIndexList()
                            .navigationTitle(L10n.guideTitle)
                            .navigationBarTitleDisplayMode(.inline)
                    }
                    NavigationLink(L10n.whatsNewMenu) {
                        GuidePageView(page: .whatsNew, guideLink: .push)
                    }
                }
                SettingsPageLink(route: .licenses) {
                    LicensesView()
                        .navigationTitle(L10n.settingsLicenses)
                        .navigationBarTitleDisplayMode(.inline)
                } label: {
                    Text(L10n.settingsLicenses)
                }
                PrivacyPolicyLink()
            } header: {
                Label(L10n.help, systemImage: "questionmark.circle")
            }

        }
        .formStyle(.grouped)
    }


}

// MARK: - Remote Git Panel

/// The Git viewer: asks the engine for the workspace's repositories, then shows the same
/// `GitDiffSplitView` as the Mac on the remote data source.
private struct RemoteGitPanel: View {
    @Environment(HostConnection.self) private var engine
    let sessionId: UUID
    let workingDirectory: URL
    let dataSource: EngineGitDiffDataSource

    /// `nil` while the request is in flight; maybe empty once answered or expired.
    @State private var repos: [WorkspaceRepo]?

    var body: some View {
        if let repos {
            if repos.isEmpty {
                unavailableView
            } else {
                GitDiffSplitView(
                    repositoryPath: repos.first?.root ?? workingDirectory,
                    dataSource: dataSource,
                    repositories: repos,
                    sessionCwd: workingDirectory,
                    sessionId: sessionId
                )
            }
        } else {
            VStack(spacing: 12) {
                ProgressView()
                Text(L10n.loading)
                    .font(.caption)
                    .foregroundColor(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .task(id: engine.isConnected) {
                guard engine.isConnected else { return }
                let result = await dataSource.repositories(workingDirectory: workingDirectory)
                if !Task.isCancelled, engine.isConnected { repos = result }
            }
        }
    }

    /// No Git repositories, or the engine did not answer in time.
    private var unavailableView: some View {
        VStack(spacing: 16) {
            Image(systemName: "arrow.triangle.branch")
                .font(.system(size: 48))
                .foregroundColor(.secondary)
            Text(L10n.gitNoRepository)
                .font(.caption)
                .foregroundStyle(.tertiary)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 24)
            Button(L10n.retry) {
                repos = nil
            }
            .disabled(!engine.isConnected)
            .font(.caption)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// The session on screen and whether it has a page, to tell its page going from another session
/// showing.
private struct SessionPage: Equatable {
    let session: UUID?
    let hasPage: Bool
}
