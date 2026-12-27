// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanFolderOverlap
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanSummary
import ai.koecode.state.plans.PlanList

/** The plans of the project to go to from the plan's title: the open ones first, the one needing the user first. */
data class OtherPlans(val open: List<PlanSummary>, val closed: List<PlanSummary>) {
    val isEmpty: Boolean get() = open.isEmpty() && closed.isEmpty()

    companion object {
        val NONE = OtherPlans(emptyList(), emptyList())

        /** [plans] split as the picker shows them; an archived plan leaves the view, so it is not offered. */
        fun of(plans: List<PlanSummary>): OtherPlans {
            val open = PlanList(seq = 0, plans = plans).open
            val closed = plans.filter { it.status !in PlanList.OPEN && it.status != PlanStatus.Archived }
            return OtherPlans(open, closed)
        }
    }
}

/** How far a plan got, as its card in the picker shows it: its steps done or skipped, of all. */
data class PlanProgress(val done: Long, val total: Long) {
    companion object {
        /** Null with no step to count. */
        fun of(plan: PlanSummary): PlanProgress? =
            plan.stepCount?.takeIf { it > 0 }?.let { PlanProgress(plan.doneStepCount ?: 0, it) }
    }
}

/**
 * A plan as the plan view shows it (`plan.get`), kept current by its `plan.upsert` events: what its header says, its steps
 * as a tree, and the plans that share folders with it ([overlaps], which only `plan.get` tells).
 */
data class PlanView(val plan: Plan, val overlaps: List<PlanFolderOverlap> = emptyList()) {
    /** The run action its status allows, and whether it can be aborted: a launched plan not yet finished. */
    val runAction: PlanRunAction? get() = PlanRunAction.of(plan)
    val canAbort: Boolean get() = plan.status.isLaunched

    /** What waits for the person. */
    val waitingCards: List<WaitingCard> by lazy { plan.waitingCards(stepTree) }

    /** What else there is to know of the plan, its engine's computer on battery or not. */
    fun notices(onBattery: Boolean = false): List<PlanNotice> = plan.notices(overlaps, onBattery)

    /** It can be launched: it has steps to run and no launched plan works in its folders. The rest is the engine's to say. */
    val canStart: Boolean get() = hasSteps && notices().none { it is PlanNotice.Blocked }

    /** Archived: it leaves the view, as a deleted one does. */
    val gone: Boolean get() = plan.status == PlanStatus.Archived

    /** It has steps to run: one with none yet is not launched (the engine refuses it, `plan_error_no_steps`). */
    val hasSteps: Boolean get() = !plan.steps.isNullOrEmpty()

    /** Its steps as a tree; empty for a plan with no steps yet. */
    val stepTree: StepTree by lazy { StepTree.of(plan) }

    /**
     * A `plan.upsert` applied: its own fields, and its steps (only those that changed) over the ones held, in the
     * order of [stepIds]. Null when it names a step this view does not hold: the plan must be read again.
     */
    fun applying(changed: Plan, stepIds: List<String>?): PlanView? {
        val steps = stepIds?.let { ids ->
            val byId = plan.steps.orEmpty().associateBy { it.id } + changed.steps.orEmpty().associateBy { it.id }
            ids.map { byId[it] ?: return null }
        } ?: changed.steps
        return copy(plan = changed.copy(steps = steps))
    }
}
