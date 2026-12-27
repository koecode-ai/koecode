// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.feature.agents.modelName
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStopReason

/*
 * What a row of the steps' table says beside its class and its state ([StepTree.Node]): which blocks are unfolded, the
 * time of a step, the agent and the model that did it, and what a review found. The rule of assets/plan-table, as
 * StepTree.kt.
 */

/**
 * Which blocks of the table are unfolded, by the step's id, so it survives every change of the plan. Every block starts
 * folded, the ones a later change brings too.
 */
data class StepFolding(private val unfolded: Set<String> = emptySet()) {
    /** The rows to show: every step but those inside a folded block. */
    fun rows(tree: StepTree): List<StepTree.Node> {
        var foldedDepth: Int? = null
        return tree.nodes.filter { node ->
            val folded = foldedDepth
            if (folded != null && node.depth > folded) return@filter false
            foldedDepth = node.depth.takeIf { node.rowClass == StepRowClass.Block && !isUnfolded(node) }
            true
        }
    }

    fun isUnfolded(node: StepTree.Node): Boolean = node.id in unfolded

    /** Every block is unfolded, so what is left to offer is folding them all. */
    fun isAllUnfolded(tree: StepTree): Boolean = unfolded.containsAll(blocks(tree))

    /** Folds an unfolded block, or the other way round. Nothing else folds. */
    fun toggle(node: StepTree.Node): StepFolding = when {
        node.rowClass != StepRowClass.Block -> this
        isUnfolded(node) -> StepFolding(unfolded - node.id)
        else -> StepFolding(unfolded + node.id)
    }

    /**
     * The detail opens [stepId]: the blocks it is in unfold, so its row is on the table. A block that is opened itself
     * stays as it was.
     */
    fun reveal(stepId: String, tree: StepTree): StepFolding =
        StepFolding(unfolded + tree.blocksAround(stepId).map { it.id }.filter { it != stepId })

    fun unfoldAll(tree: StepTree): StepFolding = StepFolding(unfolded + blocks(tree))

    fun foldAll(tree: StepTree): StepFolding = StepFolding(unfolded - blocks(tree))

    private fun blocks(tree: StepTree): Set<String> =
        tree.nodes.filter { it.rowClass == StepRowClass.Block }.map { it.id }.toSet()
}

/** How long something took, has been going or has been waiting, in milliseconds, from the engine's times alone. */
sealed interface PlanElapsed {
    val millis: Long

    /** What is finished, from its start to its end. */
    data class Took(override val millis: Long) : PlanElapsed

    /** What is in course, since it started, with its stops. */
    data class Going(override val millis: Long) : PlanElapsed

    /** A stopped step, since it stopped. */
    data class Waiting(override val millis: Long) : PlanElapsed
}

/**
 * The time its row says; null when there is none to say: a step that has not started or was skipped, one of a paused
 * plan, and one left where it was in a plan that ended.
 */
fun StepTree.Node.elapsed(now: Long): PlanElapsed? = when (state) {
    StepState.Done -> took?.let(PlanElapsed::Took)
    StepState.Working, StepState.Underway -> step.startedAt?.let { PlanElapsed.Going(between(it, now)) }
    StepState.Stopped -> {
        val stop = step.stop
        when {
            stop != null -> PlanElapsed.Waiting(between(stop.at, now)).takeIf { waitsFor != null }
            // It holds a step that waits: it is in course itself.
            holdsSteps && planGoesOn -> step.startedAt?.let { PlanElapsed.Going(between(it, now)) }
            else -> null
        }
    }
    StepState.Paused, StepState.Skipped, StepState.Ready, StepState.Pending, is StepState.Other -> null
}

/** What the step took: to its end or, in a stopped one, until it stopped. Null while it is in course. */
val StepTree.Node.took: Long?
    get() = step.startedAt?.let { start -> (step.finishedAt ?: step.stop?.at)?.let { between(start, it) } }

/**
 * Since the plan started, its stops and pauses included, or what it took when it ended; null before it starts and for one
 * that ended without the engine saying when.
 */
fun Plan.elapsed(now: Long): PlanElapsed? {
    val start = startedAt ?: return null
    val end = finishedAt
    return if (end != null) PlanElapsed.Took(between(start, end)) else PlanElapsed.Going(between(start, now)).takeIf { status.isLaunched }
}

private fun between(start: Long, end: Long): Long = (end - start).coerceAtLeast(0)

/** Who did a step or is to do it, as the engine told it. */
data class StepAgent(
    /** The agent by its catalogue id: the one launched, else the one to be launched; null when neither is told. */
    val id: String?,
    /** Agents launched for the step; more than one is said beside the agent («×3»). */
    val launched: Int,
    /** The model the agent said it ran on, else the one it is asked to run, as a person reads it; null when neither is told. */
    val model: String?,
    /** The step has not started: its agent is the one the engine would launch now. */
    val isPlanned: Boolean = false,
    /**
     * No agent has said its model, which each says once it ends: [model] is the one asked for or, when that is null, the
     * agent's own default, which the engine does not know.
     */
    val modelIsPlanned: Boolean = false,
) {
    companion object {
        /**
         * Null for a step that only holds others, and for one nobody has started when the engine does not say what it would be
         * launched with.
         */
        fun of(node: StepTree.Node, agents: List<CatalogAgent>? = null): StepAgent? {
            val step = node.step
            val launch = step.launch
            val launched = step.metrics?.agents?.toInt() ?: 0
            if (node.rowClass.isGroup || (launch == null && launched == 0 && step.startedAt == null)) return null
            // An engine that does not say it gives what the step itself asks for, once it started.
            val askedAgent = if (launch != null) launch.agent else step.agent
            val askedModel = if (launch != null) launch.model else step.model
            val id = step.metrics?.agent ?: askedAgent
            // One agent after another: the last one to tell its model is the step's.
            val told = step.usage?.models?.lastOrNull()
            val model = (told ?: askedModel)?.let { agents.modelName(id, it) }
            if (id == null && model == null) return null
            return StepAgent(
                id = id,
                launched = launched,
                model = model,
                isPlanned = step.metrics?.agent == null && id != null,
                modelIsPlanned = told == null && (launch != null || model != null),
            )
        }
    }
}

/**
 * What a review found, read from the plan's list of steps (`PlanStepMetrics.findings`): the verdict itself, with each
 * criterion and each finding, travels only in `plan.step`.
 */
data class ReviewOutcome(
    val blocking: Int,
    val notes: Int,
    val preexisting: Int,
    /**
     * The contract it judged was changed since: its findings are kept and cover nothing, so it reads neither as passed nor
     * as not passed.
     */
    val outdated: Boolean = false,
) {
    val passed: Boolean get() = blocking == 0
}

/**
 * What this review step found. Null for a step of another kind, for a review not judged yet and for one that is being
 * judged again, whose findings are still those of the verdict before.
 */
val PlanStep.reviewOutcome: ReviewOutcome?
    get() {
        val findings = metrics?.findings ?: return null
        if (kind != PlanStepKind.Review || (finishedAt == null && stop?.reason != PlanStopReason.Rounds)) return null
        return ReviewOutcome(findings.blocking.toInt(), findings.notes.toInt(), findings.preexisting.toInt(), metrics?.outdated == true)
    }
