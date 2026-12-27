// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Security
import os

nonisolated enum SecureItemLookup {
    case found(Data)
    case absent
    case unreadable
}

extension SecureItemStore {
    nonisolated func read(_ item: String) -> Data? {
        guard case .found(let data) = lookup(item) else { return nil }
        return data
    }
}

/// Where a feature keeps its secrets: named items of data. The app's is `KeychainItems`, one keychain
/// service per feature; the tests' is `MemoryItems` (the Mac's test host is ad-hoc signed and must never
/// touch the user's keychain).
nonisolated protocol SecureItemStore: AnyObject, Sendable {
    func lookup(_ item: String) -> SecureItemLookup
    /// Replaces what `item` held; false when the store refused it.
    @discardableResult func write(_ data: Data, item: String) -> Bool
    func delete(_ item: String)
}

/// The keychain's calls `KeychainItems` makes, with their queries as dictionaries: the system's, or the
/// tests' recording of them (the Mac's test host never touches the user's keychain).
nonisolated struct KeychainCalls: Sendable {
    let copyMatching: @Sendable (_ query: [String: Any]) -> (OSStatus, AnyObject?)
    let update: @Sendable (_ query: [String: Any], _ values: [String: Any]) -> OSStatus
    let add: @Sendable (_ attributes: [String: Any]) -> OSStatus
    let delete: @Sendable (_ query: [String: Any]) -> OSStatus

    static let system = KeychainCalls(
        copyMatching: { query in
            var result: AnyObject?
            let status = SecItemCopyMatching(query as CFDictionary, &result)
            return (status, result)
        },
        update: { query, values in SecItemUpdate(query as CFDictionary, values as CFDictionary) },
        add: { attributes in SecItemAdd(attributes as CFDictionary, nil) },
        delete: { query in SecItemDelete(query as CFDictionary) })
}

/// The generic-password items of one keychain service on this device: never synchronized, readable after
/// the first unlock (voice mode reconnects, and the account refreshes, with the screen locked) unless the
/// service asks for less. In the data protection keychain; on a Mac build without its entitlement, which the keychain answers with
/// `errSecMissingEntitlement`, in the login keychain instead, still not synchronized.
nonisolated final class KeychainItems: SecureItemStore, Sendable {
    let service: String
    private let log: Logger
    private let calls: KeychainCalls
    private let accessible: String
    /// Whether the data protection keychain is still used: false once it answered that this build lacks
    /// its entitlement.
    private let dataProtection = OSAllocatedUnfairLock(initialState: true)

    init(service: String, log: Logger, accessible: CFString = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
         calls: KeychainCalls = .system) {
        self.accessible = accessible as String
        self.service = service
        self.log = log
        self.calls = calls
    }

    func lookup(_ item: String) -> SecureItemLookup {
        var result: AnyObject?
        let status = run { make in
            var query = make(item)
            query[kSecReturnData as String] = true
            query[kSecMatchLimit as String] = kSecMatchLimitOne
            let (status, found) = calls.copyMatching(query)
            result = found
            return status
        }
        if status != errSecSuccess, status != errSecItemNotFound {
            log.error("Keychain read failed in \(self.service, privacy: .public): \(status, privacy: .public)")
        }
        if status == errSecItemNotFound { return .absent }
        guard status == errSecSuccess, let data = result as? Data else { return .unreadable }
        return .found(data)
    }

    @discardableResult
    func write(_ data: Data, item: String) -> Bool {
        // Update first, so an item is never missing between two writes; its accessibility is written
        // again too, whatever an older item had.
        let values: [String: Any] = [kSecValueData as String: data,
                                     kSecAttrAccessible as String: accessible]
        let update = run { make in calls.update(make(item), values) }
        if update == errSecSuccess { return true }
        let add = run { make in calls.add(make(item).merging(values) { $1 }) }
        if add != errSecSuccess {
            log.error("Keychain write failed in \(self.service, privacy: .public): \(add, privacy: .public)")
        }
        return add == errSecSuccess
    }

    func delete(_ item: String) {
        _ = run { make in calls.delete(make(item)) }
    }

    /// Runs `body` with the query of an item, once more in the login keychain when the data protection
    /// keychain answers that this build lacks its entitlement, which is then remembered.
    private func run(_ body: ((String) -> [String: Any]) -> OSStatus) -> OSStatus {
        let useDataProtection = dataProtection.withLock { $0 }
        let status = body { self.query($0, dataProtection: useDataProtection) }
        guard status == errSecMissingEntitlement, useDataProtection else { return status }
        dataProtection.withLock { $0 = false }
        return body { self.query($0, dataProtection: false) }
    }

    private func query(_ item: String, dataProtection: Bool) -> [String: Any] {
        var query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: item,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any,
        ]
        if dataProtection { query[kSecUseDataProtectionKeychain as String] = true }
        return query
    }
}

/// Items in memory, for the tests and for isolated registries: they live as long as the store.
nonisolated final class MemoryItems: SecureItemStore, Sendable {
    private let items = OSAllocatedUnfairLock(initialState: [String: Data]())

    init() {}

    var itemNames: [String] { items.withLock { Array($0.keys) } }

    func lookup(_ item: String) -> SecureItemLookup {
        items.withLock { $0[item].map(SecureItemLookup.found) ?? .absent }
    }

    @discardableResult
    func write(_ data: Data, item: String) -> Bool {
        items.withLock { $0[item] = data }
        return true
    }

    func delete(_ item: String) { _ = items.withLock { $0.removeValue(forKey: item) } }
}
