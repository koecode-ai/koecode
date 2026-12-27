// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The prompts on their way to the engine, as the desktop and Android keep them.

import Foundation
import KoeWire

/// The prompts that have not reached the engine yet. One written while its engine is not
/// connected shows in its chat at once, marked «En cola» (`MessageStatus.queued`), and goes out
/// when the engine is back. One whose `session.send` ends without the engine's answer because
/// the connection went (it dropped before the device noticed) comes back here, «En cola» again,
/// and goes out with the same `message_id` on the next connection: `session.send` is idempotent
/// by `message_id`, so a prompt the engine had already taken is not taken twice.
///
/// One that waits longer than `timeToLive` since it was written is given up and marked «No
/// enviado» (`MessageStatus.failed`) at that moment, as the desktop's and Android's outboxes do:
/// a prompt that arrives long after it was written could act on a conversation that moved on.
/// So is one the engine refuses. `onGiveUp` tells the owner, whose session then waits for no
/// turn of it.
///
/// The outbox keeps the order, decides what a failed delivery means (`deliveryFailed`) and
/// marks what it gives up; its owner (`HostSessionFeed` for a remote engine, `MacOSServices`
/// for the Mac's own) sends what is due.
@MainActor
final class PromptOutbox {
    struct Entry: Equatable {
        let sessionId: UUID
        /// The chat row's id, and the `message_id` the prompt goes out with.
        let messageId: String
        let text: String
        let isVoice: Bool
        /// Prepared attachments, kept in order across reconnects.
        var images: [PromptImage] = []
        /// When it was written: its time to live counts from here, however many times it goes
        /// out.
        let queuedAt: Date
        /// A transport retry continues the same user turn.
        var announced = false
    }

    /// As long as the desktop's and Android's outboxes keep a prompt.
    static let timeToLive: TimeInterval = 120

    /// Where the prompts are marked «En cola» and «No enviado».
    weak var appState: AppState?
    /// A prompt was given up: it will never reach the engine.
    var onGiveUp: ((Entry) -> Void)?

    private(set) var entries: [Entry] = []
    private let now: () -> Date
    private var expiry: Task<Void, Never>?

    init(now: @escaping () -> Date = Date.init) {
        self.now = now
    }

    var isEmpty: Bool { entries.isEmpty }

    /// A prompt written now, not queued yet.
    func entry(_ text: String, messageId: String, sessionId: UUID, isVoice: Bool,
               images: [PromptImage] = []) -> Entry {
        Entry(sessionId: sessionId, messageId: messageId, text: text, isVoice: isVoice, images: images,
              queuedAt: now())
    }

    func add(_ text: String, messageId: String, sessionId: UUID, isVoice: Bool) {
        add(entry(text, messageId: messageId, sessionId: sessionId, isVoice: isVoice))
    }

    /// Queues `entry` in the order prompts were written; one already out of time is given up.
    func add(_ entry: Entry) {
        guard !entries.contains(where: { $0.messageId == entry.messageId }) else { return }
        guard isInTime(entry) else {
            giveUp([entry])
            return
        }
        let index = entries.firstIndex { $0.queuedAt > entry.queuedAt } ?? entries.endIndex
        entries.insert(entry, at: index)
        scheduleExpiry()
    }

    /// What a delivery that ended with `error` means, as the desktop's and Android's outboxes
    /// read it: the engine's refusal is final, a dropped connection waits for the next one, and
    /// a call left without an answer on a connection still up goes again.
    enum Retry: Equatable {
        /// The connection went (or never was): the next connection sends it.
        case nextConnection
        /// No answer in time on a connection that may still be up: send it again on it.
        case sameConnection
        /// The engine refused it, or it cannot go as it is: resending would not help.
        case never
    }

    nonisolated static func retry(after error: Error) -> Retry {
        switch error as? EngineRPCError {
        case .connectionLost?, .notConnected?, .notAuthenticated?: return .nextConnection
        case .timedOut?: return .sameConnection
        default: return .never
        }
    }

    /// A delivery of `entry` ended with `error`: gives it up, or queues it again («En cola»).
    /// Returns whether to send it again now: `connected` says the engine is connected, and
    /// `newerConnection` that the connection is not the one it went out on.
    func deliveryFailed(_ entry: Entry, error: Error, connected: Bool, newerConnection: Bool) -> Bool {
        let retry = Self.retry(after: error)
        guard retry != .never, isInTime(entry) else {
            giveUp([entry])
            return false
        }
        if connected && (retry == .sameConnection || newerConnection) { return true }
        appState?.updateMessageStatus(messageId: entry.messageId, for: entry.sessionId, status: .queued)
        add(entry)
        return false
    }

    /// Leave other sessions and later prompts under the normal expiry timer.
    func takeNext(in session: UUID) -> Entry? {
        takeExpired()
        guard let index = entries.firstIndex(where: { $0.sessionId == session }) else { return nil }
        return entries.remove(at: index)
    }

    /// Takes every entry out, in the order they were written: those still in time are returned
    /// to go out now, the others are given up.
    @discardableResult
    func takeAll() -> (due: [Entry], expired: [Entry]) {
        let taken = entries
        entries = []
        let expired = taken.filter { !isInTime($0) }
        giveUp(expired)
        return (taken.filter(isInTime), expired)
    }

    /// Gives up the entries whose time ran out.
    @discardableResult
    func takeExpired() -> [Entry] {
        let expired = entries.filter { !isInTime($0) }
        entries.removeAll { !isInTime($0) }
        giveUp(expired)
        return expired
    }

    /// The engine is gone for good (its connection closed): nothing waiting will go out.
    func giveUpAll() {
        let all = entries
        entries = []
        giveUp(all)
    }

    private func giveUp(_ given: [Entry]) {
        for entry in given {
            appState?.updateMessageStatus(messageId: entry.messageId, for: entry.sessionId, status: .failed)
            onGiveUp?(entry)
        }
        if entries.isEmpty {
            expiry?.cancel()
            expiry = nil
        }
    }

    /// Wakes when the oldest entry's time runs out, so it is marked then and not later.
    private func scheduleExpiry() {
        guard expiry == nil, let oldest = entries.first else { return }
        let wait = max(0.1, Self.timeToLive - now().timeIntervalSince(oldest.queuedAt))
        expiry = Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(wait))
            guard !Task.isCancelled, let self else { return }
            self.expiry = nil
            self.takeExpired()
            self.scheduleExpiry()
        }
    }

    private func isInTime(_ entry: Entry) -> Bool {
        now().timeIntervalSince(entry.queuedAt) < Self.timeToLive
    }
}
