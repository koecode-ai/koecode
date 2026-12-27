// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the app reads of a plan made of steps (`Plan.steps`): a tree whose
// steps an agent does or that hold other steps, in series or in parallel. The engine runs
// the plan and derives every status; the app reads the list of steps the plan carries and
// shows it, and writes nothing of it but the user's answer to a stopped step. Nothing here
// needs a view: the rows of the tree, what a review found, what waits for the plan's owner
// and what the plan spent, for any view that draws such a plan.

import Foundation
import KoeWire

extension Plan {
    /// Its steps as a tree, with what only the plan says of them: that it is paused, whom its
    /// stops wait for, and which of them left changes no review covers. Built once per drawing
    /// and handed on.
    var stepTree: PlanStepTree {
        PlanStepTree(steps ?? [], planPaused: status == .paused, stopsWaitFor: stopsWaitFor,
                     unreviewed: unreviewedSteps ?? [])
    }

    /// Whom a stop of this plan waits for; nil when the plan is not launched, whose stops wait
    /// for nobody.
    var stopsWaitFor: PlanStopWaiter? {
        status.holdsFolders ? answersTo : nil
    }
}

/// Whom a stopped step waits for: the plan's owner, as the app tells it apart. Only what waits
/// for the person is counted and stands out.
nonisolated enum PlanStopWaiter: String, Equatable {
    case person, koe

    /// Koe answers for the plans it owns. A session's plan, the user's, and one whose owner the
    /// engine does not tell or this app does not know wait
    /// for the person: what waits is never hidden.
    init(owner: PlanOwnerKind?) {
        self = owner == .koe ? .koe : .person
    }
}

/// What a step is, as the table and the detail name it: read from what the engine says of it
/// and of the steps around it, never from its title.
nonisolated enum PlanStepType: Equatable {
    /// Work of an agent that is none of the others.
    case work
    case contract, review
    /// A work step that adds the steps behind it.
    case planner
    /// The work a contract asks for: a work step right inside a step with a contract, or beside
    /// the step that writes it (`has_contract` is true only once it is written).
    case build
    /// A work step that corrects what a review found (`review_id`).
    case fix
    /// It holds other steps, which run one after another or at the same time.
    case block, parallel
    /// A kind or a mode this app does not know, as the engine names it.
    case other(String)
}

/// How the table draws a step, common to every app (`../assets/plan-table`).
nonisolated enum PlanStepRowClass: String, Equatable {
    /// It holds other steps and folds over them.
    case block
    /// It runs the steps it holds at the same time: a label over them, which does not fold.
    case parallel
    /// Its own agent split its work into steps inside it: a step as the others, with its pieces
    /// under it, which does not fold apart.
    case split
    /// A step inside a split one.
    case piece
    case step
}

/// Where a step is, as its row tells it.
nonisolated enum PlanStepRowState: Equatable {
    case done, skipped, ready, pending
    /// An agent works on it now: the only state with an activity indicator.
    case working
    /// It holds steps that have started, and no agent of its own works on it.
    case underway
    /// Started, in a plan that is paused.
    case paused
    /// It waits for an answer, or holds a step that does; in a plan that is no longer launched,
    /// where nothing waits nor runs, it is where the step was left.
    case stopped
    /// A status this app does not know, as the engine names it; "" when it gave none.
    case other(String)
}

