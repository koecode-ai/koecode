// Copyright (c) 2026 Think Big Labs S.L.
// SPDX-License-Identifier: BSD-3-Clause
import Foundation
import XCTest
@testable import Tailcat

/// Known answers for the primitives the fork keeps because CryptoKit lacks
/// them (the NaCl box used by disco and the DERP handshake), and the tag check.
final class CryptoAuditTests: XCTestCase {
    private func hex(_ string: String) -> Data {
        let text = Array(string.filter { !$0.isWhitespace })
        return Data(stride(from: 0, to: text.count, by: 2).map { UInt8(String(text[$0...$0+1]), radix: 16)! })
    }

    func testNaClPoly1305RFC8439() {
        let key = hex("85d6be7857556d337f4452fe42d506a80103808afb0db2fd4abff6af4149f51b")
        let tag = NaClBox.poly1305(Data("Cryptographic Forum Research Group".utf8), key: Array(key))
        XCTAssertEqual(tag, hex("a8061dc1305136c6c22b8baf0c0127a9"))
    }

    func testNaClBoxBeforenmMatchesNaCl() throws {
        // NaCl's own test: Alice's secret key with Bob's public key (the RFC 7748
        // pair) hashed with HSalsa20 gives this "firstkey".
        let alicePrivate = hex("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
        let bobPublic = hex("de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f")
        let key = try NaClBox.sharedKey(publicKey: bobPublic, privateKey: alicePrivate)
        XCTAssertEqual(Data(key), hex("1b27556473e985d462cd51197a9a46c76009549eac6474f206c4ee0844f68389"))
    }

    func testNaClBoxRejectsEveryAlteredTagBitAndBody() throws {
        let alice = Data(repeating: 0x11, count: 32), bob = Data(repeating: 0x22, count: 32)
        let nonce = Data(repeating: 0x33, count: 24)
        let sealed = try NaClBox.seal(Data("ping".utf8), nonce: nonce, publicKey: NaClBox.publicKey(for: bob), privateKey: alice)
        XCTAssertEqual(try NaClBox.open(sealed, nonce: nonce, publicKey: NaClBox.publicKey(for: alice), privateKey: bob), Data("ping".utf8))
        for bit in 0..<(sealed.count * 8) {
            var altered = sealed
            altered[bit / 8] ^= 1 << UInt8(bit % 8)
            XCTAssertThrowsError(try NaClBox.open(altered, nonce: nonce, publicKey: NaClBox.publicKey(for: alice), privateKey: bob))
        }
        XCTAssertThrowsError(try NaClBox.open(Data(sealed.prefix(15)), nonce: nonce, publicKey: NaClBox.publicKey(for: alice), privateKey: bob))
    }

    func testConstantTimeEqual() {
        XCTAssertTrue(TailcatCrypto.constantTimeEqual(Data(repeating: 7, count: 16), Data(repeating: 7, count: 16)))
        XCTAssertFalse(TailcatCrypto.constantTimeEqual(Data(repeating: 7, count: 16), Data(repeating: 7, count: 15)))
        for index in 0..<16 {
            var other = Data(repeating: 7, count: 16); other[index] = 6
            XCTAssertFalse(TailcatCrypto.constantTimeEqual(Data(repeating: 7, count: 16), other))
        }
    }
}
