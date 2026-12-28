// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatPermissionOutcome
import ai.koecode.koewire.ChatPlanEntryPriority
import ai.koecode.koewire.ChatPlanEntryStatus
import ai.koecode.koewire.ChatToolKind
import ai.koecode.koewire.Diff
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PermissionOption
import ai.koecode.koewire.PermissionOptionKind
import ai.koecode.koewire.Text
import ai.koecode.koewire.ToolOutput
import ai.koecode.state.PermissionDecision
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.ChatThread
import ai.koecode.state.chat.ChatThreadBlock
import ai.koecode.state.chat.ChatThreadStep
import ai.koecode.state.chat.finished
import ai.koecode.state.chat.succeeded
import ai.koecode.state.git.addedLines
import ai.koecode.state.git.removedLines
import androidx.annotation.PluralsRes
import androidx.annotation.StringRes
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

// The models of the work thread's rows: what each row of a block says, whether it opens and whether it starts open,
// with the catalog's texts as references, so the views only draw them. Pure: no Compose, no state, the clock passed
// in. Apple's counterpart is apple/Shared/Models/ChatThreadRows.swift.

/**
 * A text of the thread, resolved by the view: a key of the catalog with its arguments, or the agent's own words (a
 * file's name, a command, an option's name), which are data, not wording.
 */
sealed interface ThreadText {
    data class Res(@StringRes val id: Int, val args: List<Any> = emptyList()) : ThreadText

    data class Plural(@PluralsRes val id: Int, val count: Int, val args: List<Any> = listOf(count)) : ThreadText

    data class Plain(val text: String) : ThreadText
}

// --- The icon and verb of a step ---------------------------------------------------------------------

/**
 * The thread's icons, by name: the view maps each to its Material icon in one `when`. [Tool] is a
 * call's generic icon, for a kind that says nothing of what it does.
 */
enum class ThreadIcon { Description, Search, Edit, NoteAdd, Terminal, Delete, DriveFileMove, Language, Tool }

/** How a step looks by its call's kind: its icon and its verb. The one table of the thread's icons and verbs. */
data class ThreadStepLook(val icon: ThreadIcon, @StringRes val verb: Int?, val name: String? = null) {
    companion object {
        /**
         * [newFile]: an edit that creates its file. [running]: the call is in course («Editando», «Ejecutando»). A kind
         * the thread has no verb for (`think`, `switch_mode`, `other`, an unknown one, none) keeps the generic icon and the
         * call's own text.
         */
        fun of(kind: ChatToolKind?, newFile: Boolean = false, running: Boolean = false, toolName: String? = null): ThreadStepLook {
            val name = toolName?.let(::displayName)
            return when (kind) {
                ChatToolKind.Read -> ThreadStepLook(ThreadIcon.Description, R.string.thread_step_read, name)
                ChatToolKind.Search -> ThreadStepLook(ThreadIcon.Search, R.string.thread_step_searched, name)
                ChatToolKind.Edit -> ThreadStepLook(
                    if (newFile) ThreadIcon.NoteAdd else ThreadIcon.Edit,
                    when {
                        running -> R.string.thread_step_editing
                        newFile -> R.string.thread_step_created
                        else -> R.string.thread_step_edited
                    },
                    name,
                )
                ChatToolKind.Execute -> ThreadStepLook(ThreadIcon.Terminal, if (running) R.string.thread_step_running else R.string.thread_step_ran, name)
                ChatToolKind.Delete -> ThreadStepLook(ThreadIcon.Delete, R.string.thread_step_deleted, name)
                ChatToolKind.Move -> ThreadStepLook(ThreadIcon.DriveFileMove, R.string.thread_step_moved, name)
                ChatToolKind.Fetch -> ThreadStepLook(ThreadIcon.Language, R.string.thread_step_fetched, name)
                ChatToolKind.Think, ChatToolKind.SwitchMode, ChatToolKind.Other, is ChatToolKind.Unknown, null ->
                    ThreadStepLook(ThreadIcon.Tool, null, name)
            }
        }

        fun displayName(name: String): String {
            val parts = name.split("__", limit = 3)
            return if (parts.size == 3 && parts[0] == "mcp") parts[1] + " · " + parts[2] else name
        }
    }
}

