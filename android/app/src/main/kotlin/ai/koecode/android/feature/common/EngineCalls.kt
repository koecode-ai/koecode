// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.RpcMethod
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientDispatcher
import ai.koecode.state.ClientState
import ai.koecode.state.ClientStore
import ai.koecode.state.HeldList
import ai.koecode.state.EngineAction
import ai.koecode.state.terminals.TerminalFeed
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.map

/**
 * What a project screen (git, files, knowledge, processes…) asks an engine and hears from it:
 * [ClientDispatcher.request], the lists it loads into the state, the store's events and its terminals in the app, a fake in
 * the tests.
 */
interface EngineCalls {
    /** Loads [list] into the engine's state ([ClientDispatcher.loadList]): from then on its events keep it. */
    suspend fun loadList(engineId: String, list: HeldList<*, *>): ActionResult<Unit>

    /** Calls [method] on [engineId]: not sent when the host does not offer it or is not connected. */
    suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(engineId: String, method: RpcMethod<P, R>, params: P): ActionResult<R>

    /** [request] that nobody waits for: it outlives the screen that leaves (`git.unwatch`). */
    fun <P : KoeValueConvertible, R : KoeValueConvertible> post(engineId: String, method: RpcMethod<P, R>, params: P)

    /** The largest frame [engineId] takes. */
    fun frameLimit(engineId: String): Long

    /** The engine's events as they are applied (live only). */
    fun events(engineId: String): Flow<SessionEvent>

    /**
     * Follows a terminal of [engineId] ([ai.koecode.state.EngineStore.openTerminal]): its output in order, none
     * dropped, subscribed again after each reconnection until the screen closes it; with [take], the user's gesture,
     * it brings the terminal to this device. Null for an engine not paired.
     */
    fun openTerminal(engineId: String, sessionId: String, slot: String, cols: Int, rows: Int, take: Boolean = false): TerminalFeed?

    /** Types [bytes] in a terminal of [engineId], followed or not ([ai.koecode.state.EngineStore.typeInTerminal]). */
    fun typeInTerminal(engineId: String, sessionId: String, slot: String, bytes: ByteArray)

    /** Whether that terminal is open on another device ([ai.koecode.state.EngineStore.isTerminalElsewhere]). */
    fun isTerminalElsewhere(engineId: String, sessionId: String, slot: String): Boolean

    companion object {
        fun of(client: ClientStore, dispatcher: ClientDispatcher): EngineCalls = object : EngineCalls {
            override suspend fun loadList(engineId: String, list: HeldList<*, *>) = dispatcher.loadList(engineId, list)

            override suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(engineId: String, method: RpcMethod<P, R>, params: P) =
                dispatcher.request(engineId, method, params)

            override fun <P : KoeValueConvertible, R : KoeValueConvertible> post(engineId: String, method: RpcMethod<P, R>, params: P) =
                dispatcher.post(engineId, method, params)

            override fun frameLimit(engineId: String) = dispatcher.frameLimit(engineId)

            override fun events(engineId: String): Flow<SessionEvent> = client.store(engineId)?.events ?: emptyFlow()

            override fun openTerminal(engineId: String, sessionId: String, slot: String, cols: Int, rows: Int, take: Boolean) =
                client.store(engineId)?.openTerminal(sessionId, slot, cols, rows, take)

            override fun typeInTerminal(engineId: String, sessionId: String, slot: String, bytes: ByteArray) {
                client.store(engineId)?.typeInTerminal(sessionId, slot, bytes)
            }

            override fun isTerminalElsewhere(engineId: String, sessionId: String, slot: String) =
                client.store(engineId)?.isTerminalElsewhere(sessionId, slot) == true
        }
    }
}

/**
 * Whether [engineId] can do [action] now (connected, and its host offers it), and [also] holds, each time
 * that changes: when a project screen loads, and loads again after a reconnection.
 */
fun Flow<ClientState>.usable(engineId: String, action: EngineAction, also: (ClientState) -> Boolean = { true }): Flow<Boolean> =
    map { it.engine(engineId)?.canDo(action) == true && also(it) }.distinctUntilChanged()
