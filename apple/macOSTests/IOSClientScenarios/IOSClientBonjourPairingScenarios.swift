// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import dnssd
import Foundation
import KoeWire
import Network
import XCTest
@testable import KoeCode

/// An engine from the list of engines found on the local network, as the iPhone's onboarding
/// and «Add engine…» pair it: `MacBrowser` finds `_koecode._tcp`, the flow resolves the
/// service with `EngineBonjourResolver` and asks for the PIN. The engine of the harness is
/// published on Bonjour on the loopback interface only (`lo0`), so nothing leaves the Mac;
/// what Bonjour resolves there carries its interface (`127.0.0.1%lo0`), as it does on the
/// LAN (`192.168.1.20%en0`).
extension IOSClientScenarios {

    @MainActor
    func testBonjour_aDiscoveredEngineAsksForThePinAndPairs() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let target = try endpoint(engine)
        let name = "KoeCode test \(UUID().uuidString.prefix(8))"
        let publication = try LoopbackBonjourPublication(name: name, port: target.port)
        addTeardownBlock { @MainActor in publication.withdraw() }

        let browser = MacBrowser()
        browser.startBrowsing()
        addTeardownBlock { @MainActor in browser.stopBrowsing() }
        var found: MacBrowser.DiscoveredService?
        try await waitUntil(10, "the engine in the list of engines found") {
            found = browser.shownServices.first { $0.name == name }
            return found != nil
        }
        let service = try XCTUnwrap(found)

        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPad", in: engine.root)
        let log = IOSTransportLog()
        let flow = pairingFlow(sandbox, identity: identity, log: log)
        flow.start(service: service)
        XCTAssertEqual(flow.targetName, name)
        try await waitUntil(15, "the PIN asked for, or a failure") {
            flow.phase == .awaitingPin || { if case .failed = flow.phase { return true } else { return false } }()
        }
        XCTAssertEqual(flow.phase, .awaitingPin, "tapping a discovered engine asks for its PIN\n\(engine.logSinceStart())")
        XCTAssertEqual(log.all.first?.inner.connectedEndpoint, target,
                       "the service is reached at the address Bonjour resolved, without its interface")

        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "paired\n\(engine.logSinceStart())")
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertEqual(sandbox.registry.macs.count, 1)
        XCTAssertEqual(mac.port, target.port)
        XCTAssertFalse(mac.localHost.contains("%"), "the saved host \(mac.localHost) carries an interface")
        XCTAssertNotNil(sandbox.pins.pinnedCertificate(for: mac.id))
    }
}

/// A DNS-SD registration on the loopback interface only: other machines never see it.
@MainActor
private final class LoopbackBonjourPublication {
    private var service: DNSServiceRef?

    init(name: String, port: UInt16) throws {
        var ref: DNSServiceRef?
        let status = DNSServiceRegister(&ref, 0, if_nametoindex("lo0"), name, "_koecode._tcp", "local.", nil,
                                        port.bigEndian, 0, nil, nil, nil)
        guard status == DNSServiceErrorType(kDNSServiceErr_NoError), let ref else {
            throw IOSClientSetupError("Bonjour registration on lo0 failed: \(status)")
        }
        DNSServiceSetDispatchQueue(ref, .main)
        service = ref
    }

    func withdraw() {
        guard let service else { return }
        DNSServiceRefDeallocate(service)
        self.service = nil
    }
}

/// What `EngineBonjourResolver` makes of the address Bonjour resolved: the host of a `wss://`
/// URL. Bonjour's IPv4 address carries the interface it was found on, and a URL takes none.
final class EngineBonjourResolverTests: XCTestCase {
    func testResolvedAddressesMakeAURL() throws {
        let scoped = try XCTUnwrap(IPv4Address("192.168.1.20%lo0"))
        XCTAssertNotNil(scoped.interface, "the address keeps its interface, as Bonjour resolves it")
        let host = EngineBonjourResolver.text(.ipv4(scoped))
        XCTAssertEqual(host, "192.168.1.20")
        XCTAssertEqual(EngineTCPEndpoint(host: host, port: 8765).webSocketURL?.absoluteString, "wss://192.168.1.20:8765/")
        XCTAssertEqual(EngineBonjourResolver.text(.ipv4(try XCTUnwrap(IPv4Address("10.0.0.7")))), "10.0.0.7")
    }
}
