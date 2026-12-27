// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.testing.waitUntil
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The connections' life with the app in and out of the foreground. */
@OptIn(ExperimentalCoroutinesApi::class)
class ConnectionLifecycleTest {

    /** Three hosts; «c» was disconnected by the user, so it is not running. */
    private class FakeHosts : LifecycleHosts {
        val connected = mutableSetOf("a", "b")
        val log = mutableListOf<String>()
        var wakeUps = 0

        override fun running(): Set<String> = connected.toSet()

        override fun suspend(ids: Set<String>) {
            log += "suspend ${ids.sorted()}"
            connected -= ids
        }

        override fun resume(ids: Set<String>) {
            log += "resume ${ids.sorted()}"
            connected += ids
        }

        override fun wakeUpAll() {
            wakeUps++
        }
    }

    private class Rig(scope: TestScope) {
        val foreground = MutableStateFlow(true)
        val voiceOn = MutableStateFlow(false)
        val hosts = FakeHosts()
        val lifecycle = ConnectionLifecycle(
            foreground = foreground,
            hosts = hosts,
            scope = scope.backgroundScope,
            voiceOn = voiceOn,
        ).also { it.start() }
    }

    @Test
    fun inTheForegroundTheyStayOpen() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        advanceTimeBy(10 * 60_000)

