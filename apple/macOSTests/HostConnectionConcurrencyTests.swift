// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// `HostConnection`'s two concurrency fixes over the in-memory engine:
/// a `stop()` while `connect()` waits for the device rpcs' handlers opens nothing, and a change
/// of network that keeps the order of the hosts keeps the connection. No socket and no process:
/// each transport the core asks for is `FakeEngine`'s.
@MainActor
final class HostConnectionConcurrencyTests: XCTestCase {
    private let local = EngineTCPEndpoint(host: "mac.local", port: 1)
    private let remote = EngineTCPEndpoint(host: "mac.tailnet", port: 1)
    private var identityRoot: URL?

    override func tearDown() async throws {
        if let identityRoot { try? FileManager.default.removeItem(at: identityRoot) }
        identityRoot = nil
        try await super.tearDown()
    }

    /// A host connection whose transports are `engine`'s (the TCP one the factory makes is
    /// never opened), local host first, with test-sized waits. Stopped by the teardown.
    private func connection(_ engine: FakeEngine,
                            adjust: (inout HostConnection.Configuration) -> Void = { _ in }) throws -> HostConnection {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-host-connection-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        identityRoot = root
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        var configuration = HostConnection.Configuration(primary: local, fallback: remote, identity: identity.device,
                                                         trust: .pinned(identity.certificateDER),
                                                         client: IOSClientScenarios.phoneInfo())
        configuration.timing.reconnectInitialDelay = .milliseconds(20)
        configuration.timing.reconnectMaxDelay = .milliseconds(20)
        configuration.timing.handshakeTimeout = .seconds(2)
        let factory = engine.factory
        configuration.wrapTransport = { _ in factory() }
        adjust(&configuration)
        let connection = HostConnection(configuration: configuration, appState: nil)
        addTeardownBlock { await connection.stop() }
        return connection
    }

    private func waitFor(_ what: String, within seconds: Double = 2,
                           _ condition: @MainActor () async -> Bool) async throws {
        let deadline = Date().addingTimeInterval(seconds)
        while !(await condition()) {
            if Date() >= deadline { throw TimedOut(what: what) }
            try await Task.sleep(for: .milliseconds(2))
        }
    }

    /// The `engine.ping` the client sent over `transport`, once it is out.
    private func sentPing(_ transport: EngineTransportDouble?) async throws -> RPC {
        func ping() -> RPC? {
            for frame in transport?.sentFrames ?? [] {
                if case .rpc(let rpc) = frame.message, rpc.method == "engine.ping" { return rpc }
            }
            return nil
        }
        try await waitFor("engine.ping sent") { ping() != nil }
        return try XCTUnwrap(ping())
    }

    func testFirstWinnerBindsTheEngineAcrossRetries() async throws {
        let first = FakeEngine()
        let next = FakeEngine()
        next.welcome.engine.engineID = "another"
        let host = try connection(first) { config in
            config.wrapTransport = { tcp in
                if tcp.endpoint.host == "mac.local", !first.transports.isEmpty { return next.factory() }
                return first.factory()
            }
        }
        let state = await host.connect()
        XCTAssertTrue(state.isConnected)
        first.current?.cut()
        try await waitFor("next greeting") { next.current != nil && host.isConnected }
        XCTAssertEqual(host.info?.engineID, first.welcome.engine.engineID)
        XCTAssertEqual(next.current?.closeCalls, 1)
        XCTAssertEqual(first.transports.count, 2)
    }

    func testConflictingGreetingIdentitiesNeverWin() async throws {
        let valid = FakeEngine()
        let conflict = FakeEngine()
        conflict.authStatus.engine = conflict.welcome.engine
        conflict.welcome.engine.engineID = "another"
        let host = try connection(valid) { config in
            config.wrapTransport = { tcp in
                tcp.endpoint.host == "mac.local" ? conflict.factory() : valid.factory()
            }
        }
        let state = await host.connect()
        XCTAssertEqual(state.info?.engineID, valid.welcome.engine.engineID)
        XCTAssertEqual(conflict.current?.closeCalls, 1)
    }

