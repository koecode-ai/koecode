// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanApproval
import ai.koecode.koewire.PlanContract
import ai.koecode.koewire.PlanFinding
import ai.koecode.koewire.PlanFindingCounts
import ai.koecode.koewire.PlanFindingKind
import ai.koecode.koewire.PlanOwnerKind
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStepVerdict
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopAnswer
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.Text
import ai.koecode.testing.engine.domain.LongPlan
import java.time.LocalDate
import java.time.ZoneOffset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** What a step's screen says and offers, over the long invented plan ([LongPlan]). */
class StepDetailTest {
    private val texts = TestPlanTexts.spanish

    private fun plan(
        status: PlanStatus? = null,
        owner: PlanOwnerKind? = PlanOwnerKind.User,
        moment: LongPlan.Moment = LongPlan.Moment.Running,
        change: (PlanStep) -> PlanStep = { it },
    ): Plan {
        val plan = LongPlan.plan("p", moment, NOW)
        return plan.copy(status = status ?: plan.status, run = plan.run?.copy(owner = owner), steps = plan.steps?.map(change))
    }

    private fun tree(change: (PlanStep) -> PlanStep = { it }) = StepTree.of(plan(change = change))

    private fun StepTree.number(number: Long) = node(LongPlan.id(number))!!

    private fun stop(reason: PlanStopReason, approval: PlanApproval? = null, answers: List<PlanStopAnswer>? = null) =
        PlanStop(reason = reason, text = Text(code = "plan_stop_cannot", text = "It stopped"), at = NOW, approval = approval, answers = answers)

    private val contract = LongPlan.full(tree().number(35).step).contract!!

    // --- Where and what it is ---

    @Test
    fun `a step says where it is`() {
        val tree = tree()
        fun path(number: Long) = tree.path(tree.number(number)).map { it.number }
        assertEquals("a block of the plan", emptyList<Long>(), path(1))
        assertEquals(listOf(1L), path(2))
        assertEquals("a piece, also the step that was split", listOf(1L, 3L), path(5))
        assertEquals("not the parallel step that holds its block", listOf(35L), path(36))
        assertEquals("#36 · Bloque 4 · La web, con la misma búsqueda y las mismas colecciones", texts.place(tree.number(36), tree))
        assertEquals("#44", texts.place(tree.number(44), tree))
    }

    @Test
    fun `the badge says the state, and whom a stop waits for`() {
        val tree = tree()
        fun badge(number: Long) = texts.badge(tree.number(number))
        assertEquals("Por aprobar", badge(LongPlan.CONTRACT))
        assertEquals("a block by a step inside it", "Te espera", badge(35))
        assertEquals("No pasa", badge(LongPlan.FAILED_REVIEW))
        assertEquals("a review that passed is done", "Hecho", badge(9))
        assertEquals("Trabajando", badge(33))
        assertEquals("Pendiente", badge(44))
        assertEquals("Espera a Koe", texts.badge(StepTree.of(plan(owner = PlanOwnerKind.Koe)).number(LongPlan.CONTRACT)))
        val outdated = tree { if (it.number == 9L) it.copy(metrics = it.metrics?.copy(outdated = true)) else it }
        assertEquals("Caducada", texts.badge(outdated.number(9)))
        assertEquals("En pausa", texts.badge(StepTree.of(plan(PlanStatus.Paused)).number(33)))
    }

    @Test
    fun `the time of a stopped step ends where it stopped, and since then it waits`() {
        val tree = tree()
        assertEquals(StepTimes(PlanElapsed.Took(22 * MINUTE), 152 * MINUTE), tree.number(LongPlan.CONTRACT).times(NOW))
        assertEquals(StepTimes(PlanElapsed.Took(14 * MINUTE), null), tree.number(2).times(NOW))
        assertEquals(StepTimes(PlanElapsed.Going(31 * MINUTE), null), tree.number(33).times(NOW))
        assertEquals(StepTimes(null, null), tree.number(44).times(NOW))
        // Left where it stopped by a plan that was aborted: it waits for nobody.
        val aborted = StepTree.of(plan(PlanStatus.Aborted)).number(LongPlan.CONTRACT)
        assertEquals(StepTimes(PlanElapsed.Took(22 * MINUTE), null), aborted.times(NOW))
    }

