// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.TestFixtures
import ai.koecode.koewire.WebView
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** The pages of the sessions, their live views and their consoles. */
class WebPagesTest {
    private var now = 0L
    private val published = mutableListOf<Pair<SessionRef, WebView?>>()
    private val pages = WebPages(publisher = { ref, webView -> published += ref to webView }, clock = { now })
    private val ref = SessionRef("engine-1", "s1")
    private val other = SessionRef("engine-1", "s2")

    /** The state holds these sessions; [current]: with their engine connected, so they are all it has. */
    private fun follow(views: Map<SessionRef, WebView?>, current: Boolean = false) =
        pages.follow(SessionWebViews(views, if (current) setOf("engine-1") else emptySet()))

    // --- pages ---

    @Test
    fun anEngineNoLongerPairedLeavesNoPageNorConsole() {
        val gone = SessionRef("engine-2", "s1")
        pages.open(ref, "https://a.dev/", null, null)
        pages.open(gone, "https://b.dev/", null, null)
        pages.log(gone, "log", "secret")
        pages.keepEngines(setOf("engine-1"))
        assertEquals(setOf(ref), pages.pages.value.keys)
        assertTrue(pages.console(gone).read().isEmpty())
    }

    @Test
    fun openKeepsThePageOfTheSession() {
        pages.open(ref, "http://192.168.1.20:5173/", "Vite", "split")
        assertEquals(mapOf(ref to WebPage("http://192.168.1.20:5173/", "Vite", "split")), pages.pages.value)
        assertNull(pages.page(other))
    }

    @Test
    fun openAgainReplacesThePage() {
        pages.open(ref, "http://a/", "A", null)
        pages.shown(ref, "http://a/next", "Next")
        pages.open(ref, "http://b/", null, null)
        assertEquals(WebPage("http://b/"), pages.page(ref))
    }

    @Test
    fun openLoadsInTheLiveView() {
        val view = FakeWebView()
        pages.attach(ref, view)
        pages.open(ref, "http://a/", null, null)
        assertEquals("http://a/", view.current)
    }

    @Test
    fun navigateWithoutAViewChangesThePageKeepingTheEnginesTitle() {
        pages.open(ref, "http://a/", "Docs", null)
        pages.shown(ref, "http://a/", "A page")
        assertEquals(false, pages.navigate(ref, "http://a/b"))
        assertEquals(WebPage("http://a/b", title = "Docs"), pages.page(ref))
    }

    @Test
    fun navigateWithoutAPageMakesOne() {
        assertEquals(false, pages.navigate(ref, "http://a/"))
        assertEquals(WebPage("http://a/"), pages.page(ref))
    }

    @Test
    fun navigateWithAViewLoadsInIt() {
        val view = FakeWebView()
        pages.open(ref, "http://a/", null, null)
        pages.attach(ref, view)
        assertEquals(true, pages.navigate(ref, "http://a/b"))
        assertEquals("http://a/b", view.current)
        assertEquals("http://a/b", pages.page(ref)?.url)
    }

    @Test
    fun theScreenTellsWhatItShows() {
        pages.open(ref, "http://a/", "Docs", null)
        pages.shown(ref, "http://a.dev/login", "Login")
        // The address as given stays: it is the session's, what is published.
        assertEquals(WebPage("http://a/", title = "Docs", pageTitle = "Login", shownUrl = "http://a.dev/login"), pages.page(ref))
        assertEquals("a.dev", pages.page(ref)?.host)
        // A session without a page is not given one by its screen.
        pages.shown(other, "http://x/", "X")
        assertNull(pages.page(other))
    }

    @Test
    fun theTitleIsTheEnginesThenThePagesThenTheHost() {
        assertEquals("Docs", WebPage("http://a.local:3000/x", title = "Docs", pageTitle = "Page").shownTitle)
        assertEquals("Page", WebPage("http://a.local:3000/x", title = " ", pageTitle = "Page").shownTitle)
        assertEquals("a.local", WebPage("http://a.local:3000/x").shownTitle)
        assertNull(WebPage("about:blank").shownTitle)
        assertNull(WebPage("not a url").shownTitle)
    }

    @Test
    fun aPageOnTheEnginesLoopbackKeepsItsAddressAndIsTitledByIt() {
        val page = WebPage("http://localhost:5173/app?x=1")
        assertEquals("http://localhost:5173/app?x=1", page.url)
        assertEquals("localhost", page.shownTitle)
        assertEquals("[::1]", WebPage("http://[::1]:3000/").shownTitle)
        assertEquals("127.0.0.1", WebPage("http://127.0.0.1:3000/").shownTitle)
    }

    // --- the session's page ---

