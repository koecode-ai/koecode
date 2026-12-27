// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import org.junit.Assert.assertEquals
import org.junit.Test

class SerialResolverTest {
    private val started = mutableListOf<String>()
    private val finishers = mutableMapOf<String, () -> Unit>()
    private val resolver = SerialResolver<String> { item, done ->
        started += item
        finishers[item] = done
    }

    @Test
    fun resolvesOneAtATimeInArrivalOrder() {
        resolver.submit("a")
        resolver.submit("b")
        resolver.submit("c")
        assertEquals(listOf("a"), started)
        assertEquals(2, resolver.waiting)

        finishers.getValue("a")()
        assertEquals(listOf("a", "b"), started)
        finishers.getValue("b")()
        finishers.getValue("c")()
        assertEquals(listOf("a", "b", "c"), started)
        assertEquals(0, resolver.waiting)
    }

    @Test
    fun aSecondDoneDoesNotStartTwo() {
        resolver.submit("a")
        resolver.submit("b")
        resolver.submit("c")
        finishers.getValue("a")()
        finishers.getValue("a")()
        assertEquals(listOf("a", "b"), started)
    }

    @Test
    fun aServiceWaitingIsNotQueuedTwiceAndCanBeDropped() {
        resolver.submit("a")
        resolver.submit("b")
        resolver.submit("b")
        resolver.submit("c")
        assertEquals(2, resolver.waiting)
        resolver.remove { it == "b" }
        finishers.getValue("a")()
        assertEquals(listOf("a", "c"), started)
    }

    @Test
    fun clearDropsWhatWaitsAndTheNextSubmitStarts() {
        resolver.submit("a")
        resolver.submit("b")
        resolver.clear()
        finishers.getValue("a")()
        assertEquals(listOf("a"), started)
        resolver.submit("d")
        assertEquals(listOf("a", "d"), started)
    }

    @Test
    fun aResolveThatThrowsFreesTheQueue() {
        var fail = true
        val throwing = SerialResolver<String> { item, _ ->
            started += item
            if (fail) {
                fail = false
                throw IllegalStateException("busy")
            }
        }
        runCatching { throwing.submit("a") }
        throwing.submit("b")
        assertEquals(listOf("a", "b"), started)
    }
}
