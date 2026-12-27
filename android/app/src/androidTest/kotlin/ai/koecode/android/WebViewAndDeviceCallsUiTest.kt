// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.chat.place
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.web.PreviewEngineDevice
import ai.koecode.koewire.KoeValue
import ai.koecode.state.SessionRef
import ai.koecode.testing.control.FakeEngineControl
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.PaneTestTags
import ai.koecode.testtags.WebViewTestTags
import android.app.Activity
import android.content.ClipboardManager
import android.content.Intent
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import android.graphics.BitmapFactory
import android.util.Base64
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.runner.lifecycle.ActivityLifecycleMonitorRegistry
import androidx.test.runner.lifecycle.Stage
import java.net.Inet4Address
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.ServerSocket
import java.net.Socket
import kotlin.concurrent.thread
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The engine's calls to this device and the web view on the emulator, against
 * the fake engine (its `rpc`s). The test serves two pages itself, on the emulator's own address; the host,
 * driven through its control port (`device_rpc`, [FakeEngineControl.callDevice]), has the app open the first,
 * and the test checks what the app shows and what it answers: the page with its title and host,
 * navigating to the second and back and forward, the screenshot, the console with its filters, the
 * «Web» entry of the chat, a `localhost` page of an engine without the loopback tunnel (the fake one), which says to
 * update the engine and never loads this phone's `localhost`, also from `browser.open_url`, the clipboard, a
 * notification, and opening another session.
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class WebViewAndDeviceCallsUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair, launch = false, setUp = ::allowNotifications)
    private val ui = UiWaits(compose)

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph
    private var pages: PageServer? = null

    @Before
    fun launch() {
        pages = PageServer()
        // As the launcher does, in the app's own task: where the links the engine's calls open land
        // (onNewIntent of the same activity). ActivityScenario's would stay behind, in its own task.
        val launch = checkNotNull(context.packageManager.getLaunchIntentForPackage(context.packageName))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
        context.startActivity(launch)
        pollUntil("the app in front", UI_TIMEOUT_MS, 100) { activities(Stage.RESUMED).isNotEmpty() }
    }

    @After
    fun close() {
        pages?.close()
        instrumentation.runOnMainSync { activities(*LIVE).forEach { it.finish() } }
        pollUntil("the app closed", UI_TIMEOUT_MS, 100) { activities(*LIVE).isEmpty() }
    }

    @Test
    fun eachSessionKeepsItsPageAndHistoryWhenReopened() {
        val server = pages!!
        val first = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        val second = FakeHosts.ref(graph, app.hosts.first.id, "api")
        fun switchTo(ref: SessionRef) {
            leavePreview()
            instrumentation.runOnMainSync {
                (activities(Stage.RESUMED).single() as MainActivity).onBackPressedDispatcher.onBackPressed()
            }
            ui.waitUntilGone(hasTestTag(ChatTestTags.PAGER))
            ui.openSession(ref)
            ui.waitFor(hasTestTag(ChatTestTags.page(ref)))
        }

        ui.openSession(first)
        ui.waitFor(hasTestTag(ChatTestTags.page(first)))
        call("webview.open", "session_id" to first.sessionId, "url" to server.first)
        ui.waitForTag(WebViewTestTags.PAGE)
        waitForPage(first, server.first, "Página A")
        call("webview.navigate", "session_id" to first.sessionId, "url" to server.second)
        waitForPage(first, server.second, "Página B")
        val document = PreviewEngineDevice.previewPage(graph, first).webView
        assertEquals("42", PreviewEngineDevice.evaluate(document, "window.sessionMarker = 42"))
        switchTo(second)
        call("webview.open", "session_id" to second.sessionId, "url" to server.first)
        ui.waitForTag(WebViewTestTags.PAGE)
        waitForPage(second, server.first, "Página A")
        switchTo(first)
        ui.openPlace(ProjectPlace.Web)
        ui.waitForTag(WebViewTestTags.PAGE)
        val restored = PreviewEngineDevice.previewPage(graph, first).webView
        assertEquals("42", PreviewEngineDevice.evaluate(restored, "window.sessionMarker"))
        call("webview.navigate", "session_id" to first.sessionId, "nav_action" to "back")
        waitForShown(first, server.first, "Página A", page = server.second)
        call("webview.navigate", "session_id" to first.sessionId, "nav_action" to "forward")
        waitForShown(first, server.second, "Página B", page = server.second)
        switchTo(second)
        ui.openPlace(ProjectPlace.Web)
        ui.waitForTag(WebViewTestTags.PAGE)
        instrumentation.runOnMainSync {
            val view = checkNotNull(graph.webPages.view(second))
            assertTrue(!view.canGoBack() && !view.canGoForward())
            assertEquals(server.first, graph.webPages.page(second)?.shownUrl)
        }
    }

    @Test
    fun theEngineOpensAPageAndUsesTheDevice() {
        val pages = pages!!
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        val api = FakeHosts.ref(graph, app.hosts.first.id, "api")
        ui.openSession(koecode)
        ui.waitFor(hasTestTag(ChatTestTags.page(koecode)))
        // No page yet: no «Web» in the chat.
        assertTrue(compose.onAllNodes(hasTestTag(ChatTestTags.place(ProjectPlace.Web)), useUnmergedTree = true).fetchSemanticsNodes().isEmpty())

        // webview.open: the app is in front, so its screen opens with the engine's title and the page's host.
        val opened = call("webview.open", "session_id" to koecode.sessionId, "url" to pages.first, "title" to TITLE)
        assertEquals(pages.first, opened["url"]?.asString)
        ui.waitForTag(WebViewTestTags.PAGE)
        ui.waitFor(hasText(TITLE))
        ui.waitFor(hasText(pages.host) and hasTestTag(WebViewTestTags.HOST))
        waitForPage(koecode, pages.first, "Página A")

        // Its console: what the page writes while it parses (before onPageStarted could inject anything)
        // and after loading (an object as JSON).
        waitForLog(koecode, "info", "a analizándose")
        waitForLog(koecode, "log", "a cargada")
        waitForLog(koecode, "warn", """aviso {"n":1}""")

        // webview.navigate to the second page, then back and forward through the view's history. A move through
        // the history changes where the view is, not the session's page, which stays the second (as the desktop's).
        assertEquals(pages.second, call("webview.navigate", "session_id" to koecode.sessionId, "url" to pages.second)["url"]?.asString)
        waitForPage(koecode, pages.second, "Página B")
        waitForLog(koecode, "error", "b falló")
        assertEquals("back", call("webview.navigate", "session_id" to koecode.sessionId, "nav_action" to "back")["nav_action"]?.asString)
        waitForShown(koecode, pages.first, "Página A", page = pages.second)
        call("webview.navigate", "session_id" to koecode.sessionId, "nav_action" to "forward")
        waitForShown(koecode, pages.second, "Página B", page = pages.second)

        // Turning the device keeps the page and its history: the activity is not rebuilt around it.
        turn(ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE, Configuration.ORIENTATION_LANDSCAPE)
        assertEquals("back", call("webview.navigate", "session_id" to koecode.sessionId, "nav_action" to "back")["nav_action"]?.asString)
        waitForShown(koecode, pages.first, "Página A", page = pages.second)
        call("webview.navigate", "session_id" to koecode.sessionId, "nav_action" to "forward")
        waitForShown(koecode, pages.second, "Página B", page = pages.second)
        turn(ActivityInfo.SCREEN_ORIENTATION_PORTRAIT, Configuration.ORIENTATION_PORTRAIT)

        // webview.screenshot: what shows, as a PNG.
        val shot = call("webview.screenshot", "session_id" to koecode.sessionId)
        assertEquals("image/png", shot["mime_type"]?.asString)
        val png = bytes(shot["image"])
        val image = BitmapFactory.decodeByteArray(png, 0, png.size)
        assertNotNull("the screenshot is not an image", image)
        assertTrue("an empty screenshot", image.width > 0 && image.height > 0)

        // webview.console_logs: by level, by pattern, a limit, and emptied with clear. (Each page writes
        // again when the history brings it back, unless WebView restores it from its cache.)
        val errors = logs(koecode, "level" to "error")
        assertTrue("errors: $errors", errors.isNotEmpty() && errors.all { it["level"]?.asString == "error" && it["message"]?.asString == "b falló" })
        val loaded = messages(logs(koecode, "pattern" to "^a carg"))
        assertTrue("by pattern: $loaded", loaded.isNotEmpty() && loaded.all { it == "a cargada" })
        assertEquals(1, logs(koecode, "limit" to 1).size)
        assertTrue(logs(koecode, "clear" to true).isNotEmpty())
        assertTrue(logs(koecode).isEmpty())

        // Back to the chat (the toolbar's back; the system's would go through the page's history first):
        // its «⋯» now has «Web», which shows the page again.
        leavePreview()
        ui.openPlace(ProjectPlace.Web)
        ui.waitForTag(WebViewTestTags.PAGE)
        waitForPage(koecode, pages.second, "Página B")

        // A page on the engine's machine (`localhost`) keeps its address; the fake engine has no loopback tunnel,
        // so the call says to update it and the page says so too, over the whole page, never this phone's localhost.
        val local = "http://localhost:$CLOSED_PORT/"
        assertEquals(UPDATE_ENGINE, error("webview.navigate", "session_id" to koecode.sessionId, "url" to local))
        waitForPage(koecode, local)
        ui.waitForTag(WebViewTestTags.LOAD_ERROR)
        ui.waitFor(hasText(context.getString(R.string.web_preview_update_engine_title)))
        // Over the whole page: WebView's own error page does not show around the card.
        assertEquals(
            compose.onNode(hasTestTag(WebViewTestTags.PAGE)).getBoundsInRoot(),
            compose.onNode(hasTestTag(WebViewTestTags.LOAD_ERROR)).getBoundsInRoot(),
        )

        // browser.open_url with a `localhost` URL: the session's preview, not the system browser (which would load
        // this phone's), with the same answer.
        val other = "http://127.0.0.1:$CLOSED_PORT/other"
        assertEquals(UPDATE_ENGINE, error("browser.open_url", "session_id" to koecode.sessionId, "url" to other))
        waitForPage(koecode, other)
        ui.waitFor(hasText(context.getString(R.string.web_preview_update_engine_title)))
        assertEquals(1, activities(*LIVE).size)

        // clipboard.copy: in the system's clipboard.
        assertEquals(KoeValue.Bool(true), call("clipboard.copy", "text" to COPIED)["copied"])
        assertEquals(COPIED, clipboard())

        // app.select_session: the other session's chat opens.
        assertEquals(KoeValue.Bool(true), call("app.select_session", "target_session_id" to api.sessionId)["selected"])
        ui.waitFor(hasTestTag(ChatTestTags.page(api)))
        compose.onNode(hasTestTag(ChatTestTags.page(api))).assertIsDisplayed()
        // Every link (the page, the session) went to the one activity, as a notification's tap does.
        assertEquals(1, activities(*LIVE).size)
    }

    // --- Helpers -------------------------------------------------------------------------------------

    private fun leavePreview() {
        val back = hasContentDescription(context.getString(R.string.back))
        compose.onNode(back and hasAnyAncestor(hasTestTag(PaneTestTags.DETAIL))).performClick()
        ui.waitForTag(ChatTestTags.MORE)
        ui.waitUntilGone(hasTestTag(WebViewTestTags.PAGE))
    }

    /** The app turned to [requested], until its configuration is [orientation]. */
    private fun turn(requested: Int, orientation: Int) {
        instrumentation.runOnMainSync { activities(Stage.RESUMED).single().requestedOrientation = requested }
        pollUntil("turned to $orientation", UI_TIMEOUT_MS, 100) {
            activities(Stage.RESUMED).singleOrNull()?.resources?.configuration?.orientation == orientation
        }
    }

    /** The app's activities in any of [stages] (MainActivity: one, unless a link started another). */
    private fun activities(vararg stages: Stage): List<Activity> {
        val found = mutableListOf<Activity>()
        val collect = {
            val monitor = ActivityLifecycleMonitorRegistry.getInstance()
            stages.forEach { found += monitor.getActivitiesInStage(it) }
        }
        if (android.os.Looper.myLooper() == android.os.Looper.getMainLooper()) collect() else instrumentation.runOnMainSync(collect)
        return found
    }

    /** [method] from the host to the app; its error's message, failing on a result or another error than `unavailable`. */
    private fun error(method: String, vararg params: Pair<String, Any?>): String? {
        val answer = pair!!.first.control.callDevice(method, mapOf(*params))
        val error = checkNotNull(answer["error"]) { "$method ($pair) answered $answer" }
        assertEquals("$method ($pair) answered $answer", "unavailable", error["code"]?.asString)
        return error["message"]?.asString
    }

    /** [method] from the host to the app; its result, failing on an error. */
    private fun call(method: String, vararg params: Pair<String, Any?>): KoeValue {
        val answer = pair!!.first.control.callDevice(method, mapOf(*params))
        return checkNotNull(answer["result"]) { "$method ($pair) answered $answer" }
    }

    private fun logs(ref: SessionRef, vararg params: Pair<String, Any?>): List<KoeValue> =
        call("webview.console_logs", "session_id" to ref.sessionId, *params)["logs"]?.asList.orEmpty()

    private fun messages(logs: List<KoeValue>): List<String> = logs.mapNotNull { it["message"]?.asString }

    /** Waits until the session's console has an entry at [level] starting with [message], read as the host does. */
    private fun waitForLog(ref: SessionRef, level: String, message: String) {
        var seen: List<KoeValue> = emptyList()
        runCatching {
            pollUntil("«$message» in the console ($pair)", UI_TIMEOUT_MS, 250) {
                seen = logs(ref)
                seen.any { it["level"]?.asString == level && it["message"]?.asString?.startsWith(message) == true }
            }
        }.onFailure { throw AssertionError("«$message» ($level) not in the console, which has: $seen", it) }
    }

    /** Waits until the session's page is [url], titled [pageTitle] by the page when given. */
    private fun waitForPage(ref: SessionRef, url: String, pageTitle: String? = null) {
        pollUntil("$url shown ($pair)", UI_TIMEOUT_MS, 100) {
            var page: ai.koecode.android.web.WebPage? = null
            instrumentation.runOnMainSync { page = graph.webPages.page(ref) }
            page?.url == url && (pageTitle == null || page?.pageTitle == pageTitle)
        }
    }

    /**
     * Waits until the session's view is at [shown], titled [pageTitle] by the page, while the session's page is still
     * [page]: a move through the view's history.
     */
    private fun waitForShown(ref: SessionRef, shown: String, pageTitle: String, page: String) {
        pollUntil("$shown in the view ($pair)", UI_TIMEOUT_MS, 100) {
            var now: ai.koecode.android.web.WebPage? = null
            instrumentation.runOnMainSync { now = graph.webPages.page(ref) }
            now?.shownUrl == shown && now?.pageTitle == pageTitle
        }
        var now: ai.koecode.android.web.WebPage? = null
        instrumentation.runOnMainSync { now = graph.webPages.page(ref) }
        assertEquals("the session's page ($pair)", page, now?.url)
    }

    /** A binary result: MessagePack bin, which JSON carries as base64 text. */
    private fun bytes(value: KoeValue?): ByteArray = when (value) {
        is KoeValue.Bin -> value.value
        is KoeValue.Str -> Base64.decode(value.value, Base64.DEFAULT)
        else -> throw AssertionError("no image: $value")
    }

    /** The clipboard's text, read where Android lets it be read: the app in front, on its main thread. */
    private fun clipboard(): String? {
        var text: String? = null
        instrumentation.runOnMainSync {
            text = context.getSystemService(ClipboardManager::class.java)?.primaryClip?.getItemAt(0)?.text?.toString()
        }
        return text
    }

    /**
     * The test's own web server on the emulator, on all its addresses: the pages are reached at the
     * emulator's address ([host]), which is not `localhost`, so the app loads them as they are.
     * `/a.html` and `/b.html` write to their console once loaded; `/a.html` also as it parses, in its
     * `<head>`, which only a console script run at document start sees.
     */
    private class PageServer : AutoCloseable {
        private val server = ServerSocket().apply { bind(InetSocketAddress(0)) }
        val host: String = emulatorAddress()
        val first = "http://$host:${server.localPort}/a.html"
        val second = "http://$host:${server.localPort}/b.html"

        init {
            thread(name = "test-pages", isDaemon = true) {
                while (!server.isClosed) {
                    val socket = runCatching { server.accept() }.getOrNull() ?: break
                    thread(isDaemon = true) { runCatching { serve(socket) } }
                }
            }
        }

        private fun serve(socket: Socket) = socket.use {
            val reader = it.getInputStream().bufferedReader()
            val path = reader.readLine().orEmpty().split(' ').getOrNull(1).orEmpty()
            while (reader.readLine()?.isNotEmpty() == true) Unit
            val page = PAGES[path]
            val body = (page ?: "not found").toByteArray()
            val status = if (page != null) "200 OK" else "404 Not Found"
            val head = "HTTP/1.1 $status\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: ${body.size}\r\n" +
                "Cache-Control: no-store\r\nConnection: close\r\n\r\n"
            it.getOutputStream().apply {
                write(head.toByteArray())
                write(body)
                flush()
            }
        }

        override fun close() = server.close()

        private companion object {
            val PAGES = mapOf(
                "/a.html" to page("Página A", "console.log('a cargada'); console.warn('aviso', {n: 1});", parsing = "console.info('a analizándose');"),
                "/b.html" to page("Página B", "console.error('b falló');"),
            )

            fun page(title: String, script: String, parsing: String = "") = """
                <!doctype html><html><head><meta charset="utf-8"><title>$title</title><script>$parsing</script></head>
                <body><h1>$title</h1>
                <script>window.addEventListener('load', function () { setTimeout(function () { $script }, 500); });</script>
                </body></html>
            """.trimIndent()

            /** The emulator's own IPv4 address (10.0.2.15 or 10.0.2.16), not its loopback. */
            fun emulatorAddress(): String = NetworkInterface.getNetworkInterfaces().toList()
                .filter { it.isUp && !it.isLoopback }
                .flatMap { it.inetAddresses.toList() }
                .first { it is Inet4Address && !it.isLoopbackAddress }
                .hostAddress!!
        }
    }

    private companion object {
        const val TITLE = "Demo web"
        const val COPIED = "copiado desde el motor"

        /** The answer to a `localhost` page of an engine without the loopback tunnel. */
        const val UPDATE_ENGINE = ai.koecode.android.device.DeviceRpcs.UPDATE_ENGINE

        /** The stages of an activity not yet destroyed. */
        val LIVE = arrayOf(Stage.PRE_ON_CREATE, Stage.CREATED, Stage.STARTED, Stage.RESUMED, Stage.PAUSED, Stage.STOPPED)

        /** A port nothing listens on, on the computer running the hosts (tcpmux). */
        const val CLOSED_PORT = 1

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
