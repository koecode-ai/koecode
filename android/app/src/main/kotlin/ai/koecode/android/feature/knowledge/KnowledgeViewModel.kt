// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.HeldListLoader
import ai.koecode.android.feature.common.Loadable
import ai.koecode.koewire.KnowledgeSearchParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.HeldList
import ai.koecode.state.knowledge.KnowledgeScopeRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * The knowledge base as one session sees it (the iPhone's `KnowledgeBrowserView`):
 * the [page] with the selector «Proyecto» / «Global» ([projectId]'s entries, or the global ones), the
 * selected scope's list, held in the engine's state and kept by its events, and the search.
 *
 * The selected scope's list is loaded by a [HeldListLoader] (when the engine can answer and the state does
 * not hold it, again when the engine comes back, or on [retry]). A search ([search]) asks
 * `knowledge.search` for the global entries and the project's, [searchDelayMs] after the last change;
 * a newer one cancels it, so an old answer never replaces a newer one.
 */
class KnowledgeViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    engineId: String,
    private val projectId: String?,
    private val searchDelayMs: Long = 250,
) : EngineViewModel(calls, engineId) {

    private val tabs = KnowledgeTab.available(projectId)
    private val tab = MutableStateFlow(tabs.first())
    private val lists = HeldListLoader(client, engineId, viewModelScope, calls::loadList)
    private val query = MutableStateFlow("")
    private val found = MutableStateFlow<Loadable<List<KnowledgeItem>>?>(null)

    private var searching: Job? = null

    val page: StateFlow<KnowledgePage> = combine(client, tab, lists.failed, query, found) { state, t, f, q, s -> pageOf(state, t, f, q, s) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, pageOf(client.value, tab.value, emptySet(), query.value, found.value))

    init {
        lists.follow(tab.map(::scopeOf))
    }

    fun select(tab: KnowledgeTab) {
        if (tab in tabs) this.tab.value = tab
    }

    /** «Reintentar» on the list. */
    fun retry() = lists.retry(scopeOf(tab.value))

    /** The search field changed: [text] searched (trimmed); blank shows the list again. */
    fun search(text: String) {
        query.value = text
        searching?.cancel()
        val words = text.trim()
        if (words.isEmpty()) {
            found.value = null
            return
        }
        // The hits of the previous words stay while the new ones come.
        found.update { it as? Loadable.Loaded ?: Loadable.Loading }
        searching = viewModelScope.launch {
            delay(searchDelayMs)
            val result = request(RpcMethods.KnowledgeSearch, KnowledgeSearchParams(query = words, projectId = projectId))
            found.value = when (result) {
                is ActionResult.Done -> Loadable.Loaded(result.value.hits.map(KnowledgeItem::of))
                else -> Loadable.Failed
            }
        }
    }

    /** «Reintentar» on a search. */
    fun retrySearch() = search(query.value)

    private fun scopeOf(tab: KnowledgeTab): KnowledgeScopeRef = when (tab) {
        KnowledgeTab.Project -> projectId?.let(KnowledgeScopeRef::project) ?: KnowledgeScopeRef.GLOBAL
        KnowledgeTab.Global -> KnowledgeScopeRef.GLOBAL
    }

    private fun pageOf(state: ClientState, tab: KnowledgeTab, failed: Set<HeldList<*, *>>, query: String, found: Loadable<List<KnowledgeItem>>?): KnowledgePage {
        val scope = scopeOf(tab)
        val held = state.held(engineId, scope)
        val list = Loadable.of(held?.entries?.map { KnowledgeItem(scope, it) }, scope in failed)
        return KnowledgePage(tabs = tabs, tab = tab, scope = scope, list = list, query = query, search = found)
    }
}
