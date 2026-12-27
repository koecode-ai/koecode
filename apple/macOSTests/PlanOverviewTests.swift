// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// What the Plan tab says of a plan around its table (`Plan+Overview.swift`): its colours, the
/// one action of its header, the cards of what waits for the person, the sentence of a plan that
/// is done and the rows of «More plan data».
@MainActor
final class PlanOverviewTests: XCTestCase {
    private typealias Fixture = PlanStepFixture

    private static let completed: [Fixture.Moment] = [.reviewed, .outdated, .unreviewed]

    private func plan(_ moment: Fixture.Moment, owner: PlanOwnerKind? = .user,
                      change: (inout KoeWire.Plan) -> Void = { _ in }) throws -> KoeCode.Plan {
        try plan(Fixture.plan(moment), owner: owner, change: change)
    }

    private func plan(_ wire: KoeWire.Plan, owner: PlanOwnerKind? = .user,
                      change: (inout KoeWire.Plan) -> Void = { _ in }) throws -> KoeCode.Plan {
        var wire = wire
        wire.run?.owner = owner
        change(&wire)
        return try XCTUnwrap(EnginePlanWire.plan(wire))
    }

    private func cards(_ plan: KoeCode.Plan) -> [PlanWaitingCard] { plan.waitingCards(plan.stepTree) }

    // MARK: Colours

    /// Orange is what waits for the person: no status is red, a paused plan is quiet, and one
    /// that needs Koe too.
    func testTheColoursOfAPlansStatus() throws {
        let colours: [(KoeCode.PlanStatus, Color)] = [
            (.drafting, .secondary), (.running, .blue), (.paused, .secondary), (.needsAttention, .orange),
            (.completed, .green), (.merged, .purple), (.aborted, .secondary), (.archived, .secondary),
        ]
        XCTAssertEqual(colours.map(\.0), KoeCode.PlanStatus.allCases)
        for (status, colour) in colours { XCTAssertEqual(status.tint, colour, "\(status)") }

        for owner in [PlanOwnerKind.user, .session, nil] {
            XCTAssertEqual(try plan(.question, owner: owner).statusTint, .orange, "\(String(describing: owner))")
        }
        XCTAssertEqual(try plan(.question, owner: .koe).statusTint, .secondary)
        XCTAssertEqual(try plan(.running, owner: .koe).statusTint, .blue, "only what needs it")
        XCTAssertEqual(try plan(.reviewed, owner: .koe).statusTint, .green)
    }

    // MARK: Cards

    /// One card per stop, with the block, why and the button of that cause; Koe's plans have none.
    func testEachStopOfThePersonHasItsCard() throws {
        let buttons: [Fixture.Moment: String] = [
            .contract: L10n.planStepCardContract, .changedContract: L10n.planStepCardContract, .question: L10n.planStepCardAnswer,
        ]
        for moment in Fixture.Moment.stops {
            let number = try XCTUnwrap(Fixture.stopped(at: moment))
            for owner in [PlanOwnerKind.user, .session, nil] {
                let cards = cards(try plan(moment, owner: owner))
                XCTAssertEqual(cards.map(\.id), [Fixture.id(number)], "\(moment)")
                guard case .stop(let step, let block) = try XCTUnwrap(cards.first) else { return XCTFail("\(moment)") }
                let stop = try XCTUnwrap(step.stop)
                XCTAssertEqual(block?.id, Fixture.id(.block), "the block, not the parallel step: \(moment)")
                let title = L10n.planCardTitle(cards[0])
                XCTAssertTrue(title.hasPrefix("Pagos con tarjeta: "), title)
                XCTAssertTrue(title.lowercased().hasSuffix(L10n.planStepStopReason(stop).lowercased()), title)
                XCTAssertEqual(L10n.planCardButton(stop), buttons[moment] ?? L10n.planStepCardReview, "\(moment)")
            }
            XCTAssertTrue(cards(try plan(moment, owner: .koe)).isEmpty, "\(moment)")
        }
        XCTAssertEqual(Set([L10n.planStepCardContract, L10n.planStepCardAnswer, L10n.planStepCardReview]).count, 3)
    }

