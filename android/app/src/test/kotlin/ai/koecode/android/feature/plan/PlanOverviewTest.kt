// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanApproval
import ai.koecode.koewire.PlanDisk
import ai.koecode.koewire.PlanFolderOverlap
import ai.koecode.koewire.PlanOwnerKind
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.PlanWorktree
import ai.koecode.koewire.Text
import ai.koecode.testing.engine.domain.LongPlan
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** What the plan's screen says around its table: the header's action, what waits for the person, the notices and the data. */
class PlanOverviewTest {
    private val texts = TestPlanTexts.spanish

    private fun long(status: PlanStatus? = null, owner: PlanOwnerKind? = PlanOwnerKind.User, moment: LongPlan.Moment = LongPlan.Moment.Running): Plan {
        val plan = LongPlan.plan("p", moment, NOW)
        return plan.copy(status = status ?: plan.status, run = plan.run?.copy(owner = owner))
    }

    private val completed = long(moment = LongPlan.Moment.Completed)

    private fun Plan.cards() = waitingCards(StepTree.of(this))

    @Test
    fun `the header offers only what the status allows, and abort while launched`() {
        fun action(status: PlanStatus) = PlanRunAction.of(long(status))
        assertEquals(PlanRunAction.Start, action(PlanStatus.Drafting))
        assertEquals(PlanRunAction.Pause, action(PlanStatus.Running))
        assertEquals(PlanRunAction.Pause, action(PlanStatus.NeedsAttention))
        assertEquals(PlanRunAction.Resume, action(PlanStatus.Paused))
        for (done in listOf(PlanStatus.Merged, PlanStatus.Aborted, PlanStatus.Archived)) assertNull(action(done))
        val launched = listOf(PlanStatus.Running, PlanStatus.Paused, PlanStatus.NeedsAttention)
        for (status in launched) assertTrue(PlanView(long(status)).canAbort)
        for (status in listOf(PlanStatus.Drafting, PlanStatus.Completed, PlanStatus.Merged)) assertFalse(PlanView(long(status)).canAbort)
    }

    @Test
    fun `a completed plan has one way to be integrated, its card or the header of one of Koe's`() {
        for (owner in listOf(PlanOwnerKind.User, PlanOwnerKind.Session, PlanOwnerKind.Koe, null)) {
            val plan = completed.copy(run = completed.run?.copy(owner = owner))
            val inCard = plan.cards().any { it is WaitingCard.Integrate }
            val inHeader = PlanRunAction.of(plan) == PlanRunAction.Integrate
            assertTrue("$owner", inCard != inHeader)
            assertEquals("$owner", owner == PlanOwnerKind.Koe, inHeader)
        }
        assertEquals("Hecho y revisado: te toca integrarlo", texts.cardTitle(completed.cards().single()))
        assertEquals("Hecho: te toca integrarlo", texts.cardTitle(completed.copy(unreviewed = true).cards().single()))
    }

    @Test
    fun `a stop that waits for the person has a card with its block, its cause and what its button opens`() {
        val card = long().cards().single() as WaitingCard.Stop
        assertEquals(LongPlan.id(LongPlan.CONTRACT), card.node.id)
        assertEquals("Bloque 4 · La web, con la misma búsqueda y las mismas colecciones: contrato por aprobar", texts.cardTitle(card))
        assertEquals("Revisar contrato", texts.cardButton(card.stop))
        assertEquals("espera desde hace 2 h 32 min", texts.waitingSince(card.node.elapsed(NOW)!!.millis))
        assertEquals("a plan of Koe's", emptyList<WaitingCard>(), long(owner = PlanOwnerKind.Koe).cards())
        assertTrue(long(owner = PlanOwnerKind.Koe).needsKoe)
        assertFalse(long().needsKoe)
        assertEquals("one that ended", emptyList<WaitingCard>(), long(PlanStatus.Aborted).cards())
    }

    @Test
    fun `the button of a card says what there is to do`() {
        fun button(reason: PlanStopReason, approval: PlanApproval? = null) =
            texts.cardButton(PlanStop(reason = reason, text = Text(code = "plan_stop_cannot", text = "It stopped"), at = 0, approval = approval))
        assertEquals("Responder", button(PlanStopReason.Question))
        assertEquals("Revisar contrato", button(PlanStopReason.Approval, PlanApproval.ChangedContract))
        assertEquals("Revisar", button(PlanStopReason.Approval, PlanApproval.Checkpoint))
        for (reason in listOf(PlanStopReason.Cannot, PlanStopReason.CutOff, PlanStopReason.Agent, PlanStopReason.Git, PlanStopReason.Rounds, PlanStopReason.Growth)) {
            assertEquals("$reason", "Revisar", button(reason))
        }
    }

    @Test
    fun `the facts say how far the plan is and, once reviewed, how often something was corrected`() {
        val running = long()
        assertEquals("Lleva 10 h 20 min", texts.planElapsed(running.elapsed(NOW)!!))
        assertNull(running.correctionRounds(StepTree.of(running)))
        assertEquals("27 de 42 pasos", texts.settled(StepTree.of(running).pulse))
        assertTrue(texts.planElapsed(completed.elapsed(NOW)!!).startsWith("Tardó "))
        val rounds = completed.correctionRounds(StepTree.of(completed))!!
        assertEquals("Todo revisado · $rounds ronda de corrección", texts.allReviewed(rounds))
        assertEquals("Todo revisado", texts.allReviewed(0))
        assertNull(completed.copy(unreviewed = true).let { it.correctionRounds(StepTree.of(it)) })
    }

