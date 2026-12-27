// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
import os
@testable import KoeCode

/// Keep-alive, reconnection and resync of the KoeWire client core over the in-memory engine.
/// No socket and no process: every timing is milliseconds.
final class EngineReconnectTests: XCTestCase {
    private typealias ListScript = EngineEventsTests.ListScript

    private func client(_ engine: FakeEngine, initialDelay: Duration = .milliseconds(20),
                        maxDelay: Duration = .milliseconds(20),
                        adjust: @escaping (inout EngineClientConfiguration.Timing) -> Void = { _ in }) -> EngineClient {
        EngineClient(configuration: engine.configuration { timing in
            timing.reconnectInitialDelay = initialDelay
            timing.reconnectMaxDelay = maxDelay
            adjust(&timing)
        })
    }

    private func connect(_ client: EngineClient) async throws {
        let state = await client.connect()
        guard case .connected = state else {
            XCTFail("not connected: \(state)")
            throw TimedOut(what: "connection")
        }
    }

    /// Polls the client's state until `condition` holds.
    private func waitForState(_ client: EngineClient, within seconds: Double = 2, _ what: String,
                              _ condition: @escaping @Sendable (EngineConnectionState) -> Bool) async throws {
        try await within(seconds, what) {
            while !condition(await client.state) { try await Task.sleep(for: .milliseconds(1)) }
        }
    }

    private func waitForTransports(_ engine: FakeEngine, _ count: Int, within seconds: Double = 2) async throws {
        try await within(seconds, "\(count) connections") {
            while engine.transports.count < count { try await Task.sleep(for: .milliseconds(1)) }
        }
    }

    /// Waits until the connection number `count` is up.
    private func waitForReconnection(_ client: EngineClient, _ engine: FakeEngine, count: Int) async throws {
        try await waitForTransports(engine, count)
        try await waitForState(client, "connection \(count) up") { state in
            state.isConnected
        }
        XCTAssertEqual(engine.transports.count, count)
    }

    private func sentTypes(_ transport: EngineTransportDouble?) -> [String] {
        (transport?.sentFrames ?? []).map(\.type)
    }

    // MARK: Keep-alive

    func testConnectionNoticesFollowTheLinkOnceAndOmitPeerText() async throws {
        let engine = FakeEngine()
        let lines = OSAllocatedUnfairLock(initialState: [String]())
        let trace = EngineConnectionTrace { line in lines.withLock { $0.append(line) } }
        var config = engine.configuration { $0.reconnectInitialDelay = .milliseconds(20) }
        config.trace = trace
        let client = EngineClient(configuration: config)
        try await connect(client)
        await client.connectIfNeeded()
        await client.networkChanged()
        try await waitForReconnection(client, engine, count: 2)
        trace.setForeground(false)
        engine.current?.deliver(Frame(Close(code: .slowConsumer, message: "private peer detail")))
        try await waitForReconnection(client, engine, count: 3)
        await client.disconnect(cause: .background)
        await client.disconnect()
        trace.setForeground(true)
        await client.connectIfNeeded(request: .foreground)
        try await waitForReconnection(client, engine, count: 4)
        await client.disconnect()
        let records = lines.withLock { $0 }
        XCTAssertEqual(records.count, 8)
        guard records.count == 8 else { return }
        let expected = ["open request=connect", "end cause=networkChanged", "open request=networkChanged",
                        "end cause=slowConsumer", "open request=retry", "end cause=background",
                        "open request=foreground", "end cause=user"]
        for (index, record) in records.enumerated() {
            XCTAssertTrue(record.hasPrefix("KoeLink " + expected[index]), record)
            XCTAssertTrue(record.contains(" route=direct duration_ms="))
            XCTAssertTrue(record.hasSuffix((3...5).contains(index) ? "foreground=false" : "foreground=true"))
            XCTAssertFalse(record.contains("private"))
        }
        XCTAssertEqual(EngineConnectionTrace.Cause.from(.disconnected(.keepAliveTimedOut)), .noPong)
        XCTAssertEqual(EngineConnectionTrace.Cause.from(.disconnected(.handshakeTimedOut)), .handshakeTimeout)
    }

