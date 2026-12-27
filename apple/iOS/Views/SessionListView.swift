// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Session picker view with two-level navigation (Projects > Sessions)

import os
import KoeWire
import SwiftUI
import UIKit

// MARK: - Session Selection View (Inline)

struct SessionSelectionView: View {
    @Environment(AppState.self) private var appState
    @Environment(MacRegistry.self) private var macRegistry
    @Environment(ActionDispatcher.self) private var actionDispatcher
    @Environment(iOSServices.self) private var services
    var host: HostConnection

    /// The project whose sessions show, nil for the list of projects.
    @Binding var selectedProjectId: UUID?

    /// The key macOS and the iPad also use.
    @AppStorage("sessionListFilter") private var filterRaw: String = SharedSessionListFilter.projects.rawValue

    /// Screens over the list: pushed onto the iPhone's stack.
    @Environment(\.phoneNavigation) private var navigation

    private var filter: SharedSessionListFilter {
        SharedSessionListFilter(rawValue: filterRaw) ?? .projects
    }

    var body: some View {
        ZStack {
            AppBackground()
                .allowsHitTesting(false)

            VStack(spacing: 0) {
                EngineStatusStrip(projectId: selectedProjectId)

                if appState.projects.isEmpty && !appState.hasSessionsBesideKoe && !grouped {
                    // Nothing but Koe, whose capsule stays at the foot: the home.
                    emptyStateView
                } else {
                    sessionList
                }
            }
            // Koe floats over the foot of the list in a glass capsule, outside projects and
            // filters (as the Mac's band); the list scrolls under it and ends above it.
            .safeAreaInset(edge: .bottom, spacing: 0) {
                MobileKoeBand(host: host, openSession: openKoe)
            }
        }
        // While the list is on screen its sessions' chats come live: the last message of each
        // row (Android's list watches the same).
        .onAppear { services.activeHost.list(sessions: listedSessionIds) }
        .onChange(of: listedSessionIds) { _, ids in services.activeHost.list(sessions: ids) }
        .onDisappear { services.activeHost.list(sessions: []) }
    }

    /// Every session the list holds, in any of its views; Koe's capsule shows no message.
    private var listedSessionIds: Set<UUID> {
        Set(appState.sortedSessions.lazy
            .filter { !$0.isOrchestrator && services.listShows(session: $0.id) }
            .map(\.id))
    }

    // MARK: - Empty State

    @ViewBuilder
    private var emptyStateView: some View {
        let placeholder = NoSessionPlaceholder.resolve(engines: services.activeHost.listsStates,
                                                       hasSessions: false)
        if placeholder == .unreachable {
            EngineUnreachablePlaceholder(connection: services.activeHost.unreachableConnection ?? host)
        } else if placeholder != .home || appState.isLoadingSessions {
            VStack(spacing: 16) {
                Spacer()
                ProgressView()
                Text(L10n.syncingWithMac(name: linkedMacName))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                Spacer()
            }
        } else {
            MobileEmptySessions()
                .refreshable { host.connectIfNeeded() }
        }
    }

}

struct MobileEmptySessions: View {
    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                KoePixelView(fitting: 84)
                Text(L10n.welcomeEmpty).font(.title2.bold())
                Text(L10n.welcomeEmptyHint).foregroundStyle(.secondary)
            }
            .multilineTextAlignment(.center)
            .frame(maxWidth: 420)
            .padding(32)
            .containerRelativeFrame(.vertical)
            .frame(maxWidth: .infinity)
        }
    }
}

extension SessionSelectionView {

    private func openKoe(_ id: UUID) {
        if let navigation { navigation.openChat(id) }
        else { host.selectSession(id) }
    }

    private var grouped: Bool {
        filter == .projects && selectedProjectId == nil && services.groupsProjects
    }

    /// Name of the active engine.
    private var linkedMacName: String {
        macRegistry.activeMac?.name ?? L10n.engineFallbackName
    }

    // MARK: - List

