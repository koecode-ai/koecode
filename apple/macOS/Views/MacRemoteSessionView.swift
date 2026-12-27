// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A remote engine's session in the Mac's window: the shared views over that engine's connection, the iPad's way, never a
// `MacPanelResources`. Its chat, text field, permissions, questions, status bar, agent terminal and
// voice act on its own engine (`MacEngines.route(ofSession:)`).

import SwiftUI

struct MacRemoteSessionView: View {
    let isVisible: Bool
    let selection: RemoteSelection
    let engines: MacEngines
    let appState: AppState
    let dispatch: (AppAction) -> Void
    @State private var contextDraft = ProjectContextDraft()
    @State private var knowledgeState = KnowledgeBrowserState()
    @State private var globalKnowledgeState = KnowledgeBrowserState()

    private var selectedTab: SessionTab {
        get { engines.shownRemoteTab }
        nonmutating set { engines.shownRemoteTab = newValue }
    }

    var body: some View {
        if let connection = engines.connection(for: selection.engine),
           let drafts = engines.remoteDrafts[selection.engine],
           appState.sessionEngines[selection.session] == selection.engine {
            let observed = appState.observedSession(for: selection.session)
            let showsChat = selectedTab == .agent && observed.showsChat
            let showsAgentTerminal = selectedTab == .agent && !observed.showsChat
            VStack(spacing: 0) {
                Divider()
                StatusBarView(
                    appState: appState,
                    observedSession: observed,
                    subscriptionUsage: connection.subscriptionUsage,
                    onShowUsage: connection.isConnected ? {
                        dispatch(.sendPrompt(sessionId: selection.session, text: "/usage", isVoice: false))
                    } : nil
                )
                .frame(height: PanelHeaderMetrics.height)
                .background(Color(NSColor.controlBackgroundColor).opacity(0.5))
                Divider()
                tabs(observed: observed, connection: connection)
                if let project = engines.remoteProject(of: selection) {
                    Divider()
                    projectBar(project, connection: connection)
                }
                MacSessionChatBar(
                    appState: appState,
                    observed: observed,
                    isConnected: connection.presentation.liveState.isConnected,
                    dispatch: dispatch,
                    showsField: !showsAgentTerminal, showsChat: showsChat,
                    remote: (connection, drafts)
                )
                .floatingLiveTranscript(!showsChat && appState.showsLiveTranscript)
            }
            .environment(connection)
            .background(Color(NSColor.windowBackgroundColor))
        }
    }

    /// The session's tabs, on its engine: the one that works only on this Mac is not shown.
    private func tabs(observed: ObservedSession, connection: HostConnection) -> some View {
        let project = engines.remoteProject(of: selection)
        let snapshot = appState.sessions[selection.session] ?? SessionSnapshot(id: selection.session)
        let webPage = engines.webPages.page(for: selection.session)
        let hidden = SessionTabRules(hasProject: project != nil, isKoe: snapshot.isOrchestrator,
                                     hasGitRepository: connection.gitDiffs.hasRepository[selection.session],
                                     hasWebPage: webPage != nil,
                                     unavailable: ProjectPathActions.remoteUnavailableTabs).hidden
        let planProject = hidden.contains(.plan) ? nil : project?.id
        return HStack(spacing: 0) {
            SharedSessionTabBar(
                selectedTab: Binding { selectedTab } set: { selectedTab = $0 }, hiddenTabs: hidden,
                badgeCounts: [.plan: connection.projectData.planStopsForPerson(inProject: planProject)]
            )
            .followsPlans(of: planProject) { _ in connection.projectData }
            Divider()
            MacRemoteTabBody(
                tab: hidden.contains(selectedTab) ? .agent : selectedTab,
                session: snapshot,
                project: project,
                connection: connection,
                agent: AnyView(agentArea(observed: observed, connection: connection)),
                shell: AnyView(shellArea(connection: connection)),
                webPage: webPage,
                openLink: openLink,
                contextDraft: $contextDraft,
                knowledgeState: $knowledgeState,
                globalKnowledgeState: $globalKnowledgeState
            )
        }
        .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
        .onAppear {
            selectedTab = .agent
            takePendingTab()
            takeWebPageShown()
        }
        .task(id: selection.session) { await connection.gitDiffs.lookUpRepository(for: selection.session) }
        .onChange(of: engines.webPageShown) { _, _ in takeWebPageShown() }
        // The shell ended (its `exit`, or its session closed): back to the agent, as on the iPad.
        .onChange(of: appState.forcedTerminalClose) { _, closed in
            guard let closed, closed.sessionId == selection.session, closed.slot == .shell,
                  selectedTab == .shell else { return }
            selectedTab = .agent
        }
        // The user chose this session: its engine hears it (`session.open_view`).
        .onChange(of: selection, initial: true) { _, new in
            if isVisible { engines.connection(for: new.engine)?.showSession(new.session) }
        }
        .onChange(of: selection) { _, _ in
            selectedTab = engines.pendingRemoteTab ?? .agent
            engines.pendingRemoteTab = nil
            contextDraft = ProjectContextDraft()
            knowledgeState = KnowledgeBrowserState()
        }
    }