/** The state conveyed by the step icon. */
enum class ThreadStepState {
    Running, Succeeded, Failed;

    /** Its accessibility label. */
    @get:StringRes
    val label: Int
        get() = when (this) {
            Running -> R.string.tool_running
            Succeeded -> R.string.tool_succeeded
            Failed -> R.string.tool_failed
        }

    companion object {
        fun of(call: ChatEntry.Tool): ThreadStepState = when {
            !call.finished -> Running
            !call.succeeded -> Failed
            else -> Succeeded
        }
    }
}

// --- Pieces common to the rows -----------------------------------------------------------------------

/** The thread's durations, times and paths, written the same way in every row. */
object ThreadFormat {
    fun stepDuration(start: Long, now: Long): String? =
        (now - start).takeIf { it >= 10_000 }?.let { duration(it / 1000 * 1000) }

    /** A command as a shell's line shows it: «$ npm test», as a terminal does in every language. */
    fun prompt(command: String): String = "$ $command"

    /**
     * A duration as the thread writes it: «<1 s», «6 s», «1 min 4 s», «1 h 2 min». [rounded] gives whole minutes from
     * one minute on («4 min»), for a finished turn's line. The unit symbols are the only literals of the thread, here
     * alone, as in Apple's ThreadFormat: they are the same in every language the app speaks.
     */
    fun duration(milliseconds: Long, rounded: Boolean = false): String {
        if (milliseconds < 1000) return "<1 s"
        var seconds = (milliseconds + 500) / 1000
        if (rounded && seconds >= 60) seconds = (seconds + 30) / 60 * 60
        val hours = seconds / 3600
        val minutes = seconds % 3600 / 60
        val rest = seconds % 60
        return when {
            hours > 0 -> if (minutes > 0) "$hours h $minutes min" else "$hours h"
            minutes > 0 -> if (rest > 0) "$minutes min $rest s" else "$minutes min"
            else -> "$rest s"
        }
    }

    /** A turn's range of times: «9:33–9:37», with an en dash, or one time when both are written the same. */
    fun range(start: Long, end: Long, time: (Long) -> String = ::shortTime): String {
        val from = time(start)
        val to = time(end)
        return if (from == to) from else "$from–$to"
    }

    /** The phone's short time of day of a unix-ms instant. */
    fun shortTime(millis: Long): String =
        DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).format(Instant.ofEpochMilli(millis).atZone(ZoneId.systemDefault()))

    /** A path's last component, the file's name. */
    fun fileName(path: String): String = path.split('/', '\\').lastOrNull { it.isNotEmpty() } ?: path

    /**
     * KoeWire gives a path inside the session's folder relative to it and one outside it absolute: only a relative one
     * opens in the session's Files.
     */
    fun projectPath(path: String): String? {
        if (path.startsWith('/') || path.startsWith('\\') || '\u0000' in path) return null
        if (path.endsWith('/') || path.endsWith('\\') || path.endsWith("/.") || path.endsWith("\\.")) return null
        val parts = path.split('/', '\\').filter { it.isNotEmpty() && it != "." }
        if (parts.any { it == ".." || ':' in it } || parts.firstOrNull()?.startsWith('~') != false) return null
        return parts.joinToString("/").takeUnless { it.isBlank() }
    }

    /** The disclosure's accessibility label of a row that opens. */
    @StringRes
    fun disclosureLabel(open: Boolean): Int = if (open) R.string.hide_details else R.string.show_details

    /** The input fields that hold what a call works on, by kind: the command, the pattern or query, the address. */
    private fun subjectFields(kind: ChatToolKind?): List<String> = when (kind) {
        ChatToolKind.Execute -> listOf("command", "cmd")
        ChatToolKind.Search -> listOf("pattern", "query")
        ChatToolKind.Fetch -> listOf("query", "url")
        else -> emptyList()
    }

    /**
     * What the call works on, as the agent named it: its command, pattern, query or address from the input, whole;
     * else its name (an ACP agent's title).
     */
    fun subject(call: ChatEntry.Tool): String {
        val input = call.tool.input
        for (field in subjectFields(call.tool.kind)) {
            when (val value = input?.get(field)) {
                is KoeValue.Str -> if (value.value.isNotEmpty()) return value.value
                is KoeValue.Arr -> {
                    val words = value.value.mapNotNull { (it as? KoeValue.Str)?.value }
                    if (words.isNotEmpty() && words.size == value.value.size) return words.joinToString(" ")
                }
                else -> Unit
            }
        }
        return call.tool.name
    }

    /** The file a call works on: its diff's, else its first location's. */
    fun path(call: ChatEntry.Tool): String? =
        call.tool.diff?.filePath?.takeIf { it.isNotEmpty() } ?: call.tool.locations?.firstOrNull()?.path
}

