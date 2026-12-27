// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.R
import ai.koecode.android.feature.common.originNames
import ai.koecode.koewire.AutonomyLogItem
import ai.koecode.koewire.AutonomyLogKind
import ai.koecode.koewire.AutonomyLogOutcome
import ai.koecode.koewire.DecisionStatus
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/*
 * «What Koe did», as the iPhone's and the desktop's (`AutonomyLogView.swift`, `autonomyLog.ts`): each item of
 * `autonomy_log.list` in the app's language, the pages joined without repeating an item, and the days they fall in.
 * Pure: [string] is the app's `getString`, so the tests read the real strings.xml.
 *
 * Old items keep reading: an item with a rule or `by_manager` says what was done and what became of it, never the rule's
 * name, and no item offers «Disable rule».
 */

/** The pages read so far, newest first, each item once (a later page's copy of an item replaces the earlier one). */
fun mergeLogPages(shown: List<AutonomyLogItem>, page: List<AutonomyLogItem>): List<AutonomyLogItem> {
    val byId = LinkedHashMap<String, AutonomyLogItem>()
    for (item in shown + page) byId[item.id] = item
    return byId.values.sortedByDescending { it.at }
}

/** The `before` of the next page: the `at` of the oldest item shown. */
fun nextLogBefore(items: List<AutonomyLogItem>): Long? = items.minOfOrNull { it.at }

/** The items of one local day, in the order shown. */
data class KoeLogDay(val day: LocalDate, val items: List<AutonomyLogItem>)

/** [items] (newest first) by their local day in [zone]. */
fun logDays(items: List<AutonomyLogItem>, zone: ZoneId): List<KoeLogDay> {
    val days = mutableListOf<KoeLogDay>()
    for (item in items) {
        val day = Instant.ofEpochMilli(item.at).atZone(zone).toLocalDate()
        val last = days.lastOrNull()
        if (last != null && last.day == day) days[days.lastIndex] = last.copy(items = last.items + item) else days += KoeLogDay(day, listOf(item))
    }
    return days
}

/** What [item] says in one line. */
fun logTitle(item: AutonomyLogItem, string: (Int) -> String): String {
    val session = item.sessionName ?: string(R.string.peer_message_unknown_session)
    val text = item.text.orEmpty()
    fun format(id: Int, vararg args: Any): String = string(id).format(*args)
    return when (item.kind) {
        AutonomyLogKind.Wake -> format(R.string.autonomy_log_wake, item.wakeEventCount ?: 0L)
        AutonomyLogKind.Decision -> when (item.decisionStatus) {
            DecisionStatus.Answered -> format(R.string.autonomy_log_decision_answered, text)
            DecisionStatus.Withdrawn -> format(R.string.autonomy_log_decision_withdrawn, text)
            DecisionStatus.Resolved -> format(R.string.autonomy_log_decision_resolved, text)
            else -> format(R.string.autonomy_log_decision_posted, text)
        }
        AutonomyLogKind.Delegation -> when (item.outcome) {
            AutonomyLogOutcome.Imitation -> format(R.string.autonomy_log_imitation, session)
            AutonomyLogOutcome.Refused -> format(R.string.autonomy_log_delegation_refused, session)
            else -> format(R.string.autonomy_log_delegation, session)
        }
        AutonomyLogKind.Action -> {
            val done = item.outcome == AutonomyLogOutcome.Done
            format(if (done) R.string.autonomy_log_plan_integrated else R.string.autonomy_log_plan_integrate_refused, text)
        }
        AutonomyLogKind.Pause -> string(if (item.paused == true) R.string.autonomy_log_paused else R.string.autonomy_log_resumed)
        AutonomyLogKind.ProjectContext ->
            format(R.string.autonomy_log_project_context, session, item.projectName ?: string(R.string.autonomy_log_unknown_project))
        // A kind this app does not know: its text, or the kind as it comes.
        is AutonomyLogKind.Unknown -> item.text ?: item.kind.rawValue
    }
}

/** What an item carries besides its title: the message Koe sent to a session. Null for the rest (a decision's text is its title). */
fun logText(item: AutonomyLogItem): String? = when {
    item.kind == AutonomyLogKind.Delegation -> item.text.nonEmpty()
    else -> null
}

/**
 * Where: the project and the session (not for a delegation, whose title names it), each once; none for a
 * context change, whose title names both.
 */
fun logPlaces(item: AutonomyLogItem): List<String> = when (item.kind) {
    AutonomyLogKind.ProjectContext -> emptyList()
    AutonomyLogKind.Delegation -> originNames(item.projectName, null)
    else -> originNames(item.projectName, item.sessionName)
}

/** A line of a project's context, as a change shows it: kept, taken out or put in. */
data class ContextLine(val text: String, val change: Change) {
    enum class Change { Kept, Removed, Added }
}

