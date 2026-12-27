// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac sidebar: the shared session list (Shared/Views/SessionList.swift)
// or the settings categories, the engines' Koes and the bottom buttons.

import KoeWire
import SwiftUI

struct MacSidebarView: View {
    var openPanels: MacOpenPanels
    @Environment(MacOSServices.self) var macOSServices

    private var appState: AppState { macOSServices.appState }
    /// The own engine's sessions and projects.
    private var index: SidebarIndex<SessionSnapshot> { openPanels.sidebar.index }
    private var localProjects: [ProjectSummary] { openPanels.sidebar.projects }
    private var engines: MacEngines { macOSServices.macEngines }

    /// The remote engines' groups; the local one comes from `MacOpenPanels` as always.
    private var groups: MacSidebarGroups {
        engines.sidebarGroups(local: EngineSidebarSource(
            key: MacEngines.localKey, isLocal: true,
            // The name the rest of the window gives the local engine (notifications, a remote
            // engine's name that clashes with it), `MacOpenPanels`'s until the app sets it.
            name: engines.localEngineName() ?? openPanels.actions.localEngineDisplayName, state: macOSServices.engineService.presentation.liveState,
            projects: [], sessions: []))
    }

    var currentMode: ContentView.DetailView
    /// The section of Settings shown, a view of the window's stack (`AppNavigation`): the rows of
    /// Settings' sidebar change it in place. A link to a section is pushed (`navigation`).
    @Binding var settingsSection: SettingsCategory
    @Environment(\.appNavigation) private var navigation
    var onSettingsTapped: () -> Void
    var onSessionTapped: () -> Void
    var onSessionReselected: () -> Void = {}
    /// «New session»; inside a remote project, that project, whose engine it is made on.
    var onNewSession: (EngineProjectRef?) -> Void
    var onShowProject: (UUID) -> Void
    /// Grows with each «Create your first project» of the home: the sidebar's «New project».
    var newProjectRequests = 0

    @State private var selection: UUID?
    @State private var showPairingSheet = false
    @State private var showingNewProject = false
    /// The remote project whose sessions the sidebar shows (a project id may be another
    /// engine's too, so it goes with its engine; `selectedProjectId` stays the local one's).
    @State private var remoteProject: EngineProjectRef?
    @Environment(\.macNoticeRouter) private var router
    @AppStorage("sessionListFilter") private var filterRaw: String = SharedSessionListFilter.projects.rawValue
    @AppStorage(FoldedEngines.defaultsKey) private var folded = FoldedEngines()
    /// Where the sidebar ends and where its list's rows do, in the window: a scroller that takes
    /// its own room moves the rows, and the Koes under them follow.
    @State private var sidebarEnd: CGFloat = 0
    @State private var rowsEnd: CGFloat?

    private var localConnected: Bool { macOSServices.engineService.presentation.liveState.isConnected }

    private var filter: Binding<SharedSessionListFilter> {
        Binding(
            get: { SharedSessionListFilter(rawValue: filterRaw) ?? .projects },
            set: { filterRaw = $0.rawValue }
        )
    }

