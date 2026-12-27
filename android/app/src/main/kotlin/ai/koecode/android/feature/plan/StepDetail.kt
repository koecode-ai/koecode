// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.common.ActionProblem
import ai.koecode.koewire.PlanContract
import ai.koecode.koewire.PlanCriterionVerdict
import ai.koecode.koewire.PlanFindingKind
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStepVerdict

/*
 * What a step's screen says beside what its row does, the rules of Apple's Plan+StepDetail: where the step is, how long it
 * took and since when it waits, what there is to read of it, what a verdict puts first and what followed a review that did
 * not pass.
 */

/** What a step's screen has to read, one at a time. */
enum class StepTab { Contract, Verdict, Handoff, Brief }

/**
 * By what the step is: a contract step has the contract it writes, a review its verdict, any other step an agent does its
 * handoff, and a step with a contract of its own that contract. A block has no agent, and so no handoff.
 */
val StepTree.Node.tabs: List<StepTab>
    get() = when (step.kind) {
        PlanStepKind.Contract -> listOf(StepTab.Contract, StepTab.Handoff, StepTab.Brief)
        PlanStepKind.Review -> listOf(StepTab.Verdict, StepTab.Brief)
        else -> listOfNotNull(
            StepTab.Contract.takeIf { step.hasContract == true },
            StepTab.Handoff.takeIf { !rowClass.isGroup },
            StepTab.Brief,
        )
    }

/** Why there is nothing to read in a tab. */
enum class StepAbsence { NotStarted, ToCome, NothingLeft }

val StepTree.Node.absence: StepAbsence
    get() = when (state) {
        StepState.Done, StepState.Skipped -> StepAbsence.NothingLeft
        StepState.Working, StepState.Underway, StepState.Paused, StepState.Stopped -> StepAbsence.ToCome
        StepState.Ready, StepState.Pending, is StepState.Other -> if (step.startedAt == null) StepAbsence.NotStarted else StepAbsence.ToCome
    }

/**
 * How long the step took, or has been going, as its screen says it: a stopped one, until it stopped ([spent]), with how
 * long it has been waiting since ([waiting]).
 */
data class StepTimes(val spent: PlanElapsed?, val waiting: Long?)

fun StepTree.Node.times(now: Long): StepTimes {
    val elapsed = elapsed(now)
    if (elapsed is PlanElapsed.Waiting) return StepTimes(took?.let(PlanElapsed::Took), elapsed.millis)
    return StepTimes(elapsed ?: took?.takeIf { step.stop != null }?.let(PlanElapsed::Took), null)
}

/**
 * The plan can go on without the step (`plan.skip_step`). A stopped one says whether the engine takes that; of another, the
 * engine refuses a step that is settled, one of a plan in [status] that is not launched, and the one that writes a block's
 * contract, without which nothing of the block is built.
 */
fun StepTree.Node.offersSkip(status: PlanStatus): Boolean {
    step.stop?.let { return it.offer.skip }
    return status.isLaunched && !step.isSettled && !(step.kind == PlanStepKind.Contract && step.parentId != null)
}

/** The step that holds [step]; null for a step of the plan itself. */
fun StepTree.holder(step: PlanStep): PlanStep? = step.parentId?.let(::node)?.step

/** The block that holds a step and, for a piece, the step that was split: from the outside in, without the step itself. */
fun StepTree.path(node: StepTree.Node): List<PlanStep> = listOfNotNull(
    blocksAround(node.id).firstOrNull { it.id != node.id }?.step,
    if (node.rowClass == StepRowClass.Piece) holder(node.step) else null,
)

/** The step that starts once the contract [step] writes is approved: the next one beside it. */
fun StepTree.stepAfterContract(step: PlanStep): PlanStep? {
    if (step.kind != PlanStepKind.Contract || step.parentId == null) return null
    val beside = nodes.map { it.step }.filter { it.parentId == step.parentId }
    return beside.drop(beside.indexOfFirst { it.id == step.id } + 1).firstOrNull { !it.isSettled }
}

/**
 * The step whose contract [step] is about: the one that holds a contract step, whose agent writes it; the nearest step with
 * a contract that holds a review, whose agent judges it; and the step itself otherwise, when it has one.
 */
fun StepTree.contractHolder(step: PlanStep): PlanStep? = when (step.kind) {
    PlanStepKind.Contract -> holder(step)
    // No deeper than the tree: steps that hold each other must not hang the screen.
    PlanStepKind.Review -> generateSequence(holder(step), ::holder).take(nodes.size).firstOrNull { it.hasContract == true }
    else -> step.takeIf { it.hasContract == true }
}

/** What was done about a review: the step that corrects what it found, and the one that judges that correction. */
data class ReviewCorrection(val fix: PlanStep, val review: PlanStep)

