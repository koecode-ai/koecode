// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import XCTest
@testable import KoeCode

/// The local bridge: listens on 127.0.0.1 only, on a port the system picks, copies each
/// connection to its own stream both ways, takes a small fixed number of connections at once,
/// and leaves no port nor stream open once closed.
final class EngineLocalBridgeTests: XCTestCase {
    /// A stream that echoes what it is written, and counts how many were opened and closed.
    final class EchoStream: EngineBridgeStream, @unchecked Sendable {
        private let lock = NSLock()
        private var buffer = Data()
        private var waiters: [CheckedContinuation<Data, Error>] = []
        private(set) var isClosed = false

        func read(maximumBytes: Int) async throws -> Data {
            try await withCheckedThrowingContinuation { continuation in
                lock.withLock {
                    if isClosed { return continuation.resume(returning: Data()) }
                    if !buffer.isEmpty {
                        let chunk = buffer.prefix(maximumBytes)
                        buffer.removeFirst(chunk.count)
                        return continuation.resume(returning: Data(chunk))
                    }
                    waiters.append(continuation)
                }
            }
        }

        func write(_ data: Data) async throws {
            lock.withLock {
                if let waiter = waiters.first {
                    waiters.removeFirst()
                    waiter.resume(returning: data)
                } else {
                    buffer.append(data)
                }
            }
        }

        func close() async {
            let waiters = lock.withLock { () -> [CheckedContinuation<Data, Error>] in
                isClosed = true
                defer { self.waiters = [] }
                return self.waiters
            }
            for waiter in waiters { waiter.resume(returning: Data()) }
        }
    }

    final class Streams: @unchecked Sendable {
        private let lock = NSLock()
        private var _all: [EchoStream] = []
        var all: [EchoStream] { lock.withLock { _all } }
        func make() -> EchoStream {
            let stream = EchoStream()
            lock.withLock { _all.append(stream) }
            return stream
        }
    }

