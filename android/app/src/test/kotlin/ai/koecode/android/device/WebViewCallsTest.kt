// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.device

import ai.koecode.android.device.DeviceDoubles.Companion.ENGINE
import ai.koecode.android.device.DeviceDoubles.Companion.SESSION
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.web.SessionWebViews
import ai.koecode.android.web.FakeWebView
import ai.koecode.android.web.WebPage
import ai.koecode.connection.DeviceAnswer
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.WebView
import ai.koecode.state.SessionRef
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** `webview.*`: the session's page, with and without its live view, in the foreground and the background. */
class WebViewCallsTest {
    private val device = DeviceDoubles()
    private val pages = device.webPages
    private val ref = SessionRef(ENGINE, SESSION)
    private val webLink = AppLink.Web(ENGINE, SESSION)

    private suspend fun call(method: String, vararg params: Pair<String, Any?>): DeviceAnswer = device.call(method, *params)

    private suspend fun open(url: String = "http://localhost:5173/", vararg extra: Pair<String, Any?>) =
        call("webview.open", "session_id" to SESSION, "url" to url, *extra)

    /** A page open on screen: the live view attached. */
    private suspend fun onScreen(): FakeWebView {
        open()
        return FakeWebView().also { view ->
            pages.attach(ref, view)
            view.load(pages.page(ref)!!.url)
        }
    }

    private fun conflict(message: String) = DeviceAnswer.Error(RpcErrorCode.Conflict, message)

    // --- webview.open ---

    @Test
    fun openKeepsTheAgentsUrlAsItIsAndShowsItsScreen() = runTest {
        assertEquals(result("url" to "http://localhost:5173/app"), open("http://localhost:5173/app", "title" to "Vite", "presentation" to "split"))
        assertEquals(WebPage("http://localhost:5173/app", "Vite", "split"), pages.page(ref))
        assertEquals(listOf<AppLink>(webLink), device.opened)
        assertTrue(device.pagesOpened.isEmpty())
    }

    @Test
    fun eachPageAnAgentOpensIsPublishedAsTheSessionsAsItLoads() = runTest {
        open("http://localhost:5173/app", "title" to "Vite", "presentation" to "split")
        open("http://0.0.0.0:3000/")
        call("webview.navigate", "session_id" to SESSION, "url" to "http://[::1]:8080/x")
        assertEquals(
            listOf(
                ref to WebView("http://localhost:5173/app", "Vite", "split"),
                ref to WebView("http://localhost:3000/"),
                ref to WebView("http://[::1]:8080/x"),
            ),
            device.published,
        )
    }

    @Test
    fun aHistoryMovePublishesThePageAgainWhichTheEngineCleared() = runTest {
        val view = onScreen()
        view.load("https://a.dev/2")
        // The engine clears the session's page before the call.
        pages.follow(SessionWebViews(mapOf(ref to WebView("http://localhost:5173/"))))
        pages.follow(SessionWebViews(mapOf(ref to null)))
        device.published.clear()
        call("webview.navigate", "session_id" to SESSION, "nav_action" to "back")
        assertEquals(listOf(ref to WebView("http://localhost:5173/")), device.published)
        assertEquals(false, pages.page(ref)?.closed)
        // A move that fails publishes nothing.
        device.published.clear()
        call("webview.navigate", "session_id" to SESSION, "nav_action" to "back")
        assertTrue(device.published.isEmpty())
    }

    @Test
    fun openTakesUpperCaseIdsAndDropsUnknownPresentations() = runTest {
        call("webview.open", "session_id" to SESSION.uppercase(), "url" to "https://koecode.ai", "presentation" to "sheet")
        assertEquals(WebPage("https://koecode.ai"), pages.page(ref))
    }

    @Test
    fun openInTheBackgroundIsANotificationNamedAsThePage() = runTest {
        device.foreground.value = false
        assertEquals(result("url" to "http://127.0.0.1:3000/"), open("http://127.0.0.1:3000/"))
        assertEquals(listOf(webLink to "127.0.0.1"), device.pagesOpened)
        open("https://koecode.ai/docs", "title" to "Docs")
        assertEquals(webLink to "Docs", device.pagesOpened.last())
        assertTrue(device.opened.isEmpty())
        assertEquals("https://koecode.ai/docs", pages.page(ref)?.url)
    }

    @Test
    fun loopbackUrlsLoadAsTheAgentWroteThemExceptAWildcard() = runTest {
        for (url in listOf("http://[::1]:5173/", "http://127.0.0.2:8080/x", "http://app.localhost:5173/", "https://localhost:8443/")) {
            assertEquals(url, result("url" to url), open(url))
            assertEquals(url, pages.page(ref)?.url)
        }
        assertEquals(result("url" to "http://localhost:5173/a?b=1#c"), open("http://0.0.0.0:5173/a?b=1#c"))
        assertEquals(result("url" to "http://localhost:8080/"), open("http://[::]:8080/"))
        assertEquals("http://localhost:8080/", pages.page(ref)?.url)
    }

