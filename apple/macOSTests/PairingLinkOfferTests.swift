// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The link offer both iPhone pairing screens share (`OnboardingView`, `AddMacPairingView`):
/// a readable link waits for confirmation, any other text fails as not a
/// link and never counts as pairing by link. No engine: the device identity is refused, so
/// nothing connects, and the registry and the pins live in a temporary folder.
@MainActor
final class PairingLinkOfferTests: XCTestCase {
    private struct NoIdentity: Error {}

    private let linkText = "koecode://pair?h=127.0.0.1&p=1&fp=qxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxI&t=tok&n=Studio"

    private func makeFlow(_ adjust: (inout EnginePairingFlow.Environment) -> Void = { _ in }) throws -> EnginePairingFlow {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("pairing-offer-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let suiteName = "ai.koecode.macos.testhost.pairing-offer-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock {
            defaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: dir)
        }
        let pins = CertificateService(isolatedTrustedDevicesAt: dir.appendingPathComponent("trusted_devices.json"))
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: dir.appendingPathComponent("paired_macs.json"),
                                                      defaults: defaults))
        let client = ClientInfo(kind: .ios, isTablet: false, deviceName: "Test iPhone", appVersion: "test",
                                osVersion: "iOS test", deviceModel: "iPhone")
        var environment = EnginePairingFlow.Environment(
            identity: { throw NoIdentity() }, deviceName: client.deviceName, client: client,
            makeTransport: { endpoint, identity, trust in
                XCTFail("nothing connects in these tests")
                return EnginePairingFlow.tcpTransport(endpoint, identity, trust)
            })
        adjust(&environment)
        let flow = EnginePairingFlow(environment: environment, macRegistry: registry, pins: pins)
        addTeardownBlock { @MainActor in flow.cancel() }
        return flow
    }

    /// The identity the paired engines know is lost: another is made only when the user agrees.
    func testALostIdentityIsReplacedOnlyWhenTheUserAgrees() async throws {
        var made = 0
        let flow = try makeFlow {
            $0.identity = { if made == 0 { throw CertificateError.identityLost } else { throw NoIdentity() } }
            $0.replaceIdentity = { made += 1 }
        }
        flow.replaceLostIdentity()
        XCTAssertEqual(made, 0, "nothing lost yet")
        flow.start(host: "casa.local")
        while flow.phase == .connecting { await Task.yield() }
        XCTAssertEqual(flow.phase, .failed(.identityLost))
        XCTAssertEqual(made, 0)

        flow.replaceLostIdentity()
        XCTAssertEqual(made, 1)
        XCTAssertEqual(flow.phase, .idle, "it can be tried again")
        flow.start(host: "casa.local")
        while flow.phase == .connecting { await Task.yield() }
        XCTAssertEqual(flow.phase, .failed(.identity))
        flow.replaceLostIdentity()
        XCTAssertEqual(made, 1, "any other failure keeps the identity")
    }

    func testTunnelOnlyWindowScansAndPastesWithoutOfferingPIN() throws {
        let link = PairingLink(hosts: [], fingerprint: String(repeating: "ab", count: 32),
                               token: "demo", name: "Studio", tailcat: try TailcatLinkTests.address())
        let window = EnginePairingWindow(.init(pin: "", link: link.absoluteString, expiresAt: 1))
        let listening = LocalNetworkStatus(enabled: true, tcp: .init(state: .listening))
        XCTAssertFalse(window.offersPIN(direct: listening))
        XCTAssertFalse(window.offersPIN(direct: nil))
        let qr = try XCTUnwrap(EnginePairingModel.qrCode(for: window.link))
        let scan = try XCTUnwrap(PairingQRTests.decodeQR(qr).first)
        let flow = try makeFlow()
        for text in [scan, window.link] {
            flow.offerLink(text)
            XCTAssertEqual(flow.pendingLink, link)
            XCTAssertEqual(flow.phase, .idle)
            flow.cancelPendingLink()
        }
        let direct = EnginePairingWindow(.init(pin: "123456", link: linkText, expiresAt: 1))
        XCTAssertTrue(direct.offersPIN(direct: listening))
        XCTAssertFalse(direct.offersPIN(direct: .init(enabled: false, tcp: .init(state: .off))))
        XCTAssertFalse(direct.offersPIN(direct: .init(enabled: true, tcp: .init(state: .awaitingPort))))
    }

    func testATextThatIsNotALinkFailsAndIsNotPairingByLink() throws {
        let flow = try makeFlow()
        flow.offerLink("no es un enlace")
        XCTAssertFalse(flow.pairingByLink)
        XCTAssertNil(flow.pendingLinkText, "nothing to confirm")
        XCTAssertEqual(flow.phase, .failed(.invalidLink))

        flow.offerLink("koecode://glasses?x=1")
        XCTAssertFalse(flow.pairingByLink)
        XCTAssertEqual(flow.phase, .failed(.invalidLink))
    }

    func testAReadableLinkWaitsForConfirmationThenPairsByLink() throws {
        let flow = try makeFlow()
        flow.offerLink(linkText)
        XCTAssertEqual(flow.pendingLinkText, linkText)
        XCTAssertEqual(flow.pendingLink?.name, "Studio")
        XCTAssertFalse(flow.pairingByLink, "not before the user confirms it")
        XCTAssertEqual(flow.phase, .idle)

        // The screen that opens cancels first: the link waiting stays.
        flow.cancel()
        XCTAssertEqual(flow.pendingLinkText, linkText)

        flow.pairWithLink()
        XCTAssertNil(flow.pendingLinkText)
        XCTAssertTrue(flow.pairingByLink)
        XCTAssertEqual(flow.phase, .connecting)
        XCTAssertEqual(flow.targetName, "Studio")
    }

    /// A text that is not a link turns `pairingByLink` off, even after a pairing by link.
    func testANonLinkAfterAPairingByLinkIsNotPairingByLink() throws {
        let flow = try makeFlow()
        flow.offerLink(linkText)
        flow.pairWithLink()
        XCTAssertTrue(flow.pairingByLink)

        flow.offerLink("https://example.com")
        XCTAssertFalse(flow.pairingByLink)
        XCTAssertEqual(flow.phase, .failed(.invalidLink))
    }

    func testCancellingThePendingLinkDropsIt() throws {
        let flow = try makeFlow()
        flow.offerLink(linkText)
        flow.cancelPendingLink()
        XCTAssertNil(flow.pendingLinkText)
        XCTAssertNil(flow.pendingLink)
        flow.pairWithLink()
        XCTAssertEqual(flow.phase, .idle, "nothing to pair with")
        XCTAssertFalse(flow.pairingByLink)
    }
}
