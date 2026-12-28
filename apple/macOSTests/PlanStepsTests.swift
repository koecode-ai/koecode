// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A plan made of steps as the Plan tab reads it: the tree built
/// from the engine's flat list, what its header says, what a stop asks and what the tab
/// sends to answer it, to skip it and to integrate the plan.
@MainActor
final class PlanStepsTests: XCTestCase {
    private typealias Fixture = PlanStepFixture
    private typealias Number = PlanStepFixture.Number

    private func plan(_ moment: Fixture.Moment) throws -> KoeCode.Plan {
        try XCTUnwrap(EnginePlanWire.plan(Fixture.plan(moment)))
    }

    private func step(_ number: Number, in plan: KoeCode.Plan) throws -> PlanStep {
        try XCTUnwrap(plan.stepTree.node(Fixture.id(number))?.step)
    }

    private func bareStep(_ id: String, number: Int64, parent: String? = nil, kind: PlanStepKind = .work,
                          mode: PlanStepMode = .serial) -> PlanStep {
        var step = PlanStep(id: id, number: number, title: "Paso \(number)", kind: kind, mode: mode, dependsOn: [],
                            checkpoint: false, planner: false, workspace: false, auto: false)
        step.parentID = parent
        return step
    }

    // MARK: The tree

    func testTheTreeIsBuiltFromTheEnginesFlatList() throws {
        let plan = try plan(.running)
        let tree = plan.stepTree
        XCTAssertEqual(tree.nodes.map { Int($0.step.number) }, [1, 2, 3, 4, 5, 6, 7, 8, 9])
        XCTAssertEqual(tree.nodes.map(\.depth), [0, 1, 1, 2, 2, 2, 2, 1, 0])
        XCTAssertEqual(tree.nodes.map(\.type),
                       [.block, .contract, .parallel, .work, .work, .planner, .work, .review, .work])
        XCTAssertEqual(tree.nodes.filter(\.holdsSteps).map { Int($0.step.number) }, [1, 3])
        XCTAssertEqual(tree.holder(of: try step(.receipt, in: plan))?.number, 3)
        XCTAssertNil(tree.holder(of: try step(.docs, in: plan)))

        // A folded block hides every step it holds, however deep, and nothing else folds.
        var folding = PlanStepFolding()
        XCTAssertEqual(folding.rows(of: tree).map { Int($0.step.number) }, [1, 9])
        folding.toggle(try XCTUnwrap(tree.node(Fixture.id(.block))))
        XCTAssertEqual(folding.rows(of: tree).count, 9)
        for number in [Number.build, .checkout] {
            folding.toggle(try XCTUnwrap(tree.node(Fixture.id(number))))
            XCTAssertEqual(folding.rows(of: tree).count, 9, "a parallel step and one that holds none fold nothing")
        }

        // Who added a step that nobody planned.
        XCTAssertNil(L10n.planStepAddedBy(try step(.checkout, in: plan), in: tree))
        XCTAssertTrue(try XCTUnwrap(L10n.planStepAddedBy(try step(.pricingPage, in: plan), in: tree)).contains("#6"))
        var engines = bareStep("e", number: 1, kind: .review)
        engines.auto = true
        XCTAssertNotNil(L10n.planStepAddedBy(engines, in: PlanStepTree([engines])))
        var orphan = bareStep("o", number: 2)
        orphan.addedBy = "gone"
        XCTAssertNotNil(L10n.planStepAddedBy(orphan, in: PlanStepTree([orphan])), "its adder left the plan")
    }

    func testATreeTheAppDoesNotExpectStillShowsEveryStep() {
        // A holder that is not in the list, steps that hold each other and kinds of a later engine.
        let lost = bareStep("a", number: 1, parent: "missing")
        let first = bareStep("b", number: 2, parent: "c")
        let second = bareStep("c", number: 3, parent: "b", mode: .unknown("race"))
        let own = bareStep("d", number: 4, parent: "d", kind: .unknown("audit"))
        let tree = PlanStepTree([lost, first, second, own])
        XCTAssertEqual(Set(tree.nodes.map(\.id)), ["a", "b", "c", "d"])
        XCTAssertEqual(tree.nodes.count, 4, "each step once")
        XCTAssertEqual(tree.node("a")?.depth, 0)
        XCTAssertEqual(tree.node("d")?.type, .other("audit"))
        XCTAssertEqual(L10n.planStepType(.other("audit")), "audit")
        XCTAssertTrue(tree.nodes.contains { $0.type == .other("race") })
        XCTAssertNil(tree.contractHolder(of: bareStep("r", number: 9, parent: "b", kind: .review)), "no endless walk")
        XCTAssertTrue(PlanStepTree([]).nodes.isEmpty)
    }

    // MARK: The mirror

    func testAnUpsertCarriesOnlyTheChangedStepsAndTheOrderOfAll() throws {
        var list = EnginePlanList(projectId: try XCTUnwrap(EngineID.app(Fixture.projectID)))
        list.load(list: 10)
        list.load(plan: PlanGetResult(plan: Fixture.plan(.running), overlaps: []), asOfSeq: 10)
        let ids = Number.allCases.map(Fixture.id)

        // One step changed: the others stay as they were.
        var changed = Fixture.plan(.question)
        changed.steps = changed.steps?.filter { $0.id == Fixture.id(.receipt) }
        let upsert = PlanUpsert(projectID: Fixture.projectID, plan: changed, stepIDs: ids)
        XCTAssertEqual(list.apply(EngineEvent(seq: 11, message: upsert.asMessage)), .changed)
        let merged = try XCTUnwrap(list.plans[Fixture.planID])
        XCTAssertEqual(merged.steps?.map(\.id), ids)
        XCTAssertEqual(merged.steps?.first { $0.id == Fixture.id(.receipt) }?.stop?.reason, .question)
        XCTAssertEqual(merged.steps?.first { $0.id == Fixture.id(.checkout) }?.status, .done)
        XCTAssertEqual(merged.status, .needsAttention)

        // A step left the plan and another came: the order is the engine's.
        var grown = Fixture.plan(.question)
        let added = bareStep("00000000-0000-1000-8000-000000000042", number: 10, parent: Fixture.id(.build))
        grown.steps = [added]
        let order = ids.filter { $0 != Fixture.id(.docs) } + [added.id]
        XCTAssertEqual(list.apply(EngineEvent(seq: 12, message: PlanUpsert(
            projectID: Fixture.projectID, plan: grown, stepIDs: order).asMessage)), .changed)
        XCTAssertEqual(list.plans[Fixture.planID]?.steps?.map(\.id), order)

        // The same again changes nothing; a step the app never saw asks for a reload.
        XCTAssertEqual(list.apply(EngineEvent(seq: 13, message: PlanUpsert(
            projectID: Fixture.projectID, plan: grown, stepIDs: order).asMessage)), .unchanged)
        grown.steps = []
        XCTAssertEqual(list.apply(EngineEvent(seq: 14, message: PlanUpsert(
            projectID: Fixture.projectID, plan: grown, stepIDs: order + ["unseen"]).asMessage)), .needsReload)
    }

