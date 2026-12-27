// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Network
import XCTest
@testable import KoeCode

/// The loopback tunnel dialer against a fake engine: the exact `CONNECT`, the device's
/// certificate and the engine's pin, every answer that is not `200` failing once and without
/// hanging, the bytes that come with the `200`, and no dial at all without a route.
final class EngineTunnelDialerTests: XCTestCase {
    private var root: URL?
    private var engines: [FakeTunnelEngine] = []

    override func tearDown() async throws {
        for engine in engines { engine.stop() }
        if let root { try? FileManager.default.removeItem(at: root) }
        try await super.tearDown()
    }

    private func identity(_ name: String) throws -> IOSTestIdentity {
        if root == nil {
            let dir = FileManager.default.temporaryDirectory
                .appendingPathComponent("tunnel-dialer-\(UUID().uuidString.prefix(8))", isDirectory: true)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            root = dir
        }
        return try IOSTestIdentity.make(commonName: name, in: try XCTUnwrap(root))
    }

    private struct Rig {
        let engine: FakeTunnelEngine
        let device: IOSTestIdentity
        let dialer: EngineTunnelDialer
    }

    private func rig(timeout: Duration = .seconds(10), pin: Data? = nil) async throws -> Rig {
        let engineIdentity = try identity("Engine")
        let device = try identity("iPhone")
        let engine = try await FakeTunnelEngine.start(identity: engineIdentity)
        engines.append(engine)
        var timing = EngineTunnelDialer.Timing()
        timing.responseTimeout = timeout
        let route = EngineTunnelRoute(endpoint: engine.endpoint, identity: device.device,
                                      trust: .pinned(pin ?? engine.certificateDER), engineLabel: "test-engine")
        let dialer = EngineTunnelDialer(timing: timing) { route }
        return Rig(engine: engine, device: device, dialer: dialer)
    }

    private func failure(of dialer: EngineTunnelDialer, port: UInt16) async -> EngineTunnelError? {
        do {
            let stream = try await dialer.open(port: port)
            await stream.close()
            return nil
        } catch {
            return error as? EngineTunnelError
        }
    }

    // MARK: The dial

    /// The engine's port on loopback was, a moment ago, the client's end of another connection of
    /// the app, which waits in TIME_WAIT: the dial takes a source port of its own and gets there.
    func testReachesAPortThatAClosedConnectionJustLeft() async throws {
        let rig = try await rig()
        let stream = try await rig.dialer.open(port: 5173)
        let left = try XCTUnwrap(rig.engine.clientPorts.first)
        await stream.close()
        rig.engine.stop()

        var bound: LocalSocket?
        for _ in 0..<200 where bound == nil {
            bound = LocalSocket.listen(port: left, family: .ipv4, reuse: true)
            if bound == nil { try await Task.sleep(for: .milliseconds(10)) }
        }
        let listener = try XCTUnwrap(bound, "the closed connection let its port go")
        defer { listener.close() }
        let route = EngineTunnelRoute(endpoint: EngineTCPEndpoint(host: "127.0.0.1", port: left), identity: rig.device.device,
                                      trust: .pinned(rig.engine.certificateDER), engineLabel: "test-engine")
        var timing = EngineTunnelDialer.Timing()
        timing.responseTimeout = .seconds(1)
        let error = await failure(of: EngineTunnelDialer(timing: timing) { route }, port: 5173)
        XCTAssertEqual(error, .timedOut, "connected to a listener that never answers")
    }

    // MARK: The request and the identity

    func testSendsExactlyTheConnectForLocalhostAndPresentsTheDeviceCertificate() async throws {
        let rig = try await rig()
        let stream = try await rig.dialer.open(port: 5173)
        XCTAssertEqual(rig.engine.requests, [Data("CONNECT localhost:5173 HTTP/1.1\r\nHost: localhost:5173\r\n\r\n".utf8)])
        XCTAssertEqual(rig.engine.clientCertificates, [rig.device.certificateDER])
        XCTAssertEqual(stream.port, 5173)
        try await stream.write(Data("GET / HTTP/1.1\r\nHost: evil.example\r\n\r\n".utf8))
        let echoed = try await stream.read(maximumBytes: 4096)
        XCTAssertEqual(echoed, Data("GET / HTTP/1.1\r\nHost: evil.example\r\n\r\n".utf8),
                       "the bytes go through unchanged, whatever their Host")
        await stream.close()
        XCTAssertEqual(rig.engine.requests.count, 1, "one request per connection")
    }

