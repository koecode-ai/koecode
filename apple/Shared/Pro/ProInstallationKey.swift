// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import os

/// The installation's P-256 key: its identity toward the accounts service and the push relay, made on
/// first use and never leaving the device. In the Secure Enclave when there is one (the Keychain keeps only
/// the enclave's wrapped handle), otherwise in the Keychain itself. It is not the device's key toward its
/// engines, so engines and the service cannot link the two.
nonisolated final class ProInstallationKey: @unchecked Sendable {
    private enum Key {
        case enclave(SecureEnclave.P256.Signing.PrivateKey)
        case software(P256.Signing.PrivateKey)
    }

    private static let item = "installation-key"
    private let key: Key

    /// The SubjectPublicKeyInfo in DER, sent with every signed request.
    let spki: Data
    /// Lower-case hex of the SHA-256 of `spki`: the installation's id at the service.
    let fingerprint: String

    private init(_ key: Key) {
        self.key = key
        switch key {
        case .enclave(let k): spki = k.publicKey.derRepresentation
        case .software(let k): spki = k.publicKey.derRepresentation
        }
        fingerprint = SHA256.hash(data: spki).map { String(format: "%02x", $0) }.joined()
    }

    /// A key from its PKCS#8 PEM, for the test-only installation key of the shared request cases.
    convenience init(pem: String) throws {
        self.init(.software(try P256.Signing.PrivateKey(pemRepresentation: pem)))
    }

    /// The stored key, or a new one saved in `store`. Nil only when the store cannot keep a key, so that
    /// an installation never signs in with a key it would lose.
    static func load(from store: SecureItemStore, useEnclave: Bool = SecureEnclave.isAvailable) -> ProInstallationKey? {
        if let stored = store.read(item) {
            if stored.first == 0x45, let k = try? SecureEnclave.P256.Signing.PrivateKey(dataRepresentation: stored.dropFirst()) {
                return ProInstallationKey(.enclave(k))
            }
            if stored.first == 0x53, let k = try? P256.Signing.PrivateKey(rawRepresentation: stored.dropFirst()) {
                return ProInstallationKey(.software(k))
            }
            Logger.account.error("Account: the installation key is unreadable; making a new one")
        }
        // 0x45 «E»: an enclave handle; 0x53 «S»: a software key's raw bytes.
        if useEnclave, let k = try? SecureEnclave.P256.Signing.PrivateKey() {
            if store.write(Data([0x45]) + k.dataRepresentation, item: item) { return ProInstallationKey(.enclave(k)) }
        }
        let k = P256.Signing.PrivateKey()
        guard store.write(Data([0x53]) + k.rawRepresentation, item: item) else { return nil }
        return ProInstallationKey(.software(k))
    }

    var isInSecureEnclave: Bool {
        if case .enclave = key { return true }
        return false
    }

    /// The ASN.1 DER ECDSA P-256 SHA-256 signature of `message`.
    func sign(_ message: Data) throws -> Data {
        switch key {
        case .enclave(let k): return try k.signature(for: message).derRepresentation
        case .software(let k): return try k.signature(for: message).derRepresentation
        }
    }
}
