// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.held
import ai.koecode.koewire.AutonomyLogItem
import ai.koecode.koewire.AutonomyLogKind
import ai.koecode.koewire.AutonomyLogListParams
import ai.koecode.koewire.AutonomyLogListResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** «What Koe did» against a fake engine: the first page, the next ones at the end, and «Go to session». */
class KoeLogViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val store = ViewModelStore()
    private val calls = FakeEngineCalls()

    @After fun clear() = store.clear()

    private fun item(id: String, at: Long, sessionId: String? = null) = AutonomyLogItem(
        id = id, at = at, kind = AutonomyLogKind.Delegation, sessionId = sessionId, sessionName = sessionId,
        text = "go on", needsLook = false,
    )

    private val client = MutableStateFlow(
        ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("web"))))),
    )

    private fun viewModel() = store.held { KoeLogViewModel(client, calls, "e1") }

    @Test
    fun `opening reads the first page, and the end of the list reads the older one`() {
        val pages = ArrayDeque(
            listOf(
                AutonomyLogListResult(listOf(item("a", 300, "web"), item("b", 200, "gone")), hasMore = true),
                AutonomyLogListResult(listOf(item("c", 100)), hasMore = false),
            ),
        )
        calls.answers[RpcMethods.AutonomyLogList.name] = { ActionResult.Done(pages.removeFirst()) }
        val viewModel = viewModel()

        val first = viewModel.content.value as KoeLogContent.Ready
        assertEquals(listOf("a", "b"), first.rows.map { it.id })
        assertTrue(first.hasMore)
        assertNull("the first page has no before", (calls.calls.single().second as AutonomyLogListParams).before)
        assertEquals("«Go to session» while the engine lists it", "web", first.rows[0].sessionId)
        assertNull("a session the engine no longer has: no «Go to session»", first.rows[1].sessionId)

        viewModel.loadMore()
        val all = viewModel.content.value as KoeLogContent.Ready
        assertEquals(listOf("a", "b", "c"), all.rows.map { it.id })
        assertFalse(all.hasMore)
        assertEquals("older than the oldest shown", 200L, (calls.calls[1].second as AutonomyLogListParams).before)

        viewModel.loadMore()
        assertEquals("nothing more to read", 2, calls.calls.size)
        assertTrue(calls.calls.all { it.first == "autonomy_log.list" })
    }

    @Test
    fun `a first page that fails offers Retry`() {
        val viewModel = viewModel()
        assertEquals(KoeLogContent.Failed, viewModel.content.value)

        calls.answer(RpcMethods.AutonomyLogList, AutonomyLogListResult(emptyList(), hasMore = false))
        viewModel.reload()
        assertEquals(KoeLogContent.Ready(emptyList(), hasMore = false, loadingMore = false), viewModel.content.value)
    }
}
