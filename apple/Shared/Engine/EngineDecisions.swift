// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

// Koe's escalations and Koe's log of the engine as the app's:
// the open items `decision.list` gives with Koe's pause, kept current by `decision.*` events,
// and the items of `autonomy_log.list`. The app's `UserDecision` and `AutonomyLogItem` are
// what the views read; the engine's types are written `KoeWire.…`.

/// Koe's open escalations on the engine and whether Koe is paused: loaded with
/// `decision.list` and its `seq`, then changed by the `decision.*` events.
nonisolated struct EngineDecisionList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.decisionUpsert, .decisionRemoved, .decisionPaused]

    private(set) var decisions: [KoeWire.Decision] = []
    private(set) var koePaused = false
    private(set) var loadedSeq: UInt64?

    init() {}

    /// The list `decision.list` gave, without following its events.
    init(result: DecisionListResult) {
        decisions = result.decisions.filter { $0.status == .open }
        koePaused = result.koePaused
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineDecisionList, events: AsyncStream<EngineEvent>) {
        let snapshot = try await client.loadAndFollow(RPCMethods.DecisionList.self, .init(), events: Self.eventTypes)
        var loaded = EngineDecisionList(result: snapshot.result)
        loaded.loadedSeq = snapshot.seq
        return (loaded, snapshot.events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard let loadedSeq, event.seq > loadedSeq else { return .unchanged }
        switch event.message {
        case .decisionUpsert(let upsert):
            let decision = upsert.decision
            let index = decisions.firstIndex { $0.id.lowercased() == decision.id.lowercased() }
            // An answered, resolved or withdrawn item leaves the open inbox.
            guard decision.status == .open else {
                guard let index else { return .unchanged }
                decisions.remove(at: index)
                return .changed
            }
            if let index {
                guard decisions[index] != decision else { return .unchanged }
                decisions[index] = decision
            } else {
                decisions.append(decision)
            }
            return .changed
        case .decisionRemoved(let removed):
            let before = decisions.count
            decisions.removeAll { $0.id.lowercased() == removed.decisionID.lowercased() }
            return decisions.count == before ? .unchanged : .changed
        case .decisionPaused(let paused):
            guard koePaused != paused.koePaused else { return .unchanged }
            koePaused = paused.koePaused
            return .changed
        default:
            return .unchanged
        }
    }
}

enum EngineDecisionWire {
    /// The inbox as the app lists it: blocking first, then oldest first.
    static func open(_ list: EngineDecisionList) -> [UserDecision] {
        list.decisions.compactMap { decision($0) }.sorted { lhs, rhs in
            if (lhs.urgency == .blocking) != (rhs.urgency == .blocking) { return lhs.urgency == .blocking }
            return lhs.createdAt < rhs.createdAt
        }
    }

    static func decision(_ wire: KoeWire.Decision) -> UserDecision? {
        guard let id = EngineID.app(wire.id) else {
            Logger.engine.error("Engine decision this app cannot show: \(wire.id, privacy: .public)")
            return nil
        }
        var item = UserDecision(
            id: id,
            kind: wire.kind == .action ? .action : .decision,
            title: wire.title,
            context: wire.context,
            options: wire.options.map { UserDecision.Option(label: $0.label, detail: $0.detail) },
            recommendation: wire.recommendation.map { Int($0) },
            recommendationReason: wire.recommendationReason,
            projectId: wire.projectID.flatMap(EngineID.app),
            sessionId: wire.sessionID.flatMap(EngineID.app),
            urgency: wire.urgency == .blocking ? .blocking : .normal,
            series: wire.series?.compactMap(EngineID.app),
            createdAt: EngineTaskWire.date(wire.createdAt))
        item.status = status(wire.status) ?? .open
        item.answer = wire.answer.map {
            UserDecision.Answer(optionIndex: $0.optionIndex.map { Int($0) }, text: $0.text,
                                at: EngineTaskWire.date($0.at), device: $0.device)
        }
        item.closedReason = wire.closedReason
        item.closedAt = wire.closedAt.map(EngineTaskWire.date)
        item.planId = wire.cause?.planID.flatMap(EngineID.app)
        item.answerKind = wire.answerKind.flatMap { reply($0) }
        item.closedBy = wire.closedBy.map {
            UserDecision.Closer(kind: UserDecision.Closer.Kind(rawValue: $0.kind.rawValue) ?? .other, name: $0.name)
        }
        return item
    }

