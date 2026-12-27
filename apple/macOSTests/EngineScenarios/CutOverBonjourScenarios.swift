// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

@MainActor
extension CutOverScenarios {
    /// The normal scenario binary deliberately disables native discovery.
    func testMacSheet_noFallbackPublisher() async throws {
        let rig = try await pairingRig()
        let network = EngineLocalNetworkModel(rig.client.settings)
        network.begin()
        defer { network.end() }
        try await waitUntil(5, "closed window") { network.status?.announcement?.state == .off }
        rig.model.begin()
        let window = try await rig.waitForWindow()
        try await waitUntil(5, "registration failure") { network.status?.announcement?.state == .unavailable }
        XCTAssertNil(network.announcedName)
        XCTAssertFalse(window.link.isEmpty)
        XCTAssertNotNil(rig.model.qrCode)
        rig.model.end()
        try await waitUntil(5, "closed window") { network.status?.announcement?.state == .off }
    }

    /// Opt in to real DNS-SD. The bundled engine runs inside the same isolated
    /// harness, with only a loopback listener. The test host has the CLI role.
    func testMacSheet_bonjourPublishedWhileTheSheetIsOpen() async throws {
        guard ProcessInfo.processInfo.environment["KOE_ORACLE_BONJOUR"] == "1" else {
            throw XCTSkip("Set KOE_ORACLE_BONJOUR=1 for native DNS-SD")
        }
        func start() async throws -> (EnginePairingModel, EngineLocalNetworkModel) {
            var options = EngineHarness.Options()
            options.listenTCP = true
            options.remoteAccess = false
            let bundled = EngineHarness.Configuration(environment: [
                "KOE_ORACLE": "1", "KOE_ORACLE_RUN": configuration.oracleRun ?? ""
            ])
            let harness = try EngineHarness.start(options, for: self, configuration: bundled)
            let client = cutOverClient(on: harness, name: "browser")
            guard await client.connect().isConnected else { throw TimedOut(what: "local client") }
            let network = EngineLocalNetworkModel(client.settings)
            network.begin()
            addTeardownBlock { @MainActor in network.end() }
            try await waitUntil(5, "closed window") { network.status?.announcement?.state == .off }
            let model = EnginePairingModel(engine: { client })
            addTeardownBlock { @MainActor in model.end() }
            return (model, network)
        }

        let (sheet, network) = try await start()
        let (other, peer) = try await start()
        let browser = MacBrowser()
        browser.hidesService = { network.announcedName == $0 }
        browser.startBrowsing()
        defer { browser.stopBrowsing() }
        other.begin()
        try await waitUntil(10, "other registration") { peer.announcedName != nil }
        let second = try XCTUnwrap(peer.announcedName)
        try await waitUntil(10, "other service") { browser.shownServices.contains { $0.name == second } }

        // Bonjour can report one instance on several interfaces.
        func names() -> Set<String> { Set(browser.discoveredServices.map(\.name)) }
        let baseline = names()
        sheet.begin()
        try await waitUntil(10, "engine registration") { network.announcedName != nil }
        let name = try XCTUnwrap(network.announcedName)
        XCTAssertNotEqual(name, second)
        try await waitUntil(10, "local service") { names().contains(name) }
        XCTAssertTrue(names().subtracting(baseline) == [name], "expected exactly one new instance")
        XCTAssertFalse(browser.shownServices.contains { $0.name == name })
        XCTAssertTrue(browser.shownServices.contains { $0.name == second })
        sheet.end()
        try await waitUntil(10, "withdrawal") {
            network.status?.announcement?.state == .off && !browser.discoveredServices.contains { $0.name == name }
        }
        XCTAssertTrue(browser.shownServices.contains { $0.name == second })
        other.end()
        try await waitUntil(10, "other withdrawal") {
            peer.status?.announcement?.state == .off && !browser.discoveredServices.contains { $0.name == second }
        }
    }
}
