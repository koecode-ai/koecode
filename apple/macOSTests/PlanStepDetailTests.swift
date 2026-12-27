// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// The detail of a step: where it opens, what it says of the step and where it is, the answers to
/// its stop, what there is to read by its type, a verdict's order and what followed a review that
/// did not pass, and what the step spent. The reading itself is `PlanStepsTests`'.
@MainActor
final class PlanStepDetailTests: XCTestCase {
    private typealias Fixture = PlanStepFixture
    private typealias Number = PlanStepFixture.Number
    private typealias Long = PlanLongFixture

    private func tree(_ moment: Fixture.Moment, owner: PlanOwnerKind? = .user,
                      change: (inout KoeWire.Plan) -> Void = { _ in }) throws -> PlanStepTree {
        var wire = Fixture.plan(moment)
        wire.run?.owner = owner
        change(&wire)
        return try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree
    }

    private func node(_ number: Number, in tree: PlanStepTree) throws -> PlanStepTree.Node {
        try XCTUnwrap(tree.node(Fixture.id(number)))
    }

    private func long(_ moment: Long.Moment = .running, change: (inout [PlanStep]) -> Void = { _ in }) throws -> PlanStepTree {
        var wire = Long.plan(moment)
        change(&wire.steps!)
        return try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree
    }

    private func node(_ number: Int64, in tree: PlanStepTree) throws -> PlanStepTree.Node {
        try XCTUnwrap(tree.node(Long.id(number)))
    }

    // MARK: Where it opens

    /// Beside the steps on the Mac and on an iPad with room for both, over them where there is
    /// none, and on the iPhone's stack at any width.
    func testWhereTheDetailOpens() {
        let cases: [(Bool, CGFloat?, PlanDetailPlacement)] = [
            (false, 1200, .panel), (false, 780, .panel), (false, 779, .sheet), (false, 500, .sheet), (false, nil, .sheet),
            (true, 402, .pushed), (true, 1200, .pushed), (true, nil, .pushed),
        ]
        for (pushes, width, placement) in cases {
            XCTAssertEqual(PlanDetailPlacement(pushesDetails: pushes, width: width), placement, "\(pushes) \(String(describing: width))")
        }
        XCTAssertEqual(PlanDetailPlacement.panelWidth, 360)
    }

    func testTheTabShowsThePlanPickedOrTheOneMostInNeed() throws {
        let running = try XCTUnwrap(EnginePlanWire.plan(Long.plan(.completed)))
        let asking = try XCTUnwrap(EnginePlanWire.plan(Fixture.plan(.question)))
        let data = PlanBoardData(plans: [running, asking], overlaps: { _ in [] })
        XCTAssertEqual(data.plan(running.id)?.id, running.id)
        XCTAssertEqual(data.plan(nil)?.id, asking.id)
        XCTAssertEqual(data.plan(UUID())?.id, asking.id, "the one picked left the project")
    }

    // MARK: What it says of the step

    func testAStepSaysWhereItIs() throws {
        let tree = try long()
        func path(_ number: Int64) throws -> [Int64] { tree.path(to: try node(number, in: tree)).map(\.number) }
        XCTAssertEqual(try path(Long.contractNumber), [35], "its block, not those around it")
        XCTAssertEqual(try path(33), [28, 30], "a piece: the block, and the step that was split")
        XCTAssertEqual(try path(30), [28], "the step that was split is in its block")
        XCTAssertEqual(try path(44), [], "a step of the plan itself")
        XCTAssertEqual(try path(1), [], "nor is a block in itself")
        XCTAssertEqual(L10n.planStepDetailTitle(try node(Long.contractNumber, in: tree)), "#36 · \(L10n.planStepTypeContract)")
    }

    /// A stopped step took until it stopped, and has been waiting since.
    func testTheTimeOfAStoppedStepEndsWhereItStopped() throws {
        let now = Date(timeIntervalSince1970: TimeInterval(Fixture.launchedAt) / 1000 + 100 * 60)
        let stopped = try node(.receipt, in: try tree(.question)).times(at: now)
        // It started 20 minutes in, stopped at 40 and it is minute 100.
        XCTAssertEqual(stopped.spent, .took(20 * 60))
        XCTAssertEqual(stopped.waiting, 60 * 60)
        let working = try node(.receipt, in: try tree(.running)).times(at: now)
        XCTAssertEqual(working.spent, .going(80 * 60))
        XCTAssertNil(working.waiting)
        let done = try node(.checkout, in: try tree(.reviewed)).times(at: now)
        XCTAssertEqual(done.spent, .took(44 * 60))
        XCTAssertNil(done.waiting)
        let pending = try node(.docs, in: try tree(.running)).times(at: now)
        XCTAssertNil(pending.spent)
        XCTAssertNil(pending.waiting)
        // Left where it stopped by a plan that was aborted: it waits for nobody.
        let left = try node(.receipt, in: try tree(.question) { $0.status = .aborted }).times(at: now)
        XCTAssertEqual(left.spent, .took(20 * 60))
        XCTAssertNil(left.waiting)
    }

