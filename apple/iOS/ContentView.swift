// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// iOS client for KoeCode: main view coordinator

import os
import SwiftUI
import UIKit
import Combine
import KoeWire

// MARK: - Main View

struct ContentView: View {

    // MARK: - Environment

    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    // MARK: - Environment Objects (injected by iOSApp)

    @Environment(HostConnection.self) private var host
    @Environment(AppState.self) private var appState
    @Environment(MacRegistry.self) private var macRegistry
    @Environment(\.scenePhase) private var updatePhase
    @Environment(iOSServices.self) private var services
    @Environment(ActionDispatcher.self) private var actionDispatcher
    @Environment(VoiceServicesContainer.self) private var voiceManager
    @Environment(LiveActivityManager.self) private var liveActivityManager
    @Environment(SharedTTSService.self) private var ttsService
    @Environment(ChatEventHandler.self) private var chatEventHandler
    @Environment(FeedbackSounds.self) private var feedbackSounds
    @Environment(LiveVideoSourceManager.self) private var liveVideoSourceManager

    /// A take being finished in the background (audio mix, video mux, export).
    /// Observed here, not in ChatView, so the notice outlives changes of tab and session.
    private var recordingProgress = SessionRecordingProgress.shared

    private var activeSession: SessionSnapshot? {
        appState.activeSession
    }

    private var visibleSession: UUID? {
        if isIPad {
            guard !navigation.stack.isInSettings, case .session(let id) = navigation.stack.base else { return nil }
            return id
        }
        return phonePath.isEmpty ? chatRootSessionId : nil
    }

    private var isVoiceModeActive: Bool {
        appState.isVoiceModeActive
    }

    private var isMutedState: Bool {
        appState.isMicMuted
    }

    /// The app's one navigation stack (`AppNavigation`): the iPad's Settings, in its window or over
    /// the connection screen. The iPhone pushes them on its own `NavigationPath` (`PhoneNavigation`).
    @State private var navigation: AppNavigationModel = {
        let model = AppNavigationModel(layout: .wide)
        #if DEBUG
        if let category = ScreenshotDemo.initialSettingsCategory { model.stack.section(category) }
        if ScreenshotDemo.scene == .accountMenu { model.stack.section(.account) }
        if ScreenshotDemo.scene == .settings { model.stack.open() }
        #endif
        return model
    }()
    /// The iPhone's navigation stack over its root (the list or the chat): every screen it
    /// opens, as typed routes (`PhoneRoute`) and their own pushes.
    @State private var phonePath: NavigationPath = {
        #if DEBUG
        NavigationPath(ScreenshotDemo.initialRoutes)
        #else
        NavigationPath()
        #endif
    }()
    @State private var isNewSessionPresented: Bool = {
        #if DEBUG
        ScreenshotDemo.showsNewSession
        #else
        false
        #endif
    }()
    /// How deep the web page on show sits in `phonePath`: the agent's next page replaces it.
    @State private var webPageDepth: Int?
    /// The plans followed while their screen is in the stack, by its depth: a task's detail
    /// pushed over the plan hides it, and its plans must still come live.
    @State private var stackedPlanHolds: [StackedPlanHold] = []
    /// Sessions showing the recording overlay: a third content view beside chat and terminal,
    /// not a modal, which would cover the voice and recording controls.
    @State private var sessionsShowingOverlay: Set<UUID> = []
    @State private var showMicrophonePermissionAlert = false
    @State private var selectedProjectId: UUID? = {
        #if DEBUG
        ScreenshotDemo.initialProjectId
        #else
        nil
        #endif
    }()
    /// Inbox the pager swipes through, taken when a session is opened from
    /// «Te necesitan»: answering a session takes it out of the inbox, and a
    /// live list would pull its page from under the user. An answered session
    /// leaves when the user swipes away from it; new arrivals are appended
    /// (also one that waits again); nil outside the inbox.
    @State private var pagerInboxIds: [UUID]?

    // The key macOS, the iPad and WatchBridge also use.
    @AppStorage("sessionListFilter") private var sessionListFilterRaw: String = SharedSessionListFilter.projects.rawValue

    private var voiceModeActive: Bool { isVoiceModeActive }

    @State private var wasSpeaking = false

    // Whether the voice services, loaded lazily, are ready.
    private var voiceServicesInitialized: Bool { appState.isVoiceReady }

    @State private var isKeyboardVisible = false

    @State private var reconnectToneTimer: Timer?

    /// Stopped sessions whose agent terminal the user opened: `HostConnection.openAgentTerminal`
    /// is starting them, so their terminal shows before they run. Emptied as they start running.
    @State private var sessionsStartedForTerminal: Set<UUID> = []



    private var isIPad: Bool {
        horizontalSizeClass == .regular
    }

    /// The active engine has a way to dial it: a local or remote host, or its Tailcat address
    /// (a link with `tc` and no host pairs too). The keychain is read only when no host is set.
    private var hasHostsConfigured: Bool {
        guard let mac = macRegistry.activeMac else { return false }
        return !mac.routes.snapshot.isEmpty
            || macRegistry.tailcatCredentials.address(for: mac.id) != nil
    }

    /// Nothing to list yet while connecting, loading or without the engine's list:
    /// until it arrives, "no sessions" is not known.
    private var shouldShowConnectionScreen: Bool {
        let hasNoSessions = !appState.hasSessions && appState.projects.isEmpty
        // With several engines, one connected is enough to show the list.
        let isConnecting = !services.activeHost.isAnyConnected && hasHostsConfigured
        return hasNoSessions && (isConnecting || appState.isLoadingSessions || !appState.hasSessionList)
    }