    /// How the engine says an item is settled; nil for a way this app does not know, which
    /// leaves it to the app's own rule.
    static func reply(_ wire: DecisionAnswerKind) -> UserDecision.Reply? {
        switch wire {
        case .choose: return .choose
        case .done: return .done
        case .unknown: return nil
        }
    }

    static func status(_ wire: KoeWire.DecisionStatus) -> UserDecision.Status? {
        switch wire {
        case .open: return .open
        case .answered: return .answered
        case .resolved: return .resolved
        case .withdrawn: return .withdrawn
        case .unknown: return nil
        }
    }
}

/// The user's writes to the engine's escalations, the Mac's and the iPhone's: an
/// answer and Koe's pause. A write that fails is logged, told to `failed` and the list is
/// loaded again through `reloads` (the `EngineMirrorLoop` that follows it), so what the view
/// already showed as done goes back to the engine's truth.
@MainActor
struct EngineDecisionWrites {
    let engine: EngineClientProvider
    let reloads: AsyncStream<Void>.Continuation
    var failed: (Error) -> Void = { _ in }

    /// `decision.answer`: an option, free text, or neither for an action marked done. The
    /// item leaves the list when its `decision.upsert` (or `decision.removed`) arrives.
    @discardableResult
    func answer(_ id: UUID, optionIndex: Int?, text: String?) async throws -> UserDecision? {
        let result = try await write("answer") { client in
            try await client.call(RPCMethods.DecisionAnswer.self, .init(
                decisionID: EngineID.wire(id), optionIndex: optionIndex.map { Int64($0) },
                text: text.flatMap { $0.isEmpty ? nil : $0 }))
        }
        return EngineDecisionWire.decision(result.decision)
    }

    /// `decision.pause`. The control follows `decision.paused`, not this call.
    func setPaused(_ paused: Bool) async throws {
        _ = try await write("pause") { client in
            try await client.call(RPCMethods.DecisionPause.self, .init(paused: paused))
        }
    }

    private func write<Answer>(_ what: String, _ call: (EngineClient) async throws -> Answer) async throws -> Answer {
        do {
            return try await call(engine())
        } catch {
            Logger.engine.info("decision.\(what, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            failed(error)
            reloads.yield()
            throw error
        }
    }
}

enum EngineAutonomyLogWire {
    /// An item of the engine's log; nil for a kind this app does not know (the rest of the
    /// page still shows).
    static func item(_ wire: KoeWire.AutonomyLogItem) -> AutonomyLogItem? {
        guard let kind = AutonomyLogItem.Kind(rawValue: wire.kind.rawValue) else { return nil }
        var item = AutonomyLogItem(id: wire.id, at: EngineTaskWire.date(wire.at), kind: kind)
        item.outcome = wire.outcome.flatMap { AutonomyLogItem.Outcome(rawValue: $0.rawValue) }
        item.sessionId = wire.sessionID.flatMap(EngineID.app)
        item.sessionName = wire.sessionName
        item.projectId = wire.projectID.flatMap(EngineID.app)
        item.projectName = wire.projectName
        item.text = wire.text
        item.reason = wire.reason
        item.answer = wire.answer
        item.decisionId = wire.decisionID.flatMap(EngineID.app)
        item.decisionStatus = wire.decisionStatus.flatMap { EngineDecisionWire.status($0) }
        item.wakeSessions = wire.wakeSessions
        item.wakeEventCount = wire.wakeEventCount.map { Int($0) }
        item.paused = wire.paused
        item.needsLook = wire.needsLook
        item.contextBefore = wire.contextBefore
        item.contextAfter = wire.contextAfter
        return item
    }

    /// `items` with the device the user answered on and who closed the item, taken from the inbox's closed item the entry names (`decision_id`). An entry
    /// without one (from before entries named it) shows without them.
    static func addingClosures(to items: [AutonomyLogItem], from decisions: [UserDecision]) -> [AutonomyLogItem] {
        guard !decisions.isEmpty else { return items }
        let byId = Dictionary(decisions.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return items.map { item in
            guard item.kind == .decision, let id = item.decisionId, let match = byId[id] else { return item }
            var item = item
            item.answerDevice = match.answer?.device
            item.closedBy = match.closedBy
            return item
        }
    }
}
