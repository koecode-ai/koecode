// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.device

import ai.koecode.android.navigation.AppLink
import ai.koecode.android.web.WebPages
import ai.koecode.connection.DeviceAnswer
import ai.koecode.android.feature.files.nameOf
import ai.koecode.koewire.WebView
import ai.koecode.state.SessionRef
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Every device call the app answers without the web view, with doubles of the system. */
class DeviceRpcsTest {
    private val device = DeviceDoubles()
    private val copied get() = device.copied
    private val sessionsAsked get() = device.sessionsAsked
    private val urlsAsked get() = device.urlsAsked
    private val opened get() = device.opened
    private val browsed get() = device.browsed
    private val foreground get() = device.foreground
    private val rpcs get() = device.rpcs

    private suspend fun call(method: String, vararg params: Pair<String, Any?>): DeviceAnswer = device.call(method, *params)

    // --- clipboard.copy ---

    @Test
    fun copyPutsTheTextInTheClipboard() = runTest {
        assertEquals(result("copied" to true), call("clipboard.copy", "session_id" to SESSION, "text" to "npm test"))
        assertEquals(listOf("npm test"), copied)
    }

    @Test
    fun copyWorksInTheBackgroundToo() = runTest {
        foreground.value = false
        assertEquals(result("copied" to true), call("clipboard.copy", "text" to "x"))
        assertEquals(listOf("x"), copied)
    }

    @Test
    fun copyWithoutTextIsTheIphonesError() = runTest {
        assertEquals(invalid("missing text"), call("clipboard.copy", "session_id" to SESSION))
        assertEquals(invalid("missing text"), call("clipboard.copy", "text" to ""))
        assertTrue(copied.isEmpty())
    }

    // --- notification.show: gone, the engine's alerts are the only notifications ---

    @Test
    fun notificationShowIsNoLongerServed() = runTest {
        assertEquals(DeviceAnswer.Unknown, call("notification.show", "title" to "Tests"))
    }

    // --- voice.end ---

    @Test
    fun voiceEndTurnsVoiceOffInThatSessionAndSaysWhetherItWasOn() = runTest {
        assertEquals(result("ended" to true), call("voice.end", "session_id" to SESSION))
        device.voiceOn = false
        assertEquals(result("ended" to false), call("voice.end", "session_id" to SESSION))
        assertEquals(listOf(SessionRef(ENGINE, SESSION), SessionRef(ENGINE, SESSION)), device.voiceEnded)
    }

    @Test
    fun voiceEndWithoutASessionClosesNothing() = runTest {
        assertEquals(invalid("missing session_id"), call("voice.end"))
        assertEquals(invalid("missing session_id"), call("voice.end", "session_id" to "not-a-uuid"))
        assertTrue(device.voiceEnded.isEmpty())
    }

    // --- app.select_session ---

    @Test
    fun selectSessionOpensItsChatInTheForeground() = runTest {
        assertEquals(result("selected" to true), call("app.select_session", "session_id" to SESSION, "target_session_id" to OTHER))
        assertEquals(listOf<AppLink>(AppLink.Session(ENGINE, OTHER)), opened)
        assertTrue(sessionsAsked.isEmpty())
    }

    @Test
    fun selectSessionInTheBackgroundIsANotification() = runTest {
        foreground.value = false
        assertEquals(result("selected" to true), call("app.select_session", "target_session_id" to OTHER))
        assertEquals(listOf(AppLink.Session(ENGINE, OTHER) to "api"), sessionsAsked)
        assertTrue(opened.isEmpty())
    }

    @Test
    fun selectSessionOfASessionNotKnownYetStillAsks() = runTest {
        foreground.value = false
        call("app.select_session", "target_session_id" to SESSION)
        assertEquals(listOf(AppLink.Session(ENGINE, SESSION) to null), sessionsAsked)
    }

    @Test
    fun selectSessionWithoutAValidTargetIsTheIphonesError() = runTest {
        val error = invalid("missing or invalid target_session_id")
        assertEquals(error, call("app.select_session", "session_id" to SESSION))
        assertEquals(error, call("app.select_session", "target_session_id" to "not-a-uuid"))
        assertTrue(opened.isEmpty())
    }

    // --- browser.open_url ---