    var body: some View {
        Group {
            if !isIPad {
                phoneStack
            } else if showsConnectionScreen {
                connectionScreen
                    .sheet(isPresented: Binding(get: { navigation.stack.isInSettings },
                                                set: { if !$0 { navigation.stack.close() } })) {
                        SettingsView()
                    }
            } else {
                iPadContentView()
            }
        }
        .environment(\.appNavigation, navigation)
        .wakeVisibleSession(visibleSession, on: visibleSession.flatMap { services.activeHost.connection(forSession: $0) })
        #if DEBUG
        .environment(\.workPopover, ScreenshotDemo.workPopover)
        .task { await ScreenshotDemo.walkSettings(navigation) }
        #endif
        // Settings opened over the connection screen leaves with it, as its sheet did.
        .onChange(of: showsConnectionScreen) { _, shows in
            if !shows { navigation.stack.close() }
        }
        // The one notice when engines are out of view that it had not told of.
        .alert(L10n.enginesHiddenTitle, isPresented: Binding(
            get: { macRegistry.hiddenEnginesNotice },
            set: { if !$0 { macRegistry.acknowledgeHiddenEngines() } })) {
            Button(L10n.ok) { macRegistry.acknowledgeHiddenEngines() }
        } message: {
            Text(L10n.enginesHiddenMessage)
        }
        .modifier(WorkNoticeDestinations(push: isIPad ? { route in
            if case .engine(let id) = route { navigation.openEngine(id) }
        } : phoneNavigation.open))
        .waitingEscalationSheet()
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
                .padding(.bottom, 8)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(.easeInOut(duration: 0.25), value: recordingProgress.isProcessing)
        .engineNotices()
        .onChange(of: updatePhase, initial: true) { _, phase in
            guard phase == .active else { return }
            Task(priority: .utility) { await services.storeUpdate.check() }
        }
        .animation(.easeInOut(duration: 0.3), value: host.isConnected)
        // The list arrives after the connection: the screen that waited for it fades into it.
        .animation(.easeInOut(duration: 0.25), value: showsConnectionScreen)
        .onAppear {
            connectIfConfigured()
        }
        // The user changed the session on screen: its engine hears it (`session.open_view`). Here,
        // over both roots, so the iPhone and the iPad tell it alike. Not the session the app starts
        // on: starting again asks for nothing.
        .onChange(of: appState.activeSessionId) { _, id in
            if let id { services.activeHost.showSession(id) }
        }
        // A project of another engine: its page acts on that engine.
        .onChange(of: selectedProjectId) { _, projectId in
            if let projectId { services.activeHost.focus(projectOf: projectId) }
        }
        .onChange(of: host.isConnected) { _, isConnected in
            // The connection retries by itself and its sessions follow the engine; here only
            // the voice mode's feedback tone.
            if isConnected {
                stopReconnectToneTimer()
            } else if voiceModeActive {
                startReconnectToneTimer()
            }
        }
        .onChange(of: showsDarkScreen, initial: true) { _, dark in
            appState.showsDarkScreen = dark
        }
        .onChange(of: sessionsShowingOverlay) { _, newValue in
            // Mirror for SessionVideoRecorder: a take records the view on screen.
            AppStateOverlayHook.sessionsShowingOverlay = newValue
        }
        .onChange(of: appState.isRecordingModeActive) { _, isActive in
            if isActive {
                // Recording mode opens the overlay, its main view; chat and terminal stay in
                // the "…" menu for a ReplayKit capture of the app itself. Without a compositor
                // (no engine connected) the overlay would be black and the take audio only, so
                // it stays in the chat. ActionDispatcher sets the flag before prepareOverlay;
                // this onChange runs in the next SwiftUI pass, with the compositor created.
                guard FeatureFlags.contentOverlayRecordingEnabled,
                      let sessionId = appState.activeSessionId,
                      ContentOverlayCompositor.instance(for: sessionId) != nil else { return }
                withAnimation(.easeInOut(duration: 0.2)) {
                    _ = sessionsShowingOverlay.insert(sessionId)
                }
            } else {
                // `endOverlay` ends the compositor: an overlay left on screen would be frozen,
                // with no chat below it to start the mode again.
                guard !sessionsShowingOverlay.isEmpty else { return }
                withAnimation(.easeInOut(duration: 0.2)) {
                    sessionsShowingOverlay.removeAll()
                }
            }
        }
        .onDisappear {
            stopReconnectToneTimer()
        }
    }

    /// No engine to dial, or connecting to one with nothing to show yet: the connection screen
    /// (the same on the iPhone and the iPad).
    private var showsConnectionScreen: Bool {
        !hasHostsConfigured || shouldShowConnectionScreen
    }

    private var connectionScreen: some View {
        DisconnectedView(engines: services.connectingEngines,
                         hasNetwork: services.network.hasNetwork || services.activeHost.isAnyConnected,
                         onSettings: openSettings)
    }

    /// Settings: pushed on the iPhone, a sheet on the iPad.
    private func openSettings() {
        if isIPad {
            navigation.stack.open()
        } else {
            push(.settings)
        }
    }

    /// What the iPhone's screens ask of its stack.
    private var phoneNavigation: PhoneNavigation {
        PhoneNavigation(
            open: { push($0) },
            popToRoot: { phonePath = NavigationPath() },
            showProject: { projectId in
                phonePath = NavigationPath()
                selectedProjectId = projectId
            },
            openChat: { sessionId in
                phonePath = NavigationPath()
                sessionsShowingOverlay.remove(sessionId)
                host.selectSession(sessionId)
            }
        )
    }

    /// The session shown at the root of the iPhone's stack, nil while the list is.
    private var chatRootSessionId: UUID? {
        isShowingChat ? appState.activeSessionId : nil
    }

    /// The iPhone: one navigation stack. Its root is the connection screen, the session list or
    /// the open session's chat, swapped in place; every other screen is pushed over it.
    private var phoneStack: some View {
        NavigationStack(path: $phonePath) {
            Group {
                if showsConnectionScreen {
                    connectionScreen
                        .toolbar(.hidden, for: .navigationBar)
                } else {
                    phoneRoot
                }
            }
            .navigationDestination(for: PhoneRoute.self) { route in
                PhoneRouteDestination(route: route, navigation: phoneNavigation)
                    .pushedScreen()
            }
        }
        .environment(\.phoneNavigation, phoneNavigation)
        .environment(\.pushesDetails, true)
        // «Abrir en Archivos» of the chat: the session's Files screen over it, whose explorer
        // opens the file the action left pending.
        .environment(\.showSessionFiles, ShowSessionFiles { sessionId in push(.files(session: sessionId)) })
        // Opening a session shows its chat, and leaving it shows the list: whatever was pushed
        // over the root belonged to what was there before.
        .onChange(of: chatRootSessionId) { _, _ in
            phonePath = NavigationPath()
        }
        // A notification opening the session already shown: its chat, with nothing over it.
        .onChange(of: services.sessionRevealCount) { _, _ in
            phonePath = NavigationPath()
        }
        .onChange(of: phonePath.count) { _, depth in
            releaseStackedPlans(downTo: depth)
            // The web page left the stack: what sits at its depth now is another screen.
            if let webPageDepth, depth < webPageDepth { self.webPageDepth = nil }
        }
        // A page the agent opens (`open_webview`), or the chat's web page from its ⋯ menu.
        .onChange(of: appState.pendingWebView?.id) { _, _ in
            guard let request = appState.pendingWebView else { return }
            appState.pendingWebView = nil
            showWebPage(request)
        }
        // The agent's `open_file`: the session's Files screen over whatever is shown, as «Abrir en
        // Archivos» of the chat; its explorer opens the file the request left pending.
        .onChange(of: appState.pendingFiles?.id) { _, _ in
            guard let request = appState.pendingFiles else { return }
            appState.pendingFiles = nil
            push(.files(session: request.sessionId))
        }
        // A link to a page of the engine's computer: its own screen, over whatever is shown.
        .onChange(of: appState.pendingLinkPreview?.id) { _, _ in
            guard let request = appState.pendingLinkPreview else { return }
            appState.pendingLinkPreview = nil
            push(.web(request))
        }
    }

