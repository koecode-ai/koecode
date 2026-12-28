// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.R
import ai.koecode.android.feature.agents.modelName
import ai.koecode.android.feature.chat.UsageTexts
import ai.koecode.android.feature.sessions.planStatusText
import ai.koecode.android.text.EngineTextRenderer
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanApproval
import ai.koecode.koewire.PlanContract
import ai.koecode.koewire.PlanFindingKind
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanSpend
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanReadyReason
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStepVerdict
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.PlanTokens
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PlanAgentHold
import ai.koecode.koewire.PlanHoldCause
import ai.koecode.koewire.Text
import androidx.annotation.PluralsRes
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalResources
import java.text.NumberFormat
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/**
 * What a row says of where its step is, in pieces that each have their colour. The icon says the state too, so the
 * narrowest layout leaves out what only repeats it ([repeatsIcon]).
 */
data class StepRowText(val pieces: List<Piece>, val repeatsIcon: Boolean = false) {
    enum class Tone {
        Plain,

        /** The verdict of a review. */
        Good,
        Bad,

        /** It waits for the person, and nothing else has this colour. */
        Waiting,
    }

    data class Piece(val text: String, val tone: Tone = Tone.Plain)

    val text: String get() = pieces.joinToString(SEPARATOR) { it.text }

    companion object {
        const val SEPARATOR = " · "
    }
}

/**
 * The words of a plan made of steps: how far it is, what each step is, where it is, whom it waits for, what a review found
 * and how long things take, in the language of [locale]. [string] and [plural] give the resources as written for it (a
 * format, not yet formatted), so the JVM tests read the texts the build packages.
 */