/**
 * Use the localized kind for answers, keeping agent labels for custom options.
 * When no choice is recorded, use the outcome if known.
 */
object ThreadPermissionAnswer {
    fun text(permission: ChatPermission): ThreadText? {
        val chosen = permission.optionId?.let { id -> permission.options?.firstOrNull { it.optionId == id } }
        if (chosen != null) return ThreadPermissionButton.title(chosen, answered = true)
        return when (permission.outcome) {
            ChatPermissionOutcome.Allowed -> ThreadText.Res(R.string.allow)
            ChatPermissionOutcome.AllowedAlways -> ThreadText.Res(R.string.always)
            ChatPermissionOutcome.Denied -> ThreadText.Res(R.string.deny)
            else -> null
        }
    }

    fun text(entry: ChatEntry.Permission?): ThreadText? = entry?.let { text(it.permission) }
}

// --- A step's row ------------------------------------------------------------------------------------

data class ThreadFile(val path: String, val line: Long? = null) {
    companion object {
        fun of(call: ChatEntry.Tool): ThreadFile? {
            val path = ThreadFormat.path(call) ?: return null
            val normalized = ThreadFormat.projectPath(path) ?: return null
            val location = call.tool.locations?.firstOrNull { ThreadFormat.projectPath(it.path) == normalized && (it.line ?: 0) > 0 }
            return ThreadFile(path, location?.line)
        }
    }
}

internal fun ChatThreadStep.runningSince(): Long? = when (this) {
    is ChatThreadStep.Tool -> call.ts.takeUnless { call.finished }
    is ChatThreadStep.Group -> calls.filterNot { it.finished }.minOfOrNull { it.ts }
    else -> null
}

/** The model of one step of the thread, by what it is. */
sealed interface ThreadStepRow {
    val file: ThreadFile? get() = null
    val state: ThreadStepState
    val result: ToolOutput? get() = null
    val output: String? get() = result?.text?.takeUnless { it.isBlank() }
    val lastLines: ThreadText? get() = if (result?.truncated == true) output?.let {
        ThreadText.Plural(R.plurals.thread_output_last_lines, it.count { char -> char == '\n' } + 1)
    } else null
    val failure: ThreadText? get() {
        if (state != ThreadStepState.Failed) return null
        val signal = result?.signal
        val code = result?.exitCode
        return when {
            !signal.isNullOrBlank() -> ThreadText.Res(R.string.thread_exit_signal, listOf(signal))
            code != null && code != 0L -> ThreadText.Res(R.string.thread_exit_code, listOf(code.toInt()))
            else -> ThreadText.Res(R.string.tool_failed)
        }
    }

    val id: String

    /** It has something to show open. */
    val opens: Boolean

    /** It starts open. */
    val opensByDefault: Boolean