    func testIncomingTrafficKeepsAConnectionAliveWhilePongWaits() async throws {
        let engine = FakeEngine()
        engine.answersPings = false
        let client = client(engine, initialDelay: .seconds(2), maxDelay: .seconds(2)) { timing in
            timing.pingInterval = .milliseconds(30)
            timing.pingTimeout = .milliseconds(200)
        }
        try await connect(client)
        let first = try XCTUnwrap(engine.current)
        try await within(2, "outstanding ping") {
            while first.pingCount == 0 { try await Task.sleep(for: .milliseconds(2)) }
        }
        let output = Frame(TerminalOut(sessionID: UUID().uuidString.lowercased(), slot: "agent", data: Data([65])))
        for _ in 0..<25 {
            first.deliver(output)
            try await Task.sleep(for: .milliseconds(20))
        }
        let state = await client.state
        XCTAssertTrue(state.isConnected, "lost a live stream: \(state)")
        XCTAssertEqual(first.closeCalls, 0)
        // The outstanding ping still detects a peer that stops mid-transfer.
        let last = try XCTUnwrap(first.lastReceived)
        try await waitForState(client, "silent after traffic") { $0 == .disconnected(.keepAliveTimedOut) }
        XCTAssertLessThan(last.duration(to: .now), .milliseconds(350))
        await client.disconnect()
    }

    func testKeepAliveTakesASilentConnectionForLostAndReconnects() async throws {
        let engine = FakeEngine()
        let client = client(engine, initialDelay: .milliseconds(50), maxDelay: .milliseconds(50)) { timing in
            timing.pingInterval = .milliseconds(30)
            timing.pingTimeout = .milliseconds(80)
        }
        try await connect(client)
        let first = engine.current

        // Pongs that come keep the connection up.
        try await within(2, "three pings") {
            while (first?.pingCount ?? 0) < 3 { try await Task.sleep(for: .milliseconds(2)) }
        }
        let stillUp = await client.state
        XCTAssertTrue(stillUp.isConnected)
        XCTAssertEqual(engine.transports.count, 1)

        let lifecycle = StreamProbe(await client.lifecycle())
        engine.answersPings = false
        let began = Date()
        try await waitForState(client, "keep-alive timeout") { $0 == .disconnected(.keepAliveTimedOut) }
        // One interval plus one timeout, with room for a loaded machine.
        XCTAssertLessThan(Date().timeIntervalSince(began), 1)
        XCTAssertEqual(first?.closeCalls, 1, "the dead transport was not closed")

        engine.answersPings = true
        try await waitForReconnection(client, engine, count: 2)
        let connected = try await lifecycle.next(within: 1, "connected")
        let disconnected = try await lifecycle.next(within: 1, "disconnected")
        let reconnected = try await lifecycle.next(within: 1, "connected again")
        if case .connected = connected {} else { XCTFail("\(String(describing: connected))") }
        XCTAssertEqual(disconnected, .disconnected(.disconnected(.keepAliveTimedOut)))
        if case .connected = reconnected {} else { XCTFail("\(String(describing: reconnected))") }
        await client.disconnect()
    }

    // MARK: Which ends reconnect

    func testCloseWithProtocolIncompatibleOrRevokedDoesNotReconnect() async throws {
        for code in [CloseCode.protocolIncompatible, .revoked] {
            let engine = FakeEngine()
            let client = client(engine)
            try await connect(client)
            engine.current?.deliver(Frame(Close(code: code, message: "bye")))
            try await waitForState(client, "closed with \(code)") { $0 == .closed(code: code, message: "bye") }
            try await Task.sleep(for: .milliseconds(200))
            XCTAssertEqual(engine.transports.count, 1, "\(code) reconnected")
            let state = await client.state
            XCTAssertEqual(state, .closed(code: code, message: "bye"))
        }
    }

    func testNoCommonProtocolLineDoesNotReconnect() async throws {
        let engine = FakeEngine()
        let client = EngineClient(configuration: engine.configuration(protocolRange: EngineProtocolRange(min: 6, max: 6)) { timing in
            timing.reconnectInitialDelay = .milliseconds(20)
            timing.reconnectMaxDelay = .milliseconds(20)
        })
        let state = await client.connect()
        guard case .incompatible = state else { return XCTFail("\(state)") }
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(engine.transports.count, 1)
    }