    func testEachTunnelIsANewConnection() async throws {
        let rig = try await rig()
        let one = try await rig.dialer.open(port: 5173)
        let two = try await rig.dialer.open(port: 8080)
        XCTAssertEqual(rig.engine.accepted, 2)
        XCTAssertEqual(rig.engine.requests.map { String(decoding: $0, as: UTF8.self).split(separator: "\r\n").first },
                       ["CONNECT localhost:5173 HTTP/1.1", "CONNECT localhost:8080 HTTP/1.1"])
        await one.close()
        await two.close()
    }

    func testBytesThatComeWithThe200ReachTheStream() async throws {
        let rig = try await rig()
        rig.engine.answer = { _ in .open(extra: Data("HTTP/1.1 101 early".utf8)) }
        let stream = try await rig.dialer.open(port: 5173)
        let first = try await stream.read(maximumBytes: 4096)
        XCTAssertEqual(first, Data("HTTP/1.1 101 early".utf8))
        await stream.close()
    }

    func testAnotherEngineCertificateFailsBeforeAnyRequest() async throws {
        let other = try identity("Another engine")
        let rig = try await rig(pin: other.certificateDER)
        let error = await failure(of: rig.dialer, port: 5173)
        XCTAssertEqual(error, .certificateRejected)
        XCTAssertTrue(rig.engine.clientCertificates.isEmpty)
        XCTAssertEqual(rig.engine.bytesReceived, 0)
        XCTAssertEqual(rig.engine.requests, [])
    }

    func testWithoutARouteNothingIsDialled() async throws {
        let rig = try await rig()
        let dialer = EngineTunnelDialer { nil }
        let error = await failure(of: dialer, port: 5173)
        XCTAssertEqual(error, .unavailable)
        XCTAssertEqual(rig.engine.accepted, 0)
    }

    // MARK: Answers that are not a tunnel

    func testRefusalsFailOnceWithTheirStatus() async throws {
        let rig = try await rig()
        for status in [403, 429, 503, 502] {
            rig.engine.answer = { _ in .status(status) }
            let before = rig.engine.accepted
            let error = await failure(of: rig.dialer, port: 5173)
            XCTAssertEqual(error, .refused(status: status))
            XCTAssertEqual(rig.engine.accepted, before + 1, "no retry after \(status)")
        }
    }

    func testALineThatIsNotHTTPIsMalformed() async throws {
        let rig = try await rig()
        rig.engine.answer = { _ in .raw(Data("SSH-2.0-OpenSSH\r\n\r\n".utf8), close: false) }
        let error = await failure(of: rig.dialer, port: 5173)
        XCTAssertEqual(error, .malformedResponse)
    }

    /// The limits every app shares (the design's §9), at their default values: the tests above
    /// shorten the times, so these are pinned here.
    func testTheDefaultLimitsAreTheOnesEveryAppShares() {
        XCTAssertEqual(EngineTunnelDialer.Timing().responseTimeout, .seconds(10))
        XCTAssertEqual(EngineTunnelDialer.maximumResponseHeadBytes, 4096)
        XCTAssertEqual(EngineLoopbackMirror.defaultMaximumConnections, 64)
        XCTAssertEqual(MacLoopbackProxy.Limits().tunnelsPerEngine, 64)
        XCTAssertEqual(MacLoopbackProxy.Limits().headTimeout, .seconds(10))
        XCTAssertEqual(LoopbackProxyRules.maximumHeadBytes, 4096)
    }

