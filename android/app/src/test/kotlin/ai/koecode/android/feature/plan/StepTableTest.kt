// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanApproval
import ai.koecode.koewire.PlanFindingCounts
import ai.koecode.koewire.PlanOwnerKind
import ai.koecode.koewire.PlanReadyReason
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepMetrics
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.Text
import ai.koecode.testing.engine.domain.LongPlan
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** What each row of the plan's table says and draws, over a long invented plan ([LongPlan]) and over the cases it has not. */
class StepTableTest {
    private val texts = TestPlanTexts.spanish

    @Test
    fun readyReason() {
        assertEquals("El equipo va muy cargado. Empezará solo", texts.state(StepState.Ready, PlanReadyReason.Load))
        assertEquals(texts.state(StepState.Ready), texts.state(StepState.Ready, PlanReadyReason.Unknown("later")))
    }

    private fun long(moment: LongPlan.Moment = LongPlan.Moment.Running, status: PlanStatus? = null, owner: PlanOwnerKind? = PlanOwnerKind.User): Plan {
        val plan = LongPlan.plan("p", moment, NOW)
        return plan.copy(status = status ?: plan.status, run = plan.run?.copy(owner = owner))
    }

    private fun StepTree.number(number: Long) = nodes.single { it.step.number == number }

    private fun step(number: Long, kind: PlanStepKind = PlanStepKind.Work, status: PlanStepStatus = PlanStepStatus.Done, stop: PlanStop? = null) = PlanStep(
        id = "s$number", number = number, title = "Step $number", kind = kind, mode = PlanStepMode.Serial, dependsOn = emptyList(), checkpoint = false,
        planner = false, workspace = false, auto = false, status = status, stop = stop, startedAt = 0, finishedAt = 60_000L.takeIf { status == PlanStepStatus.Done },
    )

    private fun node(step: PlanStep, owner: PlanOwnerKind? = null) = StepTree.of(
        Plan(
            id = "p1", projectId = "p", number = 1, title = "", goal = "", status = PlanStatus.NeedsAttention, createdAt = 0, steps = listOf(step), run = PlanRunInfo(branch = "b", worktrees = emptyList(), owner = owner),
        ),
    ).nodes.single()

    private fun stop(reason: PlanStopReason, approval: PlanApproval? = null) =
        PlanStop(reason = reason, text = Text(code = "plan_stop_cannot", text = "It stopped"), at = 0, approval = approval)

    @Test
    fun `the layout is chosen by the width of the table`() {
        assertEquals(
            listOf(StepTableLayout.Narrow, StepTableLayout.Medium, StepTableLayout.Medium, StepTableLayout.Wide),
            listOf(559, 560, 863, 864).map { StepTableLayout.of(it.dp) },
        )
    }

    /** What the state leaves the title, the step's indent included. */
    private fun columns(width: Int, fontScale: Float = 1f, model: Int = 110, status: Int = 80) =
        StepTableColumns(StepTableLayout.of(width.dp), width.dp, fontScale, model.dp, status.dp)

    @Test
    fun `the state and model take their measured widths before the title gets the rest`() {
        assertEquals(80.dp, columns(864).status)
        assertEquals(110.dp, columns(864).model)
        assertEquals(0.dp, columns(863).model)
        assertEquals(240.dp, columns(864, model = 1000, status = 240).status)
        assertEquals(212.dp, columns(864, model = 1000, status = 240).model)
        assertEquals(150.dp, columns(700, fontScale = 1.25f).time)
        assertEquals(columns(700, fontScale = 1.3f).time, columns(700, fontScale = 2f).time)
    }

    @Test
    fun `a long plan loses no step, and folded it is its blocks`() {
        val plan = long()
        val tree = StepTree.of(plan)
        assertTrue(tree.nodes.size > 40)
        assertEquals(plan.steps!!.map { it.id }.toSet(), tree.nodes.map { it.id }.toSet())
        assertEquals("33 en 5 bloques", texts.size(tree.size))
        assertEquals("33 in 5 blocks", TestPlanTexts.english.size(tree.size))
        assertEquals(listOf(1L, 10L, 20L, 28L, 35L, 39L, 44L), StepFolding().rows(tree).map { it.step.number })
    }

