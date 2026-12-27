// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanAbortResult
import ai.koecode.koewire.PlanAnswerStepResult
import ai.koecode.koewire.PlanGetResult
import ai.koecode.koewire.PlanIntegrateResult
import ai.koecode.koewire.PlanListResult
import ai.koecode.koewire.PlanPauseResult
import ai.koecode.koewire.PlanRemoved
import ai.koecode.koewire.PlanResumeResult
import ai.koecode.koewire.PlanSkipStepResult
import ai.koecode.koewire.PlanStartResult
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepResult
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopAnswer
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.PlanSummary
import ai.koecode.koewire.PlanUpsert
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError
import ai.koecode.testing.scenario.catalogText

/**
 * The plans of a [FakeEngine], kept in memory, for the plan view: `plan.list`
 * and `plan.get` to read, and the decisions a phone takes (`plan.answer_step`, `plan.skip_step`, `plan.start` /
 * `pause` / `resume` / `abort` / `integrate`) and `plan.step`, a step in [full]. Each change is told as a `plan.upsert` carrying the steps that changed and the order
 * of all of them. An action the plan's status does not allow is refused with `conflict` and a reason for a person;
 * [refuseNext] makes the next decision fail that way.
 *
 * Simplified on purpose: an answered step goes back to work and a skipped one is settled, nothing else runs; a plan
 * that needed the user runs again once no step waits; starting a plan with no steps is refused as the engine does.
 */
class FakePlans(private val engine: FakeEngine, private val wallClock: () -> Long = System::currentTimeMillis) {
    private val lock = Any()
    private val plans = LinkedHashMap<String, Plan>()

    /**
     * What the engine received, in order: `answer <step> <answer>` (`answer <step>` without a text),
     * `skip <step>`, `start` / `pause` / `resume` / `abort`, `integrate` (`integrate unreviewed` once accepted).
     */
    val received: MutableList<String> = java.util.Collections.synchronizedList(mutableListOf())

    /** A step in full, as `plan.step` gives it: its brief, contract, handoff and verdict, which the plan's list leaves out. */
    @Volatile var full: (PlanStep) -> PlanStep = { it }

    /** The reason the next decision is refused with, once. */
    @Volatile var refuseNext: Text? = null

    init {
        engine.handle(RpcMethods.PlanList) { p ->
            synchronized(lock) {
                PlanListResult(plans = plans.values.filter { it.projectId == p.projectId }.map(::summary))
            }
        }
        engine.handle(RpcMethods.PlanGet) { p ->
            synchronized(lock) { PlanGetResult(plan = find(p.planId), overlaps = emptyList()) }
        }
        engine.handle(RpcMethods.PlanStep) { p -> synchronized(lock) { PlanStepResult(step = full(step(find(p.planId), p.stepId))) } }
        engine.handle(RpcMethods.PlanIntegrate) { p ->
            decide(p.planId, if (p.acceptUnreviewed == true) "integrate unreviewed" else "integrate") { plan ->
                if (plan.status != PlanStatus.Completed) throw refused("not completed")
                if (plan.unreviewed == true && p.acceptUnreviewed != true) {
                    throw FakeRpcError(RpcErrorCode.Conflict, "unreviewed", catalogText("plan_error_unreviewed"))
                }
                PlanIntegrateResult(plan = summary(change(plan, status = PlanStatus.Merged)))
            }
        }
        engine.handle(RpcMethods.PlanAnswerStep) { p ->
            decide(p.planId, listOfNotNull("answer", p.stepId, p.answer).joinToString(" ")) { plan ->
                val step = step(plan, p.stepId)
                if (step.stop == null) throw refused("not stopped")
                PlanAnswerStepResult(plan = summary(change(plan, listOf(step.copy(stop = null, status = PlanStepStatus.Running)))))
            }
        }
        engine.handle(RpcMethods.PlanSkipStep) { p ->
            decide(p.planId, "skip ${p.stepId}") { plan ->
                val step = step(plan, p.stepId)
                if (step.status == PlanStepStatus.Done || step.status == PlanStepStatus.Skipped) throw refused("already settled")
                PlanSkipStepResult(plan = summary(change(plan, listOf(step.copy(stop = null, status = PlanStepStatus.Skipped, skippedAt = wallClock())))))
            }
        }
        engine.handle(RpcMethods.PlanStart) { p ->
            decide(p.planId, "start") { plan ->
                if (plan.status != PlanStatus.Drafting) throw refused("not drafting")
                if (plan.steps.isNullOrEmpty()) throw FakeRpcError(RpcErrorCode.Conflict, "no steps", catalogText("plan_error_no_steps"))
                PlanStartResult(plan = summary(change(plan, status = PlanStatus.Running)), branch = "plan/${plan.number}", worktrees = emptyList())
            }
        }
        engine.handle(RpcMethods.PlanPause) { p ->
            decide(p.planId, "pause") { plan ->
                if (plan.status != PlanStatus.Running && plan.status != PlanStatus.NeedsAttention) throw refused("not running")
                PlanPauseResult(plan = summary(change(plan, status = PlanStatus.Paused)))
            }
        }
        engine.handle(RpcMethods.PlanResume) { p ->
            decide(p.planId, "resume") { plan ->
                if (plan.status != PlanStatus.Paused) throw refused("not paused")
                PlanResumeResult(plan = summary(change(plan, status = PlanStatus.Running)))
            }
        }
        engine.handle(RpcMethods.PlanAbort) { p ->
            decide(p.planId, "abort") { plan ->
                PlanAbortResult(plan = summary(change(plan, status = PlanStatus.Aborted)))
            }
        }
    }

