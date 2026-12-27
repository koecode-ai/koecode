// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The iPad sidebar: the shared session list (Shared/Views/SessionList.swift)
// or the settings categories, Koe's band, the Mac's connection and the
// settings button.

import SwiftUI

struct iPadSidebarView: View {
    @Environment(HostConnection.self) private var host
    @Environment(AppState.self) private var appState
    @Environment(ActionDispatcher.self) private var actionDispatcher
    @Environment(iOSServices.self) private var services

    /// Settings or the sessions, and the section shown: the window's stack (`AppNavigation`).
    @Environment(\.appNavigation) private var navigation
    @Binding var selectedProjectId: UUID?
    let deviceConnectionState: DeviceConnectionState
    let openSession: (UUID) -> Void

    @AppStorage("sessionListFilter") private var filterRaw: String = SharedSessionListFilter.projects.rawValue
    @State private var selection: UUID?
    @State private var showingNewSession: Bool = {
        #if DEBUG
        ScreenshotDemo.showsNewSession
        #else
        false
        #endif
    }()

    private var filter: Binding<SharedSessionListFilter> {
        Binding(
            get: { SharedSessionListFilter(rawValue: filterRaw) ?? .projects },
            set: { filterRaw = $0.rawValue }
        )
    }

    var body: some View {
        // Memoised in AppState: reassigned only when a row changes. Nothing
        // here may read `appState.sessions` or `sortedSessions`: the sidebar
        // would then run again on every event.
        // The engine chosen on the strip, if any: its sessions alone. The orchestrator's band
        // keeps reading every engine's rows.
        let rows = appState.sessionListRows
        let sessions = rows.filter { services.listShows(session: $0.id) }
        VStack(spacing: 0) {
            SessionListHeader(
                isSettings: navigation.stack.isInSettings,
                isInProject: selectedProjectId != nil,
                filter: filter,
                onBack: { selectedProjectId = nil }
            ) {
                if !navigation.stack.isInSettings {
                    Button {
                        showingNewSession = true
                    } label: {
                        Image(systemName: "plus")
                    }
                    .buttonStyle(.borderless)
                    .disabled(!services.activeHost.isAnyConnected)
                    .accessibilityLabel(L10n.newSession)
                }
            }

            Divider()

            if !navigation.stack.isInSettings {
                EngineStatusStrip(projectId: selectedProjectId)
                sessionList(sessions)
                Divider()
                MobileKoeBand(host: host, sidebar: true, openSession: openSession)
            } else {
                settingsCategories
            }

            Divider()

            footer
        }
        .sheet(isPresented: $showingNewSession) {
            NewSessionSheet(host: host, initialProjectId: selectedProjectId, onCreated: openSession)
        }
    }

    // MARK: - Sessions

    private func sessionList(_ sessions: [SessionSummary]) -> some View {
        let projects = appState.projects.filter { services.listShows(project: $0.id) }
        let grouped = filter.wrappedValue == .projects && selectedProjectId == nil && services.groupsProjects
        return SessionList(
            style: .sidebar,
            projects: projects,
            index: SidebarIndex(projects: projects, sessions: sessions, isRunning: \.isRunning),
            filter: filter.wrappedValue,
            project: selectedProjectId.flatMap { id in appState.projects.first { $0.id == id } },
            activeSessionId: appState.activeSessionId,
            selection: $selection,
            actions: SessionListActions(
                // Entering a project only shows its sessions, as on the Mac:
                // the user picks one, browsing never launches an agent.
                selectProject: { selectedProjectId = $0 },
                selectSession: { id in
                    if sessions.contains(where: { $0.id == id }) { openSession(id) }
                },
                openInactiveSession: openSession
            ),
            sessionRow: { session, inactiveMenu in
                SessionRowView(
                    data: SessionRowData(
                        id: session.id,
                        name: session.name,
                        path: session.path,
                        isRunning: session.isRunning,
                        isSelected: session.id == appState.activeSessionId,
                        statusColor: services.sessionDot(session.id, SessionStatusColor(rawValue: session.statusColor) ?? .gray),
                        bell: EngineWaitingBoard.shared.bell(of: [session]),
                        agent: SessionRowAgent(session.agent, in: agentCatalog(of: session.id))
                    ).withEngine(grouped ? nil : services.rowEngineName(session: session.id))
                        .withKoeFootprint(session.hasKoeFootprint),
                    // The project's main session wears its icon.
                    projectIcon: appState.projects.first { $0.mainSessionId == session.id }
                        .map { ProjectIconView(project: $0, size: 20) },
                    nameAccessory: { inactiveMenu }
                )
                .sessionRowMenu(sessionId: session.id, name: session.name, actions: rowActions(session), host: host)
            },
            projectRow: { project, aggregate in
                ProjectRowView(
                    project: project,
                    sessionCount: aggregate.sessionCount,
                    // Aggregated per project in AppState and reassigned only
                    // when it changes; green while a session runs without one.
                    statusDotColor: services.projectDot(project.id, appState.projectStatusDots[project.id] ?? (aggregate.hasRunning ? .green : nil)),
                    bell: EngineWaitingBoard.shared.bell(of: aggregate.sessions),
                    engineName: grouped ? nil : services.rowEngineName(project: project.id)
                )
                .onTapGesture {
                    selectedProjectId = project.id
                }
            },
            projectHeader: { _ in EmptyView() },
            engineSections: grouped ? services.projectSections(
                host: host, projects: projects, sessions: sessions, running: Set(appState.runningSessionIds),
                sidebar: true, open: openSession) : []
        )
    }

    /// The agents of the session's own engine, which name its agent.
    private func agentCatalog(of sessionId: UUID) -> EngineAgentCatalogList {
        (services.activeHost.connection(forSession: sessionId) ?? host).agentCatalog.list
    }

    private func rowActions(_ session: SessionSummary) -> SessionRowActions {
        SessionRowActions(isRunning: session.isRunning, isOrchestrator: session.isOrchestrator,
                          hasKoeFootprint: session.hasKoeFootprint)
    }

    // MARK: - Settings

    private var settingsCategories: some View {
        List {
            ForEach(SettingsCategory.groups, id: \.self) { group in
                Section {
                    ForEach(group) { category in
                        Button {
                            navigation.stack.section(category)
                        } label: {
                            HStack {
                                Label(category.title, systemImage: category.icon)
                                Spacer()
                                if category == .account { AccountMenuStatus() }
                                if navigation.stack.section == category {
                                    Image(systemName: "checkmark")
                                        .foregroundColor(.accentColor)
                                }
                            }
                        }
                        .foregroundColor(.primary)
                    }
                }
            }
        }
        .listStyle(.sidebar)
    }

    // MARK: - Footer

    private var footer: some View {
        VStack(spacing: 4) {
            DeviceConnectionIndicator(
                state: deviceConnectionState,
                icon: "laptopcomputer",
                onTap: {
                    // A link: back returns to what was on screen.
                    navigation.stack.push(.section(.engines))
                }
            )

            // In Settings there is no «Settings» row: leaving is the island's back button.
            if !navigation.stack.isInSettings {
            Button {
                navigation.stack.open()
            } label: {
                HStack {
                    Image(systemName: "gearshape")
                    Text(L10n.settings)
                    Spacer()
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .cornerRadius(6)
            }
            .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 8)
    }
}
