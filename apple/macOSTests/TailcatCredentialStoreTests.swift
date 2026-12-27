// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import OSLog
import XCTest
@testable import KoeCode

/// Each paired engine's Tailcat address and node key: only in the keychain (here a backend in
/// memory, the test host never touches the user's keychain), one stable key per engine,
/// gone with the engine, and never in the registry's file, its defaults or the logs.
@MainActor
final class TailcatCredentialStoreTests: XCTestCase {
    private var dir: URL!
    private var defaults: UserDefaults!
    private var suiteName: String!

    override func setUpWithError() throws {
        try super.setUpWithError()
        dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("tailcat-credentials-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        suiteName = "ai.koecode.macos.testhost.tailcat-\(UUID().uuidString)"
        defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
    }

    override func tearDownWithError() throws {
        defaults.removePersistentDomain(forName: suiteName)
        try? FileManager.default.removeItem(at: dir)
        try super.tearDownWithError()
    }

    private var macsURL: URL { dir.appendingPathComponent("paired_macs.json") }

    private func makeRegistry(_ backend: MemoryItems) -> MacRegistry {
        let pins = CertificateService(isolatedTrustedDevicesAt: dir.appendingPathComponent("trusted_devices.json"))
        return MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                           storage: .isolated(storeURL: macsURL, defaults: defaults,
                                              tailcatCredentials: TailcatCredentialStore(backend: backend)))
    }

    private func makeMac(_ name: String) -> PairedMac {
        PairedMac(id: UUID(), name: name, localHost: "10.0.0.2", remoteHost: nil, port: 8765, deviceId: UUID(),
                  addedAt: Date(), lastConnectedAt: nil)
    }

    func testOneStableNodeKeyPerEngine() throws {
        let store = TailcatCredentialStore.inMemory()
        let engine = UUID()
        XCTAssertFalse(store.hasNodePrivateKey(for: engine))
        let first = try XCTUnwrap(store.nodePrivateKey(for: engine))
        XCTAssertEqual(first.count, 32)
        let keys = Set((0..<100).compactMap { _ in store.nodePrivateKey(for: engine) })
        XCTAssertEqual(keys, [first], "100 connections, one key")
        XCTAssertNotEqual(store.nodePrivateKey(for: UUID()), first, "another engine, another key")
    }

