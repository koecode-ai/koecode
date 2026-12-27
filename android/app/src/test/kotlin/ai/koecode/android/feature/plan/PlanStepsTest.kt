// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.connection.CallException
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanAnswerStepParams
import ai.koecode.koewire.PlanGetResult
import ai.koecode.koewire.PlanIntegrateParams
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanSkipStepParams
import ai.koecode.koewire.PlanOwnerKind
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepParams
import ai.koecode.koewire.PlanStepResult
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopAnswer
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.PlanSummary
import ai.koecode.koewire.PlanUpsert
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.testing.engine.domain.LongPlan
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

/** A plan on the phone: its tree, what its header counts, its picker card and the answers it sends. */
@OptIn(ExperimentalCoroutinesApi::class)
class PlanStepsTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val calls = FakeEngineCalls()

    private fun step(
        id: String,
        number: Long,
        parent: String? = null,
        status: PlanStepStatus = PlanStepStatus.Pending,
        kind: PlanStepKind = PlanStepKind.Work,
        mode: PlanStepMode = PlanStepMode.Serial,
        stop: PlanStop? = null,
        planner: Boolean = false,
    ) = PlanStep(
        id = id, number = number, parentId = parent, title = "Step $number", kind = kind, mode = mode, dependsOn = emptyList(),
        checkpoint = false, planner = planner, workspace = false, auto = false, stop = stop, status = status,
    )

    private val question = PlanStop(reason = PlanStopReason.Question, text = Text(code = "plan_step_question", text = "Which one?"), at = 0)

    /** #1 in series holds #2 (done) and #3 in parallel, which holds #4 (running) and #5 (stopped); #6 waits. */
    private val steps = listOf(
        step("s1", 1, status = PlanStepStatus.Running),
        step("s2", 2, parent = "s1", status = PlanStepStatus.Done, kind = PlanStepKind.Contract),
        step("s3", 3, parent = "s1", status = PlanStepStatus.Running, mode = PlanStepMode.Parallel),
        step("s4", 4, parent = "s3", status = PlanStepStatus.Running),
        step("s5", 5, parent = "s3", status = PlanStepStatus.Stopped, stop = question),
        step("s6", 6, status = PlanStepStatus.Skipped, planner = true),
    )

    private fun plan(status: PlanStatus = PlanStatus.NeedsAttention, steps: List<PlanStep>? = this.steps) = Plan(
        id = "p1", projectId = TestFixtures.P1, number = 1, title = "Payments", goal = "", status = status,
        createdAt = 0, steps = steps,
    )

    private fun view() = PlanViewModel(
        MutableStateFlow(ClientState(listOf(TestFixtures.engine("e1")))),
        calls, "e1", TestFixtures.P1, "p1",
    )

    @Test
    fun `the tree comes from the flat list, each step under its holder`() {
        val tree = PlanView(plan()).stepTree
        assertEquals(listOf(0, 1, 1, 2, 2, 0), tree.nodes.map { it.depth })
        assertEquals(listOf(true, false, true, false, false, false), tree.nodes.map { it.holdsSteps })
        assertEquals(
            listOf(StepType.Block, StepType.Contract, StepType.Parallel, StepType.Work, StepType.Work, StepType.Planner),
            tree.nodes.map { it.type },
        )
        // A step whose holder is not in the plan goes to the top, never dropped.
        assertEquals(listOf("s9"), StepTree.of(plan(steps = listOf(step("s9", 9, parent = "gone")))).nodes.map { it.id })
        // A plan with no steps yet has an empty tree, and is not launched.
        assertEquals(0, PlanView(plan(steps = null)).stepTree.nodes.size)
        assertEquals(0, PlanView(plan(steps = emptyList())).stepTree.nodes.size)
        assertFalse(PlanView(plan(PlanStatus.Drafting, steps = emptyList())).hasSteps)
        assertFalse(PlanView(plan(PlanStatus.Drafting, steps = null)).hasSteps)
        assertTrue(PlanView(plan(PlanStatus.Drafting)).hasSteps)
    }

    @Test
    fun `the header counts every step settled, the stopped ones and those at work`() {
        assertEquals(PlanPulse(done = 2, total = 6, waiting = 1, working = 1), PlanView(plan()).stepTree.pulse)
        // With the plan paused a started step is on hold, and nothing is at work.
        val paused = PlanView(plan(PlanStatus.Paused)).stepTree
        assertEquals(0, paused.pulse.working)
        assertEquals(StepState.Paused, paused.node("s4")!!.state)
    }

    @Test
    fun `the plan's owner answers for its stops, also after an upsert`() {
        fun owned(owner: PlanOwnerKind?) = plan().copy(run = PlanRunInfo(branch = "b", worktrees = emptyList(), owner = owner))
        val view = PlanView(owned(PlanOwnerKind.User))
        assertEquals(1, view.stepTree.pulse.waiting)
        val given = view.applying(owned(PlanOwnerKind.Koe).copy(steps = emptyList()), steps.map { it.id })!!
        assertEquals(0, given.stepTree.pulse.waiting)
        assertEquals(StopWaiter.Koe, given.stepTree.node("s5")!!.waitsFor)
        val back = given.applying(owned(null).copy(steps = emptyList()), steps.map { it.id })!!
        assertEquals(StopWaiter.Person, back.stepTree.node("s5")!!.waitsFor)
    }

    @Test
    fun `the blocks start folded and stay as they were left when the plan changes, and unfolding them reads nothing`() {
        val long = LongPlan.plan(TestFixtures.P1, LongPlan.Moment.Running, 1_800_000_000_000L).copy(id = "p1")
        calls.answer(RpcMethods.PlanGet, PlanGetResult(long, emptyList()))
        val vm = view()
        fun tree() = vm.page.value.content.loaded!!.stepTree
        fun rows() = vm.page.value.folding.rows(tree()).map { it.step.number }
        val folded = listOf(1L, 10L, 20L, 28L, 35L, 39L, 44L)
        assertEquals(folded, rows())
        vm.toggleBlock(tree().node(LongPlan.id(10))!!)
        val unfolded = listOf(1L, 10L, 11L, 12L, 14L, 15L, 16L, 17L, 21L, 22L, 23L, 24L, 25L, 13L, 18L, 19L, 20L, 28L, 35L, 39L, 44L)
        assertEquals(unfolded, rows())

        val piece = long.steps!!.first { it.number == 33L }.copy(status = PlanStepStatus.Done)
        calls.events.tryEmit(SessionEvent.Event(Frame(PlanUpsert(TestFixtures.P1, long.copy(steps = listOf(piece)), long.steps!!.map { it.id }), 5)))
        assertEquals(PlanStepStatus.Done, tree().node(piece.id)!!.step.status)
        assertEquals(unfolded, rows())

        vm.toggleAllBlocks()
        assertEquals(long.steps!!.size, rows().size)
        vm.toggleAllBlocks()
        assertEquals(folded, rows())
        assertEquals(listOf("plan.get"), calls.names())
        vm.toggleBlock(tree().node(LongPlan.id(10))!!)

        // The detail of a piece unfolds the block it is in; what was unfolded stays so when it closes.
        vm.openPlanStep(piece.id)
        assertTrue(33L in rows())
        vm.openPlanStep(null)
        assertTrue(33L in rows() && 14L in rows())
    }

    @Test
    fun `an upsert merges the steps that changed, and one naming an unknown step asks to read again`() {
        val view = PlanView(plan())
        val answered = steps[4].copy(status = PlanStepStatus.Running, stop = null)
        val applied = view.applying(plan(PlanStatus.Running, listOf(answered)), steps.map { it.id })!!
        assertEquals(steps.map { it.id }, applied.plan.steps!!.map { it.id })
        assertEquals(PlanStepStatus.Running, applied.plan.steps!!.first { it.id == "s5" }.status)
        assertEquals(steps[0], applied.plan.steps!!.first())
        assertNull(view.applying(plan(steps = emptyList()), steps.map { it.id } + "s7"))
    }

    @Test
    fun `a card in the picker shows the steps done of all`() {
        fun summary(steps: Long? = null, done: Long? = null) = PlanSummary(
            id = "p", projectId = TestFixtures.P1, number = 1, title = "P", status = PlanStatus.Running, createdAt = 0,
            stepCount = steps, doneStepCount = done,
        )
        assertEquals(PlanProgress(3, 9), PlanProgress.of(summary(steps = 9, done = 3)))
        assertEquals(PlanProgress(0, 4), PlanProgress.of(summary(steps = 4)))
        assertNull(PlanProgress.of(summary()))
        assertNull(PlanProgress.of(summary(steps = 0, done = 0)))
    }

    @Test
    fun `a step is read in full when it opens, with whose contract it writes, and again when the plan changes it`() {
        val long = LongPlan.plan(TestFixtures.P1, LongPlan.Moment.Running, 1_800_000_000_000L).copy(id = "p1")
        calls.answer(RpcMethods.PlanGet, PlanGetResult(long, emptyList()))
        var problem: ActionResult<PlanStepResult>? = null
        calls.answers[RpcMethods.PlanStep.name] = { params ->
            problem ?: ActionResult.Done(PlanStepResult(LongPlan.full(long.steps!!.first { it.id == (params as PlanStepParams).stepId })))
        }
        val vm = view()
        fun asked() = calls.calls.map { it.second }.filterIsInstance<PlanStepParams>().map { it.stepId }
        fun outcome() = vm.page.value.let { StepOutcome.of(it.reading, it.listing!!) }
        val contract = LongPlan.id(LongPlan.CONTRACT)
        val block = LongPlan.id(35)

        vm.openPlanStep(contract)
        assertEquals(listOf(contract, block), asked())
        assertEquals(4, (outcome() as StepOutcome.Read).contract!!.criteria.size)
        vm.editAnswer(contract) { it.copy(draft = "a") }
        vm.openPlanStep(null)
        vm.openPlanStep(contract)
        assertEquals("what was read of it as it is still counts", 2, asked().size)
        assertEquals("and what was written stays", "a", vm.page.value.form(contract).draft)

        // The plan lists it differently: it is read again and, when it fails, asked again.
        problem = ActionResult.NotConnected
        val stopped = long.steps!!.first { it.id == contract }
        val changed = PlanUpsert(TestFixtures.P1, long.copy(steps = listOf(stopped.copy(title = "Other"))), long.steps!!.map { it.id })
        calls.events.tryEmit(SessionEvent.Event(Frame(changed, 5)))
        assertEquals(3, asked().size)
        assertEquals(StepOutcome.Failed(ActionProblem.NotConnected), outcome())
        problem = null
        vm.retryStep()
        assertTrue(outcome() is StepOutcome.Read)
        assertEquals(5, asked().size)

        vm.openPlanStep("gone")
        assertNull(vm.page.value.listing)
    }

    @Test
    fun `a stopped step is answered with or without a text, and a refusal keeps what was written`() = runTest(dispatcher) {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(), emptyList()))
        val refused = ActionResult.Failed(CallException.Remote("plan.answer_step", RpcError(RpcErrorCode.Conflict, "Not now")))
        calls.answers[RpcMethods.PlanAnswerStep.name] = { refused }
        calls.answers[RpcMethods.PlanSkipStep.name] = { ActionResult.Done(it) }
        val vm = view()
        val problems = mutableListOf<ActionProblem>()
        vm.problems.onEach { problems += it }.launchIn(backgroundScope)
        fun sent() = calls.calls.map { it.second }.filter { it is PlanAnswerStepParams || it is PlanSkipStepParams }

        vm.openPlanStep("s5")
        vm.answerStep("s5", PlanStopAnswer.Text, null)
        assertEquals("nothing is written", emptyList<Any>(), sent())
        vm.editAnswer("s5") { it.write(question, null).copy(draft = " The confirmed one ") }
        vm.answerStep("s5", PlanStopAnswer.Text, null)
        assertEquals(listOf(ActionProblem.Failed(EngineRefusal.Message("Not now"))), problems)
        assertEquals(" The confirmed one ", vm.page.value.form("s5").draft)

        calls.answers[RpcMethods.PlanAnswerStep.name] = { ActionResult.Done(it) }
        vm.answerStep("s5", PlanStopAnswer.Text, null)
        val answer = PlanAnswerStepParams(planId = "p1", stepId = "s5", answer = "The confirmed one")
        assertEquals(listOf(answer, answer), sent())
        assertEquals(StopForm(taken = question), vm.page.value.form("s5"))
        vm.answerStep("s5", PlanStopAnswer.AsIs, null)
        vm.answerStep("s5", PlanStopAnswer.Skip, null)
        assertEquals("the same stop is answered once", 2, sent().size)

        // A step that is not stopped can only be skipped.
        vm.answerStep("s4", PlanStopAnswer.AsIs, null)
        vm.answerStep("s4", PlanStopAnswer.Skip, null)
        assertEquals(PlanSkipStepParams(planId = "p1", stepId = "s4"), sent().last())
        assertEquals(3, sent().size)
    }

    @Test
    fun `it goes on without a text, and a completed plan is integrated`() {
        calls.answer(RpcMethods.PlanGet, PlanGetResult(plan(), emptyList()))
        listOf(RpcMethods.PlanAnswerStep, RpcMethods.PlanIntegrate).forEach { m -> calls.answers[m.name] = { ActionResult.Done(it) } }
        val vm = view()
        vm.answerStep("s5", PlanStopAnswer.AsIs, null)
        assertEquals(PlanAnswerStepParams(planId = "p1", stepId = "s5", answer = null), calls.calls.last().second)
        vm.run(PlanRunAction.Integrate)
        assertEquals(PlanIntegrateParams(planId = "p1"), calls.calls.last().second)
    }
}