    /// Pushes a screen. A plan's screen follows its plans until it leaves the stack.
    private func push(_ route: PhoneRoute) {
        phonePath.append(route)
        if case .plan(let projectId) = route {
            let projectData = (services.activeHost.connection(forProject: projectId) ?? host).projectData
            projectData.holdPlans(projectId)
            stackedPlanHolds.append(StackedPlanHold(depth: phonePath.count, projectId: projectId, projectData: projectData))
        }
    }

    /// Lets go of the plans whose screen left the stack.
    private func releaseStackedPlans(downTo depth: Int) {
        let leaving = stackedPlanHolds.filter { $0.depth > depth }
        guard !leaving.isEmpty else { return }
        stackedPlanHolds.removeAll { $0.depth > depth }
        for hold in leaving {
            hold.projectData.releasePlans(hold.projectId)
        }
    }

    /// Pushes a web page; one the agent opens while another is on show takes its place, as the
    /// page it navigated to.
    private func showWebPage(_ request: AppState.WebViewRequest) {
        if let webPageDepth, phonePath.count == webPageDepth {
            phonePath.removeLast()
        }
        push(.web(request))
        webPageDepth = phonePath.count
    }

    /// The root of the iPhone's stack once connected: the session list or the chat.
    @ViewBuilder
    private var phoneRoot: some View {
        Group {
            if host.userWantsSessionList || appState.activeSessionId == nil {
                SessionSelectionView(host: host, selectedProjectId: $selectedProjectId)
            } else {
                chatContentView
            }
        }
        .onChange(of: isShowingChat, initial: true) { _, showingChat in
            updatePagerInbox(showingChat: showingChat)
        }
        .navigationTitle(currentSessionName)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { toolbarContent }
        .alert(L10n.microphonePermission, isPresented: $showMicrophonePermissionAlert) {
            Button(L10n.cancel, role: .cancel) {}
            Button(L10n.openSettings) {
                if let url = URL(string: UIApplication.openSettingsURLString) {
                    UIApplication.shared.open(url)
                }
            }
        } message: {
            Text(L10n.microphonePermissionDenied)
        }
        .sheet(isPresented: $isNewSessionPresented) {
            NewSessionSheet(host: host, initialProjectId: selectedProjectId)
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
            isKeyboardVisible = true
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
            isKeyboardVisible = false
        }
        .background {
            LiveActivityStatusSync(appState: appState, engine: activeSessionEngine.presentation)
        }
        .task(id: appState.activeSessionId) {
            // Whether the session's folder holds a repository, for its menu's Git entry.
            guard let id = appState.activeSessionId else { return }
            await activeSessionEngine.gitDiffs.lookUpRepository(for: id)
        }
        .onChange(of: appState.activeSessionId) { oldSessionId, newSessionId in
            if newSessionId != nil {
                // The Live Activity shows the session's data: restart it for the new one.
                if voiceModeActive && oldSessionId != nil {
                    liveActivityManager.endActivity()
                    startLiveActivity()
                }
            } else if oldSessionId != nil {
                if voiceModeActive {
                    inputActions.deactivateVoiceMode()
                }
            }
        }
        .onChange(of: appState.forcedTerminalClose) { _, event in
            // Its terminal closed: the session shows its chat until it runs again.
            guard let event = event, event.slot == .agent else { return }
            withAnimation(.easeInOut(duration: 0.2)) {
                _ = sessionsStartedForTerminal.remove(event.sessionId)
            }
        }
        .onChange(of: appState.runningSessionIds) { _, running in
            guard !sessionsStartedForTerminal.isDisjoint(with: running) else { return }
            sessionsStartedForTerminal.subtract(running)
        }
        .onChange(of: ttsService.isSpeaking) { _, isSpeaking in
            handleTTSSpeakingChange(isSpeaking)
        }
        // Start the Live Activity from the view update, off the tap path. A
        // cancelled handoff also ends it, even if the machine never left inactive.
        .onChange(of: appState.isVoiceInitializing || voiceModeActive) { _, running in
            if running {
                startLiveActivity()
                if !host.isConnected { startReconnectToneTimer() }
            } else {
                liveActivityManager.endActivity()
                stopReconnectToneTimer()
            }
        }
        .onChange(of: voiceManager.permissionDenied) { _, denied in
            if denied {
                showMicrophonePermissionAlert = true
                voiceManager.permissionDenied = false
            }
        }
        .appBackground()
    }

    // MARK: - Toolbar Content

    /// The list's view (Proyectos, Activas, Te necesitan), stored per device.
    private var sessionListFilter: Binding<SharedSessionListFilter> {
        Binding(get: { SharedSessionListFilter(rawValue: sessionListFilterRaw) ?? .projects },
                set: { sessionListFilterRaw = $0.rawValue })
    }

    private var isShowingChat: Bool {
        !host.userWantsSessionList && appState.activeSessionId != nil
    }