/// The steps of a plan as a tree, built from the plan's flat list (`PlanStep.parentID`).
nonisolated struct PlanStepTree: Equatable {
    /// How many of some steps are settled: done or skipped, as the engine counts them in
    /// `PlanSummary.done_step_count`.
    struct Progress: Equatable {
        var done = 0
        var total = 0

        mutating func add(_ step: PlanStep) {
            total += 1
            if step.isSettled { done += 1 }
        }
    }

    struct Node: Identifiable, Equatable {
        let step: PlanStep
        /// 0 for a step of the plan itself.
        let depth: Int
        let holdsSteps: Bool
        let rowClass: PlanStepRowClass
        let type: PlanStepType
        /// Where it is, with what only the plan says: the step's status is its place in the
        /// plan and stays true while the plan is paused, when nothing starts and no step says
        /// an agent works on it now.
        let state: PlanStepRowState
        /// Whom it waits for: the plan's owner for a step with a stop of its own; in a block
        /// also the person, when a step inside waits for them. What waits for Koe inside a
        /// block is told in its own row alone.
        fileprivate(set) var waitsFor: PlanStopWaiter?
        /// What it holds: a block and a parallel step, the steps inside, however deep, that hold
        /// none (its work, not its groups); a split step, its pieces. nil in the others.
        fileprivate(set) var progress: Progress?
        /// The plan is launched and not paused: what has started in it goes on.
        let planGoesOn: Bool
        /// The plan is launched, paused or not: its steps can be answered and skipped.
        let planIsLaunched: Bool
        /// It left changes that no review covers (`Plan.unreviewed_steps`).
        var unreviewed = false

        var id: String { step.id }

        /// Started, in a plan that starts and closes nothing until it is resumed: it reads
        /// as paused, not as running.
        var isOnHold: Bool { state == .paused }

        /// An agent works on it now, as far as the plan tells.
        var isAtWork: Bool { state == .working }
    }

    /// Every step, each right before the steps it holds, which keep the engine's order.
    let nodes: [Node]
    private let positions: [String: Int]

    /// `stopsWaitFor` is nil for a plan that is not launched, none of whose steps waits or runs.
    init(_ steps: [PlanStep], planPaused: Bool = false, stopsWaitFor: PlanStopWaiter? = .person,
         unreviewed: [String] = []) {
        let ids = Set(steps.map { $0.id.lowercased() })
        let unreviewed = Set(unreviewed.map { $0.lowercased() })
        var held: [String: [PlanStep]] = [:]
        var top: [PlanStep] = []
        for step in steps {
            // A step whose holder is not in the list is shown at the top, never dropped.
            if let holder = step.parentID?.lowercased(), ids.contains(holder), holder != step.id.lowercased() {
                held[holder, default: []].append(step)
            } else {
                top.append(step)
            }
        }
        var nodes: [Node] = []
        var placed = Set<String>()
        func place(_ step: PlanStep, depth: Int, in holder: (step: PlanStep, node: Node, inside: [PlanStep])?) {
            let id = step.id.lowercased()
            guard placed.insert(id).inserted else { return }
            let inside = held[id] ?? []
            let rowClass = Self.rowClass(of: step, holding: inside, in: holder?.node.rowClass)
            let node = Node(
                step: step, depth: depth, holdsSteps: !inside.isEmpty, rowClass: rowClass,
                type: Self.type(of: step, rowClass, holder: holder?.step, beside: holder?.inside ?? []),
                state: Self.state(of: step, holdsSteps: !inside.isEmpty, planPaused: planPaused,
                                  launched: stopsWaitFor != nil),
                waitsFor: step.stop == nil ? nil : stopsWaitFor, planGoesOn: stopsWaitFor != nil && !planPaused,
                planIsLaunched: stopsWaitFor != nil, unreviewed: unreviewed.contains(id))
            let position = nodes.count
            nodes.append(node)
            for other in inside { place(other, depth: depth + 1, in: (step, node, inside)) }
            // What it holds is placed right after it.
            let under = nodes[(position + 1)...]
            switch rowClass {
            case .block, .parallel:
                var progress = Progress()
                for other in under where !other.holdsSteps { progress.add(other.step) }
                nodes[position].progress = progress
                if rowClass == .block, node.waitsFor == nil, under.contains(where: { $0.waitsFor == .person }) {
                    nodes[position].waitsFor = .person
                }
            case .split:
                var progress = Progress()
                for piece in under where piece.depth == depth + 1 { progress.add(piece.step) }
                nodes[position].progress = progress
            case .piece, .step:
                break
            }
        }
        for step in top { place(step, depth: 0, in: nil) }
        // Steps that hold each other (the engine refuses them) hang from no top step.
        for step in steps { place(step, depth: 0, in: nil) }
        self.nodes = nodes
        positions = Dictionary(nodes.enumerated().map { ($1.id.lowercased(), $0) }, uniquingKeysWith: { first, _ in first })
    }

    private static func rowClass(of step: PlanStep, holding inside: [PlanStep],
                                 in holder: PlanStepRowClass?) -> PlanStepRowClass {
        guard !inside.isEmpty else { return holder == .split ? .piece : .step }
        if inside.contains(where: { $0.addedBy?.lowercased() == step.id.lowercased() }) { return .split }
        return step.mode == .parallel ? .parallel : .block
    }

    private static func type(of step: PlanStep, _ rowClass: PlanStepRowClass, holder: PlanStep?,
                             beside: [PlanStep]) -> PlanStepType {
        switch rowClass {
        case .block:
            if case .unknown(let mode) = step.mode { return .other(mode) }
            return .block
        case .parallel:
            return .parallel
        case .split, .piece, .step:
            break
        }
        switch step.kind {
        case .contract: return .contract
        case .review: return .review
        case .unknown(let kind): return .other(kind)
        case .work:
            if step.planner { return .planner }
            if step.reviewID != nil { return .fix }
            return holder?.hasContract == true || beside.contains { $0.kind == .contract } ? .build : .work
        }
    }

    private static func state(of step: PlanStep, holdsSteps: Bool, planPaused: Bool, launched: Bool) -> PlanStepRowState {
        switch step.status {
        case .done: .done
        case .skipped: .skipped
        case .ready: .ready
        case .pending: .pending
        case .stopped: .stopped
        case .running: !launched ? .stopped : planPaused ? .paused : holdsSteps ? .underway : .working
        case .unknown(let name): .other(name)
        case nil: .other("")
        }
    }

    func node(_ id: String) -> Node? {
        positions[id.lowercased()].map { nodes[$0] }
    }

    /// The step that holds `step`; nil for a step of the plan itself.
    func holder(of step: PlanStep) -> PlanStep? {
        step.parentID.flatMap { node($0)?.step }
    }

    /// Every step right inside `node` has a working copy of its own.
    func worksInWorktrees(_ node: Node) -> Bool {
        let inside = nodes.filter { $0.step.parentID?.lowercased() == node.id.lowercased() }
        return !inside.isEmpty && inside.allSatisfy(\.step.workspace)
    }

    /// The blocks `stepId` is in, its own when it is one, the nearest first.
    func blocks(around stepId: String) -> [Node] {
        guard let position = positions[stepId.lowercased()] else { return [] }
        var blocks: [Node] = []
        var depth = nodes[position].depth + 1
        // Up the list, each row less deep than the last one found holds it.
        for node in nodes[...position].reversed() where node.depth < depth {
            depth = node.depth
            if node.rowClass == .block { blocks.append(node) }
        }
        return blocks
    }

    /// What the table's heading counts: the steps that hold none, which are the plan's work, and
    /// the blocks that are in no other block.
    var size: (steps: Int, blocks: Int) {
        var blocks = 0
        var blockDepth: Int?
        for node in nodes {
            if let depth = blockDepth, node.depth > depth { continue }
            blockDepth = node.rowClass == .block ? node.depth : nil
            if blockDepth != nil { blocks += 1 }
        }
        return (nodes.filter { !$0.holdsSteps }.count, blocks)
    }

    /// The steps with a stop of their own, whoever it waits for. A step that holds one reads as
    /// stopped too, and waits for nothing itself.
    var stopped: [PlanStep] {
        nodes.map(\.step).filter { $0.stop != nil }
    }

    /// The steps that left changes no review covers, in the plan's order.
    var unreviewed: [PlanStep] {
        nodes.filter(\.unreviewed).map(\.step)
    }

    /// The step whose contract `step` is about: the one that holds a contract step, whose
    /// agent writes it; the nearest step with a contract that holds a review step, whose
    /// agent judges it; and the step itself otherwise, when it has one.
    func contractHolder(of step: PlanStep) -> PlanStep? {
        switch step.kind {
        case .contract:
            return holder(of: step)
        case .review:
            var candidate = holder(of: step)
            // No deeper than the tree: steps that hold each other must not hang the view.
            for _ in nodes.indices {
                guard let current = candidate else { return nil }
                if current.hasContract == true { return current }
                candidate = holder(of: current)
            }
            return nil
        default:
            return step.hasContract == true ? step : nil
        }
    }

    /// The plan at a glance, in steps: how many are settled, how many wait for the person and
    /// how many an agent is working on: none while the plan is paused.
    var pulse: Plan.Pulse {
        var pulse = Plan.Pulse(total: nodes.count)
        for node in nodes {
            if node.step.isSettled { pulse.done += 1 }
            if node.step.stop != nil, node.waitsFor == .person { pulse.waiting += 1 }
            if node.isAtWork { pulse.working += 1 }
        }
        return pulse
    }
}

