// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ScreenAwakeTest {
    @Test
    fun onlyRequestsWhileActiveAndUntilLastInputExpires() = runTest {
        val changes = mutableListOf<Boolean>()
        val screen = ScreenAwake(ScreenDeadline { testScheduler.currentTime }, backgroundScope) { changes.add(it) }
        screen.foreground(true)
        screen.input()
        assertEquals(emptyList<Boolean>(), changes)
        for (choice in ScreenDuration.entries.filter { it.minutes > 0 }) {
            changes.clear()
            screen.select(choice)
            advanceTimeBy(60_000)
            screen.input()
            advanceTimeBy(choice.minutes * 60_000L - 1)
            assertEquals(listOf(true), changes)
            advanceTimeBy(1)
            runCurrent()
            assertEquals(listOf(true, false), changes)
            screen.input()
            screen.foreground(false)
            advanceTimeBy(choice.minutes * 60_000L)
            screen.foreground(true)
            assertEquals(listOf(true, false, true, false), changes)
        }
        changes.clear()
        screen.select(ScreenDuration.Always)
        advanceTimeBy(3_600_000)
        screen.foreground(false)
        screen.foreground(true)
        screen.select(ScreenDuration.System)
        assertEquals(listOf(true, false, true, false), changes)
    }
}