    /// The shared list as glass cards. Entering a project shows its
    /// sessions, main first, without opening any: the user often wants
    /// another session of the project.
    @ViewBuilder
    private var sessionList: some View {
        // The engine chosen on the strip, if any: its projects and sessions alone.
        let sessions = appState.sortedSessions.filter { services.listShows(session: $0.id) }
        let projects = appState.projects.filter { services.listShows(project: $0.id) }
        let project = selectedProjectId.flatMap { id in appState.projects.first { $0.id == id } }
        let list = SessionList(
            style: .card,
            projects: projects,
            index: SidebarIndex(projects: projects, sessions: sessions, isRunning: \.isRunning),
            filter: filter,
            project: project,
            activeSessionId: appState.activeSessionId,
            actions: SessionListActions(
                selectProject: { selectedProjectId = $0 },
                selectSession: { host.selectSession($0) },
                openInactiveSession: { host.selectSession($0) }
            ),
            sessionRow: { session, _ in sessionRowButton(for: session) },
            projectRow: { project, aggregate in projectRowButton(for: project, aggregate: aggregate) },
            projectHeader: { project in
                // What is worth seeing at a glance; the context, the root
                // folder and the knowledge base are behind the ⓘ button.
                let connection = planConnection(of: project.id)
                ForEach(connection.openPlans(of: project.id), id: \.number) { plan in
                    Button {
                        // The plan screen opens on this plan, now or once the plans arrive.
                        connection.projectData.planSelection.request(number: plan.number, in: project.id)
                        navigation?.open(.plan(project: project.id))
                    } label: {
                        ProjectPlanCard(plan: plan)
                    }
                    .buttonStyle(.plain)
                }
            },
            engineSections: grouped ? services.projectSections(
                host: host, projects: projects, sessions: sessions, running: Set(appState.runningSessionIds),
                sidebar: false, open: openKoe) : []
        )
        .refreshable {
            host.connectIfNeeded()
        }

        if let project {
            list.projectToolbar(for: project, navigation: navigation)
            // The project's open plans, over its sessions, come from the engine while it is on
            // screen (`plan.list` and its events), as on Android.
            .onAppear { planConnection(of: project.id).projectData.holdPlans(project.id) }
            .onChange(of: project.id) { left, shown in
                planConnection(of: left).projectData.releasePlans(left)
                planConnection(of: shown).projectData.holdPlans(shown)
            }
            .onDisappear { planConnection(of: project.id).projectData.releasePlans(project.id) }
        } else {
            list
        }
    }

    /// The plans of a project are its own engine's.
    private func planConnection(of projectId: UUID) -> HostConnection {
        services.activeHost.connection(forProject: projectId) ?? host
    }

    // MARK: - Rows

    private func projectRowButton(
        for project: ProjectSummary,
        aggregate: SidebarIndex<SessionSnapshot>.ProjectAggregate
    ) -> some View {
        // The most urgent state of the project's running sessions, from the local snapshots;
        // green when what runs has no snapshot.
        let statusDot = aggregate.runningIds.isEmpty
            ? nil
            : (appState.aggregatedStatusColor(forSessions: aggregate.runningIds) ?? .green)
        return Button {
            selectedProjectId = project.id
        } label: {
            ProjectRowView(
                project: project,
                sessionCount: aggregate.sessionCount,
                statusDotColor: services.projectDot(project.id, statusDot),
                bell: EngineWaitingBoard.shared.bell(of: aggregate.sessions),
                style: .card,
                engineName: grouped ? nil : services.rowEngineName(project: project.id)
            )
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 16)
    }

    /// A session's glass card. The project's main session wears its icon.
    private func sessionRowButton(for session: SessionSnapshot) -> some View {
        let project = appState.projects.first { $0.mainSessionId == session.id }
        return Button {
            host.selectSession(session.id)
        } label: {
            SessionRowView(
                data: SessionRowData(
                    id: session.id,
                    name: session.name,
                    path: session.path,
                    isRunning: session.isRunning,
                    isSelected: session.id == appState.activeSessionId,
                    statusColor: services.sessionDot(session.id, session.sessionStatusColor),
                    bell: EngineWaitingBoard.shared.bell(of: [session]),
                    agent: SessionRowAgent(session.agent, in: agentCatalog(of: session.id))
                )
                .withEngine(grouped ? nil : services.rowEngineName(session: session.id))
                .withLastMessage(appState.sessionLastMessages[session.id])
                .withKoeFootprint(session.hasKoeFootprint),
                style: .card,
                projectIcon: project.map { ProjectIconView(project: $0, size: 22) }
            )
        }
        .buttonStyle(.plain)
        .sessionRowMenu(sessionId: session.id, name: session.name, actions: rowActions(for: session), host: host)
        .padding(.horizontal, 16)
    }