    @Test
    fun openUrlOfLocalhostOpensTheSessionsPreviewAsItIs() = runTest {
        assertEquals(result(), call("browser.open_url", "session_id" to SESSION, "url" to "http://localhost:5173/app?x=1"))
        val ref = SessionRef(ENGINE, SESSION)
        assertEquals(listOf<AppLink>(AppLink.Web(ENGINE, SESSION)), opened)
        assertEquals("http://localhost:5173/app?x=1", device.webPages.page(ref)?.url)
        // The session's page, as one the user opens: published.
        assertEquals(listOf(ref to WebView("http://localhost:5173/app?x=1")), device.published)
        assertTrue("never the system browser, which would load this phone's localhost", browsed.isEmpty())
    }

    @Test
    fun openUrlOfLocalhostWithoutASessionOpensTheEnginesOwnPreviewUnpublished() = runTest {
        for (url in listOf("http://127.0.0.1:3000/", "http://[::1]:3000/", "http://app.localhost:3000/")) {
            assertEquals(url, result(), call("browser.open_url", "url" to url))
            assertEquals(url, device.webPages.page(WebPages.enginePage(ENGINE))?.url)
        }
        // A wildcard host, which Chromium refuses, is the engine's localhost.
        call("browser.open_url", "url" to "http://0.0.0.0:3000/x")
        assertEquals("http://localhost:3000/x", device.webPages.page(WebPages.enginePage(ENGINE))?.url)
        assertEquals(List(4) { AppLink.Web(ENGINE, WebPages.ENGINE_PAGE) }, opened)
        assertTrue(device.published.isEmpty())
        assertTrue(browsed.isEmpty())
    }

    @Test
    fun openUrlOfLocalhostOnAnEngineWithoutTheTunnelSaysToUpdateIt() = runTest {
        device.tunnel = false
        assertEquals(unavailable(DeviceRpcs.UPDATE_ENGINE), call("browser.open_url", "session_id" to SESSION, "url" to "http://localhost:5173/"))
        // The preview opens all the same, and says to update the engine there.
        assertEquals(listOf<AppLink>(AppLink.Web(ENGINE, SESSION)), opened)
        assertTrue(browsed.isEmpty())
        assertEquals(result(), call("browser.open_url", "url" to "https://koecode.ai/docs"))
        assertEquals(listOf("https://koecode.ai/docs"), browsed)
    }

    @Test
    fun openUrlKeepsOtherHostsInTheBrowser() = runTest {
        for (url in listOf("https://koecode.ai/docs", "http://192.168.1.20:5173/", "http://localhost.example.com/", "http://127.0.0.1.nip.io/")) {
            assertEquals(url, result(), call("browser.open_url", "session_id" to SESSION, "url" to url))
        }
        assertEquals(listOf("https://koecode.ai/docs", "http://192.168.1.20:5173/", "http://localhost.example.com/", "http://127.0.0.1.nip.io/"), browsed)
        assertTrue(opened.isEmpty())
    }

    @Test
    fun openUrlInTheBackgroundIsANotification() = runTest {
        foreground.value = false
        assertEquals(result(), call("browser.open_url", "url" to "https://koecode.ai/docs"))
        assertEquals(listOf("https://koecode.ai/docs"), urlsAsked)
        assertTrue(browsed.isEmpty())
    }

    @Test
    fun openUrlOfLocalhostInTheBackgroundIsANotificationOfThePreview() = runTest {
        foreground.value = false
        assertEquals(result(), call("browser.open_url", "session_id" to SESSION, "url" to "http://127.0.0.1:3000"))
        // The page is kept, and the notification opens it in the preview, not in the browser.
        assertEquals("http://127.0.0.1:3000", device.webPages.page(SessionRef(ENGINE, SESSION))?.url)
        assertEquals(listOf(AppLink.Web(ENGINE, SESSION) to "127.0.0.1"), device.pagesOpened)
        assertTrue(urlsAsked.isEmpty())
        assertTrue(opened.isEmpty())
        assertTrue(browsed.isEmpty())
    }

    @Test
    fun openUrlWithNothingToOpenItIsUnavailable() = runTest {
        device.browserCanOpen = false
        assertEquals(unavailable("no app can open url"), call("browser.open_url", "url" to "https://koecode.ai"))
    }

    @Test
    fun openUrlRefusesWhatIsNotHttp() = runTest {
        val error = invalid("invalid or missing url")
        for (url in listOf("mailto:a@b.c", "tel:+34600000000", "koecode://pair?code=1", "market://details?id=x", "javascript:alert(1)")) {
            assertEquals(url, error, call("browser.open_url", "url" to url))
        }
        foreground.value = false
        assertEquals(error, call("browser.open_url", "url" to "tel:+34600000000"))
        assertTrue(browsed.isEmpty())
        assertTrue(urlsAsked.isEmpty())
    }