    @Test
    fun `it says who added the step, and when one was given up`() {
        val tree = tree()
        assertNull(texts.addedBy(tree.number(2).step, tree))
        assertEquals("Lo añadió #3", texts.addedBy(tree.number(4).step, tree))
        assertEquals("Lo añadió el motor", texts.addedBy(tree.number(18).step, tree))
        assertEquals("Lo añadió un agente", texts.addedBy(tree.number(4).step.copy(addedBy = "gone"), tree))
        val at = LocalDate.of(2026, 3, 9).atTime(17, 5).toInstant(ZoneOffset.UTC).toEpochMilli()
        assertEquals("Omitido 17:05", texts.skipped(at, ZoneOffset.UTC, LocalDate.of(2026, 3, 9)))
        val another = texts.skipped(at, ZoneOffset.UTC, LocalDate.of(2026, 3, 10))
        assertTrue(another, another.startsWith("Omitido 9 mar 2026") && another.endsWith("17:05"))
    }

    // --- Its stop ---

    @Test
    fun `every stop offers the answers the engine takes, named by what each does`() {
        fun button(reason: PlanStopReason, approval: PlanApproval? = null) = texts.plainAnswer(stop(reason, approval).offer.plain!!)
        assertEquals("Aprobar", button(PlanStopReason.Approval, PlanApproval.Contract))
        assertEquals("Aprobar", button(PlanStopReason.Approval, PlanApproval.ChangedContract))
        assertEquals("Aceptar", button(PlanStopReason.Approval, PlanApproval.Checkpoint))
        assertEquals("Aceptar", button(PlanStopReason.Approval))
        assertEquals("Aceptar como está", button(PlanStopReason.Rounds))
        assertEquals("Entregar como está", button(PlanStopReason.Ownership))
        for (reason in listOf(PlanStopReason.CutOff, PlanStopReason.Agent, PlanStopReason.Git)) assertEquals("$reason", "Reintentar", button(reason))
        for (reason in listOf(PlanStopReason.Question, PlanStopReason.Cannot, PlanStopReason.Growth)) {
            assertEquals("$reason", "Reintentar sin responder", button(reason))
            assertTrue("$reason", stop(reason).offer.textGoesFirst)
        }
        assertEquals("Seguir como está", button(PlanStopReason.Unknown("later")))
        assertFalse(stop(PlanStopReason.Approval, PlanApproval.Contract).offer.textGoesFirst)

        assertEquals("only what it takes", StopOffer(null, text = true, skip = false), stop(PlanStopReason.Question, answers = listOf(PlanStopAnswer.Text)).offer)
        assertEquals("one that does not tell them takes all", StopOffer(PlainAnswer.Retry, text = true, skip = true), stop(PlanStopReason.Git).offer)
        assertEquals(StopOffer(null, text = false, skip = false), stop(PlanStopReason.Git, answers = emptyList()).offer)
    }

