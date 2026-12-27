// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session list of the Mac sidebar, the iPad sidebar and the iPhone:
// every project, the running sessions grouped by project, «Lo que te
// espera», and the sessions inside a project. Each platform wraps
// it with its header, rows, menus and actions.

import SwiftUI

/// What the session list shows: every project, the running sessions grouped
/// by project, or «Lo que te espera». Stored per device under
/// `sessionListFilter`.
public enum SharedSessionListFilter: String, CaseIterable, Equatable {
    case projects
    case active
    /// Raw value of the Focus view it replaced, so the stored choice survives.
    case inbox = "focus"
}

/// A session as the lists read it: the snapshot on the Mac and the iPhone,
/// the memoised summary on the iPad.
protocol SessionListItem: ProjectAssignable, Identifiable, Equatable where ID == UUID {
    var name: String { get }
}

extension SessionSnapshot: SessionListItem {}
extension SessionSummary: SessionListItem {}

/// What the list does when the user picks something. On the sidebars a pick
/// is the List's selection; on the iPhone the rows are the platform's buttons.
struct SessionListActions {
    var selectProject: (UUID) -> Void
    var selectSession: (UUID) -> Void
    /// Opens a project's session that is not running, from its chevron menu.
    var openInactiveSession: (UUID) -> Void
    /// Reordering; nil where the list cannot be reordered (iOS).
    var moveProjects: ((IndexSet, Int) -> Void)?
    var moveSessions: ((IndexSet, Int, _ projectId: UUID) -> Void)?
}

/// One engine's part of the Mac sidebar's «Proyectos» and «Activas» while it works with
/// several: its header, its own projects and sessions. Mobile uses groups only in the unfiltered
/// Projects list, with each engine's Koe as the group's first row; the Mac pins them all below.
struct SessionListEngineSection<Session: SessionListItem>: Identifiable {
    let id: UUID
    let projects: [ProjectSummary]
    let index: SidebarIndex<Session>
    var koeBand: AnyView?
    let header: AnyView
    /// Whether the group's rows are hidden under its header, which is then a card in line with
    /// them; nil where a group does not fold and its header is a section's.
    var isFolded: Bool?
    /// A remote engine's project row, which takes a tap instead of the List's selection (a
    /// project id may be another engine's too); nil draws the list's own, selectable.
    var projectRow: ((ProjectSummary, SidebarIndex<Session>.ProjectAggregate) -> AnyView)?
    /// Reordering within the group only; nil where it cannot.
    var moveProjects: ((IndexSet, Int) -> Void)?

    /// Whether the group has nothing to list in `filter`, folded or not: in «Proyectos», no Koe,
    /// project or loose session; in «Activas», nothing running. The one rule of what a group lists, which the sidebar's single
    /// «Sin sesiones» reads (`listNothing`).
    func listsNothing(_ filter: SharedSessionListFilter) -> Bool {
        switch filter {
        case .active:
            !index.hasRunningSessions
        case .projects, .inbox:
            koeBand == nil && projects.isEmpty && index.orphans.isEmpty
        }
    }

    /// Whether not one of `sections` has a row in `filter`: the sidebar then says «Sin sesiones»
    /// (or «Sin sesiones activas») once under every header, never once per engine; an engine with
    /// nothing beside one with rows shows only its header.
    static func listNothing(_ sections: [Self], _ filter: SharedSessionListFilter) -> Bool {
        !sections.isEmpty && sections.allSatisfy { $0.listsNothing(filter) }
    }
}

/// The engines that share one of the list's sections: folded cards one under another, up to the
/// first unfolded one, whose rows end it. So the space between two sections only parts rows from
/// the card after them, and folded cards are as close as any two rows.
struct SessionListEngineRun<Session: SessionListItem>: Identifiable {
    /// The first engine: a card pressed never changes run by its own fold.
    let id: UUID
    private(set) var sections: [SessionListEngineSection<Session>]

    /// The engine whose rows end the run; nil when all are folded.
    var unfolded: SessionListEngineSection<Session>? {
        sections.last.flatMap { $0.isFolded == true ? nil : $0 }
    }

    static func runs(of sections: [SessionListEngineSection<Session>]) -> [Self] {
        sections.reduce(into: []) { runs, section in
            if let last = runs.last, last.unfolded == nil {
                runs[runs.count - 1].sections.append(section)
            } else {
                runs.append(Self(id: section.id, sections: [section]))
            }
        }
    }
}