    @Test
    fun anEngineWithoutTheTunnelIsAskedToUpdateForLoopbackOnly() = runTest {
        device.tunnel = false
        assertEquals(DeviceAnswer.Error(RpcErrorCode.Unavailable, DeviceRpcs.UPDATE_ENGINE), open("http://localhost:5173/"))
        // The page opens anyway: it says to update the engine.
        assertEquals("http://localhost:5173/", pages.page(ref)?.url)
        assertEquals(listOf<AppLink>(webLink), device.opened)
        assertEquals(
            DeviceAnswer.Error(RpcErrorCode.Unavailable, DeviceRpcs.UPDATE_ENGINE),
            call("webview.navigate", "session_id" to SESSION, "url" to "http://127.0.0.1:3000/"),
        )
        assertEquals(result("url" to "https://koecode.ai"), open("https://koecode.ai"))
        // Not connected: nothing known, so no refusal.
        device.tunnel = null
        assertEquals(result("url" to "http://localhost:5173/"), open("http://localhost:5173/"))
    }

    @Test
    fun openLoadsInTheLiveView() = runTest {
        val view = onScreen()
        open("https://koecode.ai")
        assertEquals("https://koecode.ai", view.current)
    }

    @Test
    fun openWithoutSessionOrUrlIsTheIphonesError() = runTest {
        assertEquals(invalid("missing session_id"), call("webview.open", "url" to "https://koecode.ai"))
        assertEquals(invalid("missing session_id"), call("webview.open", "session_id" to "x", "url" to "https://koecode.ai"))
        assertEquals(invalid("invalid or missing url"), call("webview.open", "session_id" to SESSION))
        assertEquals(invalid("invalid or missing url"), call("webview.open", "session_id" to SESSION, "url" to "no-scheme"))
        assertTrue(pages.pages.value.isEmpty())
        assertTrue(device.opened.isEmpty())
    }

    @Test
    fun onlyWebPagesOpenNoScriptOrLocalFile() = runTest {
        // WebView runs a javascript: URL in the page it shows, and reads file: and content: ones: only http(s) go.
        listOf("javascript:alert(1)", "JavaScript:alert(1)", "file:///sdcard/x.html", "content://media/external/1", "intent://x#Intent;end", "data:text/html,x").forEach { url ->
            assertEquals(url, invalid("invalid or missing url"), open(url))
        }
        assertTrue(pages.pages.value.isEmpty())
        val view = onScreen()
        assertEquals(invalid("invalid url: javascript:alert(1)"), call("webview.navigate", "session_id" to SESSION, "url" to "javascript:alert(1)"))
        assertEquals(listOf(pages.page(ref)!!.url), view.history)
    }

    // --- webview.navigate ---

    @Test
    fun navigateToAUrlLoadsInTheLiveView() = runTest {
        val view = onScreen()
        device.opened.clear()
        assertEquals(result("url" to "http://localhost:5173/b"), call("webview.navigate", "session_id" to SESSION, "url" to "http://localhost:5173/b"))
        assertEquals("http://localhost:5173/b", view.current)
        assertEquals("http://localhost:5173/b", pages.page(ref)?.url)
        assertEquals(result("url" to "http://localhost:5173/c"), call("webview.navigate", "session_id" to SESSION, "url" to "http://0.0.0.0:5173/c"))
        assertEquals("http://localhost:5173/c", view.current)
        assertTrue(device.opened.isEmpty())
    }

    @Test
    fun navigateToAUrlWithoutAViewChangesThePageAndOpensIt() = runTest {
        open("https://a.dev/", "title" to "A")
        device.opened.clear()
        assertEquals(result("url" to "https://a.dev/b"), call("webview.navigate", "session_id" to SESSION, "url" to "https://a.dev/b"))
        assertEquals(WebPage("https://a.dev/b", "A"), pages.page(ref))
        assertEquals(listOf<AppLink>(webLink), device.opened)
    }

    @Test
    fun navigateToAUrlWithoutAPageOpensOne() = runTest {
        device.foreground.value = false
        call("webview.navigate", "session_id" to SESSION, "url" to "https://a.dev/")
        assertEquals(WebPage("https://a.dev/"), pages.page(ref))
        assertEquals(listOf(webLink to "a.dev"), device.pagesOpened)
    }

    @Test
    fun navigateMovesInTheHistory() = runTest {
        val view = onScreen()
        view.load("https://a.dev/2")
        assertEquals(result("nav_action" to "back"), call("webview.navigate", "session_id" to SESSION, "nav_action" to "back"))
        assertEquals("http://localhost:5173/", view.current)
        assertEquals(result("nav_action" to "forward"), call("webview.navigate", "session_id" to SESSION, "nav_action" to "forward"))
        assertEquals("https://a.dev/2", view.current)
        assertEquals(result("nav_action" to "reload"), call("webview.navigate", "session_id" to SESSION, "nav_action" to "reload"))
        assertEquals(1, view.reloads)
    }

