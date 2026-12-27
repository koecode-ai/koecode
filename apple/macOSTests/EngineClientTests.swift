// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The KoeWire client core's handshake and rpc over the in-memory engine. No socket
/// and no process.
final class EngineClientTests: XCTestCase {
    private func connectedClient(_ engine: FakeEngine = FakeEngine(),
                                 rpcTimeout: Duration = .seconds(2)) async throws -> (EngineClient, FakeEngine) {
        let client = EngineClient(configuration: engine.configuration(rpcTimeout: rpcTimeout))
        let state = await client.connect()
        guard case .connected = state else {
            XCTFail("not connected: \(state)")
            throw TimedOut(what: "connection")
        }
        return (client, engine)
    }

    private func sentRPCs(_ transport: EngineTransportDouble?) -> [RPC] {
        (transport?.sentFrames ?? []).compactMap {
            if case .rpc(let rpc) = $0.message { return rpc }
            return nil
        }
    }

    /// Waits until the transport saw `count` rpcs.
    private func waitForTransportRPCs(_ transport: EngineTransportDouble?, count: Int) async throws -> [RPC] {
        try await within(2, "\(count) rpcs") { [self] in
            while sentRPCs(transport).count < count { try await Task.sleep(for: .milliseconds(2)) }
            return sentRPCs(transport)
        }
    }

    // MARK: Handshake over the double

    func testHandshakeSendsHelloInMessagePackAndExposesWelcome() async throws {
        let engine = FakeEngine()
        engine.welcome = FakeEngine.makeWelcome(maxFrameBytes: 4096, lastSeq: 17, bootID: "boot-x")
        var configuration = engine.configuration()
        configuration.capabilities = [.deviceRPC]
        configuration.deviceCapabilities = [.clipboard]
        let client = EngineClient(configuration: configuration)
        let states = StreamProbe(await client.stateUpdates())

        let state = await client.connect()
        guard case .connected(let info) = state else { return XCTFail("state \(state)") }
        XCTAssertTrue(info.authenticated)
        XCTAssertEqual(info.engineID, "engine-fake")
        XCTAssertEqual(info.clientID, "client-1")
        XCTAssertEqual(info.bootID, "boot-x")
        XCTAssertEqual(info.lastSeq, 17)
        XCTAssertEqual(info.maxFrameBytes, 4096)
        XCTAssertEqual(info.engineAppVersion, "9.9.9-fake")

        let sent = engine.current?.sentFrames ?? []
        XCTAssertEqual(sent.count, 1)
        guard case .hello(let hello)? = sent.first?.message else { return XCTFail("no hello: \(sent)") }
        XCTAssertEqual(hello.protocolVersion, Int64(KoeWire.KoeProtocol.version))
        XCTAssertEqual(hello.minProtocolVersion, Int64(KoeWire.KoeProtocol.minVersion))
        XCTAssertEqual(hello.client.kind, .macApp)
        XCTAssertEqual(hello.capabilities, [.deviceRPC])
        XCTAssertEqual(hello.deviceCapabilities, [.clipboard])

        let first = try await states.next(within: 1, "initial state")
        let second = try await states.next(within: 1, "connecting")
        let third = try await states.next(within: 1, "connected")
        XCTAssertEqual(first, .disconnected(nil))
        XCTAssertEqual(second, .connecting)
        XCTAssertEqual(third, state)
    }

    func testOpenFailureLeavesATypedDisconnectedState() async throws {
        let engine = FakeEngine()
        let failure = EngineTransportError.connectionFailed(posixCode: ECONNREFUSED, description: "refused")
        engine.openError = failure
        let client = EngineClient(configuration: engine.configuration())
        let state = await client.connect()
        XCTAssertEqual(state, .disconnected(.transport(failure)))
        do {
            _ = try await client.call(RPCMethods.EnginePing.self, .init())
            XCTFail("call succeeded without a connection")
        } catch let error as EngineRPCError {
            XCTAssertEqual(error, .notConnected)
        }
    }

    func testEngineCloseFrameEndsInClosedWithItsCode() async throws {
        let (client, engine) = try await connectedClient()
        let transport = engine.current
        transport?.deliver(Frame(Close(code: .revoked, message: "device revoked")))
        try await within(1, "closed state") {
            while true {
                if case .closed = await client.state { return }
                try await Task.sleep(for: .milliseconds(2))
            }
        }
        let state = await client.state
        XCTAssertEqual(state, .closed(code: .revoked, message: "device revoked"))
        XCTAssertEqual(transport?.closeCalls, 1)
    }

