// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.HeldList
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * Loads the held lists a screen shows into [engineId]'s state, with [loadList]
 * ([EngineCalls.loadList]): a list is asked for when the engine can answer it and the state does not hold it.
 * That is when the screen opens or turns to it, and when the engine comes back, so a list that failed is asked
 * again by itself after a reconnection. One load per list at a time; one that failed is in [failed] until it
 * is asked again ([retry], or the engine back).
 */
class HeldListLoader(
    private val client: StateFlow<ClientState>,
    private val engineId: String,
    private val scope: CoroutineScope,
    private val loadList: suspend (engineId: String, list: HeldList<*, *>) -> ActionResult<Unit>,
) {
    private val _failed = MutableStateFlow<Set<HeldList<*, *>>>(emptySet())

    /** The lists whose last load failed. */
    val failed: StateFlow<Set<HeldList<*, *>>> = _failed.asStateFlow()

    /** The lists whose load is in flight. */
    private val loading = mutableSetOf<HeldList<*, *>>()

    /** Loads the list [shown] names (null: none yet) whenever it is needed, for as long as [scope] lives. */
    fun follow(shown: Flow<HeldList<*, *>?>) = followAll(shown.map(::listOfNotNull))

    /** [follow] for the several lists [shown] names. */
    fun followAll(shown: Flow<Collection<HeldList<*, *>>>) {
        scope.launch {
            combine(client, shown) { state, lists -> lists.filterTo(LinkedHashSet()) { needed(state, it) } }
                .distinctUntilChanged()
                .collect { lists -> lists.forEach(::load) }
        }
    }

    /** «Reintentar». */
    fun retry(list: HeldList<*, *>) = load(list)

    private fun needed(state: ClientState, list: HeldList<*, *>): Boolean {
        val engine = state.engine(engineId) ?: return false
        return engine.canDo(list.action) && list !in engine.state.heldLists
    }

    private fun load(list: HeldList<*, *>) {
        if (!loading.add(list)) return
        _failed.update { it - list }
        scope.launch {
            try {
                val result = loadList(engineId, list)
                if (result !is ActionResult.Done) _failed.update { it + list }
            } finally {
                loading -= list
            }
        }
    }
}
