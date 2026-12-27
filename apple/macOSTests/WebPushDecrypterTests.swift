// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import XCTest
@testable import KoeCode

/// RFC 8291's own example (§5, Appendix A), and what the decrypter refuses.
final class WebPushDecrypterTests: XCTestCase {
    private let receiverPrivate = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"
    private let receiverPublic = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
    private let auth = "BTBZMqHH6r4Tts7J_aSIgg"
    private let message = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"

    private func key() throws -> P256.KeyAgreement.PrivateKey {
        try P256.KeyAgreement.PrivateKey(rawRepresentation: XCTUnwrap(Data(base64URL: receiverPrivate)))
    }

    func testTheRFCExampleOpens() throws {
        let key = try key()
        XCTAssertEqual(key.publicKey.x963Representation.base64URLEncoded, receiverPublic)
        let opened = try WebPushDecrypter.decrypt(try XCTUnwrap(Data(base64URL: message)), privateKey: key,
                                                  auths: ["other": Data(repeating: 7, count: 16),
                                                          "rfc": try XCTUnwrap(Data(base64URL: auth))])
        XCTAssertEqual(opened, .init(engineID: "rfc", plaintext: Data("When I grow up, I want to be a watermelon".utf8)))
    }

    func testTheSecretThatOpensItNamesTheEngine() throws {
        let key = P256.KeyAgreement.PrivateKey()
        let a = Data(repeating: 1, count: 16), b = Data(repeating: 2, count: 16)
        let body = WebPushTestEncrypter.encrypt(Data("hola".utf8), to: key.publicKey, auth: b)
        let opened = try WebPushDecrypter.decrypt(body, privateKey: key, auths: ["a": a, "b": b])
        XCTAssertEqual(opened.engineID, "b")
        XCTAssertEqual(opened.plaintext, Data("hola".utf8))
        // Padding zeros after the delimiter are RFC 8188's too.
        let padded = WebPushTestEncrypter.encrypt(Data("x".utf8), to: key.publicKey, auth: a, padding: Data([2, 0, 0, 0]))
        XCTAssertEqual(try WebPushDecrypter.decrypt(padded, privateKey: key, auths: ["a": a]).plaintext, Data("x".utf8))
    }

    func testRefusals() throws {
        let key = P256.KeyAgreement.PrivateKey()
        let auth = Data(repeating: 3, count: 16)
        let good = WebPushTestEncrypter.encrypt(Data("{}".utf8), to: key.publicKey, auth: auth)
        func refused(_ body: Data, _ auths: [String: Data] = ["e": auth], as failure: WebPushDecrypter.Failure,
                     line: UInt = #line) {
            XCTAssertThrowsError(try WebPushDecrypter.decrypt(body, privateKey: key, auths: auths), line: line) {
                XCTAssertEqual($0 as? WebPushDecrypter.Failure, failure, line: line)
            }
        }
        refused(Data(), as: .malformed)
        refused(good.prefix(40), as: .malformed)
        var shortID = good
        shortID[20] = 64
        refused(shortID, as: .malformed)
        var smallRecord = good
        smallRecord.replaceSubrange(16..<20, with: [0, 0, 0, 18])
        refused(smallRecord, as: .malformed)
        // Another device's key, no secret, another secret, a changed byte.
        refused(WebPushTestEncrypter.encrypt(Data("{}".utf8), to: P256.KeyAgreement.PrivateKey().publicKey, auth: auth),
                as: .authentication)
        refused(good, [:], as: .authentication)
        refused(good, ["e": Data(repeating: 4, count: 16)], as: .authentication)
        refused(good, ["e": Data(repeating: 3, count: 8)], as: .authentication)
        var flipped = good
        flipped[flipped.count - 1] ^= 1
        refused(flipped, as: .authentication)
        // Not the last record's delimiter.
        refused(WebPushTestEncrypter.encrypt(Data("{}".utf8), to: key.publicKey, auth: auth, padding: Data([1])),
                as: .padding)
        refused(WebPushTestEncrypter.encrypt(Data("{}".utf8), to: key.publicKey, auth: auth, padding: Data([0])),
                as: .padding)
    }

    func testBase64URLTakesPaddedAndUnpadded() {
        XCTAssertEqual(Data(base64URL: "-_8"), Data([0xfb, 0xff]))
        XCTAssertEqual(Data(base64URL: "-_8="), Data([0xfb, 0xff]))
        XCTAssertEqual(Data([0xfb, 0xff]).base64URLEncoded, "-_8")
        XCTAssertNil(Data(base64URL: "*"))
    }
}