    func testTheBadgeSaysTheStateAndOnlyThePersonsIsOrange() throws {
        let cases: [(Fixture.Moment, Number, PlanOwnerKind?, String, Color?)] = [
            (.contract, .contract, .user, L10n.planStepWaitsApproval, .orange),
            (.contract, .contract, .session, L10n.planStepWaitsApproval, .orange),
            (.contract, .contract, nil, L10n.planStepWaitsApproval, .orange),
            (.contract, .contract, .koe, L10n.planStepWaitsKoe, nil),
            (.question, .receipt, .user, L10n.planStepWaitsPerson, .orange),
            (.question, .block, .user, L10n.planStepWaitsPerson, .orange),
            (.rounds, .review, .koe, L10n.planStepWaitsKoe, nil),
            (.running, .receipt, .user, L10n.planStepStatusRunning, .blue),
            (.paused, .receipt, .user, L10n.planStatus(.paused), nil),
            (.running, .docs, .user, L10n.planStepStatusPending, nil),
            (.reviewed, .review, .user, L10n.planStepStatusDone, .green),
            (.outdated, .review, .user, L10n.planReviewOutdated, nil),
        ]
        for (moment, number, owner, text, tint) in cases {
            let node = try node(number, in: try tree(moment, owner: owner))
            XCTAssertEqual(L10n.planStepBadge(node), text, "\(moment) \(number) \(String(describing: owner))")
            XCTAssertEqual(node.badgeTint, tint, "\(moment) \(number) \(String(describing: owner))")
        }
        let failed = try node(Long.failedReviewNumber, in: try long())
        XCTAssertEqual(L10n.planStepBadge(failed), L10n.planReviewNotPassed)
        XCTAssertEqual(failed.badgeTint, .red)
    }

    // MARK: Its stop

    /// Whoever owns the plan, the answers are those the engine takes for the stop.
    func testEveryStopOffersTheSameAnswersWhoeverOwnsThePlan() throws {
        for moment in Fixture.Moment.stops {
            let number = try XCTUnwrap(Fixture.stopped(at: moment))
            let offers = try [PlanOwnerKind.user, .session, .koe, nil].map {
                try XCTUnwrap(try node(number, in: try tree(moment, owner: $0)).step.stop).offer
            }
            XCTAssertEqual(Set(offers.map { "\($0)" }).count, 1, "\(moment)")
            let stop = try XCTUnwrap(try node(number, in: try tree(moment)).step.stop)
            XCTAssertEqual(offers[0].text, stop.answers?.contains(.text), "\(moment)")
            XCTAssertEqual(offers[0].plain != nil, stop.answers?.contains(.asIs), "\(moment)")
            XCTAssertEqual(offers[0].skip, stop.answers?.contains(.skip), "\(moment)")
        }
    }

