// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The dial order: the direct hosts first, the tunnel in parallel once they have not answered
/// in the tunnel delay (or failed), the first welcome wins with the order as tie-break, and
/// every loser is closed, the tunnel too when a direct host wins.
final class EngineDialTransportTests: XCTestCase {
    final class FakeTransport: EnginePairingTransport, @unchecked Sendable {
        let delay: Duration
        let fails: Bool
        let failure: EngineTransportError
        let certificate: Data
        let endpoint: EngineTCPEndpoint
        private let lock = NSLock()
        private var _closed = false
        private var waiter: CheckedContinuation<Void, Error>?
        var closed: Bool { lock.withLock { _closed } }

        init(delay: Duration, fails: Bool = false,
             failure: EngineTransportError = .connectionFailed(posixCode: ECONNREFUSED, description: "refused"),
             certificate: Data = Data([1]),
             endpoint: EngineTCPEndpoint = EngineTCPEndpoint(host: "192.168.1.5", port: 9000)) {
            peer = EngineTransportDouble(engine: engine)
            self.delay = delay
            self.fails = fails
            self.failure = failure
            self.certificate = certificate
            self.endpoint = endpoint
        }

        var serverCertificateDER: Data? { certificate }
        var connectedEndpoint: EngineTCPEndpoint? { endpoint }
        private let engine = FakeEngine()
        private let peer: EngineTransportDouble
        var incoming: AsyncStream<EngineTransportEvent> { peer.incoming }

        func open() async throws {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
                lock.withLock { waiter = continuation }
                let delay = delay, fails = fails, failure = failure
                Task {
                    try? await Task.sleep(for: delay)
                    self.settle(fails ? failure : nil)
                }
            }
            try await peer.open()
        }

        private func settle(_ error: EngineTransportError?) {
            let waiter = lock.withLock { () -> CheckedContinuation<Void, Error>? in
                defer { self.waiter = nil }
                return self.waiter
            }
            if let error { waiter?.resume(throwing: error) } else { waiter?.resume() }
        }