    func testSlowConsumerAndDropsReconnect() async throws {
        let engine = FakeEngine()
        let client = client(engine)
        try await connect(client)

        engine.current?.deliver(Frame(Close(code: .slowConsumer, message: "too slow")))
        try await waitForReconnection(client, engine, count: 2)

        engine.current?.cut()
        try await waitForReconnection(client, engine, count: 3)

        engine.current?.closeByPeer(code: 1001)
        try await waitForReconnection(client, engine, count: 4)
        await client.disconnect()
    }

    func testReconnectionWaitsGrowUpToTheCapAndStartAgainAfterAConnection() async throws {
        let engine = FakeEngine()
        let initial = 30.0, cap = 240.0
        let client = client(engine, initialDelay: .milliseconds(Int(initial)), maxDelay: .milliseconds(Int(cap)))
        try await connect(client)

        engine.openError = .connectionFailed(posixCode: ECONNREFUSED, description: "refused")
        let cutAt = Date()
        engine.current?.cut()
        try await waitForTransports(engine, 1 + 5, within: 5)
        let times = [cutAt] + engine.transports.dropFirst().prefix(5).map(\.createdAt)
        let waits = zip(times.dropFirst(), times).map { $0.timeIntervalSince($1) * 1000 }
        // 30, 60, 120, 240, 240 ms (sleep only overshoots).
        XCTAssertGreaterThanOrEqual(waits[0], initial * 0.9, "\(waits)")
        XCTAssertGreaterThan(waits[1], waits[0] * 1.4, "\(waits)")
        XCTAssertGreaterThan(waits[2], waits[1] * 1.4, "\(waits)")
        XCTAssertGreaterThanOrEqual(waits[4], cap * 0.9, "\(waits)")
        XCTAssertLessThan(waits[4], cap * 2, "the wait passed its cap: \(waits)")
        let failing = await client.state
        XCTAssertEqual(failing, .disconnected(.transport(.connectionFailed(posixCode: ECONNREFUSED, description: "refused"))))

        // The engine is back: the next attempt connects, and a later drop starts from the
        // first wait again.
        engine.openError = nil
        let before = engine.transports.count
        try await waitForReconnection(client, engine, count: before + 1)
        let secondCut = Date()
        engine.current?.cut()
        try await waitForReconnection(client, engine, count: before + 2)
        let wait = (engine.current?.createdAt ?? .distantFuture).timeIntervalSince(secondCut) * 1000
        XCTAssertLessThan(wait, cap * 0.75, "the back-off did not start again")
        await client.disconnect()
    }

    /// With the double: an engine that is not there yet is retried until it is.
    func testOpenFailureKeepsRetryingUntilTheEngineIsThere() async throws {
        let engine = FakeEngine()
        let failure = EngineTransportError.connectionFailed(posixCode: ENOENT, description: "no socket")
        engine.openError = failure
        let client = client(engine)
        let first = await client.connect()
        XCTAssertEqual(first, .disconnected(.transport(failure)))
        try await waitForTransports(engine, 3)
        engine.openError = nil
        try await waitForState(client, "connected once the engine is there") { $0.isConnected }
        await client.disconnect()
    }

    // MARK: In-flight calls are not resent after an automatic reconnection

    func testInFlightCallsFailAndAreNotResentAfterReconnecting() async throws {
        let engine = FakeEngine()
        let client = client(engine)
        try await connect(client)
        let transport = engine.current
        let calls = (0..<2).map { _ in
            Task { try await client.call(RPCMethods.EnginePing.self, .init(), timeout: .seconds(30)) }
        }
        try await within(2, "two rpcs") {
            while (transport?.sentFrames.filter { $0.type == "rpc" }.count ?? 0) < 2 {
                try await Task.sleep(for: .milliseconds(1))
            }
        }
        transport?.cut()
        for call in calls {
            do {
                _ = try await call.value
                XCTFail("a call survived the drop")
            } catch let error as EngineRPCError {
                XCTAssertEqual(error, .connectionLost)
            }
        }
        try await waitForReconnection(client, engine, count: 2)
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(sentTypes(engine.current), ["hello", "resync"], "a call was resent")
        await client.disconnect()
    }

