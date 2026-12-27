// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice.session

import ai.koecode.connection.ASK_USER_QUESTION_TOOL
import ai.koecode.connection.currentQuestion
import ai.koecode.connection.isQuestion
import ai.koecode.connection.isWithKoe
import ai.koecode.connection.offersAllowAlways
import ai.koecode.koewire.ChatStatusCode
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.Text
import ai.koecode.state.ClientState
import ai.koecode.state.SessionPhase
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import ai.koecode.state.isBackgroundTurn
import ai.koecode.state.isInTurn
import ai.koecode.state.phase
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.fsm.VoiceSessionSnapshot

/**
 * What voice reads from one session's KoeWire state (the session half of Swift's `VoiceServicesAdapter`, whose
 * `processAppEvent` got the Mac's events one by one): the [snapshot] the voice table reads at each event,
 * and the [VoiceEvent]s that two consecutive states of the session mean ([next]).
 *
 * Pure Kotlin, no Android; one instance per session voice follows, fed every [ClientState] in order from
 * one thread. The first state it sees is only remembered: what the session already was (a turn under way,
 * a chat already loaded) is no event.
 *
 * What it reads, with the selectors the chat and the notifications use ([phase], [isQuestion],
 * [currentQuestion], [identity]):
 *
 * - **The turn.** The agent is busy ([isInTurn]) from its turn's start to its end; a turn whose
 *   `turn_origin` is `background` (a task's notice, a message of another session: never the user's)
 *   starts with [VoiceEvent.BackgroundTurnStarted], right before its [VoiceEvent.AgentProcessingStarted],
 *   as the Mac sent them.
 * - **The chat**, item by item in its order: a prompt that reaches the agent (`delivered`) is a
 *   [VoiceEvent.UserPromptSubmitted] (Swift's `userMessageAck` «processing»), and one that never will
 *   (`failed`: refused, or given up by the outbox) a [VoiceEvent.PromptNotSent]; an assistant text is a
 *   [VoiceEvent.AgentResponseReceived] once, when it arrives (the engine sends each one whole: a later
 *   `rev` of it is not read again); a tool of the main agent is a [VoiceEvent.ToolStarted] and then its
 *   [VoiceEvent.ToolFinished] with its `tool_use_id`, which tells the table a pending permission was
 *   answered elsewhere; the `session_started` and `session_ended` lines are the session's lifecycle.
 * - **The prompt** the agent waits on: a new one is a [VoiceEvent.AgentRequestedPermission]. One that
 *   goes while the turn goes on was answered (here or elsewhere): [VoiceEvent.AgentProcessingStarted],
 *   as Swift's `permissionResponded(granted)` for a machine awaiting it.
 * - **Compacting** start and end, and the process becoming ready or stopping.
 *
 * **History is not read.** A page of the chat (the newest one when the chat opens, or older ones) brings
 * items that are not live: the first page is only remembered, and an item older than everything held
 * before is history. A reply that arrives while voice speaks another one is queued by the table behind
 * it, and nothing here cuts a reply that sounds: neither a reply, nor a background turn, nor a turn's end
 * is a [VoiceEvent.UserPromptSubmitted] (the iPhone's open fault EF4EE6FB, not copied).
 */
