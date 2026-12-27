// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// «Show the transcript while I speak» (Settings › Conversation › Behaviour): on by default;
// off, no preview of what the user says shows, in the chat or floating.

import XCTest
@testable import KoeCode

@MainActor
final class LiveTranscriptSettingTests: XCTestCase {
    func testLiveTranscriptShowsOnlyWhenTheSettingIsOn() {
        let appState = AppState()

        // On by default: with voice mode on it shows.
        XCTAssertTrue(CloudSettingsService.shared.showLiveTranscript)
        XCTAssertFalse(appState.showsLiveTranscript, "nothing to preview out of voice mode")
        appState.voiceFSMState = .capturing
        XCTAssertTrue(appState.showsLiveTranscript)

        let voiceStates: [VoiceConversationState] = [.listeningReady, .capturing, .transcribing, .waitingForAgent,
                                                     .speaking]
        for state in voiceStates {
            appState.voiceFSMState = state
            // Off: no preview while the user speaks, whatever voice is doing.
            XCTAssertFalse(appState.showsLiveTranscript(settingOn: false), "\(state)")
            // On: always, with voice mode on.
            XCTAssertTrue(appState.showsLiveTranscript(settingOn: true), "\(state)")
        }
        appState.voiceFSMState = .inactive
        XCTAssertFalse(appState.showsLiveTranscript(settingOn: true))
        XCTAssertFalse(appState.showsLiveTranscript(settingOn: false))
    }
}
