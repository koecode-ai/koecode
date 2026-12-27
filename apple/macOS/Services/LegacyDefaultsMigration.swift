// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

enum LegacyDefaultsMigration {

    static let legacyDomain = "ai.koecode.macos"

    static let doneKey = "legacyDefaultsMigrated"

    // A test host or a third-party build must never import the user's data.
    static func runIfNeeded() {
        guard let domain = Bundle.main.bundleIdentifier, domain == "ai.koecode.mac" else { return }
        let defaults = UserDefaults.standard
        guard !defaults.bool(forKey: doneKey) else { return }
        migrate(from: defaults.persistentDomain(forName: legacyDomain), into: defaults, domain: domain)
    }

    /// Copies the old domain's keys the new one does not have yet, once.
    /// `domain` is the new app's own domain: only its keys count as already
    /// there (`object(forKey:)` would also see the global and registered
    /// ones, such as AppleLanguages). Returns the keys copied.
    @discardableResult
    static func migrate(from legacy: [String: Any]?, into defaults: UserDefaults, domain: String) -> [String] {
        guard !defaults.bool(forKey: doneKey) else { return [] }
        defer { defaults.set(true, forKey: doneKey) }
        guard let legacy else { return [] }
        let existing = defaults.persistentDomain(forName: domain) ?? [:]
        var copied: [String] = []
        for (key, value) in legacy.sorted(by: { $0.key < $1.key }) where existing[key] == nil {
            defaults.set(value, forKey: key)
            copied.append(key)
        }
        return copied
    }
}