class VoiceSessionReader(
    val ref: SessionRef,
    /** A text of the engine (the permission's message) in the voice's language ([ai.koecode.android.voice.VoicePhrases.engineText]). */
    private val engineText: (Text) -> String,
) {
    private var previous: Observed? = null

    /** The events [state] means for the session since the previous call; none the first time. */
    fun next(state: ClientState): List<VoiceEvent> {
        val now = Observed(state.session(ref), state.chat(ref))
        val before = previous
        previous = now
        return if (before == null) emptyList() else events(before, now, engineText)
    }

    /** The session and its chat at one moment. */
    data class Observed(val session: Session?, val chat: SessionChat)

    companion object {
        /**
         * What the voice table reads of [ref] in [state] (Swift's `SessionSnapshot` of the active session),
         * with the app's global mutes. No session, or none known yet: [VoiceSessionSnapshot.None] with the
         * mutes.
         */
        fun snapshot(state: ClientState, ref: SessionRef?, micMuted: Boolean, speakerMuted: Boolean): VoiceSessionSnapshot {
            val session = ref?.let(state::session)
                ?: return VoiceSessionSnapshot(isMicMuted = micMuted, isSpeakerMuted = speakerMuted)
            val pending = session.pendingPermission?.takeUnless { it.isWithKoe }
            return VoiceSessionSnapshot(
                isProcessing = session.isInTurn,
                isWaitingPermission = pending != null,
                hasPendingRequest = session.pendingPermission != null,
                pendingPermissionTool = pending?.voiceTool,
                pendingPermissionRequestId = pending?.requestId,
                pendingPermissionToolUseId = pending?.toolUseId,
                // Swift's default when nothing is pending.
                pendingPermissionAllowAlways = pending?.voiceAllowsAlways ?: true,
                isMicMuted = micMuted,
                isSpeakerMuted = speakerMuted,
            )
        }

        /** [session] asks for the prompt it waits on; null when it waits on none of the user's. */
        fun request(session: Session?, engineText: (Text) -> String = { "" }): VoiceEvent? {
            val pending = session?.pendingPermission?.takeUnless { it.isWithKoe } ?: return null
            val message = pending.currentQuestion?.question ?: engineText(pending.message)
            return VoiceEvent.AgentRequestedPermission(pending.voiceTool, message.ifBlank { null }, pending.voiceAllowsAlways)
        }

        /**
         * The events from [before] to [after], in the order the Mac sent them for the same changes; a prompt's
         * message through [engineText].
         */
        fun events(before: Observed, after: Observed, engineText: (Text) -> String): List<VoiceEvent> {
            val old = before.session
            val new = after.session
            if (new == null) return if (old != null) listOf(VoiceEvent.SessionEnded) else emptyList()

            val events = mutableListOf<VoiceEvent>()
            val chatEvents = chatEvents(before.chat, after.chat)

            // The process became ready (its `session_started` line, if it comes in this change, says it once).
            if (old != null && old.status != SessionStatus.Running && new.status == SessionStatus.Running &&
                VoiceEvent.SessionReady !in chatEvents
            ) {
                events += VoiceEvent.SessionReady
            }

            // A turn starts; one the user did not open says so first.
            val wasBusy = old?.isInTurn == true
            val turnStarted = !wasBusy && new.isInTurn
            val becameBackground = wasBusy && new.isInTurn && new.isBackgroundTurn && old?.isBackgroundTurn != true
            if (turnStarted || becameBackground) {
                if (new.isBackgroundTurn) events += VoiceEvent.BackgroundTurnStarted
                events += VoiceEvent.AgentProcessingStarted
            }

            if (new.phase == SessionPhase.Compacting && old?.phase != SessionPhase.Compacting) {
                events += VoiceEvent.AgentCompactingStarted
            }

            events += chatEvents

            // The prompt the agent waits on: a new one is asked; one gone while the turn goes on was answered.
            val oldPrompt = old?.pendingPermission?.takeUnless { it.isWithKoe }
            val newPrompt = new.pendingPermission?.takeUnless { it.isWithKoe }
            val asked = request(new, engineText)
            if (asked != null && newPrompt?.requestId != oldPrompt?.requestId) {
                events += asked
            } else if (oldPrompt != null && newPrompt == null && new.phase == SessionPhase.Working) {
                events += VoiceEvent.AgentProcessingStarted
            }

            if (old?.phase == SessionPhase.Compacting && new.phase != SessionPhase.Compacting) {
                events += VoiceEvent.AgentCompactingFinished
            }

            // The turn ended, after its last reply.
            if (wasBusy && !new.isInTurn) events += VoiceEvent.AgentProcessingFinished

            // The process stopped (its `session_ended` line, if it comes in this change, says it once).
            if (old?.status == SessionStatus.Running && new.status != SessionStatus.Running &&
                VoiceEvent.SessionEnded !in chatEvents
            ) {
                events += VoiceEvent.SessionEnded
            }
            return events
        }

        /**
         * The events of the chat's items that changed from [before] to [after], in the chat's order. Items of
         * a history page are not events (see [isLive]).
         */
        private fun chatEvents(before: SessionChat, after: SessionChat): List<VoiceEvent> {
            // The newest page arrived (the chat opened): everything in it is history.
            if (!before.loaded && after.loaded) return emptyList()

            val held = before.entries.associateBy { it.id }
            val newest = before.entries.maxOfOrNull { it.ts }
            val pagedBack = before.backCursor != after.backCursor || before.hasMoreBefore != after.hasMoreBefore
            val events = mutableListOf<VoiceEvent>()
            var promptSubmitted = false
            for (entry in after.entries) {
                val was = held[entry.id]
                if (was == null && !isLive(entry, newest, pagedBack)) continue
                if (was == entry) continue
                when (entry) {
                    is ChatEntry.User -> {
                        // Reaching the agent is when the Mac said «processing»; one prompt is enough per change.
                        val delivered = entry.delivery == ChatEntry.Delivery.Delivered
                        val wasDelivered = (was as? ChatEntry.User)?.delivery == ChatEntry.Delivery.Delivered
                        if (delivered && !wasDelivered && !promptSubmitted) {
                            events += VoiceEvent.UserPromptSubmitted
                            promptSubmitted = true
                        }
                        // A prompt the host refused or the outbox gave up: no turn comes for it.
                        val previous = (was as? ChatEntry.User)?.delivery
                        if (entry.delivery == ChatEntry.Delivery.Failed && (previous != null || entry.voice) &&
                            previous != ChatEntry.Delivery.Failed
                        ) {
                            events += VoiceEvent.PromptNotSent
                        }
                    }
                    is ChatEntry.Assistant -> if (was == null && entry.text.isNotBlank()) {
                        events += VoiceEvent.AgentResponseReceived(entry.text, entry.id)
                    }
                    is ChatEntry.Tool -> toolEvents(entry, was as? ChatEntry.Tool, events)
                    is ChatEntry.Status -> if (was == null) {
                        when (entry.status.code) {
                            ChatStatusCode.SessionStarted -> events += VoiceEvent.SessionReady
                            ChatStatusCode.SessionEnded -> events += VoiceEvent.SessionEnded
                            else -> Unit
                        }
                    }
                    else -> Unit
                }
            }
            return events
        }

        /** A tool of the main agent: its start, and its end with its `tool_use_id` (both when it arrives finished). */
        private fun toolEvents(entry: ChatEntry.Tool, was: ChatEntry.Tool?, events: MutableList<VoiceEvent>) {
            val tool = entry.tool
            if (tool.agentId != null) return
            val running = tool.state == ChatToolState.Running
            if (was == null) events += VoiceEvent.ToolStarted(tool.name)
            val wasRunning = was == null || was.tool.state == ChatToolState.Running
            if (!running && wasRunning) events += VoiceEvent.ToolFinished(tool.name, tool.toolUseId)
        }

        /**
         * Whether [entry], new in this change, arrived live and not with a page of history: it is newer
         * than everything held before ([newest]), or as new, unless a page back came in this change (a
         * page's items go before what is held at their time).
         */
        private fun isLive(entry: ChatEntry, newest: Long?, pagedBack: Boolean): Boolean = when {
            newest == null -> true
            entry.ts > newest -> true
            entry.ts == newest -> !pagedBack
            else -> false
        }

        /** The tool the voice table hears for [this] prompt: a question is always `AskUserQuestion`. */
        private val PendingPermission.voiceTool: String
            get() = if (isQuestion) ASK_USER_QUESTION_TOOL else tool

        /** «Always» is offered by voice only for a permission that allows it, never for a question. */
        private val PendingPermission.voiceAllowsAlways: Boolean
            get() = offersAllowAlways && !isQuestion
    }
}