    /// The field opens, closes and opens again with what was written; while it is open nothing goes
    /// on without a text, and once closed nothing written is sent. One answer, sent once.
    func testAskingForChangesKeepsWhatWasWritten() throws {
        for moment in Fixture.Moment.stops {
            let step = try node(try XCTUnwrap(Fixture.stopped(at: moment)), in: try tree(moment)).step
            let stop = try XCTUnwrap(step.stop)
            let contract = stop.approvesContract ? Fixture.contract : nil
            var form = PlanStopForm()
            if stop.approvesContract {
                XCTAssertFalse(form.canWrite(for: stop, showing: nil), "\(moment): a contract is answered once it is shown")
                form.write(for: stop, showing: nil)
                XCTAssertFalse(form.isWriting(for: stop))
                XCTAssertNil(form.send(.asIs, for: stop, showing: nil), "\(moment)")
            }
            form.write(for: stop, showing: contract)
            guard stop.offer.text else {
                XCTAssertEqual(moment, .changedContract)
                XCTAssertFalse(form.isWriting(for: stop), "there is nobody to give a text to")
                XCTAssertEqual(form.send(.asIs, for: stop, showing: contract), .answer(nil))
                continue
            }
            XCTAssertTrue(form.isWriting(for: stop), "\(moment)")
            form.draft = "Falta el caso pendiente."
            XCTAssertNil(form.send(.asIs, for: stop, showing: contract), "\(moment)")

            form.stopWriting()
            XCTAssertFalse(form.isWriting(for: stop))
            XCTAssertEqual(form.draft, "Falta el caso pendiente.", "\(moment): closing the field keeps it")
            XCTAssertNil(form.send(.text, for: stop, showing: contract))
            XCTAssertEqual(form.send(.asIs, for: stop, showing: contract), .answer(nil), "\(moment): and never sends it")

            form.write(for: stop, showing: contract)
            XCTAssertEqual(form.draft, "Falta el caso pendiente.")
            if stop.approvesContract {
                XCTAssertNil(form.send(.text, for: stop, showing: nil), "the contract changed meanwhile and is being read")
            }
            XCTAssertEqual(form.begin(.text, for: stop, showing: contract), .answer("Falta el caso pendiente."), "\(moment)")
            XCTAssertNil(form.begin(.text, for: stop, showing: contract), "\(moment): once")
            form.end(stop, accepted: false)
            XCTAssertEqual(form.draft, "Falta el caso pendiente.", "\(moment): refused")
            XCTAssertTrue(form.isWriting(for: stop))
        }
    }

    func testAContractIsAskedAboutWithWhatApprovingItDoes() throws {
        let tree = try long()
        let contract = try node(Long.contractNumber, in: tree).step
        XCTAssertEqual(tree.stepAfterContract(contract)?.number, 37)
        let said = L10n.planContractApproval(try XCTUnwrap(contract.stop), criteria: 4, next: tree.stepAfterContract(contract))
        XCTAssertEqual(said, "\(L10n.planContractCriteria(count: 4)) \(L10n.planContractApproveStarts(step: "Construcción"))")
        // A contract its owner changed starts no step: what is left of its own is done again.
        let changed = try node(.receipt, in: try self.tree(.changedContract)).step
        XCTAssertNil(tree.stepAfterContract(changed))
        XCTAssertEqual(L10n.planContractApproval(try XCTUnwrap(changed.stop), criteria: 2, next: nil),
                       "\(L10n.planContractCriteria(count: 2)) \(L10n.planStepChangedContractHint)")
        XCTAssertEqual(L10n.planStepPlainAnswer(.approveContract), L10n.planStepApproveContract)
        let question = try XCTUnwrap(try node(.receipt, in: try self.tree(.question)).step.stop)
        XCTAssertNotEqual(L10n.planStepWriteAnswer(question), L10n.planStepWriteAnswer(try XCTUnwrap(contract.stop)))
    }

    // MARK: Giving it up

    func testAStepIsGivenUpOnlyWhereTheEngineTakesIt() throws {
        func offers(_ moment: Fixture.Moment, _ number: Number, _ status: KoeWire.PlanStatus? = nil) throws -> Bool {
            try node(number, in: try tree(moment) { if let status { $0.status = status } }).offersSkip
        }
        XCTAssertTrue(try offers(.question, .receipt))
        XCTAssertTrue(try offers(.running, .receipt), "at work")
        XCTAssertTrue(try offers(.running, .docs), "still to start")
        XCTAssertTrue(try offers(.paused, .receipt))
        XCTAssertTrue(try offers(.running, .block), "with every step it holds")
        XCTAssertFalse(try offers(.running, .checkout), "done")
        XCTAssertFalse(try offers(.contract, .contract), "the engine does not take it for this stop")
        XCTAssertFalse(try offers(.running, .docs, .drafting), "not launched")
        XCTAssertFalse(try offers(.running, .docs, .aborted))
        XCTAssertFalse(try node(40, in: try long()).offersSkip, "the contract of a block, stopped or not")
        XCTAssertFalse(try node(.docs, in: try tree(.running) { $0.steps?[8].status = .skipped }).offersSkip, "already")

        // A step that is not stopped is given up once; refused, it can be sent again.
        var form = PlanStopForm()
        XCTAssertNil(form.send(.asIs, for: nil, showing: nil))
        XCTAssertNil(form.send(.text, for: nil, showing: nil))
        XCTAssertEqual(form.begin(.skip, for: nil, showing: nil), .skip)
        XCTAssertNil(form.begin(.skip, for: nil, showing: nil))
        form.end(nil, accepted: false)
        XCTAssertEqual(form.begin(.skip, for: nil, showing: nil), .skip)
        form.end(nil, accepted: true)
        XCTAssertNil(form.begin(.skip, for: nil, showing: nil))
    }

