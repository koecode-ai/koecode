// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.account

import ai.koecode.account.AccountView
import ai.koecode.account.ProState
import ai.koecode.android.feature.account.HiddenEnginesNotice
import ai.koecode.android.feature.account.HiddenEnginesStore
import ai.koecode.connection.testing.pairedEngine
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The notice of engines out of view as the app keeps it: judged only once the
 * account is read, with the engines its state hides; kept across launches until «OK».
 */
class HiddenEnginesNoticeTest {
    private class MemoryStore : HiddenEnginesStore {
        var told = emptySet<String>()
        var notice = false

        override suspend fun hiddenEnginesTold() = told

        override suspend fun hiddenEnginesNotice() = notice

        override suspend fun setHiddenEngines(told: Set<String>, notice: Boolean) {
            this.told = told
            this.notice = notice
        }
    }

    private val first = pairedEngine(id = "first", addedAt = 1_000)
    private val second = pairedEngine(id = "second", addedAt = 2_000)
    private val third = pairedEngine(id = "third", addedAt = 3_000)

    @Test
    fun enginesPairedBeforeTheLockAreToldOfOnceAcrossLaunches() = runTest(UnconfinedTestDispatcher()) {
        val store = MemoryStore()
        val account = MutableStateFlow(AccountView())
        val engines = MutableStateFlow(listOf(first, second))
        // Each launch of the app: its own notice, stopped when the app quits.
        fun launch(): Pair<HiddenEnginesNotice, CoroutineScope> {
            val scope = CoroutineScope(coroutineContext + Job(coroutineContext[Job]) + UnconfinedTestDispatcher(testScheduler))
            return HiddenEnginesNotice(store, scope).apply { start(account, engines) } to scope
        }

        val (notice, quit) = launch()
        // Before the account is read, its default state is not judged.
        assertFalse(notice.notice.value)
        account.value = AccountView(state = ProState.SignedOut, loaded = true)
        assertTrue(notice.notice.value)
        assertEquals(setOf("second"), store.told)
        quit.cancel()

        // Not dismissed before quitting: there again at the next launch, and «OK» ends it for good.
        val (again, quitAgain) = launch()
        assertTrue(again.notice.value)
        again.dismiss()
        assertFalse(again.notice.value)
        quitAgain.cancel()

        val (later, quitLater) = launch()
        assertFalse(later.notice.value)
        // Another engine hidden tells again.
        engines.value = listOf(first, second, third)
        assertTrue(later.notice.value)
        assertEquals(setOf("second", "third"), store.told)
        quitLater.cancel()
    }

    @Test
    fun anAccountWithProTellsOfNothingAndClearsANoticeLeft() = runTest(UnconfinedTestDispatcher()) {
        val store = MemoryStore().apply { notice = true; told = setOf("second") }
        val account = MutableStateFlow(AccountView())
        val scope = CoroutineScope(coroutineContext + Job(coroutineContext[Job]) + UnconfinedTestDispatcher(testScheduler))
        val notice = HiddenEnginesNotice(store, scope).apply { start(account, MutableStateFlow(listOf(first, second))) }

        account.value = AccountView(state = ProState.Pro, loaded = true)
        assertFalse(notice.notice.value)
        assertFalse(store.notice)
        assertEquals(emptySet<String>(), store.told)

        // The service out of reach hides the engines but tells nothing.
        account.value = AccountView(state = ProState.Unreachable, loaded = true)
        assertFalse(notice.notice.value)
        scope.cancel()
    }
}
