// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What a step's detail says beside what its row does (`Plan+StepRows.swift`): where the step is,
// how long it took and since when it waits, what there is to read of it, what a review's verdict
// puts first, what followed a review that did not pass and what the step spent. Nothing here
// needs a view.

import Foundation
import KoeWire

// MARK: - What there is to read

/// What a step's detail has to read, one at a time.
nonisolated enum PlanStepTab: Equatable {
    case contract, verdict, handoff, brief
}

extension PlanStepTree.Node {
    /// By what the step is: a contract step has the contract it writes, a review its verdict, any
    /// other step an agent does its handoff, and a step with a contract of its own that contract.
    /// A block has no agent, and so no handoff.
    nonisolated var tabs: [PlanStepTab] {
        let holdsOnly = rowClass == .block || rowClass == .parallel
        switch step.kind {
        case .contract: return [.contract, .handoff, .brief]
        case .review: return [.verdict, .brief]
        case .work, .unknown:
            return (step.hasContract == true ? [.contract] : []) + (holdsOnly ? [] : [.handoff]) + [.brief]
        }
    }

    /// Why there is nothing to read in a tab: the step has not started, is still to be closed, or
    /// ended without leaving it.
    nonisolated enum Absence: Equatable {
        case notStarted, toCome, nothingLeft
    }

    nonisolated var absence: Absence {
        switch state {
        case .done, .skipped: .nothingLeft
        case .working, .underway, .paused, .stopped: .toCome
        case .ready, .pending, .other: step.startedAt == nil ? .notStarted : .toCome
        }
    }

    // MARK: Times

    /// How long it took, or has been going, as its detail says it: a stopped step, until it
    /// stopped, with how long it has been waiting since in `waiting`.
    nonisolated func times(at now: Date) -> (spent: PlanElapsed?, waiting: TimeInterval?) {
        guard case .waiting(let time) = elapsed(at: now) else {
            return (elapsed(at: now) ?? (step.stop == nil ? nil : took.map(PlanElapsed.took)), nil)
        }
        return (took.map(PlanElapsed.took), time)
    }

    // MARK: Giving it up

    /// The plan can go on without it (`plan.skip_step`). A stopped step says whether the engine
    /// takes that; of another one, the engine refuses a step that is settled, one of a plan that
    /// is not launched, and the one that writes a block's contract, without which nothing of the
    /// block is built.
    nonisolated var offersSkip: Bool {
        if let stop = step.stop { return stop.offer.skip }
        return planIsLaunched && !step.isSettled && !(step.kind == .contract && step.parentID != nil)
    }
}

// MARK: - Where it is

nonisolated extension PlanStepTree {
    /// The block that holds a step and, for a piece, the step that was split: from the outside
    /// in, without the step itself.
    func path(to node: Node) -> [PlanStep] {
        let block = blocks(around: node.id).first { $0.id != node.id }
        let split = node.rowClass == .piece ? holder(of: node.step) : nil
        return [block?.step, split].compactMap(\.self)
    }

    /// The step that starts once the contract `step` writes is approved: the next one beside it.
    func stepAfterContract(_ step: PlanStep) -> PlanStep? {
        guard step.kind == .contract, let holder = holder(of: step) else { return nil }
        let beside = nodes.map(\.step).filter { $0.parentID?.lowercased() == holder.id.lowercased() }
        guard let position = beside.firstIndex(where: { $0.id == step.id }) else { return nil }
        return beside[(position + 1)...].first { !$0.isSettled }
    }
}

// MARK: - What followed a review

nonisolated extension PlanStepTree {
    /// The step that corrects what `review` found and the one that judges that correction, both
    /// by `PlanStep.review_id`. nil for any other step, and for a review nothing was corrected of.
    func correction(of review: PlanStep) -> (fix: PlanStep, review: PlanStep)? {
        guard review.kind == .review else { return nil }
        let following = nodes.map(\.step).filter { $0.reviewID?.lowercased() == review.id.lowercased() }
        guard let fix = following.first(where: { $0.kind == .work }), fix.status != .skipped,
              let next = following.first(where: { $0.kind == .review }) else { return nil }
        return (fix, next)
    }
}

