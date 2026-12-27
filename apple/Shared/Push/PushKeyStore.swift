// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import Security
import os

/// This device's push keys (RFC 8291 §2): one P-256 key pair, and a 16-byte auth secret and the name of
/// each paired engine. The app makes them and gives each engine its own public half and secret
/// (`device.register_push`); the notification service extension reads them to open the engine's pushes.
/// Both read the same keychain items, in an access group they share (`PushKeychain`). Nothing of it is
/// backed up or synced: a restored phone makes new keys, and each engine gets them on its next
/// registration.
nonisolated protocol PushKeyStore: Sendable {
    /// The key pair, made the first time. Nil when the keychain cannot keep it (a build without the
    /// keychain group): then no engine is told about this device.
    func privateKey() -> P256.KeyAgreement.PrivateKey?
    /// The private key only if it exists: the extension never makes one.
    func existingPrivateKey() -> P256.KeyAgreement.PrivateKey?
    /// The engines that have a secret, with their names.
    func engines() -> [String: PushEngineKey]
    /// `engineID`'s secret, made and saved the first time (its name is updated). Nil when it cannot be
    /// saved: an engine never holds a secret this device would lose.
    func auth(for engineID: String, name: String) -> Data?
    /// Drops `engineID`'s secret: it was unpaired.
    func forget(_ engineID: String)
    /// Keeps only the secrets of `engineIDs`, the paired engines.
    func retain(_ engineIDs: Set<String>)
}

/// One engine's entry: its auth secret and its name as this device knows it (what an alert shows when
/// it has no title of its own).
nonisolated struct PushEngineKey: Codable, Equatable, Sendable {
    var auth: Data
    var name: String
}

nonisolated extension PushKeyStore {
    /// The secrets by engine id, as the decrypter takes them.
    func auths() -> [String: Data] { engines().mapValues(\.auth) }
}

// MARK: - Keychain

