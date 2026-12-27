// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation

/// The rule for «has Pro»: the verdict on a proof from the accounts service (the signed object
/// `koecode.entitlement.v1`, bound to this installation's key) and the app's state from it.
///
/// The rule is not written here first: it is the shared table `assets/pro/proof-cases.json`, generated
/// from the service's Go reference, which this verifier must pass row by row (`ProProofTests`). Every
/// Pro lock of the app reads only `state == .pro`; nothing here knows a subscription state.
nonisolated enum ProProof {
    /// How far the device's clock may be from the service's, both ways (`skew_seconds`).
    static let skew: Int64 = 300
    /// The Pro features: several engines at once, and push alerts through the relay (`features`).
    static let multiEngine = "multi_engine"
    static let push = "push"
    /// The only kind of proof that is Pro (`pro_kind`): an account's subscription, its Checkout trial
    /// included. An engine's card-less trial (`trial`) never is.
    static let proKind = "paid"
    static let objectType = "koecode.entitlement.v1"
    /// The kid of the test-only signing key, whose seed is public: trusted only when the build allows it.
    static let testOnlyKeyID = "135547a67a1c85f0"

    enum Reason: String, Sendable, Equatable {
        case unknownKey = "unknown_key"
        case badSignature = "bad_signature"
        case malformed
        case wrongType = "wrong_type"
        case notBound = "not_bound"
        case noFeature = "no_feature"
        case notYetValid = "not_yet_valid"
        case notPro = "not_pro"
    }

    enum Verdict: Sendable, Equatable {
        case valid
        case expired
        case invalid(Reason)

        /// The table's name of the verdict.
        var name: String {
            switch self {
            case .valid: return "valid"
            case .expired: return "expired"
            case .invalid: return "invalid"
            }
        }
    }

    /// The verdict on a proof, with when it stops counting (its `exp`) when its signature and fields are
    /// good: the app asks the service again then.
    struct Checked: Sendable, Equatable {
        let verdict: Verdict
        let expiresAt: Int64?

        static func refused(_ reason: Reason) -> Checked { Checked(verdict: .invalid(reason), expiresAt: nil) }
    }

    /// An Ed25519 key of the service, from its published form `ed25519:<base64>`, with its kid (lower-case
    /// hex of the first 8 bytes of the SHA-256 of the raw key).
    struct PinnedKey: Sendable {
        let kid: String
        let key: Curve25519.Signing.PublicKey

        init?(_ published: String) {
            let text = published.trimmingCharacters(in: .whitespaces)
            guard text.hasPrefix("ed25519:"),
                  let raw = Data(base64Encoded: String(text.dropFirst("ed25519:".count))), raw.count == 32,
                  let key = try? Curve25519.Signing.PublicKey(rawRepresentation: raw) else { return nil }
            self.key = key
            kid = SHA256.hash(data: raw).prefix(8).map { String(format: "%02x", $0) }.joined()
        }
    }

    /// The verdict on `envelope` (its JSON; the signature covers the payload inside it) for the installation
    /// whose key fingerprint is `installation` (64 lower-case hex digits), with the service's `keys`, at the
    /// device's `now`, for one Pro `feature` (`multiEngine` or `push`).
    static func check(_ envelope: Data, installation: String, keys: [PinnedKey], allowTestKey: Bool,
                      now: Int64, feature: String) -> Checked {
        guard let env = try? JSONSerialization.jsonObject(with: envelope) as? [String: Any],
              let kid = env["kid"] as? String, !kid.isEmpty,
              let payloadText = env["payload"] as? String, let payload = Data(base64Encoded: payloadText),
              !payload.isEmpty,
              let sigText = env["sig"] as? String, let sig = Data(base64Encoded: sigText), sig.count == 64
        else { return .refused(.malformed) }

        let pinned = keys.filter { allowTestKey || $0.kid != testOnlyKeyID }
        guard let key = pinned.first(where: { $0.kid == kid })?.key else { return .refused(.unknownKey) }
        guard key.isValidSignature(sig, for: signedBytes(type: objectType, kid: kid, payload: payload)) else {
            return .refused(.badSignature)
        }

        guard let fields = try? JSONSerialization.jsonObject(with: payload) as? [String: Any],
              let version = integer(fields["v"]), version == 1 else { return .refused(.malformed) }
        guard fields["typ"] as? String == objectType else { return .refused(.wrongType) }
        guard let iat = integer(fields["iat"]), let exp = integer(fields["exp"]), exp > iat else {
            return .refused(.malformed)
        }
        guard iat <= now + skew else { return .refused(.notYetValid) }

        guard let identity = fields["identity"] as? String, isFingerprint(identity),
              let engineID = fields["engine_id"] as? String,
              engineID.caseInsensitiveCompare(derivedEngineID(identity)) == .orderedSame,
              let kind = fields["kind"] as? String, kind == "trial" || kind == "paid"
        else { return .refused(.malformed) }
        let features = fields["features"] as? [String] ?? []

        guard identity == installation else { return .refused(.notBound) }
        guard kind == proKind else { return .refused(.notPro) }
        guard features.contains(feature) else { return .refused(.noFeature) }
        return Checked(verdict: now >= exp + skew ? .expired : .valid, expiresAt: exp)
    }

    /// What an Ed25519 signature of a signed object covers:
    /// `"KoeCode signed object v1\0" + typ + "\0" + kid + "\0" + payload`.
    static func signedBytes(type: String, kid: String, payload: Data) -> Data {
        var bytes = Data("KoeCode signed object v1".utf8)
        bytes.append(0)
        bytes.append(Data(type.utf8))
        bytes.append(0)
        bytes.append(Data(kid.utf8))
        bytes.append(0)
        bytes.append(payload)
        return bytes
    }

    /// The engine_id the service derives from a fingerprint: a version 8 UUID from its first 16 bytes.
    static func derivedEngineID(_ fingerprint: String) -> String {
        var bytes = hexBytes(fingerprint).prefix(16).map { $0 }
        guard bytes.count == 16 else { return "" }
        bytes[6] = bytes[6] & 0x0f | 0x80
        bytes[8] = bytes[8] & 0x3f | 0x80
        let hex = bytes.map { String(format: "%02X", $0) }.joined()
        let parts = [hex.prefix(8), hex.dropFirst(8).prefix(4), hex.dropFirst(12).prefix(4),
                     hex.dropFirst(16).prefix(4), hex.dropFirst(20)]
        return parts.joined(separator: "-")
    }

    static func isFingerprint(_ text: String) -> Bool {
        text.utf8.count == 64 && text.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }

    private static func hexBytes(_ text: String) -> [UInt8] {
        var bytes: [UInt8] = []
        var index = text.startIndex
        while index < text.endIndex, let next = text.index(index, offsetBy: 2, limitedBy: text.endIndex),
              let byte = UInt8(text[index..<next], radix: 16) {
            bytes.append(byte)
            index = next
        }
        return bytes
    }

    /// A JSON integer, as the service's decoder takes it: a whole number, never a string or a fraction.
    private static func integer(_ value: Any?) -> Int64? {
        guard let number = value as? NSNumber, CFGetTypeID(number) != CFBooleanGetTypeID() else { return nil }
        let double = number.doubleValue
        guard double.rounded() == double, abs(double) < 9.0e15 else { return nil }
        return number.int64Value
    }
}

