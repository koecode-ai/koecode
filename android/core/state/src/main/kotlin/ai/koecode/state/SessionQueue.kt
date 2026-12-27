// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionQueueParams
import ai.koecode.koewire.SessionQueueResult

/**
 * The messages waiting for one session: read with `session.queue` when its chat shows it, then kept by
 * `session.queue_changed`, which carries the whole queue again after each change. Held like any list a screen
 * loaded ([EngineState.heldLists]), so it is read again after a reconnection. The store reads it
 * under its lock, so an event that came while the read was on its way is applied after it and wins.
 */
data class SessionQueueRef(val sessionId: String) : HeldList<SessionQueueParams, SessionQueueResult> {
    override val method get() = RpcMethods.SessionQueue
    override val params get() = SessionQueueParams(sessionId = sessionId)

    override fun applyTo(state: EngineState, result: SessionQueueResult, asOfSeq: Long) = state.withQueue(sessionId, result.entries)
}