    func testGraceReturnWakesOnlyPendingRetries() async throws {
        let engine = FakeEngine()
        // The scheduled retry cannot account for a connection during this test.
        let client = client(engine, initialDelay: .seconds(60), maxDelay: .seconds(60))
        try await connect(client)
        engine.rpcResponder = { RPCResult(id: $0.id, RPCMethods.ChatWatch.self, result: .init()) }
        try await client.watchChats(ChatWatch(sessionIDs: ["s1"]))
        let first = try XCTUnwrap(engine.current)
        let before = first.sentFrames
        await client.wake()
        XCTAssertTrue(engine.current === first)
        XCTAssertEqual(first.closeCalls, 0)
        XCTAssertEqual(first.sentFrames, before)

        first.cut()
        try await waitForState(client, "dropped during grace") { !$0.isConnected }
        await client.wake()
        try await waitForReconnection(client, engine, count: 2)

        await client.disconnect()
        await client.wake()
        let state = await client.state
        XCTAssertEqual(state, .disconnected(nil))
        XCTAssertEqual(engine.transports.count, 2)
    }

    // MARK: Disconnecting stops reconnecting

    func testDisconnectStopsReconnectingUntilConnectIsCalledAgain() async throws {
        let engine = FakeEngine()
        let client = client(engine, initialDelay: .milliseconds(200), maxDelay: .milliseconds(200))
        try await connect(client)

        // A disconnection while a reconnection is waiting cancels it.
        engine.current?.cut()
        try await waitForState(client, "dropped") { !$0.isConnected }
        await client.disconnect()
        let afterCut = await client.state
        XCTAssertEqual(afterCut, .disconnected(nil))
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(engine.transports.count, 1, "it reconnected after disconnect()")

        // Asked again: it connects, and keeps the connection up again.
        try await connect(client)
        XCTAssertEqual(engine.transports.count, 2)
        engine.current?.cut()
        try await waitForReconnection(client, engine, count: 3)

        // A plain disconnection of a live connection does not come back either.
        await client.disconnect()
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(engine.transports.count, 3)
        let final = await client.state
        XCTAssertEqual(final, .disconnected(nil))
    }

    // MARK: connectIfNeeded, the lifecycle's entry

    /// After a requested disconnection (the app went to the background) the lifecycle's
    /// `connectIfNeeded()` connects again; while up or opening it opens nothing more.
    func testConnectIfNeededConnectsAfterADisconnectionAndNothingMoreWhileUp() async throws {
        let engine = FakeEngine()
        let client = client(engine)
        try await connect(client)
        await client.disconnect()

        await client.connectIfNeeded()
        let begun = await client.state
        XCTAssertEqual(begun, .connecting, "the attempt begins in the same step")
        await client.connectIfNeeded()
        try await waitForState(client, "connected again") { $0.isConnected }
        await client.connectIfNeeded()
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(engine.transports.count, 2, "a connection up or opening was opened again")
    }

    /// A disconnection right after `connectIfNeeded()` (back to the background at once) finds the
    /// attempt it began and ends it: nothing comes back by itself.
    func testDisconnectRightAfterConnectIfNeededEndsTheAttempt() async throws {
        let engine = FakeEngine()
        let client = client(engine)
        await client.connectIfNeeded()
        await client.disconnect()
        try await Task.sleep(for: .milliseconds(200))
        let state = await client.state
        XCTAssertEqual(state, .disconnected(nil))
        XCTAssertEqual(engine.transports.count, 1, "it reconnected after disconnect()")
        XCTAssertEqual(engine.current?.closeCalls, 1, "the attempt's transport stayed open")
    }

    /// An end that waits for the user (no common protocol line, a `close` with
    /// `protocol_incompatible` or `revoked`) is not retried by the lifecycle.
    func testConnectIfNeededLeavesAnEndThatWaitsForTheUser() async throws {
        let incompatible = FakeEngine()
        let mismatched = EngineClient(configuration: incompatible.configuration(protocolRange: EngineProtocolRange(min: 6, max: 6)))
        let state = await mismatched.connect()
        guard case .incompatible = state else { return XCTFail("\(state)") }
        await mismatched.connectIfNeeded()
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(incompatible.transports.count, 1, "an incompatible engine was dialled again")

        for code in [CloseCode.protocolIncompatible, .revoked] {
            let engine = FakeEngine()
            let client = client(engine)
            try await connect(client)
            engine.current?.deliver(Frame(Close(code: code, message: "bye")))
            try await waitForState(client, "closed with \(code)") { $0 == .closed(code: code, message: "bye") }
            await client.connectIfNeeded()
            try await Task.sleep(for: .milliseconds(100))
            XCTAssertEqual(engine.transports.count, 1, "\(code) was dialled again")
        }
    }

