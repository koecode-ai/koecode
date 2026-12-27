// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import iOS

/// The bridge endpoint is already on loopback. Keep the actual pinned TLS and KoeWire
/// exchange on both routes without registering a node or contacting a relay.
private nonisolated final class OracleTunnel: EngineTunnel {
    let port: UInt16
    init(port: UInt16) { self.port = port }
    func openBridge() async throws -> UInt16 {
        print("direct-test attempt tunnel")
        return port
    }
    private let lock = NSLock()
    private var path = EngineConnectionPath.tailcatRelay
    func move() { lock.withLock { path = .tailcatDirect } }
    func currentPath() async -> EngineConnectionPath { lock.withLock { path } }
    func close() async {}
}

@MainActor
final class SimulatorDirectTests: XCTestCase {
    func testSecondLinkHostSurvivesFirstHostLoss() async throws {
        let oracle = try SimulatorSmokeTests.Oracle.fromEnvironment()
        let plist = try XCTUnwrap(Bundle.main.infoDictionary)
        let usage = !(plist["NSLocalNetworkUsageDescription"] as? String ?? "").isEmpty
        let bonjour = (plist["NSBonjourServices"] as? [String] ?? []).contains("_koecode._tcp")
        print("direct-test plist usage=\(usage) bonjour=\(bonjour)")
        XCTAssertTrue(usage && bonjour)

        // Preserve the oracle's token and SPKI. Never dial the machine's actual interfaces.
        var link = try PairingLink(parsing: XCTUnwrap(ProcessInfo.processInfo.environment["KOE_SMOKE_LINK"]))
        link.hosts = ["localhost", "127.0.0.1"]
        link.port = oracle.port
        link.tailcat = nil
        // Inject the state written by NWBrowser.stateUpdateHandler without browsing
        // the real LAN. The TCP client sees the separate socket outcome below.
        let browser = MacBrowser()
        browser.browserDenied = false
        print("direct-test link=\(link.hosts) port=\(link.port) permission=allowed")
        let pins = CertificateService()
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil)
        let flow = iOSServices.makePairingFlow(certificateService: pins, macRegistry: registry)
        defer { flow.cancel() }
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success)
        let mac = try XCTUnwrap(flow.pairedMac)
        let pin = try XCTUnwrap(pins.pinnedCertificate(for: mac.id))
        XCTAssertTrue(link.matches(certificateDER: pin))
        XCTAssertTrue(flow.pairedWelcome?.authenticated == true)
        print("direct-test paired via \(mac.localHost) TLS pin matched, authenticated welcome")

        let reloaded = MacRegistry(certificateService: CertificateService(), pushRegistrar: nil)
        let saved = try XCTUnwrap(reloaded.macs.first { $0.id == mac.id })
        let routes = saved.routes.snapshot
        print("direct-test saved=\(routes)")
        XCTAssertEqual(routes, link.endpoints)
        let identity = EngineDeviceIdentity(try XCTUnwrap(pins.getIdentity()))

        enum Access: String { case allowed, denied, firstDown }
        func check(_ candidates: [EngineTCPEndpoint], _ access: Access, tunnel: Bool, expected: EngineConnectionPath) async throws {
            browser.browserDenied = access == .denied
            print("direct-test permission=\(browser.browserDenied ? "denied" : "allowed") firstDown=\(access == .firstDown) tunnel=\(tunnel)")
            // Simulator loopback has no LAN prompt. Inject refusal at the socket boundary,
            // keeping a listener so an attempted blocked route is observable.
            let blocked = EngineLocalBridge {
                throw POSIXError(access == .denied ? .EACCES : .ENETUNREACH)
            }
            defer { blocked.close() }
            let port = try await blocked.open()
            let targets = candidates.map { route in
                let reject = browser.browserDenied || (access == .firstDown && route.host == link.hosts.first)
                let target = reject ? EngineTCPEndpoint(host: "127.0.0.1", port: port) : route
                print("direct-test direct candidate \(route) -> \(target)")
                return target
            }
            var configuration = try XCTUnwrap(HostConnection.Configuration(
                pairedMac: saved, pins: pins, identity: identity, client: HostConnection.deviceClientInfo()))
            configuration.direct = targets
            let bridge = OracleTunnel(port: oracle.port)
            if tunnel { configuration.tunnel = bridge }
            let connection = HostConnection(configuration: configuration, appState: nil)
            let state = await connection.connect()
            let authenticated = state.isConnected && connection.info?.authenticated == true
            // The peer path is sampled only after the winning welcome.
            func waitForPath(_ target: EngineConnectionPath) async throws {
                for _ in 0..<100 where connection.connectionPath != target {
                    try await Task.sleep(for: .milliseconds(20))
                }
            }
            if expected.isTailcat { try await waitForPath(expected) }
            let path = connection.connectionPath
            print("direct-test pinned TLS + authenticated welcome=\(authenticated) winner=\(path?.rawValue ?? "none")")
            if expected == .tailcatRelay {
                bridge.move()
                connection.refreshConnectionPath()
                try await waitForPath(.tailcatDirect)
                XCTAssertEqual(connection.presentation.route, .tailcatDirect)
                await connection.disconnect()
                XCTAssertNotNil(connection.presentation.lastRoute())
            }
            await connection.stop()
            XCTAssertTrue(authenticated)
            XCTAssertEqual(path, expected, access.rawValue)
        }

        try await check(routes, .allowed, tunnel: false, expected: .lan)
        try await check(routes, .allowed, tunnel: true, expected: .lan)
        try await check(routes, .denied, tunnel: true, expected: .tailcatRelay)
        // Change just the source of the candidates. The second host must work with
        // the first still down, the same pin and the same tunnel available.
        try await check(link.endpoints, .firstDown, tunnel: true, expected: .lan)
        try await check(routes, .firstDown, tunnel: true, expected: .lan)

        let socket = try XCTUnwrap(ProcessInfo.processInfo.environment["KOE_SMOKE_SOCKET"])
        let local = EngineClient(configuration: .init(transportFactory: EngineUnixTransport.factory(socketPath: socket),
            client: ClientInfo(kind: .cli, deviceName: "Settings", appVersion: "test", osVersion: "test")), settings: EngineConnectionSettings(role: .local))
        addTeardownBlock { await local.disconnect() }
        _ = await local.connect()
        var config = try XCTUnwrap(HostConnection.Configuration(
            pairedMac: saved, pins: pins, identity: identity, client: HostConnection.deviceClientInfo()))
        config.direct = link.endpoints
        let device = HostConnection(configuration: config, appState: nil)
        addTeardownBlock { await device.stop() }
        try await exerciseConnectionSettings(local: local, device: device)
    }
}