    var body: some View {
        VStack(spacing: 0) {
            SessionListHeader(
                isSettings: currentMode == .settings,
                isInProject: openPanels.sidebar.selectedProjectId != nil || remoteProject != nil,
                filter: filter,
                onBack: {
                    selection = nil
                    remoteProject = nil
                    openPanels.sidebar.selectedProjectId = nil
                }
            ) {
                if openPanels.sidebar.selectedProjectId != nil || remoteProject != nil {
                    // Inside a project, + makes a session there, on its engine, without asking.
                    Button {
                        onNewSession(remoteProject)
                    } label: {
                        Image(systemName: "plus")
                            .font(.headline)
                            .foregroundColor(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help(L10n.newSession)
                    .disabled(!(remoteProject.map { groups.group($0.engine)?.isEnabled == true } ?? localConnected))
                } else {
                    Menu {
                        Button {
                            onNewSession(nil)
                        } label: {
                            Label(L10n.newSession, systemImage: "terminal")
                        }
                        Button {
                            showingNewProject = true
                        } label: {
                            Label(L10n.newProject, systemImage: "folder.badge.plus")
                        }
                    } label: {
                        Image(systemName: "plus")
                            .font(.headline)
                            .foregroundColor(.secondary)
                    }
                    .menuStyle(.borderlessButton)
                    .menuIndicator(.hidden)
                }
            }

            Divider()

            if currentMode != .settings {
                sessionsListContent
                koeBands
            } else {
                settingsCategoriesContent
            }

            Divider()

            // Botones inferiores (siempre visibles)
            SidebarBottomView(
                showPairingSheet: $showPairingSheet,
                onSettingsTapped: onSettingsTapped,
                isSettingsMode: currentMode == .settings
            )
        }
        .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxX } action: { sidebarEnd = $0 }
        .onChange(of: currentMode) { _, mode in
            // No session row is highlighted on a rootless project's page, so
            // tapping the active session registers as a selection change and
            // returns to it.
            if case .project = mode {
                selection = nil
            } else if mode == .terminal {
                selection = openPanels.selection.activeSessionId
            }
        }
        // A forgotten engine, or a session or project its engine no longer has, leaves the
        // window; an offline engine's stay visible.
        .onChange(of: groups) { _, groups in
            engines.dropStaleSelection(in: groups)
            if let remoteProject, groups.isStale(remoteProject) { self.remoteProject = nil }
        }
        .onChange(of: newProjectRequests) { _, _ in showingNewProject = true }
        .sheet(isPresented: $showingNewProject) {
            NewProjectView(openPanels: openPanels, engines: engines,
                           startEngine: engines.displayedRemoteSession?.engine,
                           onShowAgents: {
                               navigation.stack.push(.section(.agent))
                           }) { id, _ in
                enterProject(id, openMain: true)
            } onRemoteCreated: { ref, mainSession in
                // Its main session opens, and its row comes with the engine's next event.
                engines.openSession(mainSession, engine: ref.engine)
                onSessionTapped()
            }
        }
    }

    // MARK: - Sessions

    private var sessionsListContent: some View {
        let groups = groups
        let shownRemote = remoteProject.flatMap { ref in
            groups.group(ref.engine).flatMap { group in
                group.projects.first { $0.id == ref.project }.map { (group, $0) }
            }
        }
        return SessionList(
            style: .sidebar,
            projects: localProjects,
            index: shownRemote?.0.index ?? index,
            filter: filter.wrappedValue,
            project: shownRemote?.1
                ?? openPanels.sidebar.selectedProjectId.flatMap { id in localProjects.first { $0.id == id } },
            activeSessionId: openPanels.selection.activeSessionId,
            selection: $selection,
            actions: SessionListActions(
                // A project: the sidebar goes into its sessions.
                selectProject: { enterProject($0) },
                selectSession: { id in
                    if let group = groups.group(ofSession: id), !group.isLocal {
                        openRemoteSession(id, in: group)
                    } else if let config = openPanels.sidebar.sessions.first(where: { $0.id == id }) {
                        openSessionFromList(config)
                    }
                },
                openInactiveSession: { id in
                    if let group = groups.group(ofSession: id), !group.isLocal {
                        openRemoteSession(id, in: group)
                    } else if let config = openPanels.sidebar.sessions.first(where: { $0.id == id }) {
                        openSessionFromList(config)
                    }
                },
                moveProjects: localConnected ? { openPanels.actions.projectActions.moveProjects(from: $0, to: $1) } : nil,
                moveSessions: shownRemote?.0.isEnabled == false ? nil : { source, destination, projectId in
                    if let (group, _) = shownRemote {
                        let aggregate = group.index.aggregate(for: projectId)
                        engines.moveSessions(of: group.id, ids: aggregate.others.map(\.id), from: source, to: destination)
                    } else {
                        openPanels.sidebar.moveSessions(from: source, to: destination, in: projectId)
                    }
                }
            ),
            sessionRow: { config, inactiveMenu in
                Group {
                    if let group = groups.group(ofSession: config.id), !group.isLocal {
                        remoteSessionRow(config, in: group) { inactiveMenu }
                    } else {
                        sessionRow(config, isRunning: index.isRunning(config.id)) { inactiveMenu }
                    }
                }
                // AppKit's outline takes the click even when List selection stays the same.
                .background {
                    if currentMode == .terminal && engines.shownSessionId == config.id {
                        PanelPressTracker(onPress: { _ in onSessionReselected() }, primaryOnly: true)
                    }
                }
                .modifier(rowsEndReader)
            },
            projectRow: { project, aggregate in
                ProjectRowView(
                    project: project,
                    sessionCount: aggregate.sessionCount,
                    processes: macOSServices.processSummaries(for: project)
                ) {
                    projectStatus(aggregate, engine: macOSServices.engineService.presentation)
                }
                .macProjectContextMenu(project: project, openPanels: openPanels)
                .modifier(rowsEndReader)
            },
            projectHeader: { _ in EmptyView() },
            engineSections: groups.showsHeaders || macOSServices.engineService.presentation.notice != nil ? engineSections(groups) : []
        )
    }

    // MARK: - Engines

    private var rowsEndReader: SidebarRowsEndReader {
        SidebarRowsEndReader { rowsEnd = $0 }
    }

    /// One section per engine while there are several, each under its machine's card: the local one
    /// first, then each remote engine's own. An engine alone heads its list
    /// only while it has something to say, with a plain header that does not fold.
    private func engineSections(_ groups: MacSidebarGroups) -> [SessionListEngineSection<SessionSnapshot>] {
        groups.groups.map { group in
            let tint = engines.color(of: group.id)?.tint
            let presentation = group.isLocal ? macOSServices.engineService.presentation
                : engines.remotePresentation(for: group.id)
            let isFolded = groups.showsHeaders ? folded.ids.contains(group.id) : nil
            let engineHeader = MacEngineGroupHeader(
                name: group.name, isLocal: group.isLocal, state: group.state,
                machine: engines.machine(of: group.id), tint: tint, notice: presentation.notice,
                actions: router?.actions(group.id, name: group.name), isCard: isFolded != nil)
            let header = if let isFolded {
                AnyView(MacEngineCard(header: engineHeader, isFolded: isFolded, sessions: hiddenSessions(in: group)) {
                    folded.toggle(group.id, listed: groups.groups.map(\.id))
                }
                .modifier(rowsEndReader))
            } else {
                AnyView(engineHeader)
            }
            if group.isLocal {
                return SessionListEngineSection(
                    id: group.id, projects: localProjects, index: index,
                    header: header, isFolded: isFolded,
                    moveProjects: localConnected ? { openPanels.actions.projectActions.moveProjects(from: $0, to: $1) } : nil)
            }
            let engineKey = group.id
            let projectIds = group.projects.map(\.id)
            return SessionListEngineSection(
                id: group.id, projects: group.projects, index: group.index,
                header: header, isFolded: isFolded,
                projectRow: { project, aggregate in AnyView(remoteProjectRow(project, aggregate, in: group)) },
                moveProjects: group.isEnabled
                    ? { engines.moveProjects(of: engineKey, ids: projectIds, from: $0, to: $1) }
                    : nil)
        }
    }

    /// The sessions a folded card hides: not Koe, whose band is always in sight.
    private func hiddenSessions(in group: MacSidebarGroups.Group) -> [ObservedSession] {
        let ids = group.isLocal ? Set(openPanels.sidebar.sessions.filter { !$0.isOrchestrator }.map(\.id))
            : group.sessionIds.subtracting([group.koe?.id].compactMap { $0 })
        return ids.map { appState.observedSession(for: $0) }
    }

    /// The bell and the dot of a project's row, on this engine or a remote one.
    private func projectStatus(_ aggregate: SidebarIndex<SessionSnapshot>.ProjectAggregate,
                               engine: EnginePresentation) -> ProjectStatusDot {
        ProjectStatusDot(engine: engine, sessions: aggregate.sessions.map { appState.observedSession(for: $0.id) },
                         running: aggregate.runningIds.map { appState.observedSession(for: $0) })
    }

    /// A remote project's row: its loaded sessions remain browsable offline.
    private func remoteProjectRow(_ project: ProjectSummary,
                                  _ aggregate: SidebarIndex<SessionSnapshot>.ProjectAggregate,
                                  in group: MacSidebarGroups.Group) -> some View {
        let ref = EngineProjectRef(engine: group.id, project: project.id)
        return ProjectRowView(project: project, sessionCount: aggregate.sessionCount, processes: []) {
            projectStatus(aggregate, engine: engines.remotePresentation(for: group.id))
        }
        .contentShape(Rectangle())
        .onTapGesture {
            selection = nil
            openPanels.sidebar.selectedProjectId = nil
            remoteProject = ref
        }
        .modifier(rowsEndReader)
    }

    /// A remote session's row: its state live from its engine's events,
    /// without its menu while the engine is offline.
    private func remoteSessionRow<NameAccessory: View>(
        _ config: SessionSnapshot,
        in group: MacSidebarGroups.Group,
        @ViewBuilder nameAccessory: () -> NameAccessory
    ) -> some View {
        let observed = appState.observedSession(for: config.id)
        let isRunning = group.index.isRunning(config.id)
        let mainOf = group.projects.first { $0.mainSessionId == config.id }
        return SessionRowView(
            data: SessionRowData(
                id: config.id,
                name: config.name,
                // A path of the engine's machine, never abbreviated with this Mac's home.
                path: config.workingDirectory.path,
                isRunning: isRunning,
                isSelected: openPanels.selection.activeSessionId == config.id,
                agent: SessionRowAgent(config.agent, in: openPanels.actions.agentCatalogList)
            ).withKoeFootprint(observed.hasKoeFootprint),
            projectIcon: mainOf.map { ProjectIconView(project: $0, size: 20) },
            nameAccessory: nameAccessory,
            statusIndicator: { SessionStatusDot(engine: engines.remotePresentation(for: group.id), observed: observed, isRunning: isRunning) }
        )
        .macRemoteSessionContextMenu(config: config, mainOf: mainOf?.id, isRunning: isRunning,
                                     isEnabled: group.isEnabled, observed: observed, engines: engines)
    }

    /// Selecting the cached session does not send an engine command.
    private func openRemoteSession(_ id: UUID, in group: MacSidebarGroups.Group) {
        engines.openSession(id, engine: group.id)
        onSessionTapped()
    }

    // MARK: - Koe

    private func offersKoe(_ group: MacSidebarGroups.Group) -> Bool {
        group.isLocal ? offersLocalKoe : engines.connection(for: group.id)?.hasWelcomed == true
    }

    /// Every engine's Koe, this Mac's first, pinned below every list. When they do not fit in half
    /// of what the list and they share, they scroll, so many engines leave the list its place.
    @ViewBuilder
    private var koeBands: some View {
        let offering = groups.groups.filter(offersKoe)
        if !offering.isEmpty {
            Divider()
            let bands = VStack(spacing: 0) {
                ForEach(offering) { koeBand(in: $0) }
            }
            .environment(\.sidebarRowsInset, rowsEnd.map { sidebarEnd - $0 } ?? EnvironmentValues().sidebarRowsInset)
            ViewThatFits(in: .vertical) {
                bands
                ScrollView { bands }.scrollIndicators(.never)
            }
        }
    }

    @ViewBuilder
    private func koeBand(in group: MacSidebarGroups.Group) -> some View {
        let symbol = engines.machine(of: group.id).symbol
        if group.isLocal {
            orchestratorBand(engineName: group.name, engineSymbol: symbol)
        } else if let koe = group.koe {
            MacRemoteKoeBand(
                engine: engines.remotePresentation(for: group.id), config: koe,
                observed: appState.observedSession(for: koe.id), isRunning: group.index.isRunning(koe.id),
                isEnabled: group.isEnabled,
                isSelected: openPanels.selection.activeSessionId == koe.id && currentMode == .terminal,
                engineName: group.name, engineSymbol: symbol, engines: engines
            ) {
                if currentMode == .terminal && engines.shownSessionId == koe.id {
                    onSessionReselected()
                } else {
                    openRemoteSession(koe.id, in: group)
                }
            }
        } else if let connection = engines.connection(for: group.id) {
            MissingKoeBand(host: connection, engineName: group.name, engineSymbol: symbol) {
                openRemoteSession($0, in: group)
            }
        }
    }

    private var offersLocalKoe: Bool {
        openPanels.engineHost?.hasWelcomed == true || openPanels.sidebar.sessions.orchestrator != nil
    }

    /// This Mac's band. Until its Koe exists, tapping the band creates it.
    private func orchestratorBand(engineName: String, engineSymbol: String) -> some View {
        let config = openPanels.sidebar.sessions.orchestrator
        return MacOrchestratorBand(
            engine: macOSServices.engineService.presentation,
            config: config,
            observed: config.map { appState.observedSession(for: $0.id) },
            isRunning: config.map { openPanels.sidebar.isRunning($0) } ?? false,
            isSelected: config != nil
                && openPanels.selection.activeSessionId == config?.id
                && currentMode == .terminal,
            engineName: engineName,
            engineSymbol: engineSymbol,
            openPanels: openPanels,
            decisions: macOSServices.localDecisions,
            openSession: openSessionFromList
        ) {
            if let config {
                if currentMode == .terminal && engines.shownSessionId == config.id {
                    onSessionReselected()
                } else {
                    openSessionFromList(config)
                }
            } else {
                guard macOSServices.engineService.state.isConnected else { return }
                openPanels.openOrchestrator()
                onSessionTapped()
            }
        }
    }

    /// Entering a project only shows its sessions: the user picks the one to
    /// open, so browsing a project never launches an agent (like the iPhone).
    /// `openMain` is for a project just created. Without a main session (no
    /// root yet) the detail asks for the folder.
    private func enterProject(_ projectId: UUID, openMain: Bool = false) {
        openPanels.sidebar.selectedProjectId = projectId
        guard let project = openPanels.sidebar.projects.first(where: { $0.id == projectId }),
              let main = openPanels.sidebar.mainSession(of: project) else {
            onShowProject(projectId)
            return
        }
        if openMain {
            openSessionFromList(main)
        } else {
            // The project's id is not a row of its list; leaving it selected
            // would swallow the next tap on the same project.
            selection = openPanels.selection.activeSessionId
        }
    }

    /// Selecting the already active session only switches the detail back to it
    /// (e.g. from a rootless project's page); `selectSession` would be a no-op cascade.
    private func openSessionFromList(_ config: SessionSnapshot) {
        if openPanels.selection.activeSessionId != config.id {
            guard openPanels.canSelectSession(config.id, connected: localConnected) else {
                selection = openPanels.selection.activeSessionId
                return
            }
            openPanels.selectSession(config)
            onSessionTapped()
        } else if currentMode != .terminal {
            onSessionTapped()
        }
    }

    // MARK: - Rows

    private func sessionRow(_ config: SessionSnapshot, isRunning: Bool) -> some View {
        sessionRow(config, isRunning: isRunning) { EmptyView() }
    }

    /// The shared session row; a project's main session wears its icon.
    private func sessionRow<NameAccessory: View>(
        _ config: SessionSnapshot,
        isRunning: Bool,
        @ViewBuilder nameAccessory: () -> NameAccessory
    ) -> some View {
        let observed = appState.observedSession(for: config.id)
        return SessionRowView(
            data: SessionRowData(
                id: config.id,
                name: config.name,
                path: config.workingDirectory.tildeAbbreviatedPath,
                isRunning: isRunning,
                isSelected: openPanels.selection.activeSessionId == config.id,
                agent: SessionRowAgent(config.agent, in: openPanels.actions.agentCatalogList)
            ).withKoeFootprint(observed.hasKoeFootprint),
            projectIcon: openPanels.sidebar.project(mainOf: config).map { ProjectIconView(project: $0, size: 20) },
            nameAccessory: nameAccessory,
            statusIndicator: { SessionStatusDot(engine: macOSServices.engineService.presentation, observed: observed, isRunning: isRunning) }
        )
        .macSessionContextMenu(config: config, isRunning: isRunning, observed: observed, openPanels: openPanels)
        .disabled(!openPanels.canSelectSession(config.id, connected: localConnected))
    }

    // MARK: - Settings Categories

    private var settingsCategoriesContent: some View {
        List(selection: $settingsSection) {
            // Room between the header and the list
            Section {} header: { Spacer().frame(height: 4) }

            ForEach(SettingsCategory.groups, id: \.self) { group in
                Section {
                    ForEach(group) { category in
                        SettingsCategoryRow(
                            category: category,
                            isSelected: settingsSection == category
                        )
                        .tag(category)
                    }
                }
            }
        }
        .listStyle(.sidebar)
    }
}

/// Reads where a row of the list ends.
private struct SidebarRowsEndReader: ViewModifier {
    let report: (CGFloat) -> Void