    func testManualRetryInterruptsGreetingAndResetsTerminalRefusal() async throws {
        let engine = FakeEngine()
        engine.silent = true
        let host = try connection(engine) { $0.direct = [local] }
        host.connectIfNeeded()
        try await waitFor("hello") { engine.current?.sentFrames.count == 1 }
        let old = try XCTUnwrap(engine.current)
        engine.authStatus = AuthStatus(authenticated: false, reason: .pairingRequired,
            protocolVersion: 5, minProtocolVersion: 5, appVersion: "test")
        host.connectIfNeeded(manual: true)
        try await waitFor("refusal") { host.status == .notPaired }
        XCTAssertEqual(old.closeCalls, 1)
        old.deliver(Frame(Close(code: .revoked, message: "stale")))
        XCTAssertTrue(engine.current?.sentFrames.isEmpty == true)
        engine.authStatus = FakeEngine().authStatus
        engine.silent = false
        host.connectIfNeeded()
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(engine.transports.count, 2)
        XCTAssertEqual(host.presentation.notice, .failed(.notPaired))
        host.connectIfNeeded(manual: true)
        try await waitFor("connected") { host.isConnected }
        XCTAssertEqual(engine.transports.count, 3)
    }

    private actor MovingTunnel: EngineTunnel {
        private var path = EngineConnectionPath.tailcatDirect
        private var hold = false
        private var pending: CheckedContinuation<EngineConnectionPath, Never>?
        var waiting: Bool { pending != nil }

        func openBridge() async throws -> UInt16 { 50_001 }
        func close() async { release() }
        func holdNextSample() { hold = true }
        func moveToRelay() { path = .tailcatRelay }
        func release() {
            pending?.resume(returning: .tailcatDirect)
            pending = nil
        }

        func currentPath() async -> EngineConnectionPath {
            guard hold else { return path }
            hold = false
            return await withCheckedContinuation { pending = $0 }
        }
    }

    func testOnlyTheLatestAuthenticatedPathSampleSurvives() async throws {
        let tunnel = MovingTunnel()
        let host = try connection(FakeEngine()) {
            $0.direct = []
            $0.tunnel = tunnel
        }
        await host.connect()
        try await waitFor("authenticated peer path") { host.connectionPath == .tailcatDirect }
        await tunnel.holdNextSample()
        host.refreshConnectionPath()
        try await waitFor("held peer path") { await tunnel.waiting }
        await tunnel.moveToRelay()
        host.refreshConnectionPath()
        try await waitFor("newer peer path") { host.connectionPath == .tailcatRelay }
        await tunnel.release()
        await host.disconnect()
        XCTAssertEqual(host.connectionPath, .tailcatRelay)
        XCTAssertNotNil(host.presentation.lastRoute())
    }

    func testCancelledGreetingReleasesItsTunnel() async throws {
        let silent = FakeEngine()
        silent.silent = true
        let tunnel = FakeEngineTunnel()
        let gate = EngineTunnelGate { ("address", { tunnel }) }
        let host = try connection(silent) {
            $0.direct = []
            $0.tunnel = gate
        }
        let opening = Task { await host.connect() }
        try await waitFor("hello") { silent.current?.sentFrames.count == 1 }
        await host.disconnect()
        _ = await opening.value
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(tunnel.closes, 1)
        XCTAssertFalse(gate.holdsTunnel)
        XCTAssertEqual(silent.current?.closeCalls, 1)
    }