    func testAPlanWithoutStepsIsAPlanOfStepsWithNone() throws {
        var wire = Fixture.plan(.running)
        wire.steps = nil
        wire.spend = nil
        let plan = try XCTUnwrap(EnginePlanWire.plan(wire))
        XCTAssertNil(plan.unreviewed)
        XCTAssertTrue(plan.stepTree.nodes.isEmpty)
        XCTAssertEqual(plan.pulse, KoeCode.Plan.Pulse(), "nothing done, stopped or at work, of no step")
        XCTAssertTrue(plan.waitingCards(plan.stepTree).isEmpty)
        XCTAssertEqual(plan.barSummary, ProjectPlanSummary(number: plan.number, title: plan.title, status: plan.status,
                                                           done: 0, total: 0),
                       "the status bar counts its steps: none")
        var empty = wire
        empty.steps = []
        XCTAssertEqual(try XCTUnwrap(EnginePlanWire.plan(empty)).pulse, plan.pulse, "an empty list is the same plan")
        // It cannot be launched, and says why; one with steps can, as far as the app knows.
        var drafting = plan
        drafting.status = .drafting
        XCTAssertEqual(PlanTabView.startProblem(drafting, overlaps: []), L10n.planNoStepsToLaunch)
        XCTAssertEqual(PlanTabView.startProblem(try XCTUnwrap(EnginePlanWire.plan(empty)), overlaps: []), L10n.planNoStepsToLaunch)
        XCTAssertNil(PlanTabView.startProblem(try self.plan(.running), overlaps: []))
        for text in [L10n.planNoSteps, L10n.planNoStepsToLaunch] {
            XCTAssertFalse(text.hasPrefix("plan_"), text)
        }

        // Its upserts carry no `step_ids`.
        var list = EnginePlanList(projectId: try XCTUnwrap(EngineID.app(Fixture.projectID)))
        list.load(list: 1)
        list.load(plan: PlanGetResult(plan: wire, overlaps: []), asOfSeq: 1)
        wire.title = "Cobros"
        XCTAssertEqual(list.apply(EngineEvent(seq: 2, message: PlanUpsert(
            projectID: Fixture.projectID, plan: wire).asMessage)), .changed)
        XCTAssertNil(list.plans[Fixture.planID]?.steps)
    }

    func testAStepTheEngineAddedIsNamedByItsTextInTheAppsLanguage() throws {
        var correction = bareStep("correction", number: 16)
        correction.title = "Correct what review #4 found"
        correction.auto = true
        correction.titleText = TextType(code: "plan_step_correction_title", args: ["review": .int(4)],
                                        text: correction.title)
        var review = bareStep("review", number: 17, kind: .review)
        review.title = "Review the correction of what #4 found"
        review.auto = true
        review.titleText = TextType(code: "plan_step_correction_review_title", args: ["review": .int(4)],
                                    text: review.title)
        let renderer = EngineTextRenderer()
        XCTAssertEqual(renderer.render(try XCTUnwrap(correction.titleText), language: "es"),
                       "Corregir lo que encontró la revisión #4")
        XCTAssertEqual(renderer.render(try XCTUnwrap(review.titleText), language: "es"),
                       "Revisar la corrección de lo que encontró #4")
        XCTAssertEqual(renderer.render(try XCTUnwrap(review.titleText), language: "en"), review.title)

        // The views and the texts that name a step take its text, not the agents' title.
        for step in [correction, review] {
            let shown = EngineText.display(try XCTUnwrap(step.titleText))
            XCTAssertEqual(step.shownTitle, shown)
            XCTAssertEqual(L10n.planStepReference(step), "#\(step.number) \(shown)")
        }
        // A step whoever planned titled has no text: its title is shown as it is.
        XCTAssertEqual(bareStep("planned", number: 3).shownTitle, "Paso 3")
    }

    // MARK: The header

    func testTheHeaderCountsStepsAndSaysWhoWaits() throws {
        let running = try plan(.running)
        XCTAssertEqual(running.pulse.total, 9)
        XCTAssertEqual(running.pulse.done, 3, "the steps done")
        XCTAssertEqual(running.pulse.working, 2, "the steps an agent works on, not those that hold them")
        XCTAssertEqual(running.pulse.waiting, 0)
        XCTAssertTrue(L10n.planProgress(running.pulse).contains("3"))

        // A stopped step waits, not the steps that hold it; a skipped step is settled.
        let asked = try plan(.question)
        XCTAssertEqual(asked.pulse.waiting, 1)
        XCTAssertEqual(asked.stepTree.stopped.map { Int($0.number) }, [5])
        var skipped = Fixture.plan(.running)
        skipped.steps?[8].status = .skipped
        XCTAssertEqual(try XCTUnwrap(EnginePlanWire.plan(skipped)).pulse.done, 4)

        XCTAssertNil(running.unreviewed)
        XCTAssertNil(try plan(.reviewed).unreviewed)
        XCTAssertEqual(try plan(.unreviewed).unreviewed, true)
        XCTAssertTrue(running.stepTree.unreviewed.isEmpty)

        for line in [L10n.planStepsSettled(done: 1, total: 4), L10n.planProgress(asked.pulse),
                     L10n.planWaitsPersonCount(count: asked.pulse.waiting), L10n.planUnreviewed, L10n.planStepsTitle] {
            XCTAssertFalse(line.contains("%") || line.hasPrefix("plan_"), line)
        }
    }

    /// The number on the Plan tab: the stops of the project's open plans that wait for the person.
    func testOnlyTheStopsThatWaitForThePersonAreCounted() throws {
        func asked(_ owner: PlanOwnerKind?, _ status: KoeWire.PlanStatus = .needsAttention) throws -> KoeCode.Plan {
            var wire = Fixture.plan(.question)
            wire.status = status
            wire.run?.owner = owner
            return try XCTUnwrap(EnginePlanWire.plan(wire))
        }
        XCTAssertEqual(try asked(.user).run?.owner, .user)
        XCTAssertEqual(try [asked(.user), asked(.koe)].stepsWaitingForPerson, 1, "two plans, one of Koe's")
        XCTAssertEqual(try [asked(nil), asked(.session), asked(.user, .paused)].stepsWaitingForPerson, 3)
        XCTAssertEqual(try [asked(.koe), asked(.user, .aborted), plan(.running), plan(.reviewed)].stepsWaitingForPerson, 0)
        XCTAssertEqual([KoeCode.Plan]().stepsWaitingForPerson, 0)
        // Koe's stop is in the plan all the same, for whoever opens it to answer.
        XCTAssertEqual(try asked(.koe).stepTree.stopped.map { Int($0.number) }, [5])
    }

    func testTheStatusBarSaysHowFarAPlanOfStepsIs() throws {
        // Finished steps of those an agent does or that hold others: what the tab's bar counts.
        let stopped = try plan(.rounds)
        XCTAssertEqual(stopped.barSummary, ProjectPlanSummary(number: stopped.number, title: "Pagos", status: .needsAttention,
                                                              done: 6, total: 9))
        let done = try plan(.reviewed).barSummary
        XCTAssertEqual([done.done, done.total], [9, 9])
        let running = try plan(.running)
        XCTAssertEqual([running.barSummary.done, running.barSummary.total], [running.pulse.done, running.pulse.total])
        XCTAssertEqual(running.barSummary.total, 9)
    }

    func testAPausedPlanShowsNoStepAtWork() throws {
        // At work: the steps an agent does that are running, not those that hold them.
        let running = try plan(.running).stepTree
        XCTAssertEqual(running.nodes.filter(\.isAtWork).map { Int($0.step.number) }, [5, 7])
        XCTAssertTrue(running.nodes.allSatisfy { !$0.isOnHold })
        let receipt = try XCTUnwrap(running.node(Fixture.id(.receipt)))
        XCTAssertEqual(L10n.planStepState(receipt.state), L10n.planStepState(.working))

        // Paused: every status is the same, the plan's own, and nothing of it runs.
        let paused = try plan(.paused)
        XCTAssertEqual(paused.status, .paused)
        XCTAssertEqual(paused.steps?.map(\.status), try plan(.running).steps?.map(\.status), "each step's place in the plan")
        let tree = paused.stepTree
        XCTAssertTrue(tree.nodes.allSatisfy { !$0.isAtWork })
        XCTAssertEqual(tree.pulse.working, 0, "no «N working» of a paused plan")
        XCTAssertEqual(tree.pulse.done, running.pulse.done)
        XCTAssertEqual(tree.nodes.filter(\.isOnHold).map { Int($0.step.number) }, [1, 3, 5, 7], "those that had started")
        for node in tree.nodes where node.isOnHold {
            XCTAssertEqual(L10n.planStepState(node.state), L10n.planStatus(.paused))
            XCTAssertNotEqual(L10n.planStepState(node.state), L10n.planStepState(.working))
        }
        // Its detail says it is the plan that is paused, and how it goes on.
        XCTAssertTrue(L10n.planStepOnHold.contains(L10n.planResume), L10n.planStepOnHold)
        XCTAssertFalse(L10n.planStepOnHold.contains("%") || L10n.planStepOnHold.hasPrefix("plan_"), L10n.planStepOnHold)
        let done = try XCTUnwrap(tree.node(Fixture.id(.checkout)))
        XCTAssertEqual(L10n.planStepState(done.state), L10n.planStepState(.done), "what is done stays done")
        let pending = try XCTUnwrap(tree.node(Fixture.id(.docs)))
        XCTAssertEqual(L10n.planStepState(pending.state), L10n.planStepState(.pending))
        // The tree alone, with no plan to read the pause from, shows the steps as they are listed.
        XCTAssertEqual(PlanStepTree(paused.steps ?? []).pulse.working, 2)
    }

