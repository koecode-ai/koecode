// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The chat bar where the iPhone shows no chat: the agent's terminal and the overlay view.

import SwiftUI

extension EnvironmentValues {
    /// What the chat bar does on this device, for the bars mounted below the session's page
    /// (the iPhone sets it on each page: starting voice also starts its Live Activity).
    @Entry var chatBarActions = ChatBarActions(send: { _ in false }, toggleVoice: {}, startVoiceRecording: {},
                                               dispatch: { _ in })
}

/// The bar without a field (`ChatBar.Content.voiceOnly`): the voice button, and in voice mode
/// the voice row. What is said floats just above it, as there is no chat to write it in.
struct VoiceOnlyChatBar: View {
    @Environment(AppState.self) private var appState
    @Environment(HostConnection.self) private var host
    @Environment(iOSServices.self) private var services
    @Environment(\.chatBarActions) private var chatBarActions

    var body: some View {
        let session = appState.activeSessionId.map { appState.observedSession(for: $0) }
        ChatBar(content: .voiceOnly, appState: appState, session: session, drafts: services.chatDrafts,
                isConnected: host.presentation.liveState.isConnected, actions: chatBarActions)
            .floatingLiveTranscript(appState.showsLiveTranscript)
    }
}
