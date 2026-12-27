// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Pieces of the main window split out of `ContentView`, each observing
// only what it shows. Anything read in `ContentView.body` re-runs the whole
// window (and, through new closures, most of its children), so per-session
// state is read here from the session's `ObservedSession` instead of
// `appState.sessions`, which every event of every session invalidates.

import SwiftUI

// MARK: - Title

/// Principal toolbar item of the settings and project pages: their plain title. A session's is
/// `MacSessionTitleMenu` (SessionTitleBar.swift), among its islands (SessionIslands.swift).
struct WindowTitleItem: View {
    let openPanels: MacOpenPanels
    let detailView: ContentView.DetailView

    var body: some View {
        Text(titleText)
            .fontWeight(.medium)
    }

    private var titleText: String {
        switch detailView {
        case .settings:
            return L10n.settings
        case .project(let projectId):
            if let project = openPanels.sidebar.projects.first(where: { $0.id == projectId }) {
                return project.name
            }
        case .terminal:
            break
        }
        return openPanels.activeSession.map { openPanels.actions.title($0.id) } ?? ""
    }

    static func titleData(for session: MacPanelResources, in openPanels: MacOpenPanels) -> SessionTitleData {
        let project = openPanels.sidebar.project(of: session)
        return SessionTitleData(
            id: session.id,
            name: openPanels.actions.title(session.id),
            projectId: project?.id,
            projectName: project?.name,
            projectIconName: project?.projectIcon.rawValue,
            projectColorHex: project?.projectColor.hexValue,
            projectCustomIconData: project?.customIconData,
            isKoe: session.isOrchestrator,
            hasKoeFootprint: openPanels.appState?.observedSession(for: session.id).hasKoeFootprint ?? false
        )
    }
}

// MARK: - Agent chat

/// Chat of the Agent tab, with the pending permission's card in its thread and the AskUserQuestion
/// prompt on top. Its field is the session's chat bar, at the foot of the window
/// (`MacSessionChatBar`).
@MainActor
struct AgentChatPane: View {
    let observed: ObservedSession
    let appState: AppState
    let dispatch: (AppAction) -> Void
    var remote: (host: HostConnection, name: String)?
    /// Shows the agent's terminal in the chat's place.
    let onViewTerminal: () -> Void

    private var canAct: Bool { remote?.host.isConnected ?? engineService.state.isConnected }

    @Environment(MacOSServices.self) private var macOSServices
    @Environment(EngineService.self) private var engineService

    var body: some View {
        // The waiting messages' line stands between the chat and the session's chat bar, below the
        // prompts, so a question never hides what waits behind it.
        VStack(spacing: 0) {
            chatWithPrompts
            if observed.needsAgentSignIn, let id = observed.catalogAgentID {
                let panels = macOSServices.openPanels
                AgentSignInCard(agentID: id, catalog: remote?.host.agentCatalog.list ?? panels.actions.agentCatalogList,
                                computer: remote?.name,
                                connected: canAct) {
                    let feed = remote?.host.sessionFeed ?? panels.engineHost?.feed
                    _ = await feed?.startSession(observed.id)
                }
                .id(observed.id)
                .padding(.bottom, 12)
            }
            // The agent's plan, fixed above the composer while the turn works.
            if let planBar = observed.planBar {
                ThreadPlanBarView(bar: planBar)
            }
            SessionQueueLineView(sessionId: observed.id, queuedMessages: observed.queuedMessages,
                                 engine: queueEngine)
                .disabled(!canAct)
        }
        .background(Color(nsColor: .textBackgroundColor))
        .panelSurface(Color(nsColor: .textBackgroundColor))
    }

    private var queueEngine: EngineClientProvider {
        if let remote { return { [client = remote.host.client] in client } }
        let engineService = engineService
        return { try await engineService.engine() }
    }

