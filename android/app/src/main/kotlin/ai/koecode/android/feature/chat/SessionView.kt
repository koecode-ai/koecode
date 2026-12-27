// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.koewire.SessionView as KoeWireSessionView

/**
 * What a chat page shows: the session's conversation or its agent's terminal.
 *
 * Which one is the engine's word ([ai.koecode.state.EngineState.showsAgentTerminal]): the terminal of the sessions
 * whose terminal is this device's, the chat of the others. What this device opens sessions in ([own]) only tells the
 * engine which view to use unless this device has already chosen one for this session.
 */
enum class SessionView {
    Chat,
    Terminal,
    ;

    /** The engine's value. */
    val wire: KoeWireSessionView get() = if (this == Terminal) KoeWireSessionView.Terminal else KoeWireSessionView.Chat

    companion object {
        /**
         * What this device opens sessions in when the user saved nothing: the terminal on a tablet, the chat on a
         * phone, whatever the window's size or orientation now (as `hello.client.is_tablet`).
         */
        fun own(isTablet: Boolean): SessionView = if (isTablet) Terminal else Chat
    }
}
