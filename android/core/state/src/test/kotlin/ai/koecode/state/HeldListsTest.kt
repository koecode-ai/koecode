// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.KnowledgeListResult
import ai.koecode.koewire.KnowledgeScope
import ai.koecode.koewire.KnowledgeUpsert
import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.ProcessUpsert
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.TaskScope
import ai.koecode.koewire.TaskListResult
import ai.koecode.koewire.TaskUpsert
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.state.plans.PlanScopeRef
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.state.tasks.TaskScopeRef
import ai.koecode.testing.fixtures.KoeWireFixtures.knowledgeEntry as entry
import ai.koecode.testing.fixtures.KoeWireFixtures.process
import ai.koecode.testing.fixtures.KoeWireFixtures.task
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

@OptIn(ExperimentalCoroutinesApi::class)
class HeldListsTest {
    private val tasks = TaskScopeRef.project(KoeWire.P1)
    private val knowledge = KnowledgeScopeRef.project(KoeWire.P1)
    private val processes = ProcessScopeRef(KoeWire.P1)
    private val lists = listOf(tasks, knowledge, KnowledgeScopeRef.GLOBAL, processes, PlanScopeRef(KoeWire.P1))

    @Test
    fun `the standing lists load with the sessions on every connection`() = runTest {
        val rig = storeRig(FakeHost("engine-1"), connect = false)
        repeat(2) {
            rig.host.calls.clear()
            rig.link.connect()
            runCurrent()
            for (list in STANDING_LISTS) assertEquals(1, rig.host.calls(list.method.name).size, list.method.name)
            rig.link.drop()
        }
    }

    @Test
    fun `events wait for the list in flight`() = runTest {
        val rig = storeRig(FakeHost("engine-1").apply {
            seq = 10
            tasks = mapOf(KoeWire.P1 to TaskListResult(listOf(task("t1"), task("t2")), emptyList()))
            knowledge = mapOf(KoeWire.P1 to KnowledgeListResult(listOf(entry("k2", "beta"), entry("k1", "Alfa", reviewed = false))))
            processes = mapOf(KoeWire.P1 to ProcessListResult(listOf(process("web", KoeWire.P1))))
        })
        val events = listOf(
            tasks to KoeWire.event(TaskUpsert(TaskScope.Project, KoeWire.P1, task("t3")), 11),
            knowledge to KoeWire.event(KnowledgeUpsert(KnowledgeScope.Project, KoeWire.P1, entry("k1", "Alfa", reviewed = true)), 12),
            processes to KoeWire.event(ProcessUpsert(process("web", KoeWire.P1, rev = 2, state = ProjectProcessState.Running)), 13),
        )
        for ((list, event) in events) {
            val gate = CompletableDeferred<Unit>()
            rig.host.gates[list.method.name] = gate
            val loading = async { rig.dispatcher.loadList("engine-1", list) }
            runCurrent()
            rig.link.current.emit(event)
            runCurrent()
            assertTrue(list !in rig.store.state.value.heldLists, list.method.name)
            gate.complete(Unit)
            assertEquals(ActionResult.Done(Unit), loading.await())
            runCurrent()
        }
        val state = rig.store.state.value
        assertEquals(listOf("t1", "t2", "t3"), state.taskLists[tasks]?.tasks?.map { it.id })
        assertEquals(listOf(true, true), state.knowledgeLists[knowledge]?.entries?.map { it.reviewed })
        assertEquals(ProjectProcessState.Running, state.processLists[processes]?.get("web")?.state)
    }

    @Test
    fun `every held scope reloads on reconnect and after a gap`() = runTest {
        val host = FakeHost("engine-1").apply {
            processes = mapOf(KoeWire.P1 to ProcessListResult(listOf(process("web", KoeWire.P1), process("tests", KoeWire.P1))))
            tasks = mapOf(KoeWire.P1 to TaskListResult(listOf(task("t1")), emptyList()))
        }
        val rig = storeRig(host)
        for (list in lists) assertEquals(ActionResult.Done(Unit), rig.dispatcher.loadList("engine-1", list))
        fun checkReload() {
            runCurrent()
            for ((method, count) in lists.groupingBy { it.method.name }.eachCount()) {
                assertEquals(count, host.calls(method).size, method)
            }
        }
        rig.link.drop()
        host.tasks = mapOf(KoeWire.P1 to TaskListResult(listOf(task("t2")), listOf("web")))
        host.knowledge = mapOf(KoeWire.P1 to KnowledgeListResult(listOf(entry("k3"))))
        host.processes = mapOf(KoeWire.P1 to ProcessListResult(listOf(process("web", KoeWire.P1, rev = 5, state = ProjectProcessState.Failed))))
        host.seq = 30
        host.calls.clear()
        rig.link.connect()
        checkReload()
        val state = rig.store.state.value
        assertEquals(listOf("t2"), state.taskLists[tasks]?.tasks?.map { it.id })
        assertEquals(30, state.taskLists[tasks]?.seq)
        assertEquals(listOf("web"), state.taskLists[tasks]?.areas())
        assertEquals(listOf("k3"), state.knowledgeLists[knowledge]?.entries?.map { it.id })
        assertEquals(30, state.knowledgeLists[knowledge]?.seq)
        assertEquals(listOf("web"), state.processLists[processes]?.processes?.map { it.id })
        assertEquals(ProjectProcessState.Failed, state.processLists[processes]?.get("web")?.state)

        host.calls.clear()
        rig.link.current.resynced(gap = true)
        checkReload()
    }
}
