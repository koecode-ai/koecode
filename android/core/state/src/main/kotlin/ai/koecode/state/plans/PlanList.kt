// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.plans

import ai.koecode.koewire.PlanListParams
import ai.koecode.koewire.PlanListResult
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanSummary
import ai.koecode.koewire.PlanUpsert
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList
import ai.koecode.state.SeqList

/** Whose plans: a project's (`plan.list {project_id}`). */
data class PlanScopeRef(val projectId: String) : HeldList<PlanListParams, PlanListResult> {
    override val method get() = RpcMethods.PlanList
    override val params get() = PlanListParams(projectId = projectId)

    override fun applyTo(state: EngineState, result: PlanListResult, asOfSeq: Long) = state.withPlanList(this, result, asOfSeq)
}

/**
 * A project's plans as this device holds them, newest first, as `plan.list` gives them: summaries, without
 * their steps. Immutable; events change it through the reducers.
 *
 * A `plan.upsert` carries only the steps that changed, so it cannot say how many are done: it applies what it does
 * say (title, status, the number of steps) at once and leaves the list [stale], for the store to load it again with
 * `plan.list`.
 */
data class PlanList(
    override val seq: Long,
    val plans: List<PlanSummary>,
    /** An event changed what only `plan.list` can count: the list is loaded again. */
    val stale: Boolean = false,
) : SeqList {
    /** The plans still open (drafting, running, paused, needing the user), the one needing the user first. */
    val open: List<PlanSummary> get() = plans.filter { it.status in OPEN }.sortedBy { it.status != PlanStatus.NeedsAttention }

    /** `plan.upsert`: the plan's own fields applied in place (a new one goes first), and the counts to reload. */
    fun upsert(event: PlanUpsert): PlanList {
        val plan = event.plan
        val current = plans.firstOrNull { it.id == plan.id }
        val summary = (current ?: PlanSummary(plan.id, plan.projectId, plan.number, plan.title, plan.status, plan.createdAt)).copy(
            projectId = plan.projectId,
            number = plan.number,
            title = plan.title,
            status = plan.status,
            createdAt = plan.createdAt,
            finishedAt = plan.finishedAt,
            // The event carries only the steps that changed, with the order of all: their number is known, how many
            // are done is kept until plan.list counts it.
            stepCount = event.stepIds?.size?.toLong() ?: current?.stepCount,
            doneStepCount = event.stepIds?.let { current?.doneStepCount ?: 0 } ?: current?.doneStepCount,
        )
        val changed = if (current == null) listOf(summary) + plans else plans.map { if (it.id == plan.id) summary else it }
        return copy(plans = changed, stale = true)
    }

    /** `plan.removed`. */
    fun remove(planId: String): PlanList = copy(plans = plans.filterNot { it.id == planId })

    companion object {
        /** The statuses of a plan still open (PlanStatus: the launched ones and the one being defined). */
        val OPEN: Set<PlanStatus> = setOf(PlanStatus.Drafting, PlanStatus.Running, PlanStatus.Paused, PlanStatus.NeedsAttention)

        /** The result of `plan.list` for [scope]: only that project's. */
        fun of(scope: PlanScopeRef, result: PlanListResult, asOfSeq: Long): PlanList =
            PlanList(seq = asOfSeq, plans = result.plans.filter { it.projectId == scope.projectId })
    }
}
