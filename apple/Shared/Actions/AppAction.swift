// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Typed actions the user can perform. Views send AppAction to the ActionDispatcher to modify the
// state.
//
// ARCHITECTURE:
// =============
// UI → AppAction → ActionDispatcher → AppState
//
// Actions are immutable and describe the user's intent, not how to modify the state. The
// ActionDispatcher decides what to do.

import Foundation

/// What the user can do.
public enum AppAction: Equatable, Sendable {

    // MARK: - Voice

    case startVoiceMode

    case stopVoiceMode

    case toggleVoiceMode

    #if os(iOS)
    /// Turns on voice mode and arms recording mode for the whole session (a long press on the voice
    /// button). The recording itself starts with `.startRecordingTake`.
    case startVoiceModeRecording

    /// Starts the take (audio and screen video) with the source chosen in the toolbar.
    case startRecordingTake

    /// Ends the take and leaves the voice conversation on, unlike `.stopVoiceMode`.
    case stopRecordingTake
    #endif

    case toggleMicrophone

    case toggleSpeaker

    /// Stops the current reading.
    case skipTTS

    // MARK: - Permissions

    /// Answers the permission request `requestId`, the one the user saw or heard: nothing when
    /// another one waits by then. `optionId`: the card's option pressed
    /// (`PermissionCard.Button.answer`), sent with the decision of its kind; nil
    /// answers by the decision alone (the voice, the alerts, the watch).
    case respondPermission(sessionId: UUID, requestId: String, granted: Bool, always: Bool, optionId: String? = nil)

    /// Explicit cancellation from the question itself.
    case cancelAskUserQuestion(sessionId: UUID, requestId: String)

    /// Answers the part `questionIndex` of the AskUserQuestion `requestId`; nothing when it no longer waits.
    case answerAskUserQuestion(sessionId: UUID, requestId: String, questionIndex: Int, optionIndex: Int)

    // MARK: - Terminal / Prompts

    case sendPrompt(sessionId: UUID, text: String, isVoice: Bool)

    /// «Reintentar» of a prompt not sent («No enviado»): it goes again with the same
    /// `message_id`, which `session.send` takes once.
    case retryPrompt(sessionId: UUID, messageId: String)

    /// Cancels the agent's current turn.
    case cancelExecution(sessionId: UUID)
}