extension Sequence where Element == Plan {
    /// The stops that wait for the person in these plans: the number on the Plan tab. A plan
    /// that is not launched has none, and those of Koe's plans are Koe's to answer.
    var stepsWaitingForPerson: Int {
        reduce(0) { $0 + $1.pulse.waiting }
    }
}

// MARK: - Reviews

/// What a review found, read from the plan's list of steps (`PlanStepMetrics.findings`): the
/// verdict itself, with each criterion and each finding, travels only in `plan.step`.
nonisolated struct PlanReviewOutcome: Equatable {
    var blocking: Int
    var notes: Int
    var preexisting: Int
    /// The contract it judged was changed since (`PlanStepMetrics.outdated`): its findings are
    /// kept and cover nothing, so it reads neither as passed nor as not passed.
    var outdated = false

    /// It has no blocking finding.
    var passed: Bool { blocking == 0 }
}

nonisolated extension PlanStep {
    /// Its title for a person: the engine's text in the app's language for a step the engine
    /// added (`title_text`), the planner's own title otherwise.
    var shownTitle: String { titleText.map(EngineText.display) ?? title }

    /// Done or skipped: the plan counts on nothing more of it.
    var isSettled: Bool { status == .done || status == .skipped }

    /// What this review step found. nil for a step of another kind, for a review not judged
    /// yet and for one that is being judged again, whose findings are still those of the
    /// verdict before: the engine says nothing of that one either until it is closed.
    var reviewOutcome: PlanReviewOutcome? {
        guard kind == .review, let findings = metrics?.findings,
              finishedAt != nil || stop?.reason == .rounds else { return nil }
        return PlanReviewOutcome(blocking: Int(findings.blocking), notes: Int(findings.notes),
                                 preexisting: Int(findings.preexisting), outdated: metrics?.outdated == true)
    }
}