    /// The agent opened or navigated this session's page: its Web tab comes to the front.
    /// Another session's page waits in that session's tab bar.
    private func takeWebPageShown() {
        guard let shown = engines.webPageShown, shown.sessionId == selection.session else { return }
        engines.webPageShown = nil
        selectedTab = .web
    }

    /// A link clicked in this session's terminal or tabs, opened for this session.
    private func openLink(_ link: MacRemoteLink) {
        engines.openRemoteLink(link, selection: selection)
    }

    /// «Ver plan» of a remote decision opens the session on its Plan tab.
    private func takePendingTab() {
        guard let tab = engines.pendingRemoteTab else { return }
        engines.pendingRemoteTab = nil
        selectedTab = tab
    }

    /// The project's bar: its plans and processes on its engine, the iPad's way.
    private func projectBar(_ project: ProjectSummary, connection: HostConnection) -> some View {
        ProjectBarView(
            sessionId: selection.session,
            name: project.name,
            icon: ProjectIconView(project: project, size: 13),
            plans: project.openPlans,
            processes: project.processes,
            onOpenProject: { selectedTab = .context },
            onOpenPlan: { number in
                if let number {
                    connection.projectData.planSelection.request(number: number, in: project.id)
                }
                selectedTab = .plan
            },
            onOpenProcess: { _ in },
            onToggleProcess: { processId in
                guard let process = project.processes.first(where: { $0.id == processId }) else { return }
                let actions = connection.projectData.processActions(projectId: project.id) { _ in }
                if process.state.isAlive { actions.stop(processId) } else { actions.start(processId) }
            },
            isEnabled: connection.isConnected
        )
    }

    @ViewBuilder
    private func agentArea(observed: ObservedSession, connection: HostConnection) -> some View {
        if observed.isDecidingView {
            AgentViewOpeningView()
        } else if observed.showsChat {
            AgentChatPane(observed: observed, appState: appState, dispatch: dispatch,
                          remote: (connection, engines.displayName(of: selection.engine) ?? L10n.engineFallbackName),
                          onViewTerminal: {
                              SessionIslandActions(remote: selection, engines: engines, appState: appState)
                                  .chooseAgentTerminal(true)
                          })
        } else if engines.isRunning(selection) {
            MacRemoteTerminalView(sessionId: selection.session, slot: .agent, connection: connection,
                                  openLink: openLink)
        } else {
            // A stopped session's terminal: the switch starts it on its engine, and the view
            // comes once it runs.
            ProgressView {
                Text(L10n.loadingTerminal)
            }
            .controlSize(.small)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .onChange(of: connection.isConnected, initial: true) { _, connected in
                if connected { connection.openAgentTerminal(selection.session) }
            }
        }
    }

