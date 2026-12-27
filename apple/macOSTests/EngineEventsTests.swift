// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import XCTest
@testable import KoeCode

/// Events, streams, «load and follow» and the session mirror of the KoeWire client core over the
/// in-memory engine. No socket and no process.
final class EngineEventsTests: XCTestCase {
    // MARK: Helpers

    /// What the fake engine answers to `session.list`, and how often it was asked.
    final class ListScript: @unchecked Sendable {
        private let lock = NSLock()
        private var _sessions: [KoeWire.Session] = []
        private var _seq: Int64 = 0
        private var _calls = 0
        /// Frames delivered right before the list's result (events that cross the call).
        private var _before: [Frame] = []

        func set(_ sessions: [KoeWire.Session], seq: Int64, before: [Frame] = []) {
            lock.withLock {
                _sessions = sessions
                _seq = seq
                _before = before
            }
        }

        var calls: Int { lock.withLock { _calls } }

        func answer(_ rpc: RPC, on transport: EngineTransportDouble?) -> RPCResult? {
            guard rpc.method == RPCMethods.SessionList.name else { return nil }
            let (sessions, seq, before) = lock.withLock { () -> ([KoeWire.Session], Int64, [Frame]) in
                _calls += 1
                return (_sessions, _seq, _before)
            }
            for frame in before { transport?.deliver(frame) }
            return RPCResult(id: rpc.id, RPCMethods.SessionList.self, asOfSeq: seq,
                             result: SessionListResult(sessions: sessions))
        }
    }

    private func connectedClient(_ engine: FakeEngine, list: ListScript? = nil) async throws -> EngineClient {
        if let list {
            engine.rpcResponder = { [unowned engine] rpc in list.answer(rpc, on: engine.current) }
        }
        let client = EngineClient(configuration: engine.configuration())
        let state = await client.connect()
        guard case .connected = state else {
            XCTFail("not connected: \(state)")
            throw TimedOut(what: "connection")
        }
        return client
    }

    static func session(_ id: String, rev: Int64, name: String = "s") -> KoeWire.Session {
        KoeWire.Session(id: id, rev: rev, name: name, kind: .shell, path: "~", fullPath: "/tmp", sortOrder: 0,
                          isOrchestrator: false, status: .running, activity: .idle, activeSubagentIDs: [],
                          holdingPeerMessage: false)
    }

    static func patch(_ id: String, rev: Int64, seq: UInt64, name: String) -> Frame {
        Frame(SessionPatch(sessionID: id, rev: rev, changes: SessionChanges(name: name)), seq: seq)
    }

    static func removed(_ id: String, seq: UInt64) -> Frame {
        Frame(SessionRemoved(sessionID: id), seq: seq)
    }

    static let idA = "6f9619ff-8b86-d011-b42d-00c04fc964ff"
    static let idB = "1b4e28ba-2fa1-11d2-883f-0016d3cca427"

    // MARK: Events

    func testEventsWithJumpsAreDeliveredAndRepeatsDropped() async throws {
        let engine = FakeEngine()
        let client = try await connectedClient(engine)
        let all = StreamProbe(await client.events())
        let removals = StreamProbe(await client.events([.sessionRemoved]))

        let transport = engine.current
        transport?.deliver(Self.removed(Self.idA, seq: 3))
        transport?.deliver(Self.patch(Self.idA, rev: 2, seq: 9, name: "x"))   // a jump: not a loss
        transport?.deliver(Self.removed(Self.idA, seq: 9))                     // repeat of 9
        transport?.deliver(Self.removed(Self.idB, seq: 4))                     // older than 9
        transport?.deliver(Frame(.unknown("future.event", .map([:])), seq: 12)) // unknown type
        transport?.deliver(Self.removed(Self.idB, seq: 40), json: true)

        var seqs: [UInt64] = []
        for _ in 0..<4 {
            guard let event = try await all.next(within: 2, "event") else { break }
            seqs.append(event.seq)
        }
        XCTAssertEqual(seqs, [3, 9, 12, 40])
        let first = try await removals.next(within: 2, "removal")
        let second = try await removals.next(within: 2, "removal")
        XCTAssertEqual(first, EngineEvent(seq: 3, message: .sessionRemoved(SessionRemoved(sessionID: Self.idA))))
        XCTAssertEqual(second?.seq, 40)

        // Nothing else came: the repeats were dropped.
        let state = await client.state
        XCTAssertTrue(state.isConnected, "\(state)")
        transport?.deliver(Self.removed(Self.idA, seq: 41))
        let next = try await all.next(within: 2, "event 41")
        XCTAssertEqual(next?.seq, 41)
        await client.disconnect()
    }

