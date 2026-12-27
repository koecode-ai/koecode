// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.koewire.AutonomyLogItem
import ai.koecode.koewire.AutonomyLogListParams
import ai.koecode.koewire.AutonomyLogListResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** What «What Koe did» shows. */
sealed interface KoeLogContent {
    /** The first page is on its way. */
    data object Loading : KoeLogContent

    /** The first page could not be read (offline, or the engine failed): «Retry». */
    data object Failed : KoeLogContent

    /** The items read so far, newest first; [hasMore]: the engine has older ones, read on reaching the end. */
    data class Ready(val rows: List<KoeLogRow>, val hasMore: Boolean, val loadingMore: Boolean) : KoeLogContent
}

private data class LogPages(
    val items: List<AutonomyLogItem> = emptyList(),
    val hasMore: Boolean = false,
    val loaded: Boolean = false,
    val failed: Boolean = false,
    val loadingMore: Boolean = false,
)

/**
 * «What Koe did» of engine [engineId] (`autonomy_log.list`): a page of up to 100 items, newest first, and the older
 * ones a page at a time when the list reaches its end ([loadMore]). Read only: no item offers «Disable rule», and
 * Android has no «I didn't agree» (the owner's decision); an item's session opens with «Go to session» while the
 * engine still lists it.
 */
class KoeLogViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    engineId: String,
) : EngineViewModel(calls, engineId) {

    private val pages = MutableStateFlow(LogPages())

    val content: StateFlow<KoeLogContent> =
        combine(client, pages) { state, pages -> contentOf(state, pages) }
            .stateIn(viewModelScope, SharingStarted.Eagerly, contentOf(client.value, pages.value))

    init {
        reload()
    }

    /** Reads the first page again (on opening, and «Retry»). */
    fun reload() {
        pages.value = LogPages()
        viewModelScope.launch { pages.value = applied(LogPages(), request(RpcMethods.AutonomyLogList, AutonomyLogListParams())) }
    }

    /** Reads the page older than the oldest item shown; once at a time, and only while the engine has more. */
    fun loadMore() {
        val shown = pages.value
        if (!shown.loaded || !shown.hasMore || shown.loadingMore) return
        pages.value = shown.copy(loadingMore = true)
        viewModelScope.launch {
            val result = request(RpcMethods.AutonomyLogList, AutonomyLogListParams(before = nextLogBefore(shown.items)))
            if (result !is ActionResult.Done) report(result)
            pages.value = applied(pages.value, result)
        }
    }

    private fun applied(shown: LogPages, result: ActionResult<AutonomyLogListResult>): LogPages = when (result) {
        is ActionResult.Done -> LogPages(mergeLogPages(shown.items, result.value.items), result.value.hasMore, loaded = true)
        // A later page that failed leaves what was read; the first one shows «Retry».
        else -> if (shown.loaded) shown.copy(loadingMore = false) else LogPages(failed = true)
    }

    private fun contentOf(state: ClientState, pages: LogPages): KoeLogContent {
        val sessions = state.engine(engineId)?.state?.sessions.orEmpty()
        return when {
            pages.failed -> KoeLogContent.Failed
            !pages.loaded -> KoeLogContent.Loading
            else -> KoeLogContent.Ready(
                rows = pages.items.map { item -> KoeLogRow(item, item.sessionId?.takeIf { it in sessions }) },
                hasMore = pages.hasMore,
                loadingMore = pages.loadingMore,
            )
        }
    }
}
