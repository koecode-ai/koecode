// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Which alerts of each engine this device has shown, so an alert that comes over the connection
/// and by push, in any order, or again after a reconnection or a restart of the app, makes one
/// notification at most. An alert the user removed from the
/// notification centre stays shown while it is in force: it does not come back.
///
/// The app and the notification service extension are separate processes, so the memory lives in
/// the keychain item they share on iOS (`PushKeychain`, account `shown`) and in the defaults on the
/// Mac. Each call reads it afresh.
///
/// A withdrawn alert leaves the memory, so the engine can publish it again with the same id and it
/// shows again. Its withdrawal is kept for `withdrawnWindow`: a push of it that the relay delivers
/// after the withdrawal (the race between the connection and the push) is stale and shows nothing.
/// Over the connection the order is the engine's, so an alert that comes after its withdrawal is a
/// new publication.
nonisolated final class ShownAlerts: @unchecked Sendable {
    /// How long a withdrawal outweighs a push of the same alert.
    static let withdrawnWindow: TimeInterval = 10 * 60
    /// The most alerts kept per engine; the oldest go first.
    static let limitPerEngine = 500

    private struct Contents: Codable {
        var version = 1
        /// Engine → alert id → when it was shown (seconds since 1970).
        var shown: [String: [String: Double]] = [:]
        /// Engine → alert id → when it was withdrawn.
        var withdrawn: [String: [String: Double]] = [:]
    }

    private let storage: any ShownAlertsStorage
    private let lock = NSLock()

    init(storage: any ShownAlertsStorage) {
        self.storage = storage
    }

    /// Whether `alertID` of `engineID` is to be shown now; when it is, it counts as shown from now on.
    /// `viaPush`: it came by push, which a recent withdrawal outweighs.
    func claim(_ alertID: String, of engineID: String, viaPush: Bool, now: Date = Date()) -> Bool {
        change(now) { contents in
            if viaPush, contents.withdrawn[engineID]?[alertID] != nil { return false }
            contents.withdrawn[engineID]?[alertID] = nil
            guard contents.shown[engineID]?[alertID] == nil else { return false }
            contents.shown[engineID, default: [:]][alertID] = now.timeIntervalSince1970
            return true
        }
    }

    /// Whether `alertID` of `engineID` was shown and is still in force as far as this device knows.
    func isShown(_ alertID: String, of engineID: String) -> Bool {
        lock.withLock { read().shown[engineID]?[alertID] != nil }
    }

    /// `alertIDs` of `engineID` were withdrawn: they leave the memory.
    func withdraw(_ alertIDs: some Sequence<String>, of engineID: String, now: Date = Date()) {
        change(now) { contents in
            for id in alertIDs {
                contents.shown[engineID]?[id] = nil
                contents.withdrawn[engineID, default: [:]][id] = now.timeIntervalSince1970
            }
        }
    }

    /// The engine's set in force: every other alert of `engineID` is withdrawn. Returns those.
    @discardableResult
    func retain(_ inForce: Set<String>, of engineID: String, now: Date = Date()) -> Set<String> {
        change(now) { contents in
            let gone = Set(contents.shown[engineID].map { Array($0.keys) } ?? []).subtracting(inForce)
            for id in gone {
                contents.shown[engineID]?[id] = nil
                contents.withdrawn[engineID, default: [:]][id] = now.timeIntervalSince1970
            }
            return gone
        }
    }

    /// Everything of `engineID`: it was unpaired.
    func forget(_ engineID: String) {
        change(Date()) { contents in
            contents.shown[engineID] = nil
            contents.withdrawn[engineID] = nil
        }
    }

    // MARK: Storage

    private func change<T>(_ now: Date, _ body: (inout Contents) -> T) -> T {
        lock.withLock {
            var contents = read()
            // Pruned first, so an old withdrawal no longer counts.
            prune(&contents, now: now)
            let result = body(&contents)
            prune(&contents, now: now)
            if let data = try? JSONEncoder().encode(contents) { storage.save(data) }
            return result
        }
    }

    private func read() -> Contents {
        guard let data = storage.load(),
              let contents = try? JSONDecoder().decode(Contents.self, from: data),
              contents.version == 1 else { return Contents() }
        return contents
    }

    private func prune(_ contents: inout Contents, now: Date) {
        let oldest = now.timeIntervalSince1970 - Self.withdrawnWindow
        for engine in contents.withdrawn.keys {
            contents.withdrawn[engine] = contents.withdrawn[engine]?.filter { $0.value >= oldest }
            if contents.withdrawn[engine]?.isEmpty == true { contents.withdrawn[engine] = nil }
        }
        for engine in contents.shown.keys {
            guard let shown = contents.shown[engine] else { continue }
            if shown.isEmpty {
                contents.shown[engine] = nil
            } else if shown.count > Self.limitPerEngine {
                let kept = shown.sorted { $0.value > $1.value }.prefix(Self.limitPerEngine)
                contents.shown[engine] = Dictionary(uniqueKeysWithValues: kept.map { ($0.key, $0.value) })
            }
        }
    }
}

/// Where `ShownAlerts` keeps its memory.
nonisolated protocol ShownAlertsStorage: Sendable {
    func load() -> Data?
    func save(_ data: Data)
}

nonisolated extension ShownAlerts {
    /// The memory the app and its notification service extension share: the push keychain group
    /// when the build has one, the defaults otherwise (the Mac, an unsigned build).
    static func shared(keychain: PushKeychain = PushKeychain()) -> ShownAlerts {
        if PushKeychain.bundleGroup != nil {
            return ShownAlerts(storage: KeychainShownAlertsStorage(keychain: keychain))
        }
        return ShownAlerts(storage: DefaultsShownAlertsStorage())
    }
}

nonisolated struct KeychainShownAlertsStorage: ShownAlertsStorage {
    static let account = "shown"
    let keychain: PushKeychain

    func load() -> Data? { keychain.item(Self.account) }
    func save(_ data: Data) { keychain.setItem(data, account: Self.account) }
}

nonisolated struct DefaultsShownAlertsStorage: ShownAlertsStorage, @unchecked Sendable {
    static let key = "koe.alerts.shown"
    var defaults: UserDefaults = .standard

    func load() -> Data? { defaults.data(forKey: Self.key) }
    func save(_ data: Data) { defaults.set(data, forKey: Self.key) }
}

/// The tests' storage.
nonisolated final class InMemoryShownAlertsStorage: ShownAlertsStorage, @unchecked Sendable {
    private let lock = NSLock()
    private var data: Data?

    init() {}

    func load() -> Data? { lock.withLock { data } }
    func save(_ data: Data) { lock.withLock { self.data = data } }
}