    companion object {
        fun of(step: ChatThreadStep): ThreadStepRow = when (step) {
            is ChatThreadStep.Group -> ThreadGroupRow.of(step)
            is ChatThreadStep.Tool -> when (step.call.tool.kind) {
                ChatToolKind.Edit -> ThreadEditRow.of(step)
                ChatToolKind.Execute -> ThreadCommandRow.of(step)
                else -> ThreadToolRow.of(step)
            }
            is ChatThreadStep.Permission -> ThreadToolRow.answered(step.entry)
        }
    }
}

/** Reads and searches in a row: «Leyó 3 archivos y buscó «X»», which opens with the list of the paths and searches. */
data class ThreadGroupRow(
    override val id: String,
    val icon: ThreadIcon,
    val parts: List<Part>,
    val acpTitle: String,
    /** «Leyó 3 archivos», or «Buscó «X»» without reads. */
    val title: ThreadText,
    /** «y buscó «X»» after the reads; null without searches or without reads. */
    val detail: ThreadText?,
    override val state: ThreadStepState,
    val entries: List<Entry>,
) : ThreadStepRow {
    /** A path read, with «línea N» when there is one, or what was searched, with its result when known. */
    data class Part(val name: String, val value: ThreadText)
    data class Entry(val id: String, val search: Boolean, val text: String, val detail: ThreadText?, val file: ThreadFile? = null)

    override val opens: Boolean get() = entries.isNotEmpty()
    override val opensByDefault: Boolean get() = false

    companion object {
        fun of(group: ChatThreadStep.Group): ThreadGroupRow {
            val reads = group.reads
            val searches = group.searches
            val query = searches.singleOrNull()?.let(ThreadFormat::subject)
            val icon: ThreadIcon
            val title: ThreadText
            val detail: ThreadText?
            if (reads > 0) {
                icon = ThreadIcon.Description
                title = ThreadText.Plural(R.plurals.thread_group_read, reads)
                detail = when {
                    query != null -> ThreadText.Res(R.string.thread_group_and_searched_query, listOf(query))
                    searches.isEmpty() -> null
                    else -> ThreadText.Plural(R.plurals.thread_group_and_searched_times, searches.size)
                }
            } else {
                icon = ThreadIcon.Search
                title = query?.let { ThreadText.Res(R.string.thread_group_searched_query, listOf(it)) }
                    ?: ThreadText.Plural(R.plurals.thread_group_searched_times, searches.size)
                detail = null
            }
            val entries = group.calls.map { call ->
                if (call.tool.kind == ChatToolKind.Search) {
                    Entry(call.id, search = true, text = ThreadFormat.subject(call), detail = call.tool.detail?.resultInfo?.let { ThreadText.Plain(it) })
                } else {
                    val location = call.tool.locations?.firstOrNull()
                    Entry(
                        call.id,
                        search = false,
                        file = location?.let { ThreadFile.of(call) },
                        text = location?.path ?: ThreadFormat.subject(call),
                        detail = location?.line?.let { ThreadText.Res(R.string.thread_line, listOf(it.toInt())) },
                    )
                }
            }
            val state = if (group.calls.any { !it.finished }) ThreadStepState.Running else ThreadStepState.Succeeded
            val parts = group.calls.groupBy { it.tool.name }.map { (name, calls) ->
                val value = when {
                    calls.first().tool.kind == ChatToolKind.Read -> ThreadText.Plural(R.plurals.thread_group_files, calls.size)
                    calls.size == 1 -> ThreadText.Plain(ThreadFormat.subject(calls.single()))
                    else -> ThreadText.Plural(R.plurals.thread_group_searches, calls.size)
                }
                Part(ThreadStepLook.displayName(name), value)
            }
            val acpTitle = group.calls.joinToString(" · ") { call ->
                ThreadFormat.path(call)?.let(ThreadFormat::fileName) ?: ThreadFormat.subject(call)
            }
            return ThreadGroupRow(group.id, icon, parts, acpTitle, title, detail, state, entries)
        }
    }
}

/**
 * An edit: «Editó nombre +N −M», «Creó» for a new file, «Editando» while in course (which does not open). It opens to
 * the diff's rows, headed by the path, the cut notice and «Abrir en Archivos» when the file is inside the project.
 */