    // MARK: What there is to read

    func testTheTabsAreThoseOfItsType() throws {
        let tree = try long()
        let cases: [(Int64, [PlanStepTab])] = [
            (Long.contractNumber, [.contract, .handoff, .brief]), (Long.failedReviewNumber, [.verdict, .brief]),
            (33, [.handoff, .brief]), (30, [.handoff, .brief]), (18, [.handoff, .brief]), (41, [.handoff, .brief]),
            (35, [.contract, .brief]), (20, [.brief]),
        ]
        for (number, tabs) in cases { XCTAssertEqual(try node(number, in: tree).tabs, tabs, "#\(number)") }
        XCTAssertEqual(try node(.receipt, in: try self.tree(.changedContract)).tabs, [.contract, .handoff, .brief],
                       "a contract of its own is there to be read before it is approved")
        XCTAssertEqual(L10n.planStepTab(.contract, contract: Long.contract), "\(L10n.planStepContract) · 4")
        XCTAssertEqual(L10n.planStepTab(.contract, contract: nil), L10n.planStepContract)
    }

    func testAnEmptyTabSaysWhy() throws {
        func said(_ moment: Fixture.Moment, _ number: Number, _ tab: PlanStepTab) throws -> String {
            L10n.planStepAbsence(try node(number, in: try tree(moment)).absence, of: tab)
        }
        XCTAssertEqual(try said(.running, .receipt, .handoff), L10n.planStepHandoffLater)
        XCTAssertEqual(try said(.paused, .receipt, .handoff), L10n.planStepHandoffLater)
        XCTAssertEqual(try said(.question, .receipt, .handoff), L10n.planStepHandoffLater)
        XCTAssertEqual(try said(.running, .review, .verdict), L10n.planStepNotStarted)
        XCTAssertEqual(try said(.reviewed, .docs, .handoff), L10n.planStepNothingLeft)
        XCTAssertEqual(try said(.running, .build, .brief), L10n.planStepNoBrief)
        XCTAssertEqual(L10n.planStepAbsence(.toCome, of: .verdict), L10n.planStepVerdictLater)
        XCTAssertEqual(L10n.planStepAbsence(.toCome, of: .contract), L10n.planStepContractLater)
    }

    func testAVerdictPutsFirstWhatIsNotMet() throws {
        let verdict = try XCTUnwrap(Long.fullStep(Long.failedReviewNumber, at: .running)?.verdict)
        XCTAssertEqual(verdict.criteriaToRead.map(\.index), [1, 3, 0, 2])
        XCTAssertEqual(verdict.criteriaToRead.map(\.judged.met), [false, false, true, true])
        XCTAssertEqual(verdict.criteriaMet, .init(done: 2, total: 4))
        XCTAssertEqual(verdict.findingsByKind.map(\.kind), [.blocking, .note])
        XCTAssertEqual(verdict.findingsByKind.map(\.texts.count), [2, 1])
        XCTAssertEqual(L10n.planStepVerdictSummary(verdict), [
            .init(text: L10n.planReviewNotPassed, tone: .bad), .init(text: L10n.planStepCriteriaMet(met: 2, total: 4)),
            .init(text: L10n.planFindingsBlocking(count: 2)), .init(text: L10n.planFindingsNotes(count: 1)),
        ])
        let mixed = PlanStepVerdict(criteria: [], findings: [
            PlanFinding(kind: .unknown("later"), text: "a"), PlanFinding(kind: .note, text: "b"), PlanFinding(kind: .blocking, text: "c"),
        ])
        XCTAssertEqual(mixed.findingsByKind.map(\.kind), [.blocking, .note, .unknown("later")], "no finding is lost")
    }

    // MARK: What followed a review