    private func connect(port: UInt16) async throws -> NWConnection {
        let connection = NWConnection(host: "127.0.0.1", port: NWEndpoint.Port(rawValue: port)!, using: .tcp)
        let queue = DispatchQueue(label: "bridge-test-client")
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            var done = false
            connection.stateUpdateHandler = { state in
                guard !done else { return }
                switch state {
                case .ready: done = true; continuation.resume()
                case .failed(let error), .waiting(let error): done = true; continuation.resume(throwing: error)
                default: break
                }
            }
            connection.start(queue: queue)
        }
        return connection
    }

    private func roundTrip(_ connection: NWConnection, _ text: String) async throws -> Data? {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            connection.send(content: Data(text.utf8), completion: .contentProcessed { error in
                if let error { continuation.resume(throwing: error) } else { continuation.resume() }
            })
        }
        return await receive(connection, timeout: 3)
    }

    /// The next bytes, or nil when the connection ended or nothing came in `timeout` seconds.
    private func receive(_ connection: NWConnection, timeout: TimeInterval) async -> Data? {
        await withCheckedContinuation { continuation in
            let once = NSLock()
            var resumed = false
            func resume(_ value: Data?) {
                once.withLock {
                    guard !resumed else { return }
                    resumed = true
                    continuation.resume(returning: value)
                }
            }
            connection.receive(minimumIncompleteLength: 1, maximumLength: 65_536) { data, _, isComplete, error in
                if let data, !data.isEmpty { resume(data) } else if isComplete || error != nil { resume(nil) }
            }
            DispatchQueue.global().asyncAfter(deadline: .now() + timeout) { resume(nil) }
        }
    }

    private func waitUntil(_ condition: () -> Bool) async {
        let deadline = Date().addingTimeInterval(3)
        while !condition(), Date() < deadline { try? await Task.sleep(for: .milliseconds(20)) }
    }

    func testCopiesEachConnectionToItsOwnStreamOnASystemPort() async throws {
        let streams = Streams()
        let bridge = EngineLocalBridge { streams.make() }
        let port = try await bridge.open()
        XCTAssertNotEqual(port, 0)
        let first = try await connect(port: port)
        let second = try await connect(port: port)
        let firstEcho = try await roundTrip(first, "hello")
        let secondEcho = try await roundTrip(second, "world")
        XCTAssertEqual(firstEcho, Data("hello".utf8))
        XCTAssertEqual(secondEcho, Data("world".utf8))
        XCTAssertEqual(streams.all.count, 2)
        XCTAssertEqual(bridge.activeConnections, 2)
        first.cancel()
        second.cancel()
        bridge.close()
    }

    func testTwoBridgesGetDifferentPorts() async throws {
        let one = EngineLocalBridge { EchoStream() }
        let two = EngineLocalBridge { EchoStream() }
        let portOne = try await one.open()
        let portTwo = try await two.open()
        XCTAssertNotEqual(portOne, portTwo)
        one.close()
        two.close()
    }

    func testRefusesConnectionsAboveTheMaximum() async throws {
        let streams = Streams()
        let bridge = EngineLocalBridge(maximumConnections: 2) { streams.make() }
        let port = try await bridge.open()
        let first = try await connect(port: port)
        let second = try await connect(port: port)
        _ = try await roundTrip(first, "a")
        _ = try await roundTrip(second, "b")
        let third = try await connect(port: port)
        let thirdEcho = try await roundTrip(third, "c")
        XCTAssertNil(thirdEcho, "a third connection is cut, not piped")
        XCTAssertEqual(streams.all.count, 2)
        // A slot that frees up takes the next connection.
        first.cancel()
        await waitUntil { bridge.activeConnections < 2 }
        let fourth = try await connect(port: port)
        let fourthEcho = try await roundTrip(fourth, "d")
        XCTAssertEqual(fourthEcho, Data("d".utf8))
        for connection in [second, third, fourth] { connection.cancel() }
        bridge.close()
    }

    func testClosingCutsConnectionsStreamsAndThePort() async throws {
        let streams = Streams()
        let bridge = EngineLocalBridge { streams.make() }
        let port = try await bridge.open()
        let connection = try await connect(port: port)
        _ = try await roundTrip(connection, "x")
        bridge.close()
        await waitUntil { streams.all.allSatisfy(\.isClosed) && bridge.activeConnections == 0 }
        XCTAssertTrue(streams.all.allSatisfy(\.isClosed))
        let after = await receive(connection, timeout: 2)
        XCTAssertNil(after)
        // Nobody listens on the port any more.
        do {
            let late = try await connect(port: port)
            late.cancel()
            XCTFail("the port is still open")
        } catch {}
    }

    final class Count: @unchecked Sendable {
        private let lock = NSLock()
        private var value = 0
        func add() { lock.withLock { value += 1 } }
        var count: Int { lock.withLock { value } }
    }

    /// The system takes the listener away (iOS does with the sockets of an app it suspends): the
    /// bridge says so once, its connections and streams are cut, and nobody listens on its port.
    func testABridgeTakenAwaySaysItEndedOnce() async throws {
        let streams = Streams()
        let ended = Count()
        let bridge = EngineLocalBridge { streams.make() }
        bridge.onEnded = { ended.add() }
        let port = try await bridge.open()
        let connection = try await connect(port: port)
        _ = try await roundTrip(connection, "x")
        bridge.cut()
        await waitUntil { ended.count == 1 && streams.all.allSatisfy(\.isClosed) }
        XCTAssertEqual(ended.count, 1)
        XCTAssertTrue(streams.all.allSatisfy(\.isClosed))
        let after = await receive(connection, timeout: 2)
        XCTAssertNil(after)
        bridge.close()
        bridge.cut()
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(ended.count, 1, "once")
        do {
            let late = try await connect(port: port)
            late.cancel()
            XCTFail("the port is still open")
        } catch {}
    }

    /// Closing is asked for: it is not an end to report.
    func testClosingIsNotAnEnd() async throws {
        let ended = Count()
        let bridge = EngineLocalBridge { EchoStream() }
        bridge.onEnded = { ended.add() }
        _ = try await bridge.open()
        bridge.close()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(ended.count, 0)
    }

    func testAStreamThatCannotOpenCutsTheConnection() async throws {
        let bridge = EngineLocalBridge { throw EngineTransportError.notOpen }
        let port = try await bridge.open()
        let connection = try await connect(port: port)
        let echo = try await roundTrip(connection, "x")
        XCTAssertNil(echo)
        await waitUntil { bridge.activeConnections == 0 }
        XCTAssertEqual(bridge.activeConnections, 0)
        connection.cancel()
        bridge.close()
    }

    func testOnlyLoopbackEndpointsAreAccepted() {
        XCTAssertTrue(EngineLocalBridge.isLoopback(.hostPort(host: "127.0.0.1", port: 9)))
        XCTAssertTrue(EngineLocalBridge.isLoopback(.hostPort(host: "::1", port: 9)))
        XCTAssertFalse(EngineLocalBridge.isLoopback(.hostPort(host: "192.168.1.4", port: 9)))
        XCTAssertFalse(EngineLocalBridge.isLoopback(.hostPort(host: "studio.local", port: 9)))
    }
}
