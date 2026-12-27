// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Testing
@testable import KoeCode

/// The publisher's services (telemetry, updates) stay off unless the build carries a value.
@Suite("Publisher settings from the Info.plist")
struct PublisherConfigTests {

    @Test func aValueIsReadTrimmed() {
        let info: [String: Any] = ["Key": "  2FD5A8AC-0000  "]
        #expect(PublisherConfig.value(forKey: "Key", in: info) == "2FD5A8AC-0000")
    }

    @Test func emptyMissingOrUnexpandedValuesAreOff() {
        #expect(PublisherConfig.value(forKey: "Key", in: ["Key": ""]) == nil)
        #expect(PublisherConfig.value(forKey: "Key", in: ["Key": "   "]) == nil)
        #expect(PublisherConfig.value(forKey: "Key", in: ["Key": "$(KOECODE_TELEMETRYDECK_APP_ID)"]) == nil)
        #expect(PublisherConfig.value(forKey: "Key", in: ["Key": 3]) == nil)
        #expect(PublisherConfig.value(forKey: "Key", in: [:]) == nil)
        #expect(PublisherConfig.value(forKey: "Key", in: nil) == nil)
    }

    /// A property list of the app as the build leaves it, with its settings expanded.
    private func builtPropertyList(_ path: String, services: String) throws -> [String: Any] {
        let app = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: app.appending(path: path), encoding: .utf8)
            .replacingOccurrences(of: "$(KOECODE_APP_SERVICES)", with: services)
            .replacingOccurrences(of: "$(KOECODE_ICLOUD_CONTAINER)", with: "iCloud.org.example.shared")
            // The iOS Info.plist goes through the preprocessor.
            .split(separator: "\n").filter { !$0.hasPrefix("#") }.joined(separator: "\n")
        let list = try PropertyListSerialization.propertyList(from: Data(source.utf8), format: nil)
        return try #require(list as? [String: Any])
    }

    /// Both apps must open the one container they are signed for, or each keeps its settings to itself.
    @Test(arguments: ["macOS", "iOS"])
    func theAppOpensTheContainerOfItsEntitlements(app: String) throws {
        let info = try builtPropertyList("\(app)/Info.plist", services: "YES")
        let entitlements = try builtPropertyList("\(app)/\(app).entitlements", services: "YES")
        let allowed = entitlements["com.apple.developer.icloud-container-identifiers"] as? [String]
        let container = try #require(PublisherConfig.iCloudContainer(in: info))
        #expect(allowed == [container])
        #expect(PublisherConfig.iCloudContainer(in: try builtPropertyList("\(app)/Info.plist", services: "NO")) == nil)
    }
}