    /// A held tunnel sees device calls and events immediately after its welcome.
    /// No reply, event or sequence change escapes until its session wins.
    func testOnlyWinnerAnswersAndResumesItsOwnSequence() async throws {
        let direct = FakeEngine()
        direct.silent = true
        direct.welcome = FakeEngine.makeWelcome(lastSeq: 3)
        let bridge = FakeEngine()
        bridge.welcome = FakeEngine.makeWelcome(lastSeq: 900)
        let tunnel = FakeEngineTunnel()
        let host = try connection(direct) {
            $0.direct = [local]
            $0.tunnel = tunnel
            $0.wrapTransport = { tcp in
                tcp.endpoint.host == "127.0.0.1" ? bridge.factory() : direct.factory()
            }
        }
        let events = StreamProbe(await host.client.events())
        let opening = Task { await host.connect() }
        try await waitFor("held greeting") { bridge.current?.sentFrames.count == 1 }
        let loser = try XCTUnwrap(bridge.current)
        let call = Frame(RPC(id: "held", method: "test.unknown", params: [:]))
        loser.deliver(call)
        loser.deliver(EngineEventsTests.removed(EngineEventsTests.idA, seq: 901))
        try await Task.sleep(for: .milliseconds(20))
        let winner = try XCTUnwrap(direct.current)
        winner.deliver(Frame(direct.welcome))
        winner.deliver(EngineEventsTests.removed(EngineEventsTests.idA, seq: 4))
        let connected = await opening.value
        XCTAssertTrue(connected.isConnected)
        XCTAssertEqual(host.connectionPath, .direct)
        let first = try await events.next(within: 2, "winner event")
        XCTAssertEqual(first?.seq, 4)
        XCTAssertEqual(loser.sentFrames.count, 1)
        XCTAssertEqual(loser.closeCalls, 1)
        XCTAssertEqual(winner.sentFrames.filter { if case .hello = $0.message { true } else { false } }.count, 1)
        winner.cut()
        try await waitFor("next held greeting") { bridge.transports.count == 2 && bridge.current?.sentFrames.count == 1 }
        let next = try XCTUnwrap(bridge.current)
        next.deliver(call)
        next.deliver(EngineEventsTests.removed(EngineEventsTests.idA, seq: 6))
        next.deliver(EngineEventsTests.removed(EngineEventsTests.idA, seq: 7))
        try await Task.sleep(for: .milliseconds(20))
        XCTAssertEqual(next.sentFrames.count, 1)
        try await waitFor("winner reply") {
            next.sentFrames.contains { if case .rpcResult(let result) = $0.message { return result.id == "held" }; return false }
        }
        let resyncs = next.sentFrames.compactMap { frame -> Int64? in
            if case .resync(let resync) = frame.message { return resync.lastSeq }
            return nil
        }
        XCTAssertEqual(resyncs, [4])
        next.deliver(Frame(ResyncComplete(lastSeq: 4, replayed: 0, gap: false)))
        let six = try await events.next(within: 2, "first held event")
        let seven = try await events.next(within: 2, "second held event")
        XCTAssertEqual([six?.seq, seven?.seq], [6, 7])
        try await waitFor("authenticated peer path") { host.connectionPath == .tailcatDirect }
    }

    // MARK: stop() during the wait for the handlers

    func testStopWhileConnectWaitsForTheHandlersOpensNoConnection() async throws {
        let engine = FakeEngine()
        let gate = HandlerInstallGate()
        let connection = try connection(engine) { $0.holdsHandlerInstall = { await gate.hold() } }
        try await waitFor("the handlers' install held") { await gate.held }

        let entered = EnteredFlag()
        let connecting = Task { @MainActor in
            entered.value = true
            // Runs on the main actor up to its first suspension: the wait for the handlers.
            return await connection.connect()
        }
        try await waitFor("connect() waiting for the handlers") { entered.value }

        await connection.stop()
        await gate.release()
        let state = await connecting.value

        XCTAssertFalse(state.isConnected, "connect() went on after stop(): \(state)")
        // Several reconnection waits: an orphaned client would have opened by now.
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertTrue(engine.transports.isEmpty, "\(engine.transports.count) connections opened after stop()")
        let clientState = await connection.client.state
        XCTAssertFalse(clientState.isConnected)
    }

    func testAShutDownClientOpensNothingOnConnect() async throws {
        let engine = FakeEngine()
        let client = EngineClient(configuration: engine.configuration { timing in
            timing.reconnectInitialDelay = .milliseconds(20)
            timing.reconnectMaxDelay = .milliseconds(20)
        })
        await client.shutDown()
        let state = await client.connect()
        XCTAssertEqual(state, .disconnected(nil))
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(engine.transports.isEmpty)
    }

    // MARK: Background and foreground

    /// The app goes to the background (the connection is let go of) and comes back before that
    /// disconnection has landed: the foreground's `connectIfNeeded()` must still bring the
    /// connection back, instead of trusting a view of the state that still says «connected» and
    /// leaving the disconnection to land last, with nothing left to reconnect.
    func testBackToTheForegroundBeforeTheBackgroundDisconnectionLandedReconnects() async throws {
        let engine = FakeEngine()
        let connection = try connection(engine)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "not connected: \(state)")
        let first = try XCTUnwrap(engine.current)

        // What `enterBackground()` and then `enterForeground()` do, back to back on the main actor.
        connection.requestDisconnect()
        connection.connectIfNeeded()

