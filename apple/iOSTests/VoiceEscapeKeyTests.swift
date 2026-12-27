// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import GameController
import XCTest
@testable import iOS

/// A hardware keyboard's Escape and the voice conversation: the same rule on
/// the Mac, the iPad and the iPhone.
@MainActor
final class VoiceEscapeKeyTests: XCTestCase {
    private let session = UUID()

    private func action(_ state: VoiceConversationState, background: Bool = false) -> VoiceEscapeKey? {
        VoiceEscapeKey.action(in: state, activeSessionId: session, isBackgroundTurn: { _ in background })
    }

    func testWhatEscapeDoesInEachState() {
        XCTAssertEqual(action(.speaking), .skipReading)
        XCTAssertEqual(action(.capturing), .cancelCapture)
        XCTAssertEqual(action(.awaitingPermission), .denyPermission(sessionId: session))
        XCTAssertEqual(action(.waitingForAgent), .cancelTurn(sessionId: session))
        XCTAssertNil(action(.waitingForAgent, background: true), "the engine's own turn is not the user's to stop")
        for state in VoiceConversationState.allCases
        where ![.speaking, .capturing, .awaitingPermission, .waitingForAgent].contains(state) {
            XCTAssertNil(action(state), "\(state): the view with the keyboard gets Escape")
        }
    }

    func testWhichActionsKeepTheKey() {
        XCTAssertTrue(VoiceEscapeKey.skipReading.keepsKey)
        XCTAssertTrue(VoiceEscapeKey.cancelCapture.keepsKey)
        XCTAssertFalse(VoiceEscapeKey.cancelTurn(sessionId: session).keepsKey, "the terminal sees it too")
        XCTAssertFalse(VoiceEscapeKey.denyPermission(sessionId: session).keepsKey)
        XCTAssertTrue(VoiceEscapeKey.denyPermission(sessionId: session).needsKeyAtAgent,
                      "the denial is the agent reading the key")
        XCTAssertFalse(VoiceEscapeKey.cancelTurn(sessionId: session).needsKeyAtAgent, "cancelled through the engine")
    }

    /// GameController reports every key of the hardware keyboard: Escape going
    /// down reaches the voice, nothing else does.
    func testHardwareKeyboardReportsEscape() {
        let keyboard = HardwareKeyboard(center: NotificationCenter(), isConnected: true)
        var escapes = 0
        keyboard.onEscape = { escapes += 1 }
        keyboard.keyChanged(.escape, pressed: true)
        keyboard.keyChanged(.escape, pressed: false)
        keyboard.keyChanged(.keyA, pressed: true)
        keyboard.keyChanged(.returnOrEnter, pressed: true)
        XCTAssertEqual(escapes, 1)
    }
}
