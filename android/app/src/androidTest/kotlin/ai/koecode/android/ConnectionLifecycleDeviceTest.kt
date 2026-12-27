// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.connection.ConnectionLifecycle
import ai.koecode.state.EngineStatus
import ai.koecode.testing.control.pollUntil
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The connections with the app in the background, on the emulator against the two fake KoeWire engines: they
 * are closed 30 s after the app leaves the screen, and come back (with their resync) when it returns.
 * The app leaves the screen for real: its only activity is stopped, so the process lifecycle sees it.
 * About a minute; scripts/check.sh runs it with the other instrumented tests.
 */
@RunWith(Parameterized::class)
class ConnectionLifecycleDeviceTest(private val pair: FakeHosts.HostPair?) {

    @get:Rule
    val app = FakeHostsRule(pair, launch = false)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph
    private var activity: ActivityScenario<MainActivity>? = null

    @After
    fun restore() {
        activity?.close()
    }

    @Test
    fun theyCloseAfterThirtySecondsAndComeBackOnReturn() {
        toForeground()
        val left = toBackground()

        // A quick switch does not cut them: still running (Android 15 may have dropped the socket itself,
        // in which case they wait to retry), until the grace passes.
        waitFor("the grace") { System.currentTimeMillis() - left >= ConnectionLifecycle.GRACE_MS - MARGIN_MS }
        assertTrue("closed before the grace", running())
        waitFor("the connections closed", timeoutMs = 2 * MARGIN_MS) { !anyRunning() }

        // Back on screen: connected again, with their sessions.
        activity!!.moveToState(Lifecycle.State.RESUMED)
        waitFor("the connections back", timeoutMs = FakeHosts.READY_TIMEOUT_MS) {
            statuses() == listOf(EngineStatus.Connected, EngineStatus.Connected) && graph.client.state.value.engines.all { it.state.sessionsLoaded }
        }
    }

    // --- Helpers -------------------------------------------------------------------------------------

    private fun ids() = listOf(app.hosts.first.id, app.hosts.second.id)

    private fun statuses() = ids().map { FakeHosts.status(graph, it) }

    private fun running() = ids().all { graph.connections[it]?.isRunning == true }

    private fun anyRunning() = ids().any { graph.connections[it]?.isRunning == true }

    private fun toForeground() {
        activity = ActivityScenario.launch(MainActivity::class.java)
        waitFor("the app in the foreground") { graph.foreground.isForeground.value }
        waitFor("both engines connected", timeoutMs = FakeHosts.READY_TIMEOUT_MS) {
            statuses() == listOf(EngineStatus.Connected, EngineStatus.Connected)
        }
    }

    /** Stops the activity, as leaving the app does; returns when the process saw it (ms since 1970). */
    private fun toBackground(): Long {
        activity!!.moveToState(Lifecycle.State.CREATED)
        waitFor("the app in the background") { !graph.foreground.isForeground.value }
        return System.currentTimeMillis()
    }

    private fun waitFor(what: String, timeoutMs: Long = ConnectionLifecycle.GRACE_MS + MARGIN_MS, condition: () -> Boolean) =
        pollUntil(what, timeoutMs, intervalMs = 200, condition)

    companion object {
        private const val MARGIN_MS = 8_000L

        /** The fake KoeWire engines only: the lifecycle does not depend on the protocol. */
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<FakeHosts.HostPair?> = FakeHosts.parameters(FakeHosts.KoeWire)
    }
}