    func body(content: Content) -> some View {
        content.onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxX } action: { report($0) }
    }
}

/// The band of a remote engine whose Koe does not exist yet: pressing it creates it.
private struct MissingKoeBand: View {
    let host: HostConnection
    let engineName: String
    let engineSymbol: String
    let select: (UUID) -> Void
    @State private var opening = KoeBandOpening()

    var body: some View {
        OrchestratorBandView(
            data: .init(exists: false, isRunning: false, isSelected: false, engineName: engineName,
                        engineSymbol: engineSymbol),
            menu: { EmptyView() }
        ) {
            Task {
                await opening.open(existing: nil, ensure: { try await host.ensureKoe() }, select: select)
            }
        }
        .disabled(!host.isConnected || opening.pending)
        .homeAskKoeFailureAlert($opening.failure)
    }
}

/// A remote engine's Koe: its band, with its «⋯» while the engine is connected.
private struct MacRemoteKoeBand: View {
    let engine: EnginePresentation
    let config: SessionSnapshot
    let observed: ObservedSession
    let isRunning: Bool
    let isEnabled: Bool
    let isSelected: Bool
    let engineName: String
    let engineSymbol: String
    let engines: MacEngines
    let action: () -> Void

    @State private var showingLog = false

    var body: some View {
        OrchestratorBandView(
            data: OrchestratorBandData(
                exists: true,
                isRunning: isRunning,
                isSelected: isSelected,
                statusColor: engine.sessionStatusColor(isRunning ? observed.sessionStatusColor : .gray).color,
                bell: EngineWaitingBoard.shared.bell(of: [observed]),
                engineName: engineName,
                engineSymbol: engineSymbol
            ),
            menu: {
                if isEnabled {
                    KoeMenuButton(entries: engines.koeMenu(ofSession: config.id) { showingLog = true }, font: .callout)
                }
            },
            action: action
        )
        .macRemoteSessionContextMenu(config: config, mainOf: nil, isRunning: isRunning, isEnabled: isEnabled,
                                     observed: observed, engines: engines)
        .sheet(isPresented: $showingLog) {
            MacAutonomyLogSheet(remoteEngine: engines.engine(ofSession: config.id))
        }
    }
}

