// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The client's half of the PIN exchange against the vectors the
/// three implementations share, `protocol/schema/koewire/vectors/pairing-pin.json` (found from this
/// file, as `EngineSessionPatchTests` finds the fixtures; never copied). Pure computation: no
/// socket, no keychain.
final class EngineCPaceVectorTests: XCTestCase {
    static let vectorsURL: URL = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("protocol/schema/koewire/vectors/pairing-pin.json")

    private var vectors: [String: Any] = [:]

    override func setUpWithError() throws {
        let data = try Data(contentsOf: Self.vectorsURL)
        vectors = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        XCTAssertEqual(vectors["protocol"] as? String, EngineCPace.protocolLabel)
    }

    func testDraftAppendixB1() throws {
        let draft = try XCTUnwrap(vectors["draft"] as? [String: String])
        let prs = try hex(draft, "prs"), ci = try hex(draft, "ci"), sid = try hex(draft, "sid")
        let generatorString = EngineCPace.generatorString(prs: prs, ci: ci, sid: sid)
        XCTAssertEqual(generatorString, try hex(draft, "generator_string"))
        let decoded = try hex(draft, "decoded_field_element")
        XCTAssertEqual(EngineCPaceField.encode(EngineCPaceField.decode(try hex(draft, "hash_generator_string"))), decoded)
        XCTAssertEqual(EngineCPaceField.elligator2(EngineCPaceField.decode(decoded)), try hex(draft, "generator"))
        let generator = EngineCPace.calculateGenerator(prs: prs, ci: ci, sid: sid)
        XCTAssertEqual(generator, try hex(draft, "generator"))

        let ya = try hex(draft, "ya"), yb = try hex(draft, "yb")
        let shareA = try EngineCPace.scalarMultVfy(scalar: ya, point: generator)
        let shareB = try EngineCPace.scalarMultVfy(scalar: yb, point: generator)
        XCTAssertEqual(shareA, try hex(draft, "share_a"))
        XCTAssertEqual(shareB, try hex(draft, "share_b"))
        let k = try EngineCPace.scalarMultVfy(scalar: ya, point: shareB)
        XCTAssertEqual(k, try hex(draft, "k"))
        XCTAssertEqual(try EngineCPace.scalarMultVfy(scalar: yb, point: shareA), k)
        XCTAssertEqual(EngineCPace.isk(sid: sid, k: k, ya: shareA, ada: try hex(draft, "ada"),
                                       yb: shareB, adb: try hex(draft, "adb")),
                       try hex(draft, "isk_ir"))
    }

    func testGeneratorsThroughBothElligatorBranches() throws {
        let generators = try XCTUnwrap(vectors["generators"] as? [[String: Any]])
        XCTAssertFalse(generators.isEmpty)
        var branches = Set<Bool>()
        for (i, vector) in generators.enumerated() {
            let strings = vector.compactMapValues { $0 as? String }
            let generator = EngineCPace.calculateGenerator(prs: try hex(strings, "prs"), ci: try hex(strings, "ci"),
                                                           sid: try hex(strings, "sid"))
            XCTAssertEqual(generator, try hex(strings, "generator"), "generators[\(i)]")
            if let square = vector["gx1_is_square"] as? Bool { branches.insert(square) }
        }
        XCTAssertEqual(branches, [true, false], "the vectors go through both branches of the map")
    }

    func testLowOrderSharesAbort() throws {
        let shares = try XCTUnwrap(vectors["low_order_shares"] as? [String])
        XCTAssertFalse(shares.isEmpty)
        let exchange = try XCTUnwrap((vectors["exchanges"] as? [[String: Any]])?.first)
        let client = try XCTUnwrap(exchange["client"] as? [String: Any]).compactMapValues { $0 as? String }
        for share in shares {
            var initiator = try EngineCPaceInitiator(pin: try XCTUnwrap(client["pin"]), ci: try hex(client, "ci"),
                                                     sid: try hex(exchange.compactMapValues { $0 as? String }, "sid"),
                                                     scalar: try hex(client, "ya"))
            XCTAssertThrowsError(try initiator.confirm(engineShare: Data(try bytes(share)))) {
                XCTAssertEqual($0 as? EngineCPace.Failure, .invalidShare, share)
            }
            // Aborted: nothing more comes out of it.
            XCTAssertThrowsError(try initiator.confirm(engineShare: Data(count: 32)))
        }
    }

    func testScalarMultVfy() throws {
        let table = try XCTUnwrap(vectors["scalar_mult_vfy"] as? [String: Any])
        let scalar = try bytes(try XCTUnwrap(table["scalar"] as? String))
        let cases = try XCTUnwrap(table["cases"] as? [[String: String]])
        XCTAssertFalse(cases.isEmpty)
        for vector in cases {
            let u = try hex(vector, "u")
            let expected = try hex(vector, "result")
            if expected.isEmpty {
                XCTAssertThrowsError(try EngineCPace.scalarMultVfy(scalar: scalar, point: u), vector["u"] ?? "")
            } else {
                XCTAssertEqual(try EngineCPace.scalarMultVfy(scalar: scalar, point: u), expected, vector["u"] ?? "")
            }
        }
    }

