// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The words of a plan made of steps (`Plan+Steps.swift`): what a step is, where it is, why
// it is stopped, what a review found and what the plan spent. The stop's own text is the
// engine's (`PlanStop.text`), a code of the texts' catalogue that `EngineText` renders.

import Foundation
import KoeWire

extension L10n {
    /// What a step at work in a paused plan is waiting for, with the button that resumes it.
    static var planStepOnHold: String { L10n.planStepOnHold(resume: planResume) }

    // MARK: The plan at a glance

    /// How far the plan got: its steps finished.
    static func planProgress(_ pulse: Plan.Pulse) -> String {
        planStepsProgress(done: pulse.done, total: pulse.total)
    }

    /// The header's time: how long the plan has been going, or what it took.
    static func planElapsed(_ elapsed: PlanElapsed) -> String {
        let duration = PlanDuration.text(elapsed.duration)
        return switch elapsed {
        case .took: planElapsedTook(duration: duration)
        case .going, .waiting: planElapsedGoing(duration: duration)
        }
    }

    /// What a plan with nothing left to review says, with how often something was corrected.
    static func planAllReviewed(rounds: Int) -> String {
        ([planAllReviewed] + (rounds > 0 ? [planCorrectionRounds(count: rounds)] : [])).joined(separator: " · ")
    }

    // MARK: What waits for the person

    /// The title of a card: the block and why it waits, or that the plan is there to integrate.
    static func planCardTitle(_ card: PlanWaitingCard) -> String {
        switch card {
        case .stop(let step, let block):
            [block?.shownTitle ?? planStepReference(step), step.stop.map { planMidLine(planStepStopReason($0)) } ?? ""]
                .joined(separator: ": ")
        case .integrate(let reviewed):
            reviewed ? planToIntegrateTitle : planToIntegrateUnreviewedTitle
        }
    }

    /// The button of a stop's card, which opens the step: what there is to do in it.
    static func planCardButton(_ stop: PlanStop) -> String {
        if stop.approvesContract { return planStepCardContract }
        return stop.reason == .question ? planStepCardAnswer : planStepCardReview
    }

    // MARK: More plan data

    /// How many worktrees the plan has, and of what: one per repository, and one more for each
    /// block that works beside others.
    static func planWorktrees(_ run: PlanRunInfo) -> String {
        let (own, lanes) = (run.worktrees.count, run.lanes.count)
        switch (own > 1, lanes > 0) {
        case (false, false): return planWorktreeOwn
        case (false, true): return planWorktreesLanes(count: own + lanes)
        case (true, false): return planWorktreesRepositories(count: own)
        case (true, true): return planWorktreesRepositoriesLanes(count: own + lanes)
        }
    }

    /// The agents launched, the time they ran and their turns, as far as the engine told them.
    static func planAgentsWorked(_ facts: PlanSpendFacts) -> String {
        guard let time = facts.agentTime.map(PlanDuration.text) else { return facts.agents.formatted() }
        guard let turns = facts.turns else { return planAgentsWorked(agents: facts.agents, time: time) }
        return planAgentsWorkedTurns(agents: facts.agents, time: time,
                                     turns: turns.formatted())
    }

    /// A cost the agents reported, with its currency by its code: «58,40 USD».
    static func planCost(_ dollars: Double) -> String {
        dollars.formatted(.currency(code: "USD").presentation(.isoCode))
    }

    // MARK: A step

    static func planStepType(_ type: PlanStepType) -> String {
        switch type {
        case .work: L10n.planStepTypeWork
        case .contract: L10n.planStepTypeContract
        case .review: L10n.planStepTypeReview
        case .planner: L10n.planStepTypePlanner
        case .build: L10n.planStepTypeBuild
        case .fix: L10n.planStepTypeFix
        case .block: L10n.planStepTypeBlock
        case .parallel: L10n.planStepTypeParallel
        case .other(let name): name
        }
    }

