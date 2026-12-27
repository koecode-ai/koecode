// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The text field below the Mac's chat, against the harness's engine and the fake claude.
@MainActor
extension EngineScenarios {
    /// What the field sends is its text trimmed at the ends by `ChatComposerRules`, with the
    /// line breaks Shift-Return put inside: one `session.send` without voice, through the same
    /// path as `MacOSServices.sendTypedPrompt`, shown once with its message id.
    func testTheChatFieldSendsItsTextWithItsLineBreaks() async throws {
        let rig = try await sessionRig()
        _ = try await rig.open()

        let typed = "\n  revisa esto\ny esto también  \n"
        let text = try XCTUnwrap(ChatComposerRules.sendableText(typed))
        XCTAssertEqual(text, "revisa esto\ny esto también")
        XCTAssertNil(ChatComposerRules.sendableText("  \n\t"), "a blank field sends nothing")

        let messageId = rig.sendPrompt(text, isVoice: false)
        let send = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 1)[0]
        XCTAssertEqual(send.params["session_id"], .string(rig.engineId))
        XCTAssertEqual(send.params["text"], .string(text))
        XCTAssertEqual(send.params["message_id"], .string(messageId.lowercased()))
        XCTAssertNil(send.params["voice"], "a typed prompt carries no voice")
        try await waitUntil(15, "the agent's reply") {
            rig.messages(.assistant).contains { $0.text.hasPrefix("Received: revisa esto") }
        }
        XCTAssertEqual(rig.messages(.user).filter { $0.text == text }.count, 1, "the prompt shows once")
        try await rig.waitForIdle()
    }
}