    func testTheCardsFollowTheStops() throws {
        // Nothing waits in a plan at work, nor in one that ended with a step left stopped.
        XCTAssertTrue(cards(try plan(.running)).isEmpty)
        XCTAssertTrue(cards(try plan(.question) { $0.status = .aborted }).isEmpty)
        XCTAssertEqual(cards(try plan(.question) { $0.status = .paused }).count, 1, "a paused plan's question still waits")

        // A card for each stop, in the plan's order: a block's own, one inside it and one in no block.
        let several = try plan(.question) { wire in
            let stop = wire.steps?[4].stop
            wire.steps?[8].stop = stop
            wire.steps?[0].stop = stop
        }
        let cards = cards(several)
        XCTAssertEqual(cards.map(\.id), [Fixture.id(.block), Fixture.id(.receipt), Fixture.id(.docs)])
        XCTAssertEqual(cards.count, several.pulse.waiting)
        XCTAssertTrue(L10n.planCardTitle(cards[0]).hasPrefix("Pagos con tarjeta: "))
        XCTAssertTrue(L10n.planCardTitle(cards[2]).hasPrefix("#9 Documentación: "))
    }

    // MARK: The action

    func testTheHeaderHasTheOneActionThatIsDue() throws {
        let actions: [(KoeCode.PlanStatus, KoeWire.PlanStatus, PlanHeaderAction?)] = [
            (.drafting, .drafting, .start), (.running, .running, .pause), (.needsAttention, .needsAttention, .pause),
            (.paused, .paused, .resume), (.merged, .merged, nil), (.aborted, .aborted, nil), (.archived, .archived, nil),
        ]
        for (status, wire, action) in actions {
            for owner in [PlanOwnerKind.user, .koe, nil] {
                let plan = try plan(.running, owner: owner) { $0.status = wire }
                XCTAssertEqual(plan.status, status)
                XCTAssertEqual(plan.headerAction, action, "\(status)")
                XCTAssertFalse(cards(plan).contains { if case .integrate = $0 { true } else { false } }, "\(status)")
            }
        }
    }

    /// A completed plan is integrated from one place, whoever owns it and reviewed or not: its
    /// card, or the header when it is Koe's.
    func testACompletedPlanHasExactlyOneIntegrate() throws {
        for moment in Self.completed {
            for owner in [PlanOwnerKind.user, .session, .koe, nil] {
                let plan = try plan(moment, owner: owner)
                let reviewed = plan.unreviewed != true
                let cards = cards(plan)
                XCTAssertEqual(cards, owner == .koe ? [] : [.integrate(reviewed: reviewed)], "\(moment)")
                XCTAssertEqual(cards.count + (plan.headerAction == .integrate ? 1 : 0), 1, "\(moment)")
            }
        }
        XCTAssertEqual(L10n.planCardTitle(.integrate(reviewed: true)), L10n.planToIntegrateTitle)
        XCTAssertNotEqual(L10n.planCardTitle(.integrate(reviewed: false)), L10n.planToIntegrateTitle,
                          "a plan with changes no review covers does not say it is reviewed")
    }

    // MARK: The facts

    func testACompletedPlanSaysItIsAllReviewedWithItsRounds() throws {
        func rounds(_ plan: KoeCode.Plan) -> Int? { plan.correctionRounds(plan.stepTree) }
        XCTAssertEqual(rounds(try plan(.reviewed)), 0)
        XCTAssertEqual(rounds(try plan(PlanLongFixture.plan(.completed))), 1)
        XCTAssertEqual(rounds(try plan(PlanLongFixture.plan(.completed)) { $0.status = .merged }), 1)
        XCTAssertNil(rounds(try plan(PlanLongFixture.plan(.running))), "it has not ended")
        XCTAssertNil(rounds(try plan(.unreviewed)))
        XCTAssertNil(rounds(try plan(.outdated)))
        XCTAssertNil(rounds(try plan(.reviewed) { $0.steps = nil }), "a plan with no steps reviewed nothing")

        XCTAssertEqual(L10n.planAllReviewed(rounds: 0), L10n.planAllReviewed)
        XCTAssertEqual(L10n.planAllReviewed(rounds: 2), L10n.planAllReviewed + " · " + L10n.planCorrectionRounds(count: 2))
    }

    func testTheHeadersTimeIsThatOfThePlan() throws {
        let start = Date(timeIntervalSince1970: 1_000_000)
        func elapsed(_ status: KoeCode.PlanStatus, minutes: Double, finished: Bool) throws -> String {
            var plan = try plan(.running)
            plan.status = status
            plan.startedAt = start
            plan.finishedAt = finished ? start.addingTimeInterval(minutes * 60) : nil
            return L10n.planElapsed(try XCTUnwrap(plan.elapsed(at: start.addingTimeInterval(minutes * 60))))
        }
        let time = PlanDuration.text(331 * 60)
        XCTAssertEqual(try elapsed(.running, minutes: 331, finished: false), L10n.planElapsedGoing(duration: time))
        XCTAssertEqual(try elapsed(.completed, minutes: 331, finished: true), L10n.planElapsedTook(duration: time))
    }

