// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

// «Lo que te espera» (`waiting.list`): what waits for the user right now, as the engine works it
// out from the state (sessions and plans stopped by the user's permission, question or block, and
// Koe's open escalations). The engine decides what is in it; the app only reunites the lists of
// the engines it is connected to and shows them.

/// One engine's «Lo que te espera»: loaded with `waiting.list` when a connection comes up (and
/// again after a gap), then replaced by each `waiting.changed`, which carries the whole new list.
///
/// `waiting.list` has no `seq`, so the event is followed from before the call and every one is
/// applied on top of the list. Each change of the engine sends the whole list, so the last event
/// in the stream is always the newest state, whatever arrived before the call's answer.
nonisolated struct EngineWaitingList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.waitingChanged]

    /// Newest first, as the engine lists them.
    private(set) var alerts: [Alert] = []
    /// False before the first load.
    private(set) var isLoaded = false
    /// The engine the list is of (`welcome.engine.engine_id`) and its name.
    private(set) var engineID = ""
    private(set) var engineName = ""

    init() {}

    init(alerts: [Alert], engineID: String, engineName: String) {
        self.alerts = alerts
        self.engineID = engineID
        self.engineName = engineName
        isLoaded = true
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineWaitingList, events: AsyncStream<EngineEvent>) {
        guard let info = await client.state.info else {
            return (EngineWaitingList(), AsyncStream { $0.finish() })
        }
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.WaitingList.self, .init())
        return (EngineWaitingList(alerts: result.alerts, engineID: info.engineID,
                                  engineName: info.engine.engineName), events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard isLoaded, case .waitingChanged(let changed) = event.message,
              changed.alerts != alerts else { return .unchanged }
        alerts = changed.alerts
        return .changed
    }
}

/// An item of «Lo que te espera» as the app shows it: the engine's `Alert` with the engine it is
/// of. The same alert of two engines are two items.
nonisolated struct WaitingItem: Identifiable, Equatable, Sendable {
    let alert: Alert
    let engineID: String
    let engineName: String

    /// Unique across engines.
    var id: String { engineID + "/" + alert.id }
    var reason: AlertReason { alert.reason }
    /// Why the session is blocked, when the engine says it (only with `reason` `blocked`).
    var blockReason: SessionBlockReason? { alert.blockReason }
    var since: Date { Date(timeIntervalSince1970: TimeInterval(alert.since) / 1000) }
    var sessionID: UUID? { alert.sessionID.flatMap(EngineID.app) }
    var planID: UUID? { alert.planID.flatMap(EngineID.app) }
    /// The escalation it opens (`Decision.id`), for `reason` `escalation`.
    var decisionID: UUID? { alert.decisionID.flatMap(EngineID.app) }
    var projectID: UUID? { alert.projectID.flatMap(EngineID.app) }
    var isEscalation: Bool { reason == .escalation }
}

nonisolated extension Alert {
    /// The engine's id of the session that is itself stopped waiting for the user, by its
    /// permission, question or block. Nil for the rest, also when it names a session: Koe's
    /// escalations and the plans wait on their own.
    var stoppedSessionID: String? {
        switch reason {
        case .permission, .question, .blocked: sessionID
        default: nil
        }
    }
}

/// Why the row of a session has the bell. With both, it says that the session waits.
public enum SessionBellReason: Equatable, Sendable {
    /// The session is stopped waiting for the user.
    case waiting
    /// Its agent finished and the user has not opened it since.
    case finished

    var label: String {
        switch self {
        case .waiting: L10n.attentionWaiting
        case .finished: L10n.sessionFinishedWhileAway
        }
    }
}

/// A session as a list has it, for its bell.
protocol BelledSession {
    var id: UUID { get }
    var agentFinishedWhileAway: Bool { get }
}

/// «Lo que te espera» of every engine the app is connected to, the same on the Mac (local engine
/// and remote ones), the iPhone and the iPad. Each engine's feed hands its list in and takes it
/// out when the engine goes away; the board reunites them newest first.
@MainActor
@Observable
final class EngineWaitingBoard {
    static let shared = EngineWaitingBoard()

    /// Every item, newest first.
    private(set) var items: [WaitingItem] = []
    /// Whether more than one engine has given its list: then each item names its engine.
    var namesEngines: Bool { engineIDs.count > 1 }
    /// An empty list from an engine is different from losing its connection.
    private(set) var engineIDs: Set<String> = []

    /// Answers one of the engine's escalations (`decision.answer`).
    typealias Answerer = @Sendable (DecisionAnswerParams) async throws -> Void
    /// The app's id of one of the engine's sessions, which may be an alias.
    typealias AppSession = @MainActor (String) -> UUID?

    private struct Engine {
        var list: EngineWaitingList
        let appSession: AppSession
        let answer: Answerer
    }

    /// The connected engines that serve the list, by the feed that follows each.
    @ObservationIgnored private var engines: [UUID: Engine] = [:]

    init() {}

    /// How many things wait for the user: the counter of the session list.
    var count: Int { items.count }

    /// Whether any connected engine has given its list.
    var isAvailable: Bool { !engines.isEmpty }