// MARK: - Stops

/// What an answer without a text does to a stopped step (`plan.answer_step`): it goes on as
/// it is, which reads differently for each reason.
nonisolated enum PlanStepPlainAnswer: Equatable {
    /// The contract is approved and frozen.
    case approveContract
    /// A checkpoint, or an approval this app does not know, is accepted.
    case accept
    /// A review is taken with its blocking findings.
    case takeAsIs
    /// A working copy that changed another step's files is delivered as it is.
    case deliverAsIs
    /// What failed (its agent cut off or not run, git) is tried again.
    case retry
    /// A fresh agent does it again with no answer: what a question, a «cannot» or a plan
    /// grown past its limit get when nothing is written.
    case retryUnanswered
    /// It goes on as it is: a stop of a later engine, of which no more is known.
    case goOn
}

/// What the views offer for a stopped step: the answers the engine says it takes now
/// (`PlanStop.answers`) and no other. The app repeats none of the engine's rules.
nonisolated struct PlanStopOffer: Equatable {
    /// Letting it go on without a text, as what that does to this stop; nil when the engine
    /// does not take it.
    var plain: PlanStepPlainAnswer?
    /// An answer with a text, which the step's next agent is given.
    var text: Bool
    /// Giving the step up (`plan.skip_step`).
    var skip: Bool

    var isEmpty: Bool { plain == nil && !text && !skip }
}