    @Test
    fun `only the steps an agent works on have an activity indicator, and none while the plan is paused`() {
        val tree = StepTree.of(long())
        fun turning(tree: StepTree) = tree.nodes.filter { StepIcon.of(it) == StepIcon.Working }.map { it.step.number }
        assertEquals("the piece at work, not its construction nor its block", listOf(33L), turning(tree))
        assertEquals(1, tree.pulse.working)
        assertEquals(StepIcon.Pending, StepIcon.of(tree.number(30)))

        // A second agent, on a step of the plan itself.
        val two = long().let { plan -> plan.copy(steps = plan.steps!!.map { if (it.number == 44L) it.copy(status = PlanStepStatus.Running, startedAt = NOW) else it }) }
        assertEquals(listOf(33L, 44L), turning(StepTree.of(two)))

        val paused = StepTree.of(two.copy(status = PlanStatus.Paused))
        assertEquals(emptyList<Long>(), turning(paused))
        for (number in listOf(33L, 44L)) {
            val node = paused.number(number)
            assertEquals(StepIcon.OnHold, StepIcon.of(node))
            assertEquals(StepRowText(listOf(StepRowText.Piece("En pausa"))), texts.row(node))
            assertNull(node.elapsed(NOW))
        }
        assertEquals("2 de 3 piezas · en pausa", texts.row(paused.number(30))!!.text)
    }

    @Test
    fun `a row says whom it waits for, and only the person's is orange`() {
        val person = StepTree.of(long())
        assertEquals(StepRowText(listOf(StepRowText.Piece("Por aprobar", StepRowText.Tone.Waiting))), texts.row(person.number(LongPlan.CONTRACT)))
        assertEquals(StepIcon.Waits, StepIcon.of(person.number(LongPlan.CONTRACT)))
        assertEquals("0 de 3 · te espera", texts.row(person.number(35))!!.text)
        assertEquals(1, person.pulse.waiting)
        assertNull("what runs at the same time says it in its rows", texts.row(person.number(20)))

        val koe = StepTree.of(long(owner = PlanOwnerKind.Koe))
        assertEquals(StepRowText(listOf(StepRowText.Piece("Espera a Koe"))), texts.row(koe.number(LongPlan.CONTRACT)))
        assertEquals(StepIcon.Koe, StepIcon.of(koe.number(LongPlan.CONTRACT)))
        assertEquals("0 de 3", texts.row(koe.number(35))!!.text)
        assertEquals(0, koe.pulse.waiting)

        // A session's, and one whose owner the engine does not tell: the person's.
        for (owner in listOf(PlanOwnerKind.Session, null)) assertEquals(person.pulse, StepTree.of(long(owner = owner)).pulse)
    }

    @Test
    fun `every other stop says that it waits for the person`() {
        val reasons = listOf(
            PlanStopReason.Question, PlanStopReason.Cannot, PlanStopReason.CutOff, PlanStopReason.Agent, PlanStopReason.Git,
            PlanStopReason.Ownership, PlanStopReason.Growth,
        )
        for (reason in reasons) assertEquals("Te espera", texts.row(node(step(1, status = PlanStepStatus.Stopped, stop = stop(reason))))!!.text)
        val changed = stop(PlanStopReason.Approval, PlanApproval.ChangedContract)
        assertEquals("Por aprobar", texts.row(node(step(1, status = PlanStepStatus.Stopped, stop = changed)))!!.text)
        val checkpoint = stop(PlanStopReason.Approval, PlanApproval.Checkpoint)
        assertEquals("Te espera", texts.row(node(step(1, status = PlanStepStatus.Stopped, stop = checkpoint)))!!.text)
    }