        func send(_ message: EngineTransportMessage) async throws { try await peer.send(message) }
        var lastReceived: ContinuousClock.Instant? { peer.lastReceived }
        func ping() async throws {}
        func close() {
            lock.withLock { _closed = true }
            peer.close()
            settle(.connectionLost(posixCode: nil, description: "closed"))
        }
    }

    final class Made: @unchecked Sendable {
        private let lock = NSLock()
        private var _tunnelTransports: [FakeTransport] = []
        var tunnelTransports: [FakeTransport] { lock.withLock { _tunnelTransports } }
        func add(_ transport: FakeTransport) { lock.withLock { _tunnelTransports.append(transport) } }
    }

    private func dial(direct: FakeTransport?, tunnel: FakeEngineTunnel?, tunnelOpen: Duration = .milliseconds(10),
                      tunnelFailure: EngineTransportError? = nil,
                      tunnelCertificate: Data = Data([1]), accepts: (@Sendable (Data?) -> Bool)? = nil,
                      made: Made = Made()) -> EngineDialTransport {
        EngineDialTransport(
            direct: [direct?.endpoint].compactMap { $0 },
            tunnel: tunnel,
            accepts: accepts, make: { endpoint in
                if let direct, endpoint == direct.endpoint { return direct }
                let transport = FakeTransport(delay: tunnelOpen, fails: tunnelFailure != nil,
                                              failure: tunnelFailure ?? .notOpen, certificate: tunnelCertificate,
                                              endpoint: endpoint)
                made.add(transport)
                return transport
            })
    }

    private func settle() async {
        try? await Task.sleep(for: .milliseconds(100))
    }

    func testFastLANWinsWithoutStartingTheTunnel() async throws {
        let lan = FakeTransport(delay: .milliseconds(20))
        let tunnel = FakeEngineTunnel(delay: .milliseconds(10), path: .tailcatRelay)
        let transport = dial(direct: lan, tunnel: tunnel)
        try await transport.testGreeting()
        XCTAssertTrue(transport.winningTransport === lan)
        XCTAssertEqual(transport.path, .direct)
        XCTAssertEqual(transport.connectedEndpoint, lan.endpoint)
        await settle()
        XCTAssertTrue(tunnel.opens.isEmpty, "the tunnel waits for the LAN's 400 ms")
        XCTAssertEqual(tunnel.closes, 1, "no tunnel stays open next to the LAN")
    }

    func testLANWinsTwentyTimesOutOfTwenty() async throws {
        for _ in 0..<20 {
            let lan = FakeTransport(delay: .milliseconds(5))
            let transport = dial(direct: lan, tunnel: FakeEngineTunnel(delay: .milliseconds(1), path: .tailcatRelay))
            try await transport.testGreeting()
            XCTAssertEqual(transport.path, .direct)
        }
    }

    func testSlowLANStartsTheTunnelAfterTheDelayAndLosesToIt() async throws {
        let lan = FakeTransport(delay: .seconds(5))
        let tunnel = FakeEngineTunnel(delay: .milliseconds(10), path: .tailcatRelay)
        let made = Made()
        let transport = dial(direct: lan, tunnel: tunnel, made: made)
        let start = Date()
        try await transport.testGreeting()
        let started = try XCTUnwrap(tunnel.opens.first)
        XCTAssertGreaterThanOrEqual(started.timeIntervalSince(start), 0.35)
        XCTAssertTrue(transport.winningTransport === made.tunnelTransports.first)
        XCTAssertEqual(transport.path, .tailcat)
        let sample = await transport.currentPath()
        XCTAssertEqual(sample, .tailcatRelay)
        XCTAssertNil(transport.connectedEndpoint, "the bridge's port is no host of the engine")
        XCTAssertTrue(lan.closed, "the losing direct attempt is closed")
        XCTAssertEqual(tunnel.closes, 0)
    }

    func testFailedLANStartsTheTunnelAtOnce() async throws {
        let lan = FakeTransport(delay: .milliseconds(10), fails: true)
        let tunnel = FakeEngineTunnel(delay: .milliseconds(10), path: .tailcatRelay)
        let start = Date()
        let transport = dial(direct: lan, tunnel: tunnel)
        try await transport.testGreeting()
        let started = try XCTUnwrap(tunnel.opens.first)
        XCTAssertLessThan(started.timeIntervalSince(start), 0.3)
        XCTAssertEqual(transport.path, .tailcat)
        let sample = await transport.currentPath()
        XCTAssertEqual(sample, .tailcatRelay)
    }

    func testTheLANStillWinsWhenItOpensJustAfterTheTunnel() async throws {
        // The tunnel opens at ~420 ms, the LAN at ~480 ms, within the 150 ms of grace.
        let lan = FakeTransport(delay: .milliseconds(480))
        let tunnel = FakeEngineTunnel(delay: .milliseconds(5), path: .tailcatRelay)
        let made = Made()
        let transport = dial(direct: lan, tunnel: tunnel, tunnelOpen: .milliseconds(5), made: made)
        try await transport.testGreeting()
        XCTAssertTrue(transport.winningTransport === lan)
        XCTAssertEqual(transport.path, .direct)
        await settle()
        XCTAssertTrue(try XCTUnwrap(made.tunnelTransports.first).closed)
        XCTAssertEqual(tunnel.pathReads, 0)
        XCTAssertEqual(tunnel.closes, 1)
    }

    func testOnlyTheTunnelWithoutDirectHosts() async throws {
        let tunnel = FakeEngineTunnel(delay: .milliseconds(10), path: .tailcatRelay)
        let transport = dial(direct: nil, tunnel: tunnel)
        let start = Date()
        try await transport.testGreeting()
        XCTAssertLessThan(Date().timeIntervalSince(start), 0.3)
        XCTAssertEqual(transport.path, .tailcat)
        let sample = await transport.currentPath()
        XCTAssertEqual(sample, .tailcatRelay)
    }

    func testEverythingFailingFailsTheAttemptOnce() async throws {
        let lan = FakeTransport(delay: .milliseconds(5), fails: true)
        let tunnel = FakeEngineTunnel(delay: .milliseconds(10), fails: true, path: .tailcatRelay)
        let transport = dial(direct: lan, tunnel: tunnel)
        do {
            try await transport.testGreeting()
            XCTFail("opened")
        } catch {}
        XCTAssertEqual(tunnel.opens.count, 1, "one tunnel try per attempt: the core's wait spaces the next")
    }

    func testABridgePortThatRefusesIsToldToTheTunnelAndNoOtherFailureIs() async throws {
        let refused = FakeEngineTunnel(port: 50_001, path: .tailcatRelay)
        do {
            try await dial(direct: nil, tunnel: refused,
                           tunnelFailure: .connectionFailed(posixCode: ECONNREFUSED, description: "refused")).testGreeting()
            XCTFail("opened")
        } catch {}
        XCTAssertEqual(refused.refusedPorts, [50_001], "the tunnel forgets the port nobody listens on")

        for failure: EngineTransportError in [.connectionFailed(posixCode: ETIMEDOUT, description: "timed out"),
                                              .connectionFailed(posixCode: nil, description: "TLS"),
                                              .connectionLost(posixCode: ECONNREFUSED, description: "lost")] {
            let tunnel = FakeEngineTunnel(port: 50_002, path: .tailcatRelay)
            do {
                try await dial(direct: nil, tunnel: tunnel, tunnelFailure: failure).testGreeting()
                XCTFail("opened")
            } catch {}
            XCTAssertEqual(tunnel.refusedPorts, [], "\(failure) is no refusal: the tunnel keeps its bridge")
        }
    }

    func testACertificateThatIsNotTheLinksIsRefusedAndTheOtherWayWins() async throws {
        let wrongLAN = FakeTransport(delay: .milliseconds(5), certificate: Data([9]))
        let tunnel = FakeEngineTunnel(delay: .milliseconds(10), path: .tailcatRelay)
        let transport = dial(direct: wrongLAN, tunnel: tunnel, accepts: { $0 == Data([1]) })
        try await transport.testGreeting()
        XCTAssertTrue(wrongLAN.closed)
        XCTAssertEqual(transport.path, .tailcat)
        let sample = await transport.currentPath()
        XCTAssertEqual(sample, .tailcatRelay)
        XCTAssertEqual(transport.serverCertificateDER, Data([1]))
    }

    func testOnlyRefusedCertificatesEndInRejection() async throws {
        let wrongLAN = FakeTransport(delay: .milliseconds(5), certificate: Data([9]))
        let transport = dial(direct: wrongLAN, tunnel: FakeEngineTunnel(delay: .milliseconds(10), path: .tailcatRelay), tunnelCertificate: Data([9]),
                             accepts: { $0 == Data([1]) })
        do {
            try await transport.testGreeting()
            XCTFail("opened")
        } catch {
            XCTAssertEqual(error as? EngineTransportError, .serverCertificateRejected)
        }
    }

    final class Ending: @unchecked Sendable {
        private let lock = NSLock()
        private var _error: Error?
        private var _ended = false
        var transport: EngineDialTransport?
        func end(_ error: Error?) { lock.withLock { _ended = true; _error = error } }
        var ended: Bool { lock.withLock { _ended } }
        var error: Error? { lock.withLock { _error } }
    }

    /// `close()` while `open()` begins its race (here, while it makes the direct transport): the
    /// open ends with `notOpen` and the direct transport is closed, instead of the race waiting
    /// for ever for attempts it never launches.
    func testACloseWhileTheAttemptBeginsEndsTheOpen() async throws {
        let lan = FakeTransport(delay: .seconds(5))
        let ending = Ending()
        let transport = EngineDialTransport(
            direct: [lan.endpoint], tunnel: FakeEngineTunnel(), make: { _ in
                ending.transport?.close()
                return lan
            })
        ending.transport = transport
        // Not awaited: an open that never returns must fail the test, not hang it.
        Task {
            do {
                try await transport.testGreeting()
                ending.end(nil)
            } catch {
                ending.end(error)
            }
        }
        let deadline = Date().addingTimeInterval(3)
        while !ending.ended, Date() < deadline { try await Task.sleep(for: .milliseconds(20)) }
        XCTAssertTrue(ending.ended, "open() returned")
        XCTAssertEqual(ending.error as? EngineTransportError, .notOpen)
        XCTAssertTrue(lan.closed, "the direct transport made for the abandoned race is closed")
    }

    func testDirectPaths() {
        XCTAssertEqual(EngineConnectionPath.direct(host: "100.101.4.2", vpn: false, local: false), .direct)
        XCTAssertEqual(EngineConnectionPath.direct(host: "studio.local", vpn: false, local: true), .lan)
        XCTAssertEqual(EngineConnectionPath.direct(host: "studio.local", vpn: false, local: false), .direct)
        XCTAssertEqual(EngineConnectionPath.direct(host: "192.168.1.4", vpn: true, local: false), .direct)
        XCTAssertEqual(EngineConnectionPath.direct(host: "studio.local", vpn: true, local: false), .direct)
        XCTAssertEqual(EngineConnectionPath.direct(host: "100.101.4.2", vpn: true, local: false), .tailscale)
        XCTAssertEqual(EngineConnectionPath.direct(host: "100.12.4.2", vpn: true, local: false), .direct)
        XCTAssertEqual(EngineConnectionPath.direct(host: "studio.tail1234.ts.net", vpn: true, local: false), .tailscale)
        XCTAssertEqual(EngineConnectionPath.direct(host: "Studio.Tail1234.TS.NET.", vpn: true, local: false), .tailscale, "the final dot")
        XCTAssertEqual(EngineConnectionPath.direct(host: "fd7a:115c:a1e0::4", vpn: true, local: false), .tailscale)
        XCTAssertEqual(EngineConnectionPath.direct(host: "[fd7a:115c:a1e0::4]", vpn: true, local: false), .tailscale)
        XCTAssertEqual(EngineConnectionPath.direct(host: "100.64.0", vpn: true, local: false), .direct, "not an address")
        XCTAssertEqual(EngineConnectionPath.direct(host: "100.128.0.1", vpn: true, local: false), .direct)
    }
}


extension EngineDialTransport {
    func testGreeting() async throws {
        _ = try await greet(Hello(protocolVersion: 5, minProtocolVersion: 5,
                                  client: ClientInfo(kind: .ios, deviceName: "Phone", appVersion: "test")), round: 1)
    }
}
