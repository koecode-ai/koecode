// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionStatus
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.runningFold
import kotlinx.coroutines.flow.stateIn

/** Why a session's row has the bell; with both, [Waiting]. */
enum class SessionBell {
    /** The session is itself stopped waiting for the user. */
    Waiting,

    /** Its agent finished and the user has not opened it since. */
    Finished,
}

/**
 * The bell of session [ref], or null: the one rule of the list, from which a project takes its own. What Koe asks and a
 * stopped plan are in «Lo que te espera» alone, also when they name a session. [finished]: [UnseenFinishes.refs].
 */
fun ClientState.bell(ref: SessionRef, finished: Set<SessionRef>): SessionBell? {
    val engine = engine(ref.engineId)?.takeIf { it.isConnected }
    val waits = engine?.state?.alerts?.waiting.orEmpty().any { it.sessionId == ref.sessionId && it.reason in STOPPED }
    return when {
        waits -> SessionBell.Waiting
        ref in finished -> SessionBell.Finished
        else -> null
    }
}

/** The reasons of an engine's alert that are a session's own wait. */
private val STOPPED = setOf(AlertReason.Permission, AlertReason.Question, AlertReason.Blocked)

/**
 * The sessions whose agent finished while the user was not looking at them, until they are opened. The engine has no
 * such state, so each app keeps its own from the change it sees; it starts empty. [seen] is the session on screen.
 */
class UnseenFinishes(client: StateFlow<ClientState>, seen: StateFlow<SessionRef?>, scope: CoroutineScope) {
    private data class Step(val state: ClientState, val finished: Set<SessionRef>)

    val refs: StateFlow<Set<SessionRef>> = combine(client, seen, ::Pair)
        .runningFold(Step(ClientState(), emptySet())) { last, (state, shown) -> Step(state, finished(last, state, shown)) }
        .map { it.finished }
        .stateIn(scope, SharingStarted.Eagerly, emptySet())

    private fun finished(last: Step, state: ClientState, shown: SessionRef?): Set<SessionRef> = buildSet {
        for (engine in state.engines) {
            val before = last.state.engine(engine.engineId)?.state?.sessions
            for (session in engine.state.sessions.values) {
                val ref = SessionRef(engine.engineId, session.id)
                val ended = before?.get(session.id)?.isBusy == true && !session.isBusy
                if (ref != shown && (ended || ref in last.finished)) add(ref)
            }
        }
    }
}

/** The agent does something or waits for an answer: what ends when it finishes (the iPhone's `EngineSessionTranslator`). */
private val Session.isBusy: Boolean
    get() = status == SessionStatus.Running && activity != SessionActivity.Idle
