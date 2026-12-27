// Copyright (c) 2026 Think Big Labs S.L.
// SPDX-License-Identifier: BSD-3-Clause
import XCTest
@testable import Tailcat

/// The insecure-relay flag travels inside an address, which a peer controls.
/// These tests pin down when it may switch off the relay's certificate checks.
final class InsecureRelayGateTests: XCTestCase {
    private func node(_ host: String, insecure: Bool) -> DERPNode {
        DERPNode(name: "test", regionID: 900, hostName: host, stunPort: -1, derpPort: 3340, insecureForTests: insecure)
    }

    func testOnlyLoopbackRelaysAndOnlyTestBuildsSkipVerification() {
        XCTAssertFalse(node("relay.example", insecure: true).skipsTLSVerification)
        XCTAssertFalse(node("192.0.2.1", insecure: true).skipsTLSVerification)
        XCTAssertFalse(node("127.0.0.1", insecure: false).skipsTLSVerification)
        #if TAILCAT_INSECURE_TEST_RELAY
        XCTAssertTrue(node("127.0.0.1", insecure: true).skipsTLSVerification)
        XCTAssertTrue(node("::1", insecure: true).skipsTLSVerification)
        #else
        XCTAssertFalse(node("127.0.0.1", insecure: true).skipsTLSVerification)
        XCTAssertFalse(node("::1", insecure: true).skipsTLSVerification)
        #endif
    }

    /// The address keeps the flag on the wire (so the engine's test relay
    /// round-trips), but a relay named by IP must also be loopback.
    func testAddressFlagNeedsLoopbackIP() throws {
        let key = try NodePublicKey(rawValue: Data(repeating: 1, count: 32))
        var spoofed = node("127.0.0.1", insecure: true)
        spoofed.ipv4 = "198.51.100.7"
        let region = DERPRegion(regionID: 900, regionCode: "t", regionName: "Test", nodes: [spoofed])
        let decoded = try TailcatAddress(TailcatAddress(serverPublicKey: key, regions: [region]).description)
        XCTAssertTrue(decoded.regions[0].nodes[0].insecureForTests)
        XCTAssertFalse(decoded.regions[0].nodes[0].skipsTLSVerification)
    }

    /// Run by `Scripts/check-release-gate.sh` with `-c release`: a release
    /// build must never honour the flag, whatever the address says.
    func testReleaseBuildNeverHonoursTheFlag() {
        #if DEBUG
        XCTAssertTrue(DERPNode.insecureRelayAllowed)
        #else
        XCTAssertFalse(DERPNode.insecureRelayAllowed)
        XCTAssertFalse(node("127.0.0.1", insecure: true).skipsTLSVerification)
        #endif
    }
}