class PlanTexts(
    private val locale: Locale,
    private val string: (Int) -> String,
    private val plural: (Int, Int) -> String,
) {
    private val engineTexts = EngineTextRenderer(locale, ZoneId.systemDefault(), string)

    /** A text of the engine's. */
    fun engine(text: Text): String = engineTexts.render(text)

    /** Only the structured cause overrides the engine's localized hold (which supplies the agent's display name). */
    fun hold(hold: PlanAgentHold, zone: ZoneId = ZoneId.systemDefault()): String {
        val retry = hold.retryAt
        if (hold.cause != PlanHoldCause.Network || retry == null) return engine(hold.text)
        val agent = (hold.text.args?.get("agent") as? KoeValue.Str)?.value ?: hold.agent
        val time = DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale).withZone(zone)
        return format(R.string.plan_hold_network, agent, time.format(Instant.ofEpochMilli(retry)))
    }

    /** A step's title for a person: the engine's text for a step the engine added (`title_text`), the planner's own otherwise. */
    fun title(step: PlanStep): String = step.titleText?.let(::engine) ?: step.title

    private fun format(@StringRes id: Int, vararg args: Any): String = String.format(locale, string(id), *args)

    private fun formatCount(@PluralsRes id: Int, count: Int, vararg args: Any): String = String.format(locale, plural(id, count), *args)

    /**
     * The one way the plan's screens write a duration, to the minute: «24 min», «1 h 05 min», «1 d 2 h», and «<1 min» for
     * less than one.
     */
    fun duration(millis: Long): String {
        val total = millis.coerceAtLeast(0) / 60_000
        val days = total / MINUTES_A_DAY
        val hours = total / 60 % 24
        val minutes = total % 60
        val hoursText = format(R.string.engine_duration_hours, hours.toString())
        return when {
            days > 0 -> format(R.string.engine_duration_days, days.toString()) + " " + hoursText
            hours > 0 -> hoursText + " " + format(R.string.engine_duration_minutes, minutes.toString().padStart(2, '0'))
            else -> format(R.string.engine_duration_minutes, if (minutes > 0) minutes.toString() else "<1")
        }
    }

    /** The time of a row: what it took, how long it has been going, or how long ago it stopped. */
    fun elapsed(elapsed: PlanElapsed): String {
        val duration = duration(elapsed.millis)
        return when (elapsed) {
            is PlanElapsed.Took -> duration
            is PlanElapsed.Going -> format(R.string.plan_time_going, duration)
            is PlanElapsed.Waiting -> format(R.string.plan_time_waiting, duration)
        }
    }

    /** How far the plan got: its steps done or skipped, of all. */
    fun settled(pulse: PlanPulse): String = formatCount(R.plurals.plan_steps_settled, pulse.total, pulse.done, pulse.total)

    /** The header's time: how long the plan has been going, or what it took. */
    fun planElapsed(elapsed: PlanElapsed): String =
        format(if (elapsed is PlanElapsed.Took) R.string.plan_elapsed_took else R.string.plan_elapsed_going, duration(elapsed.millis))

    fun working(count: Int): String = format(R.string.plan_working_count, count)

    fun waitsPerson(count: Int): String = formatCount(R.plurals.plan_waits_person_count, count, count)

    /** What a plan with nothing left to review says, with how often something was corrected. */
    fun allReviewed(rounds: Int): String = listOfNotNull(
        string(R.string.plan_all_reviewed),
        if (rounds > 0) formatCount(R.plurals.plan_correction_rounds, rounds, rounds) else null,
    ).joinToString(StepRowText.SEPARATOR)

    /** The title of a card: the block and why it waits, or that the plan is there to integrate. */
    fun cardTitle(card: WaitingCard): String = when (card) {
        is WaitingCard.Stop -> (card.block?.let(::title) ?: reference(card.node.step)) + ": " + midLine(stopReason(card.stop))
        is WaitingCard.Integrate -> string(if (card.reviewed) R.string.plan_to_integrate_title else R.string.plan_to_integrate_unreviewed_title)
    }

    /** The button of a stop's card, which opens the step: what there is to do in it. */
    fun cardButton(stop: PlanStop): String = string(
        when {
            stop.approvesContract -> R.string.plan_step_card_contract
            stop.reason == PlanStopReason.Question -> R.string.plan_step_card_answer
            else -> R.string.plan_step_card_review
        },
    )

    fun waitingSince(millis: Long): String = format(R.string.plan_waiting_since, duration(millis))

    /** What integrating the plan of [branch] does. */
    fun toIntegrate(branch: String): String = format(R.string.plan_to_integrate_detail, branch)

    /** Why a step is stopped, in a few words; what an approval is of is the engine's to say (`PlanStop.approval`). */
    fun stopReason(stop: PlanStop): String = when (val reason = stop.reason) {
        PlanStopReason.Question -> string(R.string.plan_step_stop_question)
        PlanStopReason.Cannot -> string(R.string.plan_step_stop_cannot)
        PlanStopReason.Approval -> when (val approval = stop.approval) {
            PlanApproval.Contract, PlanApproval.ChangedContract -> string(R.string.plan_step_stop_contract)
            PlanApproval.Checkpoint -> string(R.string.plan_step_stop_checkpoint)
            is PlanApproval.Unknown -> approval.raw
            null -> string(R.string.plan_step_stop_approval)
        }
        PlanStopReason.CutOff -> string(R.string.plan_step_stop_cut_off)
        PlanStopReason.Agent -> string(R.string.plan_step_stop_agent)
        PlanStopReason.Git -> string(R.string.plan_step_stop_git)
        PlanStopReason.Rounds -> string(R.string.plan_step_stop_rounds)
        PlanStopReason.Ownership -> string(R.string.plan_step_stop_ownership)
        PlanStopReason.Growth -> string(R.string.plan_step_stop_growth)
        is PlanStopReason.Unknown -> reason.raw
    }

    // --- A step's screen --------------------------------------------------------------------------------

    /** What its bar says under the step's type: its number and the block that holds it. */
    fun place(node: StepTree.Node, tree: StepTree): String =
        listOfNotNull(NUMBER + node.step.number, tree.path(node).firstOrNull()?.let(::title)).joinToString(StepRowText.SEPARATOR)

    /** Whom it waits for, that a review did not pass or is outdated, or its state. */
    fun badge(node: StepTree.Node): String {
        val waiter = node.waitsFor
        if (waiter != null) return node.step.stop?.let { waits(it, waiter) } ?: string(R.string.plan_step_waits_person)
        val outcome = node.step.reviewOutcome
        return when {
            outcome?.outdated == true -> string(R.string.plan_review_outdated)
            outcome?.passed == false -> reviewResult(outcome)
            else -> state(node.state, node.step.readyReason)
        }
    }

    fun round(round: Int): String = format(R.string.plan_step_round, round)

    /** When it was given up: the time, with its day when it was not today. */
    fun skipped(at: Long, zone: ZoneId = ZoneId.systemDefault(), today: LocalDate = LocalDate.now(zone)): String {
        val moment = Instant.ofEpochMilli(at).atZone(zone)
        val time = DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT)
        val shown = if (moment.toLocalDate() == today) time else DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
        return format(R.string.plan_step_skipped_at, shown.withLocale(locale).format(moment))
    }

    /** Who added a step that whoever planned did not put: the step whose agent added it, or the engine. Null for one as planned. */
    fun addedBy(step: PlanStep, tree: StepTree): String? {
        val adder = step.addedBy ?: return if (step.auto) string(R.string.plan_step_added_by_engine) else null
        val number = tree.node(adder)?.step?.number ?: return string(R.string.plan_step_added_by_agent)
        return format(R.string.plan_step_added_by, number.toInt())
    }

    /** What the box of a stop asks: a contract is asked about; anything else says why it stopped. */
    fun stopTitle(stop: PlanStop): String = if (stop.approvesContract) string(R.string.plan_step_approve_question) else stopReason(stop)

    /** Under «¿Apruebas este contrato?»: how long it is and what approving it does. */
    fun contractApproval(stop: PlanStop, criteria: Int, next: PlanStep?): String {
        val starts = next?.takeIf { stop.approval == PlanApproval.Contract }?.let { format(R.string.plan_contract_approve_starts, title(it)) }
        return formatCount(R.plurals.plan_contract_criteria, criteria, criteria) + " " + (starts ?: string(R.string.plan_step_changed_contract_hint))
    }

    /** The button that answers a stop without a text. */
    fun plainAnswer(answer: PlainAnswer): String = string(
        when (answer) {
            PlainAnswer.ApproveContract -> R.string.plan_step_approve_contract
            PlainAnswer.Accept -> R.string.plan_step_accept
            PlainAnswer.TakeAsIs -> R.string.plan_step_take_as_is
            PlainAnswer.DeliverAsIs -> R.string.plan_step_deliver_as_is
            PlainAnswer.Retry -> R.string.plan_step_retry
            PlainAnswer.RetryUnanswered -> R.string.plan_step_retry_unanswered
            PlainAnswer.GoOn -> R.string.plan_step_go_on
        },
    )

    /** The button that opens the field to write in, the field's hint, what sending it does and the button that sends it. */
    fun writeAnswer(stop: PlanStop): String = string(if (stop.approvesContract) R.string.plan_step_request_changes else R.string.plan_step_card_answer)

    fun answerPlaceholder(stop: PlanStop): String =
        string(if (stop.approvesContract) R.string.plan_step_contract_placeholder else R.string.plan_step_answer_placeholder)

    fun answerDoes(stop: PlanStop): String = string(if (stop.approvesContract) R.string.plan_step_changes_hint else R.string.plan_step_answer_hint)

    fun sendAnswer(stop: PlanStop): String = string(if (stop.approvesContract) R.string.plan_step_send_changes else R.string.plan_answer_send)

    /** What followed a review that did not pass. */
    fun sequel(sequel: ReviewSequel): String {
        val fix = sequel.fix.number.toInt()
        val review = sequel.review.number.toInt()
        val round = sequel.review.metrics?.round?.toInt()
        val criteria = sequel.criteria
        if (criteria != null && round != null) {
            val text = if (sequel.passed) R.string.plan_review_fix_passed else R.string.plan_review_fix_not_passed
            return format(text, fix, review, round, criteria.done, criteria.total)
        }
        return format(if (sequel.fix.status == PlanStepStatus.Done) R.string.plan_review_fix_done else R.string.plan_review_fix_going, fix, review)
    }

    fun tab(tab: StepTab, contract: PlanContract?): String = when (tab) {
        StepTab.Contract -> string(R.string.plan_step_contract).let { if (contract != null) counted(it, contract.criteria.size.toString()) else it }
        StepTab.Verdict -> string(R.string.plan_step_verdict)
        StepTab.Handoff -> string(R.string.plan_step_handoff)
        StepTab.Brief -> string(R.string.plan_step_brief)
    }

    /** What a tab says while there is nothing to read in it. */
    fun absence(absence: StepAbsence, tab: StepTab): String = string(
        when {
            tab == StepTab.Brief -> R.string.plan_step_no_brief
            absence == StepAbsence.NotStarted -> R.string.plan_step_not_started
            absence == StepAbsence.NothingLeft -> R.string.plan_step_nothing_left
            tab == StepTab.Contract -> R.string.plan_step_contract_later
            tab == StepTab.Verdict -> R.string.plan_step_verdict_later
            else -> R.string.plan_step_handoff_later
        },
    )

    /** The steps a step waits for, by their numbers; null when it waits for none the plan has. */
    fun dependencies(step: PlanStep, tree: StepTree): String? =
        step.dependsOn.mapNotNull { tree.node(it)?.step }.sortedBy { it.number }.ifEmpty { null }
            ?.let { steps -> format(R.string.plan_depends_on, steps.joinToString(", ", transform = ::reference)) }

    fun criterionCheck(check: String): String = format(R.string.plan_step_criterion_check, check)

    fun criterionNumber(index: Int): String = format(R.string.plan_step_criterion_number, index + 1)

    /** A heading with how many there are of what it heads: «Notas · 3». */
    fun counted(title: String, count: String): String = title + StepRowText.SEPARATOR + count

    fun findings(kind: PlanFindingKind, count: Int): String = counted(
        when (kind) {
            PlanFindingKind.Blocking -> string(R.string.plan_findings_blocking_title)
            PlanFindingKind.Note -> string(R.string.plan_findings_notes_title)
            PlanFindingKind.Preexisting -> string(R.string.plan_findings_preexisting_title)
            is PlanFindingKind.Unknown -> kind.raw
        },
        count.toString(),
    )

    /** The heading of a verdict's criteria, with how many it found met; none of those of an outdated verdict count. */
    fun criteriaTitle(verdict: PlanStepVerdict): String {
        val title = string(R.string.plan_criteria_title)
        val met = verdict.criteriaMet
        return if (verdict.outdated == true) title else counted(title, format(R.string.thread_plan_progress, met.done, met.total))
    }

    /**
     * What a verdict found, in a line: whether it passed, how many criteria it found met and its findings; or, in an
     * outdated one, that it judged the contract before, whose criteria count for nothing now.
     */
    fun verdict(verdict: PlanStepVerdict): StepRowText {
        val outcome = verdict.outcome
        if (outcome.outdated) return StepRowText(listOf(StepRowText.Piece(string(R.string.plan_step_verdict_outdated_judged))))
        val met = verdict.criteriaMet
        return StepRowText(
            buildList {
                add(StepRowText.Piece(reviewResult(outcome), if (outcome.passed) StepRowText.Tone.Good else StepRowText.Tone.Bad))
                if (met.total > 0) add(StepRowText.Piece(formatCount(R.plurals.plan_step_criteria_met, met.total, met.done, met.total)))
                reviewFindings(outcome).forEach { add(StepRowText.Piece(it)) }
            },
        )
    }

    /**
     * What the step's agents spent, a row for each thing the engine gave: the tokens by their kind, never added up, and the
     * cost only when the agent told it. Empty when none ended.
     */
    fun spent(step: PlanStep, agents: List<CatalogAgent>? = null): List<PlanDatum> {
        val metrics = step.metrics?.takeIf { it.agents > 0 } ?: return emptyList()
        val usage = step.usage ?: return emptyList()
        return buildList {
            val models = usage.models.orEmpty().map { agents.modelName(metrics.agent ?: step.launch?.agent ?: step.agent, it) }.distinct()
            add(PlanDatum(string(R.string.plan_data_agents), (listOf(number(metrics.agents)) + models).joinToString(StepRowText.SEPARATOR)))
            add(PlanDatum(string(R.string.plan_step_agent_time), duration(usage.wallClockMs)))
            if (usage.turns > 0) add(PlanDatum(string(R.string.plan_step_turns), number(usage.turns)))
            val tokens = metrics.tokens?.let { tokens(it, metrics.agents, atWork = step.status == PlanStepStatus.Running) }
            add(PlanDatum(string(R.string.plan_tokens), tokens ?: string(R.string.plan_tokens_untold)))
            usage.costMicroUsd?.let { add(PlanDatum(string(R.string.plan_step_cost), cost(it))) }
        }
    }

    /**
     * The token counts the agents told, each by its kind; null when they told none. Fewer tellers than [agents] is said only
     * when the one that may be [atWork] still cannot explain it.
     */
    private fun tokens(tokens: PlanTokens, agents: Long, atWork: Boolean): String? {
        val usage = UsageTexts(locale, string)
        val counts = listOf(
            R.string.plan_tokens_input to tokens.input,
            R.string.plan_tokens_output to tokens.output,
            R.string.plan_tokens_cache_read to tokens.cacheRead,
            R.string.plan_tokens_cache_write to tokens.cacheWrite,
        ).mapNotNull { (text, count) -> count?.let { format(text, usage.compact(it)) } }
        if (counts.isEmpty()) return null
        val untold = tokens.agents < agents - (if (atWork) 1 else 0)
        val toldBy = if (untold) " (" + format(R.string.plan_tokens_told_by, tokens.agents.toInt(), agents.toInt()) + ")" else ""
        return counts.joinToString(StepRowText.SEPARATOR) + toldBy
    }

    /** A step by its number and its title, as a list of steps names each. */
    fun reference(step: PlanStep): String = "$NUMBER${step.number} ${title(step)}"

    /** A notice, the amounts of disk written by [bytes]. */
    fun notice(notice: PlanNotice, bytes: (Long) -> String): String = when (notice) {
        is PlanNotice.Blocked -> format(
            R.string.plan_overlap_blocks_start,
            notice.by.title,
            string(planStatusText(notice.by.status)),
            notice.by.folders.joinToString(", "),
        )
        is PlanNotice.Unintegrated -> format(R.string.plan_overlap_unintegrated, notice.other.title, notice.other.folders.joinToString(", "))
        is PlanNotice.DiskWaiting ->
            format(R.string.plan_disk_waiting, bytes(notice.needBytes), bytes(notice.disk.freeBytes), bytes(notice.disk.minFreeBytes))
        is PlanNotice.DiskPaused ->
            format(R.string.plan_disk_paused, bytes(notice.disk.freeBytes), bytes(notice.needBytes), bytes(notice.disk.minFreeBytes))
        is PlanNotice.Slept -> format(R.string.plan_mac_slept, duration(notice.millis))
        PlanNotice.OnBattery -> string(R.string.plan_on_battery_engine)
    }

    /**
     * Its branch, its worktrees, its agents and their cost. What the engine did not give is left out, and the cost is told
     * nowhere else but in each step's detail.
     */
    fun moreData(plan: Plan): List<PlanDatum> = buildList {
        plan.run?.let { run ->
            if (run.branch.isNotEmpty()) add(PlanDatum(string(R.string.plan_data_branch), run.branch))
            val count = run.worktrees.size + run.lanes.orEmpty().size
            if (count > 0) add(PlanDatum(formatCount(R.plurals.plan_data_worktrees, count), worktrees(run)))
        }
        plan.spend?.takeIf { it.agents > 0 }?.let { spend ->
            add(PlanDatum(string(R.string.plan_data_agents), agentsWorked(spend)))
            spend.usage?.costMicroUsd?.let { add(PlanDatum(string(R.string.plan_data_cost), cost(it))) }
        }
    }

    /** How many worktrees the plan has, and of what: one per repository, and one more for each block beside others. */
    private fun worktrees(run: PlanRunInfo): String {
        val own = run.worktrees.size
        val lanes = run.lanes.orEmpty().size
        return when {
            own <= 1 && lanes == 0 -> string(R.string.plan_worktree_own)
            own <= 1 -> format(R.string.plan_worktrees_lanes, own + lanes)
            lanes == 0 -> format(R.string.plan_worktrees_repositories, own)
            else -> format(R.string.plan_worktrees_repositories_lanes, own + lanes)
        }
    }

    /** The agents launched, the time they ran and their turns, as far as the engine told them. */
    private fun agentsWorked(spend: PlanSpend): String {
        val agents = spend.agents.toInt()
        val usage = spend.usage ?: return number(spend.agents)
        val time = duration(usage.wallClockMs)
        // The engine cannot tell no turns from turns not told.
        if (usage.turns <= 0) return format(R.string.plan_agents_worked, agents, time)
        return format(R.string.plan_agents_worked_turns, agents, time, number(usage.turns))
    }

    private fun number(value: Long): String = NumberFormat.getIntegerInstance(locale).format(value)

    /** A cost the agents reported, with its currency by its code: «58,40 USD». */
    fun cost(microUsd: Long): String = String.format(locale, "%,.2f\u00a0USD", microUsd / 1_000_000.0)

    /** The steps the table's heading counts and, when it has any, their blocks. */
    fun size(size: PlanSize): String =
        if (size.blocks == 0) size.steps.toString() else formatCount(R.plurals.plan_steps_in_blocks, size.blocks, size.steps, size.blocks)

    fun type(type: StepType): String = when (type) {
        StepType.Work -> string(R.string.plan_step_type_work)
        StepType.Contract -> string(R.string.plan_step_type_contract)
        StepType.Review -> string(R.string.plan_step_type_review)
        StepType.Planner -> string(R.string.plan_step_type_planner)
        StepType.Build -> string(R.string.plan_step_type_build)
        StepType.Fix -> string(R.string.plan_step_type_fix)
        StepType.Block -> string(R.string.plan_step_type_block)
        StepType.Parallel -> string(R.string.plan_step_type_parallel)
        is StepType.Other -> type.name
    }

    fun state(state: StepState, reason: PlanReadyReason? = null): String = when (state) {
        StepState.Done -> string(R.string.plan_step_status_done)
        StepState.Skipped -> string(R.string.plan_step_status_skipped)
        StepState.Ready -> string(
            when (reason) {
                PlanReadyReason.Preparing -> R.string.plan_step_ready_preparing
                PlanReadyReason.Busy -> R.string.plan_step_ready_busy
                PlanReadyReason.Project -> R.string.plan_step_ready_project
                PlanReadyReason.Total -> R.string.plan_step_ready_total
                PlanReadyReason.Load -> R.string.plan_step_ready_load
                PlanReadyReason.Disk -> R.string.plan_step_ready_disk
                PlanReadyReason.Network -> R.string.plan_step_ready_network
                PlanReadyReason.Quota -> R.string.plan_step_ready_quota
                PlanReadyReason.Service -> R.string.plan_step_ready_service
                PlanReadyReason.Credentials -> R.string.plan_step_ready_credentials
                PlanReadyReason.Unavailable -> R.string.plan_step_ready_unavailable
                is PlanReadyReason.Unknown, null -> R.string.plan_step_status_ready
            },
        )
        StepState.Pending -> string(R.string.plan_step_status_pending)
        StepState.Working, StepState.Underway -> string(R.string.plan_step_status_running)
        StepState.Paused -> string(R.string.plan_status_paused)
        StepState.Stopped -> string(R.string.plan_step_status_stopped)
        is StepState.Other -> state.name
    }

    /** What a [stop] waits for, by whom it waits for: the person is told apart the contract they approve. */
    fun waits(stop: PlanStop, waiter: StopWaiter): String = string(
        when {
            waiter == StopWaiter.Koe -> R.string.plan_step_waits_koe
            stop.approvesContract -> R.string.plan_step_waits_approval
            else -> R.string.plan_step_waits_person
        },
    )

    fun reviewResult(outcome: ReviewOutcome): String =
        string(if (outcome.passed) R.string.plan_review_passed else R.string.plan_review_not_passed)

    /** The findings of a review by kind, leaving out the kinds it has none of. */
    fun reviewFindings(outcome: ReviewOutcome): List<String> = listOf(
        R.plurals.plan_findings_blocking to outcome.blocking,
        R.plurals.plan_findings_notes to outcome.notes,
        R.plurals.plan_findings_preexisting to outcome.preexisting,
    ).filter { it.second > 0 }.map { (id, count) -> formatCount(id, count, count) }

    /** The agents that did a step, for who hears it or does not see its icon: [name] and, with more than one, how many. */
    fun agents(name: String, launched: Int): String =
        if (launched > 1) name + ", " + formatCount(R.plurals.plan_spend_agents, launched, launched) else name

    /** What a step is to run on, which no agent has told yet. */
    fun planned(what: String): String = format(R.string.plan_step_planned, what)

    /**
     * «Claude Code · Opus 5.5», with the agent's [name]. What no agent has told yet says it is planned: both before the step
     * starts, and its model while it goes on.
     */
    fun agentLine(agent: StepAgent, name: String?): String {
        val model = model(agent)?.let { if (agent.modelIsPlanned && !agent.isPlanned) planned(it) else it }
        val line = listOfNotNull(name, model).joinToString(StepRowText.SEPARATOR)
        return if (agent.isPlanned) planned(line) else line
    }

    /** A step's model as it is shown: «Default» when its agent runs its own and has not said which. */
    fun model(agent: StepAgent): String? = agent.model ?: if (agent.modelIsPlanned) string(R.string.model_default) else null

    /**
     * What a row says of where its step is, from the plan's list alone: a review says what it found, a split step how many
     * of its pieces are done, a block how many of its steps and whether one waits for the person, and a stopped step whom
     * it waits for. Null for a parallel step, whose steps say it.
     */
    fun row(node: StepTree.Node): StepRowText? {
        val step = node.step
        val progress = node.progress
        if (node.rowClass == StepRowClass.Parallel) return step.stop?.let { StepRowText(waits(node, midLine = false)) }
        if (node.rowClass == StepRowClass.Block) {
            if (progress == null || progress.total == 0) return StepRowText(waits(node, midLine = false))
            val count = format(R.string.thread_plan_progress, progress.done, progress.total)
            return StepRowText(listOf(StepRowText.Piece(count)) + waits(node, midLine = true))
        }
        if (node.rowClass == StepRowClass.Split && step.stop == null && !step.isSettled && progress != null) {
            val pieces = formatCount(R.plurals.plan_pieces_progress, progress.total, progress.done, progress.total)
            val paused = if (node.state == StepState.Paused) listOf(midLine(state(node.state, node.step.readyReason))) else emptyList()
            return StepRowText((listOf(pieces) + paused).map { StepRowText.Piece(it) })
        }
        step.reviewOutcome?.let { outcome ->
            // A verdict of a contract that changed since covers nothing, so it says neither.
            val said = if (outcome.outdated) {
                listOf(StepRowText.Piece(string(R.string.plan_review_outdated)))
            } else {
                val tone = if (outcome.passed) StepRowText.Tone.Good else StepRowText.Tone.Bad
                listOf(StepRowText.Piece(reviewResult(outcome), tone)) + reviewFindings(outcome).map { StepRowText.Piece(it) }
            }
            return StepRowText(said + waits(node, midLine = true))
        }
        val waits = waits(node, midLine = false)
        if (waits.isNotEmpty()) return StepRowText(waits)
        return StepRowText(listOf(StepRowText.Piece(state(node.state, node.step.readyReason))), repeatsIcon = node.state in DRAWN && node.step.readyReason == null)
    }

    private fun waits(node: StepTree.Node, midLine: Boolean): List<StepRowText.Piece> {
        val waiter = node.waitsFor ?: return emptyList()
        // A block without a stop of its own waits by a step inside it, whose row says for what.
        val text = node.step.stop?.let { waits(it, waiter) } ?: string(R.string.plan_step_waits_person)
        val tone = if (waiter == StopWaiter.Person) StepRowText.Tone.Waiting else StepRowText.Tone.Plain
        return listOf(StepRowText.Piece(if (midLine) midLine(text) else text, tone))
    }

    /** A state's name after something else on the same line: «3 de 5 · te espera». */
    private fun midLine(text: String): String = text.replaceFirstChar { it.lowercase(locale) }

    companion object {
        /** The signs that go with a step, the same in every language: its number's, an item of a list and how many agents did it. */
        const val NUMBER = "#"
        const val BULLET = "• "

        fun times(count: Int): String = "×$count"

        private const val MINUTES_A_DAY = 1440L

        /** The states whose icon says it all. */
        private val DRAWN: Set<StepState> = setOf(StepState.Done, StepState.Skipped, StepState.Ready, StepState.Pending, StepState.Working)
    }
}

/** The plan's words in the screen's language. */
@Composable
internal fun planTexts(): PlanTexts {
    val resources = LocalResources.current
    return remember(resources) { PlanTexts(resources.configuration.locales[0], resources::getString, resources::getQuantityString) }
}