        try await waitFor("the background's disconnection landed") { first.closeCalls == 1 }
        try await waitFor("a new connection up", within: 3) {
            let core = await connection.client.state
            return engine.transports.count == 2 && core.isConnected && connection.isConnected
        }
    }

    /// The other order: back to the background right after a foreground. The disconnection,
    /// made last, is what stays: no connection comes back while in the background.
    func testBackToTheBackgroundRightAfterTheForegroundStaysDisconnected() async throws {
        let engine = FakeEngine()
        let connection = try connection(engine)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "not connected: \(state)")
        await connection.disconnect()

        connection.connectIfNeeded()
        await connection.requestDisconnect().value

        try await Task.sleep(for: .milliseconds(200))
        let core = await connection.client.state
        XCTAssertEqual(core, .disconnected(nil))
        XCTAssertFalse(connection.isConnected)
        XCTAssertLessThanOrEqual(engine.transports.count, 2)
        XCTAssertFalse(connection.hasFailedAttempt)
        XCTAssertTrue(connection.presentation.everConnected)
        XCTAssertTrue([.reconnecting, .connected].contains(connection.presentation.liveState))
    }

    // MARK: What the status says

    /// A handshake that does not finish in time is the network's: the connection says the engine
    /// cannot be reached, never that it has to be updated, which only an old server's
    /// `auth_status` says (`legacyHost`).
    func testAHandshakeTimeoutIsUnreachableNotAnEngineToUpdate() {
        let timedOut = HostConnectionStatus(.disconnected(.handshakeTimedOut))
        XCTAssertEqual(timedOut, .unreachable)
        XCTAssertEqual(timedOut.message, L10n.hostStatusUnreachable)
        XCTAssertNotEqual(timedOut.remedy, L10n.engineRemedyUpdateEngine)
        XCTAssertEqual(HostConnectionStatus(.disconnected(.legacyHost)), .macNeedsUpdate)
        for cause in [EngineTransportDropCause.closedLocally, .closedByPeer(code: nil)] {
            XCTAssertEqual(HostConnectionStatus(.disconnected(.droppedDuringHandshake(cause))), .unreachable)
        }
    }

    // MARK: A change of network

    func testTheSameOrderOfHostsKeepsTheConnectionAndItsCalls() async throws {
        let engine = FakeEngine()
        let connection = try connection(engine)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "not connected: \(state)")
        let first = try XCTUnwrap(engine.current)
        let client = connection.client
        let call = Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
        let rpc = try await sentPing(first)

        // wifi → unknown on an iPad: the local host stays first.
        connection.setEndpoints(primary: local, fallback: remote, reconnect: true)
        try await Task.sleep(for: .milliseconds(150))

        first.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.EnginePing.self, result: .init(ts: 9))))
        let answer = try await call.value
        XCTAssertEqual(answer.ts, 9, "the call in flight was cut")
        XCTAssertEqual(engine.transports.count, 1, "the connection was replaced")
        XCTAssertEqual(first.closeCalls, 0, "the connection was closed")
        XCTAssertTrue(connection.isConnected)
    }

    func testANewOrderOfHostsReconnects() async throws {
        let engine = FakeEngine()
        let connection = try connection(engine)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "not connected: \(state)")
        let first = try XCTUnwrap(engine.current)
        let client = connection.client
        let call = Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
        _ = try await sentPing(first)

        // Onto a mobile network: the remote host goes first.
        connection.setEndpoints(primary: remote, fallback: local, reconnect: true)

        do {
            _ = try await call.value
            XCTFail("the call survived the reconnection")
        } catch let error as EngineRPCError {
            XCTAssertEqual(error, .connectionLost)
        }
        try await waitFor("a new connection up") { engine.transports.count == 2 && connection.isConnected }
        XCTAssertEqual(first.closeCalls, 1)
    }
}

@MainActor
private final class EnteredFlag {
    var value = false
}

/// Holds the handlers' install until the test releases it.
private actor HandlerInstallGate {
    private var waiter: CheckedContinuation<Void, Never>?
    private var isReleased = false
    private(set) var held = false

    func hold() async {
        guard !isReleased else { return }
        held = true
        await withCheckedContinuation { waiter = $0 }
    }

    func release() {
        isReleased = true
        waiter?.resume()
        waiter = nil
    }
}
