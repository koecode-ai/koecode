// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.ProcessRemoved
import ai.koecode.koewire.ProcessUpsert
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.processes.ProcessList
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.testing.fixtures.KoeWireFixtures
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/**
 * A project's processes in the state (no `seq`: loaded under the lock),
 * their events, and their list loaded again with the sessions.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class ProcessesStateTest {
    private val scope = ProcessScopeRef(KoeWire.P1)

    private fun process(
        id: String,
        rev: Long = 1,
        state: ProjectProcessState = ProjectProcessState.Idle,
        projectId: String = KoeWire.P1,
        name: String = "Proceso $id",
    ) = KoeWireFixtures.process(id, projectId, name, command = "npm run $id", state = state, rev = rev)

    private fun upsert(process: ProjectProcess) = KoeWire.event(ProcessUpsert(process))

    private val StoreRig.list: ProcessList? get() = store.state.value.processLists[ProcessScopeRef(KoeWire.P1)]

    private fun TestScope.rig(): StoreRig {
        val host = FakeHost("engine-1").apply {
            seq = 10
            processes = mapOf(KoeWire.P1 to ProcessListResult(listOf(process("web"), process("tests", state = ProjectProcessState.Running))))
        }
        return storeRig(host)
    }

    @Test
    fun `an upsert keeps the highest rev, a new process goes at the end, and a removal takes it out`() {
        val list = ProcessList.of(scope, ProcessListResult(listOf(process("a", rev = 3), process("b"))))
        assertEquals(list, list.upsert(process("a", rev = 3, state = ProjectProcessState.Running)), "the same rev: already held")
        assertEquals(list, list.upsert(process("a", rev = 2, state = ProjectProcessState.Running)), "an older rev")
        val changed = list.upsert(process("a", rev = 4, state = ProjectProcessState.Running)).upsert(process("c"))
        assertEquals(listOf("a", "b", "c"), changed.processes.map { it.id }, "in place, and the new one last")
        assertEquals(ProjectProcessState.Running, changed["a"]?.state)
        assertEquals(listOf("a", "c"), changed.remove("b").processes.map { it.id })
        assertEquals(listOf("a"), ProcessList.of(scope, ProcessListResult(listOf(process("a"), process("x", projectId = OTHER_PROJECT)))).processes.map { it.id }, "only the project's")
    }

    @Test
    fun `events change a held list, and the processes of a project not held are not kept`() {
        val empty = EngineState("engine-1")
        assertEquals(empty, empty.reduce(upsert(process("web"))), "no list held: nothing kept")

        val held = empty.withProcessList(scope, ProcessListResult(listOf(process("web"))))
        val state = held.reduceAll(
            listOf(
                upsert(process("web", rev = 2, state = ProjectProcessState.Running)),
                upsert(process("api")),
                upsert(process("otro", projectId = OTHER_PROJECT)),
                KoeWire.event(ProcessRemoved(projectId = KoeWire.P1, processId = "api")),
            ),
        )
        val list = state.processLists.getValue(scope)
        assertEquals(listOf("web"), list.processes.map { it.id })
        assertEquals(ProjectProcessState.Running, list["web"]?.state)
        assertNull(state.processLists[ProcessScopeRef(OTHER_PROJECT)], "another project's event is ignored")
        assertEquals(listOf<HeldList<*, *>>(scope), state.heldLists)
    }

    @Test
    fun `a held list the engine refuses is not asked for again on every event`() = runTest {
        val r = rig()
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadList("engine-1", scope))
        // Its project is removed: the engine answers not_found from then on.
        r.host.failing[RpcMethods.ProcessList.name] = RpcErrorCode.NotFound
        r.link.current.resynced(gap = true)
        runCurrent()
        r.host.calls.clear()
        repeat(3) { r.link.current.emit(upsert(process("web", rev = 2L + it))) }
        runCurrent()
        assertEquals(emptyList(), r.host.calls.map { it.method }, "events are only applied")
    }

    @Test
    fun `the list is the one asked for, in the engine's order`() = runTest {
        val r = rig()
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadList("engine-1", scope))
        assertEquals(listOf("web", "tests"), r.list?.processes?.map { it.id })
        assertEquals(KoeWire.P1, r.host.calls(RpcMethods.ProcessList.name).single().params(RpcMethods.ProcessList).projectId)
    }

    private companion object {
        const val OTHER_PROJECT = "9b2f0c3e-5d6a-4e7b-8c9d-0e1f2a3b4c5d"
    }
}
