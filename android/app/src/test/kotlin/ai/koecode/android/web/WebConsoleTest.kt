// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The console buffer and its filter, as the iPhone's `WebViewBufferFiltering`. */
class WebConsoleTest {
    private val console = WebConsole()

    private fun add(level: String, message: String, at: Long = 0) = console.add(ConsoleEntry(level, message, at))

    private fun WebConsole.messages(level: String? = null, pattern: String? = null, limit: Int = WebConsole.DEFAULT_LIMIT, clear: Boolean = false) =
        read(level, pattern, limit, clear).map { it.message }

    @Test
    fun keepsTheNewestThousandOldestFirst() {
        repeat(1_005) { add("log", "m$it", it.toLong()) }
        assertEquals(1_000, console.size)
        val all = console.read(limit = 2_000)
        assertEquals("m5", all.first().message)
        assertEquals("m1004", all.last().message)
        assertEquals(5L, all.first().timestamp)
    }

    @Test
    fun aSmallerBufferKeepsItsCapacity() {
        val small = WebConsole(capacity = 2)
        listOf("a", "b", "c").forEach { small.add(ConsoleEntry("log", it, 0)) }
        assertEquals(listOf("b", "c"), small.messages())
    }

    @Test
    fun theLimitIsTwoHundredOfTheNewest() {
        repeat(250) { add("log", "m$it") }
        val read = console.messages()
        assertEquals(200, read.size)
        assertEquals("m50", read.first())
        assertEquals(listOf("m248", "m249"), console.messages(limit = 2))
        assertTrue(console.messages(limit = 0).isEmpty())
        assertTrue(console.messages(limit = -3).isEmpty())
    }

    @Test
    fun filtersByLevel() {
        add("log", "a")
        add("error", "b")
        add("warn", "c")
        add("error", "d")
        assertEquals(listOf("b", "d"), console.messages(level = "error"))
        assertTrue(console.messages(level = "").isEmpty())
    }

    @Test
    fun filtersByARegexAnywhereInTheMessage() {
        add("log", "GET /api/users 200")
        add("log", "GET /api/tasks 500")
        add("error", "TypeError: x is undefined")
        assertEquals(listOf("GET /api/tasks 500"), console.messages(pattern = "5\\d\\d$"))
        assertEquals(listOf("TypeError: x is undefined"), console.messages(pattern = "Error"))
        assertEquals(3, console.messages(pattern = "").size)
    }

    @Test
    fun anInvalidRegexIsIgnored() {
        add("log", "a")
        add("log", "b")
        assertEquals(listOf("a", "b"), console.messages(pattern = "(unclosed"))
    }

    @Test
    fun levelPatternAndLimitTogether() {
        add("error", "fail 1")
        add("log", "fail 2")
        add("error", "ok")
        add("error", "fail 3")
        add("error", "fail 4")
        assertEquals(listOf("fail 3", "fail 4"), console.messages(level = "error", pattern = "fail", limit = 2))
    }

    @Test
    fun clearEmptiesAllOfItAfterReading() {
        add("log", "a")
        add("error", "b")
        assertEquals(listOf("b"), console.messages(level = "error", clear = true))
        assertEquals(0, console.size)
        assertTrue(console.messages().isEmpty())
    }

    @Test
    fun aPatternThatBacktracksWithoutEndGivesUp() {
        add("log", "a".repeat(64) + "!")
        val started = System.nanoTime()
        val failure = runCatching { console.read(pattern = "(.*a){20}$") }.exceptionOrNull()
        assertTrue("gave up in ${(System.nanoTime() - started) / 1_000_000} ms", System.nanoTime() - started < 3_000_000_000L)
        assertTrue(failure is WebConsole.PatternTooSlow)
        assertEquals(listOf("a".repeat(64) + "!"), console.messages(pattern = "!$"))
    }

    @Test
    fun aHugeMessageIsCut() {
        add("log", "x".repeat(1_000_000))
        val kept = console.read().single().message
        assertTrue(kept.length <= WebConsole.MAX_MESSAGE_CHARS + 1)
        assertTrue(kept.endsWith("…"))
        add("log", "short")
        assertEquals("short", console.read().last().message)
    }
}
