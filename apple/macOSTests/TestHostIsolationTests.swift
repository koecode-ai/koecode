// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Testing

/// The guard of the tests that write to the standard defaults.
@Suite("Test host isolation")
struct TestHostIsolationTests {
    @Test func theAppsOwnBundleIdIsRefused() {
        #expect(!TestHostIsolation.isIsolated(bundleIdentifier: "ai.koecode.macos"))
        #expect(!TestHostIsolation.isIsolated(bundleIdentifier: nil))
        #expect(!TestHostIsolation.isIsolated(bundleIdentifier: "ai.koecode.macos.testhost.other"))
        #expect(!TestHostIsolation.isIsolated(bundleIdentifier: "ai.koecode.macostesthost"))
    }

    @Test func theTestHostBuildIsAccepted() throws {
        #expect(TestHostIsolation.isIsolated(bundleIdentifier: "ai.koecode.macos.testhost"))
        try TestHostIsolation.require(bundleIdentifier: "ai.koecode.macos.testhost")
    }

    @Test func theRefusalSaysWhyAndHowToRunIt() {
        do {
            try TestHostIsolation.require(bundleIdentifier: "ai.koecode.macos")
            Issue.record("the app's own bundle id was accepted")
        } catch {
            let message = error.localizedDescription
            #expect(message.contains("ai.koecode.macos"))
            #expect(message.contains("scripts/run-mac-tests.sh"))
        }
    }

    /// The tests run by scripts/run-mac-tests.sh, as every other guarded test.
    @Test func thisRunIsOnTheIsolatedHost() throws {
        try TestHostIsolation.require()
    }
}
