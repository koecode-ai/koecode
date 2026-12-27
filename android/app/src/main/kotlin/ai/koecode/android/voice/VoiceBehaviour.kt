// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.settings.VoicePreferences
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.isProcessing

/**
 * The voice behaviours the user can switch off in Settings › Conversation (the iPhone's
 * `SharedConversationSettingsView`), as voice mode reads them at each use. The defaults are the iPhone's.
 */
data class VoiceBehaviour(
    /** Turning voice on asks the other devices for it, and another device taking it turns it off here. */
    val handoff: Boolean = true,
    /** Back in a session with voice on, its last reply not heard yet is read aloud. */
    val readOnEnter: Boolean = true,
    /** A tone when another session ends its turn while voice is on. */
    val sessionDoneTone: Boolean = true,
) {
    companion object {
        fun of(preferences: VoicePreferences): VoiceBehaviour = VoiceBehaviour(
            handoff = preferences.handoff,
            readOnEnter = preferences.readOnEnter,
            sessionDoneTone = preferences.sessionDoneTone,
        )

        /**
         * The sessions that ended a turn between [before] and [after] (busy before, not busy now, still there),
         * except [active]: those whose end sounds the «another session finished» tone (the iPhone's
         * `playBackgroundSessionReadyToneIfEnabled`).
         */
        fun finishedTurns(before: ClientState, after: ClientState, active: SessionRef?): List<SessionRef> =
            after.engines.flatMap { engine ->
                val previous = before.engine(engine.engineId)?.state?.sessions ?: return@flatMap emptyList()
                engine.state.sessions.values
                    .filter { session -> previous[session.id]?.isProcessing == true && !session.isProcessing }
                    .map { SessionRef(engine.engineId, it.id) }
                    .filter { it != active }
            }
    }
}
