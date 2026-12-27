// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import iOS

/// The Live Activity with the mic muted (`VoiceActivityAttributes.ContentState.text`): the mute is said apart, before
/// what the voice and the session do, never as «Pausado» in their place.
final class LiveActivityMuteTests: XCTestCase {
    private func words(_ key: VoiceActivityAttributes.ContentState.TextKey) -> String {
        switch key {
        case .state(let state): "<\(state.rawValue)>"
        case .ready: "Listo"
        case .micMutedState(let base): "Micrófono silenciado · \(base)"
        }
    }

    func testUnmutedSaysTheStateAlone() {
        let content = VoiceActivityAttributes.ContentState(state: .listening)
        XCTAssertEqual(content.text(words), "<listening>")
    }

    func testMutedAndIdleSaysTheMuteAndTheSessionReady() {
        let content = VoiceActivityAttributes.ContentState(state: .listening, micMuted: true)
        XCTAssertEqual(content.text(words), "Micrófono silenciado · Listo")
    }

    func testMutedKeepsTheAgentsWorkAndItsTool() {
        XCTAssertEqual(VoiceActivityAttributes.ContentState(state: .waitingForAgent, micMuted: true).text(words),
                       "Micrófono silenciado · <waitingForAgent>")
        XCTAssertEqual(VoiceActivityAttributes.ContentState(state: .waitingForAgent, statusMessage: "Bash", micMuted: true)
                        .text(words), "Micrófono silenciado · Bash")
        XCTAssertEqual(VoiceActivityAttributes.ContentState(state: .speaking, micMuted: true).text(words),
                       "Micrófono silenciado · <speaking>")
    }

    /// An activity an earlier build started, with no `micMuted`, still decodes: not muted.
    func testAnActivityOfAnEarlierBuildDecodesUnmuted() throws {
        let old = #"{"state":"waitingForAgent","statusMessage":"Bash","duration":12,"status":"blue"}"#
        let content = try JSONDecoder().decode(VoiceActivityAttributes.ContentState.self, from: Data(old.utf8))
        XCTAssertEqual(content.state, .waitingForAgent)
        XCTAssertFalse(content.micMuted)
    }
}
