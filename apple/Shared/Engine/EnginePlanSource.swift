// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

// The plans of a project on the engine: the plans `plan.list` and
// `plan.get` give, kept current by `plan.*` events, and the Plan tab's actions as `plan.*`
// calls. The engine runs their agents. The app's plan types shadow KoeWire's here; the
// engine's are written `KoeWire.…`.

/// The rules of one project's plans on the engine: `plan.list` and its `seq`, then a
/// `plan.get` of each plan (its own `seq`), then the `plan.*` events of that project only.
/// A `plan.upsert` carries only the steps that changed and the ids of all of them, in order
/// (`step_ids`).
nonisolated struct EnginePlanList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.planUpsert, .planRemoved]

    /// The project, as the engine writes it (lower case).
    let projectID: String
    /// By lower-case plan id, whole (every step).
    private(set) var plans: [String: KoeWire.Plan] = [:]
    /// What `plan.get` said overlaps each plan; events do not carry it.
    private(set) var overlaps: [String: [KoeWire.PlanFolderOverlap]] = [:]
    private(set) var loadedSeq: UInt64?
    /// The `seq` each plan's `plan.get` is current at: older events of that plan are in it.
    private var planSeqs: [String: UInt64] = [:]

    init(projectId: UUID) {
        projectID = EngineID.wire(projectId)
    }

    mutating func load(list seq: UInt64) {
        plans = [:]
        overlaps = [:]
        planSeqs = [:]
        loadedSeq = seq
    }

    mutating func load(plan result: PlanGetResult, asOfSeq: UInt64) {
        let id = result.plan.id.lowercased()
        plans[id] = result.plan
        overlaps[id] = result.overlaps
        planSeqs[id] = asOfSeq
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EnginePlanList, events: AsyncStream<EngineEvent>) {
        let snapshot = try await client.loadAndFollow(
            RPCMethods.PlanList.self, .init(projectID: projectID), events: Self.eventTypes)
        var loaded = self
        loaded.load(list: snapshot.seq)
        for summary in snapshot.result.plans {
            do {
                let plan = try await client.ask(RPCMethods.PlanGet.self, .init(planID: summary.id))
                loaded.load(plan: plan.result, asOfSeq: plan.asOfSeq)
            } catch where EngineDataError.isNotFound(error) {
                // Deleted after the list: its `plan.removed` is among the events.
                continue
            }
        }
        return (loaded, snapshot.events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard let loadedSeq, event.seq > loadedSeq else { return .unchanged }
        switch event.message {
        case .planUpsert(let upsert):
            guard upsert.projectID.lowercased() == projectID else { return .unchanged }
            let id = upsert.plan.id.lowercased()
            if let seen = planSeqs[id], event.seq <= seen { return .unchanged }
            let previous = plans[id]
            var plan = upsert.plan
            if let stepIDs = upsert.stepIDs {
                var steps = Dictionary((previous?.steps ?? []).map { ($0.id.lowercased(), $0) },
                                       uniquingKeysWith: { first, _ in first })
                for step in upsert.plan.steps ?? [] { steps[step.id.lowercased()] = step }
                let orderedSteps = stepIDs.compactMap { steps[$0.lowercased()] }
                // A step it does not send and we never had: something was missed.
                guard orderedSteps.count == stepIDs.count else { return .needsReload }
                plan.steps = orderedSteps
            }
            guard plan != previous else { return .unchanged }
            plans[id] = plan
            return .changed
        case .planRemoved(let removed):
            guard removed.projectID.lowercased() == projectID else { return .unchanged }
            let id = removed.planID.lowercased()
            overlaps.removeValue(forKey: id)
            return plans.removeValue(forKey: id) == nil ? .unchanged : .changed
        default:
            return .unchanged
        }
    }
}

// MARK: - Wire ↔ app

enum EnginePlanWire {
    /// The app's plan of an engine plan, for the shared Plan tab; nil (logged) for one this
    /// app cannot show.
    static func plan(_ wire: KoeWire.Plan) -> Plan? {
        guard let id = EngineID.app(wire.id), let projectId = EngineID.app(wire.projectID),
              let status = status(wire.status) else {
            Logger.engine.error("Engine plan this app cannot show: \(wire.id, privacy: .public) \(wire.status.rawValue, privacy: .public)")
            return nil
        }
        var plan = Plan(engineId: id, projectId: projectId, number: Int(wire.number), title: wire.title,
                        goal: wire.goal, status: status, createdAt: EngineTaskWire.date(wire.createdAt))
        plan.startedAt = wire.startedAt.map(EngineTaskWire.date)
        plan.finishedAt = wire.finishedAt.map(EngineTaskWire.date)
        plan.run = wire.run.map { run($0) }
        plan.sleepTime = wire.sleepMs.map { TimeInterval($0) / 1000 }
        // Its steps keep the engine's own types: the app only reads them.
        plan.steps = wire.steps
        plan.unreviewed = wire.unreviewed
        plan.unreviewedSteps = wire.unreviewedSteps
        plan.spend = wire.spend
        return plan
    }