    func testTheSpendSaysOnlyWhatTheEngineTold() throws {
        let atWork = try plan(.running)
        let spend = try XCTUnwrap(atWork.spend)
        let running = PlanSpendFacts(agents: spend.agents, usage: spend.usage, tokens: spend.tokens, atWork: 0)
        XCTAssertEqual(running.agents, 5)
        XCTAssertEqual(running.agentTime, 148 * 60)
        XCTAssertEqual(running.turns, 164)
        XCTAssertNil(running.cost, "no agent reported a cost: none is shown, not 0")
        XCTAssertEqual(running.tokens.map(\.kind), [.input, .output, .cacheRead], "the count no agent gave is absent")
        XCTAssertEqual(running.tokens.map(\.count), [1_240_000, 318_000, 9_600_000])
        XCTAssertEqual(running.tokensToldBy, 4)
        let told = try XCTUnwrap(L10n.planSpendTokens(running))
        XCTAssertFalse(told.contains("%"), told)
        XCTAssertTrue(told.contains("4") && told.contains("5"), "told by 4 of 5 agents: \(told)")

        // Four of five told and two may be at work still: the one missing may simply not
        // have ended, so nothing is said of it. Nor with one at work; with none, it is.
        for (working, toldBy) in [(2, nil), (1, nil), (0, 4)] as [(Int, Int?)] {
            let facts = PlanSpendFacts(agents: spend.agents, usage: spend.usage, tokens: spend.tokens, atWork: working)
            XCTAssertEqual(facts.tokensToldBy, toldBy, "\(working) at work")
            XCTAssertEqual(facts.tokens, running.tokens, "the counts are the same either way")
            XCTAssertEqual(try XCTUnwrap(L10n.planSpendTokens(facts)).contains("("), toldBy != nil)
        }
        // Three told of five with one at work: one that ended did not.
        XCTAssertEqual(PlanSpendFacts(agents: 5, usage: nil, tokens: PlanTokens(agents: 3, input: 10), atWork: 1).tokensToldBy, 3)

        // A step has one agent at a time: while it runs, its last one has told nothing yet.
        var relaunched = try step(.receipt, in: atWork)
        XCTAssertEqual(relaunched.status, .running)
        relaunched.metrics = PlanStepMetrics(agents: 2, tokens: PlanTokens(agents: 1, input: 212_000))
        XCTAssertNil(PlanSpendFacts(step: relaunched)?.tokensToldBy, "the second one is at work")
        relaunched.metrics = PlanStepMetrics(agents: 3, tokens: PlanTokens(agents: 1, input: 212_000))
        XCTAssertEqual(PlanSpendFacts(step: relaunched)?.tokensToldBy, 1, "one that was cut off told nothing")
        relaunched.metrics = PlanStepMetrics(agents: 2, tokens: PlanTokens(agents: 1, input: 212_000))
        relaunched.status = .done
        XCTAssertEqual(PlanSpendFacts(step: relaunched)?.tokensToldBy, 1, "both ended")

        let reviewedSpend = try XCTUnwrap(try plan(.reviewed).spend)
        let whole = PlanSpendFacts(agents: reviewedSpend.agents, usage: reviewedSpend.usage,
                                   tokens: reviewedSpend.tokens, atWork: 0)
        XCTAssertEqual(whole.cost, 18.42)
        XCTAssertEqual(whole.tokens.count, 4)
        XCTAssertNil(whole.tokensToldBy, "every agent told its tokens")
        // The plan's own figures leave its tokens to each step.
        let ofThePlan = PlanSpendFacts(reviewedSpend)
        XCTAssertEqual(ofThePlan.cost, whole.cost)
        XCTAssertEqual(ofThePlan.agentTime, whole.agentTime)
        XCTAssertTrue(ofThePlan.tokens.isEmpty)

        // Agents that ended without telling their tokens: said so, never 0.
        let silent = PlanSpendFacts(PlanSpend(agents: 2, usage: KoeWire.AgentUsage(
            wallClockMs: 60_000, turns: 0, inputTokens: 0, outputTokens: 0), tokens: nil))
        XCTAssertTrue(silent.tokens.isEmpty)
        XCTAssertNil(L10n.planSpendTokens(silent))
        XCTAssertNil(silent.turns)
        XCTAssertNil(silent.cost)
        // Agents launched and none ended: nothing to tell yet.
        let started = PlanSpendFacts(PlanSpend(agents: 1))
        XCTAssertNil(started.agentTime)

        // A step: what its own agents took; a step that only holds others has none.
        let reviewed = try plan(.reviewed)
        XCTAssertEqual(PlanSpendFacts(step: try step(.checkout, in: reviewed))?.agents, 1)
        XCTAssertNil(PlanSpendFacts(step: try step(.build, in: reviewed)))
    }

    // MARK: Reviews

    func testAReviewsResultIsReadFromThePlansList() throws {
        XCTAssertNil(try step(.review, in: try plan(.running)).reviewOutcome, "not judged yet")
        let done = try step(.review, in: try plan(.reviewed))
        let outcome = try XCTUnwrap(done.reviewOutcome)
        XCTAssertEqual(outcome, PlanReviewOutcome(blocking: 0, notes: 2, preexisting: 1))
        XCTAssertTrue(outcome.passed)
        XCTAssertEqual(L10n.planReviewFindings(outcome).count, 2, "the kinds it has findings of")
        XCTAssertNil(try step(.checkout, in: try plan(.reviewed)).reviewOutcome, "only a review has one")

        // Stopped after its rounds, with blocking findings left.
        var stuck = done
        stuck.finishedAt = nil
        stuck.status = .stopped
        stuck.metrics?.findings = PlanFindingCounts(blocking: 2, notes: 0, preexisting: 0)
        stuck.stop = PlanStop(reason: .rounds, text: TextType(code: "plan_agent_failure", text: "2 blocking findings"), at: 1)
        XCTAssertEqual(stuck.reviewOutcome?.passed, false)
        XCTAssertEqual(stuck.stop?.plainAnswer, .takeAsIs)
        // Being judged again: the findings the list carries are those of the verdict before.
        var again = stuck
        again.stop = nil
        again.status = .running
        XCTAssertNil(again.reviewOutcome)

        // A verdict whose contract changed since covers nothing: the list says so, and the tree
        // reads it neither as passed nor as not passed.
        XCTAssertEqual(outcome.outdated, false)
        let stale = try XCTUnwrap(try step(.review, in: try plan(.outdated)).reviewOutcome)
        XCTAssertTrue(stale.outdated)
        XCTAssertEqual(stale, PlanReviewOutcome(blocking: 0, notes: 2, preexisting: 1, outdated: true))
        XCTAssertNotEqual(L10n.planReviewOutdated, L10n.planReviewResult(stale))

        for text in [L10n.planReviewResult(outcome), L10n.planReviewOutdated]
            + L10n.planReviewFindings(PlanReviewOutcome(blocking: 1, notes: 1, preexisting: 3)) {
            XCTAssertFalse(text.contains("%") || text.hasPrefix("plan_"), text)
        }
        // Its detail does not head what it judged as a verdict: no count of criteria met, and
        // the outdated note has a title of its own.
        let judged = PlanStepVerdict(criteria: [PlanCriterionVerdict(met: true, evidence: "ok"),
                                                PlanCriterionVerdict(met: true, evidence: "ok")], findings: [])
        XCTAssertEqual(L10n.planStepVerdictSummary(judged).map(\.text),
                       [L10n.planReviewPassed, L10n.planStepCriteriaMet(met: 2, total: 2)])
        var staleVerdict = judged
        staleVerdict.outdated = true
        XCTAssertEqual(L10n.planStepVerdictSummary(staleVerdict), [.init(text: L10n.planStepVerdictOutdatedJudged)])
        for text in [L10n.planStepVerdictOutdatedJudged, L10n.planStepVerdictOutdatedTitle] {
            XCTAssertFalse(text.contains(L10n.planStepVerdict) || text.contains(L10n.planStepCriteriaMet(met: 2, total: 2)), text)
            XCTAssertFalse(text.hasPrefix("plan_"), text)
        }
        // The verdict judges the contract of the block the review is in.
        let reviewed = try plan(.reviewed)
        XCTAssertEqual(reviewed.stepTree.contractHolder(of: done)?.number, 1)
        XCTAssertEqual(reviewed.stepTree.contractHolder(of: try step(.contract, in: reviewed))?.number, 1)
        XCTAssertEqual(reviewed.stepTree.contractHolder(of: try step(.block, in: reviewed))?.number, 1, "its own")
        XCTAssertNil(reviewed.stepTree.contractHolder(of: try step(.docs, in: reviewed)))
    }