/// Where the Mac's engine headers and their single «Sin sesiones» sit in the sidebar.
enum SessionListEngineLayout {
    /// A header's inset, so its symbol's frame starts where the rows' icons do. The sidebar
    /// draws a section's header a little left of its rows, hence more than `emptyInset`.
    static let headerInset: CGFloat = 7
    /// The single «Sin sesiones»'s inset, a row's, so it starts where the rows' icons do.
    static let emptyInset: CGFloat = 5
    /// The frame of a header's symbol, as wide as the widest (`laptopcomputer`), the symbol
    /// centred in it, so every header's name starts in one column.
    static let symbolWidth: CGFloat = 16
}

/// The list itself. `style` sets how it is drawn: a sidebar List with
/// selection (Mac and iPad) or the iPhone's glass cards. Platform rows come
/// in as builders; a session row gets the chevron menu of its project's
/// inactive sessions, empty except for a main session in «Activas».
struct SessionList<
    Session: SessionListItem,
    SessionRow: View,
    ProjectRow: View,
    ProjectHeader: View
>: View {
    let style: SessionListRowStyle
    let projects: [ProjectSummary]
    let index: SidebarIndex<Session>
    let filter: SharedSessionListFilter
    /// The project whose sessions are shown; nil shows `filter`.
    let project: ProjectSummary?
    let activeSessionId: UUID?
    @Binding var selection: UUID?
    let actions: SessionListActions
    let sessionRow: (Session, InactiveSessionsMenu<Session>) -> SessionRow
    let projectRow: (ProjectSummary, SidebarIndex<Session>.ProjectAggregate) -> ProjectRow
    /// Above a project's sessions on the iPhone (its open plans).
    let projectHeader: (ProjectSummary) -> ProjectHeader
    /// Groups by engine; empty draws the one list it always was.
    let engineSections: [SessionListEngineSection<Session>]

    init(
        style: SessionListRowStyle,
        projects: [ProjectSummary],
        index: SidebarIndex<Session>,
        filter: SharedSessionListFilter,
        project: ProjectSummary?,
        activeSessionId: UUID?,
        selection: Binding<UUID?> = .constant(nil),
        actions: SessionListActions,
        @ViewBuilder sessionRow: @escaping (Session, InactiveSessionsMenu<Session>) -> SessionRow,
        @ViewBuilder projectRow: @escaping (ProjectSummary, SidebarIndex<Session>.ProjectAggregate) -> ProjectRow,
        @ViewBuilder projectHeader: @escaping (ProjectSummary) -> ProjectHeader,
        engineSections: [SessionListEngineSection<Session>] = []
    ) {
        self.style = style
        self.projects = projects
        self.index = index
        self.filter = filter
        self.project = project
        self.activeSessionId = activeSessionId
        self._selection = selection
        self.actions = actions
        self.sessionRow = sessionRow
        self.projectRow = projectRow
        self.projectHeader = projectHeader
        self.engineSections = engineSections
    }

    var body: some View {
        if let project {
            projectSessionsList(project)
        } else {
            switch filter {
            case .projects:
                projectsList
            case .active:
                activeList
            case .inbox:
                inboxList
            }
        }
    }

    // MARK: - Projects

    @ViewBuilder
    private var projectsList: some View {
        switch style {
        case .sidebar where !engineSections.isEmpty:
            sidebarList {
                ForEach(SessionListEngineRun.runs(of: engineSections)) { run in
                    engineRun(run) { section in
                        section.koeBand
                        ForEach(section.projects) { project in
                            sectionProjectItem(project, in: section)
                        }
                        .onMove(perform: section.moveProjects)
                        ForEach(section.index.orphans) { session in
                            sessionItem(session)
                        }
                    }
                }
                if SessionListEngineSection.listNothing(engineSections, .projects) {
                    Section { emptyText(L10n.noSessions).padding(.leading, SessionListEngineLayout.emptyInset) }
                }
            }
        case .sidebar:
            sidebarList {
                #if os(macOS)
                Section {} header: { Spacer().frame(height: 4) }
                #endif
                ForEach(projects) { project in
                    projectItem(project)
                }
                .onMove(perform: actions.moveProjects)
                ForEach(index.orphans) { session in
                    sessionItem(session)
                }
                if projects.isEmpty && index.orphans.isEmpty {
                    emptyText(L10n.noSessions)
                }
            }
        case .card where !engineSections.isEmpty:
            cardScroll {
                ForEach(engineSections) { section in
                    section.header.frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal)
                    section.koeBand
                    ForEach(section.projects) { project in
                        projectRow(project, section.index.aggregate(for: project.id))
                    }
                    ForEach(section.index.orphans) { session in
                        sessionItem(session)
                    }
                }
            }
        case .card:
            cardScroll {
                ForEach(projects) { project in
                    projectRow(project, index.aggregate(for: project.id))
                }
                ForEach(index.orphans) { session in
                    sessionItem(session)
                }
            }
        }
    }

    /// An engine's header over its rows: a section's, or, where the groups fold, cards that are
    /// rows themselves, so what they end in lines up with what the other rows end in.
    @ViewBuilder
    private func engineRun<Rows: View>(
        _ run: SessionListEngineRun<Session>,
        @ViewBuilder rows: (SessionListEngineSection<Session>) -> Rows
    ) -> some View {
        if let section = run.unfolded, section.isFolded == nil {
            Section { rows(section) } header: { section.header }
        } else {
            Section {
                ForEach(run.sections) { section in
                    section.header
                        .sessionListRow(.sidebar)
                        .selectionDisabled()
                }
                if let section = run.unfolded { rows(section) }
            }
        }
    }

    @ViewBuilder
    private func projectItem(_ project: ProjectSummary) -> some View {
        #if os(macOS)
        projectRow(project, index.aggregate(for: project.id))
            .tag(project.id)
        #else
        // The iPad's project rows take a tap, not the List's selection.
        projectRow(project, index.aggregate(for: project.id))
            .sessionListRow(.sidebar)
        #endif
    }

    @ViewBuilder
    private func sectionProjectItem(_ project: ProjectSummary, in section: SessionListEngineSection<Session>) -> some View {
        let aggregate = section.index.aggregate(for: project.id)
        if let row = section.projectRow {
            row(project, aggregate)
                .sessionListRow(.sidebar)
        } else {
            projectItem(project)
        }
    }

    // MARK: - Inside a project

    @ViewBuilder
    private func projectSessionsList(_ project: ProjectSummary) -> some View {
        let aggregate = index.aggregate(for: project.id)
        switch style {
        case .sidebar:
            sidebarList {
                #if os(macOS)
                Section {} header: { Spacer().frame(height: 4) }
                // The project itself, pinned apart from the rest: it does not
                // reorder with them.
                if let main = aggregate.main {
                    Section {
                        sessionItem(main)
                    }
                }
                #else
                if let main = aggregate.main {
                    sessionItem(main)
                }
                #endif
                if aggregate.others.isEmpty {
                    if aggregate.main == nil {
                        emptyText(L10n.noSessions)
                    }
                } else {
                    ForEach(aggregate.others) { session in
                        sessionItem(session)
                    }
                    .onMove(perform: actions.moveSessions.map { move in { move($0, $1, project.id) } })
                }
            }
        case .card:
            ScrollView {
                VStack(spacing: 12) {
                    Spacer().frame(height: 4)

                    projectHeader(project)

                    CompatGlassEffectContainer {
                        VStack(spacing: 12) {
                            if aggregate.main == nil && aggregate.others.isEmpty {
                                emptyText(L10n.noSessions)
                                    .padding(.vertical, 40)
                            } else {
                                if let main = aggregate.main {
                                    sessionItem(main)
                                }
                                ForEach(aggregate.others) { session in
                                    sessionItem(session)
                                }
                            }
                        }
                    }
                }
                .padding(.bottom, 20)
            }
        }
    }

    // MARK: - Active

    private var projectsWithRunning: [ProjectSummary] {
        projects.filter { index.aggregate(for: $0.id).hasRunning }
    }

    @ViewBuilder
    private var activeList: some View {
        switch style {
        case .sidebar where !engineSections.isEmpty:
            sidebarList {
                ForEach(SessionListEngineRun.runs(of: engineSections)) { run in
                    engineRun(run) { section in
                        activeRows(section.projects, index: section.index)
                    }
                }
                if SessionListEngineSection.listNothing(engineSections, .active) {
                    Section { emptyText(L10n.noActiveSessions).padding(.leading, SessionListEngineLayout.emptyInset) }
                }
            }
        case .sidebar:
            sidebarList {
                #if os(macOS)
                Section {} header: { Spacer().frame(height: 4) }
                #endif
                if !index.hasRunningSessions {
                    emptyText(L10n.noActiveSessions)
                } else {
                    activeRows(projects, index: index)
                }
            }
        case .card:
            cardScroll {
                if !index.hasRunningSessions {
                    VStack(spacing: 12) {
                        Image(systemName: "bolt.slash")
                            .font(.system(size: 40))
                            .foregroundStyle(.secondary)
                        Text(L10n.noActiveSessions)
                            .foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 60)
                } else {
                    ForEach(projectsWithRunning) { project in
                        let aggregate = index.aggregate(for: project.id)
                        cardProjectHeader(project)
                        // Only running sessions here: the main one too.
                        if let main = aggregate.main, index.isRunning(main.id) {
                            sessionItem(main)
                        }
                        ForEach(aggregate.runningOthers) { session in
                            sessionItem(session)
                        }
                    }

                    ForEach(index.runningOrphans) { session in
                        sessionItem(session)
                    }
                }
            }
        }
    }

    /// The rows of «Activas», all in one section as those of «Proyectos»: the list leaves a space
    /// between two sections, which would part the projects.
    @ViewBuilder
    private func activeRows(_ projects: [ProjectSummary], index: SidebarIndex<Session>) -> some View {
        ForEach(projects.filter { index.aggregate(for: $0.id).hasRunning }) { project in
            let aggregate = index.aggregate(for: project.id)
            if aggregate.main == nil {
                activeProjectHeader(project, inactive: aggregate.inactiveOthers)
                    .sessionListRow(.sidebar)
                    .selectionDisabled()
            }
            activeProjectRows(aggregate)
        }
        ForEach(index.runningOrphans) { session in
            sessionItem(session)
        }
    }

    /// The project's main session (running or not) followed by its other
    /// running sessions.
    @ViewBuilder
    private func activeProjectRows(_ aggregate: SidebarIndex<Session>.ProjectAggregate) -> some View {
        if let main = aggregate.main {
            sessionItem(main, inactive: aggregate.inactiveOthers)
        }
        ForEach(aggregate.runningOthers) { session in
            sessionItem(session)
        }
    }

    /// A project without a main session, over its running sessions.
    private func activeProjectHeader(_ project: ProjectSummary, inactive: [Session]) -> some View {
        HStack(spacing: 10) {
            ProjectIconView(project: project, size: 22)

            Text(project.name)
                .font(.headline)
                #if os(iOS)
                .foregroundStyle(.secondary)
                #else
                .foregroundStyle(.primary)
                #endif

            InactiveSessionsMenu(sessions: inactive, open: actions.openInactiveSession)

            Spacer(minLength: 0)
        }
        .padding(.top, 2)
        .padding(.bottom, 6)
        #if os(iOS)
        // A session row's own inset, so the icon starts where the rows' do.
        .padding(.leading, 10)
        #endif
    }

    /// The iPhone's project header over its running sessions; tapping it
    /// enters the project.
    private func cardProjectHeader(_ project: ProjectSummary) -> some View {
        Button {
            actions.selectProject(project.id)
        } label: {
            HStack(spacing: 8) {
                ProjectIconView(project: project, size: 20)

                Text(project.name)
                    .font(.subheadline)
                    .fontWeight(.semibold)
                    .foregroundStyle(.secondary)

                Spacer()

                Image(systemName: "chevron.right")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 24)
            .padding(.top, 8)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Inbox

    @ViewBuilder
    private var inboxList: some View {
        switch style {
        case .sidebar:
            sidebarList {
                inboxRows
            }
        case .card:
            // A List, like the sidebars, styled to look like the other cards' ScrollView.
            List {
                inboxRows
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .contentMargins(.top, 4, for: .scrollContent)
            .contentMargins(.bottom, 20, for: .scrollContent)
        }
    }

    @ViewBuilder
    private var inboxRows: some View {
        #if os(macOS)
        Section {} header: { Spacer().frame(height: 2) }
        #endif
        // «Lo que te espera»: the engines' list, newest on top.
        WaitingListRows(style: style)
    }

    // MARK: - Pieces

    /// A session: on a sidebar, a selectable row.
    @ViewBuilder
    private func sessionItem(_ session: Session, inactive: [Session] = []) -> some View {
        let row = sessionRow(session, InactiveSessionsMenu(sessions: inactive, open: actions.openInactiveSession))
        switch style {
        case .sidebar:
            row
                .tag(session.id)
                .sessionListRow(.sidebar)
        case .card:
            row
        }
    }

    private func emptyText(_ text: String) -> some View {
        Text(text)
            .foregroundColor(.secondary)
            .italic()
    }

    private func sidebarList<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        List(selection: $selection) {
            content()
        }
        .listStyle(.sidebar)
        .onChange(of: selection) { _, id in
            guard let id else { return }
            if projects.contains(where: { $0.id == id }) {
                actions.selectProject(id)
            } else {
                actions.selectSession(id)
            }
        }
        .onChange(of: activeSessionId) { _, id in
            selection = id
        }
    }

    private func cardScroll<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        ScrollView {
            CompatGlassEffectContainer {
                VStack(spacing: 12) {
                    Spacer().frame(height: 4)
                    content()
                }
                .padding(.bottom, 20)
            }
        }
    }
}

