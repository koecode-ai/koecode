// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.chat

import ai.koecode.koewire.ChatPeerKind
import ai.koecode.koewire.ChatToolKind
import ai.koecode.koewire.ChatToolState

/**
 * The one rule of the chat's work thread: a session's chat entries as the blocks its view draws. Pure Kotlin, no
 * Compose. Its table of cases is the common one, `assets/chat-thread/cases.json`, which the Apple apps and the desktop
 * follow too (its README states the rule); `ChatThreadCasesTest` reads it where it is.
 *
 * An entry without the thread's fields (an old history) is drawn plain: a call
 * without `kind` is never grouped, and without a diff or an output it does not open.
 */
object ChatThread {
    /** The blocks of [entries], oldest first. [working]: the session's last turn is in course. */
    fun blocks(entries: List<ChatEntry>, working: Boolean): List<ChatThreadBlock> {
        // A permission goes with its call when the chat has it: pending, it takes the call's place; answered, it is
        // part of the call's step.
        val callIds = entries.filterIsInstance<ChatEntry.Tool>().filter(::isCall).map { it.tool.toolUseId }.toSet()
        val permissionOfCall = HashMap<String, ChatEntry.Permission>()
        for (entry in entries) {
            val toolUseId = (entry as? ChatEntry.Permission)?.permission?.toolUseId ?: continue
            if (toolUseId in callIds) permissionOfCall[toolUseId] = entry
        }
        // Replace a loaded launch in place. A child can also arrive on its own page.
        val calls = mutableMapOf<String, Int>()
        val rows = mutableListOf<ChatEntry>()
        for (entry in entries) {
            if (entry is ChatEntry.Tool) {
                if (entry.tool.agentId != null && entry.tool.state != ChatToolState.Denied) continue
                if (entry.tool.toolUseId.isNotEmpty()) calls[entry.tool.toolUseId] = rows.size
            } else if (entry is ChatEntry.Subagent) {
                val index = calls[entry.subagent.toolUseId]
                if (index != null) {
                    rows[index] = entry
                    continue
                }
            }
            rows += entry
        }
        val turns = mutableListOf<MutableList<ChatEntry>>()
        for (entry in rows) {
            if (turns.isEmpty() || startsTurn(entry)) turns += mutableListOf(entry) else turns.last() += entry
        }
        return turns.flatMapIndexed { index, turn ->
            Turn(turn, inCourse = working && index == turns.lastIndex, callIds, permissionOfCall).blocks()
        }
    }

    /**
     * A user prompt, or a message from another session that the agent answers in a turn of its own (not a subagent's
     * report, which is part of the turn that launched it).
     */
    fun startsTurn(entry: ChatEntry): Boolean = when (entry) {
        is ChatEntry.User -> true
        is ChatEntry.Peer -> !entry.peer.outgoing && entry.peer.peerKind != ChatPeerKind.Subagent
        else -> false
    }

    /** A main call drawn as a step. A blocked main call keeps its own row. */
    fun isCall(entry: ChatEntry.Tool): Boolean = entry.tool.agentId == null && entry.tool.denialReason == null

    /** One turn's blocks. */
    private class Turn(
        private val entries: List<ChatEntry>,
        private val inCourse: Boolean,
        private val callIds: Set<String>,
        private val permissionOfCall: Map<String, ChatEntry.Permission>,
    ) {
        private val out = mutableListOf<ChatThreadBlock>()
        private val steps = mutableListOf<ChatThreadStep>()
        private var stepCount = 0
        private var hasAgent = false
        private var waits = false
        private var thinking = false

        fun blocks(): List<ChatThreadBlock> {
            entries.forEach(::add)
            flush()
            // While the turn waits on a permission, the card is what the user sees.
            val first = entries.firstOrNull()
            val last = entries.lastOrNull()
            if (first != null && last != null && ((inCourse && !waits) || (!inCourse && hasAgent))) {
                out += ChatThreadBlock.Meta(
                    id = "meta-${first.id}",
                    start = first.ts,
                    end = last.ts,
                    steps = stepCount,
                    working = inCourse,
                    thinking = inCourse && thinking,
                )
            }
            return out
        }

        private fun flush() {
            if (steps.isEmpty()) return
            out += ChatThreadBlock.Steps(steps.toList())
            steps.clear()
        }

        private fun cut(block: ChatThreadBlock) {
            flush()
            out += block
        }

        private fun add(entry: ChatEntry) {
            when (entry) {
                is ChatEntry.User -> cut(ChatThreadBlock.User(entry))
                is ChatEntry.Assistant -> {
                    hasAgent = true
                    cut(ChatThreadBlock.Text(entry))
                }
                is ChatEntry.Thought -> {
                    hasAgent = true
                    thinking = entry.thought.durationMs == null
                }
                is ChatEntry.Tool -> if (isCall(entry)) {
                    addCall(entry)
                } else {
                    // Blocked by the automatic mode: a row of its own, still one of the turn's steps.
                    hasAgent = true
                    stepCount += 1
                    cut(ChatThreadBlock.Row(entry))
                }
                is ChatEntry.Permission -> addPermission(entry)
                is ChatEntry.Files -> Unit
                // The plan is the bar above the chat bar.
                is ChatEntry.Plan -> Unit
                is ChatEntry.Subagent, is ChatEntry.Peer, is ChatEntry.Status, is ChatEntry.Error ->
                    cut(ChatThreadBlock.Row(entry))
            }
        }

        private fun addPermission(entry: ChatEntry.Permission) {
            // With its call, it is drawn where the call is.
            if (entry.permission.toolUseId?.let { it in callIds } == true) return
            hasAgent = true
            stepCount += 1
            if (entry.isPending) {
                waits = true
                cut(ChatThreadBlock.Permission(entry, call = null))
            } else {
                steps += ChatThreadStep.Permission(entry)
            }
        }

        private fun addCall(call: ChatEntry.Tool) {
            hasAgent = true
            stepCount += 1
            val permission = permissionOfCall[call.tool.toolUseId]
            if (permission != null && permission.isPending) {
                waits = true
                cut(ChatThreadBlock.Permission(permission, call))
                return
            }
            if (permission == null && groups(call)) {
                val group = steps.lastOrNull() as? ChatThreadStep.Group
                if (group != null) {
                    steps[steps.lastIndex] = ChatThreadStep.Group(group.calls + call)
                } else {
                    steps += ChatThreadStep.Group(listOf(call))
                }
                return
            }
            steps += ChatThreadStep.Tool(call, permission, opensByDefault = opens(call))
        }

        /** Reads and searches that did not fail join their neighbours; a call without `kind` never. */
        private fun groups(call: ChatEntry.Tool): Boolean {
            val kind = call.tool.kind
            if (kind != ChatToolKind.Read && kind != ChatToolKind.Search) return false
            return call.succeeded || !call.finished
        }

        /**
         * Everything starts folded with its counts in sight: only a call that failed starts open, on its output.
         * Nothing to show, nothing to open.
         */
        private fun opens(call: ChatEntry.Tool): Boolean =
            call.finished && !call.succeeded && !call.tool.output?.text.isNullOrBlank()
    }
}

