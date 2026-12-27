// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.chat

import ai.koecode.koewire.ChatHistoryResult

/**
 * The part of a session's chat this device holds: its entries in time order, unique by `id`, and where
 * its history pages stand. Loaded on demand (`chat.history` when the session opens); the live items
 * (`chat.upsert`) and every page merge through the same [upsert].
 */
data class SessionChat(
    /** Oldest first, one per `id`. */
    val entries: List<ChatEntry> = emptyList(),
    /** The newest page arrived (`chat.history` without a cursor). */
    val loaded: Boolean = false,
    /** There are older items to page back to ([backCursor]). */
    val hasMoreBefore: Boolean = false,
    /** Cursor for `chat.history {before}`: the newest page's, then each older page's. */
    val backCursor: String? = null,
    /**
     * Cursor for `chat.history {after}`, to fill a gap after a reconnection: the last forward page's, or
     * the newest page's until there is one (an `after` from it returns at most a page already held too,
     * which merges by `id` and `rev`).
     */
    val forwardCursor: String? = null,
) {
    /** The entry with [id], if held. */
    operator fun get(id: String): ChatEntry? = entries.firstOrNull { it.id == id }

    /**
     * Adds [entry], or replaces the copy with its `id` when [entry]'s `rev` is higher (an older or equal
     * revision changes nothing). Entries stay ordered by `ts`; equal times keep their arrival order.
     */
    fun upsert(entry: ChatEntry): SessionChat = upsert(entry, older = false)

    /**
     * [upsert], with [older]: [entry] comes before everything held with its `ts` (an older page's item),
     * not after it. A host writes many items in the same millisecond (a turn's messages), so a page back
     * must not land among the newer items of its last millisecond.
     */
    private fun upsert(entry: ChatEntry, older: Boolean): SessionChat {
        val index = entries.indexOfFirst { it.id == entry.id }
        if (index >= 0) {
            val current = entries[index]
            if (!replaces(current, entry)) return this
            if (current.ts == entry.ts) return copy(entries = entries.toMutableList().also { it[index] = entry })
            return copy(entries = insertSorted(entries.toMutableList().also { it.removeAt(index) }, entry, older))
        }
        return copy(entries = insertSorted(entries.toMutableList(), entry, older))
    }

    /** [entry] whole (`chat.item`) in place of the copy with its `id`, whose input the engine clipped, unless that one is newer. */
    fun withWhole(entry: ChatEntry): SessionChat =
        copy(entries = entries.map { if (it.id == entry.id && it.rev <= entry.rev) entry else it })

    /** Merges every entry of a page. */
    fun upsertAll(page: List<ChatEntry>): SessionChat = page.fold(this) { chat, entry -> chat.upsert(entry) }

    /** Takes the entry [id] away (a local prompt the host never took). */
    fun remove(id: String): SessionChat = copy(entries = entries.filterNot { it.id == id })

    /**
     * Moves the local prompt [id] on, as the outbox learns it: accepted ([ChatEntry.Delivery.Received]),
     * failed, or queued again. Only a prompt still held locally ([ChatEntry.Delivery.Sending] or
     * [ChatEntry.Delivery.Failed]) changes: once the host's copy arrived, the host says where it is.
     */
    fun settle(id: String, delivery: ChatEntry.Delivery, failureCode: String? = null): SessionChat {
        val index = entries.indexOfFirst { it.id == id }
        val current = entries.getOrNull(index) as? ChatEntry.User ?: return this
        if (!isLocal(current)) return this
        return copy(entries = entries.toMutableList().also { it[index] = current.copy(delivery = delivery, failureCode = failureCode) })
    }

    /** A page of `chat.history` asked [direction]: its items merged, its cursors kept. */
    fun withPage(direction: HistoryDirection, page: ChatHistoryResult): SessionChat {
        if (page.reset == true) {
            val fresh = SessionChat().withPage(HistoryDirection.Newest, page.copy(reset = null))
            return fresh.upsertAll(entries.filter { isLocal(it) && fresh[it.id] == null })
        }
        val items = page.items.mapNotNull(ChatEntry::from)
        val merged = if (direction == HistoryDirection.Before) {
            // Newest first, each before what is held at its time: the page keeps its order, ahead of the rest.
            items.asReversed().fold(this) { chat, entry -> chat.upsert(entry, older = true) }
        } else {
            upsertAll(items)
        }
        return when (direction) {
            HistoryDirection.Newest -> merged.copy(
                loaded = true,
                hasMoreBefore = page.hasMore,
                backCursor = page.cursor,
                forwardCursor = forwardCursor ?: page.cursor,
            )
            HistoryDirection.Before -> merged.copy(
                hasMoreBefore = page.hasMore,
                // An empty page has no cursor: there is nothing further back.
                backCursor = page.cursor ?: backCursor,
            )
            HistoryDirection.After -> merged.copy(forwardCursor = page.cursor ?: forwardCursor)
        }
    }

    private companion object {
        fun isLocal(entry: ChatEntry): Boolean = entry is ChatEntry.User &&
            (entry.delivery == ChatEntry.Delivery.Sending || entry.delivery == ChatEntry.Delivery.Failed)


        /**
         * Whether [next] replaces [current]: a higher `rev`, or the host's copy of a prompt still only
         * held locally ([ChatEntry.Delivery.Sending] or [ChatEntry.Delivery.Failed], whatever its rev).
         */
        fun replaces(current: ChatEntry, next: ChatEntry): Boolean {
            if (next.rev > current.rev) return true
            return isLocal(current) && next is ChatEntry.User && !isLocal(next)
        }

        fun insertSorted(list: MutableList<ChatEntry>, entry: ChatEntry, older: Boolean): List<ChatEntry> {
            val at = if (older) {
                // Before the first entry that is not earlier than it.
                list.indexOfFirst { it.ts >= entry.ts }.takeIf { it >= 0 } ?: list.size
            } else {
                // After the last entry that is not later than it: arrival order among equal times.
                list.indexOfLast { it.ts <= entry.ts } + 1
            }
            list.add(at, entry)
            return list
        }
    }
}

/** Which way a `chat.history` page went. */
enum class HistoryDirection {
    /** Without a cursor: the newest page, when the session opens. */
    Newest,

    /** `before`: older items, paging back. */
    Before,

    /** `after`: what was created or changed since, to fill a gap after a reconnection. */
    After,
}
