// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the user is saying in voice mode, as it is recognized.

import Observation
import SwiftUI

/// The utterance in course, from the recognizer's first partial text until it is sent or
/// dropped. The chat shows it as the user's provisional message (`ProvisionalUserBubble`); where
/// there is no chat, the same bubble floats above the bar. Kept apart from `AppState`, like
/// `AudioLevelState`: only the bubble observes it, so a partial result redraws nothing else.
@MainActor
@Observable
final class LiveTranscript {
    static let shared = LiveTranscript()

    /// The words recognized so far; empty when no utterance is on screen.
    private(set) var text = ""
    /// The user stopped speaking and the recognizer finishes the utterance.
    private(set) var isTranscribing = false

    private init() {}

    /// The recognizer's text for the utterance in course (its final segments and its newest
    /// partial one).
    func update(_ text: String) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if self.text != trimmed { self.text = trimmed }
    }

    /// The voice FSM's state: transcribing while it finishes the utterance.
    func follow(_ state: VoiceConversationState) {
        let transcribing = state == .transcribing
        if isTranscribing != transcribing { isTranscribing = transcribing }
    }

    /// The utterance became the user's prompt: the bubble leaves without a fade, in the same
    /// update that adds the prompt to the chat, so it reads as the same bubble turning solid.
    func sent() {
        guard !text.isEmpty else { return }
        var transaction = Transaction()
        transaction.disablesAnimations = true
        withTransaction(transaction) { text = "" }
    }

    /// The utterance is not sent (noise, a voice command, a cancel, voice mode ending): the
    /// bubble fades out.
    func dropped() {
        guard !text.isEmpty else { return }
        withAnimation(.easeOut(duration: 0.25)) { text = "" }
    }
}
