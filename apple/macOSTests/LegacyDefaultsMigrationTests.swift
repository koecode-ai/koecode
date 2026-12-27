// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Testing
import Foundation
@testable import KoeCode

@Suite("Preferences of the 2.1 Mac app")
struct LegacyDefaultsMigrationTests {

    private func withSuite(_ body: (UserDefaults, String) throws -> Void) throws {
        let name = "ai.koecode.tests.migration.\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        try body(defaults, name)
    }

    @Test func copiesTheOldPreferencesOnce() throws {
        try withSuite { defaults, name in
            let legacy: [String: Any] = ["savedProjects": Data([1, 2]), "hasCompletedOnboarding": true]
            let copied = LegacyDefaultsMigration.migrate(from: legacy, into: defaults, domain: name)
            #expect(copied == ["hasCompletedOnboarding", "savedProjects"])
            #expect(defaults.data(forKey: "savedProjects") == Data([1, 2]))
            #expect(defaults.bool(forKey: "hasCompletedOnboarding"))

            // A later launch does not copy again, even if the 2.1 app changed.
            let again = LegacyDefaultsMigration.migrate(from: ["appTheme": "light"], into: defaults, domain: name)
            #expect(again.isEmpty)
            #expect(defaults.object(forKey: "appTheme") == nil)
        }
    }

    @Test func keepsWhatTheNewAppAlreadyHas() throws {
        try withSuite { defaults, name in
            defaults.set("dark", forKey: "appTheme")
            let copied = LegacyDefaultsMigration.migrate(
                from: ["appTheme": "light", "restoreSessions": false],
                into: defaults,
                domain: name
            )
            #expect(copied == ["restoreSessions"])
            #expect(defaults.string(forKey: "appTheme") == "dark")
        }
    }

    @Test func withoutAnOldAppThereIsNothingToCopy() throws {
        try withSuite { defaults, name in
            #expect(LegacyDefaultsMigration.migrate(from: nil, into: defaults, domain: name).isEmpty)
            #expect(defaults.bool(forKey: LegacyDefaultsMigration.doneKey))
        }
    }
}
