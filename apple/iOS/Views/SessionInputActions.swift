// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Voice and text input of the active session, shared by the iPhone and iPad root views.

import SwiftUI

@MainActor
struct SessionInputActions {
    let host: HostConnection
    let appState: AppState
    let actionDispatcher: ActionDispatcher
    /// Opens the usage view: «/usage» typed in the chat opens it instead of reaching the agent
    /// (ChatComposerRules.opensUsageView).
    var showUsage: () -> Void = {}

    func toggleVoiceMode() {
        if appState.isVoiceModeActive {
            deactivateVoiceMode()
        } else {
            startVoiceMode()
        }
    }

    func startVoiceMode(recordingTake: Bool = false) {
        actionDispatcher.dispatch(recordingTake ? .startVoiceModeRecording : .startVoiceMode)
    }

    /// Only dispatches: the cleanup runs on the voice FSM state change, which
    /// also covers a stop coming from another device (voice handoff).
    func deactivateVoiceMode() {
        actionDispatcher.dispatch(.stopVoiceMode)
    }

    /// What the chat bar does on this device (`ChatBar`).
    var chatBarActions: ChatBarActions {
        ChatBarActions(
            send: sendText,
            toggleVoice: toggleVoiceMode,
            startVoiceRecording: { startVoiceMode(recordingTake: true) },
            dispatch: { actionDispatcher.dispatch($0) }
        )
    }

    /// Sends the typed text; false keeps it in the field (no session to take it). Without the
    /// engine the prompt waits in the outbox, shown «En cola» (`HostSessionFeed`).
    func sendText(_ text: String) -> Bool {
        if ChatComposerRules.opensUsageView(text) {
            // Claude Code's usage panel lives in its terminal, where the chat cannot show or
            // close it: the app's own view shows what the engine knows instead.
            showUsage()
            return true
        }
        guard let prompt = ChatComposerRules.sendableText(text), appState.activeSessionId != nil else { return false }
        return host.sendPrompt(prompt, isVoice: false) != nil
    }
}
