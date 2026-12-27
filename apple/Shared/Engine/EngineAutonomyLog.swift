// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The decision history, «What Koe did», on the iPhone and the Mac. The engine owns the log: the sheet
// asks for pages (`autonomy_log.list`) and sends «I didn't agree» back as
// `autonomy_log.disagree`. The log's decision items name their inbox item
// (`decision_id`) but carry no device and no closer, so the first page also
// reads the inbox's closed items (`decision.list` with `include_closed`) and
// takes them from the item each entry names.

import Foundation
import KoeWire

@MainActor
@Observable
final class EngineAutonomyLog {
    private(set) var items: [AutonomyLogItem] = []
    private(set) var hasMore = false
    private(set) var isLoading = false
    private(set) var error: String?

    @ObservationIgnored var isConnected: () -> Bool = { false }
    /// The engine the log comes from: `autonomy_log.*` calls.
    @ObservationIgnored var engine: EngineClientProvider?
    /// The inbox's closed items, read with the first page and kept for the next ones.
    @ObservationIgnored private var closed: [UserDecision] = []

    init() {}

    func reload() async {
        await load(before: nil)
    }

    func loadMore() async {
        guard let last = items.last else { return }
        await load(before: last.at)
    }

    func disagree(_ item: AutonomyLogItem, comment: String) async {
        _ = await call(RPCMethods.AutonomyLogDisagree.self, .init(itemID: item.id, comment: comment))
    }

    /// Leaving a Mac: its log is not the next one's.
    func reset() {
        items = []
        hasMore = false
        error = nil
        closed = []
    }

    private func load(before: Date?) async {
        guard !isLoading else { return }
        isLoading = true
        defer { isLoading = false }
        guard let page = await call(RPCMethods.AutonomyLogList.self, .init(
            before: before.map(EngineTaskWire.milliseconds))) else { return }
        var fresh = page.items.compactMap(EngineAutonomyLogWire.item)
        if before == nil, fresh.contains(where: { $0.kind == .decision && $0.decisionId != nil }) {
            closed = await closedDecisions()
        }
        fresh = EngineAutonomyLogWire.addingClosures(to: fresh, from: closed)
        hasMore = page.hasMore
        items = before == nil ? fresh : items + fresh
    }

    /// The inbox's closed items; none when the engine cannot give them, which only leaves
    /// the history without devices and closers.
    private func closedDecisions() async -> [UserDecision] {
        switch await engineCall(RPCMethods.DecisionList.self, .init(includeClosed: true)) {
        case .success(let result):
            return result.decisions.filter { $0.status != .open }.compactMap(EngineDecisionWire.decision)
        case .failure:
            return []
        }
    }

    /// One call; nil (with `error` saying why) without a connection, on a refusal or a timeout.
    private func call<M: RPCMethod>(_ method: M.Type, _ params: M.Params) async -> M.Result?
    where M.Params: Sendable, M.Result: Sendable {
        switch await engineCall(method, params) {
        case .success(let result):
            error = nil
            return result
        case .failure(let failure):
            error = failure.message
            return nil
        }
    }
}

extension EngineAutonomyLog: EngineCalling {
    var engineIsConnected: Bool { isConnected() }
}