    @Test
    fun `a contract is asked about with what approving it does`() {
        val tree = tree()
        val step = tree.number(LongPlan.CONTRACT).step
        assertEquals("¿Apruebas este contrato?", texts.stopTitle(step.stop!!))
        assertEquals(
            "Son 4 criterios. Al aprobarlo empieza «Construcción».",
            texts.contractApproval(step.stop!!, contract.criteria.size, tree.stepAfterContract(step)),
        )
        val changed = stop(PlanStopReason.Approval, PlanApproval.ChangedContract)
        assertEquals(
            "Es 1 criterio. Al aprobarlo queda congelado y lo que falta del paso se hace y se juzga contra él.",
            texts.contractApproval(changed, 1, tree.stepAfterContract(step)),
        )
        assertEquals(listOf("Pedir cambios", "Enviar cambios"), listOf(texts.writeAnswer(changed), texts.sendAnswer(changed)))
        assertEquals("Un agente nuevo rehace el contrato con lo que escribas.", texts.answerDoes(changed))
        val question = stop(PlanStopReason.Question)
        assertEquals("Pregunta de su agente", texts.stopTitle(question))
        assertEquals(listOf("Responder", "Responder y continuar"), listOf(texts.writeAnswer(question), texts.sendAnswer(question)))
    }

    @Test
    fun `nothing is approved nor sent back before the contract is shown`() {
        val stop = stop(PlanStopReason.Approval, PlanApproval.Contract)
        val form = StopForm()
        assertNull(form.send(PlanStopAnswer.AsIs, stop, contract = null))
        assertEquals(form, form.write(stop, contract = null))
        assertEquals(StopSend.Answer(null), form.send(PlanStopAnswer.AsIs, stop, contract))
        assertEquals("the rest shows all there is", StopSend.Answer(null), form.send(PlanStopAnswer.AsIs, stop(PlanStopReason.Rounds), contract = null))
    }

    @Test
    fun `asking for changes keeps what was written until the engine takes it, and sends it once`() {
        val stop = stop(PlanStopReason.Approval, PlanApproval.Contract)
        val writing = StopForm().write(stop, contract)
        assertTrue(writing.isWriting(stop))
        assertNull("nothing to send", writing.send(PlanStopAnswer.Text, stop, contract))
        assertNull("nor does it go on without a text meanwhile", writing.send(PlanStopAnswer.AsIs, stop, contract))
        val written = writing.copy(draft = " Falta la web ")
        assertEquals(StopSend.Answer("Falta la web"), written.send(PlanStopAnswer.Text, stop, contract))

        val closed = written.stopWriting()
        assertFalse(closed.isWriting(stop))
        assertNull("what was written is not sent by accident", closed.send(PlanStopAnswer.Text, stop, contract))
        assertEquals(" Falta la web ", closed.write(stop, contract).draft)

        val sending = written.sending()
        for (answer in listOf(PlanStopAnswer.Text, PlanStopAnswer.AsIs, PlanStopAnswer.Skip)) assertNull(sending.send(answer, stop, contract))
        assertEquals("it stays as it was", sending, sending.stopWriting())
        val refused = sending.sent(stop, accepted = false)
        assertEquals(StopSend.Answer("Falta la web"), refused.send(PlanStopAnswer.Text, stop, contract))
        val taken = sending.sent(stop, accepted = true)
        assertEquals("", taken.draft)
        assertNull("the same stop is not answered twice", taken.send(PlanStopAnswer.AsIs, stop, contract))
        assertFalse(taken.canWrite(stop, contract))
        assertNotNull("another one is", taken.send(PlanStopAnswer.AsIs, stop.copy(at = NOW + 1), contract))
    }

    @Test
    fun `a step is given up only where the engine takes it`() {
        fun offers(number: Long, status: PlanStatus = PlanStatus.NeedsAttention) = StepTree.of(plan(status)).number(number).offersSkip(status)
        assertTrue("at work", offers(33))
        assertTrue("pending", offers(44))
        assertTrue("a block", offers(39))
        assertFalse("done", offers(2))
        assertFalse("the step that writes a block's contract", offers(40))
        assertFalse("a stop whose answers have no skip", offers(LongPlan.CONTRACT))
        for (status in listOf(PlanStatus.Drafting, PlanStatus.Aborted, PlanStatus.Completed)) assertFalse("$status", offers(44, status))
        assertEquals(StopSend.Skip, StopForm().send(PlanStopAnswer.Skip, stop = null, contract = null))
        assertNull("only a skip, with no stop", StopForm().send(PlanStopAnswer.AsIs, stop = null, contract = null))
        assertNull("once", StopForm().sending().sent(null, accepted = true).send(PlanStopAnswer.Skip, stop = null, contract = null))
    }