    func testUnreadableFramesAreSkippedWithoutDroppingTheConnection() async throws {
        let (client, engine) = try await connectedClient()
        engine.current?.deliverRaw(Data([0x01, 0x02]))
        engine.current?.deliver(Frame(.unknown("from.the.future", .map([:]))))
        engine.rpcResponder = { RPCResult(id: $0.id, RPCMethods.EnginePing.self, result: .init(ts: 7)) }
        let pong = try await client.call(RPCMethods.EnginePing.self, .init())
        XCTAssertEqual(pong.ts, 7)
        let state = await client.state
        XCTAssertTrue(state.isConnected)
    }

    func testJSONTextFramesAreAccepted() async throws {
        let (client, engine) = try await connectedClient()
        let transport = engine.current
        let call = Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
        let rpc = try await waitForTransportRPCs(transport, count: 1)[0]
        transport?.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.EnginePing.self, result: .init(ts: 42))), json: true)
        let result = try await call.value
        XCTAssertEqual(result.ts, 42)
    }

    // MARK: No overlapping protocol line

    func testIncompatibleProtocolSendsNoHelloAndExposesBothRanges() async throws {
        let engine = FakeEngine()
        let client = EngineClient(configuration: engine.configuration(protocolRange: EngineProtocolRange(min: 6, max: 6)))
        let state = await client.connect()
        XCTAssertEqual(state, .incompatible(EngineProtocolMismatch(
            client: EngineProtocolRange(min: 6, max: 6),
            engine: EngineProtocolRange(min: 5, max: 5),
            engineAppVersion: "9.9.9-fake")))
        XCTAssertEqual(engine.current?.sentFrames, [])
        XCTAssertEqual(engine.current?.closeCalls, 1)
        do {
            _ = try await client.call(RPCMethods.EnginePing.self, .init())
            XCTFail("call succeeded")
        } catch let error as EngineRPCError {
            XCTAssertEqual(error, .notConnected)
        }
        XCTAssertEqual(engine.current?.sentFrames, [])
    }

    // MARK: A Mac on the app's old server

    /// The old server's `auth_status` (its recorded bytes, protocol 3 and 2) reads as an
    /// `auth_status`; the core sends no `hello`, ends in `legacyHost` (not `incompatible`) and
    /// waits for the user. The iPhone shows «This Mac needs to update KoeCode».
    func testOldServerAuthStatusIsALegacyHostThatWaitsForUpdate() async throws {
        for greeting in [OldMacHost.knownDeviceGreeting, OldMacHost.unknownDeviceGreeting] {
            let frame = try Frame.decode(greeting)
            XCTAssertNil(frame.decodeError)
            guard case .authStatus(let authStatus) = frame.message else { return XCTFail("\(frame.message)") }
            XCTAssertLessThan(authStatus.protocolVersion, Int64(EngineProtocolRange.firstEngineLine))

            let engine = FakeEngine()
            engine.authStatus = authStatus
            let client = EngineClient(configuration: engine.configuration { timing in
                timing.reconnectInitialDelay = .milliseconds(50)
                timing.reconnectMaxDelay = .milliseconds(50)
            })
            let state = await client.connect()
            XCTAssertEqual(state, .disconnected(.legacyHost))
            XCTAssertFalse(state.reconnects)
            XCTAssertEqual(engine.current?.sentFrames, [], "no hello")
            let status = await MainActor.run { HostConnectionStatus(state) }
            XCTAssertEqual(status, .macNeedsUpdate)
            try await Task.sleep(for: .milliseconds(150))
            XCTAssertEqual(engine.transports.count, 1)
            await client.disconnect()
        }
    }

    // MARK: Not authenticated

    func testUnauthenticatedConnectionOnlySendsPairingCallsAndPing() async throws {
        let engine = FakeEngine()
        engine.authStatus = AuthStatus(authenticated: false, reason: .pairingRequired, protocolVersion: 5,
                                       minProtocolVersion: 5, appVersion: "9.9.9-fake")
        engine.welcome = FakeEngine.makeWelcome(authenticated: false)
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.EnginePing.name:
                return RPCResult(id: rpc.id, RPCMethods.EnginePing.self, result: .init(ts: 1))
            default:
                return .failure(id: rpc.id, code: .invalidCredentials, message: "refused")
            }
        }
        let client = EngineClient(configuration: engine.configuration())
        let state = await client.connect()
        guard case .unauthenticated(let info) = state else { return XCTFail("state \(state)") }
        XCTAssertFalse(info.authenticated)

        do {
            _ = try await client.call(RPCMethods.EngineInfo.self, .init())
            XCTFail("engine.info went through unauthenticated")
        } catch let error as EngineRPCError {
            XCTAssertEqual(error, .notAuthenticated)
        }
        XCTAssertTrue(sentRPCs(engine.current).isEmpty, "a refused call reached the wire")

        _ = try await client.call(RPCMethods.EnginePing.self, .init())
        let clientInfo = ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test")
        do {
            _ = try await client.call(RPCMethods.PairingPinExchange.self,
                                      .init(sid: Data(count: 16), share: Data(count: 32), deviceName: "Test Mac", client: clientInfo))
            XCTFail("the fake engine refuses the exchange")
        } catch EngineRPCError.engine(let error) {
            XCTAssertEqual(error.code, .invalidCredentials)
        }
        do {
            _ = try await client.call(RPCMethods.PairingPinConfirm.self, .init(confirmation: Data(count: 64)))
            XCTFail("the fake engine refuses the confirmation")
        } catch EngineRPCError.engine(let error) {
            XCTAssertEqual(error.code, .invalidCredentials)
        }
        do {
            _ = try await client.call(RPCMethods.PairingClaim.self, .init(token: "token", deviceName: "Test Mac", client: clientInfo))
            XCTFail("the fake engine refuses the token")
        } catch EngineRPCError.engine(let error) {
            XCTAssertEqual(error.code, .invalidCredentials)
        }
        XCTAssertEqual(sentRPCs(engine.current).map(\.method),
                       ["engine.ping", "pairing.pin_exchange", "pairing.pin_confirm", "pairing.claim"])
    }

    // MARK: Correlation by id

    func testResultsAnsweredInReverseOrderReachTheirOwnCallers() async throws {
        let (client, engine) = try await connectedClient()
        let transport = engine.current
        // Start the calls one by one, so each caller's rpc id is known.
        var calls: [(id: String, task: Task<RPCMethods.EnginePing.Result, Error>)] = []
        for index in 0..<3 {
            let task = Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
            let rpc = try await waitForTransportRPCs(transport, count: index + 1)[index]
            calls.append((rpc.id, task))
        }
        XCTAssertEqual(Set(calls.map(\.id)).count, 3, "ids are not unique: \(calls.map(\.id))")

        for (index, call) in calls.enumerated().reversed() {
            transport?.deliver(Frame(RPCResult(id: call.id, RPCMethods.EnginePing.self, result: .init(ts: Int64(100 + index)))))
        }
        for (index, call) in calls.enumerated() {
            let result = try await call.task.value
            XCTAssertEqual(result.ts, Int64(100 + index), "caller \(index) got another call's result")
        }

        // Different methods too: each typed result goes to its own caller.
        let ping = Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
        let pingRPC = try await waitForTransportRPCs(transport, count: 4)[3]
        let info = Task { try await client.call(RPCMethods.EngineInfo.self, .init()) }
        let infoRPC = try await waitForTransportRPCs(transport, count: 5)[4]
        XCTAssertEqual(infoRPC.method, "engine.info")
        transport?.deliver(Frame(RPCResult(id: infoRPC.id, RPCMethods.EngineInfo.self,
                                           result: .init(engine: engine.welcome.engine, capabilities: []))))
        transport?.deliver(Frame(RPCResult(id: pingRPC.id, RPCMethods.EnginePing.self, result: .init(ts: 555))))
        let infoResult = try await info.value
        let pingResult = try await ping.value
        XCTAssertEqual(infoResult.engine.engineID, "engine-fake")
        XCTAssertEqual(pingResult.ts, 555)
        XCTAssertEqual(Set(sentRPCs(transport).map(\.id)).count, 5)
    }

    // MARK: Timeout and a late result

    func testCallTimesOutAndALateResultIsDropped() async throws {
        let (client, engine) = try await connectedClient(rpcTimeout: .seconds(5))
        let transport = engine.current
        let began = Date()
        do {
            _ = try await client.call(RPCMethods.EnginePing.self, .init(), timeout: .milliseconds(150))
            XCTFail("no timeout")
        } catch let error as EngineRPCError {
            XCTAssertEqual(error, .timedOut)
        }
        XCTAssertLessThan(Date().timeIntervalSince(began), 2)
        let late = sentRPCs(transport)[0]
        transport?.deliver(Frame(RPCResult(id: late.id, RPCMethods.EnginePing.self, result: .init(ts: 1))))

        engine.rpcResponder = { RPCResult(id: $0.id, RPCMethods.EnginePing.self, result: .init(ts: 2)) }
        let next = try await client.call(RPCMethods.EnginePing.self, .init())
        XCTAssertEqual(next.ts, 2)
        let state = await client.state
        XCTAssertTrue(state.isConnected)
    }

    // MARK: Connection lost

    func testInFlightCallsFailWhenTheConnectionDropsAndAreNotResent() async throws {
        let (client, engine) = try await connectedClient(rpcTimeout: .seconds(30))
        let transport = engine.current
        let calls = (0..<3).map { _ in
            Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
        }
        _ = try await waitForTransportRPCs(transport, count: 3)
        let began = Date()
        transport?.cut()
        for call in calls {
            do {
                _ = try await call.value
                XCTFail("a call survived the drop")
            } catch let error as EngineRPCError {
                XCTAssertEqual(error, .connectionLost)
            }
        }
        XCTAssertLessThan(Date().timeIntervalSince(began), 1)
        let state = await client.state
        XCTAssertEqual(state, .disconnected(.connectionLost(.failed(.connectionLost(posixCode: nil, description: "cut by the test")))))

        let again = await client.connect()
        XCTAssertTrue(again.isConnected)
        XCTAssertEqual(engine.transports.count, 2)
        try await Task.sleep(for: .milliseconds(50))
        // The same engine run: the new connection asks for the missed events, and only that.
        XCTAssertEqual(engine.current?.sentFrames.map(\.type), ["hello", "resync"], "something was resent")
    }

    /// The next connection says in its hello the chats watched on the last one, before its resync.
    func testANewConnectionSaysTheChatsItWatches() async throws {
        let (client, engine) = try await connectedClient()
        engine.rpcResponder = { RPCResult(id: $0.id, RPCMethods.ChatWatch.self, result: .init()) }
        func watched() -> ChatWatch? {
            engine.current?.sentFrames.lazy.compactMap { if case .hello(let hello) = $0.message { hello } else { nil } }.first?.watch
        }
        XCTAssertNil(watched())
        try await client.watchChats(ChatWatch(sessionIDs: ["s1"]))
        engine.rpcResponder = nil
        let call = Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
        _ = try await waitForTransportRPCs(engine.current, count: 2)
        engine.current?.cut()
        _ = await call.result // the client has seen the cut
        _ = await client.connect()
        XCTAssertEqual(watched(), ChatWatch(sessionIDs: ["s1"]))
        XCTAssertEqual(engine.current?.sentFrames.map(\.type), ["hello", "resync"])
    }

    func testDisconnectFailsInFlightCallsAndClosesTheTransport() async throws {
        let (client, engine) = try await connectedClient()
        let call = Task { try await client.call(RPCMethods.EnginePing.self, .init()) }
        _ = try await waitForTransportRPCs(engine.current, count: 1)
        await client.disconnect()
        do {
            _ = try await call.value
            XCTFail("call survived disconnect")
        } catch let error as EngineRPCError {
            XCTAssertEqual(error, .connectionLost)
        }
        let state = await client.state
        XCTAssertEqual(state, .disconnected(nil))
        XCTAssertEqual(engine.current?.closeCalls, 1)
    }

    // MARK: Frame too large

    func testCallLargerThanMaxFrameBytesFailsLocallyAndTheConnectionStays() async throws {
        let engine = FakeEngine()
        engine.welcome = FakeEngine.makeWelcome(maxFrameBytes: 1024)
        engine.rpcResponder = { RPCResult(id: $0.id, RPCMethods.EnginePing.self, result: .init(ts: 3)) }
        let (client, _) = try await connectedClient(engine)
        do {
            _ = try await client.call(RPCMethods.SessionClose.self, .init(sessionID: String(repeating: "x", count: 2000)))
            XCTFail("an oversized frame went out")
        } catch EngineRPCError.frameTooLarge(let bytes, let maxBytes) {
            XCTAssertGreaterThan(bytes, 1024)
            XCTAssertEqual(maxBytes, 1024)
        }
        XCTAssertTrue(sentRPCs(engine.current).isEmpty)
        let pong = try await client.call(RPCMethods.EnginePing.self, .init())
        XCTAssertEqual(pong.ts, 3)
    }

    // MARK: Device rpc

    func testDeviceRPCReachesItsHandlerAndGetsExactlyOneResult() async throws {
        let (client, engine) = try await connectedClient()
        let transport = engine.current
        let received = RecordBox()
        await client.handle(RPCMethods.ClipboardCopy.self) { params in
            received.append(text: params.text)
            if params.text == "refuse" { throw RPCError(code: .unavailable, message: "no pasteboard") }
            return .init(copied: true)
        }
        let sessionID = UUID().uuidString.lowercased()
        transport?.deliver(Frame(RPC(id: "e1", RPCMethods.ClipboardCopy.self, params: .init(sessionID: sessionID, text: "hola"))))
        transport?.deliver(Frame(RPC(id: "e2", RPCMethods.ClipboardCopy.self, params: .init(sessionID: sessionID, text: "refuse"))))

        let results = try await within(2, "two rpc_results") { () -> [RPCResult] in
            while true {
                let results = (transport?.sentFrames ?? []).compactMap { frame -> RPCResult? in
                    if case .rpcResult(let result) = frame.message { return result }
                    return nil
                }
                if results.count >= 2 { return results }
                try await Task.sleep(for: .milliseconds(2))
            }
        }
        try await Task.sleep(for: .milliseconds(50))
        let all = (transport?.sentFrames ?? []).filter { $0.type == "rpc_result" }
        XCTAssertEqual(all.count, 2, "more than one rpc_result per call")
        XCTAssertEqual(Set(received.texts), ["hola", "refuse"])

        let byID = Dictionary(uniqueKeysWithValues: results.map { ($0.id, $0) })
        XCTAssertEqual(try byID["e1"]?.result(RPCMethods.ClipboardCopy.self), .init(copied: true))
        XCTAssertEqual(byID["e2"]?.error?.code, .unavailable)
    }

    func testDeviceRPCWithoutHandlerAnswersUnknownMethod() async throws {
        // Keep the client: the reader holds it weakly, so a dropped client stops answering.
        let (client, engine) = try await connectedClient()
        let transport = engine.current
        transport?.deliver(Frame(RPC(id: "w1", RPCMethods.WebviewOpen.self,
                                     params: .init(sessionID: UUID().uuidString.lowercased(), url: "https://example.com"))))
        let result = try await within(2, "rpc_result") { () -> RPCResult in
            while true {
                for frame in transport?.sentFrames ?? [] {
                    if case .rpcResult(let result) = frame.message { return result }
                }
                try await Task.sleep(for: .milliseconds(2))
            }
        }
        XCTAssertEqual(result.id, "w1")
        XCTAssertEqual(result.error?.code, .unknownMethod)
        let state = await client.state
        XCTAssertTrue(state.isConnected)
    }

    // MARK: Rpc observer

    func testObserverSeesEachOutgoingRPCWithItsOutcome() async throws {
        let (client, engine) = try await connectedClient()
        engine.rpcResponder = { rpc in
            rpc.method == RPCMethods.SessionClose.name
                ? .failure(id: rpc.id, code: .notFound, message: "no such session")
                : RPCResult(id: rpc.id, RPCMethods.EnginePing.self, result: .init(ts: 9))
        }
        let records = RecordBox()
        await client.setRPCObserver { records.append($0) }
        _ = try await client.call(RPCMethods.EnginePing.self, .init())
        let id = UUID().uuidString.lowercased()
        _ = try? await client.call(RPCMethods.SessionClose.self, .init(sessionID: id))
        await client.setRPCObserver(nil)
        _ = try await client.call(RPCMethods.EnginePing.self, .init())

        let seen = records.records
        XCTAssertEqual(seen.map(\.method), ["engine.ping", "session.close"])
        XCTAssertEqual(seen[0].outcome, .result(["ts": .int(9)]))
        XCTAssertEqual(seen[1].params, ["session_id": .string(id)])
        guard case .failure(.engine(let error)) = seen[1].outcome else { return XCTFail("\(seen[1].outcome)") }
        XCTAssertEqual(error.code, .notFound)
        XCTAssertEqual(Set(seen.map(\.id)).count, 2)
    }

    // MARK: No singleton

    func testTwoClientsKeepTheirOwnState() async throws {
        let engineA = FakeEngine()
        let engineB = FakeEngine()
        engineB.welcome = FakeEngine.makeWelcome(authenticated: false)
        let a = EngineClient(configuration: engineA.configuration())
        let b = EngineClient(configuration: engineB.configuration())
        let stateA = await a.connect()
        let stateB = await b.connect()
        XCTAssertTrue(stateA.isConnected)
        guard case .unauthenticated = stateB else { return XCTFail("b: \(stateB)") }
        await a.disconnect()
        let laterA = await a.state
        let laterB = await b.state
        XCTAssertEqual(laterA, .disconnected(nil))
        XCTAssertEqual(laterB, stateB)
        XCTAssertEqual(engineB.current?.closeCalls, 0)
    }
}