    func testStreamsDeliverTerminalAndVoiceFramesByType() async throws {
        let engine = FakeEngine()
        let client = try await connectedClient(engine)
        let terminal = StreamProbe(await client.streams([.terminalOut, .terminalClosed]))
        let voice = StreamProbe(await client.streams([.voiceHandoff]))
        let events = StreamProbe(await client.events())

        let out = TerminalOut(sessionID: Self.idA, slot: "main", data: Data("hi".utf8))
        engine.current?.deliver(Frame(out))
        engine.current?.deliver(Frame(VoiceHandoff(active: true)))
        engine.current?.deliver(Self.removed(Self.idA, seq: 1))

        let first = try await terminal.next(within: 2, "terminal.out")
        XCTAssertEqual(first, .terminalOut(out))
        let handoff = try await voice.next(within: 2, "voice.handoff")
        XCTAssertEqual(handoff, .voiceHandoff(VoiceHandoff(active: true)))
        let event = try await events.next(within: 2, "event")
        XCTAssertEqual(event?.seq, 1, "a stream frame reached the events")
        await client.disconnect()
    }

    // MARK: Load and follow

    func testLoadAndFollowKeepsOnlyEventsAfterTheListSeq() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        // seq 9 and 11 cross the call (they arrive before its result); 12 comes after.
        list.set([Self.session(Self.idA, rev: 1)], seq: 10,
                 before: [Self.patch(Self.idA, rev: 2, seq: 9, name: "nine"),
                          Self.patch(Self.idA, rev: 3, seq: 11, name: "eleven")])
        let client = try await connectedClient(engine, list: list)

        let snapshot = try await client.loadAndFollow(RPCMethods.SessionList.self, .init(),
                                                      events: [.sessionPatch, .sessionRemoved])
        XCTAssertEqual(snapshot.seq, 10)
        XCTAssertEqual(snapshot.result.sessions.map(\.id), [Self.idA])
        engine.current?.deliver(Frame(SessionUpsert(session: Self.session(Self.idB, rev: 1)), seq: 12)) // not asked for
        engine.current?.deliver(Self.removed(Self.idA, seq: 13))