    /// The agents of the session's own engine, which name its agent.
    private func agentCatalog(of sessionId: UUID) -> EngineAgentCatalogList {
        (services.activeHost.connection(forSession: sessionId) ?? host).agentCatalog.list
    }

    private func rowActions(for session: SessionSnapshot) -> SessionRowActions {
        SessionRowActions(isRunning: session.isRunning, isOrchestrator: session.isOrchestrator,
                          hasKoeFootprint: session.hasKoeFootprint)
    }
}

private extension View {
    /// A project's toolbar: its processes and its information (context, root folder and
    /// knowledge base), each pushed onto the iPhone's stack.
    func projectToolbar(for project: ProjectSummary, navigation: PhoneNavigation?) -> some View {
        toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                // The icon itself says whether processes run (its colour) and how many (the
                // system's badge on its corner), with no chip of its own beside it.
                let running = project.processes.runningCount
                Button {
                    navigation?.open(.processes(project: project.id))
                } label: {
                    Image(systemName: "play.rectangle")
                }
                .tint(ProjectProcessStateStyle.tint(project.processes))
                .badge(running)
                .accessibilityLabel(L10n.projectTabProcesses)
                .accessibilityValue(running > 0 ? L10n.processesRunning(count: running) : "")
            }
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    navigation?.open(.projectContext(project: project.id))
                } label: {
                    Image(systemName: "info.circle")
                }
                .accessibilityLabel(L10n.projectContext)
            }
        }
    }
}

extension iOSServices {
    /// Keep the original choice even when the list is filtered to another engine.
    func pinnedKoeOwner(fallback: HostConnection) -> HostConnection {
        appState.sessionListRows.orchestrator.flatMap { activeHost.connection(forSession: $0.id) } ?? fallback
    }

    var groupsProjects: Bool { shownEngineFilter == nil && activeHost.listsSeveralEngines }

    func projectSections<Row: SessionListItem>(
        host: HostConnection, projects: [ProjectSummary], sessions: [Row], running: Set<UUID>,
        sidebar: Bool, open: @escaping (UUID) -> Void
    ) -> [SessionListEngineSection<Row>] {
        let pinned = pinnedKoeOwner(fallback: host)
        let listed = activeHost.listedEngineIds
        return macRegistry.visibleMacs.compactMap { mac in
            guard listed.contains(mac.id), let owner = activeHost.connections[mac.id] else { return nil }
            let own = projects.filter { (appState.projectEngines[$0.id] ?? host.engineId) == mac.id }
            let rows = sessions.filter { (appState.sessionEngines[$0.id] ?? host.engineId) == mac.id }
            let index = SidebarIndex(projects: own.map { (id: $0.id, mainSessionId: $0.mainSessionId) },
                                     sessions: rows, runningIds: running.intersection(rows.map(\.id)))
            let band = owner !== pinned && owner.hasWelcomed
                ? AnyView(EngineKoeBand(host: owner, sidebar: sidebar, openSession: open))
                : nil
            guard band != nil || !own.isEmpty || !index.orphans.isEmpty else { return nil }
            return SessionListEngineSection(id: mac.id, projects: own, index: index, koeBand: band,
                header: AnyView(EngineNameTag(name: engineName(mac.id)).font(.caption).foregroundStyle(.secondary)))
        }
    }
}

struct MobileKoeBand: View {
    @Environment(iOSServices.self) private var services
    let host: HostConnection
    var sidebar = false
    let openSession: (UUID) -> Void

    var body: some View {
        let owner = services.pinnedKoeOwner(fallback: host)
        if owner.hasWelcomed {
            EngineKoeBand(host: owner, sidebar: sidebar, openSession: openSession)
                .id(owner.engineId)
        }
    }
}

private struct EngineKoeBand: View {
    @Environment(AppState.self) private var appState
    @Environment(iOSServices.self) private var services
    @Environment(\.phoneNavigation) private var navigation
    @State private var opening = KoeBandOpening()
    @State private var showingAbout = false
    @State private var showingLog = false
    let host: HostConnection
    let sidebar: Bool
    let openSession: (UUID) -> Void