data class ThreadEditRow(
    override val id: String,
    val look: ThreadStepLook,
    /** The file's name. */
    val name: String,
    /** Its path as the engine gave it, for the diff's header and «Abrir en Archivos». */
    val path: String?,
    override val state: ThreadStepState,
    /** Null without a diff or while in course: the row shows no counts. Each one follows [ThreadCounts]. */
    val additions: Int?,
    val deletions: Int?,
    val diff: Diff?,
    /** The notice over a cut diff (`Diff.truncated`). */
    val truncatedNotice: ThreadText?,
    override val file: ThreadFile?,
    override val result: ToolOutput?,
    override val opens: Boolean,
    override val opensByDefault: Boolean,
    /** The answered permission's choice, in grey at the end. */
    val answer: ThreadText?,
) : ThreadStepRow {
    companion object {
        fun of(step: ChatThreadStep.Tool): ThreadEditRow {
            val call = step.call
            val running = !call.finished
            val diff = call.tool.diff
            val path = ThreadFormat.path(call)
            val result = call.tool.output.takeIf { !running }
            val opens = (!running && diff != null) || !result?.text.isNullOrBlank()
            return ThreadEditRow(
                id = call.id,
                look = ThreadStepLook.of(ChatToolKind.Edit, toolName = call.tool.name, newFile = diff?.isNewFile == true, running = running),
                name = path?.let(ThreadFormat::fileName) ?: ThreadFormat.subject(call),
                path = path,
                state = ThreadStepState.of(call),
                // No counts while the edit is in course, as on the Apple apps and the desktop; «−0» never.
                additions = diff?.takeIf { !running }?.let { ThreadCounts.of(addedLines(it.hunks).toLong(), removedLines(it.hunks).toLong()).added?.toInt() },
                deletions = diff?.takeIf { !running }?.let { ThreadCounts.of(addedLines(it.hunks).toLong(), removedLines(it.hunks).toLong()).removed?.toInt() },
                diff = diff,
                truncatedNotice = if (diff?.truncated == true) ThreadText.Res(R.string.thread_diff_truncated) else null,
                file = ThreadFile.of(call),
                result = result,
                opens = opens,
                opensByDefault = opens && step.opensByDefault,
                answer = ThreadPermissionAnswer.text(step.permission),
            )
        }
    }
}

/** The command and its output. Only a command missing from the header in full needs a prompt in the detail. */
data class ThreadCommandRow(
    override val id: String,
    val look: ThreadStepLook,
    /** The command, whole. */
    val command: String,
    override val state: ThreadStepState,
    /** The output's header: «$ orden». */
    val prompt: String,
    override val result: ToolOutput?,
    override val opens: Boolean,
    override val opensByDefault: Boolean,
    val answer: ThreadText?,
) : ThreadStepRow {
    fun needsPrompt(clipped: Boolean, titleOnly: Boolean): Boolean =
        clipped || (titleOnly && command != look.name) || command.any { it == '\n' || it == '\r' }

    companion object {
        fun of(step: ChatThreadStep.Tool): ThreadCommandRow {
            val call = step.call
            val running = !call.finished
            val command = ThreadFormat.subject(call)
            val output = call.tool.output.takeIf { !running }
            val opens = !output?.text.isNullOrBlank()
            return ThreadCommandRow(
                id = call.id,
                look = ThreadStepLook.of(ChatToolKind.Execute, toolName = call.tool.name, running = running),
                command = command,
                state = ThreadStepState.of(call),
                prompt = ThreadFormat.prompt(command),
                result = output,
                opens = opens,
                opensByDefault = opens && step.opensByDefault,
                answer = ThreadPermissionAnswer.text(step.permission),
            )
        }
    }
}

