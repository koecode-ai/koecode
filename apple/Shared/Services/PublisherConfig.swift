// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Services tied to whoever publishes the build: their TelemetryDeck app, update feed and iCloud container. The
/// values come from `Config/Local.xcconfig` through the app's Info.plist; a build without them (any fork, a fresh checkout) runs with those services off.
nonisolated enum PublisherConfig {
    static let telemetryDeckAppIDKey = "KoeCodeTelemetryDeckAppID"
    static let sparkleFeedURLKey = "SUFeedURL"

    static var telemetryDeckAppID: String? { value(forKey: telemetryDeckAppIDKey) }
    static var hasUpdateFeed: Bool { value(forKey: sparkleFeedURLKey) != nil }

    /// The CloudKit container both apps are signed for. Nil in a build without the app services, whose
    /// signature has no CloudKit entitlement: even constructing a container there can end the process.
    static func iCloudContainer(in info: [String: Any]? = Bundle.main.infoDictionary) -> String? {
        guard value(forKey: "KoeCodeAppServices", in: info) == "YES" else { return nil }
        return value(forKey: "KoeCodeICloudContainer", in: info)
    }

    static func value(forKey key: String, in info: [String: Any]? = Bundle.main.infoDictionary) -> String? {
        guard let raw = info?[key] as? String else { return nil }
        let value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        // An unexpanded `$(…)` means the build setting never reached the plist.
        guard !value.isEmpty, !value.contains("$(") else { return nil }
        return value
    }
}