    var body: some View {
        let owner = host
        let koe = appState.sessionListRows.first {
            $0.isOrchestrator && (services.activeHost.connection(forSession: $0.id) ?? services.activeHost.connection) === owner
        }
        let data = OrchestratorBandData(
            exists: koe != nil, isRunning: koe?.isRunning ?? false,
            isSelected: koe != nil && koe?.id == appState.activeSessionId,
            statusColor: koe.map { services.sessionDot($0.id, SessionStatusColor(rawValue: $0.statusColor) ?? .gray) } ?? .gray,
            bell: koe.flatMap { EngineWaitingBoard.shared.bell(of: [$0]) })
        let menu = KoeMenuEntries(
            isPaused: owner.koePaused,
            setPaused: koe != nil && owner.isConnected ? { owner.setKoePaused($0) } : nil,
            openLog: {
                if let id = owner.engineId { services.activeHost.focus(id) }
                if let navigation { navigation.open(.autonomyLog) } else { showingLog = true }
            },
            openKnowledge: navigation != nil ? {
                if let id = owner.engineId { services.activeHost.focus(id) }
                navigation?.open(.globalKnowledge)
            } : nil,
            openAbout: {
                if let navigation { navigation.open(.aboutKoe) } else { showingAbout = true }
            })
        let action: () -> Void = {
            Task {
                await opening.open(existing: koe?.id, ensure: { try await owner.ensureKoe() }) { id in
                    if let engine = owner.engineId { services.activeHost.focus(engine) }
                    openSession(id)
                }
            }
        }
        Group {
            if sidebar {
                OrchestratorBandView(data: data, menu: { KoeMenuButton(entries: menu) }, action: action)
            } else {
                KoeCapsule(data: data, menu: menu, action: action)
                    .padding(.horizontal, 16).padding(.top, 8).padding(.bottom, 4)
            }
        }
        .disabled(opening.pending || (koe == nil && !owner.isConnected))
        .contextMenu { KoeMenuContent(entries: menu) }
        .sheet(isPresented: $showingAbout) { AboutKoeView() }
        .sheet(isPresented: $showingLog) { AutonomyLogScreen { openSession($0) } }
        .homeAskKoeFailureAlert($opening.failure)
    }
}

/// Koe at the foot of the iPhone's list: a Liquid Glass capsule floating over it, as the
/// system's mini players. The fox, Koe's name with its state's dot and, when Koe needs the
/// user, the bell; at its right end, the «⋯» of Koe's menu. The glass is the
/// system's (`glassEffect`), tinted while Koe's chat is the open one.
///
/// The «⋯» goes over the glass, not inside it: a menu opens out of the glass that holds its
/// button and turns it into the menu, so inside it the whole capsule would become the menu.
/// Over it, only the «⋯» does, and the capsule stays.
private struct KoeCapsule: View {
    let data: OrchestratorBandData
    let menu: KoeMenuEntries
    let action: () -> Void

    /// The room the «⋯» takes at the capsule's right end: its gap, its side and its margin.
    private static let menuRoom: CGFloat = 4 + KoeMenuButton.side + menuMargin
    private static let menuMargin: CGFloat = 12

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                KoePixelView(fitting: 28)
                Text(L10n.orchestratorSessionName)
                    .font(.body.weight(data.isRunning ? .semibold : .regular))
                    .lineLimit(1)
                Circle()
                    .fill(data.statusColor)
                    .frame(width: 8, height: 8)
                    .accessibilityHidden(true)
                Spacer(minLength: 0)
                if let bell = data.bell {
                    Image(systemName: "bell.badge.fill")
                        .font(.subheadline)
                        .foregroundStyle(.orange)
                        .pulseOnAppear()
                        .accessibilityLabel(Text(bell.label))
                }
            }
            .padding(.leading, 18)
            .frame(maxWidth: .infinity, minHeight: 56, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.trailing, Self.menuRoom)
        .glassEffect(glass, in: .capsule)
        .overlay(alignment: .trailing) {
            KoeMenuButton(entries: menu)
                .padding(.trailing, Self.menuMargin)
        }
    }

    private var glass: Glass {
        data.isSelected ? .regular.tint(Color.accentColor.opacity(0.25)).interactive() : .regular.interactive()
    }
}

