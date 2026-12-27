// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppIntents
import XCTest
@testable import iOS

/// These tests check the intents' declared policies. WidgetKit still requires
/// authentication for Live Activity buttons on a locked iPhone.
@MainActor
final class LiveActivityLockScreenTests: XCTestCase {
    /// The rule, one row per App Intent of the app: all of them are the Live Activity's buttons.
    private static let rule: [String: IntentAuthenticationPolicy] = [
        "ToggleMicrophoneIntent": .alwaysAllowed,
        "SkipTTSIntent": .alwaysAllowed,
        "CancelExecutionIntent": .alwaysAllowed,
        "DenyPermissionIntent": .alwaysAllowed,
        "AllowPermissionIntent": .alwaysAllowed,
    ]

    /// What each intent declares.
    func testEachIntentDeclaresTheRulesPolicy() {
        let declared: [String: IntentAuthenticationPolicy] = [
            String(describing: ToggleMicrophoneIntent.self): ToggleMicrophoneIntent.authenticationPolicy,
            String(describing: SkipTTSIntent.self): SkipTTSIntent.authenticationPolicy,
            String(describing: CancelExecutionIntent.self): CancelExecutionIntent.authenticationPolicy,
            String(describing: DenyPermissionIntent.self): DenyPermissionIntent.authenticationPolicy,
            String(describing: AllowPermissionIntent.self): AllowPermissionIntent.authenticationPolicy,
        ]
        XCTAssertEqual(declared, Self.rule)
    }

    /// What the system reads before it runs a button's intent: the App Intents metadata the build extracts, in the app
    /// and in the widget extension. The rule covers every App Intent there, not only the Live Activity's: any of them
    /// may run from the Lock Screen, so a new one has to take its place in the table. The metadata codes are
    /// 0 for alwaysAllowed and 1 for requiresAuthentication.
    func testTheBuildsMetadataCarriesTheRule() throws {
        let codes: [IntentAuthenticationPolicy: Int] = [.alwaysAllowed: 0, .requiresAuthentication: 1]
        let widget = try XCTUnwrap(Bundle.main.builtInPlugInsURL)
            .appendingPathComponent("VoiceActivityWidgetExtension.appex")
        for bundle in [Bundle.main.bundleURL, widget] {
            let name = bundle.lastPathComponent
            let actions = try Self.actions(in: bundle)
            XCTAssertEqual(Set(actions.keys), Set(Self.rule.keys), "the App Intents in \(name)'s metadata")
            for (intent, action) in actions {
                XCTAssertEqual(action.isAuthPolExplicit, true, "\(intent) in \(name) declares no policy of its own")
                let expected = try XCTUnwrap(Self.rule[intent].flatMap { codes[$0] }, "\(intent) is not in the rule")
                XCTAssertEqual(action.authenticationPolicy, expected, "\(intent) in \(name)")
            }
        }
    }

    /// An intent as `extract.actionsdata` describes it: the policy is an integer of the system's own.
    private struct Action: Decodable {
        let authenticationPolicy: Int
        let isAuthPolExplicit: Bool?
    }

    private struct Metadata: Decodable {
        let actions: [String: Action]
    }

    private static func actions(in bundle: URL) throws -> [String: Action] {
        let url = bundle.appendingPathComponent("Metadata.appintents/extract.actionsdata")
        let data: Data
        do {
            data = try Data(contentsOf: url)
        } catch {
            XCTFail("no App Intents metadata in \(bundle.lastPathComponent): \(error)")
            throw error
        }
        return try JSONDecoder().decode(Metadata.self, from: data).actions
    }
}
