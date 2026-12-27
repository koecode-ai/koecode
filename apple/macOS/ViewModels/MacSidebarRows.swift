// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

/// The local section of the window. Only the ordering is local.
@MainActor
@Observable
final class MacSidebarRows {
    var projects: [ProjectSummary] = [] {
        didSet { rebuildSidebarIndex() }
    }

    @ObservationIgnored
    var manualSessionOrder: [UUID: Int] = [:]

    var sessions: [SessionSnapshot] = [] {
        didSet { rebuildSidebarIndex() }
    }

    var running: Set<UUID> = [] {
        didSet { rebuildSidebarIndex() }
    }

    private(set) var index = SidebarIndex<SessionSnapshot>()

    func moveSessions(from source: IndexSet, to destination: Int, in projectId: UUID) {
        let mainId = projects.first { $0.id == projectId }?.mainSessionId
        var projectSessions = sessions.filter { $0.projectId == projectId && $0.id != mainId }
        let otherSessions = sessions.filter { $0.projectId != projectId || $0.id == mainId }

        projectSessions.move(fromOffsets: source, toOffset: destination)

        var allSessions = otherSessions + projectSessions

        for index in allSessions.indices {
            allSessions[index].sortOrder = index
            manualSessionOrder[allSessions[index].id] = index
        }

        sessions = allSessions
    }

    private func rebuildSidebarIndex() {
        let next = SidebarIndex(
            projects: projects.map { (id: $0.id, mainSessionId: $0.mainSessionId) },
            sessions: sessions,
            runningIds: running
        )
        if next != index {
            index = next
        }
    }

    private func ordered(_ rows: [SessionSnapshot]) -> [SessionSnapshot] {
        var sessions = rows
        for index in sessions.indices {
            if let order = manualSessionOrder[sessions[index].id] {
                sessions[index].sortOrder = order
            }
        }
        return sessions.sorted { $0.sortOrder < $1.sortOrder }
    }

    var selectedProjectId: UUID?
    var engineListsLoaded = false
    @ObservationIgnored var onProjectDeleted: ((ProjectSummary) -> Void)?

    func isRunning(_ config: SessionSnapshot) -> Bool {
        index.isRunning(config.id)
    }

    /// The project a running session belongs to now, as the engine's listing says.
    func project(of session: MacPanelResources) -> ProjectSummary? {
        let projectId = sessions.first { $0.id == session.id }?.projectId
        return projectId.flatMap { id in projects.first { $0.id == id } }
    }

    // MARK: - Project main session

    /// The project whose main session `config` is, if any.
    func project(mainOf config: SessionSnapshot) -> ProjectSummary? {
        projects.first { $0.mainSessionId == config.id }
    }

    func isMainSession(_ config: SessionSnapshot) -> Bool {
        project(mainOf: config) != nil
    }

    func mainSession(of project: ProjectSummary) -> SessionSnapshot? {
        guard let id = project.mainSessionId else { return nil }
        return sessions.first { $0.id == id }
    }

    /// At most one per Mac.
    var orchestratorConfig: SessionSnapshot? {
        sessions.first { $0.isOrchestrator }
    }

    /// Whether the id is one of the engine's projects.
    func isEngineProject(_ projectId: UUID?) -> Bool {
        guard let projectId else { return false }
        return projects.contains { $0.id == projectId }
    }
    func updateProjects(from host: EngineSessionHost, order: [UUID]?) -> Bool {
        guard host.hostProjects.loaded else { return false }
        let previous = Dictionary(projects.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        var remotes = host.hostProjects.list.sorted
        if let order {
            let rank = Dictionary(order.enumerated().map { ($1, $0) }, uniquingKeysWith: { first, _ in first })
            remotes = remotes.enumerated().sorted { lhs, rhs in
                let l = EngineID.app(lhs.element.id).flatMap { rank[$0] } ?? order.count + lhs.offset
                let r = EngineID.app(rhs.element.id).flatMap { rank[$0] } ?? order.count + rhs.offset
                return l < r
            }.map(\.element)
        }
        let mapped = remotes.compactMap { remote -> ProjectSummary? in
            guard let id = EngineID.app(remote.id) else { return nil }
            let picture = host.hostProjects.picture(of: remote)
            let previousPicture = previous[id]?.customIconData
            if remote.image == nil, previousPicture != nil { MacProjectPictures.removeCachedPictures(of: id, except: nil) }
            return ProjectSummary(engine: remote, picture: picture ?? (remote.image == nil ? nil : previousPicture))
        }
        guard mapped != projects else { return false }
        let kept = Set(mapped.map(\.id))
        let gone = projects.filter { !kept.contains($0.id) }
        projects = mapped
        // Deleted here or by another client: the project's data sources stop.
        for project in gone { onProjectDeleted?(project) }
        if let selected = selectedProjectId, !isEngineProject(selected) {
            selectedProjectId = nil
        }
        // A session shows with its project: those of a new or a removed one change too.
        return true
    }

    /// Whether a session of the engine is shown and opened by the app: one of its projects,
    /// Koe, or one without a project (a deleted project's, or one an agent made outside every
    /// project), which shows apart as the sidebar's sessions without a project.
    func showsEngineSession(projectId: UUID?) -> Bool {
        projectId == nil || isEngineProject(projectId)
    }


    func reconcile(_ host: EngineSessionHost?, dropping: (Set<UUID>) -> Void) -> Bool {
        let rows = host?.list?.snapshots(terminalDevice: host?.terminalDevice) ?? [:]
        let configs = rows.values.filter { showsEngineSession(projectId: $0.projectId) }
            .sorted { ($0.sortOrder, $0.name) < ($1.sortOrder, $1.name) }
        let seen = Set(configs.map(\.id))
        noteEngineRunning(configs.filter { host?.session($0.id).map { $0.status != .stopped } ?? false })
        dropping(seen)
        let visible = ordered(configs)
        guard visible != sessions else { return false }
        sessions = visible
        return true
    }

    /// The listed sessions the engine runs become «Activas» (`self.running`): reassigned
    /// only when they change, so a turn's patch does not rebuild the sidebar.
    private func noteEngineRunning(_ running: [SessionSnapshot]) {
        let ids = Set(running.map(\.id))
        if ids != self.running { self.running = ids }
    }

}
