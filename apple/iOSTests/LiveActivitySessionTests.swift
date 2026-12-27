// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import ActivityKit
import XCTest
@testable import iOS

/// The voice Live Activity across sessions (`LiveActivityManager`): opening another session in voice mode ends the
/// activity and starts the new session's, with its project's own picture, and the island's keyline follows the
/// session's state.
@MainActor
final class LiveActivitySessionTests: XCTestCase {
    /// The KoeCode project's own picture, as the engine serves it: a 512-pixel PNG drawn to its edges.
    private func projectPicture() throws -> Data {
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "koecode-project-picture", withExtension: "png"))
        return try Data(contentsOf: url)
    }

    override func tearDown() async throws {
        for activity in Activity<VoiceActivityAttributes>.activities {
            await activity.end(nil, dismissalPolicy: .immediate)
        }
    }

    /// An activity ended in the background is still current for the system for a while: the new session must ask for
    /// its own instead of being left with none.
    func testAnotherSessionInVoiceModeGetsItsOwnActivityWithItsPicture() async throws {
        try XCTSkipUnless(ActivityAuthorizationInfo().areActivitiesEnabled, "Live Activities are off")
        let project = ProjectSummary(id: UUID(), name: "KoeCode", color: "purple", icon: ProjectIconView.defaultSymbol,
                                     customIconData: try projectPicture())
        let icon = try XCTUnwrap(LiveActivityManager.sessionIcon(of: project))
        let manager = LiveActivityManager()

        manager.startActivity(sessionId: UUID(), sessionName: "Koe")
        manager.endActivity()
        let sessionId = UUID()
        manager.startActivity(sessionId: sessionId, sessionName: "Engine", projectName: project.name, sessionIcon: icon)

        XCTAssertEqual(manager.currentActivity?.attributes.sessionName, "Engine")
        XCTAssertEqual(manager.currentActivity?.attributes.sessionId, sessionId.uuidString)
        XCTAssertEqual(manager.currentActivity?.attributes.sessionIcon, icon)
        // Once the system has ended Koe's, the session's is the only one, and still the manager's.
        try await Task.sleep(for: .seconds(1))
        XCTAssertEqual(manager.currentActivity?.attributes.sessionName, "Engine")
        XCTAssertTrue(manager.isActivityActive)
        XCTAssertEqual(Activity<VoiceActivityAttributes>.activities.map(\.attributes.sessionName), ["Engine"])
    }

    /// The island's keyline is the session's state, the colour of its title's ring: the activity starts with it and
    /// takes each change.
    func testTheActivityCarriesTheSessionsStateColour() async throws {
        try XCTSkipUnless(ActivityAuthorizationInfo().areActivitiesEnabled, "Live Activities are off")
        let manager = LiveActivityManager()
        manager.update(status: .blue)
        manager.startActivity(sessionId: UUID(), sessionName: "Engine")
        let activity = try XCTUnwrap(manager.currentActivity)
        XCTAssertEqual(activity.content.state.status, .blue)

        manager.update(status: .orange)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(activity.content.state.status, .orange)

        // A change of the voice's state keeps the session's.
        manager.update(state: .speaking, micMuted: false)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(activity.content.state.state, .speaking)
        // Two requests of one tool in a row: the buttons answer the one shown now.
        for request in ["r-1", "r-2"] {
            manager.update(state: .permission, message: "Bash", micMuted: false, permissionRequestId: request)
            try await Task.sleep(for: .milliseconds(500))
            XCTAssertEqual(activity.content.state.permissionRequestId, request)
        }
        XCTAssertEqual(activity.content.state.status, .orange)
    }
}