    /// Where a step is: «paused» for one that had started in a paused plan, which starts and
    /// closes nothing until it is resumed. "" for a status the engine did not derive.
    static func planStepState(_ state: PlanStepRowState, reason: PlanReadyReason? = nil) -> String {
        switch state {
        case .done: planStepStatusDone
        case .skipped: planStepStatusSkipped
        case .ready:
            switch reason {
            case .preparing: planStepReadyPreparing
            case .busy: planStepReadyBusy
            case .project: planStepReadyProject
            case .total: planStepReadyTotal
            case .load: planStepReadyLoad
            case .disk: planStepReadyDisk
            case .network: planStepReadyNetwork
            case .quota: planStepReadyQuota
            case .service: planStepReadyService
            case .credentials: planStepReadyCredentials
            case .unavailable: planStepReadyUnavailable
            case .unknown, nil: planStepStatusReady
            }
        case .pending: planStepStatusPending
        case .working, .underway: planStepStatusRunning
        case .paused: planStatus(.paused)
        case .stopped: planStepStatusStopped
        case .other(let name): name
        }
    }

    /// What a stopped step waits for, by whom it waits for: the person is told apart the
    /// contract they approve.
    static func planStepWaits(_ stop: PlanStop, for waiter: PlanStopWaiter) -> String {
        switch waiter {
        case .koe: planStepWaitsKoe
        case .person: stop.approvesContract ? planStepWaitsApproval : planStepWaitsPerson
        }
    }

    /// The steps the table's heading counts and, when it has any, their blocks.
    static func planStepsSize(_ tree: PlanStepTree) -> String {
        let size = tree.size
        return size.blocks == 0 ? "\(size.steps)" : planStepsInBlocks(steps: size.steps, blocks: size.blocks)
    }

    /// The time of a row: what it took, how long it has been going, or how long ago it stopped.
    static func planStepElapsed(_ elapsed: PlanElapsed) -> String {
        let duration = PlanDuration.text(elapsed.duration)
        return switch elapsed {
        case .took: duration
        case .going: planTimeGoing(duration: duration)
        case .waiting: planTimeWaiting(duration: duration)
        }
    }

    /// A state's name after something else on the same line: «3 de 5 · te espera».
    static func planMidLine(_ text: String) -> String {
        text.prefix(1).lowercased() + text.dropFirst()
    }

    /// Why a step is stopped and so what it waits for, in a few words. What an approval is
    /// of is the engine's to say (`PlanStop.approval`), never read from the kind of the step.
    static func planStepStopReason(_ stop: PlanStop) -> String {
        switch stop.reason {
        case .question: return L10n.planStepStopQuestion
        case .cannot: return L10n.planStepStopCannot
        case .approval:
            switch stop.approval {
            case .contract, .changedContract: return L10n.planStepStopContract
            case .checkpoint: return L10n.planStepStopCheckpoint
            case .unknown(let name): return name
            case nil: return L10n.planStepStopApproval
            }
        case .cutOff: return L10n.planStepStopCutOff
        case .agent: return L10n.planStepStopAgent
        case .git: return L10n.planStepStopGit
        case .rounds: return L10n.planStepStopRounds
        case .ownership: return L10n.planStepStopOwnership
        case .growth: return L10n.planStepStopGrowth
        case .unknown(let name): return name
        }
    }

    /// A step by its number and its title, as a list of steps names each.
    static func planStepReference(_ step: PlanStep) -> String {
        "#\(step.number) \(step.shownTitle)"
    }

    /// Who added a step that whoever planned did not put: the step of the agent that added it
    /// (its number, when the plan still has it), or the engine. nil for a step as planned.
    static func planStepAddedBy(_ step: PlanStep, in tree: PlanStepTree) -> String? {
        if let adder = step.addedBy {
            guard let number = tree.node(adder)?.step.number else { return L10n.planStepAddedByAgent }
            return L10n.planStepAddedBy(number: Int(number))
        }
        return step.auto ? L10n.planStepAddedByEngine : nil
    }

