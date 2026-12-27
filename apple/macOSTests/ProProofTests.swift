// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The shared rule for «has Pro» (`../assets/pro`, read where it is, never copied): every row of both
/// tables of `proof-cases.json` (the verdict on a proof, and the app's state) and every canonical string of
/// `request-cases.json` must come out of the app's code exactly as the service's Go reference wrote them.
final class ProProofTests: XCTestCase {
    private static func table(_ name: String) throws -> [String: Any] {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("assets/pro/\(name)")
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])
    }

    func testTheConstantsAreTheTables() throws {
        let cases = try Self.table("proof-cases.json")
        XCTAssertEqual((cases["skew_seconds"] as? NSNumber)?.int64Value, ProProof.skew)
        XCTAssertEqual(cases["features"] as? [String], [ProProof.multiEngine, ProProof.push])
        XCTAssertEqual(cases["pro_kind"] as? String, ProProof.proKind)
        let testKey = try XCTUnwrap(ProProof.PinnedKey(try XCTUnwrap(cases["test_only_key"] as? String)))
        XCTAssertEqual(testKey.kid, ProProof.testOnlyKeyID)
        XCTAssertEqual(Set(try XCTUnwrap(cases["state_names"] as? [String])),
                       Set([ProState.signedOut, .pro, .noPro, .unreachable, .clockWrong].map(\.rawValue)))
        for reason in try XCTUnwrap(cases["reasons"] as? [String]) {
            XCTAssertNotNil(ProProof.Reason(rawValue: reason), reason)
        }
    }

    func testEveryProofCase() throws {
        let rows = try XCTUnwrap(Self.table("proof-cases.json")["proofs"] as? [[String: Any]])
        XCTAssertGreaterThanOrEqual(rows.count, 21)
        for row in rows {
            let name = try XCTUnwrap(row["name"] as? String)
            let keys = try XCTUnwrap(row["keys"] as? [String]).compactMap(ProProof.PinnedKey.init)
            let verdict = ProProof.check(
                Data(try XCTUnwrap(row["envelope"] as? String).utf8),
                installation: try XCTUnwrap(row["installation"] as? String), keys: keys,
                allowTestKey: try XCTUnwrap(row["allow_test_key"] as? Bool),
                now: try XCTUnwrap(row["now"] as? NSNumber).int64Value,
                feature: try XCTUnwrap(row["feature"] as? String)).verdict
            XCTAssertEqual(verdict.name, row["verdict"] as? String, name)
            if case .invalid(let reason) = verdict {
                XCTAssertEqual(reason.rawValue, row["reason"] as? String, name)
            } else {
                XCTAssertTrue(row["reason"] is NSNull, name)
            }
        }
    }

    func testEveryStateCase() throws {
        let rows = try XCTUnwrap(Self.table("proof-cases.json")["states"] as? [[String: Any]])
        XCTAssertGreaterThanOrEqual(rows.count, 14)
        for row in rows {
            let name = try XCTUnwrap(row["name"] as? String)
            let proof: ProProof.Verdict? = switch try XCTUnwrap(row["proof"] as? String) {
            case "valid": .valid
            case "expired": .expired
            case "invalid": .invalid(.malformed)
            default: nil
            }
            let state = ProState.of(.init(
                signedIn: try XCTUnwrap(row["signed_in"] as? Bool), proof: proof,
                reached: try XCTUnwrap(row["reached"] as? Bool),
                serverTime: (row["server_time"] as? NSNumber)?.int64Value ?? 0,
                now: try XCTUnwrap(row["now"] as? NSNumber).int64Value))
            XCTAssertEqual(state.rawValue, row["state"] as? String, name)
        }
    }

    func testEveryRequestString() throws {
        let table = try Self.table("request-cases.json")
        let identity = try XCTUnwrap(table["identity"] as? [String: Any])
        let spki = try XCTUnwrap(Data(base64Encoded: try XCTUnwrap(identity["spki"] as? String)))
        let fingerprint = SHA256.hash(data: spki).map { String(format: "%02x", $0) }.joined()
        XCTAssertEqual(fingerprint, identity["fingerprint"] as? String)
        XCTAssertEqual(table["headers"] as? [String],
                       ["KoeCode-Identity", "KoeCode-Timestamp", "KoeCode-Nonce", "KoeCode-Signature"])
        let rows = try XCTUnwrap(table["cases"] as? [[String: Any]])
        XCTAssertGreaterThanOrEqual(rows.count, 8)
        for row in rows {
            let name = try XCTUnwrap(row["name"] as? String)
            let string = ProSignedRequest.stringToSign(
                audience: try XCTUnwrap(row["audience"] as? String), method: try XCTUnwrap(row["method"] as? String),
                pathQuery: try XCTUnwrap(row["path_query"] as? String),
                body: Data(try XCTUnwrap(row["body"] as? String).utf8),
                timestamp: try XCTUnwrap(row["timestamp"] as? NSNumber).int64Value,
                nonce: try XCTUnwrap(row["nonce"] as? String), fingerprint: fingerprint)
            XCTAssertEqual(String(decoding: string, as: UTF8.self), row["string_to_sign"] as? String, name)
            XCTAssertEqual(SHA256.hash(data: string).map { String(format: "%02x", $0) }.joined(),
                           row["string_to_sign_sha256"] as? String, name)
        }
    }

    func testTheInstallationKeySignsWhatItsSpkiVerifies() throws {
        let store = MemoryItems()
        let key = try XCTUnwrap(ProInstallationKey.load(from: store, useEnclave: false))
        let again = try XCTUnwrap(ProInstallationKey.load(from: store, useEnclave: false))
        XCTAssertEqual(key.fingerprint, again.fingerprint, "the key is kept, not made again")
        XCTAssertTrue(ProProof.isFingerprint(key.fingerprint))
        let message = Data("KoeCode signed request v1\nexample".utf8)
        let signature = try P256.Signing.ECDSASignature(derRepresentation: key.sign(message))
        let publicKey = try P256.Signing.PublicKey(derRepresentation: key.spki)
        XCTAssertTrue(publicKey.isValidSignature(signature, for: message))
        let headers = try ProSignedRequest.headers(key: key, audience: "billing.test", method: "POST",
                                                   pathQuery: "/v1/app/account", body: Data(), timestamp: 1)
        XCTAssertEqual(headers["KoeCode-Nonce"]?.count, 22)
        XCTAssertEqual(headers["KoeCode-Identity"], key.spki.base64EncodedString())
    }

    /// The build wrote `services.json` into the bundle as it is in `assets/pro`, and the app takes its
    /// release services and its platform from it.
    @MainActor func testTheBundledServicesAreAssetsPro() throws {
        let source = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("assets/pro/services.json")
        let bundled = try XCTUnwrap(Bundle.main.url(forResource: "services", withExtension: "json", subdirectory: "Pro"))
        XCTAssertEqual(try Data(contentsOf: bundled), try Data(contentsOf: source), "the build copies the file unchanged")

        let services = ProServices.bundled
        let relay = try XCTUnwrap(Self.table("services.json")["release_push_relay"] as? [String: Any])
        XCTAssertEqual(PushRelayConfig.release.baseURL.absoluteString, relay["base_url"] as? String)
        XCTAssertEqual(PushRelayConfig.release.audience, relay["audience"] as? String)
        XCTAssertEqual(PushRelayConfig.release.maxEngines, (relay["max_items"] as? NSNumber)?.intValue)
        XCTAssertEqual(ProServiceConfig.release.baseURL, services.releaseAccountsService.baseURL)
        XCTAssertEqual(ProServiceConfig.release.audience, services.releaseAccountsService.audience)
        XCTAssertEqual(ProServiceConfig.release.keys.count, services.releaseAccountsService.keys.count)

        for environment in ApnsEnvironment.knownCases {
            XCTAssertNotNil(services.relayName(of: environment), "the relay has a name for \(environment)")
        }

        XCTAssertEqual(services.platform(ProAccount.currentPlatform)?.computer, true, "the Mac is a computer")
        for platform in ["ios", "ipados"] {
            XCTAssertEqual(services.platform(platform)?.computer, false, platform)
        }
        for platform in services.appPlatforms {
            XCTAssertNotEqual(ProAccountSettingsView.platformName(platform.name), platform.name,
                              "\(platform.name) has a name in the app")
        }
    }

    func testTheTestKeyIsNotTrustedInRelease() {
        XCTAssertFalse(ProServiceConfig.release.keys.contains { $0.kid == ProProof.testOnlyKeyID },
                       "the test-only key is never a release key")
        XCTAssertEqual(ProServiceConfig.release.allowTestKey, ProServiceConfig.isDebugBuild)
    }
}
