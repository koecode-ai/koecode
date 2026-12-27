// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Protocol for the voice FSM's delegate.
// The adapter implements this protocol to run the side effects.

import Foundation

/// Receives the FSM's state changes and runs its side effects.
@MainActor
public protocol VoiceConversationDelegate: AnyObject {

    // MARK: - State Changes

    /// The FSM processed an event. Called before that transition's effects run, and also when
    /// `oldState` and `newState` are the same.
    func voiceController(
        _ controller: VoiceConversationController,
        didTransitionFrom oldState: VoiceConversationState,
        to newState: VoiceConversationState,
        on event: VoiceConversationEvent
    )

    func voiceController(
        _ controller: VoiceConversationController,
        didEncounterError error: String
    )

    // MARK: - Side Effect Execution

    func voiceController(
        _ controller: VoiceConversationController,
        execute effect: VoiceSideEffect
    )

    /// Runs several side effects, in order.
    func voiceController(
        _ controller: VoiceConversationController,
        executeEffects effects: [VoiceSideEffect]
    )
}

// MARK: - Default Implementations

extension VoiceConversationDelegate {
    /// Runs the effects one by one.
    public func voiceController(
        _ controller: VoiceConversationController,
        executeEffects effects: [VoiceSideEffect]
    ) {
        for effect in effects {
            voiceController(controller, execute: effect)
        }
    }
}