/// The keychain items of `PushKeyStore`: `key` (the private key's raw bytes) and `engines` (JSON), of
/// the service `ai.koecode.push`, in the access group the app and its extension share. Readable after
/// the first unlock, so a push to a locked phone opens.
nonisolated final class PushKeychain: PushKeyStore, @unchecked Sendable {
    static let service = "ai.koecode.push"
    /// The Info.plist key with the shared access group, `$(AppIdentifierPrefix)<prefix>.push` (both the
    /// app's and the extension's plist).
    static let groupInfoKey = "KoeCodePushKeychainGroup"

    private struct Contents: Codable {
        var version = 1
        var engines: [String: PushEngineKey] = [:]
    }

    private let group: String?
    private let lock = NSLock()

    /// `group` nil: the build has no shared group (unsigned, no team), and nothing is kept.
    init(group: String? = PushKeychain.bundleGroup) {
        self.group = group
    }

    /// The group in this bundle's Info.plist; nil when it was not expanded (no team).
    static var bundleGroup: String? {
        guard let group = Bundle.main.object(forInfoDictionaryKey: groupInfoKey) as? String,
              !group.isEmpty, !group.hasPrefix("$("), !group.hasPrefix(".") else { return nil }
        return group
    }

    func privateKey() -> P256.KeyAgreement.PrivateKey? {
        lock.withLock {
            if let key = readKey() { return key }
            let key = P256.KeyAgreement.PrivateKey()
            guard write(key.rawRepresentation, account: "key") else { return nil }
            return key
        }
    }

    func existingPrivateKey() -> P256.KeyAgreement.PrivateKey? {
        lock.withLock { readKey() }
    }

    func engines() -> [String: PushEngineKey] {
        lock.withLock { readContents().engines }
    }

    func auth(for engineID: String, name: String) -> Data? {
        lock.withLock { () -> Data? in
            var contents = readContents()
            if var entry = contents.engines[engineID] {
                guard entry.name != name else { return entry.auth }
                entry.name = name
                contents.engines[engineID] = entry
                return save(contents) ? entry.auth : nil
            }
            var auth = Data(count: WebPushDecrypter.authSecretLength)
            let status = auth.withUnsafeMutableBytes { SecRandomCopyBytes(kSecRandomDefault, $0.count, $0.baseAddress!) }
            guard status == errSecSuccess else { return nil }
            contents.engines[engineID] = PushEngineKey(auth: auth, name: name)
            return save(contents) ? auth : nil
        }
    }

    func forget(_ engineID: String) {
        lock.withLock {
            var contents = readContents()
            guard contents.engines.removeValue(forKey: engineID) != nil else { return }
            _ = save(contents)
        }
    }

    func retain(_ engineIDs: Set<String>) {
        lock.withLock {
            var contents = readContents()
            let kept = contents.engines.filter { engineIDs.contains($0.key) }
            guard kept.count != contents.engines.count else { return }
            contents.engines = kept
            _ = save(contents)
        }
    }

    // MARK: Other shared items

    /// Another item of the same service and group, which the app and its extension both read
    /// (`ShownAlerts`). Nil when it does not exist or the build has no group.
    func item(_ account: String) -> Data? { lock.withLock { read(account: account) } }

    /// Writes the item `account`; false when the build has no group or the keychain refused it.
    @discardableResult
    func setItem(_ data: Data, account: String) -> Bool { lock.withLock { write(data, account: account) } }

    // MARK: Items

    private func readKey() -> P256.KeyAgreement.PrivateKey? {
        read(account: "key").flatMap { try? P256.KeyAgreement.PrivateKey(rawRepresentation: $0) }
    }

    private func readContents() -> Contents {
        guard let data = read(account: "engines") else { return Contents() }
        guard let contents = try? JSONDecoder().decode(Contents.self, from: data), contents.version == 1 else {
            // Unreadable: each engine gets a new secret on its next registration.
            Logger.push.error("Push keys: the engines' secrets are unreadable; starting over")
            return Contents()
        }
        return contents
    }

    private func save(_ contents: Contents) -> Bool {
        guard let data = try? JSONEncoder().encode(contents) else { return false }
        return write(data, account: "engines")
    }

    private func query(account: String) -> [String: Any]? {
        guard let group else { return nil }
        return [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: Self.service,
            kSecAttrAccount as String: account,
            kSecAttrAccessGroup as String: group,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any,
            kSecUseDataProtectionKeychain as String: true,
        ]
    }

    private func read(account: String) -> Data? {
        guard var query = query(account: account) else { return nil }
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status != errSecSuccess, status != errSecItemNotFound {
            Logger.push.error("Push keys: keychain read failed (\(status, privacy: .public))")
        }
        return status == errSecSuccess ? result as? Data : nil
    }

    private func write(_ data: Data, account: String) -> Bool {
        guard let query = query(account: account) else { return false }
        let update = SecItemUpdate(query as CFDictionary, [kSecValueData as String: data] as CFDictionary)
        if update == errSecSuccess { return true }
        guard update == errSecItemNotFound else {
            Logger.push.error("Push keys: keychain update failed (\(update, privacy: .public))")
            return false
        }
        var attributes = query
        attributes[kSecValueData as String] = data
        attributes[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let add = SecItemAdd(attributes as CFDictionary, nil)
        if add != errSecSuccess {
            Logger.push.error("Push keys: keychain add failed (\(add, privacy: .public))")
        }
        return add == errSecSuccess
    }
}

// MARK: - In memory

/// The store of the tests and of a build with no keychain group: what it keeps lives as long as it.
nonisolated final class InMemoryPushKeyStore: PushKeyStore, @unchecked Sendable {
    private let lock = NSLock()
    private var key: P256.KeyAgreement.PrivateKey?
    private var entries: [String: PushEngineKey] = [:]

    init(key: P256.KeyAgreement.PrivateKey? = nil, engines: [String: PushEngineKey] = [:]) {
        self.key = key
        self.entries = engines
    }

    func privateKey() -> P256.KeyAgreement.PrivateKey? {
        lock.withLock {
            if let key { return key }
            let made = P256.KeyAgreement.PrivateKey()
            key = made
            return made
        }
    }

    func existingPrivateKey() -> P256.KeyAgreement.PrivateKey? { lock.withLock { key } }

    func engines() -> [String: PushEngineKey] { lock.withLock { entries } }

    func auth(for engineID: String, name: String) -> Data? {
        lock.withLock {
            if entries[engineID] == nil {
                entries[engineID] = PushEngineKey(auth: Data((0..<WebPushDecrypter.authSecretLength).map { _ in .random(in: 0...255) }),
                                                  name: name)
            }
            entries[engineID]?.name = name
            return entries[engineID]?.auth
        }
    }

    func forget(_ engineID: String) { _ = lock.withLock { entries.removeValue(forKey: engineID) } }

    func retain(_ engineIDs: Set<String>) { lock.withLock { entries = entries.filter { engineIDs.contains($0.key) } } }
}
