// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

// The messages waiting for the session on screen: read with `session.queue`
// when the chat opens and after each reconnection, then followed through
// `session.queue_changed`, which carries the whole queue. Only the shown session's queue is
// kept: the follower lives with the chat and ends with it.

/// The queue of one session, with no I/O. A read that started before a change event answers
/// with an older queue than the event's, so it is dropped.
nonisolated struct SessionQueueStore: Sendable, Equatable {
    let sessionId: UUID
    private(set) var entries: [QueueEntry] = []
    /// A read or an event has given the queue at least once.
    private(set) var isLoaded = false
    private var changeCount = 0

    init(sessionId: UUID) {
        self.sessionId = sessionId
    }

    /// Marks the start of a `session.queue` read; pass the token to `finishRead`.
    func beginRead() -> Int { changeCount }

    /// The read's answer, unless a change event came in while it was on its way.
    @discardableResult
    mutating func finishRead(_ entries: [QueueEntry], token: Int) -> Bool {
        guard token == changeCount else { return false }
        self.entries = entries
        isLoaded = true
        return true
    }

    /// The engine's id of the session: an aliased session (a remote engine's on the Mac, a
    /// duplicated id on iOS) has a local id the engine does not know.
    var wireId: String { EngineID.wire(sessionId) }

    /// The `session.queue` read of this session.
    var readParams: SessionQueueParams { SessionQueueParams(sessionID: wireId) }

    /// A `session.queue_changed`: replaces the copy when it is this session's.
    @discardableResult
    mutating func apply(_ changed: SessionQueueChanged) -> Bool {
        guard UUID(uuidString: changed.sessionID) == UUID(uuidString: wireId) else { return false }
        changeCount += 1
        entries = changed.entries
        isLoaded = true
        return true
    }
}

/// Follows the queue of the session a chat shows, for that chat's lifetime (`follow` runs
/// until its task is cancelled).
@MainActor @Observable
final class SessionQueueFollower {
    private(set) var store: SessionQueueStore?

    init() {}

    var entries: [QueueEntry] { store?.entries ?? [] }

    /// Reads and follows `sessionId`'s queue on `engine` until cancelled.
    func follow(sessionId: UUID, engine: EngineClientProvider) async {
        store = SessionQueueStore(sessionId: sessionId)
        defer { if store?.sessionId == sessionId { store = nil } }
        guard let client = try? await engine() else { return }
        let events = await client.events([.sessionQueueChanged])
        let eventsTask = Task { [weak self] in
            for await event in events {
                guard case .sessionQueueChanged(let changed) = event.message else { continue }
                self?.store?.apply(changed)
            }
        }
        defer { eventsTask.cancel() }
        for await event in await client.lifecycle() {
            if Task.isCancelled { return }
            switch event {
            case .connected(let info) where info.authenticated:
                await read(sessionId: sessionId, client: client)
            case .reloadNeeded:
                await read(sessionId: sessionId, client: client)
            case .connected, .disconnected:
                break
            }
        }
    }

    private func read(sessionId: UUID, client: EngineClient) async {
        guard let token = store?.beginRead(), let params = store?.readParams else { return }
        do {
            let result = try await client.call(RPCMethods.SessionQueue.self, params, timeout: engineRequestTimeout)
            guard store?.sessionId == sessionId else { return }
            store?.finishRead(result.entries, token: token)
        } catch {
            Logger.iOSServices.info("session.queue failed: \(String(describing: error), privacy: .public)")
        }
    }
}

// MARK: - What the chat shows

/// The waiting messages as the chat shows them: the compact line and its entries.
nonisolated struct SessionQueueSummary: Sendable, Equatable {
    nonisolated struct Entry: Sendable, Equatable, Identifiable {
        let id: String
        let sender: String
        let queuedAt: Date
        /// The excerpt as the engine gave it (clipped by the engine, never asked for in full).
        let excerpt: String
        /// What the first entry waits for; nil for the others and for a value this app does not know.
        let waitsFor: String?
    }

    /// How many shown on the line.
    let count: Int
    /// «4 messages waiting: from lighthouse api»; nil when nothing waits.
    let line: String?
    let entries: [Entry]

    /// At most this many distinct senders on the line, then an ellipsis.
    static let lineSenders = 2

    /// `queuedMessages` is the session's count; the queue the engine sends stops at 50
    /// entries, so past that the session's count is the larger one.
    init(entries: [QueueEntry], queuedMessages: Int = 0) {
        let count = entries.isEmpty ? 0 : max(entries.count, queuedMessages)
        self.count = count
        self.entries = entries.enumerated().map { index, entry in
            Entry(id: entry.id,
                  sender: Self.sender(of: entry.sender),
                  queuedAt: Self.date(entry.queuedAt),
                  excerpt: entry.excerpt,
                  waitsFor: index == 0 ? Self.waitsFor(entry.waiting) : nil)
        }
        guard count > 0 else {
            line = nil
            return
        }
        var senders: [String] = []
        for entry in self.entries where !senders.contains(entry.sender) {
            senders.append(entry.sender)
        }
        var named = senders.prefix(Self.lineSenders).joined(separator: ", ")
        if senders.count > Self.lineSenders { named += "…" }
        line = count == 1 ? L10n.queueLineOne(senders: named) : L10n.queueLine(count: count, senders: named)
    }

    static func sender(of sender: QueueSender) -> String {
        switch sender.kind {
        case .session: return sender.name.flatMap { $0.isEmpty ? nil : $0 } ?? L10n.queueSenderSession
        case .koe: return L10n.orchestratorSessionName
        case .engine: return L10n.appName
        case .user: return L10n.queueSenderUser
        case .unknown: return sender.name.flatMap { $0.isEmpty ? nil : $0 } ?? L10n.appName
        }
    }

    static func waitsFor(_ waiting: QueueWaiting) -> String? {
        switch waiting {
        case .user: return L10n.queueWaitsUser
        case .turnEnd: return L10n.queueWaitsTurnEnd
        case .safePoint: return L10n.queueWaitsSafePoint
        case .userTyping: return L10n.queueWaitsUserTyping
        case .starting: return L10n.queueWaitsStarting
        case .behind: return L10n.queueWaitsBehind
        case .held: return L10n.queueWaitsHeld
        case .unknown: return nil
        }
    }

    private static func date(_ unixMs: Int64) -> Date {
        Date(timeIntervalSince1970: TimeInterval(unixMs) / 1000)
    }
}

