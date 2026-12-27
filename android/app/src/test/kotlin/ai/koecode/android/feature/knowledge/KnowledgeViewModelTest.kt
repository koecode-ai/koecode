// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.feature.common.Loadable
import ai.koecode.connection.CallException
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KnowledgeAuthor
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeGetParams
import ai.koecode.koewire.KnowledgeGetResult
import ai.koecode.koewire.KnowledgeHit
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.KnowledgeListResult
import ai.koecode.koewire.KnowledgeMarkReviewedParams
import ai.koecode.koewire.KnowledgeMarkReviewedResult
import ai.koecode.koewire.KnowledgeRemoved
import ai.koecode.koewire.KnowledgeScope
import ai.koecode.koewire.KnowledgeSearchParams
import ai.koecode.koewire.KnowledgeSearchResult
import ai.koecode.koewire.KnowledgeUpsert
import ai.koecode.koewire.Message
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.knowledge.KnowledgeList
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testing.fixtures.KoeWireFixtures
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The knowledge list by scope, the search, and the reader with its review. */
@OptIn(ExperimentalCoroutinesApi::class)
class KnowledgeViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val calls = FakeEngineCalls()
    private val project = KnowledgeScopeRef.project(TestFixtures.P1)
    private val global = KnowledgeScopeRef.GLOBAL

    /** A procedure a session («koecode») wrote. */
    private fun entry(id: String, title: String = "Entrada $id", reviewed: Boolean = true, updatedAt: Long = 0) = KoeWireFixtures.knowledgeEntry(
        id, title, kind = KnowledgeKind.Procedure, updatedAt = updatedAt, author = KnowledgeAuthor.Session, authorSession = "koecode", reviewed = reviewed,
    )

    private fun client(
        held: Map<KnowledgeScopeRef, List<KnowledgeEntry>> = emptyMap(),
        status: EngineStatus = EngineStatus.Connected,
    ) = ClientState(
        listOf(
            TestFixtures.engine(
                "e1",
                status = status,
                knowledgeLists = held.mapValues { (_, entries) -> KnowledgeList.of(KnowledgeListResult(entries), 1) },
            ),
        ),
    )

    private fun list(state: MutableStateFlow<ClientState>, projectId: String? = TestFixtures.P1) =
        KnowledgeViewModel(state, calls, "e1", projectId, searchDelayMs = 0)

    private fun reader(state: ClientState = client(), scope: KnowledgeScopeRef = project) =
        KnowledgeEntryViewModel(MutableStateFlow(state), calls, "e1", scope, "k1")

    private fun event(message: Message) = SessionEvent.Event(Frame(message, 5))

    // --- The list ---------------------------------------------------------------------------------------

    @Test
    fun `it starts on the project, loads its list when the engine can answer, and shows it sorted with its scope`() {
        val state = MutableStateFlow(client(status = EngineStatus.Reconnecting))
        val vm = list(state)
        assertEquals(listOf(KnowledgeTab.Project, KnowledgeTab.Global), vm.page.value.tabs)
        assertEquals(KnowledgeTab.Project, vm.page.value.tab)
        assertEquals(Loadable.Loading, vm.page.value.list)
        assertTrue("nothing asked while not connected", calls.loaded.isEmpty())

        state.value = client()
        assertEquals(listOf(project), calls.loaded)
        state.value = client(held = mapOf(project to listOf(entry("b", "beta"), entry("a", "Alfa"))))
        val loaded = vm.page.value.list as Loadable.Loaded
        assertEquals(listOf("Alfa", "beta"), loaded.value.map { it.entry.title })
        assertEquals(setOf(project), loaded.value.map { it.scope }.toSet())
        assertEquals(1, calls.loaded.size)
    }

    @Test
    fun `without a project only the global list is there, and the selector loads what the state does not hold`() {
        val alone = list(MutableStateFlow(client()), projectId = null)
        assertEquals(listOf(KnowledgeTab.Global), alone.page.value.tabs)
        assertEquals(listOf(global), calls.loaded)

        calls.loaded.clear()
        val vm = list(MutableStateFlow(client(held = mapOf(project to emptyList()))))
        assertTrue("the project's list is held", calls.loaded.isEmpty())
        assertEquals(Loadable.Loaded(emptyList<KnowledgeItem>()), vm.page.value.list)
        vm.select(KnowledgeTab.Global)
        assertEquals(listOf(global), calls.loaded)
        assertEquals(KnowledgeTab.Global, vm.page.value.tab)
    }

    @Test
    fun `a list that did not load shows the error until Reintentar`() {
        calls.listResult = ActionResult.Failed(CallException.Remote("knowledge.list", RpcError(RpcErrorCode.Internal, "x")))
        val vm = list(MutableStateFlow(client()))
        assertEquals(Loadable.Failed, vm.page.value.list)
        calls.listResult = ActionResult.Done(Unit)
        vm.retry()
        assertEquals(Loadable.Loading, vm.page.value.list)
        assertEquals(listOf(project, project), calls.loaded)
    }

    // --- The search -------------------------------------------------------------------------------------

    @Test
    fun `a search asks for the global entries and the project's and shows the hits best first in place of the list`() {
        calls.answer(
            RpcMethods.KnowledgeSearch,
            KnowledgeSearchResult(
                listOf(
                    KnowledgeHit(KnowledgeScope.Project, TestFixtures.P1, entry("p", "Probar"), 11),
                    KnowledgeHit(KnowledgeScope.Global, null, entry("g", "Global"), 3),
                ),
            ),
        )
        val vm = list(MutableStateFlow(client(held = mapOf(project to listOf(entry("a"))))))
        vm.search("  emulador ")
        assertEquals(KnowledgeSearchParams(query = "emulador", projectId = TestFixtures.P1), calls.calls.single().second)
        val hits = vm.page.value.search as Loadable.Loaded
        assertEquals(listOf(KnowledgeItem(project, entry("p", "Probar")), KnowledgeItem(global, entry("g", "Global"))), hits.value)
        assertEquals("  emulador ", vm.page.value.query)

        vm.search(" ")
        assertNull("blank: the list again", vm.page.value.search)
        assertTrue(vm.page.value.list is Loadable.Loaded)
        assertEquals(1, calls.calls.size)
    }

    @Test
    fun `an old search never replaces a newer one`() {
        val held = CompletableDeferred<Unit>()
        calls.before = { _, params -> if ((params as KnowledgeSearchParams).query == "vieja") held.await() }
        calls.answers[RpcMethods.KnowledgeSearch.name] = { params ->
            val query = (params as KnowledgeSearchParams).query
            ActionResult.Done(KnowledgeSearchResult(listOf(KnowledgeHit(KnowledgeScope.Global, null, entry(query, query), 1))))
        }
        val vm = list(MutableStateFlow(client()))
        vm.search("vieja")
        assertEquals(Loadable.Loading, vm.page.value.search)
        vm.search("nueva")
        held.complete(Unit)
        assertEquals(listOf("nueva"), (vm.page.value.search as Loadable.Loaded).value.map { it.entry.title })
    }

    @Test
    fun `a search that fails can be tried again`() {
        val vm = list(MutableStateFlow(client()))
        vm.search("nada")
        assertEquals(Loadable.Failed, vm.page.value.search)
        calls.answer(RpcMethods.KnowledgeSearch, KnowledgeSearchResult(emptyList()))
        vm.retrySearch()
        assertEquals(Loadable.Loaded(emptyList<KnowledgeItem>()), vm.page.value.search)
    }

    // --- The reader -------------------------------------------------------------------------------------

    @Test
    fun `the reader reads the entry, marks it reviewed and takes the change from the event`() {
        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(entry("k1", reviewed = false), "# Cuerpo", listOf("a.sh")))
        val vm = reader()
        assertEquals(KnowledgeGetParams(KnowledgeScope.Project, TestFixtures.P1, "k1"), calls.calls.single().second)
        assertEquals(Loadable.Loaded(KnowledgeEntryRead(entry("k1", reviewed = false), "# Cuerpo", listOf("a.sh"))), vm.page.value.content)

        val held = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == RpcMethods.KnowledgeMarkReviewed.name) held.await() }
        calls.answer(RpcMethods.KnowledgeMarkReviewed, KnowledgeMarkReviewedResult(entry("k1", reviewed = true, updatedAt = 9)))
        vm.markReviewed()
        assertTrue(vm.page.value.marking)
        vm.markReviewed()
        held.complete(Unit)
        assertFalse(vm.page.value.marking)
        assertEquals("one at a time", listOf("knowledge.get", "knowledge.mark_reviewed"), calls.names())
        assertEquals(KnowledgeMarkReviewedParams(KnowledgeScope.Project, TestFixtures.P1, "k1"), calls.calls[1].second)
        assertFalse("not from the result", vm.page.value.content.loaded!!.entry.reviewed)

        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(entry("k1", reviewed = true, updatedAt = 9), "# Cuerpo", listOf("a.sh")))
        calls.events.tryEmit(event(KnowledgeUpsert(KnowledgeScope.Global, null, entry("k1", title = "Otra"))))
        assertEquals("another scope's entry", "Entrada k1", vm.page.value.content.loaded!!.entry.title)
        calls.events.tryEmit(event(KnowledgeUpsert(KnowledgeScope.Project, TestFixtures.P1, entry("k1", reviewed = true, updatedAt = 9))))
        assertTrue(vm.page.value.content.loaded!!.entry.reviewed)
        assertEquals("changed: its body read again", 2, calls.names().count { it == "knowledge.get" })
    }

    @Test
    fun `marking reviewed that the engine refuses shows its reason`() = runTest(dispatcher) {
        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(entry("k1", reviewed = false), "# Cuerpo", emptyList()))
        val vm = reader()
        val problems = mutableListOf<ActionProblem>()
        vm.problems.onEach { problems += it }.launchIn(backgroundScope)
        calls.answers[RpcMethods.KnowledgeMarkReviewed.name] = {
            ActionResult.Failed(CallException.Remote("knowledge.mark_reviewed", RpcError(RpcErrorCode.NotFound, "entry k1 does not exist")))
        }
        vm.markReviewed()
        assertFalse(vm.page.value.marking)
        assertEquals(listOf(ActionProblem.Failed(EngineRefusal.Message("entry k1 does not exist"))), problems)
    }

    @Test
    fun `an entry that is gone says so, and one that did not load can be tried again`() {
        calls.answers[RpcMethods.KnowledgeGet.name] = { ActionResult.Failed(CallException.Remote("knowledge.get", RpcError(RpcErrorCode.NotFound, "no"))) }
        assertEquals(Loadable.Loaded(null), reader().page.value.content)

        calls.answers.clear()
        val vm = reader()
        assertEquals(Loadable.Failed, vm.page.value.content)
        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(entry("k1"), "", emptyList()))
        vm.retry()
        assertTrue(vm.page.value.content is Loadable.Loaded)
        calls.events.tryEmit(event(KnowledgeRemoved(KnowledgeScope.Project, TestFixtures.P1, "k1")))
        assertEquals(Loadable.Loaded(null), vm.page.value.content)
    }

    @Test
    fun `an entry open is read again when the engine comes back and after a gap, what it missed shown`() {
        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(entry("k1"), "uno", emptyList()))
        val state = MutableStateFlow(client())
        val vm = KnowledgeEntryViewModel(state, calls, "e1", project, "k1")

        // Changed while this device was away: no event reached it.
        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(entry("k1", updatedAt = 5), "dos", emptyList()))
        state.value = client(status = EngineStatus.Reconnecting)
        state.value = client()
        assertEquals("dos", vm.page.value.content.loaded!!.body)

        // Removed during a gap.
        calls.answers[RpcMethods.KnowledgeGet.name] = { ActionResult.Failed(CallException.Remote("knowledge.get", RpcError(RpcErrorCode.NotFound, "no"))) }
        calls.events.tryEmit(SessionEvent.Resynced(lastSeq = 9, replayed = 0, gap = true))
        assertEquals(Loadable.Loaded(null), vm.page.value.content)
    }

    // --- The model --------------------------------------------------------------------------------------

    @Test
    fun `a procedure's skill name, the writer and a date never in the future`() {
        assertEquals("/global:publicar", skillName(global, "publicar"))
        assertEquals("/project:probar", skillName(project, "probar"))
        assertEquals(KnowledgeWriter.Session("koecode"), KnowledgeWriter.of(entry("k")))
        assertEquals(KnowledgeWriter.Unknown, KnowledgeWriter.of(entry("k").copy(authorSession = null)))
        assertEquals(KnowledgeWriter.Unknown, KnowledgeWriter.of(entry("k").copy(author = KnowledgeAuthor.of("robot"))))
        assertEquals(KnowledgeWriter.Orchestrator, KnowledgeWriter.of(entry("k").copy(author = KnowledgeAuthor.Orchestrator)))
        assertEquals(100L, changedAt(entry("k", updatedAt = 500), now = 100))
        assertEquals(50L, changedAt(entry("k", updatedAt = 50), now = 100))
    }
}