    // MARK: Stops

    /// The names of the tools and of their parameters, which no sentence a person reads carries.
    private static let toolWords = ["get_plan", "plan_status", "answer_step", "skip_step", "update_step", "integrate_plan",
                                    "accept_unreviewed", "another_round", "unfreeze", "`"]

    func testAStopOffersWhatTheEngineTakesAndIsNamedByWhatItSaysWaits() throws {
        typealias Offer = PlanStopOffer
        // Each cause the engine tells: how it is named, and what its box offers.
        let cases: [(Fixture.Moment, String.LocalizationValue, Offer)] = [
            (.question, "plan_step_stop_question", Offer(plain: .retryUnanswered, text: true, skip: true)),
            (.cannot, "plan_step_stop_cannot", Offer(plain: .retryUnanswered, text: true, skip: true)),
            // A contract its step wrote: approved without a text, sent back with one, never skipped alone.
            (.contract, "plan_step_stop_contract", Offer(plain: .approveContract, text: true, skip: false)),
            // A contract its owner changed, which no agent wrote: approved, or the step given up.
            (.changedContract, "plan_step_stop_contract", Offer(plain: .approveContract, text: false, skip: true)),
            (.checkpoint, "plan_step_stop_checkpoint", Offer(plain: .accept, text: true, skip: true)),
            (.rounds, "plan_step_stop_rounds", Offer(plain: .takeAsIs, text: true, skip: true)),
            (.ownership, "plan_step_stop_ownership", Offer(plain: .deliverAsIs, text: true, skip: true)),
            (.cutOff, "plan_step_stop_cut_off", Offer(plain: .retry, text: true, skip: true)),
            (.git, "plan_step_stop_git", Offer(plain: .retry, text: true, skip: true)),
            (.growth, "plan_step_stop_growth", Offer(plain: .retryUnanswered, text: true, skip: true)),
        ]
        XCTAssertEqual(cases.map(\.0), Fixture.Moment.stops, "every stop of the sample plan")
        for (moment, title, offer) in cases {
            let plan = try plan(moment)
            let stopped = try step(try XCTUnwrap(Fixture.stopped(at: moment)), in: plan)
            let stop = try XCTUnwrap(stopped.stop)
            XCTAssertEqual(plan.stepTree.stopped.map(\.id), [stopped.id], "\(moment): the steps that hold it wait for nothing")
            XCTAssertEqual(L10n.planStepStopReason(stop), String(localized: title), "\(moment)")
            XCTAssertEqual(stop.offer, offer, "\(moment)")
            XCTAssertEqual(stop.approvesContract, [.contract, .changedContract].contains(moment), "\(moment)")

            // Its text is a code of its own, which reads in Spanish and names no tool.
            let said = EngineText.display(stop.text, language: "es")
            XCTAssertFalse(said.isEmpty || said.contains("{"), "\(moment): \(said)")
            for word in Self.toolWords { XCTAssertFalse(said.contains(word), "\(moment) names \(word): \(said)") }
            if [.question, .cannot].contains(moment) {
                XCTAssertEqual(said, stop.text.text, "the agent's own words, as they are")
            } else {
                XCTAssertNotEqual(said, stop.text.text, "\(moment) is worded for a person in Spanish")
            }
        }

        // What waits is the engine's to say: the changed contract is of a checkpoint, and the
        // written one of a step the plan marks as a checkpoint too.
        let changed = try plan(.changedContract)
        XCTAssertTrue(try step(.receipt, in: changed).checkpoint)
        XCTAssertEqual(changed.stepTree.contractHolder(of: try step(.receipt, in: changed))?.id, Fixture.id(.receipt),
                       "the contract to approve is its own")
        XCTAssertTrue(try step(.contract, in: try plan(.contract)).checkpoint)
        var contractKind = try step(.contract, in: try plan(.contract))
        contractKind.stop?.approval = .checkpoint
        XCTAssertEqual(L10n.planStepStopReason(try XCTUnwrap(contractKind.stop)), L10n.planStepStopCheckpoint,
                       "not read from the kind of the step")
        XCTAssertEqual(contractKind.stop?.plainAnswer, .accept)

        // Only what the engine takes is offered: nothing of a plan no longer launched, one
        // answer alone, and all of them when an engine does not tell which.
        var stop = try XCTUnwrap(try step(.receipt, in: try plan(.question)).stop)
        stop.answers = []
        XCTAssertTrue(stop.offer.isEmpty)
        stop.answers = [.skip, .unknown("later")]
        XCTAssertEqual(stop.offer, Offer(plain: nil, text: false, skip: true))
        stop.answers = [.asIs]
        XCTAssertEqual(stop.offer, Offer(plain: .retryUnanswered, text: false, skip: false))
        stop.answers = nil
        XCTAssertEqual(stop.offer, Offer(plain: .retryUnanswered, text: true, skip: true))

        // An approval an engine does not qualify, or qualifies with a word of a later one.
        var approval = PlanStop(reason: .approval, text: TextType(code: "plan_agent_failure", text: "finished"), at: 1)
        XCTAssertEqual(L10n.planStepStopReason(approval), L10n.planStepStopApproval)
        XCTAssertEqual(approval.plainAnswer, .accept)
        XCTAssertFalse(approval.approvesContract)
        approval.approval = .unknown("later")
        XCTAssertEqual(L10n.planStepStopReason(approval), "later")
        XCTAssertEqual(approval.plainAnswer, .accept)

        // Every reason has its words and its answer, also one of a later engine.
        let reasons: [(PlanStopReason, PlanStepPlainAnswer)] = [
            (.question, .retryUnanswered), (.cannot, .retryUnanswered), (.approval, .accept), (.cutOff, .retry),
            (.agent, .retry), (.git, .retry), (.rounds, .takeAsIs), (.ownership, .deliverAsIs),
            (.growth, .retryUnanswered), (.unknown("later"), .goOn),
        ]
        var words = Set<String>()
        for (reason, answer) in reasons {
            let stopped = PlanStop(reason: reason, text: TextType(code: "plan_agent_failure", text: "why"), at: 1)
            XCTAssertEqual(stopped.plainAnswer, answer, "\(reason)")
            let said = L10n.planStepStopReason(stopped)
            XCTAssertFalse(said.isEmpty || said.hasPrefix("plan_"), "\(reason)")
            words.insert(said)
            // A stop an earlier engine recorded carries its words, shown as they are.
            XCTAssertEqual(EngineText.display(stopped.text, language: "es"), "why")
        }
        XCTAssertEqual(words.count, reasons.count, "each reason reads differently")
        let answers = [PlanStepPlainAnswer.approveContract, .accept, .takeAsIs, .deliverAsIs, .retry, .retryUnanswered, .goOn]
        for answer in answers {
            XCTAssertFalse(L10n.planStepPlainAnswer(answer).hasPrefix("plan_"), "\(answer)")
        }
        XCTAssertEqual(Set(answers.map(L10n.planStepPlainAnswer)).count, answers.count, "each says what it does")
        // An unanswered question is done again by a fresh agent: its button does not say it goes on as it is.
        XCTAssertNotEqual(L10n.planStepPlainAnswer(.retryUnanswered), L10n.planStepPlainAnswer(.goOn))
        XCTAssertNotEqual(L10n.planStepPlainAnswer(.retryUnanswered), L10n.planStepPlainAnswer(.retry))
        XCTAssertEqual(L10n.planStepState(.ready, reason: .load), L10n.planStepReadyLoad)
        XCTAssertEqual(L10n.planStepState(.ready, reason: .unknown("later")), L10n.planStepStatusReady)
        for state in [PlanStepRowState.pending, .ready, .working, .underway, .paused, .stopped, .done, .skipped] {
            XCTAssertFalse(L10n.planStepState(state).hasPrefix("plan_"), "\(state)")
        }
        XCTAssertEqual(L10n.planStepState(.other("later")), "later")
    }

