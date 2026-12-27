// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.koewire.PlanApproval
import ai.koecode.koewire.PlanContract
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopAnswer
import ai.koecode.koewire.PlanStopReason

/*
 * Answering a stopped step, the rules of Apple's PlanStopForm: what its screen offers, what each button sends and what is
 * kept of what was written. The answers are those the engine says it takes; the app repeats none of its rules.
 */

/** What answering a stop without a text does, which its button says. */
enum class PlainAnswer { ApproveContract, Accept, TakeAsIs, DeliverAsIs, Retry, RetryUnanswered, GoOn }

/** It waits for the approval of a contract: the one a contract step wrote, or one the plan's owner changed. */
val PlanStop.approvesContract: Boolean get() = approval == PlanApproval.Contract || approval == PlanApproval.ChangedContract

/** The answers the engine takes for a stop now (`PlanStop.answers`), and no other. */
data class StopOffer(
    /** Letting it go on without a text, as what that does to this stop; null when the engine does not take it. */
    val plain: PlainAnswer?,
    /** An answer with a text, which the step's next agent is given. */
    val text: Boolean,
    /** Giving the step up (`plan.skip_step`). */
    val skip: Boolean,
) {
    /** What an agent asked is answered with a text first; the rest goes on with a tap. */
    val textGoesFirst: Boolean get() = text && (plain == null || plain == PlainAnswer.RetryUnanswered)
}

/** An engine that does not tell its answers is offered all of them: it refuses the one it does not take, in its own words. */
val PlanStop.offer: StopOffer
    get() {
        fun takes(answer: PlanStopAnswer) = answers?.contains(answer) ?: true
        return StopOffer(plainAnswer.takeIf { takes(PlanStopAnswer.AsIs) }, takes(PlanStopAnswer.Text), takes(PlanStopAnswer.Skip))
    }

private val PlanStop.plainAnswer: PlainAnswer
    get() = when (reason) {
        PlanStopReason.Approval -> if (approvesContract) PlainAnswer.ApproveContract else PlainAnswer.Accept
        PlanStopReason.Rounds -> PlainAnswer.TakeAsIs
        PlanStopReason.Ownership -> PlainAnswer.DeliverAsIs
        PlanStopReason.CutOff, PlanStopReason.Agent, PlanStopReason.Git -> PlainAnswer.Retry
        PlanStopReason.Question, PlanStopReason.Cannot, PlanStopReason.Growth -> PlainAnswer.RetryUnanswered
        is PlanStopReason.Unknown -> PlainAnswer.GoOn
    }

/** What a stopped step's screen sends to the engine. */
sealed interface StopSend {
    /** `plan.answer_step`: with a [text], or with none for the step to go on as it is. */
    data class Answer(val text: String?) : StopSend

    /** `plan.skip_step`. */
    data object Skip : StopSend
}

/**
 * The answer being written to a step, and what was sent of it. One answer or skip is on its way at a time; what the engine
 * took is not sent again while the plan still lists the same stop; and what was written is kept until the engine takes it,
 * also while its field is closed.
 */
data class StopForm(
    val draft: String = "",
    /** The field to write in is open, in place of the buttons. */
    private val open: Boolean = false,
    /** Something was sent and the engine has not answered yet. */
    val inFlight: Boolean = false,
    /** The stop the engine took an answer or a skip for. */
    private val taken: PlanStop? = null,
    /** The engine took the skip of a step that was not stopped. */
    private val skipped: Boolean = false,
) {
    /** A text is being written for [stop]: one that takes none is answered by its buttons, whatever was being written for another. */
    fun isWriting(stop: PlanStop): Boolean = open && stop.offer.text

    /** The field to write in can be opened: a contract is sent back once it is shown ([contract]). */
    fun canWrite(stop: PlanStop, contract: PlanContract?): Boolean =
        !inFlight && taken != stop && stop.offer.text && stop.canGoOn(contract)

    fun write(stop: PlanStop, contract: PlanContract?): StopForm = if (canWrite(stop, contract)) copy(open = true) else this

    /** Back to the buttons, with what was written kept for the next time. */
    fun stopWriting(): StopForm = if (inFlight) this else copy(open = false)

    /**
     * What the button of [answer] sends for [stop] now, null when it sends nothing: the engine does not take that answer,
     * another one is on its way or was taken, or there is no text to send. Going on as it is never sends what was written,
     * and a contract is answered only once it is shown. Only a skip is sent to a step that is not stopped.
     */
    fun send(answer: PlanStopAnswer, stop: PlanStop?, contract: PlanContract?): StopSend? = when {
        inFlight || skipped -> null
        stop == null -> StopSend.Skip.takeIf { answer == PlanStopAnswer.Skip }
        taken == stop -> null
        answer == PlanStopAnswer.AsIs -> StopSend.Answer(null).takeIf { stop.offer.plain != null && !isWriting(stop) && stop.canGoOn(contract) }
        answer == PlanStopAnswer.Text -> StopSend.Answer(draft.trim()).takeIf { isWriting(stop) && draft.isNotBlank() && stop.canGoOn(contract) }
        answer == PlanStopAnswer.Skip -> StopSend.Skip.takeIf { stop.offer.skip }
        else -> null
    }

    /** What [send] gives is on its way: nothing else is sent until [sent]. */
    fun sending(): StopForm = copy(inFlight = true)

    /**
     * The engine answered what was sent for [stop]. A refusal leaves what was written, to send it again; once taken it is
     * cleared, and nothing more is sent for that stop.
     */
    fun sent(stop: PlanStop?, accepted: Boolean): StopForm = if (accepted) StopForm(taken = stop, skipped = stop == null) else copy(inFlight = false)

    /** A contract is approved on what is shown of it: not before it is read, nor on a reading of the step as it was. */
    private fun PlanStop.canGoOn(contract: PlanContract?): Boolean = !approvesContract || contract != null
}
