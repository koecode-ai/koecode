// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import Security

/// The PIN exchange of KoeWire pairing (the engine's `internal/cpace` and docs/protocol.md
/// «Pairing»): CPACE-X25519-SHA512 of draft-irtf-cfrg-cpace-21, initiator-responder, with the
/// key confirmation of its §10.4 and KoeCode's parameters: the PIN is the PRS, CI binds the
/// SHA-256 of both TLS certificates as this side sees them, ADa and ADb are empty. A machine
/// in the middle has other certificates in each leg, so the generators differ and nothing
/// confirms; the PIN never travels and cannot be tested offline.
///
/// Everything is CryptoKit except the field arithmetic of Elligator2 (`EngineCPaceField`). The
/// shared vectors in `protocol/schema/koewire/vectors/pairing-pin.json` are the reference.
nonisolated enum EngineCPace {
    /// The label in front of CI; it changes if the exchange does.
    static let protocolLabel = "koecode-p4-pin/1"
    /// `pairing.pin_exchange.sid`.
    static let sidSize = 16
    /// `pairing.pin_exchange.share` (Ya, Yb).
    static let shareSize = 32
    /// `pairing.pin_confirm.confirmation` (Ta, Tb).
    static let confirmationSize = 64

    enum Failure: Error, Equatable {
        /// The PIN is not 6 ASCII digits.
        case invalidPin
        /// A share that is not 32 bytes, or a low-order point (the product is the neutral
        /// element whatever the scalar): abort.
        case invalidShare
        /// The engine's `Tb` does not match: someone in the middle, or a tampered answer.
        case confirmation
        /// A second use of an exchange already confirmed or failed.
        case used
        /// No random bytes from the system.
        case random
    }

    private static let dsi = Array("CPace255".utf8)
    private static let dsiISK = Array("CPace255_ISK".utf8)
    private static let macLabel = Array("CPaceMac".utf8)
    /// H.s_in_bytes of SHA-512.
    private static let hashBlockSize = 128

    /// prepend_len (draft A.1.1): the length as LEB128, then the data.
    static func prependLen(_ data: [UInt8]) -> [UInt8] {
        var n = data.count
        var out: [UInt8] = []
        repeat {
            out.append(n < 128 ? UInt8(n) : UInt8(n & 0x7f) | 0x80)
            n >>= 7
        } while n != 0
        return out + data
    }

    /// lv_cat (draft A.1.3).
    static func lvCat(_ parts: [UInt8]...) -> [UInt8] {
        parts.flatMap(prependLen)
    }

    /// generator_string (draft A.2): DSI and PRS zero-padded to the first hash block, then CI
    /// and sid.
    static func generatorString(prs: [UInt8], ci: [UInt8], sid: [UInt8]) -> [UInt8] {
        let zeroPad = max(0, hashBlockSize - 1 - prependLen(prs).count - prependLen(dsi).count)
        return lvCat(dsi, prs, [UInt8](repeating: 0, count: zeroPad), ci, sid)
    }

    /// G_X25519.calculate_generator (draft §8.1): the generator string hashed with SHA-512,
    /// its first 32 bytes decoded as a field element and mapped with Elligator2.
    static func calculateGenerator(prs: [UInt8], ci: [UInt8], sid: [UInt8]) -> [UInt8] {
        let hash = Array(SHA512.hash(data: generatorString(prs: prs, ci: ci, sid: sid)))
        return EngineCPaceField.elligator2(EngineCPaceField.decode(Array(hash[0..<32])))
    }

    /// G_X25519.scalar_mult_vfy (draft §8.1): X25519(y, point), and `invalidShare` when the
    /// result is the neutral element (32 zero bytes), as for every low-order point.
    static func scalarMultVfy(scalar: [UInt8], point: [UInt8]) throws -> [UInt8] {
        guard scalar.count == 32, point.count == 32 else { throw Failure.invalidShare }
        let product: [UInt8]
        do {
            let privateKey = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: scalar)
            let publicKey = try Curve25519.KeyAgreement.PublicKey(rawRepresentation: point)
            product = try privateKey.sharedSecretFromKeyAgreement(with: publicKey).withUnsafeBytes { Array($0) }
        } catch {
            throw Failure.invalidShare
        }
        guard product.count == 32, product.reduce(0, |) != 0 else { throw Failure.invalidShare }
        return product
    }

    /// KoeCode's CI: lv_cat(protocolLabel, SHA-256(server certificate), SHA-256(client
    /// certificate)), with the DER leaf certificates as this side sees them.
    static func channelID(serverCertificate: Data, clientCertificate: Data) -> [UInt8] {
        lvCat(Array(protocolLabel.utf8), Array(SHA256.hash(data: serverCertificate)),
              Array(SHA256.hash(data: clientCertificate)))
    }

    /// The initiator-responder ISK (draft §6.2): SHA-512(lv_cat(DSI || "_ISK", sid, K) ||
    /// lv_cat(Ya, ADa) || lv_cat(Yb, ADb)).
    static func isk(sid: [UInt8], k: [UInt8], ya: [UInt8], ada: [UInt8] = [], yb: [UInt8], adb: [UInt8] = []) -> [UInt8] {
        Array(SHA512.hash(data: lvCat(dsiISK, sid, k) + lvCat(ya, ada) + lvCat(yb, adb)))
    }

    /// mac_key = SHA-512("CPaceMac" || sid || ISK) (draft §10.4).
    static func macKey(sid: [UInt8], isk: [UInt8]) -> [UInt8] {
        Array(SHA512.hash(data: macLabel + sid + isk))
    }

    /// A party's authenticator over the share it sent (§10.4): HMAC-SHA-512(mac_key,
    /// lv_cat(Y, AD)).
    static func tag(macKey: [UInt8], share: [UInt8], ad: [UInt8] = []) -> [UInt8] {
        Array(HMAC<SHA512>.authenticationCode(for: lvCat(share, ad), using: SymmetricKey(data: macKey)))
    }

    static func randomBytes(_ count: Int) throws -> [UInt8] {
        var bytes = [UInt8](repeating: 0, count: count)
        guard SecRandomCopyBytes(kSecRandomDefault, count, &bytes) == errSecSuccess else { throw Failure.random }
        return bytes
    }

    static func isPin(_ pin: String) -> Bool {
        pin.utf8.count == 6 && pin.utf8.allSatisfy { (0x30...0x39).contains($0) }
    }
}