/** The call has ended, well or not. */
val ChatEntry.Tool.finished: Boolean get() = tool.state != ChatToolState.Running

/** The call has not failed nor been denied (a running one has not either). */
val ChatEntry.Tool.succeeded: Boolean get() = tool.state != ChatToolState.Failed && tool.state != ChatToolState.Denied

/** The permission waits for the user: it has no outcome yet. */
val ChatEntry.Permission.isPending: Boolean get() = permission.outcome == null

/** A block of the work thread: what one view draws. Blocks carry entries and data, never texts. */
sealed interface ChatThreadBlock {
    /** Unique within the chat, so a view can key it (and its open steps). */
    val id: String

    /** A user prompt, in its bubble. */
    data class User(val entry: ChatEntry.User) : ChatThreadBlock {
        override val id: String get() = entry.id
    }

    /** The agent's text, without a bubble. */
    data class Text(val entry: ChatEntry.Assistant) : ChatThreadBlock {
        override val id: String get() = entry.id
    }

    /** A permission waiting for the user, as a card where its [call] is; [call] is null when the chat lacks it. */
    data class Permission(val entry: ChatEntry.Permission, val call: ChatEntry.Tool?) : ChatThreadBlock {
        override val id: String get() = entry.id
    }

    /** What the agent did between two of the others: one line per step on a thin rail. */
    data class Steps(val steps: List<ChatThreadStep>) : ChatThreadBlock {
        override val id: String get() = "steps-${steps.firstOrNull()?.id.orEmpty()}"
    }

    /**
     * The end of a turn: the time of its first entry and of its last (unix-ms), how many steps it took (its calls and
     * its permissions without a call), and whether it is in course («Trabajando · 1 min 4 s», counted from [start]).
     */
    data class Meta(
        override val id: String,
        val start: Long,
        val end: Long,
        val steps: Int,
        val working: Boolean,
        val thinking: Boolean = false,
    ) : ChatThreadBlock

    /**
     * Any other entry, drawn on its own, outside the turn's steps: another session's message, Koe's, a subagent's
     * card or call, a status line, an error, a call blocked by the automatic mode.
     */
    data class Row(val entry: ChatEntry) : ChatThreadBlock {
        override val id: String get() = entry.id
    }
}

/** One step of the thread. */
sealed interface ChatThreadStep {
    val id: String

    /** Consecutive reads and searches: «Leyó 3 archivos y buscó «X»». */
    data class Group(val calls: List<ChatEntry.Tool>) : ChatThreadStep {
        override val id: String get() = "group-${calls.firstOrNull()?.id.orEmpty()}"
        val reads: Int get() = calls.count { it.tool.kind == ChatToolKind.Read }
        val searches: List<ChatEntry.Tool> get() = calls.filter { it.tool.kind == ChatToolKind.Search }
    }

    /**
     * One call, with the answered [permission] it asked, if any. [opensByDefault]: only a call that failed, with its
     * output.
     */
    data class Tool(
        val call: ChatEntry.Tool,
        val permission: ChatEntry.Permission?,
        val opensByDefault: Boolean,
    ) : ChatThreadStep {
        override val id: String get() = call.id
    }

    /** An answered permission whose call the chat does not have. */
    data class Permission(val entry: ChatEntry.Permission) : ChatThreadStep {
        override val id: String get() = entry.id
    }
}
