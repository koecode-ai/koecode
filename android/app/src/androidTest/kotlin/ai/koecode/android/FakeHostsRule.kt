// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.state.EngineState
import ai.koecode.state.SessionRef
import ai.koecode.testing.control.pollUntil
import android.Manifest
import android.app.NotificationManager
import android.os.Build
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assume.assumeTrue
import org.junit.rules.ExternalResource

/**
 * The app against [pair]'s fake hosts, for the tests run once per [HostPair]: before each test (skipped
 * when no hosts were given) [setUp] runs, both hosts are left fresh and paired ([FakeHosts.prepare]) and,
 * with [launch], MainActivity is started; after it, the activity is closed. Next to a Compose rule it
 * goes inside it (`@get:Rule(order = 1)`), where a `@Before` would run.
 */
class FakeHostsRule(
    private val pair: HostPair?,
    private val launch: Boolean = true,
    private val setUp: () -> Unit = {},
) : ExternalResource() {
    private val graph = InstrumentationRegistry.getInstrumentation().targetContext.appGraph

    /** The two engines, once paired. */
    lateinit var hosts: FakeHosts.Paired
        private set

    /** MainActivity, when [launch]ed. */
    var activity: ActivityScenario<MainActivity>? = null
        private set

    override fun before() {
        assumeTrue("No fake hosts: run scripts/fake-hosts.sh and pass their addresses (scripts/check.sh does both)", pair != null)
        setUp()
        hosts = FakeHosts.prepare(graph, pair!!)
        // Pairing two demo engines can raise the account notice. Its dialog takes keyboard and
        // touch input even when Compose can still find the screen underneath.
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", UI_TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        if (launch) {
            activity = ActivityScenario.launch(MainActivity::class.java)
        }
    }

    override fun after() {
        activity?.close()
    }

    /** The system's back, as the activity gets it. */
    fun back() {
        activity?.onActivity { it.onBackPressedDispatcher.onBackPressed() }
    }

    /** [session]'s project's items, picked by [items] from its engine's state; null until both are there. */
    fun <T> projectItems(session: SessionRef, items: (EngineState, String) -> List<T>?): List<T>? {
        val state = graph.client.state.value
        val projectId = state.session(session)?.projectId ?: return null
        return state.engine(session.engineId)?.state?.let { items(it, projectId) }
    }

    /** The item of [session]'s project ([projectItems]) that [matches], waiting for it (as [what]). */
    fun <T : Any> projectItem(what: String, session: SessionRef, items: (EngineState, String) -> List<T>?, matches: (T) -> Boolean): T {
        var found: T? = null
        pollUntil(what, UI_TIMEOUT_MS, 100) {
            found = projectItems(session, items)?.firstOrNull(matches)
            found != null
        }
        return found!!
    }
}

/** Lets the app post notifications (a permission from Android 13 on) and clears the ones it has up. */
fun allowNotifications() {
    val instrumentation = InstrumentationRegistry.getInstrumentation()
    val context = instrumentation.targetContext
    if (Build.VERSION.SDK_INT >= 33) {
        instrumentation.uiAutomation.grantRuntimePermission(context.packageName, Manifest.permission.POST_NOTIFICATIONS)
    }
    context.getSystemService(NotificationManager::class.java).cancelAll()
}
