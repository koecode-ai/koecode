// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.chat

import ai.koecode.koewire.ChatWatchParams
import kotlin.test.Test
import kotlin.test.assertEquals

class WholeChatsTest {
    private fun ids(vararg ids: String) = ChatWatchParams(sessionIds = ids.toList())
    private val all = ChatWatchParams(all = true)

    @Test
    fun `the intersection of two watches, ids without case`() {
        assertEquals(ids("a"), all.intersect(ids("a")))
        assertEquals(ids("a", "b"), ids("a", "b").intersect(all))
        assertEquals(ids("B"), ids("a", "B").intersect(ids("b", "c")))
        assertEquals(ids(), ids("a").intersect(ChatWatchParams()))
    }

    @Test
    fun `a chat watched again after being out of the watch is missing until it is filled`() {
        val whole = WholeChats()
        val loaded = listOf("a", "b")
        whole.filled(ids("a", "b"), whole.sending(ids("a", "b")))
        assertEquals(emptySet(), whole.missing(ids("a", "b"), loaded))

        whole.filled(ids("a"), whole.sending(ids("a")))
        val again = whole.sending(ids("a", "b"))
        assertEquals(setOf("b"), whole.missing(ids("a", "b"), loaded))
        whole.filled(ids("a", "b"), again)
        assertEquals(emptySet(), whole.missing(ids("a", "b"), loaded))
    }

    @Test
    fun `an older catch-up does not widen past a later watch`() {
        val whole = WholeChats()
        val loaded = listOf("a", "b")
        whole.filled(ids("a", "b"), whole.sending(ids("a", "b")))
        val first = whole.sending(ids("a", "b"))
        whole.sending(ids("a"))
        whole.filled(ids("a", "b"), first)
        assertEquals(setOf("b"), whole.missing(ids("a", "b"), loaded))
    }
}
