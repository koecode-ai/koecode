// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The sidebar reads per-project aggregates built once when projects, sessions or the running set
// change, instead of filtering every session per project on each render. They must list exactly
// what the old per-render filters listed.

import Testing
import Foundation
@testable import KoeCode

@Suite("SidebarIndex")
struct SidebarIndexTests {

    private struct StubSession: ProjectAssignable, Identifiable, Equatable {
        let id: UUID
        var projectId: UUID?
        var isOrchestrator = false
    }

    private typealias Index = SidebarIndex<StubSession>

    private let projectA = UUID()
    private let projectB = UUID()

    private func session(_ projectId: UUID?, orchestrator: Bool = false) -> StubSession {
        StubSession(id: UUID(), projectId: projectId, isOrchestrator: orchestrator)
    }

    @Test func aggregatesSplitMainRunningAndInactiveInSavedOrder() {
        let main = session(projectA)
        let first = session(projectA)
        let second = session(projectA)
        let third = session(projectA)
        let other = session(projectB)
        let index = Index(
            projects: [(id: projectA, mainSessionId: main.id), (id: projectB, mainSessionId: nil)],
            sessions: [first, main, second, other, third],
            runningIds: [main.id, second.id, third.id]
        )

        let a = index.aggregate(for: projectA)
        #expect(a.sessionCount == 4)
        #expect(a.main == main)
        #expect(a.runningIds == [main.id, second.id, third.id])
        #expect(a.others == [first, second, third])
        #expect(a.runningOthers == [second, third])
        #expect(a.inactiveOthers == [first])
        #expect(a.hasRunning)

        let b = index.aggregate(for: projectB)
        #expect(b.sessionCount == 1)
        #expect(b.main == nil)
        #expect(b.others == [other])
        #expect(b.inactiveOthers == [other])
        #expect(!b.hasRunning)
    }

    @Test func projectWithoutMainListsEverySessionAsOther() {
        let first = session(projectA)
        let second = session(projectA)
        let index = Index(
            projects: [(id: projectA, mainSessionId: nil)],
            sessions: [first, second],
            runningIds: [second.id]
        )

        let a = index.aggregate(for: projectA)
        #expect(a.main == nil)
        #expect(a.others == [first, second])
        #expect(a.runningOthers == [second])
        #expect(a.inactiveOthers == [first])
    }

    @Test func missingMainSessionIsNotPinned() {
        let first = session(projectA)
        let index = Index(
            projects: [(id: projectA, mainSessionId: UUID())],
            sessions: [first],
            runningIds: []
        )

        #expect(index.aggregate(for: projectA).main == nil)
        #expect(index.aggregate(for: projectA).others == [first])
    }

    @Test func orphansExcludeTheOrchestratorButRunningCountsIt() {
        let orchestrator = session(nil, orchestrator: true)
        let loose = session(nil)
        let looseRunning = session(nil)
        let index = Index(
            projects: [],
            sessions: [orchestrator, loose, looseRunning],
            runningIds: [orchestrator.id, looseRunning.id]
        )

        #expect(index.orphans == [loose, looseRunning])
        #expect(index.runningOrphans == [looseRunning])
        #expect(index.hasRunningSessions)
        #expect(index.isRunning(orchestrator.id))
        #expect(!index.isRunning(loose.id))
    }

    @Test func onlyTheOrchestratorRunningStillCountsAsRunning() {
        let orchestrator = session(nil, orchestrator: true)
        let index = Index(projects: [], sessions: [orchestrator], runningIds: [orchestrator.id])

        #expect(index.hasRunningSessions)
        #expect(index.runningOrphans.isEmpty)
    }

    @Test func sessionsOfUnknownProjectsAndStaleRunningIdsAreIgnored() {
        let stray = session(UUID())
        let index = Index(
            projects: [(id: projectA, mainSessionId: nil)],
            sessions: [stray],
            runningIds: [UUID()]
        )

        #expect(index.aggregate(for: projectA) == Index.ProjectAggregate())
        #expect(index.orphans.isEmpty)
        #expect(!index.hasRunningSessions)
        #expect(index.aggregate(for: UUID()) == Index.ProjectAggregate())
    }

    @Test func mainSessionSavedUnderAnotherProjectStillPinsItsOwn() {
        let main = session(projectB)
        let index = Index(
            projects: [(id: projectA, mainSessionId: main.id), (id: projectB, mainSessionId: nil)],
            sessions: [main],
            runningIds: []
        )

        #expect(index.aggregate(for: projectA).main == main)
        #expect(index.aggregate(for: projectA).sessionCount == 0)
        #expect(index.aggregate(for: projectB).others == [main])
    }

    @Test func equalInputsBuildEqualIndexes() {
        let main = session(projectA)
        let first = session(projectA)
        let build = {
            Index(
                projects: [(id: projectA, mainSessionId: main.id)],
                sessions: [main, first],
                runningIds: [first.id]
            )
        }

        #expect(build() == build())
        #expect(build() != Index(
            projects: [(id: projectA, mainSessionId: main.id)],
            sessions: [main, first],
            runningIds: []
        ))
    }
}