    // MARK: A review

    static func planReviewResult(_ outcome: PlanReviewOutcome) -> String {
        outcome.passed ? L10n.planReviewPassed : L10n.planReviewNotPassed
    }

    /// The findings of a review by kind, leaving out the kinds it has none of.
    static func planReviewFindings(_ outcome: PlanReviewOutcome) -> [String] {
        let counts: [(Int, (Int) -> String)] = [
            (outcome.blocking, { L10n.planFindingsBlocking(count: $0) }),
            (outcome.notes, { L10n.planFindingsNotes(count: $0) }),
            (outcome.preexisting, { L10n.planFindingsPreexisting(count: $0) }),
        ]
        return counts.filter { $0.0 > 0 }.map { count, text in text(count) }
    }

    static func planFindingKind(_ kind: PlanFindingKind) -> String {
        switch kind {
        case .blocking: L10n.planFindingsBlockingTitle
        case .note: L10n.planFindingsNotesTitle
        case .preexisting: L10n.planFindingsPreexistingTitle
        case .unknown(let name): name
        }
    }

    static func planStepCriterionMet(_ met: Bool) -> String {
        met ? L10n.planStepCriterionMet : L10n.planStepCriterionNotMet
    }

    /// What a verdict found, in a line: whether it passed, how many criteria it found met and its
    /// findings; or, in an outdated one, that it judged the contract before, whose criteria count
    /// for nothing now.
    static func planStepVerdictSummary(_ verdict: PlanStepVerdict) -> [PlanStepRowText.Piece] {
        if verdict.outdated == true { return [.init(text: planStepVerdictOutdatedJudged)] }
        var counts = (blocking: 0, notes: 0, preexisting: 0)
        for group in verdict.findingsByKind {
            switch group.kind {
            case .blocking: counts.blocking = group.texts.count
            case .note: counts.notes = group.texts.count
            case .preexisting: counts.preexisting = group.texts.count
            case .unknown: break
            }
        }
        let outcome = PlanReviewOutcome(blocking: counts.blocking, notes: counts.notes, preexisting: counts.preexisting)
        let met = verdict.criteriaMet
        return [.init(text: planReviewResult(outcome), tone: outcome.passed ? .good : .bad)]
            + (met.total > 0 ? [.init(text: planStepCriteriaMet(met: met.done, total: met.total))] : [])
            + planReviewFindings(outcome).map { .init(text: $0) }
    }

    /// A heading with how many there are of what it heads: «Notas · 3».
    static func planCounted(_ title: String, _ count: String) -> String { "\(title) · \(count)" }

    /// What followed a review that did not pass.
    static func planReviewSequel(_ sequel: PlanReviewSequel) -> String {
        let (fix, review) = (Int(sequel.fix.number), Int(sequel.review.number))
        if let criteria = sequel.criteria, let round = sequel.review.metrics?.round {
            return sequel.passed
                ? planReviewFixPassed(fix: fix, review: review, round: Int(round), met: criteria.done, total: criteria.total)
                : planReviewFixNotPassed(fix: fix, review: review, round: Int(round), met: criteria.done, total: criteria.total)
        }
        return sequel.fix.status == .done ? planReviewFixDone(fix: fix, review: review) : planReviewFixGoing(fix: fix, review: review)
    }

    // MARK: A step's detail

    /// The number and the type («Contrato»), which name the detail of a step.
    static func planStepDetailTitle(_ node: PlanStepTree.Node) -> String {
        "#\(node.step.number) · \(planStepType(node.type))"
    }

    /// The badge of a step's detail: whom it waits for, that a review did not pass or is
    /// outdated, or its state.
    static func planStepBadge(_ node: PlanStepTree.Node) -> String {
        if let waiter = node.waitsFor { return node.step.stop.map { planStepWaits($0, for: waiter) } ?? planStepWaitsPerson }
        if let outcome = node.step.reviewOutcome, !outcome.passed || outcome.outdated {
            return outcome.outdated ? planReviewOutdated : planReviewResult(outcome)
        }
        return planStepState(node.state, reason: node.step.readyReason)
    }