/**
 * Any other step: a read or search on its own (one that failed), a delete, a move, a fetch, a call without a kind or
 * of a kind the thread has no verb for, or an answered permission without its call. A call the thread has no verb for
 * keeps the generic icon, its tool's name ([title]) and its own summary ([obj]), and opens to its detail when
 * it has one ([opens]). Any call can also carry output.
 */
data class ThreadToolRow(
    override val id: String,
    val look: ThreadStepLook,
    /** The tool's name, for a call without a verb; null with one. */
    val title: String?,
    /** The file, the address or what was searched; the call's own summary for a call without a verb. */
    val obj: String?,
    override val state: ThreadStepState,
    val answer: ThreadText?,
    override val file: ThreadFile? = null,
    override val result: ToolOutput? = null,
    override val opensByDefault: Boolean = false,
    override val opens: Boolean,
) : ThreadStepRow {
    companion object {
        fun of(step: ChatThreadStep.Tool): ThreadToolRow {
            val call = step.call
            val tool = call.tool
            val look = ThreadStepLook.of(
                tool.kind, running = !call.finished,
                toolName = tool.name,
            )
            val answer = ThreadPermissionAnswer.text(step.permission)
            val result = tool.output.takeIf { call.finished }
            val hasOutput = !result?.text.isNullOrBlank()
            if (look.verb == null) {
                return ThreadToolRow(
                    id = call.id,
                    look = look,
                    title = tool.name,
                    obj = ToolText.summary(tool.detail?.primaryInfo, tool.input),
                    state = ThreadStepState.of(call),
                    answer = answer,
                    result = result,
                    opens = hasOutput || ToolText.hasDetail(tool),
                    opensByDefault = hasOutput && step.opensByDefault,
                )
            }
            val path = when (tool.kind) {
                ChatToolKind.Read, ChatToolKind.Delete, ChatToolKind.Move -> ThreadFormat.path(call)
                else -> null
            }
            val file = path?.let { ThreadFile.of(call) }
            val obj = path?.let(ThreadFormat::fileName) ?: ThreadFormat.subject(call)
            return ThreadToolRow(
                call.id, look, title = null, obj = obj, ThreadStepState.of(call), answer,
                file = file, result = result, opens = hasOutput, opensByDefault = hasOutput && step.opensByDefault,
            )
        }

        /** An answered permission whose call the chat does not have: the tool's name, what the agent asked, the answer. */
        fun answered(entry: ChatEntry.Permission): ThreadToolRow {
            val permission = entry.permission
            return ThreadToolRow(
                id = entry.id,
                look = ThreadStepLook.of(null),
                title = permission.tool,
                obj = null,
                state = if (permission.outcome == ChatPermissionOutcome.Denied) ThreadStepState.Failed else ThreadStepState.Succeeded,
                answer = ThreadPermissionAnswer.text(permission),
                opens = false,
            )
        }
    }
}

// --- The other blocks --------------------------------------------------------------------------------

/**
 * The plan bar above the chat bar: the progress, «N de M» and the step in course; it unfolds upwards with every
 * entry. It shows the last turn's plan while the turn works, changed in place by each revision, and goes when the
 * turn ends.
 */
