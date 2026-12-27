// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** The notice of engines out of view: once for each engine hidden, whatever hid it. */
class HiddenEnginesTest {
    /** The notices of a walk through (state, hidden) steps, starting with nothing told of. */
    private fun walk(vararg steps: Pair<ProState, List<String>>): List<Boolean> {
        var told = emptyList<String>()
        return steps.map { (state, hidden) -> HiddenEngines.next(told, hidden, state).also { told = it.told }.notice }
    }

    @Test
    fun onlyProAllowsSeveralEngines() {
        assertTrue(HiddenEngines.allowsSeveral(ProState.Pro))
        ProState.entries.filter { it != ProState.Pro }.forEach { assertFalse(HiddenEngines.allowsSeveral(it)) }
    }

    @Test
    fun enginesPairedBeforeTheLockAreToldOfOnceWithNoProEver() {
        assertEquals(listOf(true, false, false), walk(ProState.SignedOut to listOf("b"), ProState.SignedOut to listOf("b"), ProState.NoPro to listOf("b")))
    }

    @Test
    fun proEndingTellsOfTheEnginesItHides() {
        assertEquals(listOf(false, true, false), walk(ProState.Pro to emptyList(), ProState.NoPro to listOf("b", "c"), ProState.NoPro to listOf("b", "c")))
    }

    @Test
    fun anotherEngineHiddenTellsAgainAndOneBackInViewIsForgotten() {
        assertEquals(listOf(true, true), walk(ProState.SignedOut to listOf("b"), ProState.SignedOut to listOf("b", "c")))
        assertEquals(
            listOf(true, false, true),
            walk(ProState.NoPro to listOf("b"), ProState.Pro to emptyList(), ProState.NoPro to listOf("b")),
        )
    }

    @Test
    fun theServiceDownOrTheClockWrongChangeNothing() {
        assertEquals(listOf(false, false), walk(ProState.Unreachable to listOf("b"), ProState.ClockWrong to listOf("b")))
        assertEquals(HiddenEngines.Next(listOf("b"), notice = false), HiddenEngines.next(listOf("b"), emptyList(), ProState.Unreachable))
    }
}