    @ToolbarContentBuilder
    private var toolbarContent: some ToolbarContent {
        if isShowingChat || isInsideProject {
            ToolbarItem(placement: .navigationBarLeading) {
                if isShowingChat {
                    Button {
                        leaveCurrentSession()
                    } label: {
                        Image(systemName: "chevron.left")
                    }
                } else {
                    Button {
                        selectedProjectId = nil
                    } label: {
                        Image(systemName: "chevron.left")
                    }
                }
            }
        } else {
            // Projects / active / waiting for you: on the leading side, the trailing one holds
            // «+» and settings. The compact selector in one item, inside the glass the bar gives it,
            // without a track of its own: the bar's glass is the group's capsule.
            ToolbarItem(placement: .navigationBarLeading) {
                SessionListFilterSelector(filter: sessionListFilter, showsTrack: false)
            }
        }

        ToolbarItem(placement: .principal) {
            // In a session the title goes on the left, right beside the back button: the middle's
            // whole width, so a long name still truncates before the trailing buttons. On the lists
            // it stays centred.
            // A view of its own: it reads the session's name and status without re-rendering ContentView.
            SessionTitleView(
                appState: appState,
                engine: activeSessionEngine.presentation,
                isShowingChat: isShowingChat,
                sessionListTitle: sessionListTitle,
                focusedEngineId: host.engineId
            )
            // The bar gives the middle what its content asks for, up to the space between the buttons:
            // asking for more than there is takes it all, and the title sits at its leading edge.
            .frame(idealWidth: isShowingChat ? 10_000 : nil, maxWidth: isShowingChat ? .infinity : nil,
                   alignment: .leading)
        }
        // The title draws its own glass; the bar's shared one would put a second behind it.
        .sharedBackgroundVisibility(.hidden)

        ToolbarItemGroup(placement: .navigationBarTrailing) {
            if isShowingChat && appState.activeSessionId != nil {
                // A view of its own: its reads of the session do not re-render ContentView.
                SessionTrailingButtons(
                    appState: appState,
                    host: activeSessionEngine,
                    gitDiffs: activeSessionEngine.gitDiffs,
                    onShowUsage: { push(.usage(session: appState.activeSessionId)) },
                    subscriptionUsage: activeSessionEngine.subscriptionUsage,
                    chatEventHandler: chatEventHandler,
                    showingAgentTerminal: activeSessionShowsTerminal,
                    showingOverlay: {
                        guard let id = appState.activeSessionId else { return false }
                        return sessionsShowingOverlay.contains(id)
                    }(),
                    voiceModeActive: voiceModeActive,
                    onToggleTerminal: {
                        guard let id = appState.activeSessionId else { return }
                        showAgentTerminal(!showsTerminal(id), of: id)
                    },
                    onDeactivateVoiceMode: inputActions.deactivateVoiceMode,
                    onShowTasks: { openForActiveSession { .tasks(session: $0) } },
                    onShowGlobalKnowledge: { push(.globalKnowledge) },
                    onShowAutonomyLog: { push(.autonomyLog) },
                    onShowFiles: { openForActiveSession { .files(session: $0) } },
                    onShowGit: { openForActiveSession { .git(session: $0) } },
                    onShowProcesses: { push(.processes(project: $0)) },
                    liveVideoSourceManager: liveVideoSourceManager,
                    onToggleRecording: {
                        actionDispatcher.dispatch(appState.isVoiceTakeRecording ? .stopRecordingTake : .startRecordingTake)
                    },
                    onPreviewOverlay: {
                        guard let id = appState.activeSessionId else { return }
                        withAnimation(.easeInOut(duration: 0.2)) {
                            if sessionsShowingOverlay.contains(id) {
                                sessionsShowingOverlay.remove(id)
                            } else {
                                sessionsShowingOverlay.insert(id)
                            }
                        }
                    }
                )
            } else if !isShowingChat {
                // «New session» on the list and inside a project, which it starts on.
                Button {
                    isNewSessionPresented = true
                } label: {
                    Image(systemName: "plus")
                }
                .disabled(!services.activeHost.isAnyConnected)
                .accessibilityLabel(L10n.newSession)
            }
            if !isShowingChat && !isInsideProject {
                // Only on the main list; inside a project the bar keeps the project's buttons.
                // Every engine is connected at once, so there is no engine to pick here: the
                // list's strip says each one's state.
                Button {
                    push(.settings)
                } label: {
                    Image(systemName: "gear")
                }
            }
        }
    }


    /// Pushes a screen of the open session.
    private func openForActiveSession(_ route: (UUID) -> PhoneRoute) {
        guard let sessionId = appState.activeSessionId else { return }
        push(route(sessionId))
    }

    // MARK: - Chat Content View (paged, to swipe between sessions)

    private var activeSessionShowsTerminal: Bool {
        guard let id = appState.activeSessionId else { return false }
        return showsTerminal(id)
    }

    /// The active session's own engine (each session lives in one), the connected one otherwise.
    private var activeSessionEngine: HostConnection {
        appState.activeSessionId.flatMap { services.activeHost.connection(forSession: $0) } ?? host
    }

    /// The iPhone's session on screen shows its terminal or the live preview, dark in either
    /// theme.
    private var showsDarkScreen: Bool {
        guard !isIPad, !showsConnectionScreen, phonePath.isEmpty, !host.userWantsSessionList,
              let sessionId = appState.activeSessionId else { return false }
        return showsTerminal(sessionId) || sessionsShowingOverlay.contains(sessionId)
    }

    /// The agent's terminal shows when it is this device's (`ObservedSession.agentTerminalIsHere`)
    /// and the session runs, or is starting because the user opened its terminal: a stopped
    /// session shows its chat.
    private func showsTerminal(_ sessionId: UUID) -> Bool {
        !appState.observedSession(for: sessionId).showsChat
            && (appState.runningSessionIds.contains(sessionId) || sessionsStartedForTerminal.contains(sessionId))
    }

    /// The user's choice of view for the session on screen: it shows at once, and the engine takes
    /// the terminal to this device or lets it go.
    private func showAgentTerminal(_ terminal: Bool, of id: UUID) {
        UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
        withAnimation(.easeInOut(duration: 0.2)) {
            sessionsShowingOverlay.remove(id)
            appState.observedSession(for: id).chooseAgentTerminal(terminal)
            if terminal {
                activeSessionEngine.terminals.take(sessionId: id, slot: .agent)
                // The one action that starts a stopped session.
                if !appState.runningSessionIds.contains(id) {
                    sessionsStartedForTerminal.insert(id)
                    host.openAgentTerminal(id)
                }
            } else {
                sessionsStartedForTerminal.remove(id)
                activeSessionEngine.terminals.letGo(sessionId: id, slot: .agent)
            }
        }
    }

