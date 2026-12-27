// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanOwnerKind
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepStatus

/*
 * What each step of a plan is and where it stands, read from the engine's flat list alone: the rule of the table of
 * steps, common to every app, whose cases are assets/plan-table/cases.json (PlanTableCasesTest). Nothing is read from a
 * step's title, and no step of the list is left out.
 */

/** Whom a stopped step waits for: the plan's owner, as the app tells it apart. Only the person's are counted and stand out. */
enum class StopWaiter {
    Person,
    Koe,
    ;

    companion object {
        /**
         * Koe answers for the plans it owns. A session's plan, the user's, and one whose owner the engine does not tell
         * or this app does not know wait for the person: what waits is never hidden.
         */
        fun of(owner: PlanOwnerKind?): StopWaiter = if (owner == PlanOwnerKind.Koe) Koe else Person
    }
}

/** Launched and not over: its steps run, wait and can be answered, and its folders are there. */
val PlanStatus.isLaunched: Boolean
    get() = this == PlanStatus.Running || this == PlanStatus.Paused || this == PlanStatus.NeedsAttention

/** Who answers for the plan: what it stops for, and integrating it. */
val Plan.answersTo: StopWaiter get() = StopWaiter.of(run?.owner)

/** Whom a stop of this plan waits for; null when the plan is not launched, whose stops wait for nobody. */
val Plan.stopsWaitFor: StopWaiter? get() = answersTo.takeIf { status.isLaunched }

/** What a step is, as the table and the detail name it. */
sealed interface StepType {
    /** Work of an agent that is none of the others. */
    data object Work : StepType
    data object Contract : StepType
    data object Review : StepType

    /** A work step that adds the steps behind it. */
    data object Planner : StepType

    /**
     * The work a contract asks for: a work step right inside a step with a contract, or beside the step that writes it
     * (`has_contract` is true only once it is written).
     */
    data object Build : StepType

    /** A work step that corrects what a review found (`review_id`). */
    data object Fix : StepType

    /** It holds other steps, which run one after another. */
    data object Block : StepType

    /** It holds other steps, which run at the same time. */
    data object Parallel : StepType

    /** A kind or a mode this app does not know, as the engine names it. */
    data class Other(val name: String) : StepType
}

/** How the table draws a step. */
enum class StepRowClass {
    /** It holds other steps and folds over them. */
    Block,

    /** It runs the steps it holds at the same time: a label over them, which does not fold. */
    Parallel,

    /** Its own agent split its work into steps inside it: a step as the others, with its pieces under it, which does not fold. */
    Split,

    /** A step inside a split one. */
    Piece,
    Step,
    ;

    /** It holds steps that do the work, and none of its own. */
    val isGroup: Boolean get() = this == Block || this == Parallel
}

/** Where a step is, as its row tells it. */
sealed interface StepState {
    data object Done : StepState
    data object Skipped : StepState
    data object Ready : StepState
    data object Pending : StepState

    /** An agent works on it now: the only state with an activity indicator. */
    data object Working : StepState

    /** It holds steps that have started, and no agent of its own works on it. */
    data object Underway : StepState

    /** Started, in a plan that is paused: nothing starts nor closes until it is resumed. */
    data object Paused : StepState

    /**
     * It waits for an answer, or holds a step that does; in a plan that is no longer launched, where nothing waits nor
     * runs, it is where the step was left.
     */
    data object Stopped : StepState

    /** A status this app does not know, as the engine names it; "" when it gave none. */
    data class Other(val name: String) : StepState
}

/** How many of some steps are settled: done or skipped, as the engine counts them (`PlanSummary.done_step_count`). */
data class StepProgress(val done: Int, val total: Int) {
    companion object {
        fun of(steps: List<PlanStep>) = StepProgress(steps.count { it.isSettled }, steps.size)
    }
}

/** Done or skipped: the plan counts on nothing more of it. */
val PlanStep.isSettled: Boolean get() = status == PlanStepStatus.Done || status == PlanStepStatus.Skipped

