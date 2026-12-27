// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
import os
@testable import iOS

@MainActor
final class SimulatorPathTests: XCTestCase {
    func testMovingPath() async throws {
        let pins = CertificateService()
        if pins.getIdentity() == nil { _ = try pins.generateIdentity(commonName: "Path test") }
        let identity = EngineDeviceIdentity(try XCTUnwrap(pins.getIdentity()))
        var config = HostConnection.Configuration(primary: .init(host: "home.local", port: 8765),
            identity: identity, trust: .pinned(try XCTUnwrap(identity.certificateDER)),
            client: HostConnection.deviceClientInfo())
        let direct = FakeEngine()
        let bridge = FakeEngine()
        PathUpdates.configure(&config, direct: direct, bridge: bridge)
        let records = OSAllocatedUnfairLock(initialState: [String]())
        let trace = EngineConnectionTrace { line in records.withLock { $0.append(line) } }
        config.connectionTrace = trace
        let host = HostConnection(configuration: config, appState: nil)
        config.connectionTrace = nil
        let otherDirect = FakeEngine()
        let otherBridge = FakeEngine()
        PathUpdates.configure(&config, direct: otherDirect, bridge: otherBridge)
        let other = HostConnection(configuration: config, appState: nil)
        let network = HostNetworkMonitor()
        let paths = PathUpdates()
        paths.install(on: network.paths)
        network.visibleConnections = { [host, other] }
        network.start()
        other.connectIfNeeded()
        host.connectIfNeeded()
        try await paths.exercise(host, direct: direct, bridge: bridge)
        host.connectIfNeeded()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertTrue(host.isConnected)
        XCTAssertEqual(otherDirect.transports.count, 6)
        var rule = BackgroundConnectionRule()
        let now = ContinuousClock.now
        XCTAssertNil(rule.scene(inBackground: true, start: now))
        trace.setForeground(false)
        paths.change()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(direct.transports.count, 7)
        XCTAssertEqual(otherDirect.transports.count, 7)
        XCTAssertNil(rule.tick(now + .seconds(5)))
        XCTAssertEqual(rule.tick(now + .seconds(30)), .letGo)
        network.suspend([host, other])
        paths.change()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(direct.transports.count, 7)
        XCTAssertFalse(host.isConnected)
        XCTAssertFalse(other.isConnected)
        XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
        trace.setForeground(true)
        network.resume([host, other])
        try await paths.baseline()
        for connection in [host, other] {
            connection.connectIfNeeded(request: .foreground)
        }
        try await Task.sleep(for: .milliseconds(200))
        let lines = records.withLock { $0 }
        XCTAssertEqual(lines.filter { $0.contains("end cause=background") && $0.hasSuffix("foreground=false") }.count, 1)
        XCTAssertTrue(lines.contains { $0.contains("end cause=networkChanged") })
        XCTAssertTrue(lines.contains { $0.contains("open request=foreground") && $0.hasSuffix("foreground=true") })
        XCTAssertFalse(lines.contains { $0.contains("home.local") })
        XCTAssertEqual(direct.transports.count, 8)
        XCTAssertTrue(host.isConnected)
        XCTAssertTrue(other.isConnected)
        XCTAssertNil(rule.scene(inBackground: true, start: now + .seconds(40)))
        await host.disconnect()
        XCTAssertNil(rule.tick(now + .seconds(41)))
        XCTAssertEqual(rule.scene(inBackground: false), .wakeRetries)
        host.wake()
        other.wake()
        XCTAssertFalse(host.isConnected)
        XCTAssertTrue(other.isConnected)
        network.suspend([host, other])
        await host.stop()
        await other.stop()
    }
}