    @ViewBuilder
    private var chatWithPrompts: some View {
        let sessionId = observed.id
        ZStack(alignment: .bottom) {
            SharedChatView(messages: observed.messages, isThinking: observed.isThinking, usesACPToolTitles: observed.usesACPToolTitles,
                           isBackgroundTurn: observed.isBackgroundTurn,
                           // Voice talks to the active session: what is said shows in its chat.
                           showsLiveTranscript: appState.showsLiveTranscript && appState.activeSessionId == sessionId,
                           sessionId: sessionId, projectFolder: observed.fullPath,
                           pendingPermission: observed.isWaitingPermission ? observed.threadPendingPermission : nil,
                           isStarting: observed.isSessionStarting,
                           onViewTerminal: observed.hasAgentTerminal ? onViewTerminal : nil)
            .environment(\.imageSession, observed)
                .environment(\.answerPermission, canAct ? AnswerPermissionAction(sessionId: sessionId, dispatch: dispatch) : nil)
                .environment(\.retryMessage, RetryMessageAction { message in
                    dispatch(.retryPrompt(sessionId: sessionId, messageId: message.id))
                })
                // Fresh scroll and paging state per session
                .id(sessionId)
                .frame(maxWidth: .infinity, maxHeight: .infinity)

            // The question floats over the chat; a permission's card is in the thread.
            if observed.isWaitingPermission, observed.pendingPermissionTool != nil,
               let requestId = observed.pendingPermissionRequestId,
               let questionData = observed.pendingAskUserQuestion {
                SharedAskUserQuestionView(
                    questionData: questionData,
                    routing: observed.pendingRequestRouting,
                    onSelectOption: { index in
                        dispatch(.answerAskUserQuestion(sessionId: sessionId, requestId: requestId,
                                                         questionIndex: questionData.currentIndex, optionIndex: index))
                    },
                    onCancel: {
                        dispatch(.cancelAskUserQuestion(sessionId: sessionId, requestId: requestId))
                    }
                )
                .disabled(!canAct)
                .padding(.bottom, 12)
                .transition(.move(edge: .bottom).combined(with: .opacity))
                .animation(.easeInOut(duration: 0.25), value: observed.isWaitingPermission)
            }

            if observed.offersPlanApproval {
                PlanApprovalCard {
                    if let remote {
                        await remote.host.approvePlan(sessionId: sessionId)
                    } else {
                        await macOSServices.openPanels.actions.approvePlan(sessionId: sessionId)
                    }
                }
                // A fresh card per session, so one waiting for its answer does not show on another.
                .id(sessionId)
                .disabled(!canAct)
                .padding(.bottom, 12)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(.easeInOut(duration: 0.25), value: observed.offersPlanApproval)
    }
}

// MARK: - Session tab bar

/// The session's tab bar. Its task and git badges, and which tabs it hides,
/// are read here so the task store and the session's git state do not
/// re-run the whole window.
struct SessionTabBarContainer: View {
    let session: MacPanelResources
    let openPanels: MacOpenPanels
    @Binding var selectedTab: SessionTab
    let secondaryTabs: Set<SessionTab>
    let panels: SessionPanels
    let onPanelAction: (SessionPanelAction) -> Void
    let onDebugTapped: () -> Void
    let isDebugActive: Bool
    let onTipsTapped: () -> Void

    @Environment(MacOSServices.self) private var macOSServices

    var body: some View {
        let taskList = macOSServices.taskList(forSession: session.id)
        let project = openPanels.sidebar.project(of: session)
        SessionTabBar(
            selectedTab: $selectedTab,
            secondaryTabs: secondaryTabs,
            hiddenTabs: Self.hiddenTabs(for: session, project: project,
                                        hasWebPage: macOSServices.webPages.page(for: session.id) != nil),
            badgeCounts: [
                .tasks: taskList.map { $0.store.pendingCount(in: $0.filter) } ?? 0,
                .git: session.gitChangesCount,
                .plan: macOSServices.projectData.planStopsForPerson(inProject: project?.id)
            ],
            badgeColors: [
                .tasks: Self.tasksBadgeColor(for: taskList)
            ],
            panels: panels,
            onPanelAction: onPanelAction,
            onDebugTapped: onDebugTapped,
            isDebugActive: isDebugActive,
            onTipsTapped: onTipsTapped
        )
    }

    /// Tabs hidden for the session, by the rule every app shares (`SessionTabRules`); the Mac
    /// offers them all.
    static func hiddenTabs(for session: MacPanelResources, project: ProjectSummary?,
                           hasWebPage: Bool) -> Set<SessionTab> {
        SessionTabRules(hasProject: project != nil, isKoe: session.isOrchestrator,
                        hasGitRepository: session.isGitRepository, hasWebPage: hasWebPage).hidden
    }

    private static func tasksBadgeColor(for list: MacOSServices.SessionTaskList?) -> Color {
        list.map { $0.store.pendingBadgeColor(in: $0.filter) } ?? .green
    }
}

// MARK: - Agent status header

/// Status bar heading the Agent tab: the session's state, token and subscription usage and
/// its repos' branches, read here rather than in the window's body.
struct AgentStatusHeader: View {
    let session: MacPanelResources
    let appState: AppState
    let subscriptionUsage: EngineSubscriptionUsage?
    let dispatch: (AppAction) -> Void
    let onTapBranch: (URL?) -> Void
    @Environment(EngineService.self) private var engineService

    var body: some View {
        let sessionId = session.id
        StatusBarView(
            appState: appState,
            observedSession: appState.observedSession(for: sessionId),
            subscriptionUsage: subscriptionUsage,
            onShowUsage: engineService.state.isConnected ? {
                dispatch(.sendPrompt(sessionId: sessionId, text: "/usage", isVoice: false))
            } : nil,
            branches: Self.branchSummaries(for: session),
            onTapBranch: session.isGitRepository ? onTapBranch : nil
        )
    }

    /// One summary per repo: none without a repo, one for a monorepo, N for
    /// a workspace with subrepos.
    static func branchSummaries(for session: MacPanelResources) -> [BranchSummary] {
        guard session.isGitRepository else { return [] }
        return session.repos.map { repo in
            let status = session.repoStatuses[repo.root]
            return BranchSummary(
                id: repo.root,
                name: repo.name,
                branch: status?.branch,
                additions: status?.additions ?? 0,
                deletions: status?.deletions ?? 0
            )
        }
    }
}

// MARK: - Chat bar

/// The chat bar at the foot of a session's column, on
/// every tab: the field, to write to the agent from any tab, except while the Agent tab shows the agent's terminal,
/// which has its own input (then only the stop and voice); the voice row in voice mode. What is said shows in the chat or, on another tab, floats above
/// the session's foot (`floatingLiveTranscript`, set by the window on the foot as a whole).
struct MacSessionChatBar: View {
    let appState: AppState
    /// The session the bar talks to; nil with none (the bar keeps only voice).
    let observed: ObservedSession?
    let isConnected: Bool
    let dispatch: (AppAction) -> Void
    /// False while the Agent tab shows the agent's terminal: the terminal is where to type.
    var showsField = true
    var showsChat = false
    var remote: (connection: HostConnection, drafts: ChatDrafts<UUID>)?

    static func send(_ text: String, in state: AppState, to session: UUID,
                     submit: (String, UUID, Bool) -> Bool, dispatch: (AppAction) -> Void) -> Bool {
        guard submit(text, session, ChatBar.showsVoiceControls(in: state)) else { return false }
        if state.isVoiceSpeaking { dispatch(.skipTTS) }
        return true
    }

    @Environment(MacOSServices.self) private var macOSServices

    var body: some View {
        VStack(spacing: 0) {
            Divider()
            ChatBar(
                content: showsField ? .field : .voiceOnly,
                showsChat: showsChat,
                appState: appState,
                session: observed,
                drafts: remote?.drafts ?? macOSServices.chatDrafts,
                isConnected: isConnected,
                actions: ChatBarActions(
                    send: { text in
                        guard let sessionId = observed?.id else { return false }
                        return Self.send(text, in: appState, to: sessionId, submit: { text, session, isVoice in
                            if let remote {
                                return macOSServices.macEngines.sendFromComposer(text, to: session, on: remote.connection, isVoice: isVoice)
                            }
                            macOSServices.sendTypedPrompt(text, to: session, isVoice: isVoice)
                            return true
                        }, dispatch: dispatch)
                    },
                    toggleVoice: { dispatch(.toggleVoiceMode) },
                    dispatch: dispatch
                )
            )
        }
        .background(Color(nsColor: .textBackgroundColor))
    }
}

// MARK: - Project bar

/// The project bar above the chat bar, with the processes dock over
/// it. The project's plans and process states are read here. Sessions
/// without a project show neither.
struct ProjectBarContainer: View {
    let session: MacPanelResources
    let openPanels: MacOpenPanels
    @Binding var dockOpen: Bool
    @Binding var dockHeight: Double
    @Binding var dockSelection: UUID?
    /// Project whose dock was opened empty to add its first process.
    @Binding var emptyDockProjectId: UUID?
    let isActive: Bool
    let onOpenMainSession: (ProjectSummary, SessionTab) -> Void
    /// The Plan tab of this same session (every session of a project has it).
    let onOpenPlanTab: () -> Void

    @Environment(MacOSServices.self) private var macOSServices

    var body: some View {
        if let project = openPanels.sidebar.project(of: session) {
            let projectId = project.id
            let processes = macOSServices.processSummaries(for: project)
            VStack(spacing: 0) {
                if dockOpen, !processes.isEmpty || emptyDockProjectId == projectId {
                    ProjectProcessesView(
                        project: project,
                        selection: $dockSelection,
                        isExpanded: $dockOpen,
                        height: $dockHeight
                    )
                }
                Divider()
                ProjectBarView(
                    sessionId: session.id,
                    name: project.name,
                    icon: ProjectIconView(project: project, size: 13),
                    plans: macOSServices.planSummaries(forProject: projectId),
                    processes: processes,
                    onOpenProject: { onOpenMainSession(project, .agent) },
                    onOpenPlan: { number in
                        if let number { macOSServices.selectPlan(number: number, inProject: projectId) }
                        onOpenPlanTab()
                    },
                    onOpenProcess: { toggleDock(on: $0) },
                    onAddProcess: {
                        emptyDockProjectId = projectId
                        dockSelection = nil
                        dockOpen = true
                    },
                    onToggleProcess: { processId in
                        Task { _ = await macOSServices.toggleProcess(processId, in: projectId) }
                    },
                    shownProcessId: dockOpen ? dockSelection : nil
                )
            }
        }
    }

    private func toggleDock(on processId: UUID) {
        if dockOpen, dockSelection == processId {
            dockOpen = false
        } else {
            dockSelection = processId
            dockOpen = true
        }
    }
}
