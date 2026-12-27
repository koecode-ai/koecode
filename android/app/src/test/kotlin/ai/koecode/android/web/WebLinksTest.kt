// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.navigation.AppLink
import ai.koecode.koewire.WebView
import ai.koecode.state.SessionRef
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Where an engine's links go: a loopback one to the app's preview, anything else to the system browser. */
class WebLinksTest {
    private val session = SessionRef(ENGINE, "6f9619ff-8b86-d011-b42d-00c04fc964ff")
    private val enginePage = WebPages.enginePage(ENGINE)

    private val published = mutableListOf<Pair<SessionRef, WebView?>>()
    private val screens = mutableListOf<AppLink>()
    private val browsed = mutableListOf<String>()
    private var browserCanOpen = true
    private val pages = WebPages(publisher = { ref, webView -> published += ref to webView })
    private val links = WebLinks(pages, screens = { screens += it }, browser = { url -> browsed += url; browserCanOpen })

    @Test
    fun `a loopback http URL goes to the session's preview, as it is`() {
        for (url in listOf(
            "http://localhost:5173/app?x=1#top",
            "https://localhost:8443/",
            "http://LOCALHOST:3000",
            "http://app.localhost:5173/",
            "http://127.0.0.1:3000/",
            "http://127.4.5.6:3000/",
            "http://[::1]:5173/",
            "http://[::ffff:127.0.0.1]:3000/",
            "http://127.1:3000/",
            "http://localhost.:3000/",
        )) {
            assertEquals(url, LinkDestination.Preview(session, url), linkDestination(url, ENGINE, session))
        }
    }

    @Test
    fun `a wildcard host, which Chromium refuses, is the engine's localhost`() {
        assertEquals(LinkDestination.Preview(session, "http://localhost:5173/a?b=1"), linkDestination("http://0.0.0.0:5173/a?b=1", ENGINE, session))
        assertEquals(LinkDestination.Preview(session, "http://localhost:8080/"), linkDestination("http://[::]:8080/", ENGINE, session))
    }

    @Test
    fun `without a session, the engine's own preview`() {
        assertEquals(LinkDestination.Preview(enginePage, "http://localhost:3000/"), linkDestination("http://localhost:3000/", ENGINE, null))
        assertEquals(AppLink.Web(ENGINE, WebPages.ENGINE_PAGE), LinkDestination.Preview(enginePage, "http://localhost:3000/").link)
        assertFalse(WebPages.isSession(enginePage))
        assertTrue(WebPages.isSession(session))
    }

    @Test
    fun `anything else goes to the browser as it is, decided on the literal host`() {
        for (url in listOf(
            "https://koecode.ai/docs",
            "http://192.168.1.20:5173/",
            "http://localhost.example.com/",
            "http://127.0.0.1.nip.io:3000/",
            "http://[::ffff:192.168.1.20]:3000/",
            "http://example.com/localhost",
            "mailto:a@b.c",
            "ws://localhost:5173/",
            "localhost:5173",
        )) {
            assertEquals(url, LinkDestination.Browser(url), linkDestination(url, ENGINE, session))
        }
    }

    @Test
    fun `a session's preview opens its screen and is published as the user's`() {
        assertTrue(links.open("http://127.0.0.1:5173/", ENGINE, session))
        assertEquals(listOf<AppLink>(AppLink.Web(ENGINE, session.sessionId)), screens)
        assertEquals("http://127.0.0.1:5173/", pages.page(session)?.url)
        assertEquals(listOf(session to WebView("http://127.0.0.1:5173/")), published)
        assertTrue(browsed.isEmpty())
    }

    @Test
    fun `the engine's own preview is never published, when opened or closed`() {
        assertTrue(links.open("http://localhost:3000/", ENGINE, null))
        assertEquals(listOf<AppLink>(AppLink.Web(ENGINE, WebPages.ENGINE_PAGE)), screens)
        assertEquals("http://localhost:3000/", pages.page(enginePage)?.url)
        pages.close(enginePage)
        assertNull(pages.page(enginePage))
        assertTrue(published.isEmpty())
    }

    @Test
    fun `a browser link opens in the browser, false when nothing can open it`() {
        assertTrue(links.open("https://koecode.ai/docs", ENGINE, session))
        browserCanOpen = false
        assertFalse(links.open("https://koecode.ai/x", ENGINE, session))
        assertEquals(listOf("https://koecode.ai/docs", "https://koecode.ai/x"), browsed)
        assertTrue(screens.isEmpty())
        assertTrue(published.isEmpty())
    }

    @Test
    fun `placed in the background, the preview's page is kept and its screen's link given`() {
        val link = links.place(LinkDestination.Preview(session, "http://localhost:5173/"))
        assertEquals(AppLink.Web(ENGINE, session.sessionId), link)
        assertEquals("http://localhost:5173/", pages.page(session)?.url)
        assertTrue(screens.isEmpty())
    }

    private companion object {
        const val ENGINE = "engine-1"
    }
}