    /** Gives the engine [plan] (no event: the clients load it). */
    fun seed(plan: Plan) = synchronized(lock) { plans[plan.id] = plan }

    /** Removes the plan, as deleting it on the desktop does: `plan.removed`. */
    fun remove(planId: String) = synchronized(lock) {
        val plan = plans.remove(planId) ?: return@synchronized
        engine.emit(PlanRemoved(projectId = plan.projectId, planId = planId))
    }

    private fun <R> decide(planId: String, what: String, action: (Plan) -> R): R = synchronized(lock) {
        val plan = find(planId)
        refuseNext?.let { reason ->
            refuseNext = null
            throw FakeRpcError(RpcErrorCode.Conflict, "refused", reason)
        }
        received += what
        action(plan)
    }

    /**
     * [plan] with [steps] replaced and [status] (a plan that needed the user runs again once no step waits), stored
     * and told as `plan.upsert` with only those steps and the order of all.
     */
    private fun change(plan: Plan, steps: List<PlanStep> = emptyList(), status: PlanStatus = plan.status): Plan {
        val byId = steps.associateBy { it.id }
        val all = plan.steps.orEmpty().map { byId[it.id] ?: it }
        val settled = if (status == PlanStatus.NeedsAttention && all.none { it.stop != null }) PlanStatus.Running else status
        val changed = plan.copy(status = settled, steps = all)
        plans[plan.id] = changed
        engine.emit(PlanUpsert(projectId = plan.projectId, plan = changed.copy(steps = steps), stepIds = all.map { it.id }))
        return changed
    }

    private fun find(planId: String): Plan = plans[planId] ?: throw FakeRpcError(RpcErrorCode.NotFound, "no plan $planId")

    private fun step(plan: Plan, id: String): PlanStep =
        plan.steps.orEmpty().firstOrNull { it.id == id } ?: throw FakeRpcError(RpcErrorCode.NotFound, "no step $id")

    private fun refused(message: String) = FakeRpcError(RpcErrorCode.Conflict, message)

    companion object {
        /** What `plan.list` says of [plan]: its steps, and those done or skipped. */
        fun summary(plan: Plan) = PlanSummary(
            id = plan.id, projectId = plan.projectId, number = plan.number, title = plan.title, status = plan.status,
            createdAt = plan.createdAt, finishedAt = plan.finishedAt, stepCount = plan.steps.orEmpty().size.toLong(),
            doneStepCount = plan.steps.orEmpty().count { it.status == PlanStepStatus.Done || it.status == PlanStepStatus.Skipped }.toLong(),
        )

        /** A step as a planner adds it; [stop] stops it, and its status is then `stopped`. */
        fun step(
            id: String,
            number: Long,
            title: String,
            status: PlanStepStatus,
            parent: String? = null,
            kind: PlanStepKind = PlanStepKind.Work,
            mode: PlanStepMode = PlanStepMode.Serial,
            stop: PlanStop? = null,
        ) = PlanStep(
            id = id, number = number, parentId = parent, title = title, kind = kind, mode = mode, dependsOn = emptyList(),
            checkpoint = false, planner = false, workspace = false, auto = false, stop = stop,
            status = if (stop != null) PlanStepStatus.Stopped else status,
        )

        /** A stop for [reason] with the engine's [text], which takes going on as it is, a text, or skipping it. */
        fun stop(reason: PlanStopReason, text: Text, at: Long) =
            PlanStop(reason = reason, text = text, at = at, answers = listOf(PlanStopAnswer.AsIs, PlanStopAnswer.Text, PlanStopAnswer.Skip))
    }
}