data class ThreadPlanBar(
    /** The plan item's id. */
    val id: String,
    val title: ThreadText,
    val entries: List<Entry>,
    val done: Int,
    val total: Int,
    /** «2 de 5». */
    val progress: ThreadText,
    /** The entry in course, if any. */
    val current: String?,
) {
    data class Entry(
        val content: String,
        val state: State,
        /** For TalkBack: «Hecho», «En curso», «Pendiente», or an unknown status as it came. */
        val stateLabel: ThreadText,
        /** «Prioridad alta», in orange; null otherwise. */
        val priority: ThreadText?,
    ) {
        enum class State { Done, InProgress, Pending }
    }

    /** From 0 to 1. */
    val fraction: Float get() = if (total == 0) 0f else done.toFloat() / total

    companion object {
        /** The bar of a chat's entries; null when the last turn has no plan or has ended ([working], as the rule's). */
        fun of(entries: List<ChatEntry>, working: Boolean): ThreadPlanBar? {
            if (!working) return null
            val start = entries.indexOfLast(ChatThread::startsTurn).coerceAtLeast(0)
            val plan = entries.drop(start).lastOrNull { it is ChatEntry.Plan } as ChatEntry.Plan? ?: return null
            return of(plan)
        }

        fun of(plan: ChatEntry.Plan): ThreadPlanBar {
            val entries = plan.plan.entries.map { entry ->
                val (state, label) = when (val status = entry.status) {
                    ChatPlanEntryStatus.Completed -> Entry.State.Done to ThreadText.Res(R.string.tool_succeeded)
                    ChatPlanEntryStatus.InProgress -> Entry.State.InProgress to ThreadText.Res(R.string.tool_running)
                    ChatPlanEntryStatus.Pending -> Entry.State.Pending to ThreadText.Res(R.string.pending)
                    is ChatPlanEntryStatus.Unknown -> Entry.State.Pending to ThreadText.Plain(status.raw)
                }
                Entry(
                    content = entry.content,
                    state = state,
                    stateLabel = label,
                    priority = if (entry.priority == ChatPlanEntryPriority.High) ThreadText.Res(R.string.thread_plan_high_priority) else null,
                )
            }
            val done = entries.count { it.state == Entry.State.Done }
            return ThreadPlanBar(
                id = plan.id,
                title = ThreadText.Res(R.string.thread_plan_title),
                entries = entries,
                done = done,
                total = entries.size,
                progress = ThreadText.Res(R.string.thread_plan_progress, listOf(done, entries.size)),
                current = entries.firstOrNull { it.state == Entry.State.InProgress }?.content,
            )
        }
    }
}

/**
 * The counts a line shows, as the Apple apps and the desktop write them: «+N» unless the change only removed lines,
 * and «−M» only when it removed some, so a new file is «+18», never «+18 −0».
 */
data class ThreadCounts(val added: Long?, val removed: Long?) {
    companion object {
        fun of(additions: Long, deletions: Long) = ThreadCounts(additions.takeIf { it > 0 || deletions == 0L }, deletions.takeIf { it > 0 })
    }
}

/**
 * The turn's line at its end: «9:33–9:37 · 4 min · 9 pasos» once finished; «Trabajando · 1 min 4 s» with the spinner
 * while it works, counted from its start, which the view ticks each second.
 */
data class ThreadTurnLine(val id: String, val working: Boolean, val text: ThreadText) {
    companion object {
        /** [now]: the clock, for the turn in course. [time]: how a time of day is written. */
        fun of(meta: ChatThreadBlock.Meta, now: Long, time: (Long) -> String = ThreadFormat::shortTime): ThreadTurnLine {
            if (meta.working) {
                val elapsed = (now - meta.start).coerceAtLeast(1000)
                return ThreadTurnLine(meta.id, true, ThreadText.Res(if (meta.thinking) R.string.thread_thinking else R.string.thread_working, listOf(ThreadFormat.duration(elapsed))))
            }
            val range = ThreadFormat.range(meta.start, meta.end, time)
            val duration = ThreadFormat.duration((meta.end - meta.start).coerceAtLeast(0), rounded = true)
            return ThreadTurnLine(meta.id, false, ThreadText.Plural(R.plurals.thread_turn_meta, meta.steps, listOf(range, duration, meta.steps)))
        }
    }
}

/**
 * What a user's message says under its bubble, only when there is something to say: «En cola» while it waits for the
 * connection, «No enviado» with «Reintentar», «Cancelado». Sending online, received and delivered say nothing.
 */
enum class ThreadDeliveryMark(@StringRes val text: Int) {
    Queued(R.string.message_queued),
    NotSent(R.string.message_not_sent),
    Cancelled(R.string.message_cancelled),
    ;

    /** «Reintentar», on a message that was not sent: it sends the same message again. */
    @get:StringRes
    val retry: Int? get() = if (this == NotSent) R.string.retry else null

    val failure: Boolean get() = this == NotSent