    @ViewBuilder
    private var chatContentView: some View {
        let pageIds = pagerSessionIds

        ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 0) {
                    ForEach(pageIds, id: \.self) { sessionId in
                        sessionPage(sessionId: sessionId)
                            .containerRelativeFrame(.horizontal)
                            .id(sessionId)
                    }
                }
                .scrollTargetLayout()
            }
            .scrollTargetBehavior(.paging)
            .scrollPosition(id: Binding(
                get: { appState.activeSessionId },
                set: { newId in
                    // Also fed by the programmatic scrollTo below after a tap;
                    // selectSession drops the repeat for an id already sent.
                    if let id = newId {
                        host.selectSession(id)
                    }
                }
            ))
            // scrollPosition(id:) can miss in the first layout, when content and position
            // change together; scrollTo sets it. In onAppear because activeSessionId already
            // has its value when the view mounts, so onChange does not fire.
            .onAppear {
                if let id = appState.activeSessionId {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) {
                        proxy.scrollTo(id, anchor: .leading)
                    }
                }
            }
            .onChange(of: appState.activeSessionId) { _, newId in
                guard let id = newId else { return }
                DispatchQueue.main.async {
                    proxy.scrollTo(id, anchor: .leading)
                }
            }
            .onChange(of: appState.activeSessionId) { previousId, _ in
                // Leaving a session that no longer waits (the user answered
                // it) takes it out of the swipe; while on it, it stays.
                guard let previousId, let frozen = pagerInboxIds,
                      !currentInboxIds().contains(previousId) else { return }
                pagerInboxIds = frozen.filter { $0 != previousId }
            }
            .onChange(of: currentInboxIds()) { _, _ in
                guard let frozen = pagerInboxIds else { return }
                let arrivals = currentInboxIds().filter { !frozen.contains($0) }
                if !arrivals.isEmpty { pagerInboxIds = frozen + arrivals }
            }
            .onChange(of: pageIds) { _, _ in
                // The paged ScrollView can lose its position when a session joins, leaves or
                // moves in the order: scroll back to the current one.
                if let id = appState.activeSessionId {
                    DispatchQueue.main.async {
                        proxy.scrollTo(id, anchor: .leading)
                    }
                }
            }
            // The terminal handles its own keyboard; the chat needs the system's avoidance.
            .ignoresSafeArea(activeSessionShowsTerminal ? .keyboard : [], edges: .bottom)
        }
    }

    /// The pager's pages: the running sessions plus the open one if it is not running yet
    /// (Koe, or a stopped session while the engine starts it). Without its page the pager
    /// would show another session's.
    /// `runningSessionIds` only changes when a session starts/stops or the
    /// order changes; `sortedSessions` would re-run this on every chat
    /// event of any session.
    ///
    /// The swipe goes through the list the session was opened from: the
    /// project's running sessions (main first), the frozen inbox, or every
    /// running session in the «Activas» list's order. Only running ones: swiping onto a stopped session
    /// would launch its agent.
    private var pagerSessionIds: [UUID] {
        let runningIds = scopedRunningSessionIds
        guard let activeId = appState.activeSessionId, !runningIds.contains(activeId) else {
            return runningIds
        }
        return runningIds + [activeId]
    }

    private var scopedRunningSessionIds: [UUID] {
        let runningIds = appState.runningSessionIds
        let activeId = appState.activeSessionId
        if let projectId = selectedProjectId,
           let activeId, appState.observedSession(for: activeId).projectId == projectId {
            let mainId = appState.projects.first { $0.id == projectId }?.mainSessionId
            return AppState.mainFirst(runningIds.filter { appState.observedSession(for: $0).projectId == projectId }, mainId)
        }
        if let inbox = pagerInboxIds, let activeId, inbox.contains(activeId) {
            let running = Set(runningIds)
            return inbox.filter { running.contains($0) }
        }
        return appState.idsInActiveListOrder(runningIds)
    }

    /// The sessions of «Lo que te espera», in its order (newest first), once each.
    private func currentInboxIds() -> [UUID] {
        var seen = Set<UUID>()
        return EngineWaitingBoard.shared.items.compactMap(\.sessionID).filter { id in
            appState.sessions[id] != nil && seen.insert(id).inserted
        }
    }

    /// Freezes the inbox when the chat opens from «Lo que te espera» and drops it
    /// when the user goes back to the list.
    private func updatePagerInbox(showingChat: Bool) {
        let fromInbox = selectedProjectId == nil
            && SharedSessionListFilter(rawValue: sessionListFilterRaw) == .inbox
        pagerInboxIds = showingChat && fromInbox ? currentInboxIds() : nil
    }

    /// One session's page (chat + terminal + overlay).
    ///
    /// Only the active page mounts its content; the others are empty while they slide by.
    /// Keeping every running session's chat and terminal alive in a non-lazy HStack would
    /// re-render every page on any session's event. Changing page unmounts the content: on
    /// the way back the chat appears at the bottom, and the terminal subscribes again and the
    /// engine resends its buffer. `showsTerminal` and `sessionsShowingOverlay` keep the
    /// choice per session, so coming back shows the same view.
    @ViewBuilder
    private func sessionPage(sessionId: UUID) -> some View {
        let isActive = sessionId == appState.activeSessionId
        let showTerminal = showsTerminal(sessionId)
        // A stopped session shows its chat whatever the engine says.
        let isDeciding = appState.observedSession(for: sessionId).isDecidingView && appState.runningSessionIds.contains(sessionId)
        let showOverlay = sessionsShowingOverlay.contains(sessionId)
        ZStack {
            if !isActive {
                // Empty while it slides in: a centred name and status dot
                // read as a stray screen; the content mounts once it lands.
                Color.clear
            } else if showOverlay {
                // The take as it will look, embedded like chat and terminal so the controls stay in reach.
                OverlayLivePreviewView(sessionId: sessionId, onClose: { sessionsShowingOverlay.remove(sessionId) }, fillsScreen: false)
                    .id(sessionId)
                    .transition(.opacity)
            } else if isDeciding {
                AgentViewOpeningView()
            } else if showTerminal {
                // The chat is unmounted under the terminal: hidden with opacity 0 it would still
                // render in full, blocking the main actor while the agent streams.
                RemoteTerminalView(sessionId: sessionId, slot: .agent)
                    .id(sessionId)
                    .transition(.opacity)
            } else {
                SessionChatWrapper(
                    sessionId: sessionId,
                    appState: appState,
                    host: activeSessionEngine,
                    voiceManager: voiceManager,
                    actionDispatcher: actionDispatcher,
                    drafts: services.chatDrafts,
                    isKeyboardVisible: isKeyboardVisible,
                    actions: inputActions,
                    onViewTerminal: { showAgentTerminal(true, of: sessionId) }
                )
            }
        }
        // The terminal's and the overlay's bars start voice as the chat's does.
        .environment(activeSessionEngine)
        .environment(\.chatBarActions, inputActions.chatBarActions)
        .overlay(alignment: liveVideoSourceManager.bubbleSize.alignment) {
            // On the page, not inside ChatView: switching chat ⇄ terminal destroys
            // `SessionChatWrapper` and would take the bubble with it. Hidden in the overlay,
            // which already shows the camera in the composed frame.
            if showLiveVideoSourceBubble(for: sessionId) && !showOverlay {
                LiveVideoSourceBubble(manager: liveVideoSourceManager)
            }
        }
    }

    /// The preview shows as soon as a source is chosen, recording or not. Only for the active
    /// session: two pages' bubbles would compete for the one shared `previewLayer`.
    private func showLiveVideoSourceBubble(for sessionId: UUID) -> Bool {
        FeatureFlags.liveVideoSourceEnabled
            && liveVideoSourceManager.activeKind != nil
            && appState.activeSessionId == sessionId
    }

    // MARK: - Computed Properties

    private var currentSessionName: String {
        guard let selectedId = appState.activeSessionId else { return L10n.appName }
        return appState.observedSession(for: selectedId).titleName
    }

    private var sessionListTitle: String {
        if let projectId = selectedProjectId,
           let project = appState.projects.first(where: { $0.id == projectId }) {
            return project.name
        }
        return L10n.sessions
    }

    private var isInsideProject: Bool {
        selectedProjectId != nil && !isShowingChat
    }

    private var isModelReady: Bool {
        appState.isVoiceReady
    }

    // MARK: - State Change Handlers

    private func handleTTSSpeakingChange(_ isSpeaking: Bool) {
        wasSpeaking = isSpeaking
    }

    // MARK: - Voice and Text Input

    /// On the iPhone, starting voice mode also starts the Live Activity and,
    /// with the host down, the reconnection tone.
    private var inputActions: SessionInputActions {
        SessionInputActions(
            host: activeSessionEngine,
            appState: appState,
            actionDispatcher: actionDispatcher,
            showUsage: { push(.usage(session: appState.activeSessionId)) }
        )
    }

    // MARK: - Helpers

    /// The voice Live Activity for the open session: its name, its project's and the icon its title shows.
    private func startLiveActivity() {
        guard let session = activeSession else { return }
        let project = session.projectId.flatMap { projectId in
            appState.projects.first { $0.id == projectId }
        }
        liveActivityManager.startActivity(sessionId: session.id, sessionName: currentSessionName, projectName: project?.name,
                                          sessionIcon: LiveActivityManager.sessionIcon(of: project),
                                          micMuted: appState.isMicMuted)
        // The new session may already be waiting before its activity starts.
        actionDispatcher.notifyLiveActivityState()
    }

    private func initializeVoiceServicesAsync() async {
        await voiceManager.initializeIfNeeded()
    }

    private func connectIfConfigured() {
        // Any host will do: local, remote or Tailcat.
        if hasHostsConfigured {
            services.connectIfNeeded()
        }
    }

    private func startReconnectToneTimer() {
        stopReconnectToneTimer()
        let sounds = feedbackSounds
        sounds.playReconnectTone()
        reconnectToneTimer = Timer.scheduledTimer(
            withTimeInterval: FeedbackToneConfig.reconnectToneInterval,
            repeats: true
        ) { _ in
            Task { @MainActor in
                sounds.playReconnectTone()
            }
        }
        Logger.ui.info("Reconnect tone timer started")
    }

    private func stopReconnectToneTimer() {
        reconnectToneTimer?.invalidate()
        reconnectToneTimer = nil
    }


    private func leaveCurrentSession() {
        // activeSessionId stays, so the list still marks the active session.
        host.userWantsSessionList = true
    }
}

