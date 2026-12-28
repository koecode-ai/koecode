// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What a row of the steps' table says beside its class and its state (`PlanStepTree.Node`):
// which blocks are unfolded, the time of a step, and the agent and the model that did it. The
// rules are common to every app, with their cases in ../assets/plan-table; nothing here needs a
// view.

import Foundation
import KoeWire

// MARK: - Folding

/// Which blocks of the table are unfolded, for as long as the plan is on screen: by the step's
/// id, so it survives every change of the plan. Every block starts folded, the steps a later
/// change brings too.
nonisolated struct PlanStepFolding: Equatable {
    private(set) var unfolded: Set<String> = []

    /// The rows to show: every step but those inside a folded block.
    func rows(of tree: PlanStepTree) -> [PlanStepTree.Node] {
        var rows: [PlanStepTree.Node] = []
        var foldedDepth: Int?
        for node in tree.nodes {
            if let depth = foldedDepth {
                if node.depth > depth { continue }
                foldedDepth = nil
            }
            rows.append(node)
            if node.rowClass == .block, !isUnfolded(node) { foldedDepth = node.depth }
        }
        return rows
    }

    func isUnfolded(_ node: PlanStepTree.Node) -> Bool { unfolded.contains(node.id.lowercased()) }

    /// Every block is unfolded, so what is left to offer is folding them all.
    func isAllUnfolded(_ tree: PlanStepTree) -> Bool {
        tree.nodes.allSatisfy { $0.rowClass != .block || isUnfolded($0) }
    }

    /// Folds an unfolded block, or the other way round. Nothing else folds.
    mutating func toggle(_ node: PlanStepTree.Node) {
        guard node.rowClass == .block else { return }
        unfolded.formSymmetricDifference([node.id.lowercased()])
    }

    /// The detail shows `stepId`: the blocks it is in unfold, so its row is on the table. A
    /// block that is opened itself stays as it was.
    mutating func reveal(_ stepId: String, in tree: PlanStepTree) {
        for block in tree.blocks(around: stepId) where block.id.lowercased() != stepId.lowercased() {
            unfolded.insert(block.id.lowercased())
        }
    }

    /// Every block of `tree`, and no other plan's.
    mutating func unfoldAll(_ tree: PlanStepTree) { unfolded.formUnion(Self.blocks(of: tree)) }

    mutating func foldAll(_ tree: PlanStepTree) { unfolded.subtract(Self.blocks(of: tree)) }

    private static func blocks(of tree: PlanStepTree) -> Set<String> {
        Set(tree.nodes.filter { $0.rowClass == .block }.map { $0.id.lowercased() })
    }
}

// MARK: - The state of a row

/// What a row says of where its step is, in pieces that each have their colour. The icon says
/// the state too, so the narrowest layout leaves out what only repeats it (`repeatsIcon`).
nonisolated struct PlanStepRowText: Equatable {
    enum Tone: Equatable {
        case plain
        /// The verdict of a review.
        case good, bad
        /// It waits for the person, and nothing else has this colour.
        case waiting
    }

    struct Piece: Equatable {
        let text: String
        var tone = Tone.plain
    }

    let pieces: [Piece]
    var repeatsIcon = false

    var text: String { pieces.map(\.text).joined(separator: " · ") }
}

extension PlanStepTree.Node {
    /// What its row says of where it is, from the plan's list alone: a review says what it
    /// found, a split step how many of its pieces are done, a block how many of its steps and
    /// whether one waits for the person, and a stopped step whom it waits for. nil for a
    /// parallel step, whose steps say it.
    var rowText: PlanStepRowText? {
        switch rowClass {
        case .parallel:
            return step.stop == nil ? nil : PlanStepRowText(pieces: waits(midLine: false))
        case .block:
            guard let progress, progress.total > 0 else { return PlanStepRowText(pieces: waits(midLine: false)) }
            return PlanStepRowText(pieces: [.init(text: L10n.threadPlanProgress(done: progress.done, total: progress.total))]
                + waits(midLine: true))
        case .split where step.stop == nil && !step.isSettled:
            guard let progress else { return nil }
            let paused = isOnHold ? [PlanStepRowText.Piece(text: L10n.planMidLine(L10n.planStepState(state)))] : []
            return PlanStepRowText(pieces: [.init(text: L10n.planPiecesProgress(done: progress.done, total: progress.total))] + paused)
        case .split, .piece, .step:
            break
        }
        if let outcome = step.reviewOutcome {
            // A verdict of a contract that changed since covers nothing, so it says neither.
            let result: [PlanStepRowText.Piece] = outcome.outdated
                ? [.init(text: L10n.planReviewOutdated)]
                : [.init(text: L10n.planReviewResult(outcome), tone: outcome.passed ? .good : .bad)]
                    + L10n.planReviewFindings(outcome).map { .init(text: $0) }
            return PlanStepRowText(pieces: result + waits(midLine: true))
        }
        let waits = waits(midLine: false)
        if !waits.isEmpty { return PlanStepRowText(pieces: waits) }
        let drawn: [PlanStepRowState] = [.done, .skipped, .ready, .pending, .working]
        return PlanStepRowText(pieces: [.init(text: L10n.planStepState(state, reason: step.readyReason))], repeatsIcon: drawn.contains(state) && step.readyReason == nil)
    }

    private func waits(midLine: Bool) -> [PlanStepRowText.Piece] {
        guard let waitsFor else { return [] }
        // A block without a stop of its own waits by a step inside it, whose row says for what.
        let text = step.stop.map { L10n.planStepWaits($0, for: waitsFor) } ?? L10n.planStepWaitsPerson
        return [.init(text: midLine ? L10n.planMidLine(text) : text, tone: waitsFor == .person ? .waiting : .plain)]
    }
}

