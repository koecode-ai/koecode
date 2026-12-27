// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.time

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class FakeTimerSchedulerTest {
    private val timers = FakeTimerScheduler()
    private val fired = mutableListOf<String>()

    private fun arm(key: String, delayMs: Long) = timers.schedule(key, delayMs) { fired += "$key@${timers.clock.nowMs}" }

    @Test
    fun firesDueTimersInOrderWithTheClockAtTheirInstant() {
        arm("b", 2_500)
        arm("a", 1_000)
        arm("c", 1_000)
        timers.advanceBy(2_000)
        assertEquals(listOf("a@1000", "c@1000"), fired)
        assertEquals(2_000, timers.clock.nowMs)
        assertEquals(setOf("b"), timers.pendingKeys)
        timers.advanceBy(500)
        assertEquals(listOf("a@1000", "c@1000", "b@2500"), fired)
    }

    @Test
    fun armingTheSameKeyReplacesAndCancelForgets() {
        arm("retry", 500)
        arm("retry", 1_000)
        arm("other", 100)
        timers.cancel("other")
        timers.advanceBy(600)
        assertTrue(fired.isEmpty())
        timers.advanceBy(400)
        assertEquals(listOf("retry@1000"), fired)
        arm("x", 1)
        timers.cancelAll()
        timers.advanceBy(10)
        assertEquals(1, fired.size)
    }

    @Test
    fun aTimerArmedWhileFiringFiresInTheSameAdvanceWhenDue() {
        timers.schedule("first", 100) { fired += "first"; arm("second", 200) }
        timers.advanceBy(300)
        assertEquals(listOf("first", "second@300"), fired)
    }
}