private extension ObservedSession {
    /// A session selected ahead of its snapshot (MCP open_session, restore on
    /// connect) has no name yet: show the app's, as the iPad does. `name` is
    /// read first on purpose: it is observed and `hasSnapshot` is not, and
    /// both land in the same sync, so the title refreshes when it arrives.
    var titleName: String {
        let observedName = name
        return hasSnapshot ? observedName : L10n.appName
    }
}

// MARK: - Observation Boundary Views
// Each view has an observation scope of its own, so the frequent changes in
// appState.sessions re-render these and not all of ContentView.

/// Hands the active session's state, as its title's ring shows it, to the Live Activity for the island's keyline.
/// A view of its own, like the title: the session's changes re-render this, not `ContentView`.
private struct LiveActivityStatusSync: View {
    let appState: AppState
    let engine: EnginePresentation

    @Environment(LiveActivityManager.self) private var liveActivityManager

    var body: some View {
        let status = appState.activeSessionId.map {
            engine.sessionStatusColor(appState.observedSession(for: $0).sessionStatusColor)
        }
        Color.clear
            .onChange(of: status, initial: true) { _, status in
                if let status { liveActivityManager.update(status: status) }
            }
    }
}

/// Title and status, read without re-rendering ContentView.
struct SessionTitleView: View {
    @Environment(\.workNoticeAction) private var action
    let appState: AppState
    let engine: EnginePresentation
    let isShowingChat: Bool
    let sessionListTitle: String
    /// The focused engine, for a session no engine claims.
    let focusedEngineId: UUID?

    @Environment(iOSServices.self) private var services

    /// The active session's own store, not the whole `sessions` dictionary, which changes with
    /// every event of any session.
    private var activeObservedSession: ObservedSession? {
        appState.activeSessionId.map { appState.observedSession(for: $0) }
    }

    private var sessionName: String {
        activeObservedSession?.titleName ?? L10n.appName
    }

    /// The project the session belongs to, whose icon leads the title.
    private func project(of session: ObservedSession) -> ProjectSummary? {
        session.projectId.flatMap { id in appState.projects.first { $0.id == id } }
    }

    var body: some View {
        HStack(spacing: 6) {
            // Debug capture of the state machines' transitions is on.
            if appState.fsmDebugCaptureEnabled {
                Image(systemName: "ladybug.fill")
                    .font(.system(size: 11))
                    .foregroundStyle(.orange)
            }
            if isShowingChat, let session = activeObservedSession {
                // One glass element, the voice bar's «Finish» look: the project's icon (Koe's fox) in a
                // ring of the session's state, the session, and the engine it runs on. The ring alone
                // says the phase («Ready» and the rest); VoiceOver reads it in words.
                let id = appState.sessionEngines[session.id] ?? focusedEngineId
                HStack(spacing: 6) {
                    if let id {
                        SessionAvatar(size: .phone, project: project(of: session), isKoe: session.isOrchestrator,
                                      sessionColor: session.sessionStatusColor, engine: engine,
                                      actions: action.actions(id: id, name: services.engineName(id)))
                            .fixedSize()
                    }
                    VStack(alignment: .leading, spacing: 1) {
                        HStack(spacing: 6) {
                            Text(sessionName)
                                .font(.headline)
                                .lineLimit(1)
                            if session.hasKoeFootprint {
                                KoeFootprintMark(width: 16)
                            }
                        }
                        // The engine the session runs on.
                        Text(services.engineName(id))
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                    .contentShape(.accessibility, Rectangle())
                    .accessibilityElement(children: .combine)
                    .accessibilityValue(engine.liveState.isConnected ? session.phaseText : "")
                }
                .padding(.trailing, 16)
                .frame(height: 44)
                // The glass is decoration. Wrapping both elements in it can give a
                // short title the entire capsule's frame on return from the popover.
                .background {
                    Color.clear.modifier(GlassEffectCapsuleModifier()).accessibilityHidden(true)
                }
            } else {
                Text(sessionListTitle)
                    .font(.headline)
            }
        }
    }
}

/// The toolbar's action buttons, which change with every agent event.
private struct SessionTrailingButtons: View {
    let appState: AppState
    let host: HostConnection
    @State private var footprintFailure: SessionActionFailure?
    /// The Git of the session's own engine, which says whether its folder holds a repository.
    let gitDiffs: EngineGitDiffRegistry
    /// Opens the usage view.
    let onShowUsage: () -> Void
    /// The subscription use the session's own engine publishes, for the ring.
    let subscriptionUsage: EngineSubscriptionUsage
    let chatEventHandler: ChatEventHandler
    let showingAgentTerminal: Bool
    /// The overlay is this session's current view.
    let showingOverlay: Bool
    let voiceModeActive: Bool
    let onToggleTerminal: () -> Void
    let onDeactivateVoiceMode: () -> Void
    let onShowTasks: () -> Void
    let onShowGlobalKnowledge: () -> Void
    let onShowAutonomyLog: () -> Void
    let onShowFiles: () -> Void
    let onShowGit: () -> Void
    let onShowProcesses: (UUID) -> Void
    let liveVideoSourceManager: LiveVideoSourceManager
    let onToggleRecording: () -> Void
    let onPreviewOverlay: () -> Void