    func testAHeadOver4KiBFailsWithOrWithoutItsEnd() async throws {
        let rig = try await rig()
        let big = "HTTP/1.1 200 OK\r\nX-Padding: " + String(repeating: "a", count: 5000)
        rig.engine.answer = { _ in .raw(Data(big.utf8), close: false) }
        let open = await failure(of: rig.dialer, port: 5173)
        XCTAssertEqual(open, .responseTooLarge)
        rig.engine.answer = { _ in .raw(Data((big + "\r\n\r\n").utf8), close: false) }
        let ended = await failure(of: rig.dialer, port: 5173)
        XCTAssertEqual(ended, .responseTooLarge)
    }

    func testAnEngineThatClosesMidAnswerFails() async throws {
        let rig = try await rig()
        rig.engine.answer = { _ in .raw(Data("HTTP/1.1 20".utf8), close: true) }
        let error = await failure(of: rig.dialer, port: 5173)
        XCTAssertEqual(error, .closedBeforeResponse)
        // A close with no byte at all: how the engine turns away a device it does not let in.
        rig.engine.answer = { _ in .raw(Data(), close: true) }
        let empty = await failure(of: rig.dialer, port: 5173)
        XCTAssertEqual(empty, .closedBeforeResponse)
    }

    func testAnEngineThatNeverAnswersTimesOut() async throws {
        let rig = try await rig(timeout: .milliseconds(500))
        rig.engine.answer = { _ in .silent }
        let started = ContinuousClock.now
        let error = await failure(of: rig.dialer, port: 5173)
        XCTAssertEqual(error, .timedOut)
        XCTAssertLessThan(ContinuousClock.now - started, .seconds(5))
        XCTAssertEqual(rig.engine.accepted, 1)
    }

    func testTheParserReadsOnlyAStatusLine() {
        func parse(_ text: String) -> Result<Data, EngineTunnelError>? {
            EngineTunnelDialerTests.parse(Data(text.utf8))
        }
        XCTAssertNil(parse("HTTP/1.1 200 OK\r\n"), "not complete yet")
        XCTAssertEqual(try parse("HTTP/1.1 200 OK\r\n\r\nrest")?.get(), Data("rest".utf8))
        XCTAssertEqual(try parse("HTTP/1.0 200 Connection established\r\n\r\n")?.get(), Data())
        XCTAssertEqual(parse("HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n").flatMap(Self.error), .refused(status: 403))
        XCTAssertEqual(parse("HTTP/2 200\r\n\r\n").flatMap(Self.error), .malformedResponse)
        XCTAssertEqual(parse("HTTP/1.1 2000 OK\r\n\r\n").flatMap(Self.error), .malformedResponse)
        XCTAssertEqual(parse("\r\n\r\n").flatMap(Self.error), .malformedResponse)
    }

    private static func parse(_ head: Data) -> Result<Data, EngineTunnelError>? {
        EngineTunnelDialer.parseResponseHead(head)
    }

    private static func error(_ result: Result<Data, EngineTunnelError>) -> EngineTunnelError? {
        if case .failure(let error) = result { return error }
        return nil
    }

    // MARK: The route

    func testTheRouteIsTheLiveConnectionsWayOnlyWithTheCapability() async {
        let lan = EngineTCPEndpoint(host: "192.168.1.20", port: 8765)
        let none = await HostConnection.tunnelEndpoint(capabilities: [], path: .lan, direct: lan) {
            XCTFail("no bridge without the capability"); return 1
        }
        XCTAssertNil(none)
        let direct = await HostConnection.tunnelEndpoint(capabilities: [.localhostTunnel], path: .lan, direct: lan) { 1 }
        XCTAssertEqual(direct, lan)
        let tailscale = EngineTCPEndpoint(host: "100.100.1.2", port: 8765)
        let viaTailscale = await HostConnection.tunnelEndpoint(capabilities: [.localhostTunnel], path: .tailscale,
                                                               direct: tailscale) { 1 }
        XCTAssertEqual(viaTailscale, tailscale)
        let bridge = await HostConnection.tunnelEndpoint(capabilities: [.localhostTunnel], path: .tailcatRelay,
                                                         direct: nil) { 50123 }
        XCTAssertEqual(bridge, EngineTCPEndpoint(host: "127.0.0.1", port: 50123))
        let noBridge = await HostConnection.tunnelEndpoint(capabilities: [.localhostTunnel], path: .tailcatDirect,
                                                           direct: nil) { nil }
        XCTAssertNil(noBridge)
        let notUp = await HostConnection.tunnelEndpoint(capabilities: [.localhostTunnel], path: nil, direct: nil) { 1 }
        XCTAssertNil(notUp)
    }

