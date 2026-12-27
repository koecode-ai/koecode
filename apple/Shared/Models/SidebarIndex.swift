// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Per-project aggregates of the session lists (Mac, iPad and iPhone).

import Foundation

/// What the session lists show per project. The Mac's `MacSidebarRows` rebuilds it when the
/// projects, the sessions or the running set change, so a render of the sidebar does not
/// filter every session per project.
struct SidebarIndex<Session: ProjectAssignable & Identifiable & Equatable>: Equatable where Session.ID == UUID {
    struct ProjectAggregate: Equatable {
        /// Every session of the project, the main one included.
        var sessionCount = 0
        /// Present only when the project's main session exists.
        var main: Session?
        /// Running sessions of the project in saved order, the main one
        /// included: the project's status dot aggregates them.
        var runningIds: [UUID] = []
        /// Sessions besides the main one, in saved order.
        var others: [Session] = []
        /// Sessions besides the main one that are running.
        var runningOthers: [Session] = []
        /// Sessions besides the main one that are not running.
        var inactiveOthers: [Session] = []

        var hasRunning: Bool { !runningIds.isEmpty }
        /// Every session of the project, the main one first.
        var sessions: [Session] { [main].compactMap { $0 } + others }
    }

    private(set) var aggregates: [UUID: ProjectAggregate] = [:]
    private(set) var runningIds: Set<UUID> = []
    /// Sessions without a project, the orchestrator excluded.
    private(set) var orphans: [Session] = []
    private(set) var runningOrphans: [Session] = []
    /// Any saved session runs, the orchestrator included.
    private(set) var hasRunningSessions = false

    init() {}

    /// `projects` in display order; `sessions` in saved order.
    init(projects: [(id: UUID, mainSessionId: UUID?)], sessions: [Session], runningIds: Set<UUID>) {
        self.runningIds = runningIds

        let mainIds = Dictionary(projects.map { ($0.id, $0.mainSessionId) }, uniquingKeysWith: { first, _ in first })
        var aggregates: [UUID: ProjectAggregate] = [:]
        for project in projects {
            aggregates[project.id] = ProjectAggregate()
        }

        for session in sessions {
            let isRunning = runningIds.contains(session.id)
            if isRunning { hasRunningSessions = true }

            guard let projectId = session.projectId else {
                if !session.isOrchestrator {
                    orphans.append(session)
                    if isRunning { runningOrphans.append(session) }
                }
                continue
            }
            guard var aggregate = aggregates[projectId] else { continue }

            aggregate.sessionCount += 1
            if isRunning { aggregate.runningIds.append(session.id) }
            if session.id == mainIds[projectId] ?? nil {
                aggregate.main = session
            } else {
                aggregate.others.append(session)
                if isRunning {
                    aggregate.runningOthers.append(session)
                } else {
                    aggregate.inactiveOthers.append(session)
                }
            }
            aggregates[projectId] = aggregate
        }

        // A main session saved under another project still pins its own
        // project, as `MacSidebarRows.mainSession(of:)` finds it by id alone.
        for project in projects {
            guard let mainId = project.mainSessionId,
                  aggregates[project.id]?.main == nil,
                  let main = sessions.first(where: { $0.id == mainId }) else { continue }
            aggregates[project.id]?.main = main
        }

        self.aggregates = aggregates
    }

    func aggregate(for projectId: UUID) -> ProjectAggregate {
        aggregates[projectId] ?? ProjectAggregate()
    }

    func isRunning(_ id: UUID) -> Bool {
        runningIds.contains(id)
    }
}