/// This Mac's Koe, with its context menu. Its live state (status
/// dot, bell, whether it can take a prompt) is read here, not in the sidebar.
private struct MacOrchestratorBand: View {
    let engine: EnginePresentation
    let config: SessionSnapshot?
    let observed: ObservedSession?
    let isRunning: Bool
    let isSelected: Bool
    /// The local engine's name, shown under «Koe» with this Mac's symbol.
    let engineName: String
    /// The symbol of this Mac (`MacEngines.machine(of:)` of the local engine).
    let engineSymbol: String
    let openPanels: MacOpenPanels
    /// The local engine's decisions, for Koe's pause.
    let decisions: EngineDecisionSource
    let openSession: (SessionSnapshot) -> Void
    let action: () -> Void

    @State private var showingCloseConfirm = false
    @State private var showingAboutKoe = false
    @State private var showingLog = false

    /// Koe's menu, behind the band's «⋯» and atop its context menu: «Pausar a Koe», «Lo que
    /// hizo Koe» and «Sobre Koe». The global knowledge is a tab of Koe's session.
    private var menuEntries: KoeMenuEntries {
        let decisions = decisions
        return KoeMenuEntries(isPaused: decisions.koePaused,
                              setPaused: engine.liveState.isConnected ? { decisions.setKoePaused($0) } : nil,
                              openLog: { showingLog = true }, openAbout: { showingAboutKoe = true })
    }