        assertEquals(emptyList<String>(), rig.hosts.log)
        assertEquals(setOf("a", "b"), rig.hosts.connected)
    }

    @Test
    fun aQuickSwitchToAnotherAppKeepsTheConnections() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.foreground.value = false
        advanceTimeBy(29_000)
        rig.foreground.value = true
        advanceTimeBy(60_000)

        assertEquals(emptyList<String>(), rig.hosts.log)
        assertEquals(setOf("a", "b"), rig.hosts.connected)
    }

    @Test
    fun inTheBackgroundTheyCloseAfterThirtySecondsAndComeBackOnReturn() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.foreground.value = false
        advanceTimeBy(29_999)
        assertEquals(setOf("a", "b"), rig.hosts.connected)
        advanceTimeBy(2)
        assertEquals(listOf("suspend [a, b]"), rig.hosts.log)
        assertTrue(rig.hosts.connected.isEmpty())

        val wakeUpsBefore = rig.hosts.wakeUps
        rig.foreground.value = true
        runCurrent()
        assertEquals(listOf("suspend [a, b]", "resume [a, b]"), rig.hosts.log)
        assertEquals(setOf("a", "b"), rig.hosts.connected)
        assertEquals(wakeUpsBefore + 1, rig.hosts.wakeUps)
    }

    @Test
    fun aHostTheUserDisconnectedStaysDisconnected() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.hosts.connected -= "b" // «Disconnect» in the host's detail
        rig.foreground.value = false
        advanceTimeBy(31_000)
        rig.foreground.value = true
        runCurrent()

        assertEquals(listOf("suspend [a]", "resume [a]"), rig.hosts.log)
        assertEquals(setOf("a"), rig.hosts.connected)
    }

    @Test
    fun withVoiceOnTheyStayOpenInTheBackgroundAndCloseAfterTheGraceOnceItEnds() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.voiceOn.value = true
        rig.foreground.value = false // the screen locked mid-turn
        advanceTimeBy(10 * 60_000)
        assertEquals(emptyList<String>(), rig.hosts.log)

        rig.voiceOn.value = false // «Finalizar» from the notification
        advanceTimeBy(29_999)
        assertEquals(emptyList<String>(), rig.hosts.log)
        advanceTimeBy(2)
        assertEquals(listOf("suspend [a, b]"), rig.hosts.log)
    }

    @Test
    fun voiceTurnedOnInTheBackgroundReconnectsWhatWasClosed() = runTest(UnconfinedTestDispatcher()) {
        // Voice carried to this phone (handoff) after the grace closed the connections.
        val rig = Rig(this)
        rig.foreground.value = false
        advanceTimeBy(31_000)
        rig.voiceOn.value = true
        runCurrent()

        assertEquals(listOf("suspend [a, b]", "resume [a, b]"), rig.hosts.log)
        assertEquals(setOf("a", "b"), rig.hosts.connected)
    }

    @Test
    fun stoppedItNoLongerFollowsTheApp() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.foreground.value = false
        advanceTimeBy(31_000)
        assertEquals(listOf("suspend [a, b]"), rig.hosts.log)
        rig.lifecycle.stop()
        rig.foreground.value = true
        runCurrent()
        assertEquals(listOf("suspend [a, b]"), rig.hosts.log)
    }

    // --- A connection opened for a job (an answer from a notification) --------------------------------

    @Test
    fun aJobAfterTheGraceOpensTheConnectionAndClosesItAgain() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.foreground.value = false
        advanceTimeBy(31_000)
        rig.hosts.log.clear()

        val seen = rig.lifecycle.withConnection("a") { rig.hosts.connected.toSet() }

        assertEquals(setOf("a"), seen)
        assertEquals(listOf("resume [a]", "suspend [a]"), rig.hosts.log)
        // Still one of those to connect again on return.
        rig.foreground.value = true
        runCurrent()
        assertEquals(listOf("resume [a]", "suspend [a]", "resume [a, b]"), rig.hosts.log)
    }

    @Test
    fun theGraceDoesNotCloseAConnectionWhileAJobHoldsIt() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.foreground.value = false
        advanceTimeBy(20_000)
        rig.lifecycle.withConnection("a") {
            advanceTimeBy(15_000) // the grace passes meanwhile
            assertEquals(listOf("suspend [b]"), rig.hosts.log)
            assertTrue("a" in rig.hosts.connected)
        }
        assertEquals(listOf("suspend [b]", "suspend [a]"), rig.hosts.log)
        rig.foreground.value = true
        runCurrent()
        assertEquals(setOf("a", "b"), rig.hosts.connected)
    }

    @Test
    fun aJobWithinTheGraceLeavesTheConnectionToIt() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.foreground.value = false
        advanceTimeBy(5_000)
        rig.lifecycle.withConnection("a") { }
        assertEquals(emptyList<String>(), rig.hosts.log)
        advanceTimeBy(26_000)
        assertEquals(listOf("suspend [a, b]"), rig.hosts.log)
    }

    @Test
    fun aJobOnAHostTheUserDisconnectedLeavesItDisconnected() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.hosts.connected -= "b"
        rig.lifecycle.withConnection("b") { assertTrue("b" in rig.hosts.connected) }
        assertEquals(listOf("resume [b]", "suspend [b]"), rig.hosts.log)
        rig.foreground.value = false
        advanceTimeBy(31_000)
        rig.foreground.value = true
        runCurrent()
        assertEquals(setOf("a"), rig.hosts.connected)
    }

    @Test
    fun withVoiceOnAJobLeavesTheConnectionOpen() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        rig.voiceOn.value = true
        rig.foreground.value = false
        advanceTimeBy(60_000)
        rig.lifecycle.withConnection("a") { }
        assertEquals(emptyList<String>(), rig.hosts.log)
    }

    @Test
    fun aReturnToTheForegroundWhileAJobsHostIsBeingClosedLeavesItConnected() {
        // If the job's end decided to close the host and closed it outside the lock, a return to the
        // foreground in between would connect it first, and the late close would leave it closed while visible.
        val suspending = CountDownLatch(1)
        val release = CountDownLatch(1)
        val hosts = object : LifecycleHosts {
            val connected: MutableSet<String> = java.util.Collections.synchronizedSet(mutableSetOf("a"))
            @Volatile var holdNextSuspend = false
            @Volatile var inUse = false
            override fun resumeAfterBackground(ids: Set<String>) {
                resume(ids)
                inUse = true
            }
            override fun running(): Set<String> = synchronized(connected) { connected.toSet() }
            override fun suspend(ids: Set<String>) {
                if (holdNextSuspend) {
                    holdNextSuspend = false
                    suspending.countDown()
                    release.await()
                }
                connected -= ids
            }
            override fun resume(ids: Set<String>) {
                connected += ids
            }
            override fun wakeUpAll() = Unit
        }
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val foreground = MutableStateFlow(true)
        val lifecycle = ConnectionLifecycle(
            foreground = foreground,
            hosts = hosts,
            scope = scope,
            graceMs = 10,
        )
        try {
            lifecycle.start()
            runBlocking { waitUntil { hosts.inUse } }
            foreground.value = false
            runBlocking { waitUntil { "a" !in hosts.running() } } // the grace passed: closed
            hosts.holdNextSuspend = true
            val job = thread { runBlocking { lifecycle.withConnection("a") { assertTrue("a" in hosts.running()) } } }
            assertTrue(suspending.await(5, TimeUnit.SECONDS))
            foreground.value = true
            Thread.sleep(300)
            release.countDown()
            job.join(5_000)
            runBlocking { waitUntil { "a" in hosts.running() } }
        } finally {
            release.countDown()
            scope.cancel()
        }
    }
}
