// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Tailcat
import XCTest
@testable import KoeCode

/// The Tailcat address (`tc`) of a pairing link: read when usable, dropped when not (the link
/// still pairs by its hosts), enough on its own without hosts, and kept when the link is
/// written back. The addresses are made by the Tailcat package, as the engine's are.
final class TailcatLinkTests: XCTestCase {
    func testBuiltInRegionWithoutDownload() throws {
        let vector = try XCTUnwrap(PairingLinkVectorTests.load("pairing-link.json", "links")
            .first { $0["name"] as? String == "Built-in Europe relay, no LAN or name" })
        let link = try PairingLink(parsing: XCTUnwrap(vector["link"] as? String))
        let address = try TailcatEngineTunnel.resolvedAddress(XCTUnwrap(link.tailcat))
        XCTAssertEqual(address.regions.first?.nodes.first?.hostName, "derp-eu.koecode.ai")
        XCTAssertNotNil(address.presharedKey)
        XCTAssertNotNil(address.serverDiscoPublicKey)
    }

    private let fp = "qxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxI"

    static func address(regions: Int = 1, hostLength: Int = 16) throws -> String {
        let nodes = (0..<regions).map { index in
            DERPRegion(regionID: index + 1, nodes: [
                DERPNode(hostName: "r\(index)." + String(repeating: "d", count: hostLength) + ".example.test",
                         derpPort: 443),
            ])
        }
        return try TailcatAddress(serverPublicKey: NodePrivateKey.generate().publicKey,
                                  serverDiscoPublicKey: Data((0..<32).map { _ in UInt8.random(in: 1...255) }),
                                  presharedKey: PresharedKey.generate(), regions: nodes, regionID: 1).description
    }

    func testReadsTcAndWritesItBack() throws {
        let tc = try Self.address()
        let text = "koecode://pair?h=10.0.0.2,studio.local&p=9000&fp=\(fp)&t=tok&n=Studio&tc=\(tc)"
        let link = try PairingLink(parsing: text)
        XCTAssertEqual(link.tailcat, tc)
        XCTAssertEqual(link.hosts, ["10.0.0.2", "studio.local"])
        XCTAssertTrue(link.absoluteString.hasSuffix("&tc=\(tc)"), "tc last, as pairlink writes it")
        XCTAssertEqual(try PairingLink(parsing: link.absoluteString), link, "read back as written")
        XCTAssertNoThrow(try TailcatAddress(XCTUnwrap(link.tailcat)), "the package reads what was kept")
    }

    func testALinkWithoutTcIsWrittenAsToday() throws {
        let link = try PairingLink(parsing: "koecode://pair?h=10.0.0.2&fp=\(fp)&t=tok&n=Studio")
        XCTAssertNil(link.tailcat)
        XCTAssertFalse(link.absoluteString.contains("tc="))
    }

    func testTcWithoutHostsIsEnoughAndNeitherIsNot() throws {
        let tc = try Self.address()
        let link = try PairingLink(parsing: "koecode://pair?fp=\(fp)&t=tok&n=Headless&tc=\(tc)")
        XCTAssertEqual(link.hosts, [])
        XCTAssertEqual(link.tailcat, tc)
        XCTAssertEqual(link.endpoints, [])
        XCTAssertEqual(try PairingLink(parsing: link.absoluteString), link, "h= empty reads back")
        XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?fp=\(fp)&t=tok")) {
            XCTAssertEqual($0 as? PairingLinkError, .missingHosts)
        }
        XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?h=&fp=\(fp)&t=tok&tc=tc%21%21")) {
            XCTAssertEqual($0 as? PairingLinkError, .missingHosts, "an unusable tc is no way in")
        }
    }

    func testUnknownParametersAreStillIgnored() throws {
        let tc = try Self.address()
        let link = try PairingLink(parsing: "koecode://pair?z=1&h=10.0.0.2&fp=\(fp)&tcx=junk&t=tok&tc=\(tc)&v=2&n=S")
        XCTAssertEqual(link.tailcat, tc)
        XCTAssertEqual(link.name, "S")
    }

    /// Hostile text never crashes or hangs the checks, and every address the package writes,
    /// up to the link's limit, passes them.
    func testRandomAndMutatedAddresses() throws {
        var generator = SeededGenerator(seed: 0x7A11_CA7)
        for regions in 0...3 {
            let tc = try Self.address(regions: regions)
            XCTAssertTrue(TailcatAddressText.isValid(tc), "\(regions) regions")
        }
        let seeds = try (0..<4).map { try Array(Self.address(regions: $0).utf8) }
            + PairingLinkVectorTests.sharedAddresses().map { Array($0.utf8) }.filter { !$0.isEmpty }
        let alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_!=+/ é".utf8)
        let start = Date()
        var accepted = 0
        for round in 0..<10_000 {
            var bytes = seeds[round % seeds.count]
            for _ in 0..<Int.random(in: 1...6, using: &generator) {
                let index = Int.random(in: 0..<bytes.count, using: &generator)
                switch Int.random(in: 0..<4, using: &generator) {
                case 0: bytes[index] = alphabet.randomElement(using: &generator)!
                case 1: bytes.remove(at: index)
                case 2: bytes.insert(alphabet.randomElement(using: &generator)!, at: index)
                default: bytes = Array(bytes.prefix(index))
                }
                if bytes.isEmpty { break }
            }
            let text = String(decoding: bytes, as: UTF8.self)
            if TailcatAddressText.isValid(text) { accepted += 1 }
            _ = try? PairingLink(parsing: "koecode://pair?h=a&fp=\(fp)&t=x&tc=\(text)")
        }
        XCTAssertLessThan(Date().timeIntervalSince(start), 10, "bounded work per input")
        XCTAssertLessThan(accepted, 10_000)
    }

    func testDescriptionLeavesOutTheTokenAndTc() throws {
        let tc = try Self.address()
        let link = try PairingLink(parsing: "koecode://pair?h=10.0.0.2&fp=\(fp)&t=secret-token&tc=\(tc)")
        for text in [link.description, link.debugDescription, String(describing: link), "\(link)",
                     String(reflecting: link)] {
            XCTAssertFalse(text.contains(tc), text)
            XCTAssertFalse(text.contains(tc.dropFirst(2).prefix(16)), text)
            XCTAssertFalse(text.contains("secret-token"), text)
            XCTAssertTrue(text.contains("10.0.0.2"), text)
        }
    }
}

/// A small deterministic generator (SplitMix64), so a failure can be replayed.
struct SeededGenerator: RandomNumberGenerator {
    private var state: UInt64
    init(seed: UInt64) { state = seed }
    mutating func next() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }
}