    /// Newest first, as the Plan tab lists a project's plans.
    static func sorted(_ plans: some Sequence<KoeWire.Plan>) -> [Plan] {
        plans.compactMap { plan($0) }.sorted { $0.number > $1.number }
    }

    static func status(_ status: KoeWire.PlanStatus) -> PlanStatus? {
        switch status {
        case .drafting: .drafting
        case .running: .running
        case .paused: .paused
        case .needsAttention: .needsAttention
        case .completed: .completed
        case .merged: .merged
        case .aborted: .aborted
        case .archived: .archived
        case .unknown: nil
        }
    }

    static func run(_ wire: KoeWire.PlanRunInfo) -> PlanRunInfo {
        PlanRunInfo(
            branch: wire.branch,
            worktrees: wire.worktrees.map(\.path),
            lanes: (wire.lanes ?? []).map(\.path),
            owner: wire.owner,
            disk: wire.disk.map { disk($0) },
            holds: wire.holds
        )
    }

    static func disk(_ wire: KoeWire.PlanDisk) -> PlanRunInfo.Disk {
        PlanRunInfo.Disk(freeBytes: wire.freeBytes, minFreeBytes: wire.minFreeBytes,
                         waiting: wire.waiting ?? false, needBytes: wire.needBytes)
    }

    static func overlap(_ wire: KoeWire.PlanFolderOverlap) -> PlanFolderOverlap? {
        guard let id = EngineID.app(wire.planID), let status = status(wire.status) else { return nil }
        return PlanFolderOverlap(planId: id, number: Int(wire.number), title: wire.title, status: status,
                                 folders: wire.folders.map { ($0 as NSString).abbreviatingWithTildeInPath })
    }
}

// MARK: - The source

/// The plans of one project on the engine, for every consumer of the app:
/// the Plan tab and the project's plan chip.
@MainActor @Observable
final class EnginePlanSource {
    let projectId: UUID
    private(set) var status: EngineDataStatus = .loading
    /// Newest first, as the Plan tab lists them.
    private(set) var plans: [Plan] = []
    /// Other plans of the project in the same folders, by plan, as `plan.get` gave them.
    private(set) var overlaps: [UUID: [PlanFolderOverlap]] = [:]
    /// Whether the plans have been loaded since the source started.
    private(set) var isLoaded = false
    /// The last action of the tab the engine refused, worded for the user; the tab shows it
    /// as it shows the iPad's refusals.
    private(set) var actionError: String?
    /// The starts and integrations the tab sent and the engine has not answered, and the
    /// plans it did not integrate for being unreviewed until the user answers, plan by plan.
    private(set) var run = PlanRunState()

    /// The engine's plans of the project changed (an event or a reload).
    @ObservationIgnored var onChange: (() -> Void)?

    @ObservationIgnored private let engine: EngineClientProvider
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private let reloads: AsyncStream<Void>.Continuation

    init(projectId: UUID, engine: @escaping EngineClientProvider) {
        self.projectId = projectId
        self.engine = engine
        let (reloadStream, reloads) = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
        self.reloads = reloads
        let rules = EnginePlanList(projectId: projectId)
        worker.start { [weak self] in
            await EngineMirrorLoop.run(rules, engine: engine, reloads: reloadStream) { [weak self] update in
                await self?.receive(update)
            }
        }
    }

    deinit {
        worker.cancel()
    }

    /// Stops following the engine (the project left it).
    func stop() {
        worker.cancel()
        reloads.finish()
    }

    func reload() {
        reloads.yield()
    }

    func plan(_ id: UUID) -> Plan? {
        plans.first { $0.id == id }
    }

    #if DEBUG
    /// The steps of the plans a view capture shows, which `step` answers in place of the engine.
    private var demoSteps: [String: PlanStep]?
    #endif