    var body: some View {
        OrchestratorBandView(
            data: OrchestratorBandData(
                exists: config != nil,
                isRunning: isRunning,
                isSelected: isSelected,
                statusColor: engine.sessionStatusColor(isRunning ? observed?.sessionStatusColor ?? .gray : .gray).color,
                bell: observed.flatMap { EngineWaitingBoard.shared.bell(of: [$0]) },
                errorMessage: openPanels.sessionLaunch.engineKoeError,
                engineName: engineName,
                engineSymbol: engineSymbol
            ),
            menu: { KoeMenuButton(entries: menuEntries, font: .callout) },
            action: action
        )
        .contextMenu {
            // Koe's menu, then what the band does with Koe's session.
            KoeMenuContent(entries: menuEntries)

            if let config, engine.liveState.isConnected {
                Divider()

                if isRunning {
                    Button {
                        if observed?.isWorking == true {
                            showingCloseConfirm = true
                        } else if let running = openPanels.runningSession(for: config) {
                            openPanels.closeSession(running)
                        }
                    } label: {
                        Label(L10n.closeSession, systemImage: "xmark.circle")
                    }
                }

                Button {
                    openPanels.actions.clearSession(config.id)
                } label: {
                    Label(L10n.clearContext, systemImage: "arrow.counterclockwise")
                }
                .disabled(observed?.canSpeak != true)
            }
        }
        .disabled(!(config.map { openPanels.canSelectSession($0.id, connected: engine.liveState.isConnected) }
            ?? engine.liveState.isConnected))
        .closeSessionConfirmation(isPresented: $showingCloseConfirm) {
            if let config, let running = openPanels.runningSession(for: config) {
                openPanels.closeSession(running)
            }
        }
        .sheet(isPresented: $showingAboutKoe) {
            AboutKoeView(memoryFolder: MacSessionLaunch.orchestratorDirectory.tildeAbbreviatedPath)
        }
        .sheet(isPresented: $showingLog) {
            MacAutonomyLogSheet(onOpenSession: openSession)
        }
    }
}

