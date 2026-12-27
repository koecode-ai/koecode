// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest

/// An engine can run on a Mac, a PC or a server, so the texts that iPhone, iPad and
/// Apple Watch show call it «engine», never «Mac». Only texts about the Mac as a
/// device or as an app keep the word.
final class EngineWordingTests: XCTestCase {
    private let app = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()

    /// Keys whose text is about the Mac itself.
    private let aboutTheMac: Set<String> = [
        "cut_over_step_identity", "cut_over_update_devices_message",
        "whats_new_platform_mac",
        "account_platform_macos",
        // The engine's list of devices names each client by its app («Mac app»), and the desktop app's Koe
        // settings send a change the engine refuses from there to the Mac app or a linked phone.
        "devices_client_mac", "koe_settings_read_only_reason",
        // A phone that reached the account's limit of apps is sent to a Mac or a computer, where apps are freed.
        "account_failure_limit",
    ]

    /// The Mac app's table of `language`, as the build generated it from ../assets/texts.
    private func strings(_ language: String) throws -> [String: String] {
        let path = try XCTUnwrap(Bundle.main.path(forResource: "Localizable", ofType: "strings", inDirectory: nil,
                                                  forLocalization: language), "no \(language) table in the app bundle")
        let dict = try XCTUnwrap(NSDictionary(contentsOfFile: path) as? [String: String], path)
        XCTAssertFalse(dict.isEmpty, path)
        return dict
    }

    /// The keys of the Mac alone, which never reach the iPhone, iPad or watch: those of the generated
    /// macOS/Generated/L10n+Mac.swift.
    private func macOnlyKeys() throws -> Set<String> {
        let source = try String(contentsOf: app.appendingPathComponent("macOS/Generated/L10n+Mac.swift"), encoding: .utf8)
        let keys = source.matches(of: /String\(localized: "(\w+)"\)/).map { String($0.output.1) }
        XCTAssertFalse(keys.isEmpty)
        return Set(keys)
    }

    /// The Mac's table holds every text the phones and the watch show, besides its own.
    func testTextsShownOnIOSAndWatchCallTheMachineTheEngine() throws {
        let macOnly = try macOnlyKeys()
        for language in ["en", "es"] {
            let offenders = try strings(language)
                .filter { $0.value.contains("Mac") && !aboutTheMac.contains($0.key) && !macOnly.contains($0.key) }
                .keys.sorted()
            XCTAssertEqual(offenders, [], language)
        }
    }

    func testTheEngineFallbackNameIsNotMac() throws {
        XCTAssertEqual(try strings("en")["engine_fallback_name"], "Engine")
        XCTAssertEqual(try strings("es")["engine_fallback_name"], "Motor")
    }

    func testThePermissionCardDeniesWithTheGlossaryWord() throws {
        let en = try strings("en")
        let es = try strings("es")
        XCTAssertEqual(en["deny"], "Deny")
        XCTAssertEqual(es["deny"], "Rechazar")
        XCTAssertEqual([en["allow"], en["always"]], ["Allow", "Always"])
        XCTAssertEqual([es["allow"], es["always"]], ["Permitir", "Siempre"])

        // The card's model names its buttons (`PermissionCard.title(of:)`); the rejection is «deny».
        let card = try String(contentsOf: app.appendingPathComponent("Shared/Models/PermissionCard.swift"), encoding: .utf8)
        XCTAssertTrue(card.contains("L10n.deny"))
        XCTAssertFalse(card.contains("L10n.cancel"), "«Cancel» reads as cancelling the task")
    }
}