        let events = StreamProbe(snapshot.events)
        let first = try await events.next(within: 2, "seq 11")
        let second = try await events.next(within: 2, "seq 13")
        XCTAssertEqual(first?.seq, 11)
        XCTAssertEqual(second?.seq, 13)
        await client.disconnect()
    }

    // MARK: Session mirror

    @MainActor
    func testListSequenceDoesNotCoverChatItems() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        let item = ChatItem(id: "reply", sessionID: Self.idA, rev: 1, ts: 1, kind: .assistant,
                            assistant: ChatAssistant(text: "During reload"))
        list.set([Self.session(Self.idA, rev: 1)], seq: 2, before: [Frame(ChatUpsert(item: item), seq: 1)])
        let client = try await connectedClient(engine, list: list)
        var replies: [String] = []
        let mirror = EngineSessionMirror(client: client) { replies.append($0.item.id) }
        defer { mirror.stop() }
        try await waitUntil(3, "the list and the crossing reply") { mirror.isLoaded && replies == ["reply"] }
        await client.disconnect()
    }

    @MainActor
    func testMirrorLoadsAndAppliesOnlyEventsAfterTheListSeq() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        list.set([Self.session(Self.idA, rev: 1, name: "one")], seq: 10,
                 before: [Self.patch(Self.idA, rev: 2, seq: 9, name: "nine"),
                          Self.patch(Self.idA, rev: 3, seq: 11, name: "eleven")])
        let client = try await connectedClient(engine, list: list)
        let mirror = EngineSessionMirror(client: client)

        try await waitUntil(2, "the mirror loads") { mirror.isLoaded && mirror.sessions[Self.idA]?.rev == 3 }
        XCTAssertEqual(mirror.sessions[Self.idA]?.name, "eleven")

        engine.current?.deliver(Self.patch(Self.idA, rev: 4, seq: 12, name: "twelve"))
        try await waitUntil(2, "seq 12") { mirror.sessions[Self.idA]?.rev == 4 }
        XCTAssertEqual(mirror.sessions[Self.idA]?.name, "twelve")
        XCTAssertEqual(list.calls, 1)
        mirror.stop()
        await client.disconnect()
    }

    @MainActor
    func testMirrorIgnoresPatchesWithoutAHigherRev() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        list.set([Self.session(Self.idA, rev: 5, name: "five")], seq: 1)
        let client = try await connectedClient(engine, list: list)
        let mirror = EngineSessionMirror(client: client)
        try await waitUntil(2, "the mirror loads") { mirror.isLoaded }

        engine.current?.deliver(Self.patch(Self.idA, rev: 5, seq: 2, name: "same rev"))
        engine.current?.deliver(Self.patch(Self.idA, rev: 4, seq: 3, name: "older rev"))
        engine.current?.deliver(Self.patch(Self.idA, rev: 6, seq: 4, name: "six"))
        try await waitUntil(2, "rev 6") { mirror.sessions[Self.idA]?.rev == 6 }
        XCTAssertEqual(mirror.sessions[Self.idA]?.name, "six")

        // An older whole session does not replace the copy either; a newer one does.
        engine.current?.deliver(Frame(SessionUpsert(session: Self.session(Self.idA, rev: 3, name: "old")), seq: 5))
        engine.current?.deliver(Frame(SessionUpsert(session: Self.session(Self.idB, rev: 1, name: "b")), seq: 6))
        try await waitUntil(2, "session B") { mirror.sessions[Self.idB] != nil }
        XCTAssertEqual(mirror.sessions[Self.idA]?.name, "six")
        XCTAssertEqual(list.calls, 1)
        mirror.stop()
        await client.disconnect()
    }

    @MainActor
    func testPatchOfAnUnknownSessionReloadsTheList() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        list.set([Self.session(Self.idA, rev: 1)], seq: 1)
        let client = try await connectedClient(engine, list: list)
        let mirror = EngineSessionMirror(client: client)
        try await waitUntil(2, "the mirror loads") { mirror.isLoaded }
        XCTAssertNil(mirror.sessions[Self.idB])

        list.set([Self.session(Self.idA, rev: 1), Self.session(Self.idB, rev: 7, name: "b")], seq: 2)
        engine.current?.deliver(Self.patch(Self.idB, rev: 7, seq: 2, name: "b"))
        try await waitUntil(2, "session B after reloading") { mirror.sessions[Self.idB] != nil }
        XCTAssertEqual(mirror.sessions[Self.idB]?.rev, 7)
        XCTAssertEqual(list.calls, 2)

        engine.current?.deliver(Self.removed(Self.idA, seq: 3))
        try await waitUntil(2, "session A removed") { mirror.sessions[Self.idA] == nil }
        XCTAssertEqual(Array(mirror.sessions.keys), [Self.idB])
        mirror.stop()
        await client.disconnect()
    }

    /// The mirror made before the connection loads once `welcome` comes, and tells its
    /// observers (Observation) when it changes.
    @MainActor
    func testMirrorLoadsOnConnectionAndNotifiesObservers() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        list.set([Self.session(Self.idA, rev: 1)], seq: 1)
        engine.rpcResponder = { [unowned engine] rpc in list.answer(rpc, on: engine.current) }
        let client = EngineClient(configuration: engine.configuration())
        let mirror = EngineSessionMirror(client: client)
        XCTAssertFalse(mirror.isLoaded)
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        try await waitUntil(2, "the mirror loads") { mirror.isLoaded }

        let changed = expectation(description: "observers told")
        withObservationTracking {
            _ = mirror.sessions
        } onChange: {
            changed.fulfill()
        }
        engine.current?.deliver(Self.patch(Self.idA, rev: 2, seq: 2, name: "two"))
        await fulfillment(of: [changed], timeout: 2)
        try await waitUntil(2, "rev 2") { mirror.sessions[Self.idA]?.rev == 2 }
        mirror.stop()
        await client.disconnect()
    }

    // MARK: The store's rules, without a connection

    func testStoreRules() {
        var store = EngineSessionStore()
        let before = EngineEvent(seq: 1, message: .sessionUpsert(SessionUpsert(session: Self.session(Self.idA, rev: 1))))
        XCTAssertEqual(store.apply(before), .unchanged, "applied before any list")

        store.load([Self.session(Self.idA, rev: 2)], seq: 5)
        XCTAssertTrue(store.isLoaded)
        func event(_ frame: Frame) -> EngineEvent { EngineEvent(seq: frame.seq ?? 0, message: frame.message) }
        XCTAssertEqual(store.apply(event(Self.patch(Self.idA, rev: 3, seq: 5, name: "at the list seq"))), .unchanged)
        XCTAssertEqual(store.apply(event(Self.patch(Self.idA, rev: 2, seq: 6, name: "same rev"))), .unchanged)
        XCTAssertEqual(store.apply(event(Self.patch(Self.idA, rev: 3, seq: 7, name: "three"))), .changed)
        XCTAssertEqual(store.sessions[Self.idA]?.name, "three")
        XCTAssertEqual(store.apply(event(Self.patch(Self.idB, rev: 1, seq: 8, name: "unknown"))), .needsReload)
        XCTAssertEqual(store.apply(event(Self.removed(Self.idB, seq: 9))), .unchanged)
        XCTAssertEqual(store.apply(event(Self.removed(Self.idA, seq: 10))), .changed)
        XCTAssertTrue(store.sessions.isEmpty)
    }
}