/**
 * What a `project_context` item changed, line by line (the longest run of lines kept, the rest taken out then put in);
 * null for any other item, or one without its texts. A text too long to compare reads as all of it out, then all in.
 */
fun contextChange(item: AutonomyLogItem): List<ContextLine>? {
    if (item.kind != AutonomyLogKind.ProjectContext) return null
    val before = item.contextBefore ?: return null
    val after = item.contextAfter ?: return null
    return lineDiff(contextLines(before), contextLines(after))
}

/** [text]'s lines, without the empty one a final newline leaves; none for an empty text. */
private fun contextLines(text: String): List<String> = text.trimEnd('\n').takeIf { it.isNotEmpty() }?.lines().orEmpty()

private fun lineDiff(old: List<String>, new: List<String>): List<ContextLine> {
    if (old.size.toLong() * new.size > MAX_DIFF_CELLS) {
        return old.map { ContextLine(it, ContextLine.Change.Removed) } + new.map { ContextLine(it, ContextLine.Change.Added) }
    }
    // kept[i][j]: the longest run of lines kept between old from i and new from j.
    val kept = Array(old.size + 1) { IntArray(new.size + 1) }
    for (i in old.indices.reversed()) for (j in new.indices.reversed()) {
        kept[i][j] = if (old[i] == new[j]) kept[i + 1][j + 1] + 1 else maxOf(kept[i + 1][j], kept[i][j + 1])
    }
    val lines = mutableListOf<ContextLine>()
    var i = 0
    var j = 0
    while (i < old.size || j < new.size) {
        when {
            i < old.size && j < new.size && old[i] == new[j] -> { lines += ContextLine(old[i], ContextLine.Change.Kept); i++; j++ }
            j == new.size || (i < old.size && kept[i + 1][j] >= kept[i][j + 1]) -> { lines += ContextLine(old[i], ContextLine.Change.Removed); i++ }
            else -> { lines += ContextLine(new[j], ContextLine.Change.Added); j++ }
        }
    }
    return lines
}

/** What a change shows: a line, or a run of lines kept that is folded away. */
sealed interface ContextRow {
    data class Line(val line: ContextLine) : ContextRow
    data class Folded(val count: Int) : ContextRow
}

/**
 * [lines] as the Mac, the iPhone and the desktop show them: each line taken out or put in with [around] kept lines on
 * each side, and every other run of kept lines folded into its count.
 */
fun foldContext(lines: List<ContextLine>, around: Int = CONTEXT_AROUND): List<ContextRow> {
    val changed = lines.indices.filter { lines[it].change != ContextLine.Change.Kept }
    val shown = BooleanArray(lines.size)
    for (i in changed) for (j in maxOf(0, i - around)..minOf(lines.lastIndex, i + around)) shown[j] = true
    val rows = mutableListOf<ContextRow>()
    var hidden = 0
    lines.forEachIndexed { i, line ->
        if (shown[i]) {
            if (hidden > 0) rows += ContextRow.Folded(hidden)
            hidden = 0
            rows += ContextRow.Line(line)
        } else {
            hidden++
        }
    }
    if (hidden > 0) rows += ContextRow.Folded(hidden)
    return rows
}

/** The kept lines shown on each side of a change. */
private const val CONTEXT_AROUND = 2

/** The most line pairs compared for a change (about 4 MB): past it, a context reads as all out, then all in. */
private const val MAX_DIFF_CELLS = 1_000_000L

/** What became of a delegation or an action; null for the rest, and for `done`. */
fun logOutcome(item: AutonomyLogItem): Int? {
    if (item.kind != AutonomyLogKind.Delegation && item.kind != AutonomyLogKind.Action) return null
    return when (item.outcome) {
        AutonomyLogOutcome.Queued -> R.string.autonomy_log_outcome_queued
        AutonomyLogOutcome.Sent -> R.string.autonomy_log_outcome_sent
        AutonomyLogOutcome.Verified -> R.string.autonomy_log_outcome_verified
        AutonomyLogOutcome.Expired -> R.string.autonomy_log_outcome_expired
        AutonomyLogOutcome.Refused -> R.string.autonomy_log_outcome_refused
        AutonomyLogOutcome.Imitation -> R.string.autonomy_log_outcome_imitation
        else -> null
    }
}

/** One item as the screen shows it: what it says, and the session «Go to session» opens while the engine has it. */
data class KoeLogRow(
    val item: AutonomyLogItem,
    /** The session of the item, while the engine still lists it; null hides «Go to session». */
    val sessionId: String?,
) {
    val id: String get() = item.id
}

private fun String?.nonEmpty(): String? = this?.takeIf { it.isNotBlank() }