    @MainActor
    func testAConnectionThatIsNotUpDialsNothing() async throws {
        let rig = try await rig()
        let configuration = HostConnection.Configuration(primary: rig.engine.endpoint, fallback: nil,
                                                         identity: rig.device.device,
                                                         trust: .pinned(rig.engine.certificateDER),
                                                         client: IOSClientScenarios.phoneInfo())
        let host = HostConnection(configuration: configuration, appState: nil)
        defer { Task { await host.stop() } }
        XCTAssertFalse(host.offersLoopbackTunnel)
        let error = await failure(of: host.tunnelDialer, port: 5173)
        XCTAssertEqual(error, .unavailable)
        XCTAssertEqual(rig.engine.accepted, 0)
    }

    func testTheDeviceAnnouncesTheTunnelInItsHello() {
        XCTAssertTrue(HostConnection.clientCapabilities.contains(.localhostTunnel))
    }

    // MARK: The Tailcat bridge

    func testTheTailcatBridgeTakesTheKoeWireConnectionAndTheEnginesTunnels() async throws {
        XCTAssertEqual(EngineLocalBridge.tunnelMaximumConnections,
                       EngineLocalBridge.defaultMaximumConnections + EngineLocalBridge.engineTunnelsPerDevice)
        XCTAssertEqual(EngineLocalBridge.engineTunnelsPerDevice, 32)
        let bridge = EngineLocalBridge(maximumConnections: EngineLocalBridge.tunnelMaximumConnections) {
            EngineLocalBridgeTests.EchoStream()
        }
        let port = try await bridge.open()
        var connections: [NWConnection] = []
        for index in 0..<(1 + EngineLocalBridge.engineTunnelsPerDevice) {
            let connection = try await Self.connect(port: port)
            connections.append(connection)
            let echo = try await Self.roundTrip(connection, "c\(index)")
            XCTAssertEqual(echo, Data("c\(index)".utf8), "connection \(index) is piped")
        }
        XCTAssertEqual(bridge.activeConnections, 33)
        for connection in connections { connection.cancel() }
        bridge.close()
    }

    private static func connect(port: UInt16) async throws -> NWConnection {
        let connection = NWConnection(host: "127.0.0.1", port: NWEndpoint.Port(rawValue: port)!, using: .tcp)
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            let once = TunnelTestOnce()
            connection.stateUpdateHandler = { state in
                switch state {
                case .ready: if once.claim() { continuation.resume() }
                case .failed(let error), .waiting(let error): if once.claim() { continuation.resume(throwing: error) }
                default: break
                }
            }
            connection.start(queue: DispatchQueue(label: "tunnel-bridge-test-client"))
        }
        return connection
    }

    private static func roundTrip(_ connection: NWConnection, _ text: String) async throws -> Data? {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            connection.send(content: Data(text.utf8), completion: .contentProcessed { error in
                if let error { continuation.resume(throwing: error) } else { continuation.resume() }
            })
        }
        return await withCheckedContinuation { continuation in
            let once = TunnelTestOnce()
            @Sendable func resume(_ value: Data?) {
                if once.claim() { continuation.resume(returning: value) }
            }
            connection.receive(minimumIncompleteLength: 1, maximumLength: 65_536) { data, _, isComplete, error in
                if let data, !data.isEmpty { resume(data) } else if isComplete || error != nil { resume(nil) }
            }
            DispatchQueue.global().asyncAfter(deadline: .now() + 3) { resume(nil) }
        }
    }
}