    /// Recording mode: enabled by a long press, not by a normal tap on voice, as most people
    /// never record takes. While on, camera and record are buttons of the bar, beside the «…» menu.
    private var showRecordingControls: Bool {
        FeatureFlags.liveVideoSourceEnabled && appState.isRecordingModeActive
    }

    /// Koe's chat carries the global knowledge base, as its tab does on the
    /// Mac and the iPad. Memoised rows: `sessions` changes with every event.
    private var showsGlobalKnowledge: Bool {
        guard let id = appState.activeSessionId else { return false }
        return appState.sessionListRows.orchestrator?.id == id
    }

    private var showsAutonomyLog: Bool {
        guard let id = appState.activeSessionId else { return false }
        return appState.sessionListRows.orchestrator?.id == id
    }

    /// An agent without a terminal (`pty_terminal`) has no chat ⇄ terminal switch.
    private var showsTerminalSwitch: Bool {
        guard let id = appState.activeSessionId else { return false }
        return appState.observedSession(for: id).hasAgentTerminal
    }

    /// The explorer asks the engine by absolute path: no path, no entry.
    private var showsFiles: Bool {
        guard let id = appState.activeSessionId else { return false }
        return !appState.observedSession(for: id).fullPath.isEmpty
    }

    /// The tabs the session hides on the Mac and the iPad (`SessionTabRules`): the iPhone's
    /// menu offers the same places.
    private var hiddenTabs: Set<SessionTab> {
        guard let id = appState.activeSessionId else { return Set(SessionTab.allCases) }
        let session = appState.observedSession(for: id)
        return SessionTabRules(hasProject: session.projectId != nil,
                               isKoe: appState.sessionListRows.orchestrator?.id == id,
                               hasGitRepository: gitDiffs.hasRepository[id],
                               hasWebPage: session.webViewURL != nil).hidden
    }

    /// The session's tasks: kept per project, so not on a session without one.
    private var showsTasks: Bool {
        !hiddenTabs.contains(.tasks)
    }

    /// Git reads the session's folder on the engine, as the explorer does.
    private var showsGit: Bool {
        showsFiles && !hiddenTabs.contains(.git)
    }

    /// The project of the session, when the engine knows it: its processes are reachable.
    private var processesProjectId: UUID? {
        guard let id = appState.activeSessionId,
              let projectId = appState.observedSession(for: id).projectId,
              appState.projects.contains(where: { $0.id == projectId }) else { return nil }
        return projectId
    }

    /// The session's agent's subscription, when the engine marks the window that limits it: the
    /// ring's figure. nil (no ring) when the agent gives no subscription figures.
    private var subscriptionLine: SubscriptionUsageLine? {
        guard let id = appState.activeSessionId,
              let line = subscriptionUsage.line(for: appState.observedSession(for: id).catalogAgentID),
              line.bindingFraction != nil else { return nil }
        return line
    }

    /// The page the agent last opened for this session, reopened from the menu once its sheet
    /// was closed.
    private var webPage: (url: URL, title: String?)? {
        guard let id = appState.activeSessionId else { return nil }
        let session = appState.observedSession(for: id)
        return session.webViewURL.map { ($0, session.webViewTitle) }
    }