    #if DEBUG
    /// The screenshot demo's plans, read from a file, with no engine behind them: ready, and
    /// kept as they are (`receive` leaves them alone), so the Mac's tab shows no engine banner.
    func showForDemo(_ wire: [KoeWire.Plan]) {
        demoSteps = Dictionary(wire.flatMap { $0.steps ?? [] }.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        plans = EnginePlanWire.sorted(wire)
        isLoaded = true
        status = .ready
    }
    #endif

    /// The open plans, the one most in need of the user first.
    var openPlans: [Plan] { plans.openPlansByUrgency }

    private func receive(_ update: EngineMirrorUpdate<EnginePlanList>) {
        #if DEBUG
        guard demoSteps == nil else { return }
        #endif
        switch update {
        case .list(let list):
            isLoaded = true
            let fresh = EnginePlanWire.sorted(list.plans.values)
            var freshOverlaps: [UUID: [PlanFolderOverlap]] = [:]
            for (id, found) in list.overlaps {
                guard let planId = EngineID.app(id) else { continue }
                freshOverlaps[planId] = found.compactMap(EnginePlanWire.overlap)
            }
            if freshOverlaps != overlaps { overlaps = freshOverlaps }
            guard fresh != plans else { return }
            plans = fresh
            onChange?()
        case .status(let status):
            if self.status != status { self.status = status }
        }
    }

    private var projectID: String { EngineID.wire(projectId) }

    // MARK: Engine calls

    /// The plan as the engine has it now (`plan.get`).
    func fetch(_ planId: UUID) async throws -> Plan {
        let client = try await engine()
        let result = try await client.call(RPCMethods.PlanGet.self, .init(planID: EngineID.wire(planId)))
        guard let plan = EnginePlanWire.plan(result.plan) else {
            throw EngineRPCError.invalidResult("plan \(result.plan.id)")
        }
        return plan
    }

    func archive(_ planId: UUID) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.PlanArchive.self, .init(planID: EngineID.wire(planId)))
    }

    func delete(_ planId: UUID) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.PlanDelete.self, .init(planID: EngineID.wire(planId)))
    }

    /// Starting creates worktrees and integrating merges branches: no rpc timeout of ours.
    @discardableResult
    func start(_ planId: UUID) async throws -> PlanStartResult {
        let client = try await engine()
        return try await client.call(RPCMethods.PlanStart.self, .init(planID: EngineID.wire(planId)),
                                     timeout: .seconds(600))
    }

    /// A plan the engine marks `unreviewed` is integrated only with `acceptUnreviewed`: without
    /// it the engine integrates nothing and refuses with a code of its own, which comes back as
    /// `PlanUnreviewedRefusal` for the tab to show the steps no review covers before the user
    /// accepts. Any other refusal is a failure, whatever the plan is marked.
    func integrate(_ planId: UUID, acceptUnreviewed: Bool = false) async throws {
        let client = try await engine()
        do {
            _ = try await client.call(RPCMethods.PlanIntegrate.self, .init(
                planID: EngineID.wire(planId), acceptUnreviewed: acceptUnreviewed ? true : nil),
                                      timeout: .seconds(600))
        } catch EngineRPCError.engine(let refusal) where refusal.detail?.code == PlanUnreviewedRefusal.code {
            throw PlanUnreviewedRefusal(planId: planId)
        }
    }

    func pause(_ planId: UUID) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.PlanPause.self, .init(planID: EngineID.wire(planId)))
    }

    func resume(_ planId: UUID) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.PlanResume.self, .init(planID: EngineID.wire(planId)))
    }

    func abort(_ planId: UUID) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.PlanAbort.self, .init(planID: EngineID.wire(planId)))
    }

    /// A step in full (`plan.step`): with its brief, contract, handoff and verdict.
    func step(_ planId: UUID, _ stepId: String) async throws -> PlanStep {
        #if DEBUG
        if let step = demoSteps?[stepId] { return step }
        #endif
        let client = try await engine()
        return try await client.call(RPCMethods.PlanStep.self, .init(
            planID: EngineID.wire(planId), stepID: stepId)).step
    }

    /// Answers a stopped step as the user (`plan.answer_step`). Without an answer it goes on
    /// as it is (a checkpoint or a contract is accepted, what failed is tried again); with one
    /// a fresh agent does the step again with it.
    func answerStep(_ planId: UUID, _ stepId: String, answer: String?) async throws {
        let text = answer?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let client = try await engine()
        _ = try await client.call(RPCMethods.PlanAnswerStep.self, .init(
            planID: EngineID.wire(planId), stepID: stepId, answer: text.isEmpty ? nil : text))
    }

    /// Gives up a step as the user (`plan.skip_step`), with every step it holds.
    func skipStep(_ planId: UUID, _ stepId: String) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.PlanSkipStep.self, .init(
            planID: EngineID.wire(planId), stepID: stepId))
    }

    // MARK: The Plan tab

    /// What the shared Plan tab reads.
    func boardData(isOnBattery: Bool = false,
                   agents: EngineAgentCatalogList = EngineAgentCatalogList()) -> PlanBoardData {
        PlanBoardData(
            plans: plans,
            overlaps: { [overlaps] in overlaps[$0] ?? [] },
            isOnBattery: isOnBattery,
            remoteError: actionError,
            run: run,
            stepDetail: { [weak self] planId, stepId in
                guard let self else { throw CancellationError() }
                do {
                    return try await self.step(planId, stepId)
                } catch {
                    throw PlanEditError(Self.agentMessage(error), user: Self.userMessage(error))
                }
            },
            catalog: agents
        )
    }

    /// The tab's actions. Each is a `plan.*` call: the engine launches and stops the plan's
    /// agents. The tab does not wait for most of them (as on the iPad); a refusal comes back
    /// as `actionError`. It waits for those whose refusal changes what it shows: starting and
    /// integrating a plan, and answering or giving up a step.
    func boardActions() -> PlanBoardActions {
        PlanBoardActions(
            archive: { [weak self] planId in
                try self?.send { try await $0.archive(planId) }
            },
            delete: { [weak self] planId in
                try self?.send { try await $0.delete(planId) }
            },
            start: { [weak self] planId in
                try await self?.once(planId) { _ = try await self?.start(planId) }
            },
            integrate: { [weak self] planId in
                try await self?.integrateForUser(planId, accepting: false)
            },
            pause: { [weak self] planId in
                try self?.send { try await $0.pause(planId) }
            },
            resume: { [weak self] planId in
                try self?.send { try await $0.resume(planId) }
            },
            abort: { [weak self] planId in
                try self?.send { try await $0.abort(planId) }
            },
            answerStep: { [weak self] planId, stepId, answer in
                try await self?.userFacing { try await self?.answerStep(planId, stepId, answer: answer) }
            },
            skipStep: { [weak self] planId, stepId in
                try await self?.userFacing { try await self?.skipStep(planId, stepId) }
            },
            integrateUnreviewed: { [weak self] planId in
                try await self?.integrateForUser(planId, accepting: true)
            },
            dismissUnreviewed: { [weak self] planId in
                self?.run.dismiss(planId)
            },
            dismissRemoteError: { [weak self] in
                self?.actionError = nil
            }
        )
    }

    /// Fails at once without the engine; a refusal by the engine arrives later as
    /// `actionError`, since the tab does not wait for these.
    private func send(_ work: @escaping @MainActor (EnginePlanSource) async throws -> Void) throws {
        if status == .offline { throw PlanEditError(L10n.engineDataOffline, user: L10n.engineDataOffline) }
        Task { [weak self] in
            guard let self else { return }
            do {
                try await work(self)
            } catch {
                self.actionError = Self.userMessage(error)
            }
        }
    }

    /// A start or an integration of a plan, one at a time for it (`run`): while the engine
    /// answers, a second one for the same plan is not sent, and the other plans are free.
    private func once(_ planId: UUID, _ work: () async throws -> Void) async throws {
        guard run.begin(planId) else { return }
        defer { run.end(planId) }
        try await userFacing(work)
    }

    /// Integrates a plan as the tab asks. An unreviewed one is not integrated: the engine's
    /// refusal puts up that plan's notice (`run`), which names the steps no review covers.
    /// `accepting` is the user's answer to it, and is sent only for a plan whose notice is up.
    private func integrateForUser(_ planId: UUID, accepting: Bool) async throws {
        if accepting {
            guard let plan = plan(planId), run.accept(plan) else { return }
        }
        do {
            try await once(planId) { try await self.integrate(planId, acceptUnreviewed: accepting) }
        } catch let refusal as PlanUnreviewedRefusal {
            run.refused(refusal)
        }
    }

    private func userFacing(_ work: () async throws -> Void) async throws {
        do {
            try await work()
        } catch let refusal as PlanUnreviewedRefusal {
            // Not a failure to word: it puts up the plan's notice (`integrateForUser`).
            throw refusal
        } catch {
            throw PlanEditError(Self.agentMessage(error), user: Self.userMessage(error))
        }
    }

    /// An engine error worded for the user, in the engine's own words when it gave them.
    static func userMessage(_ error: Error) -> String {
        if let error = error as? PlanEditError { return error.userMessage ?? error.message }
        return EngineDataError.message(error)
    }

    /// An engine error for the agent: the engine's own English words when it gave some.
    static func agentMessage(_ error: Error) -> String {
        if let error = error as? PlanEditError { return error.message }
        if case .engine(let engine) = error as? EngineRPCError { return engine.message }
        return EngineDataError.message(error)
    }
}
