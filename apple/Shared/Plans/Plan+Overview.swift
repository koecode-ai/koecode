// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the Plan tab says of a plan around its table of steps: the action of its header, what
// waits for the person above the steps and the plan's data below them. Nothing here needs a
// view.

import Foundation
import KoeWire

/// The one action beside the plan's status. Aborting, archiving and deleting are in «⋯».
nonisolated enum PlanHeaderAction: Equatable {
    case start, pause, resume, integrate
}

/// Something of the plan that waits for the person, as a card over its steps.
nonisolated enum PlanWaitingCard: Equatable, Identifiable {
    /// A stopped step, in the nearest block that holds it; the block itself when it is the one
    /// that stopped, and nil for a step that is in none.
    case stop(PlanStep, block: PlanStep?)
    /// The plan is completed and the person integrates it. `reviewed` is false when it has
    /// changes no review covers.
    case integrate(reviewed: Bool)

    var id: String {
        switch self {
        case .stop(let step, _): step.id
        case .integrate: "integrate"
        }
    }
}

extension Plan {
    /// Who answers for the plan: what it stops for, and integrating it.
    var answersTo: PlanStopWaiter { PlanStopWaiter(owner: run?.owner) }

    /// It needs somebody and that is Koe, so it does not stand out as what waits for the person.
    var needsKoe: Bool { status == .needsAttention && answersTo == .koe }

    /// A completed plan is integrated from its card when the person does it (`waitingCards`),
    /// and from the header otherwise: Koe may leave it to the person.
    var headerAction: PlanHeaderAction? {
        switch status {
        case .drafting: .start
        case .running, .needsAttention: .pause
        case .paused: .resume
        case .completed: answersTo == .koe ? .integrate : nil
        case .merged, .aborted, .archived: nil
        }
    }

    /// What waits for the person, in the plan's order. None in a plan of Koe's.
    func waitingCards(_ tree: PlanStepTree) -> [PlanWaitingCard] {
        guard answersTo == .person else { return [] }
        if status == .completed { return [.integrate(reviewed: unreviewed != true)] }
        return tree.nodes.filter { $0.step.stop != nil && $0.waitsFor == .person }.map {
            .stop($0.step, block: tree.blocks(around: $0.id).first?.step)
        }
    }

    /// How many times what a review found was corrected, in a plan that ended with nothing left
    /// to review; nil in any other, which cannot say that all is reviewed.
    func correctionRounds(_ tree: PlanStepTree) -> Int? {
        guard status == .completed || status == .merged, unreviewed != true, !tree.nodes.isEmpty else { return nil }
        return tree.nodes.filter { $0.type == .fix && $0.state == .done }.count
    }
}

// MARK: - More plan data

/// A row of «More plan data», or of what a step spent: a label and what the engine told.
struct PlanDatum: Equatable, Identifiable {
    enum Kind { case branch, worktrees, agents, agentTime, turns, tokens, cost }

    let kind: Kind
    let label: String
    let value: String
    /// More of it, under the pointer.
    var help: String?

    var id: Kind { kind }
}

extension Plan {
    /// Its branch, its worktrees, its agents and their cost. What the engine did not give is
    /// left out, and the cost is told nowhere else but in each step's detail.
    func moreData() -> [PlanDatum] {
        var rows: [PlanDatum] = []
        if let run {
            if !run.branch.isEmpty {
                rows.append(PlanDatum(kind: .branch, label: L10n.planDataBranch, value: run.branch))
            }
            let paths = run.worktrees + run.lanes
            if !paths.isEmpty {
                rows.append(PlanDatum(kind: .worktrees, label: L10n.planDataWorktrees(count: paths.count),
                                      value: L10n.planWorktrees(run), help: paths.joined(separator: "\n")))
            }
        }
        if let spend, spend.agents > 0 {
            let facts = PlanSpendFacts(spend)
            rows.append(PlanDatum(kind: .agents, label: L10n.planDataAgents, value: L10n.planAgentsWorked(facts),
                                  help: L10n.planSpendAgentsHelp))
            if let cost = facts.cost {
                rows.append(PlanDatum(kind: .cost, label: L10n.planDataCost, value: L10n.planCost(cost),
                                      help: L10n.planTotalCostHelp))
            }
        }
        return rows
    }
}