// MARK: - The app's state

/// The app's Pro, one of the five states of the shared table. Every lock reads only `== .pro`.
nonisolated enum ProState: String, Sendable, Equatable, Codable {
    case signedOut = "signed_out"
    case pro
    case noPro = "no_pro"
    case unreachable
    case clockWrong = "clock_wrong"

    /// What the app knows when it decides its state.
    struct Inputs: Sendable, Equatable {
        /// The installation is signed in to an account.
        var signedIn: Bool
        /// The verdict on the stored proof; nil when there is none.
        var proof: ProProof.Verdict?
        /// The last call to the service got an answer from it.
        var reached: Bool
        /// The `server_time` of that answer (Unix seconds); used only when it was reached.
        var serverTime: Int64
        /// The device's clock.
        var now: Int64
    }

    /// The rule of the table's `states`: signed out; pro with a valid proof; when the service was reached,
    /// clock_wrong if the proof it sent is expired by a device clock more than the skew ahead of the
    /// service's, else no_pro; and unreachable when it was not reached.
    static func of(_ inputs: Inputs) -> ProState {
        guard inputs.signedIn else { return .signedOut }
        if inputs.proof == .valid { return .pro }
        guard inputs.reached else { return .unreachable }
        if inputs.proof == .expired, inputs.now > inputs.serverTime + ProProof.skew { return .clockWrong }
        return .noPro
    }
}