/// Collects what closures running on other threads report.
final class RecordBox: @unchecked Sendable {
    private let lock = NSLock()
    private var _records: [EngineRPCRecord] = []
    private var _texts: [String] = []

    var records: [EngineRPCRecord] { lock.withLock { _records } }
    var texts: [String] { lock.withLock { _texts } }

    func append(_ record: EngineRPCRecord) { lock.withLock { _records.append(record) } }
    func append(text: String) { lock.withLock { _texts.append(text) } }
}

extension EngineClientTests {
    private func compressionVector(_ size: Int) throws -> (digest: Data, wire: Data) {
        let url = PairingLinkVectorTests.vectorsDirectory.appendingPathComponent("deflate/\(size).bin")
        let data = try Data(contentsOf: url)
        return (Data(data.prefix(32)), Data(data.dropFirst(32)))
    }

    func testBestSpeedRepliesAcrossDecoderBoundaries() throws {
        for size in [32768, 131072, 131073, 300000, 307200, 1048576] {
            let (digest, wire) = try compressionVector(size)
            let plain = try XCTUnwrap(EngineClient.inflateReply(wire, limit: 1 << 20), "size \(size)")
            XCTAssertEqual(plain.count, size)
            XCTAssertEqual(Data(SHA256.hash(data: plain)), digest)
            XCTAssertNil(EngineClient.inflateReply(wire, limit: size - 1))
            var truncated = wire
            truncated.remove(at: truncated.count - 5)
            XCTAssertNil(EngineClient.inflateReply(truncated, limit: 1 << 20))
        }
    }