    @Test
    fun `a review says its verdict and what it found, from the list alone`() {
        val tree = StepTree.of(long())
        assertEquals(
            listOf(StepRowText.Piece("Pasa", StepRowText.Tone.Good), StepRowText.Piece("2 notas")),
            texts.row(tree.number(9))!!.pieces,
        )
        assertEquals(
            listOf(StepRowText.Piece("No pasa", StepRowText.Tone.Bad), StepRowText.Piece("2 bloqueantes"), StepRowText.Piece("1 nota")),
            texts.row(tree.number(LongPlan.FAILED_REVIEW))!!.pieces,
        )

        val judged = step(1, PlanStepKind.Review).copy(metrics = PlanStepMetrics(agents = 1, findings = PlanFindingCounts(blocking = 1, notes = 0, preexisting = 1)))
        assertEquals("No pasa · 1 bloqueante · 1 preexistente", texts.row(node(judged))!!.text)
        // Of a contract that changed since: neither one thing nor the other, and in gray.
        val outdated = judged.copy(metrics = judged.metrics!!.copy(outdated = true))
        assertEquals(listOf(StepRowText.Piece("Caducada")), texts.row(node(outdated))!!.pieces)
        // Being judged again: what it carries is still the verdict before.
        val again = judged.copy(status = PlanStepStatus.Running, finishedAt = null)
        assertEquals("Trabajando", texts.row(node(again))!!.text)
        // Out of rounds, it stops with its findings.
        val rounds = judged.copy(status = PlanStepStatus.Stopped, finishedAt = null, stop = stop(PlanStopReason.Rounds))
        assertEquals("No pasa · 1 bloqueante · 1 preexistente · te espera", texts.row(node(rounds))!!.text)
    }

    @Test
    fun `on a phone only what the icon does not say is written`() {
        val tree = StepTree.of(long())
        for (number in listOf(2L, 33L, 34L)) assertTrue("$number", texts.row(tree.number(number))!!.repeatsIcon)
        for (number in listOf(1L, 30L, 9L, LongPlan.CONTRACT)) assertFalse("$number", texts.row(tree.number(number))!!.repeatsIcon)
        assertEquals("2 de 3 piezas", texts.row(tree.number(30))!!.text)
    }

    @Test
    fun `the times of the rows`() {
        val tree = StepTree.of(long())
        fun time(number: Long) = tree.number(number).elapsed(NOW)?.let(texts::elapsed)
        assertEquals("3 h 45 min", time(1))
        assertEquals("lleva 31 min", time(33))
        assertEquals("hace 2 h 32 min", time(LongPlan.CONTRACT))
        assertEquals("in course, although a step inside waits", "lleva 2 h 54 min", time(35))
        assertNull(time(34))
    }

    @Test
    fun `an agent is named, with how many there were`() {
        val tree = StepTree.of(long())
        assertEquals(StepAgent("claude_code", 2, "claude-opus-5-5"), StepAgent.of(tree.number(3)))
        assertEquals("Claude Code, 2 agentes", texts.agents("Claude Code", 2))
        assertEquals("Claude Code", texts.agents("Claude Code", 1))
        val atWork = StepAgent("claude_code", 1, null, modelIsPlanned = true)
        assertEquals("at work, its model is not told yet", atWork, StepAgent.of(tree.number(33)))
        val toCome = StepAgent("claude_code", 0, null, isPlanned = true, modelIsPlanned = true)
        assertEquals("what it is to run on", toCome, StepAgent.of(tree.number(34)))
        assertEquals("Predeterminado", texts.model(toCome))
        assertEquals("Previsto: Claude Code · Predeterminado", texts.agentLine(toCome, "Claude Code"))
        assertEquals("Claude Code · Previsto: Predeterminado", texts.agentLine(atWork, "Claude Code"))
        assertEquals("Claude Code · Opus 5.5", texts.agentLine(StepAgent("claude_code", 1, "Opus 5.5"), "Claude Code"))
        assertEquals("gpt-5.2", texts.model(toCome.copy(model = "gpt-5.2")))
        assertNull(StepAgent.of(tree.number(1)))
    }

    private companion object {
        const val NOW = 1_800_000_000_000L
    }
}
