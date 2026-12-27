// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Unix transport of the KoeWire client core.
///
/// Network's `NWProtocolWebSocket` does not work over `NWEndpoint.unix` (it fails before the
/// Upgrade), so the transport carries its own RFC 6455 client (see `EngineUnixTransport`). The
/// first test checks it end to end.
/// The engine always comes from the harness, never launched here.
final class EngineUnixTransportTests: XCTestCase {
    /// The Upgrade is accepted (open returns), `auth_status` arrives as a binary frame, a
    /// binary `hello` gets `welcome`, and a ping gets its pong.
    func testProbeWebSocketOverUnixSocketAgainstTheEngine() async throws {
        let engine = try EngineHarness.start(for: self)
        let transport = EngineUnixTransport(socketPath: engine.socketPath)
        let events = StreamProbe(transport.incoming)

        do {
            try await within(5, "open (WebSocket Upgrade over the Unix socket)") { try await transport.open() }
        } catch {
            return XCTFail("open failed: \(error)\nEngine log:\n\(engine.logSinceStart())")
        }

        let first = try await events.next(within: 5, "auth_status")
        guard case .message(.binary(let authData))? = first else {
            return XCTFail("first event is not a binary message: \(String(describing: first))\n\(engine.logSinceStart())")
        }
        guard case .authStatus(let auth) = try Frame.decode(authData).message else {
            return XCTFail("first frame is not auth_status")
        }
        XCTAssertTrue(auth.authenticated)
        XCTAssertFalse(auth.appVersion.isEmpty)

        let hello = Hello(protocolVersion: Int64(KoeWire.KoeProtocol.version),
                          minProtocolVersion: Int64(KoeWire.KoeProtocol.minVersion),
                          client: ClientInfo(kind: .macApp, deviceName: "probe", appVersion: "test"))
        try await transport.send(.binary(Frame(hello).encode()))

        let second = try await events.next(within: 5, "welcome")
        guard case .message(.binary(let welcomeData))? = second else {
            return XCTFail("no binary welcome: \(String(describing: second))\n\(engine.logSinceStart())")
        }
        guard case .welcome(let welcome) = try Frame.decode(welcomeData).message else {
            return XCTFail("second frame is not welcome\n\(engine.logSinceStart())")
        }
        XCTAssertTrue(welcome.authenticated)
        XCTAssertFalse(welcome.engine.engineID.isEmpty)
        XCTAssertGreaterThan(welcome.maxFrameBytes, 0)

        try await within(5, "pong") { try await transport.ping() }

        // An rpc round trip over the raw transport: engine.ping answered in MessagePack.
        let rpc = RPC(id: "probe-1", RPCMethods.EnginePing.self, params: RPCMethods.EnginePing.Params())
        try await transport.send(.binary(Frame(rpc).encode()))
        let third = try await events.next(within: 5, "rpc_result")
        guard case .message(.binary(let resultData))? = third,
              case .rpcResult(let result) = try Frame.decode(resultData).message else {
            return XCTFail("no binary rpc_result: \(String(describing: third))")
        }
        XCTAssertEqual(result.id, "probe-1")
        XCTAssertNil(result.error)

        transport.close()
        let rest = try await events.rest()
        XCTAssertEqual(rest, [.dropped(.closedLocally)])
        XCTAssertTrue(engine.isRunning)
    }

    /// The test hook cuts without a close frame; the stream ends as a failure, not a local close.
    func testCutForTestingEndsTheStreamAsALostConnection() async throws {
        let engine = try EngineHarness.start(for: self)
        let transport = EngineUnixTransport(socketPath: engine.socketPath)
        let events = StreamProbe(transport.incoming)
        try await within(5, "open") { try await transport.open() }
        _ = try await events.next(within: 5, "auth_status")

        transport.cutForTesting()
        let last = try await events.rest().last
        guard case .dropped(.failed(.connectionLost))? = last else {
            return XCTFail("unexpected end: \(String(describing: last))")
        }
        do {
            try await transport.send(.binary(Data([0x80])))
            XCTFail("send after the cut succeeded")
        } catch let error as EngineTransportError {
            XCTAssertEqual(error, .notOpen)
        }
        XCTAssertTrue(engine.isRunning)
    }

    /// Nobody listens on the path: `open` fails with a typed error, quickly, off the
    /// main thread, and the stream ends with that failure.
    func testOpenFailsTypedWhenNobodyListens() async throws {
        let path = "/tmp/koe-c1-nobody-\(UUID().uuidString.prefix(8))"
        let transport = EngineUnixTransport(socketPath: path)
        let began = Date()
        do {
            try await within(10, "open to \(path)") { try await transport.open() }
            XCTFail("open succeeded with nobody listening")
        } catch let error as EngineTransportError {
            guard case .connectionFailed = error else { return XCTFail("unexpected error \(error)") }
        }
        XCTAssertLessThan(Date().timeIntervalSince(began), 5)
        let events = try await StreamProbe(transport.incoming).rest()
        guard events.count == 1, case .dropped(.failed(.connectionFailed))? = events.first else {
            return XCTFail("the stream does not end with the failure: \(events)")
        }
    }

    /// Edge case: a path longer than `sockaddr_un` holds fails with an error that says so.
    func testOpenRejectsATooLongSocketPath() async throws {
        let path = "/tmp/" + String(repeating: "k", count: 120)
        let transport = EngineUnixTransport(socketPath: path)
        do {
            try await transport.open()
            XCTFail("open succeeded")
        } catch let error as EngineTransportError {
            XCTAssertEqual(error, .socketPathTooLong(path: path, maxBytes: EngineUnixTransport.maxSocketPathBytes))
        }
        XCTAssertEqual(EngineUnixTransport.maxSocketPathBytes, 103)
    }

    func testSendAndPingBeforeOpenFailAsNotOpen() async throws {
        let transport = EngineUnixTransport(socketPath: "/tmp/unused")
        do {
            try await transport.send(.binary(Data()))
            XCTFail("send succeeded")
        } catch let error as EngineTransportError {
            XCTAssertEqual(error, .notOpen)
        }
        do {
            try await transport.ping()
            XCTFail("ping succeeded")
        } catch let error as EngineTransportError {
            XCTAssertEqual(error, .notOpen)
        }
    }
}