    @Test
    fun whatThisDeviceOpensIsPublishedAsGiven() {
        pages.open(ref, "http://localhost:5173/", "Vite", "split")
        pages.shown(ref, "http://localhost:5173/login", "Login")
        pages.navigate(ref, "http://localhost:5173/b")
        pages.openByUser(other, "http://127.0.0.1:3000/")
        assertEquals(
            listOf(
                ref to WebView("http://localhost:5173/", "Vite", "split"),
                ref to WebView("http://localhost:5173/b", "Vite", "split"),
                other to WebView("http://127.0.0.1:3000/"),
            ),
            published,
        )
    }

    @Test
    fun theUserOpeningAPageKeepsThePresentationButNotTheEnginesTitle() {
        val view = FakeWebView()
        pages.open(ref, "http://a/", "Docs", "split")
        pages.attach(ref, view)
        pages.openByUser(ref, "http://localhost:3000/")
        assertEquals(WebPage("http://localhost:3000/", presentation = "split"), pages.page(ref))
        assertEquals("http://localhost:3000/", view.current)
    }

    @Test
    fun aPageAnotherClientPublishedIsOfferedAndLoadedWithoutPublishingIt() {
        follow(mapOf(ref to WebView("http://localhost:5173/", "Vite", "split"), other to null))
        assertEquals(WebPage("http://localhost:5173/", "Vite", "split"), pages.page(ref))
        assertEquals(setOf(ref), offered())
        assertNull(pages.page(other))
        // Its screen opens on it; while it shows, another page the session gets loads in it.
        val view = FakeWebView()
        pages.attach(ref, view)
        follow(mapOf(ref to WebView("http://localhost:5173/next")))
        assertEquals("http://localhost:5173/next", view.current)
        assertTrue(published.isEmpty())
    }

    @Test
    fun aWildcardPageOfTheSessionIsTheOneThisDeviceOpenedForIt() {
        follow(mapOf(ref to WebView("http://0.0.0.0:5173/")))
        assertEquals("http://localhost:5173/", pages.page(ref)?.url)
        follow(mapOf(ref to null))
        assertNull(pages.page(ref))
    }

    @Test
    fun thisDevicesOwnPageComingBackChangesNothing() {
        val view = FakeWebView()
        pages.attach(ref, view)
        pages.open(ref, "http://localhost:5173/", "Vite", null)
        pages.shown(ref, "http://localhost:5173/login", "Login")
        follow(mapOf(ref to WebView("http://localhost:5173/", "Vite")))
        assertEquals(listOf("http://localhost:5173/"), view.history)
        assertEquals("http://localhost:5173/login", pages.page(ref)?.shownUrl)
        assertEquals(1, published.size)
    }

    @Test
    fun aClearedPageGoesAtOnceWithoutItsScreen() {
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        follow(mapOf(ref to null))
        assertNull(pages.page(ref))
        assertEquals(emptySet<SessionRef>(), offered())
        assertTrue(published.isEmpty())
    }

    @Test
    fun aClearedPageOnScreenStaysThereUntilItLeavesButIsNoLongerOffered() {
        val view = FakeWebView()
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        pages.attach(ref, view)
        // Another client closed it.
        follow(mapOf(ref to null))
        assertEquals(true, pages.page(ref)?.closed)
        assertEquals(emptySet<SessionRef>(), offered())
        pages.detach(ref, view)
        assertNull(pages.page(ref))
    }

    @Test
    fun theEnginesClearBeforeAnOpenKeepsTheScreenWhichLoadsTheNewPage() {
        val view = FakeWebView()
        pages.open(ref, "http://localhost:5173/", null, null)
        pages.attach(ref, view)
        view.load("http://localhost:5173/")
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        // open_webview: the engine clears the page, then calls this device. No timer in between.
        follow(mapOf(ref to null))
        pages.open(ref, "http://localhost:3000/", null, null)
        assertSame(view, pages.view(ref))
        assertEquals("http://localhost:3000/", view.current)
        assertEquals(WebPage("http://localhost:3000/"), pages.page(ref))
        assertEquals(setOf(ref), offered())
        // Its echo changes nothing.
        follow(mapOf(ref to WebView("http://localhost:3000/")))
        assertEquals(listOf("http://localhost:5173/", "http://localhost:3000/"), view.history)
    }

    @Test
    fun theClearOfAnOlderPageLeavesANewerOneOfThisDevice() {
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        pages.openByUser(ref, "http://localhost:3000/")
        follow(mapOf(ref to null))
        assertEquals("http://localhost:3000/", pages.page(ref)?.url)
        assertEquals(setOf(ref), offered())
    }

    @Test
    fun aSessionTheStateNoLongerHoldsKeepsItsPage() {
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        // Its engine dropped: its sessions are not in the state.
        follow(emptyMap())
        assertEquals("http://localhost:5173/", pages.page(ref)?.url)
    }