    func testThePlanSaysWhichStepsNoReviewCovers() throws {
        let unreviewed = try plan(.unreviewed)
        XCTAssertEqual(unreviewed.unreviewedSteps, [Fixture.id(.docs)])
        let tree = unreviewed.stepTree
        XCTAssertEqual(tree.unreviewed.map { Int($0.number) }, [9])
        XCTAssertEqual(tree.nodes.filter(\.unreviewed).map(\.id), [Fixture.id(.docs)], "the tree marks that step and no other")
        XCTAssertEqual(L10n.planStepReference(tree.unreviewed[0]), "#9 Documentación")

        // Several, in the plan's order whatever the order they come in; one the plan no longer has is left out.
        var wire = Fixture.plan(.outdated)
        XCTAssertEqual(try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree.unreviewed.map { Int($0.number) }, [4, 5, 7])
        wire.unreviewedSteps = [Fixture.id(.pricingPage).uppercased(), "gone", Fixture.id(.checkout)]
        XCTAssertEqual(try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree.unreviewed.map { Int($0.number) }, [4, 7])

        // A reviewed plan, and an engine that marks the plan and tells no steps.
        XCTAssertTrue(try plan(.reviewed).stepTree.unreviewed.isEmpty)
        wire.unreviewedSteps = nil
        let marked = try XCTUnwrap(EnginePlanWire.plan(wire))
        XCTAssertEqual(marked.unreviewed, true)
        XCTAssertTrue(marked.stepTree.unreviewed.isEmpty)

        for line in [L10n.planUnreviewedSteps, L10n.planUnreviewedHelp, L10n.planIntegrateUnreviewedTitle,
                     L10n.planIntegrateUnreviewedAccept] {
            XCTAssertFalse(line.contains("%") || line.hasPrefix("plan_"), line)
            for word in Self.toolWords { XCTAssertFalse(line.contains(word), line) }
        }
    }

    // MARK: A step in full

    func testAReadingCountsOnlyForTheStepAsThePlanListsItNow() async throws {
        // A contract step waits for the approval of the contract it wrote, which is its block's.
        let plan = try plan(.contract)
        let listing = try XCTUnwrap(PlanStepListing(Fixture.id(.contract), in: plan.stepTree))
        XCTAssertEqual(listing.readsContractHolder?.id, Fixture.id(.block))
        let stop = try XCTUnwrap(listing.step.stop)
        XCTAssertEqual(PlanStepDetailState(nil, for: listing), .reading, "not read yet")
        XCTAssertFalse(stop.canGoOn(showing: nil), "a contract is not approved before it is read")

        var asked: [String] = []
        let read = await PlanStepReading.read(listing, planId: plan.id) { _, stepId in
            asked.append(stepId)
            return Fixture.fullStep(try XCTUnwrap(Number.allCases.first { Fixture.id($0) == stepId }), at: .contract)
        }
        let reading = try XCTUnwrap(read)
        XCTAssertEqual(asked, [Fixture.id(.contract), Fixture.id(.block)], "the step, and the step whose contract it wrote")
        let state = PlanStepDetailState(reading, for: listing)
        XCTAssertEqual(state.contract, Fixture.contract)
        XCTAssertEqual(state.step?.brief, Fixture.fullStep(.contract, at: .contract).brief)
        XCTAssertTrue(stop.canGoOn(showing: state.contract))

        // Sent back and written again: the plan lists the step stopped anew, and what was read
        // is the contract as it was. Nothing of it is shown and it is not approved.
        var wire = Fixture.plan(.contract)
        let index = try XCTUnwrap(wire.steps?.firstIndex { $0.id == Fixture.id(.contract) })
        wire.steps?[index].stop?.at += 60_000
        let again = try XCTUnwrap(PlanStepListing(Fixture.id(.contract), in: try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree))
        XCTAssertNotEqual(again, listing)
        let stale = PlanStepDetailState(reading, for: again)
        XCTAssertEqual(stale, .reading)
        XCTAssertNil(stale.step)
        XCTAssertNil(stale.contract)
        XCTAssertFalse(try XCTUnwrap(again.step.stop).canGoOn(showing: stale.contract))
        // The same when only the step that has the contract changed.
        wire = Fixture.plan(.contract)
        wire.steps?[0].metrics = PlanStepMetrics(agents: 0, rounds: 1)
        let holderChanged = try XCTUnwrap(PlanStepListing(Fixture.id(.contract), in: try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree))
        XCTAssertEqual(holderChanged.step, listing.step)
        XCTAssertEqual(PlanStepDetailState(reading, for: holderChanged), .reading)

        // A reading that fails says why, shows nothing and approves nothing; asked again, it is read.
        struct Offline: LocalizedError { var errorDescription: String? { "Sin conexión con el motor" } }
        var failing = true
        let detail: (UUID, String) async throws -> PlanStep = { _, stepId in
            if failing { throw Offline() }
            return Fixture.fullStep(try XCTUnwrap(Number.allCases.first { Fixture.id($0) == stepId }), at: .contract)
        }
        let failedRead = await PlanStepReading.read(again, planId: plan.id, with: detail)
        let failed = try XCTUnwrap(failedRead)
        XCTAssertEqual(PlanStepDetailState(failed, for: again), .failed("Sin conexión con el motor"))
        XCTAssertNil(PlanStepDetailState(failed, for: again).contract)
        XCTAssertEqual(PlanStepDetailState(failed, for: listing), .reading, "the failure is of that listing alone")
        failing = false
        let retriedRead = await PlanStepReading.read(again, planId: plan.id, with: detail)
        let retried = try XCTUnwrap(retriedRead)
        XCTAssertEqual(PlanStepDetailState(retried, for: again).contract, Fixture.contract)
        let cancelled = await PlanStepReading.read(again, planId: plan.id) { _, _ in throw CancellationError() }
        XCTAssertNil(cancelled, "a cancelled reading is none")

        // A contract of its own is the step's; a step with none reads no other step; and an
        // answer to a question waits for no contract.
        let changed = try self.plan(.changedContract)
        let own = try XCTUnwrap(PlanStepListing(Fixture.id(.receipt), in: changed.stepTree))
        XCTAssertNil(own.readsContractHolder)
        let ownRead = PlanStepReading(listing: own, outcome: .read(step: Fixture.fullStep(.receipt, at: .changedContract), contractHolder: nil))
        XCTAssertEqual(PlanStepDetailState(ownRead, for: own).contract, Fixture.changedContract)
        let asking = try XCTUnwrap(PlanStepListing(Fixture.id(.receipt), in: try self.plan(.question).stepTree))
        XCTAssertNil(asking.contractHolder)
        XCTAssertNil(PlanStepDetailState(PlanStepReading(listing: asking, outcome: .read(
            step: Fixture.fullStep(.block, at: .question), contractHolder: nil)), for: asking).contract, "no contract is its own")
        XCTAssertTrue(try XCTUnwrap(asking.step.stop).canGoOn(showing: nil))
        XCTAssertNil(PlanStepListing("gone", in: plan.stepTree), "the plan no longer has the step")
    }

