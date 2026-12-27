// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The APNs environment comes from the build's own provisioning profile.
final class APNsEnvironmentTests: XCTestCase {
    /// A profile as Apple writes it: a CMS envelope (bytes before and after) around the plist.
    private func profile(_ environment: String?) -> Data {
        let entitlement = environment.map { "<key>aps-environment</key><string>\($0)</string>" } ?? ""
        let plist = """
        <?xml version="1.0" encoding="UTF-8"?>
        <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
        <plist version="1.0"><dict><key>Name</key><string>KoeCode</string>
        <key>Entitlements</key><dict>\(entitlement)<key>application-identifier</key><string>T.ai.koecode.ios</string></dict>
        </dict></plist>
        """
        return Data([0x30, 0x82, 0x0b, 0x00, 0x06, 0x09]) + Data(plist.utf8) + Data([0xa0, 0x82, 0x00])
    }

    func testTheProfileSays() {
        XCTAssertEqual(APNsEnvironment.of(profile: profile("development")), .development)
        XCTAssertEqual(APNsEnvironment.of(profile: profile("production")), .production)
    }

    func testNoProfileOrNoEntitlementIsProduction() {
        XCTAssertEqual(APNsEnvironment.of(profile: nil), .production)
        XCTAssertEqual(APNsEnvironment.of(profile: profile(nil)), .production)
        XCTAssertEqual(APNsEnvironment.of(profile: Data("garbage".utf8)), .production)
    }
}
