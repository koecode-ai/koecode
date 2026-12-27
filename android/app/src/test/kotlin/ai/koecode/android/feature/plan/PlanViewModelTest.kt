// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.feature.common.Loadable
import ai.koecode.connection.CallException
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanAbortParams
import ai.koecode.koewire.PlanFolderOverlap
import ai.koecode.koewire.PlanGetResult
import ai.koecode.koewire.PlanIntegrateParams
import ai.koecode.koewire.PlanPauseParams
import ai.koecode.koewire.PlanRemoved
import ai.koecode.koewire.PlanStartParams
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanUpsert
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.plans.EnginePowerRef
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

/** The plan view's run actions, and its view model's reading, its events and the engine's refusals. */
@OptIn(ExperimentalCoroutinesApi::class)
class PlanViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val calls = FakeEngineCalls()

    private fun step(id: String, number: Long, status: PlanStepStatus = PlanStepStatus.Pending) = PlanStep(
        id = id, number = number, title = "Step $number", kind = PlanStepKind.Work, mode = PlanStepMode.Serial, dependsOn = emptyList(),
        checkpoint = false, planner = false, workspace = false, auto = false, status = status,
    )

    private val steps = listOf(step("s1", 1, PlanStepStatus.Done), step("s2", 2, PlanStepStatus.Running), step("s3", 3))

    private fun plan(status: PlanStatus = PlanStatus.Paused, steps: List<PlanStep>? = this.steps) = Plan(
        id = "p1", projectId = TestFixtures.P1, number = 1, title = "Dark mode", goal = "", status = status,
        createdAt = 0, steps = steps,
    )

    private fun client(status: EngineStatus = EngineStatus.Connected) =
        ClientState(listOf(TestFixtures.engine("e1", status = status)))

    private fun view(state: MutableStateFlow<ClientState> = MutableStateFlow(client())) = PlanViewModel(state, calls, "e1", TestFixtures.P1, "p1")

    private fun event(message: ai.koecode.koewire.Message) = SessionEvent.Event(Frame(message, 5))

    private fun refused(method: String, message: String) = ActionResult.Failed(CallException.Remote(method, RpcError(RpcErrorCode.Conflict, message)))

    @Test
    fun `it reads the plan when the engine can answer, and keeps it current with its events`() {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(), emptyList()))
        val state = MutableStateFlow(client(EngineStatus.Reconnecting))
        val vm = view(state)
        assertEquals(Loadable.Loading, vm.page.value.content)
        state.value = client()
        assertEquals(PlanStatus.Paused, vm.page.value.content.loaded!!.plan.status)

        val done = steps[1].copy(status = PlanStepStatus.Done)
        calls.events.tryEmit(event(PlanUpsert(TestFixtures.P1, plan(PlanStatus.Running, listOf(done)), steps.map { it.id })))
        val loaded = vm.page.value.content.loaded!!
        assertEquals(PlanStatus.Running, loaded.plan.status)
        assertEquals(3, loaded.stepTree.pulse.total)
        assertEquals(2, loaded.stepTree.pulse.done)

        calls.events.tryEmit(event(PlanUpsert(TestFixtures.P1, plan(PlanStatus.Aborted, emptyList()).copy(id = "other"), emptyList())))
        assertEquals("another plan's event", PlanStatus.Running, vm.page.value.content.loaded!!.plan.status)

        // A step this view does not hold: the plan is read again.
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(PlanStatus.Running, steps + step("s4", 4)), emptyList()))
        calls.events.tryEmit(event(PlanUpsert(TestFixtures.P1, plan(PlanStatus.Running, emptyList()), steps.map { it.id } + "s4")))
        assertEquals(4, vm.page.value.content.loaded!!.stepTree.pulse.total)
    }

    @Test
    fun `it asks whether the engine's computer is on battery while the plan is launched, and follows it`() {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(PlanStatus.Drafting), emptyList()))
        val state = MutableStateFlow(client())
        val vm = view(state)
        assertFalse("not of a plan being defined", EnginePowerRef in calls.loaded)
        calls.events.tryEmit(event(PlanUpsert(TestFixtures.P1, plan(PlanStatus.Running, emptyList()), steps.map { it.id })))
        assertTrue(EnginePowerRef in calls.loaded)
        assertFalse(vm.onBattery.value)

        val engine = state.value.engines.single()
        state.value = ClientState(listOf(engine.copy(state = engine.state.copy(onBattery = true))))
        assertTrue(vm.onBattery.value)
    }

    @Test
    fun `a plan removed or archived while open leaves the view`() {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(), emptyList()))
        val vm = view()
        vm.openPlanStep("s2")
        calls.events.tryEmit(event(PlanRemoved(TestFixtures.P1, "p1")))
        assertEquals(Loadable.Loaded(null), vm.page.value.content)
        assertNull(vm.page.value.planStepId)

        val archived = view()
        calls.events.tryEmit(event(PlanUpsert(TestFixtures.P1, plan(PlanStatus.Archived, emptyList()), steps.map { it.id })))
        assertEquals(Loadable.Loaded(null), archived.page.value.content)

        calls.answers[RpcMethods.PlanGet.name] = { ActionResult.Failed(CallException.Remote("plan.get", RpcError(RpcErrorCode.NotFound, "no"))) }
        assertEquals(Loadable.Loaded(null), view().page.value.content)
    }

    @Test
    fun `the header starts, pauses and aborts the plan`() {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(), emptyList()))
        listOf(RpcMethods.PlanStart, RpcMethods.PlanPause, RpcMethods.PlanAbort).forEach { m -> calls.answers[m.name] = { ActionResult.Done(it) } }
        val vm = view()
        vm.run(PlanRunAction.Start)
        assertEquals(PlanStartParams("p1"), calls.calls.last().second)
        vm.run(PlanRunAction.Pause)
        assertEquals(PlanPauseParams("p1"), calls.calls.last().second)
        vm.abort()
        assertEquals(PlanAbortParams("p1"), calls.calls.last().second)
        assertFalse(vm.page.value.busy)
    }

    @Test
    fun `a decision the engine refuses shows its reason and the view stays`() = runTest(dispatcher) {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(), emptyList()))
        calls.answers[RpcMethods.PlanResume.name] = { refused("plan.resume", "Cannot resume it now") }
        val vm = view()
        val problems = mutableListOf<ActionProblem>()
        vm.problems.onEach { problems += it }.launchIn(backgroundScope)
        val before = vm.page.value
        vm.run(PlanRunAction.Resume)
        assertEquals(listOf(ActionProblem.Failed(EngineRefusal.Message("Cannot resume it now"))), problems)
        assertEquals(before, vm.page.value)
    }

    @Test
    fun `a plan with changes no review covers is integrated only once the person accepts it`() = runTest(dispatcher) {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(PlanStatus.Completed), emptyList()))
        val refusal = RpcError(RpcErrorCode.Conflict, "unreviewed", detail = Text(code = "plan_error_unreviewed", text = "unreviewed"))
        calls.answers[RpcMethods.PlanIntegrate.name] = { params ->
            if ((params as PlanIntegrateParams).acceptUnreviewed == true) ActionResult.Done(params) else ActionResult.Failed(CallException.Remote("plan.integrate", refusal))
        }
        val vm = view()
        val problems = mutableListOf<ActionProblem>()
        vm.problems.onEach { problems += it }.launchIn(backgroundScope)
        fun sent() = calls.calls.map { it.second }.filterIsInstance<PlanIntegrateParams>()

        vm.integrate()
        assertTrue(vm.page.value.asksUnreviewed)
        assertFalse(vm.page.value.busy)
        vm.answerUnreviewed(accept = false)
        assertFalse(vm.page.value.asksUnreviewed)
        assertEquals("cancelled, nothing else is sent", listOf(PlanIntegrateParams("p1")), sent())

        vm.integrate()
        vm.answerUnreviewed(accept = true)
        assertFalse(vm.page.value.asksUnreviewed)
        assertEquals(listOf(PlanIntegrateParams("p1"), PlanIntegrateParams("p1"), PlanIntegrateParams("p1", acceptUnreviewed = true)), sent())
        assertEquals("the question is no problem to report", emptyList<ActionProblem>(), problems)
    }

    @Test
    fun `the plans that share its folders are read again when one of them goes on`() {
        val other = PlanFolderOverlap(planId = "other", number = 2, title = "Photos", status = PlanStatus.Running, folders = listOf("web"))
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(PlanStatus.Drafting), listOf(other)))
        val vm = view()
        assertFalse(vm.page.value.content.loaded!!.canStart)
        fun reads() = calls.calls.count { it.first == RpcMethods.PlanGet.name }
        val otherPlan = plan(PlanStatus.Running, emptyList()).copy(id = "other")
        calls.events.tryEmit(event(PlanUpsert(TestFixtures.P1, otherPlan, emptyList())))
        assertEquals("it goes on as it was", 1, reads())

        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(PlanStatus.Drafting), emptyList()))
        calls.events.tryEmit(event(PlanUpsert(TestFixtures.P1, otherPlan.copy(status = PlanStatus.Merged), emptyList())))
        assertEquals(2, reads())
        assertTrue(vm.page.value.content.loaded!!.canStart)
    }
}
