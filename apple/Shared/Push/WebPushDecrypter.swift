// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation

/// Opens what an engine encrypted to this device (RFC 8291, `aes128gcm` of RFC 8188, one record): the
/// payload `p` of a push of KoeCode's relay. The engine encrypts to the device's P-256 key and to the
/// auth secret it was given; each engine has its own secret, so the one that opens a payload names the
/// engine that wrote it, and no engine can write as another. The engine side is
/// `engine/internal/webpush`; Android's twin is `WebPushDecrypter.kt`.
///
/// Pure: the notification service extension runs it, and macOSTests checks it with the RFC's example.
nonisolated enum WebPushDecrypter {
    static let authSecretLength = 16
    static let publicKeyLength = 65

    /// Why a payload is refused. Only the case is ever logged, never a byte of it.
    enum Failure: Error, Equatable, Sendable {
        /// Not the shape of one `aes128gcm` record with a P-256 sender key.
        case malformed
        /// No secret of these keys opens it: another device's keys, an engine unpaired, or changed bytes.
        case authentication
        /// It opened, but its padding is not RFC 8188's last-record padding.
        case padding
    }

    struct Opened: Equatable, Sendable {
        let engineID: String
        let plaintext: Data
    }

    /// `body` opened with `privateKey` and whichever of `auths` (by engine id) passes the GCM tag.
    static func decrypt(_ body: Data, privateKey: P256.KeyAgreement.PrivateKey,
                        auths: [String: Data]) throws(Failure) -> Opened {
        let bytes = [UInt8](body)
        // salt (16) | rs (4) | idlen (1) | keyid (idlen) | one record (at least the 16-byte tag)
        guard bytes.count >= 21 else { throw .malformed }
        let salt = Data(bytes[0..<16])
        let recordSize = bytes[16..<20].reduce(UInt32(0)) { $0 << 8 | UInt32($1) }
        let idLength = Int(bytes[20])
        guard idLength == publicKeyLength, bytes.count >= 21 + idLength + 17 else { throw .malformed }
        let senderKey = Data(bytes[21..<(21 + idLength)])
        let record = Data(bytes[(21 + idLength)...])
        // A single record: the whole ciphertext fits in its record size (RFC 8188 §2).
        guard recordSize >= 18, UInt64(record.count) <= UInt64(recordSize) else { throw .malformed }
        guard let sender = try? P256.KeyAgreement.PublicKey(x963Representation: senderKey),
              let shared = try? privateKey.sharedSecretFromKeyAgreement(with: sender) else { throw .malformed }
        let ecdh = shared.withUnsafeBytes { Data($0) }
        let receiverKey = privateKey.publicKey.x963Representation

        // Every engine's secret in turn, in a fixed order: only the right one passes the tag.
        for engineID in auths.keys.sorted() {
            guard let auth = auths[engineID], auth.count == authSecretLength else { continue }
            let (key, nonce) = Self.keys(ecdh: ecdh, auth: auth, salt: salt,
                                         receiverKey: receiverKey, senderKey: senderKey)
            guard let opened = try? Self.open(record, key: key, nonce: nonce) else { continue }
            return Opened(engineID: engineID, plaintext: try unpad(opened))
        }
        throw .authentication
    }

    /// The content encryption key and nonce of RFC 8291 §3.4 and RFC 8188 §2.2.
    static func keys(ecdh: Data, auth: Data, salt: Data, receiverKey: Data,
                     senderKey: Data) -> (key: SymmetricKey, nonce: Data) {
        let prkKey = HKDF<SHA256>.extract(inputKeyMaterial: SymmetricKey(data: ecdh), salt: auth)
        let keyInfo = Data("WebPush: info".utf8) + Data([0]) + receiverKey + senderKey
        let ikm = HKDF<SHA256>.expand(pseudoRandomKey: prkKey, info: keyInfo, outputByteCount: 32)
        let prk = HKDF<SHA256>.extract(inputKeyMaterial: ikm, salt: salt)
        let cek = HKDF<SHA256>.expand(pseudoRandomKey: prk, info: Data("Content-Encoding: aes128gcm".utf8) + Data([0]),
                                      outputByteCount: 16)
        let nonce = HKDF<SHA256>.expand(pseudoRandomKey: prk, info: Data("Content-Encoding: nonce".utf8) + Data([0]),
                                        outputByteCount: 12)
        return (cek, nonce.withUnsafeBytes { Data($0) })
    }

    private static func open(_ record: Data, key: SymmetricKey, nonce: Data) throws -> Data {
        let box = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: nonce),
                                        ciphertext: record.dropLast(16), tag: record.suffix(16))
        return try AES.GCM.open(box, using: key)
    }

    /// The last record's padding: the data, the delimiter 0x02, then zeros.
    private static func unpad(_ padded: Data) throws(Failure) -> Data {
        guard let delimiter = padded.lastIndex(where: { $0 != 0 }), padded[delimiter] == 0x02 else {
            throw .padding
        }
        return padded[padded.startIndex..<delimiter]
    }
}

nonisolated extension Data {
    /// Base64url, as KoeWire carries keys and the relay the payload: unpadded, or padded.
    init?(base64URL text: String) {
        var base64 = text.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        while base64.hasSuffix("=") { base64.removeLast() }
        base64 += String(repeating: "=", count: (4 - base64.count % 4) % 4)
        self.init(base64Encoded: base64)
    }

    var base64URLEncoded: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }
}