// MARK: - Project Plan Card (Level 2)

/// An open plan of the project at a glance; orange when it needs the user. A tap opens it.
private struct ProjectPlanCard: View {
    let plan: ProjectPlanSummary

    private var needsAttention: Bool { plan.status == .needsAttention }

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: needsAttention ? "exclamationmark.circle.fill" : "point.3.connected.trianglepath.dotted")
                .font(.title3)
                .foregroundStyle(needsAttention ? Color.orange : Color.accentColor)
            VStack(alignment: .leading, spacing: 3) {
                Text(L10n.planChip(plan.title, L10n.planStatus(plan.status)))
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(needsAttention ? Color.orange : Color.primary)
                    .lineLimit(2)
                if plan.total > 0 {
                    Text(L10n.planStepsProgress(done: plan.done, total: plan.total))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 0)
            // It opens the plan.
            Image(systemName: "chevron.right")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.tertiary)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
        .modifier(GlassEffectRectModifier(tint: needsAttention ? Color.orange.opacity(0.15) : nil, cornerRadius: 12))
        .padding(.horizontal, 16)
    }
}

// MARK: - Project Context Screen

/// The project's Contexto, pushed from the ⓘ of its page: root folder, then the knowledge
/// browser in its narrow layout, led by the context. Reads the project from the live `appState.projects`, so external
/// changes reach the screen while it is open. Leaving with changes asks first.
struct ProjectContextScreen: View {
    @Environment(AppState.self) private var appState
    @Environment(\.dismiss) private var dismiss
    let projectId: UUID
    let canSave: Bool
    let onSave: (String) -> Void

    @State private var draft = ProjectContextDraft()
    @State private var knowledgeState = KnowledgeBrowserState()

    var body: some View {
        AdaptiveScreen(L10n.projectTabContext, hasChanges: hasChanges) {
            Group {
                if let project = appState.projects.first(where: { $0.id == projectId }) {
                    VStack(alignment: .leading, spacing: 16) {
                        // Absolute Mac path: tildeAbbreviatedPath would use the iPhone's home.
                        ProjectRootFolderRow(path: project.rootDirectory)
                        knowledgeBrowser(project)
                    }
                    .padding()
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
    }

    private var hasChanges: Bool {
        draft.hasChanges || knowledgeState.draft?.hasChanges == true
    }

    private func knowledgeBrowser(_ project: ProjectSummary) -> some View {
        RemoteKnowledgeBrowser(
            scope: .project(project.id),
            state: $knowledgeState,
            pinned: KnowledgePinnedItem(
                row: ProjectContextKnowledgeRow(context: project.context, isEditing: draft.isEditing),
                detail: ProjectContextPane(
                    draft: $draft,
                    context: project.context,
                    change: project.contextChange,
                    canSave: canSave,
                    // Memoised rows: `sessions` changes with every event.
                    runningSessionCount: appState.sessionListRows.filter { $0.projectId == project.id && $0.isRunning }.count,
                    save: onSave
                )
            ),
            footnote: L10n.knowledgeGlobalFootnoteIphone
        )
    }
}

#if DEBUG
#Preview("Plan card") {
    ZStack {
        AppBackground()
        VStack(spacing: 12) {
            ProjectPlanCard(plan: ProjectPlanSummary(number: 3, title: "Migración a la API nueva", status: .running, done: 4, total: 9))
            ProjectPlanCard(plan: ProjectPlanSummary(number: 4, title: "Pagos", status: .needsAttention, done: 1, total: 6))
        }
    }
}

#Preview("Context screen") {
    let project = ProjectSummary(
        id: UUID(),
        name: "koe",
        color: "blue",
        icon: "folder.fill",
        context: "App de voz.\nCliente: interno.\n\nCaracteres especiales: á ñ 👩‍💻 🇪🇸 < > & \""
    )
    let state = AppState()
    state.projects = [project]
    return NavigationStack {
        ProjectContextScreen(projectId: project.id, canSave: true, onSave: { _ in })
            .pushedScreen()
    }
    .environment(state)
}
#endif