/// A remote engine's project, which the sidebar shows the sessions of.
struct EngineProjectRef: Equatable {
    let engine: UUID
    let project: UUID
}

extension MacSidebarGroups {
    /// A shown remote project the sidebar must leave: its engine has no group (forgotten), or
    /// it is connected and no longer has the project.
    func isStale(_ shown: EngineProjectRef) -> Bool {
        guard let group = group(shown.engine), !group.isLocal else { return true }
        return group.isEnabled && !group.projects.contains { $0.id == shown.project }
    }
}

/// A machine's card: its engine's header, with the dot in the rows' column, and an arrow. The card
/// is one button that folds its projects, but for the symbol and name of an engine not connected,
/// which open its notice. Folded, it carries the bell of what it hides.
private struct MacEngineCard: View {
    let header: MacEngineGroupHeader
    let isFolded: Bool
    let sessions: [ObservedSession]
    let toggle: () -> Void

    var body: some View {
        let header = header.bell(isFolded ? EngineWaitingBoard.shared.bell(of: sessions) : nil)
        HStack(spacing: 0) {
            if header.opensNotice {
                header.padding(.leading, Self.inset).layoutPriority(1)
            }
            Button(action: toggle) {
                HStack(spacing: ProjectRowLayout.spacing) {
                    header.foldPart
                    Image(systemName: isFolded ? "chevron.right" : "chevron.down")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .frame(width: SidebarRowEnd.width)
                        .frame(maxHeight: .infinity)
                        .help(label)
                }
                .padding(.leading, header.opensNotice ? ProjectRowLayout.spacing : Self.inset)
                .padding(.trailing, Self.inset)
                .contentShape(Rectangle())
                // The button has its own words, below.
                .accessibilityHidden(true)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(label)
            .accessibilityValue(isFolded ? L10n.collapsed : L10n.expanded)
            .overlay {
                // The button says only what it does; the engine and its state are read apart.
                if !header.opensNotice {
                    Color.clear
                        .allowsHitTesting(false)
                        .accessibilityElement()
                        .accessibilityLabel(header.name)
                        .accessibilityValue(header.spokenState)
                        .accessibilityAddTraits(.isHeader)
                        .accessibilitySortPriority(1)
                }
            }
        }
        .frame(height: 32)
        .background {
            // Translucent, as the sidebar under it, and with no border: half a point is lost on
            // some sides of a 1x screen.
            RoundedRectangle(cornerRadius: 8)
                .fill(.fill.tertiary)
        }
        .padding(.horizontal, -Self.overhang)
    }

    private static let inset = ProjectRowLayout.inset + overhang
    /// What the card stands out of the rows' content on each side.
    private static let overhang: CGFloat = 6

    private var label: String {
        isFolded ? L10n.engineGroupUnfold(name: header.name) : L10n.engineGroupFold(name: header.name)
    }
}

/// The header of an engine's group, discreet: the symbol of the kind of computer it runs on, its
/// name in grey and the dot of its live state (green connected, amber connecting, grey or red not
/// connected), whose text the pointer shows; no capsule, and the engine's colour only on the
/// symbol. The local engine's symbol says «Este equipo» under the pointer, which tells it apart
/// even when a remote engine has the same name. While a remote engine is not connected, the
/// pointer shows why and what to do, and a click opens its panel (`EngineNoticeButton`) with
/// the ways out. In a machine's card it fills the line, its parts in the columns of the rows below,
/// and only its symbol and name open the panel: the rest of the card folds.
private struct MacEngineGroupHeader: View {
    let name: String
    let isLocal: Bool
    let state: EngineLiveState
    let machine: EngineMachine
    /// The engine's colour (`MacEngines.color(of:)`), which tints its symbol; nil keeps it
    /// grey.
    let tint: Color?
    let notice: EngineConnectionNotice?
    let actions: EngineNoticeActions?
    let isCard: Bool
    /// The bell of the sessions its card hides.
    private(set) var bell: SessionBellReason?