    /// Whole runs from the client's side: its messages, and whether it trusts the engine's
    /// Tb. A machine in the middle (other certificates in one of the views) never confirms.
    func testExchangesFromTheClientsSide() throws {
        let exchanges = try XCTUnwrap(vectors["exchanges"] as? [[String: Any]])
        let names = Set(exchanges.compactMap { $0["name"] as? String })
        XCTAssertTrue(names.isSuperset(of: ["ok", "wrong_pin", "mitm_server_certificate", "mitm_client_certificate"]))
        for exchange in exchanges {
            let name = try XCTUnwrap(exchange["name"] as? String)
            let sid = try hex(exchange.compactMapValues { $0 as? String }, "sid")
            let client = try XCTUnwrap(exchange["client"] as? [String: Any]).compactMapValues { $0 as? String }
            let engine = try XCTUnwrap(exchange["engine"] as? [String: Any]).compactMapValues { $0 as? String }
            let engineAccepts = try XCTUnwrap(exchange["engine_accepts"] as? Bool)

            let serverCertificate = Data(try hex(client, "server_certificate"))
            let clientCertificate = Data(try hex(client, "client_certificate"))
            let ci = EngineCPace.channelID(serverCertificate: serverCertificate, clientCertificate: clientCertificate)
            XCTAssertEqual(ci, try hex(client, "ci"), name)
            let pin = try XCTUnwrap(client["pin"])
            XCTAssertEqual(EngineCPace.calculateGenerator(prs: Array(pin.utf8), ci: ci, sid: sid),
                           try hex(client, "generator"), name)

            var initiator = try EngineCPaceInitiator(pin: pin, ci: ci, sid: sid, scalar: try hex(client, "ya"))
            XCTAssertEqual(initiator.sid, Data(sid), name)
            XCTAssertEqual(initiator.share, Data(try hex(client, "share")), name)
            let ta = try initiator.confirm(engineShare: Data(try hex(engine, "share")))
            XCTAssertEqual(ta, Data(try hex(client, "confirmation")), name)
            XCTAssertEqual(ta == Data(try hex(engine, "expected_confirmation")), engineAccepts, name)

            let tb = Data(try hex(engine, "confirmation"))
            let clientAccepts = tb == Data(try hex(client, "expected_confirmation"))
            if engineAccepts {
                XCTAssertEqual(clientAccepts, try XCTUnwrap(exchange["client_accepts"] as? Bool), name)
            }
            if clientAccepts {
                XCTAssertNoThrow(try initiator.verify(engineConfirmation: tb), name)
            } else {
                XCTAssertThrowsError(try initiator.verify(engineConfirmation: tb), name) {
                    XCTAssertEqual($0 as? EngineCPace.Failure, .confirmation, name)
                }
            }
            // Single use: a second Tb is never checked.
            XCTAssertThrowsError(try initiator.verify(engineConfirmation: tb), name) {
                XCTAssertEqual($0 as? EngineCPace.Failure, .used, name)
            }
        }
    }

    func testFreshExchangesDifferAndKeepSecretsOutOfDescriptions() throws {
        let server = Data(repeating: 1, count: 40), device = Data(repeating: 2, count: 40)
        let first = try EngineCPaceInitiator(pin: "123456", serverCertificate: server, clientCertificate: device)
        let second = try EngineCPaceInitiator(pin: "123456", serverCertificate: server, clientCertificate: device)
        XCTAssertEqual(first.sid.count, EngineCPace.sidSize)
        XCTAssertEqual(first.share.count, EngineCPace.shareSize)
        XCTAssertNotEqual(first.sid, second.sid)
        XCTAssertNotEqual(first.share, second.share)
        for text in [String(describing: first), String(reflecting: first), dumped(first)] {
            XCTAssertFalse(text.contains("123456"), text)
            XCTAssertFalse(text.contains("scalar"), text)
        }
        XCTAssertThrowsError(try EngineCPaceInitiator(pin: "12345", serverCertificate: server, clientCertificate: device))
        XCTAssertThrowsError(try EngineCPaceInitiator(pin: "12345a", serverCertificate: server, clientCertificate: device))
    }

    // MARK: Helpers

    private func dumped(_ value: some Any) -> String {
        var text = ""
        dump(value, to: &text)
        return text
    }

    private func hex(_ object: [String: String], _ key: String) throws -> [UInt8] {
        try bytes(try XCTUnwrap(object[key], "no \(key)"))
    }

    private func bytes(_ hex: String) throws -> [UInt8] {
        let characters = Array(hex.utf8)
        guard characters.count.isMultiple(of: 2) else { throw CocoaError(.coderReadCorrupt) }
        return try stride(from: 0, to: characters.count, by: 2).map { i in
            guard let byte = UInt8(String(decoding: characters[i..<i + 2], as: UTF8.self), radix: 16) else {
                throw CocoaError(.coderReadCorrupt)
            }
            return byte
        }
    }
}
