// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeListResult
import ai.koecode.koewire.KnowledgeRemoved
import ai.koecode.koewire.KnowledgeScope
import ai.koecode.koewire.KnowledgeUpsert
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.knowledge.KnowledgeList
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testing.fixtures.KoeWireFixtures.knowledgeEntry as entry
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest

/**
 * The knowledge lists in the state (by scope, with their `seq`), their
 * events, and the held lists still offered loaded again with the sessions.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class KnowledgeStateTest {
    private val project = KnowledgeScopeRef.project(KoeWire.P1)
    private val global = KnowledgeScopeRef.GLOBAL

    private fun upsert(entry: KnowledgeEntry, seq: Long, scope: KnowledgeScope = KnowledgeScope.Project, projectId: String? = KoeWire.P1) =
        KoeWire.event(KnowledgeUpsert(scope, projectId, entry), seq)

    private fun StoreRig.list(scope: KnowledgeScopeRef): KnowledgeList? = store.state.value.knowledgeLists[scope]

    private fun TestScope.rig(): StoreRig {
        val host = FakeHost("engine-1").apply {
            seq = 10
            knowledge = mapOf(
                KoeWire.P1 to KnowledgeListResult(listOf(entry("k2", "beta"), entry("k1", "Alfa", reviewed = false))),
                null to KnowledgeListResult(listOf(entry("g1"))),
            )
        }
        return storeRig(host)
    }

    @Test
    fun `a list is sorted by title without case, and an upsert takes its place by title`() {
        val list = KnowledgeList.of(KnowledgeListResult(listOf(entry("b", "beta"), entry("z", "Zeta"), entry("a", "alfa"))), 5)
        assertEquals(listOf("alfa", "beta", "Zeta"), list.entries.map { it.title })
        val changed = list.upsert(entry("z", "Aaron")).upsert(entry("c", "Gamma"))
        assertEquals(listOf("Aaron", "alfa", "beta", "Gamma"), changed.entries.map { it.title })
        assertEquals(listOf("z", "b", "c"), changed.remove("a").entries.map { it.id })
    }

    @Test
    fun `events change a held list only when newer than it, and a list not held is not kept`() {
        val empty = EngineState("engine-1")
        assertEquals(empty, empty.reduce(upsert(entry("k9"), seq = 50)), "no list held: nothing kept")

        val held = empty.withKnowledgeList(project, KnowledgeListResult(listOf(entry("k1", reviewed = false))), 20)
        assertEquals(held, held.reduce(upsert(entry("k1", reviewed = true), seq = 20)), "at the list's seq: already in it")
        val state = held.reduceAll(
            listOf(
                upsert(entry("k1", reviewed = true), seq = 21),
                upsert(entry("k2"), seq = 22),
                KoeWire.event(KnowledgeRemoved(KnowledgeScope.Project, KoeWire.P1, "k2"), 23),
            ),
        )
        assertEquals(listOf("k1"), state.knowledgeLists.getValue(project).entries.map { it.id })
        assertTrue(state.knowledgeLists.getValue(project).entries.single().reviewed)
        assertEquals(state, state.reduce(upsert(entry("g1"), seq = 24, scope = KnowledgeScope.Global, projectId = null)), "the global list is not held")

        val withGlobal = state.withKnowledgeList(global, KnowledgeListResult(emptyList()), 24)
        val after = withGlobal.reduce(upsert(entry("g1"), seq = 25, scope = KnowledgeScope.Global, projectId = KoeWire.P1))
        assertEquals(listOf("g1"), after.knowledgeLists.getValue(global).entries.map { it.id }, "a global event is global, whatever project it names")
        assertEquals(listOf("k1"), after.knowledgeLists.getValue(project).entries.map { it.id })
    }

    @Test
    fun `only the list asked for is loaded`() = runTest {
        val r = rig()
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadList("engine-1", project))
        assertEquals(listOf("Alfa", "beta"), r.list(project)?.entries?.map { it.title })
        assertEquals(10, r.list(project)?.seq)
        assertNull(r.list(global), "only the list asked for")
        assertEquals(project.params, r.host.calls(RpcMethods.KnowledgeList.name).single().params(RpcMethods.KnowledgeList))
    }
}