    func bell(_ bell: SessionBellReason?) -> Self {
        var header = self
        header.bell = bell
        return header
    }

    var body: some View {
        HStack(spacing: 6) {
            if let notice, let actions {
                EngineNoticeButton(notice: notice, actions: actions, isHeader: true) {
                    pressable.frame(minHeight: 28).contentShape(Rectangle())
                }
                .id(actions.id)
                .help(notice.label(engine: name))
            } else if case .offline(let reason) = state, let reason, let actions {
                Button { actions(.details) } label: { pressable }
                    .buttonStyle(.plain)
                    .help(reason)
                    .accessibilityValue(reason)
            } else {
                tag
                    .help(state.text)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(name)
                    .accessibilityValue(spokenState)
                    .accessibilityAddTraits(.isHeader)
            }
            if !isCard { Spacer(minLength: 0) }
        }
        .textCase(nil)
        // The symbol starts where the rows' icons do.
        .padding(.leading, isCard ? 0 : SessionListEngineLayout.headerInset)
        // More room above each engine than between its rows, so the groups read apart.
        .padding(.top, isCard ? 0 : 6)
    }

    private var partSpacing: CGFloat { isCard ? ProjectRowLayout.spacing : 5 }

    private var tag: some View {
        HStack(spacing: partSpacing) {
            identity
            status
        }
    }

