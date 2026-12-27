// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The APNs environment of this build's device token, which the engine passes to the relay: a token
/// sent to the other environment never arrives (`BadDeviceToken`). It is the `aps-environment` the
/// build was signed with, read from its own provisioning profile: `development` for a build Xcode
/// installs, `production` for an ad hoc, TestFlight or App Store one. An App Store build carries no
/// profile, and is production. Reading the profile, not `#if DEBUG`, keeps a Release build installed
/// from Xcode right.
nonisolated enum APNsEnvironment {
    /// This build's environment.
    static let current: ApnsEnvironment = {
        let url = Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision")
        return of(profile: url.flatMap { try? Data(contentsOf: $0) })
    }()

    /// The environment a profile signs with; `production` without a profile, or with one that does not
    /// say (no push entitlement: no token comes then anyway).
    static func of(profile: Data?) -> ApnsEnvironment {
        guard let profile, let plist = plist(in: profile),
              let entitlements = plist["Entitlements"] as? [String: Any],
              let environment = entitlements["aps-environment"] as? String else { return .production }
        return environment == "development" ? .development : .production
    }

    /// The property list inside the profile's CMS envelope, which is not encrypted.
    static func plist(in profile: Data) -> [String: Any]? {
        guard let start = profile.range(of: Data("<?xml".utf8)),
              let end = profile.range(of: Data("</plist>".utf8), in: start.lowerBound..<profile.endIndex) else {
            return nil
        }
        let xml = profile[start.lowerBound..<end.upperBound]
        return (try? PropertyListSerialization.propertyList(from: xml, format: nil)) as? [String: Any]
    }
}
