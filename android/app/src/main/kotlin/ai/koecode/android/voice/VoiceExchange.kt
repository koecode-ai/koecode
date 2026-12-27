// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.isKoe
import ai.koecode.voice.fsm.VoiceState
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.withContext

/**
 * `session.voice_exchange`: while the user talks with Koe by voice
 * here, the engine holds Koe's notices, so a wake neither opens a turn over the user's voice nor starts an answer
 * over the one being read (the Mac and iPhone's `VoiceExchangeReporter`, the same rule).
 *
 * The exchange is with the session this flow names (null: with none, [voiceExchangeSession]). That one gets
 * `active: true`, again every [renewalMs] (the engine forgets an exchange after two minutes without one), and
 * `active: false` when it ends or the exchange moves to another session. The reports go one at a time and in
 * order: a renewal still running ends before the `false` goes. One that cannot go (no connection) is lost; the renewal sends it again.
 */
suspend fun Flow<SessionRef?>.reportVoiceExchange(
    renewalMs: Long = VOICE_EXCHANGE_RENEWAL_MS,
    send: suspend (ref: SessionRef, active: Boolean) -> Unit,
) {
    var reported: SessionRef? = null
    distinctUntilChanged().collectLatest { ref ->
        val ended = reported
        reported = ref
        if (ended != null) withContext(NonCancellable) { send(ended, false) }
        while (ref != null) {
            send(ref, true)
            delay(renewalMs)
        }
    }
}

/** The client repeats an exchange every minute; the engine forgets it after two without one. */
const val VOICE_EXCHANGE_RENEWAL_MS = 60_000L

/**
 * The session the voice exchange is with: [session], the voice's, when the voice machine is busy
 * ([VoiceState.isBusy]) and it is Koe on a connection whose sessions are loaded. Once a connection drops, its
 * engine forgets the exchange; the next one has it again as soon as its sessions arrive.
 */
fun voiceExchangeSession(state: VoiceState, session: SessionRef?, client: ClientState): SessionRef? {
    if (session == null || !state.isBusy) return null
    val engine = client.engine(session.engineId)?.state ?: return null
    return session.takeIf { engine.sessionsCurrent && engine.sessions[session.sessionId]?.isKoe == true }
}
