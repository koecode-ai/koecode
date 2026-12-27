// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.chat

import ai.koecode.koewire.ChatAssistant
import ai.koecode.koewire.ChatError
import ai.koecode.koewire.ChatFiles
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPeer
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatPlan
import ai.koecode.koewire.ChatStatus
import ai.koecode.koewire.ChatSubagent
import ai.koecode.koewire.ChatThought
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatUser
import ai.koecode.koewire.ChatUserDelivery

/**
 * One item of a session's chat, the app's own sealed model of KoeWire's `ChatItem` (a tagged payload: a
 * `kind` and one optional property named after it, which koewire exposes as a plain struct). The
 * same model serves the live chat (`chat.upsert`) and the history (`chat.history`).
 *
 * [from] is the only place that reads a `ChatItem`'s tag: an unknown `kind`, or a known one without its
 * payload, gives null and the item is ignored (KoeWire enums are open).
 */
sealed interface ChatEntry {
    /** Stable and unique within its session (a prompt's id is the `message_id` the client gave). */
    val id: String
    val sessionId: String

    /** Grows with every change of the item; the highest one wins. */
    val rev: Long

    /** When it happened, unix-ms. */
    val ts: Long

    /** A prompt of the user. Its delivery state lives here ([delivery]). */
    data class User(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val text: String,
        val voice: Boolean,
        val delivery: Delivery,
        val deviceName: String?,
        val images: List<ai.koecode.koewire.ChatImage> = emptyList(),
        val failureCode: String? = null,
        val pendingImages: List<ai.koecode.koewire.PromptImage> = emptyList(),
    ) : ChatEntry

    /** Text of the agent (markdown). */
    data class Assistant(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val text: String,
    ) : ChatEntry

    /** A tool call: sent while running, then again once finished with its detail and diff. */
    data class Tool(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val tool: ChatTool,
    ) : ChatEntry

    /** A subagent (Task) and its progress. */
    data class Subagent(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val subagent: ChatSubagent,
    ) : ChatEntry

    /** A message between sessions. */
    data class Peer(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val peer: ChatPeer,
    ) : ChatEntry

    /** A permission prompt as it stays in the chat, with its outcome once answered. */
    data class Permission(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val permission: ChatPermission,
    ) : ChatEntry

    /**
     * A stretch of the agent's thinking: reflected in the turn clock, never read aloud. Without `duration_ms` it is
     * still going; its text may be empty when the agent hides it.
     */
    data class Thought(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val thought: ChatThought,
    ) : ChatEntry

    /**
     * The agent's plan for its turn, one item per turn whose revisions replace it: drawn above the
     * chat bar while the turn works, never in the thread.
     */
    data class Plan(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val plan: ChatPlan,
    ) : ChatEntry

    /** Files changed by a turn. */
    data class Files(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val files: ChatFiles,
    ) : ChatEntry

    /** A status line (`cancelled`, `compacted`, `session_started`…), localized by the app from its code. */
    data class Status(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val status: ChatStatus,
    ) : ChatEntry

    /** An error of the agent. */
    data class Error(
        override val id: String,
        override val sessionId: String,
        override val rev: Long,
        override val ts: Long,
        val error: ChatError,
    ) : ChatEntry

    /** Where a prompt of the user is. */
    enum class Delivery {
        /** Written on this device, not yet accepted by the host (queued while there is no connection). */
        Sending,

        /** The host has it (`received`). */
        Received,

        /** The agent has it (`delivered`). */
        Delivered,

        /** It could not be delivered (the host refused it, or it expired in the outbox). */
        Failed,

        /**
         * The user cancelled its turn before the agent answered, and the agent dropped it (`discarded`): it never saw
         * it. The turn's `cancelled` status line follows it.
         */
        Discarded,
    }

    companion object {
        /** The app's entry for a KoeWire [item]; null when its kind is unknown or its payload is missing. */
        fun from(item: ChatItem): ChatEntry? {
            val id = item.id
            val session = item.sessionId
            val rev = item.rev
            val ts = item.ts
            return when (item.kind) {
                ChatItemKind.User -> item.user?.let { user(id, session, rev, ts, it) }
                ChatItemKind.Assistant -> item.assistant?.let { assistant(id, session, rev, ts, it) }
                ChatItemKind.Tool -> item.tool?.let { Tool(id, session, rev, ts, it) }
                ChatItemKind.Subagent -> item.subagent?.let { Subagent(id, session, rev, ts, it) }
                ChatItemKind.Peer -> item.peer?.let { Peer(id, session, rev, ts, it) }
                ChatItemKind.Permission -> item.permission?.let { Permission(id, session, rev, ts, it) }
                ChatItemKind.Files -> item.files?.let { Files(id, session, rev, ts, it) }
                ChatItemKind.Status -> item.status?.let { Status(id, session, rev, ts, it) }
                ChatItemKind.Error -> item.error?.let { Error(id, session, rev, ts, it) }
                ChatItemKind.Thought -> item.thought?.let { Thought(id, session, rev, ts, it) }
                ChatItemKind.Plan -> item.plan?.let { Plan(id, session, rev, ts, it) }
                is ChatItemKind.Unknown -> null
            }
        }

        private fun user(id: String, session: String, rev: Long, ts: Long, user: ChatUser) = User(
            id = id,
            sessionId = session,
            rev = rev,
            ts = ts,
            text = user.text,
            voice = user.voice,
            delivery = when (user.delivery) {
                ChatUserDelivery.Delivered -> Delivery.Delivered
                ChatUserDelivery.Discarded -> Delivery.Discarded
                // `received`, or a value this app does not know yet: the host has it at least.
                else -> Delivery.Received
            },
            deviceName = user.deviceName,
            images = user.images.orEmpty(),
        )

        private fun assistant(id: String, session: String, rev: Long, ts: Long, assistant: ChatAssistant) =
            Assistant(id, session, rev, ts, assistant.text)
    }
}