    // MARK: Resync (the double's side)

    /// After a reconnection to the same engine run, the core sends `resync {last_seq,
    /// boot_id}` and delivers the replayed events in order, without dropping them as repeats
    /// of a live event that came first, and the mirror follows them without a new list.
    @MainActor
    func testResyncReplaysMissedEventsInOrderAndTheMirrorNeedsNoReload() async throws {
        let engine = FakeEngine()
        engine.welcome = FakeEngine.makeWelcome(lastSeq: 2)
        let list = ListScript()
        list.set([EngineEventsTests.session(EngineEventsTests.idA, rev: 1)], seq: 2)
        engine.rpcResponder = { [unowned engine] rpc in list.answer(rpc, on: engine.current) }
        let client = client(engine)
        try await connect(client)
        let mirror = EngineSessionMirror(client: client)
        try await waitUntil(2, "the mirror loads") { mirror.isLoaded }
        let events = StreamProbe(await client.events())
        let lifecycle = StreamProbe(await client.lifecycle())
        _ = try await lifecycle.next(within: 1, "connected")

        let id = EngineEventsTests.idA
        engine.current?.deliver(EngineEventsTests.patch(id, rev: 2, seq: 5, name: "five"))
        let five = try await events.next(within: 2, "event 5")
        XCTAssertEqual(five?.seq, 5)

        // The live event 9 comes right after welcome, before the replay of 6…9.
        engine.welcome = FakeEngine.makeWelcome(lastSeq: 9)
        engine.resyncResponder = { _ in
            [EngineEventsTests.patch(id, rev: 6, seq: 9, name: "nine"),
             EngineEventsTests.patch(id, rev: 3, seq: 6, name: "six"),
             EngineEventsTests.patch(id, rev: 4, seq: 7, name: "seven"),
             EngineEventsTests.patch(id, rev: 5, seq: 8, name: "eight"),
             EngineEventsTests.patch(id, rev: 6, seq: 9, name: "nine"),
             Frame(ResyncComplete(lastSeq: 9, replayed: 4, gap: false))]
        }
        let resyncs = StreamProbe(await client.streams([.resyncComplete]))
        engine.current?.cut()
        try await waitForReconnection(client, engine, count: 2)
        // The state turns connected at welcome; the resync frame follows it, so wait for it
        // on the new transport rather than read it at once.
        let second = engine.current
        try? await waitUntil(2, "the resync is sent") { (second?.sentFrames.count ?? 0) > 1 }

        guard case .resync(let resync)? = second?.sentFrames.dropFirst().first?.message else {
            return XCTFail("no resync after hello: \(sentTypes(engine.current))")
        }
        XCTAssertEqual(resync, Resync(lastSeq: 5, bootID: "boot-1"))
        let done = try await resyncs.next(within: 2, "resync_complete")
        XCTAssertEqual(done, .resyncComplete(ResyncComplete(lastSeq: 9, replayed: 4, gap: false)))

        var seqs: [UInt64] = []
        for _ in 0..<4 {
            guard let event = try await events.next(within: 2, "replayed event") else { break }
            seqs.append(event.seq)
        }
        XCTAssertEqual(seqs, [6, 7, 8, 9])
        engine.current?.deliver(EngineEventsTests.removed(EngineEventsTests.idB, seq: 10))
        let ten = try await events.next(within: 2, "event 10")
        XCTAssertEqual(ten?.seq, 10, "a repeat got through, or the live event was lost")

        try await waitUntil(2, "the mirror follows the replay") { mirror.sessions[id]?.name == "nine" }
        XCTAssertEqual(mirror.sessions[id]?.rev, 6)
        XCTAssertEqual(list.calls, 1, "the mirror reloaded although nothing was lost")

        let afterConnect = try await lifecycle.next(within: 1, "disconnected")
        let reconnected = try await lifecycle.next(within: 1, "connected again")
        XCTAssertEqual(afterConnect, .disconnected(.disconnected(.connectionLost(
            .failed(.connectionLost(posixCode: nil, description: "cut by the test"))))))
        if case .connected = reconnected {} else { XCTFail("\(String(describing: reconnected))") }
        try await Task.sleep(for: .milliseconds(50))
        let extra = try? await lifecycle.next(within: 0.05, "nothing else")
        XCTAssertNil(extra, "an unexpected lifecycle notice: \(String(describing: extra))")

        mirror.stop()
        await client.disconnect()
    }