    /// A shell of the engine's computer in the session's folder. The engine has one only while the
    /// session runs. A stopped one is started by its button and not by showing the tab, which would
    /// start again a session just closed from another device.
    @ViewBuilder
    private func shellArea(connection: HostConnection) -> some View {
        if engines.isRunning(selection) {
            MacRemoteTerminalView(sessionId: selection.session, slot: .shell, connection: connection,
                                  openLink: openLink)
                .terminalOpenElsewhere(connection.terminals.away(sessionId: selection.session, slot: .shell),
                                       canOpenHere: connection.isConnected) {
                    connection.terminals.take(sessionId: selection.session, slot: .shell)
                }
        } else {
            ContentUnavailableView {
                Label(L10n.sessionPhaseStopped, systemImage: SessionTab.shell.icon)
            } actions: {
                Button(L10n.sessionStart) { engines.startSession(selection.session) }
                    .disabled(!connection.isConnected)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

/// The window title of a remote session, its island's two parts as a local one's: the project,
/// whose popover holds «Nueva sesión» in it on its engine, and the session, whose popover holds
/// its row's menu, sent to its engine. Its engine's name alone while the session is unknown.
struct MacRemoteTitleItem: View {
    let selection: RemoteSelection
    let engines: MacEngines
    let appState: AppState
    /// «Nueva sesión» in the project, on its engine, as the sidebar's + inside it.
    let newSession: (EngineProjectRef) -> Void

    var body: some View {
        if let title = engines.remoteTitle(of: selection) {
            let observed = appState.observedSession(for: selection.session)
            let engine = engines.connection(for: selection.engine)?.presentation ?? EnginePresentation()
            HStack(spacing: 2) {
                MacSessionAvatar(key: selection.engine, name: engines.displayName(of: selection.engine) ?? "",
                                 project: engines.remoteProject(of: selection), isKoe: title.current.isKoe,
                                 observed: observed, engine: engine)
                if let project = title.project {
                    Text(title.current.projectName ?? "").foregroundStyle(.secondary)
                        .macTitlePart(.project, help: L10n.projectActions) {
                            MacNewSessionInProjectButton { newSession(project) }
                                .disabled(!title.isEnabled)
                        }
                    SessionTitleSeparator()
                }
                SessionTitleNameLabel(session: title.current, showsChevron: true, showsKoeIcon: false)
                    .macRemoteSessionContextMenu(
                        config: title.config, mainOf: title.mainOf, isRunning: title.isRunning,
                        isEnabled: title.isEnabled, observed: observed,
                        engines: engines, placement: .title
                    )
                    .accessibilityValue(engine.notice?.title ?? observed.phaseText)
            }
            .id(selection.session)
        } else {
            Text(engines.displayName(of: selection.engine) ?? "")
                .fontWeight(.medium)
        }
    }
}

extension SessionIslandActions {
    /// A remote session's, on its engine. It has one panel, and its island is the agent's, the view
    /// and clear context, except on the shell: «Close terminal».
    @MainActor
    init(remote selection: RemoteSelection, engines: MacEngines, appState: AppState) {
        self.init(observed: appState.observedSession(for: selection.session),
                  island: PanelIsland(engines.shownRemoteTab == .shell ? .shellAlone : .agentAlone, in: nil),
                  onClear: { engines.clearSession(selection.session) },
                  sendAgentTerminalChoice: { terminal in
                      guard let terminals = engines.connection(for: selection.engine)?.terminals else { return }
                      if terminal {
                          terminals.take(sessionId: selection.session, slot: .agent)
                      } else {
                          terminals.letGo(sessionId: selection.session, slot: .agent)
                      }
                  },
                  onCloseTerminal: {
                      engines.connection(for: selection.engine)?.terminals.close(sessionId: selection.session, slot: .shell)
                      engines.shownRemoteTab = .agent
                  },
                  isEnabled: engines.connectedRoute(ofSession: selection.session) != nil)
    }
}