    static func planStepTab(_ tab: PlanStepTab, contract: PlanContract?) -> String {
        switch tab {
        case .contract: contract.map { planCounted(planStepContract, "\($0.criteria.count)") } ?? planStepContract
        case .verdict: planStepVerdict
        case .handoff: planStepHandoff
        case .brief: planStepBrief
        }
    }

    /// What a tab says while there is nothing to read in it.
    static func planStepAbsence(_ absence: PlanStepTree.Node.Absence, of tab: PlanStepTab) -> String {
        switch (absence, tab) {
        case (_, .brief): planStepNoBrief
        case (.notStarted, _): planStepNotStarted
        case (.nothingLeft, _): planStepNothingLeft
        case (.toCome, .contract): planStepContractLater
        case (.toCome, .verdict): planStepVerdictLater
        case (.toCome, .handoff): planStepHandoffLater
        }
    }

    /// Under «Approve this contract?»: how long it is and what approving it does.
    static func planContractApproval(_ stop: PlanStop, criteria: Int, next: PlanStep?) -> String {
        let starts = stop.approval == .contract ? next.map { planContractApproveStarts(step: $0.shownTitle) } : nil
        return [planContractCriteria(count: criteria), starts ?? planStepChangedContractHint].joined(separator: " ")
    }

    /// The answers of a stop that open the field, send what is written in it and say what it does.
    static func planStepWriteAnswer(_ stop: PlanStop) -> String { stop.approvesContract ? planStepRequestChanges : planStepCardAnswer }
    static func planStepSendAnswer(_ stop: PlanStop) -> String { stop.approvesContract ? planStepSendChanges : planAnswerSend }
    static func planStepAnswerDoes(_ stop: PlanStop) -> String { stop.approvesContract ? planStepChangesHint : planStepAnswerHint }

    // MARK: A stop's answer

    /// The button that answers a stop without a text.
    static func planStepPlainAnswer(_ answer: PlanStepPlainAnswer) -> String {
        switch answer {
        case .approveContract: L10n.planStepApproveContract
        case .accept: L10n.planStepAccept
        case .takeAsIs: L10n.planStepTakeAsIs
        case .deliverAsIs: L10n.planStepDeliverAsIs
        case .retry: L10n.planStepRetry
        case .retryUnanswered: L10n.planStepRetryUnanswered
        case .goOn: L10n.planStepGoOn
        }
    }

    // MARK: What it took

    /// The token counts the agents told, each by its kind; nil when they told none.
    static func planSpendTokens(_ facts: PlanSpendFacts) -> String? {
        guard !facts.tokens.isEmpty else { return nil }
        var text = facts.tokens.map { count in
            let amount = count.count.formatted(.number.notation(.compactName))
            return switch count.kind {
            case .input: L10n.planTokensInput(count: amount)
            case .output: L10n.planTokensOutput(count: amount)
            case .cacheRead: L10n.planTokensCacheRead(count: amount)
            case .cacheWrite: L10n.planTokensCacheWrite(count: amount)
            }
        }.joined(separator: " · ")
        if let told = facts.tokensToldBy {
            text += " (" + L10n.planTokensToldBy(told: told, agents: facts.agents) + ")"
        }
        return text
    }

    static func planStepStarted(_ date: Date) -> String {
        L10n.planStepStarted(date: planStepTime(date))
    }

    static func planStepFinished(_ date: Date) -> String {
        L10n.planStepFinished(date: planStepTime(date))
    }

    static func planStepSkippedAt(_ date: Date) -> String {
        L10n.planStepSkippedAt(date: planStepTime(date))
    }

    private static func planStepTime(_ date: Date) -> String {
        date.formatted(date: Calendar.current.isDateInToday(date) ? .omitted : .abbreviated, time: .shortened)
    }
}