    // --- What there is to read ---

    @Test
    fun `the tabs are those of its type, and an empty one says why`() {
        val tree = tree()
        assertEquals(listOf(StepTab.Contract, StepTab.Handoff, StepTab.Brief), tree.number(2).tabs)
        assertEquals(listOf(StepTab.Verdict, StepTab.Brief), tree.number(9).tabs)
        assertEquals(listOf(StepTab.Handoff, StepTab.Brief), tree.number(4).tabs)
        assertEquals("a block has no agent", listOf(StepTab.Contract, StepTab.Brief), tree.number(1).tabs)
        assertEquals(listOf(StepTab.Brief), tree.number(20).tabs)
        assertEquals("Contrato · 4", texts.tab(StepTab.Contract, contract))
        assertEquals("Contrato", texts.tab(StepTab.Contract, null))

        fun said(number: Long, tab: StepTab) = texts.absence(tree.number(number).absence, tab)
        assertEquals("El traspaso llega cuando el agente cierre el paso.", said(33, StepTab.Handoff))
        assertEquals("El contrato llega cuando el agente cierre el paso.", said(LongPlan.CONTRACT, StepTab.Contract))
        assertEquals("Este paso aún no ha empezado.", said(43, StepTab.Verdict))
        assertEquals("Este paso terminó sin dejarlo.", said(2, StepTab.Handoff))
        assertEquals("Solo contiene otros pasos: no tiene encargo propio.", said(1, StepTab.Brief))
    }

    @Test
    fun `a verdict puts first what is not met`() {
        val verdict = LongPlan.full(tree().number(LongPlan.FAILED_REVIEW).step).verdict!!
        assertEquals(listOf(1, 3, 0, 2), verdict.criteriaToRead.map { it.index })
        assertEquals(listOf(PlanFindingKind.Blocking, PlanFindingKind.Note), verdict.findingsByKind.keys.toList())
        assertEquals("No pasa · 2 de 4 criterios · 2 bloqueantes · 1 nota", texts.verdict(verdict).text)
        assertEquals(StepRowText.Tone.Bad, texts.verdict(verdict).pieces.first().tone)
        assertEquals("Criterios · 2 de 4", texts.criteriaTitle(verdict))
        assertEquals("Bloqueantes · 2", texts.findings(PlanFindingKind.Blocking, 2))

        val outdated = verdict.copy(outdated = true)
        assertEquals(StepRowText(listOf(StepRowText.Piece("Lo que juzgó, con el contrato anterior"))), texts.verdict(outdated))
        assertEquals("Criterios", texts.criteriaTitle(outdated))

        val later = PlanFindingKind.Unknown("later")
        val mixed = PlanStepVerdict(
            criteria = emptyList(),
            findings = listOf(PlanFinding(later, "a"), PlanFinding(PlanFindingKind.Note, "b"), PlanFinding(PlanFindingKind.Blocking, "c")),
        )
        assertEquals("no finding is lost", listOf(PlanFindingKind.Blocking, PlanFindingKind.Note, later), mixed.findingsByKind.keys.toList())
    }