// MARK: - Times

/// How long something took, has been going or has been waiting, from the engine's times alone.
nonisolated enum PlanElapsed: Equatable {
    /// What is finished, from its start to its end.
    case took(TimeInterval)
    /// What is in course, since it started, with its stops.
    case going(TimeInterval)
    /// A stopped step, since it stopped.
    case waiting(TimeInterval)

    var duration: TimeInterval {
        switch self {
        case .took(let time), .going(let time), .waiting(let time): time
        }
    }
}

nonisolated enum PlanDuration {
    /// The one way the Plan tab writes a duration, to the minute: «24 min», «1 h 05 min»,
    /// «1 d 2 h», and «<1 min» for less than one. An engine whose clock is ahead gives a time to
    /// come, which reads the same.
    static func text(_ seconds: TimeInterval) -> String {
        let minutes = Int(max(seconds, 0) / 60)
        let (days, hours) = (minutes / 1440, minutes / 60 % 24)
        if days > 0 {
            return "\(L10n.engineDurationDays(days: "\(days)")) \(L10n.engineDurationHours(hours: "\(hours)"))"
        }
        guard hours > 0 else { return L10n.engineDurationMinutes(minutes: minutes > 0 ? "\(minutes)" : "<1") }
        let rest = minutes % 60
        return "\(L10n.engineDurationHours(hours: "\(hours)")) \(L10n.engineDurationMinutes(minutes: rest < 10 ? "0\(rest)" : "\(rest)"))"
    }
}

nonisolated extension PlanStepTree.Node {
    /// The time its row says; nil when there is none to say: a step that has not started or was
    /// skipped, one of a paused plan, and one left where it was in a plan that ended.
    func elapsed(at now: Date) -> PlanElapsed? {
        let now = Self.milliseconds(now)
        switch state {
        case .done:
            return took.map(PlanElapsed.took)
        case .working, .underway:
            return step.startedAt.map { .going(Self.seconds(from: $0, to: now)) }
        case .stopped:
            if let stop = step.stop {
                return waitsFor == nil ? nil : .waiting(Self.seconds(from: stop.at, to: now))
            }
            // It holds a step that waits: it is in course itself.
            guard holdsSteps, planGoesOn, let start = step.startedAt else { return nil }
            return .going(Self.seconds(from: start, to: now))
        case .paused, .skipped, .ready, .pending, .other:
            return nil
        }
    }

    /// What the step took: to its end or, in a stopped one, until it stopped. nil while it is
    /// in course.
    var took: TimeInterval? {
        guard let start = step.startedAt, let end = step.finishedAt ?? step.stop?.at else { return nil }
        return Self.seconds(from: start, to: end)
    }

    private static func milliseconds(_ date: Date) -> Int64 { Int64((date.timeIntervalSince1970 * 1000).rounded()) }

    private static func seconds(from start: Int64, to end: Int64) -> TimeInterval {
        TimeInterval(max(end - start, 0)) / 1000
    }
}

extension Plan {
    /// Since the plan started, its stops and pauses included, or what it took when it ended;
    /// nil before it starts and for one that ended without the engine saying when.
    func elapsed(at now: Date) -> PlanElapsed? {
        guard let startedAt else { return nil }
        if let finishedAt { return .took(max(finishedAt.timeIntervalSince(startedAt), 0)) }
        return status.holdsFolders ? .going(max(now.timeIntervalSince(startedAt), 0)) : nil
    }
}

// MARK: - The agent and its model

/// Who did a step or is to do it, as the engine told it.
nonisolated struct PlanStepAgent: Equatable {
    /// The agent by its catalogue id: the one launched, else the one to be launched; nil when
    /// neither is told.
    let id: String?
    /// The step has not started: its agent is the one the engine would launch now.
    let isPlanned: Bool
    /// Agents launched for the step; more than one is said beside the agent («×3»).
    let launched: Int
    /// The model the agent said it ran on, else the one it is asked to run, as a person reads
    /// it; nil when neither is told.
    let model: String?
    /// No agent has said its model, which each says once it ends: `model` is the one asked for
    /// or, when that is nil, the agent's own default, which the engine does not know.
    let modelIsPlanned: Bool

    /// nil for a step that only holds others, and for one nobody has started when the engine
    /// does not say what it would be launched with.
    init?(_ node: PlanStepTree.Node, catalog: EngineAgentCatalogList = .init()) {
        let step = node.step
        let launched = Int(step.metrics?.agents ?? 0)
        guard node.rowClass != .block, node.rowClass != .parallel,
              step.launch != nil || launched > 0 || step.startedAt != nil else { return nil }
        // Without the engine's word, what the step itself asks for, once it started.
        let asked: (agent: String?, model: String?) = step.launch.map { ($0.agent, $0.model) } ?? (step.agent, step.model)
        // One agent after another: the last one to tell its model is the step's.
        let told = step.usage?.models?.last
        let agent = step.metrics?.agent ?? asked.agent
        id = agent
        isPlanned = step.metrics?.agent == nil && id != nil
        self.launched = launched
        model = (told ?? asked.model).map { catalog.modelName($0, agent: agent) }
        modelIsPlanned = told == nil && (step.launch != nil || model != nil)
        if id == nil, model == nil { return nil }
    }

    /// The model as it is shown: «Default» when the agent runs its own and has not said which.
    var shownModel: String? { model ?? (modelIsPlanned ? L10n.modelDefault : nil) }
}
