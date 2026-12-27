// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The pairing links every client reads the same way (`protocol/schema/koewire/vectors/pairing-link.json`)
/// and the common corpus of Tailcat addresses (`tailcat-address.json`), found from this file and
/// never copied. Where this app answers otherwise, the file says so and why, under
/// `differences.swift`. The corpus also seeds `TailcatLinkTests.testRandomAndMutatedAddresses`.
final class PairingLinkVectorTests: XCTestCase {
    static let vectorsDirectory: URL = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("protocol/schema/koewire/vectors")

    static func load(_ name: String, _ key: String) throws -> [[String: Any]] {
        let data = try Data(contentsOf: vectorsDirectory.appendingPathComponent(name))
        let file = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        let list = try XCTUnwrap(file[key] as? [[String: Any]])
        XCTAssertFalse(list.isEmpty)
        return list
    }

    /// The `tc` texts of the common corpus.
    static func sharedAddresses() throws -> [String] {
        try load("tailcat-address.json", "addresses").compactMap { $0["tc"] as? String }
    }

    /// This client's expected answer: its own entry under differences, or the common one.
    private func expected(_ entry: [String: Any], _ key: String) -> Any? {
        let own = (entry["differences"] as? [String: Any])?["swift"] as? [String: Any]
        return own.map { $0[key] ?? NSNull() } ?? entry[key]
    }

    private func fields(_ link: PairingLink?) -> NSDictionary? {
        guard let link else { return nil }
        return ["hosts": link.hosts, "port": Int(link.port), "fp": link.fingerprint, "token": link.token,
                "name": link.name ?? NSNull(), "tc": link.tailcat ?? NSNull()] as NSDictionary
    }

    func testReadsEverySharedLinkAsTheVectorsSay() throws {
        for vector in try Self.load("pairing-link.json", "links") {
            let name = vector["name"] as? String ?? "?"
            let text = try XCTUnwrap(vector["link"] as? String)
            let want = expected(vector, "expect") as? NSDictionary
            XCTAssertEqual(fields(try? PairingLink(parsing: text)), want, name)
        }
    }

    func testChecksEverySharedAddressAsTheCorpusSays() throws {
        for address in try Self.load("tailcat-address.json", "addresses") {
            let name = address["name"] as? String ?? "?"
            let tc = try XCTUnwrap(address["tc"] as? String)
            let valid = try XCTUnwrap(expected(address, "valid") as? Bool, name)
            XCTAssertEqual(TailcatAddressText.isValid(tc), valid, name)
            // In a link, an unusable `tc` is dropped and the link still pairs by its hosts.
            let escaped = try XCTUnwrap(tc.addingPercentEncoding(withAllowedCharacters: .alphanumerics))
            let link = try PairingLink(parsing: "koecode://pair?h=10.0.0.2&fp=qxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxI"
                                       + "&t=tok&tc=\(escaped)")
            XCTAssertEqual(link.tailcat, valid ? tc : nil, name)
            XCTAssertEqual(link.hosts, ["10.0.0.2"], name)
        }
    }
}
