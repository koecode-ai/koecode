// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.EnginePowerChanged
import ai.koecode.koewire.EnginePowerResult
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanListResult
import ai.koecode.koewire.PlanRemoved
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanSummary
import ai.koecode.koewire.PlanUpsert
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.plans.EnginePowerRef
import ai.koecode.state.plans.PlanList
import ai.koecode.state.plans.PlanScopeRef
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/** A project's plans in the state (the session list's plan cards): `plan.list`, its events, and the counts loaded again. */
@OptIn(ExperimentalCoroutinesApi::class)
class PlansStateTest {
    private val scope = PlanScopeRef(KoeWire.P1)

    private fun summary(
        id: String,
        status: PlanStatus = PlanStatus.Running,
        title: String = "Plan $id",
        steps: Long = 4,
        done: Long = 1,
        projectId: String = KoeWire.P1,
    ) = PlanSummary(
        id = id, projectId = projectId, number = 1, title = title, status = status, createdAt = 0,
        stepCount = steps, doneStepCount = done,
    )

    private fun upsert(
        id: String,
        status: PlanStatus,
        title: String = "Plan $id",
        stepIds: List<String>? = listOf("s1", "s2"),
        seq: Long? = null,
    ) =
        PlanUpsert(
            projectId = KoeWire.P1,
            plan = Plan(
                id = id, projectId = KoeWire.P1, number = 2, title = title, goal = "", status = status,
                createdAt = 0, steps = emptyList(),
            ),
            stepIds = stepIds,
        ).let { if (seq == null) KoeWire.event(it) else KoeWire.event(it, seq) }

    private val StoreRig.list: PlanList? get() = store.state.value.planLists[scope]

    private fun TestScope.rig(): StoreRig {
        val host = FakeHost("engine-1").apply {
            seq = 10
            plans = mapOf(KoeWire.P1 to PlanListResult(listOf(summary("a", done = 1))))
        }
        return storeRig(host)
    }

    @Test
    fun `the open plans are the unfinished ones, the one needing the user first`() {
        val list = PlanList.of(
            scope,
            PlanListResult(
                listOf(
                    summary("running"),
                    summary("merged", status = PlanStatus.Merged),
                    summary("help", status = PlanStatus.NeedsAttention),
                    summary("draft", status = PlanStatus.Drafting),
                    summary("other", projectId = OTHER_PROJECT),
                ),
            ),
            asOfSeq = 1,
        )
        assertEquals(listOf("running", "merged", "help", "draft"), list.plans.map { it.id }, "only the project's")
        assertEquals(listOf("help", "running", "draft"), list.open.map { it.id })
    }

    @Test
    fun `an upsert applies its own fields at once and leaves the counts to plan list`() {
        val held = EngineState("engine-1").withPlanList(scope, PlanListResult(listOf(summary("a", steps = 4, done = 1))), 5)
        val state = held.reduceAll(
            listOf(
                upsert("a", PlanStatus.NeedsAttention, title = "Renombrado", stepIds = listOf("s1", "s2", "s3"), seq = 6),
                upsert("b", PlanStatus.Drafting, seq = 7),
            ),
        )
        val list = state.planLists.getValue(scope)
        assertEquals(listOf("b", "a"), list.plans.map { it.id }, "a new plan goes first")
        val a = list.plans.last()
        assertEquals(PlanStatus.NeedsAttention, a.status)
        assertEquals("Renombrado", a.title)
        assertEquals(3, a.stepCount, "the order of all the steps comes with the event: counted from it")
        assertEquals(1, a.doneStepCount, "kept until plan.list counts it")
        assertTrue(list.stale)
        assertEquals(listOf<HeldList<*, *>>(scope), state.staleLists)
        val b = list.plans.first()
        assertEquals(2, b.stepCount)
        assertEquals(0, b.doneStepCount, "a new plan: none done until plan.list says so")

        val removed = state.reduce(KoeWire.event(PlanRemoved(projectId = KoeWire.P1, planId = "b"), seq = 8)).planLists.getValue(scope)
        assertEquals(listOf("a"), removed.plans.map { it.id })
    }

    @Test
    fun `events already in the list, and those of a project not held, change nothing`() {
        val empty = EngineState("engine-1")
        assertEquals(empty, empty.reduce(upsert("a", PlanStatus.Running)), "no list held: nothing kept")
        val held = empty.withPlanList(scope, PlanListResult(listOf(summary("a"))), 5)
        assertEquals(held, held.reduce(upsert("a", PlanStatus.Paused, seq = 5)), "at the list's seq: already in it")
        assertNull(held.reduce(upsert("a", PlanStatus.Paused, seq = 6)).planLists[PlanScopeRef(OTHER_PROJECT)])
    }

    @Test
    fun `a plan event makes the store count the list again with plan list`() = runTest {
        val r = rig()
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadList("engine-1", scope))
        assertEquals(1, r.list?.plans?.single()?.doneStepCount)

        r.host.plans = mapOf(KoeWire.P1 to PlanListResult(listOf(summary("a", status = PlanStatus.Running, done = 3))))
        r.host.calls.clear()
        r.link.current.emit(upsert("a", PlanStatus.Running, seq = 11))
        runCurrent()
        assertEquals(listOf(RpcMethods.PlanList.name), r.host.calls.map { it.method })
        assertEquals(3, r.list?.plans?.single()?.doneStepCount)
        assertFalse(r.list!!.stale)
    }

    @Test
    fun `whether the engine's computer is on battery is held once loaded and follows its event`() {
        val empty = EngineState("engine-1")
        assertFalse(EnginePowerRef in empty.heldLists)
        assertNull(empty.reduce(KoeWire.event(EnginePowerChanged(onBattery = true))).onBattery, "no plan asked: nothing kept")
        val held = EnginePowerRef.applyTo(empty, EnginePowerResult(onBattery = true), 0)
        assertEquals(true, held.onBattery)
        assertTrue(EnginePowerRef in held.heldLists, "loaded again after a reconnection")
        assertEquals(false, held.reduce(KoeWire.event(EnginePowerChanged(onBattery = false))).onBattery)
    }

    private companion object {
        const val OTHER_PROJECT = "9b2f0c3e-5d6a-4e7b-8c9d-0e1f2a3b4c5d"
    }
}