/** The plan at a glance, in steps: how many are settled of all, how many wait for the person and on how many an agent works. */
data class PlanPulse(val done: Int, val total: Int, val waiting: Int, val working: Int)

/** What the table's heading counts: the steps that do the work, and the blocks that are in no other block. */
data class PlanSize(val steps: Int, val blocks: Int)

/** The steps of a plan as a tree, from the engine's flat list (`PlanStep.parent_id`). */
class StepTree private constructor(
    /** Every step, each right before the steps it holds, which keep the engine's order. */
    val nodes: List<Node>,
) {
    /** A step where the tree has it, with what only the plan says of it. */
    data class Node(
        val step: PlanStep,
        /** How many steps hold it. */
        val depth: Int,
        val holdsSteps: Boolean,
        val rowClass: StepRowClass,
        val type: StepType,
        val state: StepState,
        /**
         * Whom it waits for: the plan's owner for a step with a stop of its own; in a block also the person, when a step
         * inside waits for them. What waits for Koe inside a block is told in its own row alone.
         */
        val waitsFor: StopWaiter?,
        /**
         * What it holds: a block and a parallel step, the steps inside, however deep, that hold none (its work, not its
         * groups); a split step, its pieces. Null in the others.
         */
        val progress: StepProgress?,
        /** The plan is launched and not paused: what has started in it goes on. */
        val planGoesOn: Boolean,
        /** It left changes that no review covers (`Plan.unreviewed_steps`). */
        val unreviewed: Boolean,
    ) {
        val id: String get() = step.id

        /** An agent works on it now, as far as the plan tells: what has an activity indicator, and nothing else has. */
        val isAtWork: Boolean get() = state == StepState.Working
    }

    private val positions: Map<String, Int> = nodes.withIndex().associate { (index, node) -> node.id to index }

    fun node(id: String): Node? = positions[id]?.let(nodes::get)

    /** The blocks [stepId] is in, its own when it is one, the nearest first. */
    fun blocksAround(stepId: String): List<Node> {
        val position = positions[stepId] ?: return emptyList()
        val blocks = mutableListOf<Node>()
        var depth = nodes[position].depth + 1
        // Up the list, each row less deep than the last one found holds it.
        for (index in position downTo 0) {
            val node = nodes[index]
            if (node.depth >= depth) continue
            depth = node.depth
            if (node.rowClass == StepRowClass.Block) blocks += node
        }
        return blocks
    }

    /** Every step right inside [node] has a working copy of its own. */
    fun worksInWorktrees(node: Node): Boolean {
        val inside = nodes.filter { it.step.parentId == node.id }
        return inside.isNotEmpty() && inside.all { it.step.workspace }
    }

    val size: PlanSize
        get() {
            var blocks = 0
            var blockDepth: Int? = null
            for (node in nodes) {
                if (blockDepth != null && node.depth > blockDepth) continue
                blockDepth = node.depth.takeIf { node.rowClass == StepRowClass.Block }
                if (blockDepth != null) blocks++
            }
            return PlanSize(nodes.count { !it.holdsSteps }, blocks)
        }

    val pulse: PlanPulse
        get() = PlanPulse(
            done = nodes.count { it.step.isSettled },
            total = nodes.size,
            waiting = nodes.count { it.step.stop != null && it.waitsFor == StopWaiter.Person },
            working = nodes.count { it.isAtWork },
        )

    companion object {
        fun of(plan: Plan): StepTree =
            Builder(plan.steps.orEmpty(), plan.status == PlanStatus.Paused, plan.stopsWaitFor, plan.unreviewedSteps.orEmpty().toSet()).build()
    }

    private class Builder(
        private val steps: List<PlanStep>,
        private val planPaused: Boolean,
        /** Null for a plan that is not launched, none of whose steps waits or runs. */
        private val stopsWaitFor: StopWaiter?,
        private val unreviewed: Set<String>,
    ) {
        private val ids = steps.map { it.id }.toSet()

        /** The steps by the one that holds them; a step whose holder is not in the list is shown at the top, never dropped. */
        private val held: Map<String?, List<PlanStep>> =
            steps.groupBy { step -> step.parentId?.takeIf { it in ids && it != step.id } }
        private val placed = mutableSetOf<String>()

        fun build(): StepTree {
            val nodes = held[null].orEmpty().flatMap { place(it, 0, null, emptyList()) }
            // Steps that hold each other (the engine refuses them) hang from no top step.
            return StepTree(nodes + steps.flatMap { place(it, 0, null, emptyList()) })
        }

        /** [step] and, after it, everything it holds; nothing when it has its place already. */
        private fun place(step: PlanStep, depth: Int, holder: Node?, beside: List<PlanStep>): List<Node> {
            if (!placed.add(step.id)) return emptyList()
            val inside = held[step.id].orEmpty()
            val rowClass = rowClass(step, inside, holder?.rowClass)
            val node = Node(
                step = step,
                depth = depth,
                holdsSteps = inside.isNotEmpty(),
                rowClass = rowClass,
                type = type(step, rowClass, holder?.step, beside),
                state = state(step, inside.isNotEmpty()),
                waitsFor = stopsWaitFor.takeIf { step.stop != null },
                progress = null,
                planGoesOn = stopsWaitFor != null && !planPaused,
                unreviewed = step.id in unreviewed,
            )
            val under = inside.flatMap { place(it, depth + 1, node, inside) }
            val counted = when (rowClass) {
                StepRowClass.Block, StepRowClass.Parallel -> node.copy(
                    progress = StepProgress.of(under.filter { !it.holdsSteps }.map { it.step }),
                    waitsFor = node.waitsFor
                        ?: StopWaiter.Person.takeIf { rowClass == StepRowClass.Block && under.any { it.waitsFor == StopWaiter.Person } },
                )
                StepRowClass.Split -> node.copy(progress = StepProgress.of(under.filter { it.depth == depth + 1 }.map { it.step }))
                StepRowClass.Piece, StepRowClass.Step -> node
            }
            return listOf(counted) + under
        }

        private fun rowClass(step: PlanStep, inside: List<PlanStep>, holder: StepRowClass?): StepRowClass = when {
            inside.isEmpty() -> if (holder == StepRowClass.Split) StepRowClass.Piece else StepRowClass.Step
            inside.any { it.addedBy == step.id } -> StepRowClass.Split
            step.mode == PlanStepMode.Parallel -> StepRowClass.Parallel
            else -> StepRowClass.Block
        }

        private fun type(step: PlanStep, rowClass: StepRowClass, holder: PlanStep?, beside: List<PlanStep>): StepType {
            if (rowClass == StepRowClass.Parallel) return StepType.Parallel
            if (rowClass == StepRowClass.Block) return (step.mode as? PlanStepMode.Unknown)?.let { StepType.Other(it.raw) } ?: StepType.Block
            return when (val kind = step.kind) {
                PlanStepKind.Contract -> StepType.Contract
                PlanStepKind.Review -> StepType.Review
                is PlanStepKind.Unknown -> StepType.Other(kind.raw)
                PlanStepKind.Work -> when {
                    step.planner -> StepType.Planner
                    step.reviewId != null -> StepType.Fix
                    holder?.hasContract == true || beside.any { it.kind == PlanStepKind.Contract } -> StepType.Build
                    else -> StepType.Work
                }
            }
        }

        private fun state(step: PlanStep, holdsSteps: Boolean): StepState = when (val status = step.status) {
            PlanStepStatus.Done -> StepState.Done
            PlanStepStatus.Skipped -> StepState.Skipped
            PlanStepStatus.Ready -> StepState.Ready
            PlanStepStatus.Pending -> StepState.Pending
            PlanStepStatus.Stopped -> StepState.Stopped
            PlanStepStatus.Running -> when {
                stopsWaitFor == null -> StepState.Stopped
                planPaused -> StepState.Paused
                holdsSteps -> StepState.Underway
                else -> StepState.Working
            }
            is PlanStepStatus.Unknown -> StepState.Other(status.raw)
            null -> StepState.Other("")
        }
    }
}