/// What followed a review that did not pass.
nonisolated struct PlanReviewSequel: Equatable {
    let fix: PlanStep
    let review: PlanStep
    /// How many criteria the second review found met, once its verdict is read.
    let criteria: PlanStepTree.Progress?

    /// nil while there is nothing to tell: no correction, or a second verdict still to be read.
    init?(of review: PlanStep, in tree: PlanStepTree, nextVerdict: PlanStepVerdict?) {
        guard let outcome = review.reviewOutcome, !outcome.passed, let next = tree.correction(of: review) else { return nil }
        fix = next.fix
        self.review = next.review
        if next.review.reviewOutcome?.outdated == false {
            guard let nextVerdict else { return nil }
            criteria = nextVerdict.criteriaMet
        } else {
            // Not judged yet, or judged against a contract that changed since.
            criteria = nil
        }
    }

    /// The correction was judged and is good.
    var passed: Bool { criteria != nil && review.reviewOutcome?.passed == true }
}

// MARK: - A verdict

nonisolated extension PlanStepVerdict {
    /// How many criteria of the contract it found met.
    var criteriaMet: PlanStepTree.Progress {
        PlanStepTree.Progress(done: criteria.filter(\.met).count, total: criteria.count)
    }

    /// Its criteria with their place in the contract, those not met first.
    var criteriaToRead: [(index: Int, judged: PlanCriterionVerdict)] {
        let all = criteria.enumerated().map { (index: $0.offset, judged: $0.element) }
        return all.filter { !$0.judged.met } + all.filter(\.judged.met)
    }

    /// Its findings by kind, the blocking ones first, each kind in the verdict's order.
    var findingsByKind: [(kind: PlanFindingKind, texts: [String])] {
        var groups: [(kind: PlanFindingKind, texts: [String])] = [.blocking, .note, .preexisting].map { ($0, []) }
        for finding in findings {
            if let index = groups.firstIndex(where: { $0.kind == finding.kind }) {
                groups[index].texts.append(finding.text)
            } else {
                groups.append((finding.kind, [finding.text]))
            }
        }
        return groups.filter { !$0.texts.isEmpty }
    }
}

// MARK: - What it spent

extension PlanStep {
    /// What the step's agents spent, a row for each thing the engine gave: the tokens by their
    /// kind, never added up, and the cost only when the agent told it. Empty when none ended.
    func spendRows(catalog: EngineAgentCatalogList = .init()) -> [PlanDatum] {
        guard let facts = PlanSpendFacts(step: self) else { return [] }
        guard let time = facts.agentTime else { return [] }
        var models: [String] = []
        let agentID = metrics?.agent ?? launch?.agent ?? agent
        for raw in facts.models {
            let name = catalog.modelName(raw, agent: agentID)
            if !models.contains(name) { models.append(name) }
        }
        var rows = [
            PlanDatum(kind: .agents, label: L10n.planDataAgents, value: ([facts.agents.formatted()] + models).joined(separator: " · ")),
            PlanDatum(kind: .agentTime, label: L10n.planStepAgentTime, value: PlanDuration.text(time)),
        ]
        if let turns = facts.turns {
            rows.append(PlanDatum(kind: .turns, label: L10n.planStepTurns, value: turns.formatted()))
        }
        rows.append(PlanDatum(kind: .tokens, label: L10n.planTokens, value: L10n.planSpendTokens(facts) ?? L10n.planTokensUntold,
                              help: L10n.planTokensHelp))
        if let cost = facts.cost {
            rows.append(PlanDatum(kind: .cost, label: L10n.planStepCost, value: L10n.planCost(cost), help: L10n.planTotalCostHelp))
        }
        return rows
    }
}