    var body: some View {
        if showRecordingControls {
            Button(action: onToggleRecording) {
                Image(systemName: appState.isVoiceTakeRecording ? "record.circle.fill" : "record.circle")
                    .foregroundStyle(appState.isVoiceTakeRecording ? .red : .primary)
            }
            .accessibilityLabel(appState.isVoiceTakeRecording ? L10n.stopRecordingTake : L10n.startRecordingTake)

            // The live stream's button is in the overlay view, beside the style one: the
            // stream depends on the overlay's compositor.

            // Cycles the live source, whose preview is the floating bubble.
            Button {
                liveVideoSourceManager.cycleToNextSource()
            } label: {
                Image(systemName: liveVideoSourceManager.activeKind?.iconName ?? "video.slash")
            }
            .accessibilityLabel(liveVideoSourceManager.activeKind?.displayName ?? L10n.liveVideoSourceOff)
        }

        // The agent's subscription: the limiting window's use around its icon; it opens the usage
        // view, as the menu's entry does.
        if let line = subscriptionLine {
            Button(action: onShowUsage) {
                SubscriptionRing(line: line)
            }
        }

        // Everything else lives in one menu, so the bar leaves its width to the session's
        // name: the chat ⇄ terminal switch and the tasks first, then the session's places,
        // and clearing and closing last, out of reach of a stray tap.
        Menu {
            if showsTerminalSwitch {
                Button(action: onToggleTerminal) {
                    Label(showingAgentTerminal ? L10n.viewChat : L10n.viewTerminal,
                          systemImage: showingAgentTerminal ? "bubble.left.and.bubble.right" : "apple.terminal")
                }
                .disabled(!host.isConnected && !showingAgentTerminal)
            } else {
                // An agent without a terminal: said here, where the switch would be.
                Label(L10n.chatOnly, systemImage: "bubble.left.and.bubble.right")
                    .accessibilityHint(L10n.chatOnlyHelp)
                    .disabled(true)
            }
            if showsTasks {
                Button(action: onShowTasks) {
                    Label(L10n.tasks, systemImage: "checklist")
                }
            }
            if showRecordingControls && FeatureFlags.contentOverlayRecordingEnabled {
                Button(action: onPreviewOverlay) {
                    Label(showingOverlay ? L10n.viewChat : L10n.contentOverlayPreviewButton,
                          systemImage: showingOverlay ? "bubble.left.and.bubble.right" : "rectangle.stack.badge.play")
                }
            }
            Divider()

            if showsFiles {
                Button(action: onShowFiles) {
                    Label(L10n.sessionTabFiles, systemImage: "folder")
                }
            }
            if showsGit {
                Button(action: onShowGit) {
                    Label(L10n.sessionTabGit, systemImage: "arrow.triangle.branch")
                }
            }
            if let projectId = processesProjectId {
                Button { onShowProcesses(projectId) } label: {
                    Label(L10n.projectProcesses, systemImage: "gearshape.2")
                }
            }
            if let page = webPage {
                Button {
                    appState.pendingWebView = AppState.WebViewRequest(url: page.url, title: page.title,
                                                                      sessionId: appState.activeSessionId)
                } label: {
                    Label(L10n.sessionTabWeb, systemImage: "globe")
                }
            }
            if showsFiles || processesProjectId != nil || webPage != nil {
                Divider()
            }

            Button(action: onShowUsage) {
                Label(L10n.usageSheetTitle, systemImage: "chart.bar")
            }
            Divider()

            if showsGlobalKnowledge || showsAutonomyLog {
                if showsGlobalKnowledge {
                    Button(action: onShowGlobalKnowledge) {
                        Label(L10n.knowledgeTab, systemImage: "books.vertical")
                    }
                }
                if showsAutonomyLog {
                    Button(action: onShowAutonomyLog) {
                        Label(L10n.autonomyLogTitle, systemImage: "list.bullet.rectangle")
                    }
                }
                Divider()
            }

            if let sessionId = appState.activeSessionId, let footprint = koeFootprint(sessionId) {
                KoeFootprintMenuButton(action: footprint) { setKoeFootprint(footprint, sessionId: sessionId) }
                    .disabled(!host.isConnected)
            }

            Button {
                if let sessionId = appState.activeSessionId {
                    host.clearSession(sessionId)
                    chatEventHandler.clearMessages(sessionId: sessionId)
                }
            } label: {
                Label(L10n.clearContext, systemImage: "arrow.counterclockwise")
            }
            .disabled({
                guard let id = appState.activeSessionId else { return true }
                return !host.isConnected || !appState.observedSession(for: id).canSpeak
            }())

            Button(role: .destructive) {
                if let sessionId = appState.activeSessionId {
                    if voiceModeActive { onDeactivateVoiceMode() }
                    host.closeSession(sessionId)
                    chatEventHandler.clearMessages(sessionId: sessionId)
                }
            } label: {
                Label(L10n.closeSession, systemImage: "xmark.circle")
            }
            .disabled(!host.isConnected)
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .alert(footprintFailure?.title ?? "",
               isPresented: Binding(get: { footprintFailure != nil }, set: { if !$0 { footprintFailure = nil } }),
               presenting: footprintFailure) { _ in
            Button(L10n.ok) { footprintFailure = nil }
        } message: { failure in
            Text(failure.message)
        }
    }

    /// «Koe, look after it» / «I'll look after it» for the open session (`KoeFootprintAction`).
    private func koeFootprint(_ sessionId: UUID) -> KoeFootprintAction? {
        let session = appState.observedSession(for: sessionId)
        return KoeFootprintAction(isOrchestrator: session.isOrchestrator, isRunning: session.isRunning,
                                  hasFootprint: session.hasKoeFootprint)
    }

    private func setKoeFootprint(_ action: KoeFootprintAction, sessionId: UUID) {
        Task { @MainActor in
            do {
                try await host.setKoeFootprint(sessionId, koe: action.givesToKoe)
            } catch {
                footprintFailure = SessionActionFailure(title: L10n.koeFootprintFailed, error: error)
            }
        }
    }
}

/// The session's file explorer, pushed full screen: the shared explorer in
/// its compact layout, on the engine's data source the iPad uses.
struct SessionFilesScreen: View {
    let sessionId: UUID
    let session: ObservedSession
    let host: HostConnection

    var body: some View {
        AdaptiveScreen(L10n.sessionTabFiles) {
            Group {
                if session.fullPath.isEmpty {
                    ContentUnavailableView(L10n.filesUnavailable, systemImage: "folder.badge.questionmark")
                } else {
                    FileExplorerView(
                        sessionId: sessionId,
                        workingDirectory: URL(enginePath: session.fullPath, isDirectory: true),
                        dataSource: dataSource,
                        isCompact: true
                    )
                }
            }
        }
    }

    /// The engine's files, or the made-up ones of a capture.
    private var dataSource: FileExplorerDataSource {
        #if DEBUG
        if let demo = ScreenshotDemo.filesDataSource { return demo }
        #endif
        return host.fileExplorers.dataSource(for: sessionId)
    }
}

/// Hands `ChatView` its own session's store, which changes all the time while the agent works:
/// another session's event does not re-render this chat.
struct SessionChatWrapper: View {
    let sessionId: UUID
    let appState: AppState
    let host: HostConnection
    let voiceManager: VoiceServicesContainer
    let actionDispatcher: ActionDispatcher
    let drafts: ChatDrafts<UUID>
    let isKeyboardVisible: Bool
    let actions: SessionInputActions
    /// The iPad's bar is the session's, at the foot of every tab: its chat has none of its own.
    var showsBar = true
    let onViewTerminal: () -> Void

    var body: some View {
        let session = appState.observedSession(for: sessionId)
        ChatView(
            sessionId: sessionId,
            session: session,
            host: host,
            actionDispatcher: actionDispatcher,
            appState: appState,
            bar: showsBar ? ChatBar(content: .field, appState: appState, session: session, drafts: drafts,
                                    isConnected: host.presentation.liveState.isConnected, actions: actions.chatBarActions,
                                    voiceError: voiceManager.audioCapture.errorMessage) : nil,
            isKeyboardVisible: isKeyboardVisible,
            onViewTerminal: onViewTerminal
        )
    }
}

#Preview {
    ContentView()
}

/// A plan screen in the iPhone's stack, holding its project's plans (`EngineProjectData.holdPlans`).
private struct StackedPlanHold {
    let depth: Int
    let projectId: UUID
    let projectData: EngineProjectData
}
