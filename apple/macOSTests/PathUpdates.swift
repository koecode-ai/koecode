// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import Network
import XCTest
#if os(iOS)
@testable import iOS
#else
@testable import KoeCode
#endif

private struct TestPath: EnginePathSource, Equatable {
    var status = NWPath.Status.satisfied
    var supportsIPv4 = true
    var supportsIPv6 = true
    var activeInterfaces = ["pdp_ip0": 2]
    var gateways: [NWEndpoint] = [.hostPort(host: "192.168.1.1", port: 80)]
    var estimatedDownload = 2_097_152
}

@MainActor
final class EnginePathTests: XCTestCase {
    func testBandwidthUpdatesReachObserversWithoutRestarting() async throws {
        let source = EnginePathMonitor()
        let paths = PathUpdates()
        paths.install(on: source)
        var changes: [Bool] = []
        source.start { _, changed in changes.append(changed) }
        defer { source.stop() }
        try await paths.baseline()
        paths.updateEstimate()
        paths.change()
        XCTAssertEqual(changes, [false, false, true, false])
    }

    func testRouteIdentity() {
        var path = TestPath()
        func read(_ addresses: [Data] = []) -> EnginePathMonitor.Reading {
            .init(path, addresses: ["en0": Set(addresses)])
        }
        let cellular = read()
        path.activeInterfaces = ["en0": 1]
        let wifi = read()
        XCTAssertNotEqual(cellular, wifi)
        path.supportsIPv6 = false
        XCTAssertNotEqual(wifi, read())
        path.supportsIPv6 = true
        path.supportsIPv4 = false
        XCTAssertNotEqual(wifi, read())
        path.supportsIPv4 = true
        XCTAssertEqual(wifi, read())
        XCTAssertNotEqual(read([Data([192,168,1,2])]), read([Data([192,168,1,3])]))
        let ip = IPv6Address("2001:db8::1")!.rawValue
        let rotated = IPv6Address("2001:db8::2")!.rawValue
        XCTAssertEqual(read([ip, rotated]), read([rotated]))
        XCTAssertNotEqual(read([ip]), read([IPv6Address("2001:db8:1::1")!.rawValue]))
        path.activeInterfaces["utun1"] = 3
        XCTAssertNotEqual(wifi, read())
        path.status = .unsatisfied
        let offline = read()
        XCTAssertNotEqual(offline, wifi)
        path.status = .requiresConnection
        path.supportsIPv4 = false
        path.supportsIPv6 = false
        path.activeInterfaces = [:]
        XCTAssertEqual(offline, read())
    }
}

/// Keep the same online path. Inject a gateway change at the registered
/// NWPathMonitor callback without touching the machine's network.
@MainActor
final class PathUpdates {
    private var monitor: NWPathMonitor?
    private var path: NWPath?
    private var sample = TestPath()

    func install(on source: EnginePathMonitor) {
        source.activate = { [weak self] in self?.monitor = $0 }
        source.read = { [weak self] _ in .init(self?.sample ?? TestPath(), addresses: [:]) }
    }

    func baseline() async throws {
        let sample = NWPathMonitor()
        defer { sample.cancel() }
        let (paths, continuation) = AsyncStream.makeStream(of: NWPath.self)
        sample.pathUpdateHandler = { continuation.yield($0) }
        sample.start(queue: .main)
        for await current in paths {
            path = current
            break
        }
        let callback = try XCTUnwrap(monitor?.pathUpdateHandler)
        callback(try XCTUnwrap(path))
    }

    func updateEstimate() {
        let previous = sample
        sample.estimatedDownload = 4_194_304
        XCTAssertNotEqual(previous, sample)
        if let path { monitor?.pathUpdateHandler?(path) }
    }

    func change() {
        guard let path, let callback = monitor?.pathUpdateHandler else { return XCTFail("Missing path handler") }
        sample.gateways = [.hostPort(host: .init(UUID().uuidString + ".invalid"), port: 80)]
        callback(path)
        callback(path)
    }

    /// Interrupt the direct race, a held tunnel welcome, an adopted
    /// session and its retry wait. Use a long retry so a timer can't pass.
    func exercise(_ host: HostConnection, direct: FakeEngine, bridge: FakeEngine) async throws {
        func until(_ condition: () -> Bool) async throws {
            let deadline = ContinuousClock.now + .seconds(2)
            while !condition(), ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(5)) }
            XCTAssertTrue(condition())
        }
        try await baseline()
        try await until { host.isConnected }
        XCTAssertEqual(direct.transports.count, 1)
        updateEstimate()
        direct.silent = true
        change()
        try await until { direct.transports.count == 2 }
        let stale = try XCTUnwrap(direct.current)
        change()
        try await until { direct.transports.count == 3 }
        stale.deliver(Frame(direct.welcome))
        stale.cut()
        try await until { bridge.current?.sentFrames.isEmpty == false }
        try await Task.sleep(for: .milliseconds(20))
        XCTAssertFalse(host.isConnected)
        let held = try XCTUnwrap(bridge.current)
        direct.silent = false
        change()
        try await until { direct.transports.count == 4 && host.isConnected }
        XCTAssertEqual(host.connectionPath, .direct)
        XCTAssertEqual(held.closeCalls, 1)
        direct.current?.cut()
        try await until { !host.isConnected }
        change()
        try await until { direct.transports.count == 5 && host.isConnected }
        await host.disconnect()
        change()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(direct.transports.count, 5)
        XCTAssertFalse(host.isConnected)
    }

    static func configure(_ config: inout HostConnection.Configuration, direct: FakeEngine, bridge: FakeEngine) {
        let tunnel = FakeEngineTunnel()
        config.timing.reconnectInitialDelay = .seconds(5)
        config.timing.reconnectMaxDelay = .seconds(5)
        config.tunnel = EngineTunnelGate { ("test", { tunnel }) }
        config.hasTunnelAddress = { true }
        config.wrapTransport = { tcp in (tcp.endpoint.port == tunnel.port ? bridge : direct).factory() }
    }
}