nonisolated extension PlanStop {
    /// It waits for the approval of a contract, which its box shows criterion by criterion:
    /// the one a contract step wrote, or one the plan's owner changed.
    var approvesContract: Bool { approval == .contract || approval == .changedContract }

    /// What answering it without a text does, read from why it stopped and, for an
    /// approval, from what the engine says waits to be approved (`PlanStop.approval`).
    var plainAnswer: PlanStepPlainAnswer {
        switch reason {
        case .approval: approvesContract ? .approveContract : .accept
        case .rounds: .takeAsIs
        case .ownership: .deliverAsIs
        case .cutOff, .agent, .git: .retry
        case .question, .cannot, .growth: .retryUnanswered
        case .unknown: .goOn
        }
    }

    /// What to offer for it. A stop that does not tell its answers is offered all of
    /// them: the engine refuses the one it does not take, in its own words.
    var offer: PlanStopOffer {
        let taken = answers ?? PlanStopAnswer.knownCases
        return PlanStopOffer(plain: taken.contains(.asIs) ? plainAnswer : nil, text: taken.contains(.text),
                             skip: taken.contains(.skip))
    }
}

nonisolated extension PlanStop {
    /// A contract is approved on what its box shows of it: not before it is read, nor on a
    /// reading of the step as it was.
    func canGoOn(showing contract: PlanContract?) -> Bool {
        !approvesContract || contract != nil
    }
}

// MARK: - Answering a stop

/// What the box of a stopped step sends to the engine.
nonisolated enum PlanStopSend: Equatable {
    /// `plan.answer_step`: with a text, or with none for the step to go on as it is.
    case answer(String?)
    /// `plan.skip_step`.
    case skip
}

/// The answer being written to a step, and what was sent of it. One answer or skip is on its way
/// at a time; what the engine took is not sent again while the plan still lists the same stop;
/// and what was written is kept until the engine takes it, also while its field is closed.
nonisolated struct PlanStopForm: Equatable {
    var draft = ""
    /// The field to write in is open, in place of the buttons.
    private(set) var isOpen = false
    /// Something was sent and the engine has not answered yet.
    private(set) var inFlight = false
    /// The stop the engine took an answer or a skip for.
    private(set) var taken: PlanStop?
    /// The engine took the skip of a step that was not stopped.
    private(set) var skipped = false

    /// A text is being written for `stop`: one that takes none is answered by its buttons,
    /// whatever was being written for another.
    func isWriting(for stop: PlanStop) -> Bool { isOpen && stop.offer.text }

    /// The field to write in can be opened: a contract is sent back once it is shown.
    func canWrite(for stop: PlanStop, showing contract: PlanContract?) -> Bool {
        !inFlight && taken != stop && stop.offer.text && stop.canGoOn(showing: contract)
    }

    mutating func write(for stop: PlanStop, showing contract: PlanContract?) {
        if canWrite(for: stop, showing: contract) { isOpen = true }
    }

    /// Back to the buttons, with what was written kept for the next time.
    mutating func stopWriting() {
        if !inFlight { isOpen = false }
    }

    /// What the button of `answer` sends for `stop` now, nil when it sends nothing: the
    /// engine does not take that answer, another one is on its way or was taken, or there is no
    /// text to send. Going on as it is never sends what was written, and a contract is answered
    /// only once it is shown. Only a skip is sent to a step that is not stopped.
    func send(_ answer: PlanStopAnswer, for stop: PlanStop?, showing contract: PlanContract?) -> PlanStopSend? {
        guard !inFlight, !skipped else { return nil }
        guard let stop else { return answer == .skip ? .skip : nil }
        guard taken != stop else { return nil }
        switch answer {
        case .asIs:
            return stop.offer.plain != nil && !isWriting(for: stop) && stop.canGoOn(showing: contract) ? .answer(nil) : nil
        case .text:
            let isBlank = draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            return isWriting(for: stop) && !isBlank && stop.canGoOn(showing: contract) ? .answer(draft) : nil
        case .skip:
            return stop.offer.skip ? .skip : nil
        case .unknown:
            return nil
        }
    }

    /// Takes note that what `send` gives is being sent, so nothing else is until `end`.
    mutating func begin(_ answer: PlanStopAnswer, for stop: PlanStop?, showing contract: PlanContract?) -> PlanStopSend? {
        guard let send = send(answer, for: stop, showing: contract) else { return nil }
        inFlight = true
        return send
    }

    /// The engine answered what was sent for `stop`. A refusal leaves what was written, to
    /// send it again; once taken it is cleared, and nothing more is sent for that stop.
    mutating func end(_ stop: PlanStop?, accepted: Bool) {
        inFlight = false
        guard accepted else { return }
        draft = ""
        isOpen = false
        taken = stop
        skipped = stop == nil
    }
}