/// Party A of the exchange, the client: it draws sid and ya, sends sid and Ya
/// (`pairing.pin_exchange`), receives Yb, sends Ta (`pairing.pin_confirm`) and checks the
/// engine's Tb before the engine's certificate may be trusted. Single use: the exchange admits
/// one guess. It holds secrets, so it never describes them (`description`, `dump`).
nonisolated struct EngineCPaceInitiator: Sendable, CustomStringConvertible, CustomDebugStringConvertible, CustomReflectable {
    /// To send in `pairing.pin_exchange.sid`.
    let sid: Data
    /// Ya, to send in `pairing.pin_exchange.share`.
    let share: Data

    private var scalar: [UInt8]
    private var expectedConfirmation: [UInt8]?
    private var used = false

    /// Starts the exchange with the PIN typed and the certificates of this TLS connection:
    /// the one the engine presented and the device's own.
    init(pin: String, serverCertificate: Data, clientCertificate: Data) throws {
        try self.init(pin: pin,
                      ci: EngineCPace.channelID(serverCertificate: serverCertificate, clientCertificate: clientCertificate),
                      sid: EngineCPace.randomBytes(EngineCPace.sidSize),
                      scalar: EngineCPace.randomBytes(32))
    }

    /// With a given CI, sid and scalar: the vectors.
    init(pin: String, ci: [UInt8], sid: [UInt8], scalar: [UInt8]) throws {
        guard EngineCPace.isPin(pin) else { throw EngineCPace.Failure.invalidPin }
        let generator = EngineCPace.calculateGenerator(prs: Array(pin.utf8), ci: ci, sid: sid)
        self.share = Data(try EngineCPace.scalarMultVfy(scalar: scalar, point: generator))
        self.sid = Data(sid)
        self.scalar = scalar
    }

    /// Takes the engine's Yb and returns Ta, for `pairing.pin_confirm`. A low-order or
    /// malformed Yb is `invalidShare`: abort.
    mutating func confirm(engineShare: Data) throws -> Data {
        guard !used, expectedConfirmation == nil else { throw EngineCPace.Failure.used }
        let yb = Array(engineShare)
        let k: [UInt8]
        do {
            guard yb.count == EngineCPace.shareSize else { throw EngineCPace.Failure.invalidShare }
            k = try EngineCPace.scalarMultVfy(scalar: scalar, point: yb)
        } catch {
            wipe()
            throw error
        }
        let sid = Array(self.sid), ya = Array(share)
        let isk = EngineCPace.isk(sid: sid, k: k, ya: ya, yb: yb)
        let macKey = EngineCPace.macKey(sid: sid, isk: isk)
        expectedConfirmation = EngineCPace.tag(macKey: macKey, share: yb)
        scalar = []
        return Data(EngineCPace.tag(macKey: macKey, share: ya))
    }

    /// Checks the engine's Tb in constant time. Only a normal return lets the client trust
    /// the engine's certificate.
    mutating func verify(engineConfirmation: Data) throws {
        guard !used, let expected = expectedConfirmation else { throw EngineCPace.Failure.used }
        wipe()
        let received = Array(engineConfirmation)
        guard received.count == expected.count else { throw EngineCPace.Failure.confirmation }
        var difference: UInt8 = 0
        for i in 0..<expected.count { difference |= expected[i] ^ received[i] }
        guard difference == 0 else { throw EngineCPace.Failure.confirmation }
    }

    private mutating func wipe() {
        scalar = []
        expectedConfirmation = nil
        used = true
    }

    var description: String { "EngineCPaceInitiator" }
    var debugDescription: String { description }
    var customMirror: Mirror { Mirror(self, children: []) }
}