/** The correction of [review], both its steps by `PlanStep.review_id`. Null for a review nothing was corrected of. */
fun StepTree.correction(review: PlanStep): ReviewCorrection? {
    if (review.kind != PlanStepKind.Review) return null
    val following = nodes.map { it.step }.filter { it.reviewId == review.id }
    val fix = following.firstOrNull { it.kind == PlanStepKind.Work }?.takeIf { it.status != PlanStepStatus.Skipped } ?: return null
    val next = following.firstOrNull { it.kind == PlanStepKind.Review } ?: return null
    return ReviewCorrection(fix, next)
}

/** What followed a review that did not pass. */
data class ReviewSequel(
    val fix: PlanStep,
    val review: PlanStep,
    /** How many criteria the second review found met; null while it is not judged, or when its contract changed since. */
    val criteria: StepProgress?,
) {
    /** The correction was judged and is good. */
    val passed: Boolean get() = criteria != null && review.reviewOutcome?.passed == true

    companion object {
        /** Null while there is nothing to tell: no correction, or a second verdict still to be read ([nextVerdict]). */
        fun of(review: PlanStep, tree: StepTree, nextVerdict: PlanStepVerdict?): ReviewSequel? {
            if (review.reviewOutcome?.passed != false) return null
            val next = tree.correction(review) ?: return null
            if (next.review.reviewOutcome?.outdated != false) return ReviewSequel(next.fix, next.review, null)
            return nextVerdict?.let { ReviewSequel(next.fix, next.review, it.criteriaMet) }
        }
    }
}

// --- A verdict ------------------------------------------------------------------------------------------

/** How many criteria of the contract it found met. */
val PlanStepVerdict.criteriaMet: StepProgress get() = StepProgress(criteria.count { it.met }, criteria.size)

/** Its criteria with their place in the contract, those not met first. */
val PlanStepVerdict.criteriaToRead: List<IndexedValue<PlanCriterionVerdict>> get() = criteria.withIndex().sortedBy { it.value.met }

/** Its findings by kind, the blocking ones first, each kind in the verdict's order; one this app does not know comes last. */
val PlanStepVerdict.findingsByKind: Map<PlanFindingKind, List<String>>
    get() {
        val known = listOf(PlanFindingKind.Blocking, PlanFindingKind.Note, PlanFindingKind.Preexisting)
        val groups = findings.groupBy({ it.kind }, { it.text })
        return (known.filter { it in groups } + (groups.keys - known.toSet())).associateWith { groups.getValue(it) }
    }

/** What the verdict found, counted. */
val PlanStepVerdict.outcome: ReviewOutcome
    get() {
        fun count(kind: PlanFindingKind) = findings.count { it.kind == kind }
        return ReviewOutcome(count(PlanFindingKind.Blocking), count(PlanFindingKind.Note), count(PlanFindingKind.Preexisting), outdated == true)
    }

// --- A step in full -------------------------------------------------------------------------------------

/**
 * A step as the plan lists it now, with the steps its screen tells something more of: what it asks `plan.step` for. The
 * plan's copy changes with every event of the step.
 */
data class StepListing(
    val step: PlanStep,
    /** The step whose contract [step] writes, judges or has: another step, or itself. */
    val contractHolder: PlanStep?,
    /** The review that judged the correction of this one: how many criteria it found met is only in its verdict. Null until then. */
    val nextReview: PlanStep?,
) {
    companion object {
        /** Null when the plan no longer has the step. */
        fun of(stepId: String, tree: StepTree): StepListing? {
            val step = tree.node(stepId)?.step ?: return null
            return StepListing(step, tree.contractHolder(step), tree.correction(step)?.review?.takeIf { it.reviewOutcome != null })
        }
    }
}

/**
 * What `plan.step` answered for a [listing]. It is of the step as the plan listed it then: once the plan lists it
 * differently the reading is out of date, and nothing of it is shown.
 */
data class StepReading(val listing: StepListing, val outcome: StepOutcome)

/** What a step's screen shows of the step in full. */
sealed interface StepOutcome {
    /** Nothing yet: not read, or read of the step as it was and being read again. */
    data object Reading : StepOutcome

    /** The [step] in full, with the [contract] it is about and the verdict of the review that followed it. */
    data class Read(val step: PlanStep, val contract: PlanContract?, val nextVerdict: PlanStepVerdict?) : StepOutcome

    data class Failed(val problem: ActionProblem) : StepOutcome

    companion object {
        /** [reading] counts only for the [listing] it was asked for. */
        fun of(reading: StepReading?, listing: StepListing): StepOutcome = reading?.takeIf { it.listing == listing }?.outcome ?: Reading
    }
}
