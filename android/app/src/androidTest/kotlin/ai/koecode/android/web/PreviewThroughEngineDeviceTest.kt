// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.FakeHosts
import ai.koecode.android.UI_TIMEOUT_MS
import ai.koecode.android.appGraph
import ai.koecode.android.feature.web.PreviewPage
import ai.koecode.android.web.PreviewEngineDevice.Companion.ROUTE_HOST
import ai.koecode.android.web.PreviewEngineDevice.Companion.ROUTE_TAILCAT
import ai.koecode.android.web.PreviewEngineDevice.Companion.TIMEOUT_MS
import ai.koecode.android.web.PreviewEngineDevice.Companion.evaluate
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.testing.control.pollUntil
import android.app.Activity
import android.content.Intent
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.runner.lifecycle.ActivityLifecycleMonitorRegistry
import androidx.test.runner.lifecycle.Stage
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The preview end to end on the device: the app's own WebView, its proxy and the engine's loopback tunnel, against
 * the real engine and the daemon's development server on the computer ([PreviewEngineDevice]). The server listens
 * on the computer's `::1` only and nothing listens on the device's loopback, so a page that loads came through the
 * engine. Each run tests one route, the instrumentation argument `koecodePreviewRoute`:
 *
 * - `host`: the app paired by the computer's address. The page of `http://localhost:<p>/`, opened as an engine's
 *   link, loads as written, its `fetch` to the API on another port and its WebSocket echo work (the page's own
 *   script says so in its title), and so do the same page by `127.0.0.1`, `[::1]` and a name under `.localhost`,
 *   navigated to in the same preview; a request to another address
 *   of `127.0.0.0/8` reaches the server through the engine too (which refuses that host, as Vite does). A port
 *   where nothing listens shows the preview's own page that says so.
 * - `tailcat`: the app paired by the engine's Tailcat address alone, through the test relay: the same page, its
 *   `fetch` and its WebSocket.
 *
 * scripts/check.sh runs it in its device step, once per route, each with a fresh pairing link. Without the
 * arguments it is skipped, as in the run of every class against the fake engines.
 */
