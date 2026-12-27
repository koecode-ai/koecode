// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The guard of the tests that write to `UserDefaults.standard` (the app's store keys, the
/// cut-over's keys, the voices), to the keychain or to App Support.
///
/// The pbxproj's test host is the app itself, `ai.koecode.mac`: hosted by it, the standard
/// domain is the user's own, with their projects and sessions. Only `scripts/run-mac-tests.sh`
/// (and the oracles, which run it) builds the host as `….testhost`, with a domain of its own.
/// A test that saves those keys and puts them back in its teardown still loses the user's
/// data if the run is cut short, so it refuses to start on any other host.
enum TestHostIsolation {
    static let requiredSuffix = ".testhost"

    struct NotIsolated: Error, LocalizedError, CustomStringConvertible {
        let bundleIdentifier: String?

        var description: String {
            "the test host runs as \(bundleIdentifier ?? "(no bundle id)"), not as a `…\(TestHostIsolation.requiredSuffix)` "
                + "build: this test writes to the standard defaults, the keychain or App Support, which would be "
                + "the user's real data. Run it with scripts/run-mac-tests.sh."
        }

        var errorDescription: String? { description }
    }

    /// Whether a host with this bundle id has a defaults domain of its own.
    static func isIsolated(bundleIdentifier: String?) -> Bool {
        bundleIdentifier?.hasSuffix(requiredSuffix) ?? false
    }

    /// Throws before the test writes anything when the host is not the isolated one: a
    /// throwing XCTest `setUp` or Swift Testing suite `init` fails each of its tests with the
    /// reason.
    static func require(bundleIdentifier: String? = Bundle.main.bundleIdentifier) throws {
        guard isIsolated(bundleIdentifier: bundleIdentifier) else {
            throw NotIsolated(bundleIdentifier: bundleIdentifier)
        }
    }
}