/// Chevron listing a project's sessions that are not running, to open one.
/// Draws nothing without sessions.
struct InactiveSessionsMenu<Session: SessionListItem>: View {
    let sessions: [Session]
    let open: (UUID) -> Void

    var body: some View {
        if !sessions.isEmpty {
            Menu {
                ForEach(sessions) { session in
                    Button {
                        open(session.id)
                    } label: {
                        Label(session.name, systemImage: "terminal")
                    }
                }
            } label: {
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(.tertiary)
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help(L10n.openInactiveSession)
        }
    }
}

/// The header of the Mac and iPad sidebars: the title, or the way back out
/// of a project, the filter, and the platform's add button.
struct SessionListHeader<Trailing: View>: View {
    let isSettings: Bool
    let isInProject: Bool
    @Binding var filter: SharedSessionListFilter
    let onBack: () -> Void
    @ViewBuilder let trailing: Trailing

    private var title: String {
        if isSettings {
            return L10n.settings
        }
        // Inside a project the first row is the project itself (its main
        // session): the back button names where it goes back to.
        return isInProject ? L10n.projects : L10n.sessions
    }

    var body: some View {
        HStack {
            if !isSettings, isInProject {
                Button(action: onBack) {
                    HStack(spacing: 4) {
                        Image(systemName: "chevron.left")
                            .font(.headline.weight(.semibold))
                        Text(title)
                            .font(.headline)
                    }
                    .foregroundColor(.secondary)
                }
                .buttonStyle(.plain)
            } else {
                Text(title)
                    .font(.headline)
                    .foregroundColor(.secondary)
            }

            Spacer()

            if !isSettings {
                if !isInProject {
                    SessionListFilterSelector(filter: $filter)
                }
                trailing
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
    }
}

/// Row insets and background of the session lists: tight on the iPad
/// sidebar, where the list would otherwise pad every row, and the iPhone
/// cards' 16 pt margins and 12 pt gaps in its inbox List.
struct SessionListRowModifier: ViewModifier {
    let style: SessionListRowStyle

    func body(content: Content) -> some View {
        switch style {
        case .sidebar:
            #if os(iOS)
            content
                .listRowInsets(EdgeInsets(top: 2, leading: 2, bottom: 2, trailing: 2))
                .listRowBackground(Color.clear)
            #else
            content
                .listRowBackground(Color.clear)
            #endif
        case .card:
            content
                .listRowInsets(EdgeInsets(top: 6, leading: 16, bottom: 6, trailing: 16))
                .listRowSeparator(.hidden)
                .listRowBackground(Color.clear)
        }
    }
}

extension View {
    func sessionListRow(_ style: SessionListRowStyle) -> some View {
        modifier(SessionListRowModifier(style: style))
    }
}

extension SidebarIndex {
    /// For lists whose sessions say themselves whether they run (iOS).
    init(projects: [ProjectSummary], sessions: [Session], isRunning: (Session) -> Bool) {
        self.init(
            projects: projects.map { (id: $0.id, mainSessionId: $0.mainSessionId) },
            sessions: sessions,
            runningIds: Set(sessions.filter(isRunning).map(\.id))
        )
    }
}