@RunWith(AndroidJUnit4::class)
class PreviewThroughEngineDeviceTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph
    private var engine: PreviewEngineDevice? = null

    @Before
    fun start() {
        engine = PreviewEngineDevice.fromArguments()
        assumeTrue("No preview engine: scripts/check.sh starts it (scripts/preview-engine.sh)", engine != null)
        FakeHosts.unpairAll(graph)
        PreviewEngineDevice.trustTestRelay(true)
        // As the launcher does, in the app's own task: where the preview's screen opens.
        val launch = checkNotNull(context.packageManager.getLaunchIntentForPackage(context.packageName))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
        context.startActivity(launch)
        pollUntil("the app in front", UI_TIMEOUT_MS, 100) { activities(Stage.RESUMED).isNotEmpty() }
    }

    @After
    fun stop() {
        if (engine == null) return
        val live = activities(*LIVE)
        instrumentation.runOnMainSync { live.forEach(Activity::finish) }
        pollUntil("the app closed", UI_TIMEOUT_MS, 100) { activities(*LIVE).isEmpty() }
        FakeHosts.unpairAll(graph)
        PreviewEngineDevice.trustTestRelay(false)
    }

    @Test
    fun byTheEnginesAddressThePageItsFetchAndItsWebSocketWork() {
        val engine = engine!!
        assumeTrue("This run tests the route ${engine.route}", engine.route == ROUTE_HOST)
        val id = pair(ROUTE_HOST) { it == ConnectionRoute.Host(engine.host) }.id
        val page = open(id, "http://localhost:${engine.pagePort}/")
        pageWorks(page, "http://localhost:${engine.pagePort}/")

        // The same page by each way of writing the loopback: WebView sends each of them to the proxy, and the
        // engine's tunnel always asks for localhost on its computer.
        for (host in listOf("127.0.0.1", "[::1]", "app.localhost")) {
            val url = "http://$host:${engine.pagePort}/"
            navigate(id, url)
            pageWorks(page, url)
        }

        // Another address of 127.0.0.0/8 reaches the server through the engine too: the server's own refusal of
        // that host (as Vite's allowedHosts), not a failure to connect on the device.
        navigate(id, "http://127.0.0.2:${engine.pagePort}/")
        pollUntil("the server's refusal of 127.0.0.2", TIMEOUT_MS, 200) {
            evaluate(page.webView, "document.body ? document.body.innerText : ''")?.contains("Blocked request") == true
        }

        // A port where nothing of the user listens: the preview says so, and never loads the device's own.
        val closed = PreviewEngineDevice.closedPort(graph, id)
        navigate(id, "http://localhost:$closed/")
        pollUntil("the page of port not served for $closed", TIMEOUT_MS, 200) { onMain { page.state.problem } == PreviewProblem.PortNotServed(closed) }
        assertEquals(ConnectionRoute.Host(engine.host), PreviewEngineDevice.route(graph, id))
    }

    @Test
    fun byTailcatAloneThePageItsFetchAndItsWebSocketWork() {
        val engine = engine!!
        assumeTrue("This run tests the route ${engine.route}", engine.route == ROUTE_TAILCAT)
        val id = pair(ROUTE_TAILCAT) { it == ConnectionRoute.Tailcat }.id
        val url = "http://localhost:${engine.pagePort}/"
        pageWorks(open(id, url), url)
        assertEquals(ConnectionRoute.Tailcat, PreviewEngineDevice.route(graph, id))
    }

    // --- Helpers -------------------------------------------------------------------------------------

    private fun pair(route: String, accept: (ConnectionRoute) -> Boolean): PairedEngine =
        PreviewEngineDevice.pair(graph, engine!!.linkFor(route), accept)

    /**
     * [url] opened as an engine's link opens it (no session: the engine's own page), once the preview shows it: its
     * page is the agent's URL as written.
     */
    private fun open(engineId: String, url: String): PreviewPage {
        val ref = WebPages.enginePage(engineId)
        instrumentation.runOnMainSync { assertTrue(graph.webLinks.open(url, engineId, null)) }
        val page = PreviewEngineDevice.previewPage(graph, ref)
        assertEquals(url, onMain { graph.webPages.page(ref)?.url })
        return page
    }

    /** The preview on screen, of the engine's own page, goes to [url], as `webview.navigate` takes it. */
    private fun navigate(engineId: String, url: String) {
        val ref = WebPages.enginePage(engineId)
        instrumentation.runOnMainSync { assertTrue(graph.webPages.navigate(ref, url)) }
        assertEquals(url, onMain { graph.webPages.page(ref)?.url })
    }

    /** The development server's page loaded in [page] from [url]: its API's answer and its WebSocket's echo arrived. */
    private fun pageWorks(page: PreviewPage, url: String) {
        pollUntil("the page of $url, its fetch and its WebSocket", TIMEOUT_MS, 200) {
            evaluate(page.webView, "location.href + ' ' + document.title") == "\"$url devserver ok\""
        }
        assertEquals("\"ok\"", evaluate(page.webView, "document.getElementById('api').textContent"))
        assertEquals("\"ok\"", evaluate(page.webView, "document.getElementById('ws').textContent"))
        assertEquals(null, onMain { page.state.problem })
    }

    private fun <T> onMain(read: () -> T): T {
        var value: Result<T>? = null
        instrumentation.runOnMainSync { value = runCatching(read) }
        return value!!.getOrThrow()
    }

    private fun activities(vararg stages: Stage): List<Activity> {
        val found = mutableListOf<Activity>()
        instrumentation.runOnMainSync {
            val monitor = ActivityLifecycleMonitorRegistry.getInstance()
            stages.forEach { found += monitor.getActivitiesInStage(it) }
        }
        return found
    }

    private companion object {
        val LIVE = arrayOf(Stage.PRE_ON_CREATE, Stage.CREATED, Stage.STARTED, Stage.RESUMED, Stage.PAUSED, Stage.STOPPED)
    }
}