    @Test
    fun aSessionDeletedLeavesNoPageNorConsole() {
        follow(mapOf(ref to WebView("http://localhost:5173/"), other to null), current = true)
        // Opened here, not in the state yet; and an engine's own page, which no session has.
        val fresh = SessionRef("engine-1", "s3")
        val own = WebPages.enginePage("engine-1")
        listOf(other, fresh, own).forEach { pages.open(it, "http://localhost:3000/", null, null) }
        listOf(ref, fresh, own).forEach { pages.log(it, "log", "x") }

        follow(emptyMap(), current = true)
        assertEquals(setOf(fresh, own), pages.pages.value.keys)
        // Its page's last words, still on their way.
        pages.log(ref, "log", "late")
        assertTrue(pages.console(ref).read().isEmpty())
        listOf(fresh, own).forEach { assertEquals(1, pages.console(it).read().size) }
    }

    @Test
    fun aSessionDeletedOnScreenLeavesNothingOnceItsScreenGoes() {
        val view = FakeWebView()
        follow(mapOf(ref to WebView("http://localhost:5173/")), current = true)
        pages.attach(ref, view)
        pages.log(ref, "log", "x")
        follow(emptyMap(), current = true)
        assertEquals(true, pages.page(ref)?.closed)
        pages.detach(ref, view)
        assertNull(pages.page(ref))
        assertTrue(pages.console(ref).read().isEmpty())
    }

    @Test
    fun closingPublishesTheAbsenceOfTheSessionsPage() {
        val view = FakeWebView()
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        pages.attach(ref, view)
        pages.close(ref)
        assertEquals(listOf(ref to null), published)
        assertEquals(emptySet<SessionRef>(), offered())
        pages.detach(ref, view)
        assertNull(pages.page(ref))
        // Nothing to close: nothing published.
        pages.close(ref)
        assertEquals(1, published.size)
    }

    @Test
    fun closingAPageTheSessionNoLongerHasPublishesNothing() {
        val view = FakeWebView()
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        pages.attach(ref, view)
        follow(mapOf(ref to null))
        pages.close(ref)
        assertTrue(published.isEmpty())
    }

    @Test
    fun theSessionWebViewsOfTheState() {
        val state = ClientState(
            listOf(
                TestFixtures.engine(
                    "engine-1",
                    sessions = listOf(TestFixtures.session("s1").copy(webView = WebView("http://localhost:5173/")), TestFixtures.session("s2")),
                ),
            ),
        )
        assertEquals(
            SessionWebViews(mapOf(ref to WebView("http://localhost:5173/"), other to null), current = setOf("engine-1")),
            sessionWebViews(state),
        )
    }

    // --- live views ---

    @Test
    fun attachAndDetachTheLiveView() {
        val view = FakeWebView()
        pages.attach(ref, view)
        assertSame(view, pages.view(ref))
        assertNull(pages.view(other))
        pages.detach(ref, view)
        assertNull(pages.view(ref))
    }

    @Test
    fun anOldScreenDetachingLeavesTheNewOne() {
        val old = FakeWebView()
        val new = FakeWebView()
        pages.attach(ref, old)
        pages.attach(ref, new)
        pages.detach(ref, old)
        assertSame(new, pages.view(ref))
    }

    @Test
    fun anEngineNoLongerPairedForgetsWhatItsSessionsHad() {
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        pages.keepEngines(emptySet())
        // Paired again: its session's page is new again.
        follow(mapOf(ref to WebView("http://localhost:5173/")))
        assertEquals("http://localhost:5173/", pages.page(ref)?.url)
    }

    // --- console ---

    @Test
    fun theConsoleIsPerSessionWithTheTimeOfEachEntry() {
        listOf(ref, other).forEach { pages.open(it, "http://a/", null, null) }
        now = 10
        pages.log(ref, "log", "uno")
        now = 20
        pages.log(ref, "error", "dos")
        pages.log(other, "warn", "otra")
        assertEquals(listOf(ConsoleEntry("log", "uno", 10), ConsoleEntry("error", "dos", 20)), pages.console(ref).read())
        assertEquals(listOf(ConsoleEntry("warn", "otra", 20)), pages.console(other).read())
    }

    private fun offered(): Set<SessionRef> = runBlocking { pages.offered.first() }

    @Test
    fun theConsoleOutlivesTheView() {
        val view = FakeWebView()
        pages.open(ref, "http://a/", null, null)
        pages.attach(ref, view)
        pages.log(ref, "log", "x")
        pages.detach(ref, view)
        assertEquals(listOf("x"), pages.console(ref).read().map { it.message })
        assertTrue(pages.console(other).read().isEmpty())
    }
}