    /// `resync_complete {gap: true}`: consumers are told to reload, and the mirror reloads.
    @MainActor
    func testGapTellsConsumersToReloadAndTheMirrorReloads() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        list.set([EngineEventsTests.session(EngineEventsTests.idA, rev: 1)], seq: 0)
        engine.rpcResponder = { [unowned engine] rpc in list.answer(rpc, on: engine.current) }
        let client = client(engine)
        try await connect(client)
        let mirror = EngineSessionMirror(client: client)
        try await waitUntil(2, "the mirror loads") { mirror.isLoaded }
        let lifecycle = StreamProbe(await client.lifecycle())

        engine.resyncResponder = { _ in [Frame(ResyncComplete(lastSeq: 500, replayed: 0, gap: true))] }
        list.set([EngineEventsTests.session(EngineEventsTests.idB, rev: 3)], seq: 500)
        engine.current?.cut()
        try await waitForReconnection(client, engine, count: 2)

        var notices: [EngineLifecycleEvent] = []
        while !notices.contains(.reloadNeeded(.gap)) {
            guard let notice = try await lifecycle.next(within: 2, "reload notice") else { break }
            notices.append(notice)
        }
        try await waitUntil(2, "the mirror reloads") { mirror.sessions.keys.sorted() == [EngineEventsTests.idB] }
        XCTAssertEqual(list.calls, 2)
        mirror.stop()
        await client.disconnect()
    }

    /// Another `boot_id`: the engine restarted, so the core sends no resync (nothing of the
    /// old run can be replayed), starts `seq` again and tells consumers to reload.
    @MainActor
    func testNewBootReloadsWithoutResyncAndStartsSeqAgain() async throws {
        let engine = FakeEngine()
        let list = ListScript()
        list.set([EngineEventsTests.session(EngineEventsTests.idA, rev: 4)], seq: 30)
        engine.rpcResponder = { [unowned engine] rpc in list.answer(rpc, on: engine.current) }
        let client = client(engine)
        try await connect(client)
        let mirror = EngineSessionMirror(client: client)
        try await waitUntil(2, "the mirror loads") { mirror.isLoaded }
        let events = StreamProbe(await client.events())
        let lifecycle = StreamProbe(await client.lifecycle())
        engine.current?.deliver(EngineEventsTests.removed(EngineEventsTests.idB, seq: 40))
        _ = try await events.next(within: 2, "event 40")

        mirror.adopt(EngineEventsTests.session(EngineEventsTests.idB, rev: 1))
        XCTAssertNotNil(mirror.sessions[EngineEventsTests.idB])
        engine.welcome = FakeEngine.makeWelcome(lastSeq: 0, bootID: "boot-2")
        list.set([EngineEventsTests.session(EngineEventsTests.idA, rev: 1)], seq: 1)
        engine.current?.cut()
        try await waitForReconnection(client, engine, count: 2)

        var notices: [EngineLifecycleEvent] = []
        while !notices.contains(.reloadNeeded(.newBoot)) {
            guard let notice = try await lifecycle.next(within: 2, "reload notice") else { break }
            notices.append(notice)
        }
        XCTAssertFalse(sentTypes(engine.current).contains("resync"), "\(sentTypes(engine.current))")
        try await waitUntil(2, "the mirror reloads") { mirror.sessions[EngineEventsTests.idA]?.rev == 1 }
        XCTAssertEqual(list.calls, 2)

        XCTAssertNil(mirror.sessions[EngineEventsTests.idB], "a reply before the restart cannot revive a missing session")

        // seq started again: a low seq of the new run is not a repeat.
        engine.current?.deliver(EngineEventsTests.patch(EngineEventsTests.idA, rev: 2, seq: 2, name: "new run"))
        let event = try await events.next(within: 2, "event 2 of the new run")
        XCTAssertEqual(event?.seq, 2)
        try await waitUntil(2, "the mirror applies it") { mirror.sessions[EngineEventsTests.idA]?.name == "new run" }
        mirror.stop()
        await client.disconnect()
    }
}
