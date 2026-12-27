// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import UserNotifications
import XCTest
@testable import KoeCode

/// What is left of the app's own notifications: the device's sound, the test
/// notification, and the old notifications that go once. Which alerts show is the engine's
/// decision; `EngineAlertPresenterTests` checks how the app shows and withdraws them.
final class AgentNotificationsTests: XCTestCase {

    private let sessionId = UUID()

    // MARK: Preferences

    func testSoundDefaultsAndExistingChoice() {
        let defaults = UserDefaults(suiteName: "AgentNotificationsTests.\(UUID().uuidString)")!
        XCTAssertEqual(NotificationPreferences.sound(defaults), .chime)

        XCTAssertEqual(NotificationPreferences.sound(defaults, informational: true), .soft)
        defaults.set(NotificationSoundChoice.standard.rawValue, forKey: NotificationPreferences.soundKey)
        XCTAssertEqual(NotificationPreferences.sound(defaults), .standard)
        XCTAssertEqual(NotificationPreferences.sound(defaults, informational: true), .soft)
    }

    func testExtensionResolvesBothChoicesIncludingSilence() throws {
        let data = try JSONEncoder().encode(["silent", "koecode-soft.wav"])
        XCTAssertNil(SharedAlertSounds.resolve(data, informational: false))
        XCTAssertEqual(SharedAlertSounds.resolve(data, informational: true),
                       UNNotificationSound(named: UNNotificationSoundName("koecode-soft.wav")))
    }

    // MARK: The pending request in the snapshot

    private static let engineId = UUID().uuidString.lowercased()
    private static let text = TextType(code: "not_a_known_code_for_tests", text: "Allow Bash: ls")
    private static let fixtureQuestion = Question(questions: [
        QuestionItem(question: "Which test fixture?", header: "Fixture",
                     options: [QuestionOption(label: "staging"), QuestionOption(label: "production")]),
    ], currentIndex: 0, answers: [])

    private static func question(route: QuestionRoute?, routedAt: Int64? = 1_000, note: String? = nil) -> PendingPermission {
        PendingPermission(requestID: "r-q1", toolUseID: "q1", tool: "AskUserQuestion", message: text, allowAlways: false,
                          question: fixtureQuestion, route: route, routedAt: routedAt,
                          koeNote: note)
    }

    private static func session(rev: Int64, pending: PendingPermission? = nil) -> KoeWire.Session {
        KoeWire.Session(id: engineId, rev: rev, name: "orbit docs", kind: .agent, path: "~/p", fullPath: "/tmp/p",
                          sortOrder: 0, isOrchestrator: false, agentSessionID: "agent-1", status: .running,
                          activity: pending == nil ? .working : .waitingPermission,
                          activeSubagentIDs: [], pendingPermission: pending, holdingPeerMessage: false)
    }

    /// The snapshot keeps the route and the note for the card, and drops them
    /// with the request.
    func testTheSnapshotKeepsTheRouteAndTheNote() {
        var snapshot = SessionSnapshot(id: sessionId)
        snapshot.applyTurnState(engine: Self.session(rev: 1, pending: Self.question(route: .koe, note: "Staging.")))
        XCTAssertTrue(snapshot.pendingRequestRouting.isHeldForKoe)
        XCTAssertEqual(snapshot.pendingPermissionRequestId, "r-q1")
        XCTAssertEqual(snapshot.pendingRequestRouting.note, "Staging.")
        snapshot.applyTurnState(engine: Self.session(rev: 2, pending: Self.question(route: .user, routedAt: 2_000)))
        XCTAssertFalse(snapshot.pendingRequestRouting.isHeldForKoe)
        XCTAssertEqual(snapshot.pendingRequestRouting.routedAt, 2_000)
        snapshot.applyTurnState(engine: Self.session(rev: 3))
        XCTAssertEqual(snapshot.pendingRequestRouting, PendingRequestRouting())
    }

    // MARK: Sounds

    func testATonesFileIsAPlayableWave() {
        let data = NotificationSoundChoice.wav(notes: NotificationSoundChoice.chime.notes)
        XCTAssertEqual(String(decoding: data.prefix(4), as: UTF8.self), "RIFF")
        XCTAssertEqual(String(decoding: data[8..<12], as: UTF8.self), "WAVE")
        // 0.44 s at 22 050 Hz, 16-bit mono, plus the 44-byte header.
        XCTAssertEqual(data.count, 44 + (Int(22_050 * 0.14) + Int(22_050 * 0.30)) * 2)
        XCTAssertNil(NotificationSoundChoice.standard.fileName)
        XCTAssertEqual(NotificationSoundChoice.ping.fileName, "koecode-ping.wav")
    }
}
