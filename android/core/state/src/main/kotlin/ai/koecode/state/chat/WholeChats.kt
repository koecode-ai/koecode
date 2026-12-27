// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.chat

import ai.koecode.connection.covers
import ai.koecode.koewire.ChatWatchParams

/**
 * Which loaded chats of a host are whole: watched ever since they were loaded, or caught up since. The engine sends a
 * chat's `chat.upsert` only to whoever watches it, and a new `chat.watch` replays nothing, so a chat loaded earlier
 * that becomes watched again may have missed some: [missing] says which, to be filled with `chat.history {after}`.
 *
 * Every watch asked for gets a generation ([sending]). What is whole narrows at once (the engine may apply a watch
 * whose answer is lost) and widens only when the chats of the latest watch were filled ([filled]), so an older
 * catch-up never widens past a later watch. Thread-safe.
 */
class WholeChats {
    /** The watch whose chats are whole; none before any watch. */
    private var whole = ChatWatchParams()
    private var generation = 0L

    /** The generation of the last watch asked for. */
    @get:Synchronized
    val current: Long get() = generation

    /** [watch] is about to be sent, or remembered for the next session: its generation. */
    @Synchronized
    fun sending(watch: ChatWatchParams): Long {
        whole = whole.intersect(watch)
        return ++generation
    }

    /** The chats of [loaded] that [watch] covers and that may have missed something. */
    @Synchronized
    fun missing(watch: ChatWatchParams, loaded: Collection<String>): Set<String> =
        loaded.filterTo(mutableSetOf()) { watch.covers(it) && !whole.covers(it) }

    /** What [watch] (of [generation]) was missing is filled: its chats are whole, unless a later watch came since. */
    @Synchronized
    fun filled(watch: ChatWatchParams, generation: Long) {
        if (generation == this.generation) whole = watch
    }
}

/** The watch that covers what both this one and [other] cover. */
fun ChatWatchParams.intersect(other: ChatWatchParams): ChatWatchParams = when {
    all == true -> other
    other.all == true -> this
    else -> ChatWatchParams(sessionIds = sessionIds.orEmpty().filter { other.covers(it) })
}