    @Test
    fun `a review that did not pass says what followed it`() {
        val tree = tree()
        val failed = tree.number(LongPlan.FAILED_REVIEW).step
        val listing = StepListing.of(failed.id, tree)!!
        assertEquals(listOf(10L, 19L), listOf(listing.contractHolder?.number, listing.nextReview?.number))
        assertNull("its verdict is not read yet", ReviewSequel.of(failed, tree, nextVerdict = null))
        val next = LongPlan.full(tree.number(19).step).verdict
        val sequel = ReviewSequel.of(failed, tree, next)!!
        assertTrue(sequel.passed)
        assertEquals("Lo corrigió #18 en la ronda 2, y la revisión #19 pasa 4 de 4.", texts.sequel(sequel))

        val twice = tree { if (it.number == 19L) it.copy(metrics = it.metrics?.copy(findings = PlanFindingCounts(blocking = 1, notes = 0, preexisting = 0))) else it }
        val again = ReviewSequel.of(failed, twice, LongPlan.full(failed).verdict)!!
        assertFalse(again.passed)
        assertEquals("Lo corrigió #18 en la ronda 2, y la revisión #19 no pasa: 2 de 4.", texts.sequel(again))

        fun inCourse(fix: PlanStepStatus) = tree {
            when (it.number) {
                18L -> it.copy(status = fix, finishedAt = it.finishedAt.takeIf { fix == PlanStepStatus.Done })
                19L -> it.copy(status = PlanStepStatus.Pending, finishedAt = null)
                else -> it
            }
        }
        val correcting = inCourse(PlanStepStatus.Running)
        assertNull(StepListing.of(failed.id, correcting)!!.nextReview)
        assertEquals("Lo corrige #18, y después lo juzga la revisión #19.", texts.sequel(ReviewSequel.of(failed, correcting, null)!!))
        assertEquals("Lo corrigió #18, y lo juzga la revisión #19.", texts.sequel(ReviewSequel.of(failed, inCourse(PlanStepStatus.Done), null)!!))
        assertNull("given up", ReviewSequel.of(failed, inCourse(PlanStepStatus.Skipped), null))
        assertNull("one that passed", ReviewSequel.of(tree.number(9).step, tree, next))
        assertNull("only of a review", tree.correction(tree.number(18).step))
    }

    @Test
    fun `what a step spent is only what its agents told`() {
        val step = tree().number(2).step
        assertEquals(
            listOf(
                PlanDatum("Agentes", "1 · claude-opus-5-5"),
                PlanDatum("Tiempo de agente", "14 min"),
                PlanDatum("Turnos", "58"),
                PlanDatum("Tokens", "310 mil entrada · 61 mil salida · 2,4 M caché leída · 140 mil caché escrita"),
                PlanDatum("Coste (según el agente)", "2,14 USD"),
            ),
            texts.spent(step),
        )
        val bare = step.copy(usage = step.usage?.copy(costMicroUsd = null, turns = 0), metrics = step.metrics?.copy(tokens = null))
        assertEquals(listOf("Agentes", "Tiempo de agente", "Tokens"), texts.spent(bare).map { it.label })
        assertEquals("Tokens sin informar", texts.spent(bare).last().value)
        val some = step.copy(metrics = step.metrics?.copy(agents = 2))
        assertTrue(texts.spent(some).first { it.label == "Tokens" }.value.endsWith(" (según 1 de 2 agentes)"))
        assertEquals("its agent is at work", emptyList<PlanDatum>(), texts.spent(tree().number(33).step))
        assertEquals("it has none", emptyList<PlanDatum>(), texts.spent(tree().number(1).step))
    }

    @Test
    fun `a reading is of the step as the plan listed it`() {
        val tree = tree()
        val listing = StepListing.of(LongPlan.id(33), tree)!!
        val read = StepOutcome.Read(LongPlan.full(listing.step), PlanContract(emptyList()), null)
        assertEquals(read, StepOutcome.of(StepReading(listing, read), listing))
        assertEquals(StepOutcome.Reading, StepOutcome.of(StepReading(listing, read), listing.copy(step = listing.step.copy(finishedAt = NOW))))
        assertEquals(StepOutcome.Reading, StepOutcome.of(null, listing))
        assertNull(StepListing.of("gone", tree))
    }

    private companion object {
        const val NOW = 1_800_000_000_000L
        const val MINUTE = 60_000L
    }
}