    // MARK: The engines

    /// The feed `key` read its engine's list (on connecting, or from its change event).
    func received(_ list: EngineWaitingList, from key: UUID, appSession: @escaping AppSession = EngineID.app,
                  answer: @escaping Answerer) {
        guard list.isLoaded else {
            forget(key)
            return
        }
        engines[key] = Engine(list: list, appSession: appSession, answer: answer)
        rebuild()
    }

    /// The feed `key`'s engine went away.
    func forget(_ key: UUID) {
        guard engines.removeValue(forKey: key) != nil else { return }
        rebuild()
    }

    // MARK: The bell

    /// The bell of a row that stands for `sessions`: the row of one session, that of its project,
    /// or the folded card of an engine, for the sessions it hides. The one rule of every list.
    func bell(of sessions: some Sequence<some BelledSession>) -> SessionBellReason? {
        // Read first, so the row follows the lists, which are not observed.
        let anyWaits = !items.isEmpty
        var finished = false
        for session in sessions {
            if anyWaits, isStopped(session.id) { return .waiting }
            finished = finished || session.agentFinishedWhileAway
        }
        return finished ? .finished : nil
    }

    private func isStopped(_ session: UUID) -> Bool {
        engines.values.contains { engine in
            engine.list.alerts.contains { $0.stoppedSessionID.flatMap(engine.appSession) == session }
        }
    }

    private func rebuild() {
        let lists = engines.values.map(\.list)
        let merged = Self.merged(lists)
        if items != merged { items = merged }
        let connected = Set(lists.map(\.engineID))
        if engineIDs != connected { engineIDs = connected }
    }

    /// The lists of several engines as one, newest first. Each engine already lists newest first;
    /// on the same instant the order is stable (engine, then the engine's own order).
    nonisolated static func merged(_ lists: [EngineWaitingList]) -> [WaitingItem] {
        let sorted = lists.sorted { $0.engineID < $1.engineID }
        var indexed: [(item: WaitingItem, engine: Int, position: Int)] = []
        for (engine, list) in sorted.enumerated() {
            for (position, alert) in list.alerts.enumerated() {
                indexed.append((WaitingItem(alert: alert, engineID: list.engineID, engineName: list.engineName),
                                engine, position))
            }
        }
        return indexed.sorted { lhs, rhs in
            if lhs.item.alert.since != rhs.item.alert.since { return lhs.item.alert.since > rhs.item.alert.since }
            if lhs.engine != rhs.engine { return lhs.engine < rhs.engine }
            return lhs.position < rhs.position
        }.map(\.item)
    }

    // MARK: The user's answers

    /// Answers the escalation `item` opens with an option, free text, or neither for one of
    /// «Te toca» marked done. The item leaves the list when the engine's `waiting.changed` says so;
    /// a refused answer leaves it as it was and throws.
    func answer(_ item: WaitingItem, optionIndex: Int?, text: String?) async throws {
        guard item.isEscalation, let decisionID = item.alert.decisionID else { return }
        guard let engine = engines.values.first(where: { $0.list.engineID == item.engineID }) else {
            throw EngineWaitingError.engineGone
        }
        let params = DecisionAnswerParams(
            decisionID: decisionID, optionIndex: optionIndex.map { Int64($0) },
            text: text.flatMap { $0.isEmpty ? nil : $0 })
        do {
            try await engine.answer(params)
        } catch {
            Logger.engine.info("decision.answer from «Lo que te espera» failed: \(String(describing: error), privacy: .public)")
            throw error
        }
    }
}

nonisolated enum EngineWaitingError: Error, Equatable {
    /// The item's engine is no longer connected.
    case engineGone
}

/// Follows one engine's «Lo que te espera» for as long as it lives and hands it to
/// `EngineWaitingBoard`: loaded when the connection comes up, replaced by its event, and taken
/// out while the engine is away.
@MainActor
final class EngineWaitingFeed {
    private let worker = EngineMirrorWorker()
    private let key = UUID()
    private weak var board: EngineWaitingBoard?

    init(engine: @escaping EngineClientProvider, board: EngineWaitingBoard? = nil,
         appSession: @escaping EngineWaitingBoard.AppSession = EngineID.app) {
        let board = board ?? .shared
        self.board = board
        let key = key
        let answer: EngineWaitingBoard.Answerer = { params in
            _ = try await engine().call(RPCMethods.DecisionAnswer.self, params)
        }
        worker.start { [weak board] in
            await EngineMirrorLoop.run(EngineWaitingList(), engine: engine, reloads: AsyncStream { _ in }) { [weak board] update in
                await MainActor.run { [weak board] in
                    switch update {
                    case .list(let list):
                        board?.received(list, from: key, appSession: appSession, answer: answer)
                    case .status(let status):
                        if status != .ready, status != .loading { board?.forget(key) }
                    }
                }
            }
        }
    }

    deinit {
        worker.cancel()
        let key = key
        Task { @MainActor [board] in board?.forget(key) }
    }

    func stop() {
        worker.cancel()
        board?.forget(key)
    }
}