    // MARK: What the tab sends

    /// The engine of the sample plan: it lists it, gives its steps in full and takes what the tab sends.
    private final class PlanEngine: @unchecked Sendable {
        private let lock = NSLock()
        private var _moment: Fixture.Moment
        private var _sent: [RPC] = []
        private var _integrateRefusal: RPCError?
        private var _answerRefusal: RPCError?
        private var _held: [RPC]?
        private var _deliver: (@Sendable (RPCResult) -> Void)?

        init(_ moment: Fixture.Moment) { _moment = moment }

        /// What `plan.integrate` answers from now on, whatever the plan; nil is the plan's own answer.
        func refuseIntegrate(_ error: RPCError?) { lock.withLock { _integrateRefusal = error } }

        /// How an answer kept back reaches the app once released.
        func deliver(with deliver: @escaping @Sendable (RPCResult) -> Void) { lock.withLock { _deliver = deliver } }

        /// From now on `plan.start` and `plan.integrate` are taken and not answered, as an
        /// engine at work on them, until `release`.
        func hold() { lock.withLock { _held = [] } }

        /// Answers what was kept back, and everything after it at once.
        func release() {
            let (held, deliver) = lock.withLock {
                defer { _held = nil }
                return (_held ?? [], _deliver)
            }
            for rpc in held {
                if let result = respond(rpc) { deliver?(result) }
            }
        }

        /// What `plan.answer_step` answers from now on; nil is the plan's own answer.
        func refuseAnswers(_ error: RPCError?) { lock.withLock { _answerRefusal = error } }

        func sent(_ method: String) -> [RPC] { lock.withLock { _sent.filter { $0.method == method } } }

        func answer(_ rpc: RPC) -> RPCResult? {
            let kept = lock.withLock {
                _sent.append(rpc)
                guard _held != nil, [RPCMethods.PlanStart.name, RPCMethods.PlanIntegrate.name].contains(rpc.method) else {
                    return false
                }
                _held?.append(rpc)
                return true
            }
            return kept ? nil : respond(rpc)
        }