    @Test
    fun `a plan whose folders a launched one holds says so and is not launched`() {
        val holder = overlap("Las fotos", PlanStatus.Running)
        val blocked = PlanView(long(PlanStatus.Drafting), listOf(holder))
        assertEquals(listOf(PlanNotice.Blocked(holder)), blocked.notices())
        assertFalse(blocked.canStart)
        assertEquals("No se puede lanzar mientras el plan «Las fotos» (En marcha) trabaje en web, app", texts.notice(blocked.notices().single()) { "" })

        val completed = overlap("Las fotos", PlanStatus.Completed)
        val free = PlanView(long(PlanStatus.Drafting), listOf(completed))
        assertEquals(listOf(PlanNotice.Unintegrated(completed)), free.notices())
        assertTrue(free.canStart)
        assertEquals("one at work only minds what is still to integrate", emptyList<PlanNotice>(), long().notices(listOf(holder)))
        assertEquals(emptyList<PlanNotice>(), long(PlanStatus.Completed).notices(listOf(completed)))
        assertFalse(PlanView(long(PlanStatus.Drafting).copy(steps = emptyList())).canStart)
    }

    @Test
    fun `it tells the disk it waits for or is paused by, and how long the computer slept`() {
        fun notices(status: PlanStatus, waiting: Boolean?, need: Long? = 8) =
            long(status).let { it.copy(run = it.run?.copy(disk = PlanDisk(usedBytes = 1, freeBytes = 5, minFreeBytes = 2, waiting = waiting, needBytes = need))) }
                .notices(emptyList()).map { texts.notice(it) { bytes -> "$bytes GB" } }
        val waits = "Esperando disco: el siguiente paso necesita unos 8 GB y hay 5 GB libres (se reservan 2 GB). Empezará cuando termine otra compilación."
        assertEquals(listOf(waits), notices(PlanStatus.Running, waiting = true))
        assertEquals(
            listOf("Pausado por falta de disco: hay 5 GB libres y una compilación necesita unos 8 GB además de los 2 GB reservados. Libera espacio y reanúdalo."),
            notices(PlanStatus.Paused, waiting = null),
        )
        assertEquals(emptyList<String>(), notices(PlanStatus.Running, waiting = null))
        assertEquals(emptyList<String>(), notices(PlanStatus.Paused, waiting = true))
        assertEquals(emptyList<String>(), notices(PlanStatus.Paused, waiting = null, need = null))

        assertEquals(listOf(PlanNotice.Slept(3_600_000)), long().copy(sleepMs = 3_600_000).notices(emptyList()))
        assertEquals(emptyList<PlanNotice>(), long().copy(sleepMs = 59_999).notices(emptyList()))
    }

    @Test
    fun `a plan that goes on warns that the engine's computer is on battery`() {
        assertEquals(listOf(PlanNotice.OnBattery), long().notices(emptyList(), onBattery = true))
        assertEquals(
            "El equipo de este motor va con batería: si se duerme, el plan se detiene hasta que despierte.",
            texts.notice(PlanNotice.OnBattery) { "" },
        )
        for (status in listOf(PlanStatus.Drafting, PlanStatus.Paused, PlanStatus.Completed)) {
            assertEquals("$status", emptyList<PlanNotice>(), long(status).notices(emptyList(), onBattery = true))
        }
        assertEquals(emptyList<PlanNotice>(), long().notices(emptyList(), onBattery = false))
    }

    @Test
    fun `the plan's data says its branch, its worktrees, its agents and the cost, and leaves out what was not told`() {
        val rows = texts.moreData(long()).associate { it.label to it.value }
        assertEquals(listOf("Rama", "Worktrees", "Agentes", "Coste (según los agentes)"), rows.keys.toList())
        assertEquals("plan/21-biblioteca-en-todos-los-dispositivos", rows["Rama"])
        assertEquals("3: el del plan y uno por cada bloque en paralelo", rows["Worktrees"])
        assertEquals("29, con 11 h 07 min de agente y 1.682 turnos", rows["Agentes"])
        assertEquals("62,06 USD", rows["Coste (según los agentes)"])
        assertEquals("1,234.50 USD", TestPlanTexts.english.cost(1_234_500_000))

        fun worktrees(run: PlanRunInfo?) = texts.moreData(long().copy(run = run)).firstOrNull { it.label.startsWith("Worktree") }
        val repository = PlanWorktree(repoRoot = "/r", path = "/w")
        assertEquals(PlanDatum("Worktree", "El del plan"), worktrees(PlanRunInfo(branch = "b", worktrees = listOf(repository))))
        assertEquals("2: uno por repositorio", worktrees(PlanRunInfo(branch = "b", worktrees = listOf(repository, repository)))?.value)

        val bare = long().copy(run = null, spend = long().spend?.copy(usage = null))
        assertEquals(listOf(PlanDatum("Agentes", "29")), texts.moreData(bare))
        assertEquals(emptyList<PlanDatum>(), texts.moreData(bare.copy(spend = null)))
    }

    private fun overlap(title: String, status: PlanStatus) =
        PlanFolderOverlap(planId = "other", number = 3, title = title, status = status, folders = listOf("web", "app"))

    private companion object {
        const val NOW = 1_800_000_000_000L
    }
}