    // MARK: More plan data

    func testMorePlanDataSaysOnlyWhatTheEngineGave() throws {
        func rows(_ plan: KoeCode.Plan) -> [PlanDatum] { plan.moreData() }
        func value(_ kind: PlanDatum.Kind, _ plan: KoeCode.Plan) -> String? { rows(plan).first { $0.kind == kind }?.value }

        let long = try plan(PlanLongFixture.plan(.completed))
        XCTAssertEqual(rows(long).map(\.kind), [.branch, .worktrees, .agents, .cost])
        XCTAssertEqual(value(.branch, long), "plan/21-biblioteca-en-todos-los-dispositivos")
        XCTAssertEqual(value(.worktrees, long), L10n.planWorktreesLanes(count: 3), "its own and the two parallel blocks'")
        XCTAssertEqual(rows(long)[1].label, L10n.planDataWorktrees(count: 3))
        let agents = try XCTUnwrap(long.spend?.agents)
        XCTAssertEqual(value(.agents, long), L10n.planAgentsWorkedTurns(
            agents: Int(agents), time: PlanDuration.text(TimeInterval(agents * 23 * 60)), turns: (Int(agents) * 58).formatted()))
        XCTAssertTrue(try XCTUnwrap(value(.cost, long)).contains("USD"))

        // One worktree; no agent told its cost.
        let one = try plan(.question) {
            $0.run?.worktrees = [KoeWire.PlanWorktree(repoRoot: "/Proyectos/tienda", path: "/Planes/12/tienda")]
        }
        XCTAssertEqual(rows(one).map(\.kind), [.branch, .worktrees, .agents])
        XCTAssertEqual(value(.worktrees, one), L10n.planWorktreeOwn)
        XCTAssertEqual(rows(one)[1].label, L10n.planDataWorktrees(count: 1))
        XCTAssertEqual(rows(one)[1].help, "/Planes/12/tienda")

        // Several repositories, with and without parallel blocks.
        let two = ["api", "web"].map { KoeWire.PlanWorktree(repoRoot: "/Proyectos/\($0)", path: "/Planes/12/\($0)") }
        XCTAssertEqual(value(.worktrees, try plan(.question) { $0.run?.worktrees = two }), L10n.planWorktreesRepositories(count: 2))
        XCTAssertEqual(value(.worktrees, try plan(PlanLongFixture.plan(.running)) { $0.run?.worktrees = two }),
                       L10n.planWorktreesRepositoriesLanes(count: 4))

        // Launched, and no agent yet; its first agent at work; and before it is launched.
        XCTAssertEqual(rows(try plan(.running) { $0.spend = nil }).map(\.kind), [.branch], "no worktree is told")
        XCTAssertEqual(value(.agents, try plan(.running) { $0.spend = PlanSpend(agents: 1) }), "1")
        XCTAssertTrue(rows(try plan(.running) { $0.status = .drafting; $0.run = nil; $0.spend = nil }).isEmpty)
    }

    // MARK: The number on the tab

    /// The Plan tab's number is the project's: the stops of its open plans that wait for the person.
    func testTheTabCountsTheStopsOfTheProjectsPlans() throws {
        let projects = EngineProjectData { throw CancellationError() }
        let project = try XCTUnwrap(UUID(uuidString: Fixture.projectID))
        XCTAssertEqual(projects.planStopsForPerson(inProject: nil), 0)
        XCTAssertEqual(projects.planStopsForPerson(inProject: project), 0, "not loaded")

        var mine = Fixture.plan(.question)
        mine.run?.owner = .user
        var koes = PlanLongFixture.plan(.running)
        koes.run?.owner = .koe
        projects.plans(for: project).showForDemo([mine, koes])
        XCTAssertEqual(projects.planStopsForPerson(inProject: project), 1)
        koes.run?.owner = .session
        projects.plans(for: project).showForDemo([mine, koes])
        XCTAssertEqual(projects.planStopsForPerson(inProject: project), 2)
        projects.plans(for: project).showForDemo([Fixture.plan(.running), PlanLongFixture.plan(.completed)])
        XCTAssertEqual(projects.planStopsForPerson(inProject: project), 0)
        projects.reset()
    }
}