    /// What opens the panel of an engine not connected.
    @ViewBuilder
    private var pressable: some View {
        if isCard {
            HStack(spacing: partSpacing) { identity }.font(.callout).contentShape(Rectangle())
        } else {
            tag
        }
    }

    /// Whether a press on the symbol and name says why the engine is not connected.
    var opensNotice: Bool {
        guard actions != nil else { return false }
        if notice != nil { return true }
        if case .offline(let reason) = state { return reason != nil }
        return false
    }

    /// The state in words, for VoiceOver.
    var spokenState: String { bell.map { "\(state.text), \($0.label)" } ?? state.text }

    /// What a card's own button shows before its arrow: all of the line, or, without connection,
    /// what follows the symbol and name.
    var foldPart: some View {
        HStack(spacing: partSpacing) {
            if !opensNotice { identity }
            Spacer(minLength: 0)
            status
        }
        .font(.callout)
        .frame(maxHeight: .infinity)
        .contentShape(Rectangle())
        .help(stateHelp)
    }

    private var stateHelp: String {
        if let notice, actions != nil { return notice.label(engine: name) }
        if case .offline(let reason) = state, let reason { return reason }
        return state.text
    }

    @ViewBuilder
    private var identity: some View {
        icon
        Text(name)
            .fontWeight(.semibold)
            .foregroundStyle(isCard ? .primary : .secondary)
            .lineLimit(1)
            .truncationMode(.tail)
    }

    @ViewBuilder
    private var status: some View {
        if let bell { SessionBell(reason: bell) }
        if state.isAttempting {
            ProgressView().controlSize(.mini)
                .frame(width: isCard ? 8 : nil)
                .accessibilityHidden(true)
        } else {
            Circle().fill(state.color).frame(width: isCard ? 8 : 7, height: isCard ? 8 : 7)
        }
    }

    @ViewBuilder
    private var icon: some View {
        // In a frame as wide as the widest symbol, so every header's name starts in one column.
        let image = Image(systemName: machine.symbol)
            .foregroundStyle(tint.map(AnyShapeStyle.init) ?? AnyShapeStyle(.secondary))
            .frame(width: isCard ? ProjectRowLayout.iconSize : SessionListEngineLayout.symbolWidth)
        if isLocal {
            image.help(L10n.enginesThisComputer)
        } else {
            image
        }
    }

}

/// The kind of computer an engine runs on, as its sidebar header draws it.
enum EngineMachine: Equatable {
    case laptop
    case desktop
    case server

    var symbol: String {
        switch self {
        case .laptop: "laptopcomputer"
        case .desktop: "desktopcomputer"
        case .server: "server.rack"
        }
    }

    /// A remote engine by the kind its handshake gave: a Mac with the app is a computer on
    /// someone's desk (whether a laptop it does not say); a headless or Linux engine, and one not
    /// heard from yet, a server.
    init(kind: EngineKind?) {
        self = kind == .macAppBundled ? .desktop : .server
    }

    /// This Mac, by what its engine says it runs on (`EngineInfo.machine`): a laptop when it says
    /// so; a desktop when it says desktop, has not said it yet or does not know it.
    init(local machine: MachineKind?) {
        self = machine == .laptop ? .laptop : .desktop
    }
}