// MARK: - A step in full

/// A step as the plan lists it now, with the steps its detail tells something more of: what it
/// asks `plan.step` for. The plan's copy changes with every event of the step.
nonisolated struct PlanStepListing: Equatable {
    let step: PlanStep
    /// The step whose contract `step` writes, judges or has (`PlanStepTree.contractHolder`):
    /// another step, or `step` itself.
    let contractHolder: PlanStep?
    /// The review that judged the correction of this one, which did not pass: how many criteria
    /// it found met is only in its verdict. nil until it is judged.
    let nextReview: PlanStep?

    /// nil when the plan no longer has the step.
    init?(_ stepId: String, in tree: PlanStepTree) {
        guard let step = tree.node(stepId)?.step else { return nil }
        self.step = step
        contractHolder = tree.contractHolder(of: step)
        nextReview = tree.correction(of: step).flatMap { $0.review.reviewOutcome == nil ? nil : $0.review }
    }

    /// The contract is another step's, which is read too.
    var readsContractHolder: PlanStep? {
        contractHolder.flatMap { $0.id == step.id ? nil : $0 }
    }
}

/// What `plan.step` answered for a listing. It is of the step as the plan listed it then:
/// once the plan lists it differently the reading is out of date, and nothing of it is shown.
nonisolated struct PlanStepReading: Equatable {
    enum Outcome: Equatable {
        /// The step in full and, when its contract is another step's, that one; and the verdict
        /// of the review that followed it.
        case read(step: PlanStep, contractHolder: PlanStep?, nextVerdict: PlanStepVerdict? = nil)
        /// It could not be read, in the words for the user.
        case failed(String)
    }

    let listing: PlanStepListing
    let outcome: Outcome

    /// Asks `detail` (`plan.step`) for the step of `listing` and for the others it tells
    /// something of. A reading that failed is one too, to say so and to ask again; nil
    /// when the asking was cancelled.
    static func read(_ listing: PlanStepListing, planId: UUID,
                     with detail: (_ planId: UUID, _ stepId: String) async throws -> PlanStep) async -> PlanStepReading? {
        do {
            let step = try await detail(planId, listing.step.id)
            var holder: PlanStep?
            if let other = listing.readsContractHolder {
                holder = try await detail(planId, other.id)
            }
            var nextVerdict: PlanStepVerdict?
            if let next = listing.nextReview {
                nextVerdict = try await detail(planId, next.id).verdict
            }
            return PlanStepReading(listing: listing, outcome: .read(step: step, contractHolder: holder, nextVerdict: nextVerdict))
        } catch is CancellationError {
            return nil
        } catch {
            return PlanStepReading(listing: listing, outcome: .failed(error.localizedDescription))
        }
    }
}

