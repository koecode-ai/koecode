// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import OSLog
import Security
import XCTest
@testable import KoeCode

/// What `KeychainItems` asks of the keychain, recorded instead of done (the test host never touches the
/// user's keychain): every item is this device's only, readable after the first unlock and never
/// synchronized, in the data protection keychain, or in the login keychain once that one answers that the
/// build lacks its entitlement.
final class KeychainItemsTests: XCTestCase {

    /// The keychain's calls, recorded, each answered by `answer`.
    final class Recorder: @unchecked Sendable {
        struct Call {
            let name: String
            let query: [String: Any]
            let values: [String: Any]
        }

        private let lock = NSLock()
        private var _calls: [Call] = []
        var calls: [Call] { lock.withLock { _calls } }
        /// The status of a call, from its name and whether it was in the data protection keychain.
        var answer: (_ name: String, _ dataProtection: Bool) -> OSStatus = { _, _ in errSecSuccess }

        private func record(_ name: String, _ query: [String: Any], _ values: [String: Any] = [:]) -> OSStatus {
            lock.withLock { _calls.append(Call(name: name, query: query, values: values)) }
            return answer(name, query[kSecUseDataProtectionKeychain as String] as? Bool == true)
        }

        var keychain: KeychainCalls {
            KeychainCalls(
                copyMatching: { (self.record("copy", $0), Data("secret".utf8) as AnyObject) },
                update: { self.record("update", $0, $1) },
                add: { self.record("add", $0) },
                delete: { self.record("delete", $0) })
        }
    }

    private let recorder = Recorder()
    private lazy var items = KeychainItems(service: "ai.koecode.test", log: .account, calls: recorder.keychain)

    private func assertThisDeviceOnly(_ attributes: [String: Any], dataProtection: Bool,
                                      file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(attributes[kSecClass as String] as? String, kSecClassGenericPassword as String, file: file, line: line)
        XCTAssertEqual(attributes[kSecAttrService as String] as? String, "ai.koecode.test", file: file, line: line)
        XCTAssertEqual(attributes[kSecAttrAccount as String] as? String, "node-key", file: file, line: line)
        XCTAssertEqual(attributes[kSecAttrAccessible as String] as? String,
                       kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly as String, file: file, line: line)
        XCTAssertEqual(attributes[kSecAttrSynchronizable as String] as? Bool, false, file: file, line: line)
        XCTAssertEqual(attributes[kSecUseDataProtectionKeychain as String] as? Bool,
                       dataProtection ? true : nil, file: file, line: line)
        XCTAssertEqual(attributes[kSecValueData as String] as? Data, Data("key".utf8), file: file, line: line)
    }

    func testUnreadableTunnelKeyIsNeverReplaced() {
        let store = TailcatCredentialStore(backend: items)
        for status in [errSecInteractionNotAllowed, errSecSuccess] {
            // Success returns a deliberately short value, also recoverable.
            recorder.answer = { name, _ in name == "copy" ? status : errSecSuccess }
            XCTAssertTrue(store.nodePrivateKey(for: UUID()) == nil)
        }
        XCTAssertEqual(recorder.calls.map(\.name), ["copy", "copy"])
    }

    func testANewItemIsAddedThisDeviceOnlyAfterFirstUnlockAndNeverSynced() throws {
        recorder.answer = { name, _ in name == "update" ? errSecItemNotFound : errSecSuccess }
        XCTAssertTrue(items.write(Data("key".utf8), item: "node-key"))

        XCTAssertEqual(recorder.calls.map(\.name), ["update", "add"])
        let add = try XCTUnwrap(recorder.calls.last)
        assertThisDeviceOnly(add.query, dataProtection: true)
    }

    /// An item already there is updated, and its accessibility written again, whatever an older one had.
    func testAnItemThereIsUpdatedWithItsAccessibility() throws {
        XCTAssertTrue(items.write(Data("key".utf8), item: "node-key"))

        let update = try XCTUnwrap(recorder.calls.first)
        XCTAssertEqual(recorder.calls.map(\.name), ["update"])
        assertThisDeviceOnly(update.query.merging(update.values) { $1 }, dataProtection: true)
    }

    /// A Mac build without the data protection keychain's entitlement writes to the login keychain, still
    /// this device's only and never synchronized, and stays there.
    func testWithoutTheEntitlementTheLoginKeychainIsUsedTheSameWay() throws {
        recorder.answer = { name, dataProtection in
            if dataProtection { return errSecMissingEntitlement }
            return name == "update" ? errSecItemNotFound : errSecSuccess
        }
        XCTAssertTrue(items.write(Data("key".utf8), item: "node-key"))
        XCTAssertEqual(recorder.calls.map(\.name), ["update", "update", "add"])
        assertThisDeviceOnly(try XCTUnwrap(recorder.calls.last).query, dataProtection: false)

        XCTAssertEqual(items.read("node-key"), Data("secret".utf8))
        items.delete("node-key")
        for call in recorder.calls.suffix(2) {
            XCTAssertNil(call.query[kSecUseDataProtectionKeychain as String], "\(call.name) stays in the login keychain")
            XCTAssertEqual(call.query[kSecAttrSynchronizable as String] as? Bool, false, call.name)
        }
    }
}