    func testThePublicKeyTextIsTheStableKeysPublicPart() throws {
        let store = TailcatCredentialStore.inMemory()
        let engine = UUID()
        let text = try XCTUnwrap(store.nodePublicKeyText(for: engine))
        let raw = try XCTUnwrap(store.nodePrivateKey(for: engine))
        let expected = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: raw).publicKey.rawRepresentation
        XCTAssertEqual(text, "nodekey:" + expected.map { String(format: "%02x", $0) }.joined())
        XCTAssertEqual(text.count, 8 + 64)
        XCTAssertEqual(store.nodePublicKeyText(for: engine), text, "the same key every time")
    }

    func testConcurrentCallersShareOneKey() async throws {
        let store = TailcatCredentialStore.inMemory()
        let engine = UUID()
        let keys = await withTaskGroup(of: Data?.self) { group in
            for _ in 0..<32 { group.addTask { store.nodePrivateKey(for: engine) } }
            return await group.reduce(into: Set<Data?>()) { $0.insert($1) }
        }
        XCTAssertEqual(keys.count, 1)
        XCTAssertNotNil(keys.first ?? nil)
    }

    func testAddressIsKeptReplacedAndClearedAndAnUnusableOneIsNot() throws {
        let store = TailcatCredentialStore.inMemory()
        let engine = UUID()
        let tc = try TailcatLinkTests.address()
        store.setAddress(tc, for: engine)
        XCTAssertEqual(store.address(for: engine), tc)
        let other = try TailcatLinkTests.address()
        store.setAddress(other, for: engine)
        XCTAssertEqual(store.address(for: engine), other)
        store.setAddress("tc!!", for: engine)
        XCTAssertNil(store.address(for: engine), "an unusable address replaces none")
        store.setAddress(tc, for: engine)
        store.setAddress(nil, for: engine)
        XCTAssertNil(store.address(for: engine))
    }

    func testSecretsStayOutOfTheRegistryFileAndDefaultsAndGoWithTheEngine() throws {
        let backend = MemoryItems()
        let registry = makeRegistry(backend)
        let kept = makeMac("Kept")
        let forgotten = makeMac("Forgotten")
        registry.add(kept)
        registry.add(forgotten)
        registry.activeMacId = forgotten.id
        let tc = try TailcatLinkTests.address()
        registry.tailcatCredentials.setAddress(tc, for: forgotten.id)
        let key = try XCTUnwrap(registry.tailcatCredentials.nodePrivateKey(for: forgotten.id))
        let keptKey = try XCTUnwrap(registry.tailcatCredentials.nodePrivateKey(for: kept.id))

        // Nothing of either secret in the entries' file or the registry's defaults.
        let file = try String(contentsOf: macsURL, encoding: .utf8)
        let stored = file + String(describing: defaults.dictionaryRepresentation())
        for secret in Self.forms(of: key) + [tc, String(tc.dropFirst(2).prefix(24))] {
            XCTAssertFalse(stored.contains(secret), "a secret in the file or defaults")
        }
        XCTAssertFalse(file.contains("tailcat"), "no Tailcat field in the entries")

        // A new registry on the same storage finds them again, by the entry's id.
        let reread = makeRegistry(backend)
        XCTAssertEqual(reread.tailcatCredentials.address(for: forgotten.id), tc)
        XCTAssertEqual(reread.tailcatCredentials.nodePrivateKey(for: forgotten.id), key)

        reread.forget(id: forgotten.id)
        XCTAssertNil(reread.tailcatCredentials.address(for: forgotten.id))
        XCTAssertFalse(reread.tailcatCredentials.hasNodePrivateKey(for: forgotten.id))
        XCTAssertEqual(Set(backend.itemNames), [TailcatCredentialStore.nodeKeyAccount(kept.id)],
                       "only the other engine's key is left")
        XCTAssertEqual(reread.tailcatCredentials.nodePrivateKey(for: kept.id), keptKey)
    }

    func testIsolatedRegistriesNeverShareSecrets() {
        let a = MacRegistryStorage.isolated(storeURL: macsURL, defaults: defaults)
        let b = MacRegistryStorage.isolated(storeURL: macsURL, defaults: defaults)
        let engine = UUID()
        let key = a.tailcatCredentials.nodePrivateKey(for: engine)
        XCTAssertNotNil(key)
        XCTAssertFalse(b.tailcatCredentials.hasNodePrivateKey(for: engine), "memory of its own, never the keychain")
    }

    /// Reading and writing the secrets, a refused write and links with `tc` leave none of them
    /// in this process's log.
    func testNoSecretReachesTheLog() async throws {
        let failing = TailcatCredentialStore(backend: RefusingBackend())
        let store = TailcatCredentialStore.inMemory()
        let engine = UUID()
        let tc = try TailcatLinkTests.address()
        let key = try XCTUnwrap(store.nodePrivateKey(for: engine))
        store.setAddress(tc, for: engine)
        _ = store.address(for: engine)
        failing.setAddress(tc, for: engine)
        XCTAssertNil(failing.nodePrivateKey(for: engine))
        let fp = "qxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxI"
        _ = try? PairingLink(parsing: "koecode://pair?h=10.0.0.2&fp=\(fp)&t=tok&tc=\(tc)")
        _ = try? PairingLink(parsing: "koecode://pair?fp=\(fp)&tc=\(tc)")
        let registry = makeRegistry(MemoryItems())
        let mac = makeMac("Logged")
        registry.add(mac)
        registry.tailcatCredentials.setAddress(tc, for: mac.id)
        registry.forget(id: mac.id)

        let mark = "Tailcat log test mark \(UUID().uuidString)"
        Logger.pairing.notice("\(mark, privacy: .public)")
        let messages = try await Self.logMessages(until: mark)
        XCTAssertTrue(messages.contains { $0.contains("remote address in the keychain") },
                      "the refused write was logged, without the address")
        let log = messages.joined(separator: "\n")
        for secret in Self.forms(of: key) + [tc, String(tc.dropFirst(2).prefix(24))] {
            XCTAssertFalse(log.contains(secret), "a secret in the log")
        }
    }

    /// The forms a 32-byte key could be written in.
    private static func forms(of key: Data) -> [String] {
        [key.map { String(format: "%02x", $0) }.joined(), key.base64EncodedString(),
         String(decoding: key, as: UTF8.self)].filter { $0.count >= 16 }
    }

    /// This process's messages in the app's subsystem, up to `mark`, read again for a few
    /// seconds since the store can lag behind the writer.
    private static func logMessages(until mark: String) async throws -> [String] {
        let deadline = ContinuousClock.now + .seconds(5)
        var messages: [String] = []
        repeat {
            let store = try OSLogStore(scope: .currentProcessIdentifier)
            let entries = try store.getEntries(at: store.position(date: Date().addingTimeInterval(-600)),
                                               matching: NSPredicate(format: "subsystem == %@",
                                                                     DiagnosticNames.logSubsystem))
            messages = entries.compactMap { $0 as? OSLogEntryLog }.map(\.composedMessage)
            if messages.contains(mark) { return messages }
            try await Task.sleep(for: .milliseconds(200))
        } while ContinuousClock.now < deadline
        XCTFail("the mark never reached the log store")
        return messages
    }
}

/// A keychain that refuses every write, as a locked or misconfigured one does.
private final class RefusingBackend: SecureItemStore {
    func lookup(_ item: String) -> SecureItemLookup { .absent }
    func write(_ data: Data, item: String) -> Bool { false }
    func delete(_ item: String) {}
}
