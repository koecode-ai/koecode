// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The messages waiting for a session: the store that a `session.queue` read
// fills and each `session.queue_changed` replaces, and what the chat's line and list say.

import Testing
import Foundation
import KoeWire
@testable import KoeCode

@Suite("Session queue")
struct SessionQueueTests {

    private static let sessionId = UUID()
    private static let wireId = sessionId.uuidString.lowercased()

    private static func entry(_ id: String, sender: QueueSender, kind: QueueEntryKind = .session,
                              waiting: QueueWaiting = .behind, excerpt: String = "excerpt") -> QueueEntry {
        QueueEntry(id: id, sender: sender, kind: kind, queuedAt: 1_764_000_000_000,
                   excerpt: excerpt, waiting: waiting)
    }

    private static let lighthouse = QueueSender(kind: .session, sessionID: UUID().uuidString.lowercased(),
                                              name: "lighthouse api")

    /// orbit docs' queue: four messages of one session, the first waiting for the user's answer.
    private static let orbit: [QueueEntry] = (1...4).map {
        entry("e\($0)", sender: lighthouse, waiting: $0 == 1 ? .user : .behind)
    }

    @Test("orbit docs' queue goes 4 → 0 through its change events alone, and the line goes away")
    func orbitReplay() {
        var store = SessionQueueStore(sessionId: Self.sessionId)
        let token = store.beginRead()
        let read = store.finishRead(Self.orbit, token: token)
        #expect(read)

        var summary = SessionQueueSummary(entries: store.entries, queuedMessages: 4)
        #expect(summary.count == 4)
        #expect(summary.line == L10n.queueLine(count: 4, senders: "lighthouse api"))
        #expect(summary.entries.map(\.id) == ["e1", "e2", "e3", "e4"])
        #expect(summary.entries.map(\.sender) == Array(repeating: "lighthouse api", count: 4))
        #expect(summary.entries[0].waitsFor == L10n.queueWaitsUser)
        #expect(summary.entries.dropFirst().allSatisfy { $0.waitsFor == nil })

        // Each delivery: the engine sends the whole queue again, with the next one first.
        var counts = [summary.count]
        for delivered in 1...4 {
            let rest = Array(Self.orbit.dropFirst(delivered)).enumerated().map { index, entry in
                var next = entry
                next.waiting = index == 0 ? .turnEnd : .behind
                return next
            }
            let applied = store.apply(SessionQueueChanged(sessionID: Self.wireId, entries: rest))
            #expect(applied)
            summary = SessionQueueSummary(entries: store.entries, queuedMessages: 4 - delivered)
            counts.append(summary.count)
            if delivered < 4 { #expect(summary.entries.first?.waitsFor == L10n.queueWaitsTurnEnd) }
        }
        #expect(counts == [4, 3, 2, 1, 0])
        #expect(summary.line == nil)
        #expect(summary.entries.isEmpty)
    }

    @Test("A read that started before a change event is dropped; another session's event is ignored")
    func staleReadAndOtherSession() {
        var store = SessionQueueStore(sessionId: Self.sessionId)
        let token = store.beginRead()
        store.apply(SessionQueueChanged(sessionID: Self.wireId, entries: [Self.orbit[3]]))
        let staleRead = store.finishRead(Self.orbit, token: token)
        #expect(!staleRead)
        #expect(store.entries.map(\.id) == ["e4"])

        let other = store.apply(SessionQueueChanged(sessionID: UUID().uuidString.lowercased(), entries: []))
        #expect(!other)
        #expect(store.entries.map(\.id) == ["e4"])
    }

    @Test("An aliased session is read and followed by the engine's id, not the app's")
    func aliasedSession() throws {
        let engineSession = UUID()
        let wire = engineSession.uuidString.lowercased()
        let local = try #require(EngineSessionAliases.shared.claim(wire, engine: UUID(), heldByOther: { _ in true }))
        #expect(local != engineSession)

        var store = SessionQueueStore(sessionId: local)
        #expect(store.readParams.sessionID == wire)

        let byLocalId = store.apply(SessionQueueChanged(sessionID: local.uuidString.lowercased(), entries: []))
        #expect(!byLocalId)
        let applied = store.apply(SessionQueueChanged(sessionID: wire, entries: [Self.orbit[0]]))
        #expect(applied)
        #expect(store.entries.map(\.id) == ["e1"])
        #expect(store.isLoaded)

        // A session with no alias goes out with its own id.
        #expect(SessionQueueStore(sessionId: Self.sessionId).readParams.sessionID == Self.wireId)
    }

    @Test("The line names at most two distinct senders in delivery order, then an ellipsis; one entry is singular")
    func lineSenders() {
        let billing = QueueSender(kind: .session, sessionID: UUID().uuidString.lowercased(), name: "Billing")
        let koe = QueueSender(kind: .koe, sessionID: UUID().uuidString.lowercased(), name: "Koe")
        let engine = QueueSender(kind: .engine)
        let three = SessionQueueSummary(entries: [
            Self.entry("a", sender: billing, waiting: .user),
            Self.entry("b", sender: billing),
            Self.entry("c", sender: koe, kind: .koe),
            Self.entry("d", sender: engine, kind: .notice),
        ])
        #expect(three.line == L10n.queueLine(count: 4, senders: "Billing, \(L10n.orchestratorSessionName)…"))

        let two = SessionQueueSummary(entries: [Self.entry("a", sender: billing), Self.entry("c", sender: koe, kind: .koe)])
        #expect(two.line == L10n.queueLine(count: 2, senders: "Billing, \(L10n.orchestratorSessionName)"))

        let one = SessionQueueSummary(entries: [Self.entry("a", sender: billing, waiting: .user)])
        #expect(one.line == L10n.queueLineOne(senders: "Billing"))
        #expect(SessionQueueSummary(entries: []).line == nil)
        #expect(SessionQueueSummary(entries: [], queuedMessages: 3).line == nil)
    }

    @Test("Senders per kind, the excerpt as given, unknown values")
    func entries() {
        let koe = QueueSender(kind: .koe, sessionID: UUID().uuidString.lowercased(), name: "Koe")
        let clipped = "deploy the beta to production, not to the community insta…"
        let summary = SessionQueueSummary(entries: [
            Self.entry("koe", sender: koe, kind: .koe, waiting: .user),
            Self.entry("notice", sender: QueueSender(kind: .engine), kind: .notice),
            Self.entry("user", sender: QueueSender(kind: .user), kind: .user),
            Self.entry("clipped", sender: koe, kind: .koe, excerpt: clipped),
            Self.entry("unknown", sender: QueueSender(kind: .unknown("robot"), name: "Robot"),
                       kind: .unknown("future"), excerpt: "new kind"),
            Self.entry("unnamed", sender: QueueSender(kind: .session)),
        ])
        #expect(summary.entries.map(\.sender) == [
            L10n.orchestratorSessionName, L10n.appName, L10n.queueSenderUser, L10n.orchestratorSessionName,
            "Robot", L10n.queueSenderSession,
        ])
        #expect(summary.entries[3].excerpt == clipped)
        #expect(summary.entries[4].excerpt == "new kind")
        #expect(summary.entries[0].queuedAt == Date(timeIntervalSince1970: 1_764_000_000))
    }

    @Test("Each waits-for value has its own phrase; an unknown one has none",
          arguments: [
            (QueueWaiting.user, L10n.queueWaitsUser),
            (.turnEnd, L10n.queueWaitsTurnEnd),
            (.safePoint, L10n.queueWaitsSafePoint),
            (.userTyping, L10n.queueWaitsUserTyping),
            (.starting, L10n.queueWaitsStarting),
            (.behind, L10n.queueWaitsBehind),
            (.held, L10n.queueWaitsHeld),
            (.unknown("later"), nil),
          ] as [(QueueWaiting, String?)])
    func waitsFor(waiting: QueueWaiting, phrase: String?) {
        #expect(SessionQueueSummary.waitsFor(waiting) == phrase)
        let summary = SessionQueueSummary(entries: [Self.entry("a", sender: Self.lighthouse, waiting: waiting)])
        #expect(summary.entries[0].waitsFor == phrase)
    }

    @Test("Every phrase is its own, and none is empty")
    func phrasesDistinct() {
        let phrases = QueueWaiting.knownCases.compactMap(SessionQueueSummary.waitsFor)
        #expect(phrases.count == QueueWaiting.knownCases.count)
        #expect(Set(phrases).count == phrases.count)
        #expect(phrases.allSatisfy { !$0.isEmpty && !$0.hasPrefix("queue_") })
    }

    @Test("Past the 50 entries the queue carries, the session's count is the one shown")
    func countPastCap() {
        let entries = (1...50).map { Self.entry("e\($0)", sender: Self.lighthouse) }
        #expect(SessionQueueSummary(entries: entries, queuedMessages: 62).count == 62)
        #expect(SessionQueueSummary(entries: entries, queuedMessages: 3).count == 50)
    }
}