    func testCompressedFrameImmediatelyAfterWelcome() async throws {
        let engine = FakeEngine()
        engine.silent = true
        engine.welcome.capabilities = [.deflate]
        var config = engine.configuration()
        config.capabilities = [.deflate]
        let client = EngineClient(configuration: config)
        let frames = StreamProbe(await client.streams([.unknown("fixture")]))
        let wire = try compressionVector(1 << 20).wire
        let connecting = Task { await client.connect() }
        try await waitUntil(2, "client hello") { engine.current?.sentFrames.isEmpty == false }
        let transport = try XCTUnwrap(engine.current)
        transport.deliver(Frame(engine.welcome))
        transport.deliverRaw(wire)
        let state = await connecting.value
        XCTAssertTrue(state.isConnected)
        let frame = try await frames.next()
        XCTAssertEqual(frame?.type, .unknown("fixture"))
        XCTAssertEqual(engine.transports.count, 1)
        await client.disconnect()
    }

    func testCompressedReply() throws {
        let wire = try XCTUnwrap(Data(base64Encoded: "wQAAkAB4nO3GsQkAMAgAsF3oZR7QCxw6Cf4/+EdJpmTXfVMnUkRERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERETk3ywD29KV"))
        let plain = Data(String(repeating: "KoeWire\r\n", count: 4096).utf8)
        XCTAssertEqual(EngineClient.inflateReply(wire, limit: 1 << 20), plain)
        for index in [1, 3, 4, 7, wire.count - 1] {
            var damaged = wire
            damaged[index] ^= 1
            XCTAssertNil(EngineClient.inflateReply(damaged, limit: 1 << 20))
        }
        XCTAssertNil(EngineClient.inflateReply(wire.dropLast(), limit: 1 << 20))
        XCTAssertNil(EngineClient.inflateReply(wire + Data([0]), limit: 1 << 20))
    }
}
