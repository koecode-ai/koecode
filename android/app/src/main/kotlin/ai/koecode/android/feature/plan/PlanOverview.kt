// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanDisk
import ai.koecode.koewire.PlanFolderOverlap
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStop

/*
 * What the plan's screen says around its table of steps, the rules of Apple's Plan+Overview: the header's one action, what
 * waits for the person above the steps, the notices and the plan's data below them.
 */

/** The one action beside the plan's status. Aborting, archiving and deleting are in «⋮». */
enum class PlanRunAction {
    Start,
    Pause,
    Resume,
    Integrate,
    ;

    companion object {
        /**
         * The action [plan]'s status allows. A completed plan is integrated from its card when the person does it
         * ([waitingCards]), and from the header otherwise: Koe may leave it to the person.
         */
        fun of(plan: Plan): PlanRunAction? = when (plan.status) {
            PlanStatus.Drafting -> Start
            PlanStatus.Running, PlanStatus.NeedsAttention -> Pause
            PlanStatus.Paused -> Resume
            PlanStatus.Completed -> Integrate.takeIf { plan.answersTo == StopWaiter.Koe }
            else -> null
        }
    }
}

/** It needs somebody and that is Koe, so it does not stand out as what waits for the person. */
val Plan.needsKoe: Boolean get() = status == PlanStatus.NeedsAttention && answersTo == StopWaiter.Koe

/** Something of the plan that waits for the person, as a card over its steps. */
sealed interface WaitingCard {
    /** A stopped step, in the nearest [block] that holds it: itself when it is a block that stopped, null when it is in none. */
    data class Stop(val node: StepTree.Node, val stop: PlanStop, val block: PlanStep?) : WaitingCard

    /** The plan is completed and the person integrates it; [reviewed] is false when it has changes no review covers. */
    data class Integrate(val reviewed: Boolean, val branch: String?) : WaitingCard
}

/** What waits for the person, in the plan's order. None in a plan of Koe's. */
fun Plan.waitingCards(tree: StepTree): List<WaitingCard> {
    if (answersTo != StopWaiter.Person) return emptyList()
    if (status == PlanStatus.Completed) return listOf(WaitingCard.Integrate(unreviewed != true, run?.branch?.ifEmpty { null }))
    return tree.nodes.filter { it.waitsFor == StopWaiter.Person }.mapNotNull { node ->
        node.step.stop?.let { WaitingCard.Stop(node, it, tree.blocksAround(node.id).firstOrNull()?.step) }
    }
}

/**
 * How many times what a review found was corrected, in a plan that ended with nothing left to review; null in any other,
 * which cannot say that all is reviewed.
 */
fun Plan.correctionRounds(tree: StepTree): Int? {
    if (status != PlanStatus.Completed && status != PlanStatus.Merged) return null
    if (unreviewed == true || tree.nodes.isEmpty()) return null
    return tree.nodes.count { it.type == StepType.Fix && it.state == StepState.Done }
}

/** Something to know of the plan that is nothing to answer. */
sealed interface PlanNotice {
    /** A launched plan works in folders of this one, which cannot start meanwhile. */
    data class Blocked(val by: PlanFolderOverlap) : PlanNotice

    /** A completed plan, still to integrate, worked in folders of this one: integrating both may conflict. */
    data class Unintegrated(val other: PlanFolderOverlap) : PlanNotice

    data class DiskWaiting(val needBytes: Long, val disk: PlanDisk) : PlanNotice
    data class DiskPaused(val needBytes: Long, val disk: PlanDisk) : PlanNotice

    /** The engine's computer slept with the plan running. */
    data class Slept(val millis: Long) : PlanNotice

    /** The engine's computer runs on battery with the plan running: if it sleeps, the plan stops. */
    data object OnBattery : PlanNotice
}

/**
 * The [PlanNotice]s of the plan, whose folders [overlaps] with others' and whose engine's computer may be [onBattery]: only
 * what can still change something.
 */
fun Plan.notices(overlaps: List<PlanFolderOverlap>, onBattery: Boolean = false): List<PlanNotice> = buildList {
    val goesOn = status == PlanStatus.Running || status == PlanStatus.NeedsAttention
    if (status == PlanStatus.Drafting) overlaps.filter { it.status.isLaunched }.forEach { add(PlanNotice.Blocked(it)) }
    if (status == PlanStatus.Drafting || status.isLaunched) {
        overlaps.filter { it.status == PlanStatus.Completed }.forEach { add(PlanNotice.Unintegrated(it)) }
    }
    val disk = run?.disk
    val need = disk?.needBytes
    if (disk != null && need != null) {
        val waiting = disk.waiting == true
        if (waiting && goesOn) add(PlanNotice.DiskWaiting(need, disk))
        if (!waiting && status == PlanStatus.Paused) add(PlanNotice.DiskPaused(need, disk))
    }
    sleepMs?.takeIf { it >= 60_000 }?.let { add(PlanNotice.Slept(it)) }
    if (onBattery && goesOn) add(PlanNotice.OnBattery)
}

/** A row of «Más datos del plan»: a label and what the engine told. */
data class PlanDatum(val label: String, val value: String)
