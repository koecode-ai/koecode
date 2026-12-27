// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.EngineConnections
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.koewire.EngineColor
import ai.koecode.koewire.Session
import ai.koecode.state.chat.SessionChat
import ai.koecode.state.knowledge.KnowledgeList
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.state.processes.ProcessList
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.state.tasks.TaskList
import ai.koecode.state.tasks.TaskScopeRef
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** One engine as the screens see it: its name, its colour, its connection and its state. */
data class EngineView(
    val engineId: String,
    /** The engine's name (the registry's: the engine's own, or its machine's). */
    val name: String,
    val status: EngineStatus,
    /** The connection state underneath [status]. */
    val host: ConnectionState,
    val state: EngineState,
    /** The engine's colour, the registry's (the one it last said); null: none. */
    val color: EngineColor? = null,
    val notice: ConnectionNotice? = null,
) {
    /** Open: actions can be sent now (otherwise they fail, or wait in the outbox). */
    val isConnected: Boolean get() = status == EngineStatus.Connected

    /** Whether this host can do [action]. */
    fun offers(action: EngineAction): Boolean = state.offers(action)

    /** Whether [action] can be sent now: the engine is connected and the host offers it. */
    fun canDo(action: EngineAction): Boolean = isConnected && offers(action)

}

/**
 * Every paired engine at once, in the registry's order. Each
 * engine only changes its own part: one that drops or comes back leaves the others as they are.
 * Sessions are always named by [SessionRef].
 */
data class ClientState(
    val engines: List<EngineView> = emptyList(),
) {
    /** No engine paired: the empty state. */
    val isEmpty: Boolean get() = engines.isEmpty()

    fun engine(engineId: String): EngineView? = engines.firstOrNull { it.engineId == engineId }

    fun session(ref: SessionRef): Session? = engine(ref.engineId)?.state?.sessions?.get(ref.sessionId)

    /** The chat of [ref] held so far (empty and not loaded when none). */
    fun chat(ref: SessionRef): SessionChat = engine(ref.engineId)?.state?.chat(ref.sessionId) ?: SessionChat()

    /** The tasks of [scope] on [engineId], once a screen loaded them. */
    fun held(engineId: String, scope: TaskScopeRef): TaskList? = engine(engineId)?.state?.taskLists?.get(scope)

    /** The knowledge entries of [scope] on [engineId], once a screen loaded them. */
    fun held(engineId: String, scope: KnowledgeScopeRef): KnowledgeList? = engine(engineId)?.state?.knowledgeLists?.get(scope)

    /** The processes of [scope] on [engineId], once a screen loaded them. */
    fun held(engineId: String, scope: ProcessScopeRef): ProcessList? = engine(engineId)?.state?.processLists?.get(scope)

    /** Whether the engine of [ref] can do [action] for it. */
    fun offers(engineId: String, action: EngineAction): Boolean = engine(engineId)?.offers(action) == true
}

/** A paired engine, as [ClientStore] follows it. */
data class EngineEntry(
    val engineId: String,
    val name: String,
    val link: EngineLink,
    val color: EngineColor? = null,
)

/**
 * One [EngineStore] per paired engine, following [entries] (a host paired gets its store, an unpaired one
 * loses it), combined into [state] for the screens.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class ClientStore(
    entries: Flow<List<EngineEntry>>,
    parentScope: CoroutineScope,
    private val storeFactory: (EngineLink, CoroutineScope) -> EngineStore = { link, scope -> EngineStore(link, scope) },
) {
    private class Held(val entry: EngineEntry, val store: EngineStore)

    private val scope = CoroutineScope(parentScope.coroutineContext + SupervisorJob(parentScope.coroutineContext[Job]))
    private val held = MutableStateFlow<List<Held>>(emptyList())

    /** Every engine, combined. */
    val state: StateFlow<ClientState> = held
        .flatMapLatest { list ->
            if (list.isEmpty()) {
                flowOf(ClientState())
            } else {
                combine(list.map(::view)) { views -> ClientState(views.toList()) }
            }
        }
        .stateIn(scope, SharingStarted.Eagerly, ClientState())

    init {
        scope.launch { entries.collect(::sync) }
    }

    /** The store of [engineId], while it is paired. */
    fun store(engineId: String): EngineStore? = held.value.firstOrNull { it.entry.engineId == engineId }?.store

    /** Every store, in the registry's order. */
    fun stores(): List<EngineStore> = held.value.map { it.store }

    /** Every store, in the registry's order, as hosts are paired and unpaired ([stores] now). */
    val engineStores: StateFlow<List<EngineStore>> = held
        .map { list -> list.map { it.store } }
        .stateIn(scope, SharingStarted.Eagerly, emptyList())

    /** Stops following every host. */
    fun close() {
        held.value.forEach { it.store.close() }
        held.value = emptyList()
        scope.cancel()
    }

    private fun view(held: Held): Flow<EngineView> {
        val entry = held.entry
        val store = held.store
        return combine(store.state, store.notice, store.connection) { state, notice, host ->
            EngineView(entry.engineId, entry.name, EngineStore.statusOf(host, notice), host, state, entry.color, notice)
        }
    }

    private fun sync(entries: List<EngineEntry>) {
        val current = held.value
        val next = entries.map { entry ->
            val existing = current.firstOrNull { it.entry.engineId == entry.engineId && it.entry.link == entry.link }
            if (existing != null) Held(entry, existing.store) else Held(entry, storeFactory(entry.link, scope))
        }
        val kept = next.map { it.store }.toSet()
        current.filter { it.store !in kept }.forEach { it.store.close() }
        held.value = next
    }

    companion object {
        /** The app's wiring: a store per connection of [connections], named and coloured as [registry] keeps its host. */
        fun following(
            connections: EngineConnections,
            registry: EngineRegistry,
            scope: CoroutineScope,
            logger: ConnectionLogger = ConnectionLogger.NONE,
        ): ClientStore {
            val entries = combine(registry.shown, connections.connections) { engines, byId ->
                engines.mapNotNull { engine ->
                    byId[engine.id]?.let { EngineEntry(engine.id, engine.name, it.asLink(), engine.color) }
                }
            }
            return ClientStore(entries, scope) { link, storeScope -> EngineStore(link, storeScope, logger) }
        }
    }
}