    func testAReviewThatDidNotPassSaysWhatFollowedIt() async throws {
        let tree = try long()
        let failed = try node(Long.failedReviewNumber, in: tree).step
        let next = try XCTUnwrap(tree.correction(of: failed))
        XCTAssertEqual([next.fix.number, next.review.number], [18, 19], "both by the review they follow")
        let listing = try XCTUnwrap(PlanStepListing(failed.id, in: tree))
        XCTAssertEqual(listing.nextReview?.number, 19)

        // How many criteria the second one found met is in its verdict, read with the step.
        XCTAssertNil(PlanReviewSequel(of: failed, in: tree, nextVerdict: nil), "not read yet")
        var asked: [String] = []
        let answered = await PlanStepReading.read(listing, planId: UUID()) { _, stepId in
            asked.append(stepId)
            let number = try XCTUnwrap(tree.node(stepId)?.step.number)
            return try XCTUnwrap(Long.fullStep(number, at: .running))
        }
        XCTAssertEqual(asked, [failed.id, Long.id(10), Long.id(19)], "the step, whose contract it judged and what followed")
        let state = PlanStepDetailState(try XCTUnwrap(answered), for: listing)
        let sequel = try XCTUnwrap(PlanReviewSequel(of: failed, in: tree, nextVerdict: state.nextVerdict))
        XCTAssertTrue(sequel.passed)
        XCTAssertEqual(L10n.planReviewSequel(sequel), L10n.planReviewFixPassed(fix: 18, review: 19, round: 2, met: 4, total: 4))

        // The correction did not pass either.
        let twice = try long { steps in
            let index = steps.firstIndex { $0.number == 19 }!
            steps[index].metrics?.findings = PlanFindingCounts(blocking: 1, notes: 0, preexisting: 0)
        }
        let verdict = Long.fullStep(Long.failedReviewNumber, at: .running)?.verdict
        let again = try XCTUnwrap(PlanReviewSequel(of: failed, in: twice, nextVerdict: verdict))
        XCTAssertFalse(again.passed)
        XCTAssertEqual(L10n.planReviewSequel(again), L10n.planReviewFixNotPassed(fix: 18, review: 19, round: 2, met: 2, total: 4))

        // Still at it: there is no verdict to read, and nothing else is asked for.
        func inCourse(fix: PlanStepStatus) throws -> PlanStepTree {
            try long { steps in
                for index in steps.indices where [18, 19].contains(steps[index].number) {
                    steps[index].status = steps[index].number == 18 ? fix : .pending
                    if steps[index].number == 19 || fix != .done { steps[index].finishedAt = nil }
                }
            }
        }
        let correcting = try inCourse(fix: .running)
        XCTAssertNil(PlanStepListing(failed.id, in: correcting)?.nextReview)
        XCTAssertEqual(L10n.planReviewSequel(try XCTUnwrap(PlanReviewSequel(of: failed, in: correcting, nextVerdict: nil))),
                       L10n.planReviewFixGoing(fix: 18, review: 19))
        XCTAssertEqual(L10n.planReviewSequel(try XCTUnwrap(PlanReviewSequel(of: failed, in: try inCourse(fix: .done), nextVerdict: nil))),
                       L10n.planReviewFixDone(fix: 18, review: 19))

        // Nothing follows a review that passed, nor one whose correction was given up.
        let passed = try node(9, in: tree).step
        XCTAssertNil(tree.correction(of: passed))
        XCTAssertNil(PlanReviewSequel(of: passed, in: tree, nextVerdict: nil))
        XCTAssertNil(PlanReviewSequel(of: failed, in: try inCourse(fix: .skipped), nextVerdict: nil))
        XCTAssertNil(tree.correction(of: try node(18, in: tree).step), "only of a review")
    }

    // MARK: What it spent

    func testWhatAStepSpentIsOnlyWhatItsAgentsTold() throws {
        var step = try node(.checkout, in: try tree(.reviewed)).step
        XCTAssertEqual(step.spendRows().map(\.kind), [.agents, .agentTime, .turns, .tokens], "no agent told a cost")
        XCTAssertEqual(step.spendRows()[0].value, "1 · claude-opus-5-5")
        XCTAssertEqual(step.spendRows()[1].value, PlanDuration.text(11 * 60))
        XCTAssertEqual(step.spendRows()[2].value, "38")
        let tokens = step.spendRows()[3].value
        XCTAssertEqual(tokens.components(separatedBy: " · ").count, 3, "each count by its kind, none added up: \(tokens)")
        step.usage?.costMicroUsd = 3_920_000
        XCTAssertEqual(step.spendRows().last, PlanDatum(kind: .cost, label: L10n.planStepCost, value: L10n.planCost(3.92),
                                                      help: L10n.planTotalCostHelp))
        step.metrics?.tokens = nil
        step.usage?.turns = 0
        XCTAssertEqual(step.spendRows().map(\.kind), [.agents, .agentTime, .tokens, .cost])
        XCTAssertEqual(step.spendRows()[2].value, L10n.planTokensUntold)
        XCTAssertTrue(try node(.receipt, in: try tree(.running)).step.spendRows().isEmpty, "its agent is at work")
        XCTAssertTrue(try node(.build, in: try tree(.reviewed)).step.spendRows().isEmpty, "it has no agent")
    }
}