/// What a step's detail shows of the step in full.
nonisolated enum PlanStepDetailState: Equatable {
    /// Nothing yet: not read, or read of the step as it was and being read again.
    case reading
    /// What `plan.step` gave of the step as the plan lists it now, with the contract it is about
    /// and the verdict of the review that followed it.
    case read(step: PlanStep, contract: PlanContract?, nextVerdict: PlanStepVerdict? = nil)
    case failed(String)

    /// `reading` counts only for the listing it was asked for.
    init(_ reading: PlanStepReading?, for listing: PlanStepListing) {
        guard let reading, reading.listing == listing else {
            self = .reading
            return
        }
        switch reading.outcome {
        case .read(let step, let contractHolder, let nextVerdict):
            let contract = listing.readsContractHolder == nil ? step.contract : contractHolder?.contract
            self = .read(step: step, contract: listing.contractHolder == nil ? nil : contract, nextVerdict: nextVerdict)
        case .failed(let reason):
            self = .failed(reason)
        }
    }

    var step: PlanStep? {
        if case .read(let step, _, _) = self { return step }
        return nil
    }

    var contract: PlanContract? {
        if case .read(_, let contract, _) = self { return contract }
        return nil
    }

    var nextVerdict: PlanStepVerdict? {
        if case .read(_, _, let verdict) = self { return verdict }
        return nil
    }
}

/// The engine integrated nothing of a plan it marks unreviewed (`plan_error_unreviewed`). Not
/// a failure: the tab shows which steps no review covers (`Plan.unreviewedSteps`) and
/// integrates the plan only once the user accepts that.
nonisolated struct PlanUnreviewedRefusal: Error, Equatable {
    /// The code of the engine's refusal, in `RPCError.detail`.
    static let code = "plan_error_unreviewed"

    let planId: UUID
}

// MARK: - What it took

/// What agents spent, as the engine gives it for a step (`PlanStep.usage`, `PlanStepMetrics`)
/// or for the whole plan (`PlanSpend`). Only what was told: a figure no agent gave is absent,
/// never 0, and nothing is added up or converted here.
struct PlanSpendFacts: Equatable {
    enum TokenKind: Equatable, CaseIterable {
        case input, output, cacheRead, cacheWrite
    }

    struct TokenCount: Equatable {
        let kind: TokenKind
        let count: Int64
    }

    /// Agents launched.
    var agents: Int
    /// Time the agents ran, which the engine measures; nil while none has ended.
    var agentTime: TimeInterval?
    /// Their turns; nil when the engine has none, which it cannot tell from «not told».
    var turns: Int?
    /// The cost the agents themselves reported, in US dollars; nil when none did.
    var cost: Double?
    /// The token counts told, as the agents split them.
    var tokens: [TokenCount] = []
    /// How many of the agents told any token count, when one that ended did not. nil when
    /// all of them told, and when those missing may simply be at work still.
    var tokensToldBy: Int?
    /// The model each agent ran on.
    var models: [String] = []

    /// `atWork` is the most agents that can be at work now, which have told nothing yet: the
    /// engine says how many agents were launched and how many told their tokens, not how many
    /// ended, so fewer tellers than agents is said only when those at work cannot explain it.
    init(agents: Int64, usage: KoeWire.AgentUsage?, tokens: PlanTokens?, atWork: Int) {
        self.agents = Int(agents)
        if let usage {
            agentTime = TimeInterval(usage.wallClockMs) / 1000
            turns = usage.turns > 0 ? Int(usage.turns) : nil
            cost = usage.costMicroUsd.map { Double($0) / 1_000_000 }
            models = usage.models ?? []
        }
        if let tokens {
            let counts: [(TokenKind, Int64?)] = [
                (.input, tokens.input), (.output, tokens.output),
                (.cacheRead, tokens.cacheRead), (.cacheWrite, tokens.cacheWrite),
            ]
            self.tokens = counts.compactMap { kind, count in count.map { TokenCount(kind: kind, count: $0) } }
            if tokens.agents < agents - Int64(atWork) { tokensToldBy = Int(tokens.agents) }
        }
    }

    /// What the whole plan spent, without its tokens: each step's detail tells its own.
    init(_ spend: PlanSpend) {
        self.init(agents: spend.agents, usage: spend.usage, tokens: nil, atWork: 0)
    }

    /// What `step` took; nil when no agent was launched for it. One agent works on a step at
    /// a time: its last one, while the plan lists the step running.
    init?(step: PlanStep) {
        guard let metrics = step.metrics, metrics.agents > 0 else { return nil }
        self.init(agents: metrics.agents, usage: step.usage, tokens: metrics.tokens,
                  atWork: step.status == .running ? 1 : 0)
    }
}