    @Test
    fun openUrlWithoutAUrlIsTheIphonesError() = runTest {
        val error = invalid("invalid or missing url")
        assertEquals(error, call("browser.open_url", "session_id" to SESSION))
        assertEquals(error, call("browser.open_url", "url" to "/no-scheme"))
        assertTrue(browsed.isEmpty())
    }

    // --- editor.open_file and editor.state: the session's Files ---

    @Test
    fun openFileOpensItInTheSessionsFiles() = runTest {
        val file = "$FOLDER/src/app.ts"
        assertEquals(result("resolved_path" to file), call("editor.open_file", "session_id" to SESSION, "path" to file, "line" to 3))
        assertEquals(result("resolved_path" to "$FOLDER/README.md"), call("editor.open_file", "session_id" to SESSION, "path" to "README.md"))
        assertEquals(
            listOf<AppLink>(AppLink.Files(ENGINE, SESSION, file), AppLink.Files(ENGINE, SESSION, "$FOLDER/README.md")),
            opened,
        )
    }

    @Test
    fun openFileOutsideTheSessionsFolderOpensItByTheEnginesPath() = runTest {
        val file = "/home/dev/private/notes.md"
        assertEquals(result("resolved_path" to file), call("editor.open_file", "session_id" to SESSION, "path" to file))
        assertEquals(listOf<AppLink>(AppLink.Files(ENGINE, SESSION, file)), opened)
    }

    @Test
    fun openFileWithoutWhatItNeedsOpensNothing() = runTest {
        assertEquals(
            unavailable("the session's folder is not known on this device yet"),
            call("editor.open_file", "session_id" to OTHER, "path" to "$FOLDER/a.kt"),
        )
        assertEquals(invalid("missing path"), call("editor.open_file", "session_id" to SESSION))
        assertEquals(invalid("missing session_id"), call("editor.open_file", "path" to "$FOLDER/a.kt"))
        assertTrue(opened.isEmpty())
    }

    @Test
    fun openFileInTheBackgroundOpensNothing() = runTest {
        foreground.value = false
        assertEquals(
            unavailable("the app is in the background on this device: it cannot show the file"),
            call("editor.open_file", "session_id" to SESSION, "path" to "$FOLDER/a.kt"),
        )
        assertTrue(opened.isEmpty())
    }

    @Test
    fun openFileJoinsAWindowsEnginesFolderItsOwnWay() = runTest {
        device.folders[SessionRef(ENGINE, SESSION)] = "C:\\proyectos\\api"
        assertEquals(result("resolved_path" to "C:\\proyectos\\api\\src\\main.rs"),
            call("editor.open_file", "session_id" to SESSION, "path" to "src/main.rs"))
        assertEquals(result("resolved_path" to "c:\\Proyectos\\api\\b.rs"),
            call("editor.open_file", "session_id" to SESSION, "path" to "c:\\Proyectos\\api\\b.rs"))
        assertEquals("notas.md", nameOf("D:\\privado\\notas.md"))
    }

    @Test
    fun editorStateIsTheFileTheSessionsViewerShows() = runTest {
        assertEquals(result("open" to false), call("editor.state", "session_id" to SESSION))
        val readme = device.shownFiles.show(SessionRef(ENGINE, SESSION), "$FOLDER/README.md")
        val app = device.shownFiles.show(SessionRef(ENGINE, SESSION), "$FOLDER/src/app.ts")
        assertEquals(result("open" to true, "path" to "$FOLDER/src/app.ts", "relative_path" to "src/app.ts"),
            call("editor.state", "session_id" to SESSION))
        app.close()
        assertEquals(result("open" to true, "path" to "$FOLDER/README.md", "relative_path" to "README.md"),
            call("editor.state", "session_id" to SESSION))
        assertEquals(result("open" to false), call("editor.state", "session_id" to OTHER))
        readme.close()
        assertEquals(result("open" to false), call("editor.state", "session_id" to SESSION))
    }

    // --- the rest ---

    @Test
    fun methodsNotServedAreUnknown() = runTest {
        assertEquals(DeviceAnswer.Unknown, call("device.whatever"))
    }

    @Test
    fun noParamsAtAllIsAMissingParam() = runTest {
        assertEquals(invalid("missing text"), rpcs.answer(ENGINE, "clipboard.copy", null))
    }

    private companion object {
        const val ENGINE = DeviceDoubles.ENGINE
        const val SESSION = DeviceDoubles.SESSION
        const val OTHER = DeviceDoubles.OTHER
        const val FOLDER = DeviceDoubles.FOLDER
    }
}
