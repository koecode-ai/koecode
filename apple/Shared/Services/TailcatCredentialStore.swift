// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Tailcat secrets of each paired engine on this device: its address (`tc`, a bearer secret
// that reaches the engine from any network) and this device's node private key for it. They
// live only in the keychain, readable after the first unlock (voice mode reconnects with the
// screen locked) and only on this device: never in `paired_macs.json`, which goes into
// backups, nor in defaults or files, and never synced to iCloud.

import CryptoKit
import Foundation
import os

/// One engine's Tailcat secrets, by the id of its `PairedMac` entry.
nonisolated final class TailcatCredentialStore: Sendable {
    private let backend: any SecureItemStore
    /// Serialises the read-then-create of a node key, so two callers never make two keys.
    private let lock = OSAllocatedUnfairLock()

    init(backend: any SecureItemStore) {
        self.backend = backend
    }

    /// The keychain items of the service `com.koecode.tailcat`; memory in tests (`inMemory()`).
    static var keychain: TailcatCredentialStore {
        TailcatCredentialStore(backend: KeychainItems(service: service, log: .pairing))
    }
    static func inMemory() -> TailcatCredentialStore { TailcatCredentialStore(backend: MemoryItems()) }
    static let service = "com.koecode.tailcat"

    /// The engine's Tailcat address; nil when none is known.
    func address(for engine: UUID) -> String? {
        backend.read(Self.addressAccount(engine)).flatMap { String(data: $0, encoding: .utf8) }
    }

    /// Saves the address, or removes it with nil. An address that fails
    /// `TailcatAddressText`'s checks is not kept.
    func setAddress(_ address: String?, for engine: UUID) {
        let account = Self.addressAccount(engine)
        guard let address, TailcatAddressText.isValid(address) else {
            backend.delete(account)
            return
        }
        if !backend.write(Data(address.utf8), item: account) {
            Logger.pairing.error("Could not keep the engine's remote address in the keychain")
        }
    }

    /// This device's node private key for the engine (32 bytes, X25519), made the first time
    /// and the same in every connection after: the engine registers its public part. Nil only
    /// when the keychain refuses to keep a new one.
    func nodePrivateKey(for engine: UUID) -> Data? {
        lock.withLock {
            let account = Self.nodeKeyAccount(engine)
            // Only confirmed absence permits creation. A locked keychain or a
            // malformed existing item must leave the original recoverable.
            switch backend.lookup(account) {
            case .found(let key): return key.count == 32 ? key : nil
            case .unreadable: return nil
            case .absent: break
            }
            let key = Curve25519.KeyAgreement.PrivateKey().rawRepresentation
            guard backend.write(key, item: account) else {
                Logger.pairing.error("Could not keep a remote access key in the keychain")
                return nil
            }
            return key
        }
    }

    /// The public part of `nodePrivateKey(for:)` as `remote.tailcat` takes it: `nodekey:` and
    /// 64 lower-case hexadecimal digits.
    func nodePublicKeyText(for engine: UUID) -> String? {
        guard let raw = nodePrivateKey(for: engine),
              let key = try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: raw) else { return nil }
        return "nodekey:" + key.publicKey.rawRepresentation.map { String(format: "%02x", $0) }.joined()
    }

    /// Whether a node key exists, without making one.
    func hasNodePrivateKey(for engine: UUID) -> Bool {
        backend.read(Self.nodeKeyAccount(engine)) != nil
    }

    /// The engine is forgotten: its address and node key go with it.
    func removeAll(for engine: UUID) {
        lock.withLock {
            backend.delete(Self.addressAccount(engine))
            backend.delete(Self.nodeKeyAccount(engine))
        }
    }

    static func addressAccount(_ engine: UUID) -> String { "\(engine.uuidString).address" }
    static func nodeKeyAccount(_ engine: UUID) -> String { "\(engine.uuidString).node-key" }
}