    @Test
    fun navigatePastTheHistoryIsTheIphonesError() = runTest {
        onScreen()
        assertEquals(conflict("no previous page in history"), call("webview.navigate", "session_id" to SESSION, "nav_action" to "back"))
        assertEquals(conflict("no next page in history"), call("webview.navigate", "session_id" to SESSION, "nav_action" to "forward"))
    }

    @Test
    fun aHistoryMoveWithoutAViewIsTheIphonesError() = runTest {
        open()
        for (action in listOf("back", "forward", "reload")) {
            assertEquals(unavailable("web view not open for session"), call("webview.navigate", "session_id" to SESSION, "nav_action" to action))
        }
    }

    @Test
    fun navigateWithBadParamsIsTheIphonesError() = runTest {
        onScreen()
        assertEquals(invalid("missing session_id"), call("webview.navigate", "nav_action" to "back"))
        assertEquals(invalid("invalid url: /relative"), call("webview.navigate", "session_id" to SESSION, "url" to "/relative"))
        assertEquals(invalid("unknown nav_action: home"), call("webview.navigate", "session_id" to SESSION, "nav_action" to "home"))
        assertEquals(invalid("provide either 'url' or 'nav_action'"), call("webview.navigate", "session_id" to SESSION))
    }

    // --- webview.screenshot ---

    @Test
    fun screenshotIsThePngOfTheLiveView() = runTest {
        val view = onScreen()
        view.png = byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47)
        assertEquals(
            result("image" to byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47), "mime_type" to "image/png"),
            call("webview.screenshot", "session_id" to SESSION),
        )
    }

    @Test
    fun screenshotWithoutAViewOrInTheBackgroundIsNotVisible() = runTest {
        val notVisible = unavailable("web view not open or not visible for this session")
        assertEquals(notVisible, call("webview.screenshot", "session_id" to SESSION))
        open()
        assertEquals(notVisible, call("webview.screenshot", "session_id" to SESSION))
        val view = FakeWebView()
        pages.attach(ref, view)
        device.foreground.value = false
        assertEquals(notVisible, call("webview.screenshot", "session_id" to SESSION))
    }

    @Test
    fun screenshotOfAViewNotDrawnYetIsNotReady() = runTest {
        onScreen().png = null
        assertEquals(unavailable("web view not ready yet"), call("webview.screenshot", "session_id" to SESSION))
        assertEquals(invalid("missing session_id"), call("webview.screenshot"))
    }

    // --- webview.console_logs ---

    @Test
    fun consoleLogsReadTheSessionsConsoleOldestFirst() = runTest {
        open()
        device.now = 1_700_000_000_123
        pages.log(ref, "log", "listo")
        pages.log(ref, "error", "TypeError: x")
        assertEquals(
            result(
                "logs" to listOf(
                    mapOf("level" to "log", "message" to "listo", "timestamp" to 1_700_000_000_123L),
                    mapOf("level" to "error", "message" to "TypeError: x", "timestamp" to 1_700_000_000_123L),
                ),
            ),
            call("webview.console_logs", "session_id" to SESSION),
        )
    }

    @Test
    fun consoleLogsFilterLimitAndClear() = runTest {
        open()
        repeat(5) { pages.log(ref, if (it % 2 == 0) "error" else "log", "m$it") }
        val read = call("webview.console_logs", "session_id" to SESSION, "level" to "error", "pattern" to "m[24]", "limit" to 1, "clear" to true)
        assertEquals(result("logs" to listOf(mapOf("level" to "error", "message" to "m4", "timestamp" to 1_000L))), read)
        assertEquals(result("logs" to emptyList<Any>()), call("webview.console_logs", "session_id" to SESSION))
    }

    @Test
    fun consoleLogsIgnoreAnInvalidPattern() = runTest {
        open()
        pages.log(ref, "log", "a")
        val read = call("webview.console_logs", "session_id" to SESSION, "pattern" to "[unclosed")
        assertEquals(1, ((read as DeviceAnswer.Result).value["logs"])?.asList?.size)
    }

    @Test
    fun consoleLogsWithAPatternThatNeverEndsIsRefused() = runTest {
        open()
        pages.log(ref, "log", "a".repeat(64) + "!")
        assertEquals(invalid("pattern too slow: (.*a){20}$"), call("webview.console_logs", "session_id" to SESSION, "pattern" to "(.*a){20}$"))
    }

    @Test
    fun consoleLogsWorkWithoutTheViewAndInTheBackground() = runTest {
        val view = onScreen()
        pages.log(ref, "warn", "w")
        pages.detach(ref, view)
        device.foreground.value = false
        val read = call("webview.console_logs", "session_id" to SESSION) as DeviceAnswer.Result
        assertEquals(1, read.value["logs"]?.asList?.size)
    }

    @Test
    fun consoleLogsOfASessionWithoutAPageIsTheIphonesError() = runTest {
        assertEquals(unavailable("web view not open or not visible for this session"), call("webview.console_logs", "session_id" to SESSION))
        assertEquals(invalid("missing session_id"), call("webview.console_logs"))
        assertNull(pages.page(ref))
    }
}