        private func respond(_ rpc: RPC) -> RPCResult? {
            let (moment, integrateRefusal, answerRefusal) = lock.withLock {
                (_moment, _integrateRefusal, _answerRefusal)
            }
            let plan = Fixture.plan(moment)
            let summary = PlanSummary(id: plan.id, projectID: plan.projectID, number: plan.number, title: plan.title,
                                      status: plan.status, createdAt: plan.createdAt, stepCount: 9)
            switch rpc.method {
            case RPCMethods.PlanList.name:
                return RPCResult(id: rpc.id, RPCMethods.PlanList.self, asOfSeq: 1, result: PlanListResult(plans: [summary]))
            case RPCMethods.PlanGet.name:
                return RPCResult(id: rpc.id, RPCMethods.PlanGet.self, asOfSeq: 1, result: PlanGetResult(plan: plan, overlaps: []))
            case RPCMethods.PlanStep.name:
                guard let params = try? rpc.params(RPCMethods.PlanStep.self),
                      let number = Number.allCases.first(where: { Fixture.id($0) == params.stepID }) else {
                    return .failure(id: rpc.id, code: .notFound, message: "no such step")
                }
                return RPCResult(id: rpc.id, RPCMethods.PlanStep.self,
                                 result: PlanStepResult(step: Fixture.fullStep(number, at: moment)))
            case RPCMethods.PlanAnswerStep.name:
                if let answerRefusal { return RPCResult(id: rpc.id, error: answerRefusal) }
                return RPCResult(id: rpc.id, RPCMethods.PlanAnswerStep.self, result: PlanAnswerStepResult(plan: summary))
            case RPCMethods.PlanSkipStep.name:
                // As the engine refuses to skip a contract step alone.
                if (try? rpc.params(RPCMethods.PlanSkipStep.self))?.stepID == Fixture.id(.contract) {
                    return .failure(id: rpc.id, code: .conflict, message: "step #2 writes the contract of #1")
                }
                return RPCResult(id: rpc.id, RPCMethods.PlanSkipStep.self, result: PlanSkipStepResult(plan: summary))
            case RPCMethods.PlanIntegrate.name:
                let accepted = (try? rpc.params(RPCMethods.PlanIntegrate.self))?.acceptUnreviewed == true
                if let integrateRefusal { return RPCResult(id: rpc.id, error: integrateRefusal) }
                if moment == .unreviewed, !accepted {
                    return RPCResult(id: rpc.id, error: Fixture.notIntegrated)
                }
                if moment == .running {
                    return .failure(id: rpc.id, code: .conflict, message: "plan \(Fixture.number) is running")
                }
                return RPCResult(id: rpc.id, RPCMethods.PlanIntegrate.self, result: PlanIntegrateResult(plan: summary))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
    }

    private func source(_ moment: Fixture.Moment) async throws -> (EnginePlanSource, PlanEngine, UUID) {
        let fake = FakeEngine()
        let engine = PlanEngine(moment)
        fake.rpcResponder = { engine.answer($0) }
        engine.deliver { [weak fake] in fake?.current?.deliver(Frame($0)) }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        let projectId = try XCTUnwrap(EngineID.app(Fixture.projectID))
        let planId = try XCTUnwrap(EngineID.app(Fixture.planID))
        let source = EnginePlanSource(projectId: projectId) { client }
        addTeardownBlock { @MainActor in
            source.stop()
            await client.disconnect()
        }
        try await waitUntil(5, "the plan in the tab") { source.plan(planId) != nil }
        return (source, engine, planId)
    }

    func testAnswersAndSkipsOfAStepReachTheEngine() async throws {
        let (source, engine, planId) = try await source(.question)
        XCTAssertEqual(source.plan(planId)?.steps?.count, 9)
        let data = source.boardData()
        let actions = source.boardActions()
        let receipt = Fixture.id(.receipt)

        // The step in full, for its detail.
        let full = try await XCTUnwrap(data.stepDetail)(planId, Fixture.id(.block))
        XCTAssertEqual(full.contract, Fixture.contract)
        do {
            _ = try await XCTUnwrap(data.stepDetail)(planId, "00000000-0000-1000-8000-0000000000ff")
            XCTFail("a step the engine does not have")
        } catch {
            XCTAssertTrue(error is PlanEditError, "worded for the user: \(error)")
        }

        // An answer with a text, one without (blank is none) and a skip. Each is waited for:
        // it is back once the engine took it.
        let answer = try XCTUnwrap(actions.answerStep)
        let skip = try XCTUnwrap(actions.skipStep)
        try await answer(planId, receipt, "  Solo al confirmarse.\n")
        XCTAssertEqual(engine.sent(RPCMethods.PlanAnswerStep.name).count, 1, "sent and answered before it returns")
        try await answer(planId, receipt, "   ")
        try await answer(planId, receipt, nil)
        let answers = try engine.sent(RPCMethods.PlanAnswerStep.name).map { try $0.params(RPCMethods.PlanAnswerStep.self) }
        XCTAssertEqual(answers.map(\.answer), ["Solo al confirmarse.", nil, nil])
        XCTAssertEqual(Set(answers.map(\.stepID)), [receipt])
        XCTAssertEqual(Set(answers.map(\.planID)), [Fixture.planID])

        try await skip(planId, receipt)
        XCTAssertEqual(try engine.sent(RPCMethods.PlanSkipStep.name).map { try $0.params(RPCMethods.PlanSkipStep.self).stepID }, [receipt])
        XCTAssertNil(source.actionError)

        // What the engine refuses comes back to whoever sent it, in its words: to say so and
        // to keep what was written.
        do {
            try await skip(planId, Fixture.id(.contract))
            XCTFail("the engine refused")
        } catch {
            XCTAssertTrue(error is PlanEditError, "\(error)")
            XCTAssertEqual(error.localizedDescription, "step #2 writes the contract of #1")
        }
        let notStopped = TextType(code: "plan_error_step_not_stopped",
                                  args: ["number": .int(5), "title": .string(Fixture.title(.receipt))],
                                  text: "Step #5 is no longer stopped: there is nothing to answer.")
        engine.refuseAnswers(RPCError(code: .conflict, message: "answer_step: step #5 is not stopped", detail: notStopped))
        do {
            try await answer(planId, receipt, "Otra vez")
            XCTFail("the engine refused")
        } catch {
            XCTAssertEqual(error.localizedDescription, EngineText.display(notStopped), "the words for a person, not the owner's")
        }
        XCTAssertNil(source.actionError, "said once, by whoever sent it")
    }

    func testAnAnswerIsSentOnceAndKeptUntilTheEngineTakesIt() throws {
        let question = try XCTUnwrap(try step(.receipt, in: try plan(.question)).stop)
        var form = PlanStopForm()

        // With nothing written the step goes on as it is or is given up; there is no text to send.
        XCTAssertEqual(form.send(.asIs, for: question, showing: nil), .answer(nil))
        XCTAssertNil(form.send(.text, for: question, showing: nil))
        XCTAssertEqual(form.send(.skip, for: question, showing: nil), .skip)
        XCTAssertNil(form.send(.unknown("later"), for: question, showing: nil))

        // With the field open, the text is what is sent: the button without one is not there, and
        // never sends the draft.
        form.write(for: question, showing: nil)
        XCTAssertTrue(form.isWriting(for: question))
        form.draft = "  \n "
        XCTAssertNil(form.send(.text, for: question, showing: nil), "blank is none")
        form.draft = "Solo al confirmarse."
        XCTAssertEqual(form.send(.text, for: question, showing: nil), .answer("Solo al confirmarse."))
        XCTAssertNil(form.send(.asIs, for: question, showing: nil))
        XCTAssertEqual(form.send(.skip, for: question, showing: nil), .skip)

        // Sent: nothing else is until the engine answers, not the same again nor a skip.
        XCTAssertEqual(form.begin(.text, for: question, showing: nil), .answer("Solo al confirmarse."))
        XCTAssertTrue(form.inFlight)
        for answer in PlanStopAnswer.knownCases {
            XCTAssertNil(form.send(answer, for: question, showing: nil), "\(answer) while one is on its way")
            XCTAssertNil(form.begin(answer, for: question, showing: nil))
        }

        form.stopWriting()
        XCTAssertTrue(form.isWriting(for: question), "nor is the field closed")

        // Refused: what was written is still there, and it can be sent again.
        form.end(question, accepted: false)
        XCTAssertFalse(form.inFlight)
        XCTAssertTrue(form.isWriting(for: question))
        XCTAssertEqual(form.draft, "Solo al confirmarse.")
        XCTAssertNil(form.taken)
        XCTAssertEqual(form.begin(.text, for: question, showing: nil), .answer("Solo al confirmarse."))

        // Taken: the text is cleared, and nothing more is sent for that stop while the plan
        // still lists it. The step stopped anew is another stop.
        form.end(question, accepted: true)
        XCTAssertEqual(form.draft, "")
        XCTAssertFalse(form.isWriting(for: question))
        XCTAssertFalse(form.canWrite(for: question, showing: nil), "nor is it written again")
        XCTAssertEqual(form.taken, question)
        for answer in PlanStopAnswer.knownCases {
            XCTAssertNil(form.send(answer, for: question, showing: nil), "\(answer) of a stop already answered")
        }
        var again = question
        again.at += 60_000
        XCTAssertEqual(form.send(.asIs, for: again, showing: nil), .answer(nil))
        XCTAssertEqual(form.send(.skip, for: again, showing: nil), .skip)

        // A skip is sent once too, and a refused one can be sent again.
        var skipping = PlanStopForm()
        XCTAssertEqual(skipping.begin(.skip, for: question, showing: nil), .skip)
        XCTAssertNil(skipping.begin(.skip, for: question, showing: nil))
        skipping.end(question, accepted: false)
        XCTAssertEqual(skipping.begin(.skip, for: question, showing: nil), .skip)

        // Only what the engine takes: a changed contract takes no text, whatever is written,
        // and is approved once shown; a contract its step wrote is not given up.
        let changed = try XCTUnwrap(try step(.receipt, in: try plan(.changedContract)).stop)
        var approving = PlanStopForm()
        approving.write(for: question, showing: nil)
        approving.draft = "Añade el caso pendiente"
        XCTAssertFalse(approving.isWriting(for: changed))
        XCTAssertNil(approving.send(.text, for: changed, showing: Fixture.changedContract))
        XCTAssertNil(approving.send(.asIs, for: changed, showing: nil), "not before it is shown")
        XCTAssertEqual(approving.send(.asIs, for: changed, showing: Fixture.changedContract), .answer(nil),
                       "never what was written for another stop")
        XCTAssertEqual(approving.send(.skip, for: changed, showing: nil), .skip)
        let written = try XCTUnwrap(try step(.contract, in: try plan(.contract)).stop)
        XCTAssertNil(PlanStopForm().send(.skip, for: written, showing: Fixture.contract))
        XCTAssertEqual(PlanStopForm().send(.asIs, for: written, showing: Fixture.contract), .answer(nil))
        var none = question
        none.answers = []
        for answer in PlanStopAnswer.knownCases { XCTAssertNil(PlanStopForm().send(answer, for: none, showing: nil)) }
    }

    func testAnUnreviewedPlanIsIntegratedOnlyOnceTheUserAccepts() async throws {
        let (source, engine, planId) = try await source(.unreviewed)
        let plan = try XCTUnwrap(source.plan(planId))
        XCTAssertEqual(plan.unreviewed, true)
        let actions = source.boardActions()
        let accept = try XCTUnwrap(actions.integrateUnreviewed)
        func sent() throws -> [Bool?] {
            try engine.sent(RPCMethods.PlanIntegrate.name).map { try $0.params(RPCMethods.PlanIntegrate.self).acceptUnreviewed }
        }

        // Nothing was asked yet: there is no notice, and an acceptance is not sent.
        XCTAssertFalse(source.boardData().run.asksToAccept(plan))
        try await accept(planId)
        XCTAssertEqual(try sent(), [])

        // Integrate alone never accepts: the engine refuses, and the plan's notice goes up.
        try await actions.integrate(planId)
        XCTAssertEqual(try sent(), [nil])
        XCTAssertTrue(source.boardData().run.asksToAccept(plan))
        XCTAssertFalse(source.boardData().run.isBusy(planId))
        XCTAssertNil(source.actionError, "a question, not a failure")

        // Left as it is: the notice goes down, and an acceptance is not sent after it.
        actions.dismissUnreviewed(planId)
        XCTAssertFalse(source.boardData().run.asksToAccept(plan))
        try await accept(planId)
        XCTAssertEqual(try sent(), [nil])

        // Asked again and accepted: then, and only then, the acceptance goes with it.
        try await actions.integrate(planId)
        XCTAssertEqual(try sent(), [nil, nil])
        XCTAssertTrue(source.boardData().run.asksToAccept(plan))
        try await accept(planId)
        XCTAssertEqual(try sent(), [nil, nil, true])
        XCTAssertFalse(source.boardData().run.asksToAccept(plan), "answered")
        XCTAssertEqual(Set(try engine.sent(RPCMethods.PlanIntegrate.name).map { try $0.params(RPCMethods.PlanIntegrate.self).planID }),
                       [Fixture.planID])
        // One acceptance is one integration: a second click sends nothing.
        try await accept(planId)
        XCTAssertEqual(try sent(), [nil, nil, true])
    }

    func testTheNoticeOfAPlanIsNotAnothersNorOfAPlanThatMoved() throws {
        let refused = try plan(.unreviewed)
        var otherWire = Fixture.plan(.unreviewed)
        otherWire.id = UUID().uuidString.lowercased()
        let other = try XCTUnwrap(EnginePlanWire.plan(otherWire))
        XCTAssertNotEqual(other.id, refused.id)
        var run = PlanRunState()
        XCTAssertFalse(run.asksToAccept(refused))
        XCTAssertFalse(run.accept(refused), "nothing to accept before the engine refuses")

        run.refused(PlanUnreviewedRefusal(planId: refused.id))
        XCTAssertTrue(run.asksToAccept(refused))
        XCTAssertFalse(run.asksToAccept(other), "another plan, also unreviewed and completed")
        XCTAssertFalse(run.accept(other))
        XCTAssertTrue(run.asksToAccept(refused), "which leaves the first one's notice up")

        // The plan moved on since (integrated from elsewhere, aborted): there is nothing to accept.
        for status in [KoeCode.PlanStatus.merged, .aborted, .running, .needsAttention, .archived] {
            var moved = refused
            moved.status = status
            XCTAssertFalse(run.asksToAccept(moved), "\(status)")
            XCTAssertFalse(run.accept(moved), "\(status)")
        }

        // Not while something is on its way for it; once accepted the notice is down, and
        // accepting is not repeated.
        XCTAssertTrue(run.begin(refused.id))
        XCTAssertFalse(run.accept(refused))
        run.end(refused.id)
        XCTAssertTrue(run.accept(refused))
        XCTAssertFalse(run.asksToAccept(refused))
        XCTAssertFalse(run.accept(refused))

        // Each plan has its own: leaving one leaves the other's.
        run.refused(PlanUnreviewedRefusal(planId: refused.id))
        run.refused(PlanUnreviewedRefusal(planId: other.id))
        run.dismiss(refused.id)
        XCTAssertFalse(run.asksToAccept(refused))
        XCTAssertTrue(run.asksToAccept(other))
    }

    func testAReviewedPlanIsIntegrated() async throws {
        let (source, engine, planId) = try await source(.reviewed)
        try await source.boardActions().integrate(planId)
        let sent = try engine.sent(RPCMethods.PlanIntegrate.name).map { try $0.params(RPCMethods.PlanIntegrate.self) }
        XCTAssertEqual(sent.map(\.acceptUnreviewed), [nil])
    }

    func testAStartOrAnIntegrationIsOfItsPlanAndSentOnce() async throws {
        // The note of what is on its way is kept plan by plan.
        let other = UUID()
        var run = PlanRunState()
        XCTAssertFalse(run.isBusy(other))
        XCTAssertTrue(run.begin(other))
        XCTAssertFalse(run.begin(other), "one at a time for a plan")
        let another = UUID()
        XCTAssertFalse(run.isBusy(another), "the other plans are free")
        XCTAssertTrue(run.begin(another))
        run.end(other)
        XCTAssertFalse(run.isBusy(other))
        XCTAssertTrue(run.isBusy(another))
        XCTAssertTrue(run.begin(other), "and again once the engine answered")

        // The tab's integration: busy while the engine works on it, for that plan alone, and
        // a second click sends nothing.
        let (source, engine, planId) = try await source(.reviewed)
        let actions = source.boardActions()
        XCTAssertEqual(source.boardData().run, PlanRunState())
        engine.hold()
        let integration = Task { try await actions.integrate(planId) }
        try await waitUntil(5, "the integration sent") { engine.sent(RPCMethods.PlanIntegrate.name).count == 1 }
        XCTAssertTrue(source.boardData().run.isBusy(planId))
        XCTAssertFalse(source.boardData().run.isBusy(other), "another plan's buttons are as they were")
        try await actions.integrate(planId)
        try await XCTUnwrap(actions.integrateUnreviewed)(planId)
        XCTAssertEqual(engine.sent(RPCMethods.PlanIntegrate.name).count, 1, "nothing else is sent for it meanwhile")
        XCTAssertTrue(source.boardData().run.isBusy(planId))
        engine.release()
        try await integration.value
        XCTAssertFalse(source.boardData().run.isBusy(planId))

        // A refusal ends it too.
        engine.refuseIntegrate(RPCError(code: .conflict, message: "plan \(Fixture.number) has a copy off its branch"))
        do {
            try await actions.integrate(planId)
            XCTFail("the engine refused")
        } catch {
            XCTAssertEqual(error.localizedDescription, "plan \(Fixture.number) has a copy off its branch")
        }
        XCTAssertEqual(source.boardData().run, PlanRunState())
        XCTAssertEqual(engine.sent(RPCMethods.PlanIntegrate.name).count, 2)
    }

    func testAnotherRefusalToIntegrateIsAFailureNotAQuestion() async throws {
        let (source, _, planId) = try await source(.running)
        do {
            try await source.boardActions().integrate(planId)
            XCTFail("the engine refused")
        } catch {
            XCTAssertTrue(error is PlanEditError, "\(error)")
            XCTAssertEqual(error.localizedDescription, "plan \(Fixture.number) is running")
        }
    }

    func testTheUnreviewedRefusalIsKnownByItsCodeNotByThePlan() async throws {
        // Another conflict about a plan marked unreviewed is a failure, shown in the engine's
        // words for a person: nothing to accept.
        let (source, engine, planId) = try await source(.unreviewed)
        XCTAssertEqual(source.plan(planId)?.unreviewed, true)
        let conflict = TextType(code: "plan_error_integrate_uncommitted",
                                args: ["repo": .string("tienda"), "files": .string("README.md")],
                                text: "tienda has uncommitted changes in files the plan changes (README.md): nothing was changed.")
        engine.refuseIntegrate(RPCError(code: .conflict, message: "integrate_plan: commit or stash them", detail: conflict))
        do {
            try await source.boardActions().integrate(planId)
            XCTFail("the engine refused")
        } catch {
            XCTAssertFalse(error is PlanUnreviewedRefusal, "a conflict of another kind: \(error)")
            XCTAssertEqual(error.localizedDescription, EngineText.display(conflict))
        }
        // And the code alone makes it the question, whatever the plan is marked and the error's kind.
        XCTAssertFalse(source.boardData().run.asksToAccept(try XCTUnwrap(source.plan(planId))), "no notice for a failure")
        engine.refuseIntegrate(RPCError(code: .invalidParams, message: "x", detail: Fixture.notIntegrated.detail))
        do {
            try await source.integrate(planId)
            XCTFail("the engine refused")
        } catch {
            XCTAssertEqual(error as? PlanUnreviewedRefusal, PlanUnreviewedRefusal(planId: planId))
        }
        engine.refuseIntegrate(RPCError(code: .conflict, message: Fixture.notIntegratedMessage))
        do {
            try await source.integrate(planId)
            XCTFail("the engine refused")
        } catch {
            XCTAssertFalse(error is PlanUnreviewedRefusal, "its words alone are no signal: \(error)")
        }
    }
}