    companion object {
        fun of(delivery: ChatEntry.Delivery, online: Boolean): ThreadDeliveryMark? = when (delivery) {
            ChatEntry.Delivery.Sending -> if (online) null else Queued
            ChatEntry.Delivery.Received, ChatEntry.Delivery.Delivered -> null
            ChatEntry.Delivery.Failed -> NotSent
            ChatEntry.Delivery.Discarded -> Cancelled
        }
    }
}

/**
 * The texts of the permission card in the thread: its title by the call's kind («¿Ejecutar esta orden?» with the
 * command, «¿Editar este archivo?» or «¿Crear este archivo?» with the diff, else «Permiso requerido» with the tool and
 * the agent's message). Its buttons are [ThreadPermissionButton]'s.
 */
data class ThreadPermissionPrompt(
    val id: String,
    val title: ThreadText,
    val command: String?,
    val diff: Diff?,
    val tool: String?,
    val message: Text?,
) {
    /** What the card says over a diff the engine cut: whoever approves the edit does not see all of it. */
    val truncatedNotice: ThreadText? get() = if (diff?.truncated == true) ThreadText.Res(R.string.thread_diff_truncated) else null

    companion object {
        fun of(block: ChatThreadBlock.Permission): ThreadPermissionPrompt {
            val call = block.call
            val permission = block.entry.permission
            val diff = call?.tool?.diff
            return when {
                call?.tool?.kind == ChatToolKind.Execute ->
                    ThreadPermissionPrompt(block.id, ThreadText.Res(R.string.thread_permission_run_command), ThreadFormat.subject(call), null, null, null)
                call?.tool?.kind == ChatToolKind.Edit && diff != null -> ThreadPermissionPrompt(
                    block.id,
                    ThreadText.Res(if (diff.isNewFile) R.string.thread_permission_create_file else R.string.thread_permission_edit_file),
                    null,
                    diff,
                    null,
                    null,
                )
                else -> ThreadPermissionPrompt(block.id, ThreadText.Res(R.string.permission_required), null, null, permission.tool, permission.message)
            }
        }
    }
}

/**
 * One button of the permission card, one per option, full width and stacked: the agent's name for it, else the app's
 * for its kind. The first is filled; a rejection is drawn in red; [option] is what pressing it answers.
 */
data class ThreadPermissionButton(
    val id: String,
    val title: ThreadText,
    val primary: Boolean,
    val reject: Boolean,
    /** What pressing it sends: the option with its kind's decision and its id. */
    val option: PermissionOption,
) {
    /** The decision of its kind, which the voice sends alone. */
    val decision: PermissionDecision get() = PermissionDecision.of(option.kind)

    companion object {
        /**
         * The card's buttons: one per [options], the request's. An option of a kind this app does not know and with no
         * name has nothing to call it.
         */
        fun of(options: List<PermissionOption>): List<ThreadPermissionButton> =
            options.filter { !it.name.isNullOrEmpty() || it.kind.isKnown }.mapIndexed { index, option ->
                ThreadPermissionButton(
                    id = option.optionId,
                    title = title(option),
                    primary = index == 0,
                    reject = option.kind == PermissionOptionKind.RejectOnce || option.kind == PermissionOptionKind.RejectAlways,
                    option = option,
                )
            }

        /** The agent's name for an option, else the app's name for its kind. */
        fun title(option: PermissionOption, answered: Boolean = false): ThreadText {
            if (!answered || !option.kind.isKnown) option.name?.takeIf { it.isNotEmpty() }?.let { return ThreadText.Plain(it) }
            return when (option.kind) {
                PermissionOptionKind.AllowOnce -> ThreadText.Res(R.string.allow)
                PermissionOptionKind.AllowAlways -> ThreadText.Res(R.string.always)
                PermissionOptionKind.RejectOnce, PermissionOptionKind.RejectAlways -> ThreadText.Res(R.string.deny)
                else -> ThreadText.Plain(option.kind.rawValue)
            }
        }
    }
}
