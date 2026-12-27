// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.koewire.WebView
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import java.net.URI
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update

/** The page a session's web view shows, or will show when it opens. */
data class WebPage(
    /**
     * The address as given: the agent's ([previewUrl]: only a wildcard host becomes `localhost`), the user's, or
     * the session's `web_view`'s. What is published, and what the session's `web_view` is compared with.
     */
    val url: String,
    /** The title the engine sent with `webview.open` or in the session's `web_view`, if any. */
    val title: String? = null,
    /** `fullscreen` or `split` when the engine asked for one (the iPhone's; the phone shows it full screen). */
    val presentation: String? = null,
    /** The page's own title, as the screen last saw it. */
    val pageTitle: String? = null,
    /** Where the view is now: it moves by the page's links and redirects. [url] until the screen says. */
    val shownUrl: String = url,
    /**
     * The session no longer has this page (its `web_view` was cleared, or the user closed it): it stays only while
     * its screen shows it, and the session offers no «Web» for it.
     */
    val closed: Boolean = false,
) {
    /** The host of [shownUrl], null when it has none. */
    val host: String? get() = runCatching { URI(shownUrl).host }.getOrNull()?.takeIf { it.isNotEmpty() }

    /** What to call the page: the engine's title, else the page's, else its host; null when none (the screen says «Web»). */
    val shownTitle: String?
        get() = title?.takeIf { it.isNotBlank() } ?: pageTitle?.takeIf { it.isNotBlank() } ?: host
}

/**
 * The live web view of a session, as its screen registers it with [WebPages.attach]. Called on the
 * main thread only.
 */
interface WebPageController {
    fun load(url: String)

    fun canGoBack(): Boolean

    fun canGoForward(): Boolean

    fun goBack()

    fun goForward()

    fun reload()

    /** What the view shows, as a PNG; null when it cannot be drawn yet (no size). Called on the main thread. */
    suspend fun capture(): ByteArray?
}

/**
 * Sets a session's page on its engine with `session.set_web_view`: [webView], or none when null. Called on the main
 * thread; nobody waits for the answer, which comes back to every client as the session's `web_view`.
 */
fun interface WebViewPublisher {
    fun publish(ref: SessionRef, webView: WebView?)

    companion object {
        /** Publishes nothing (the tests that do not look at it). */
        val NONE = WebViewPublisher { _, _ -> }
    }
}

/** The sessions the state holds, as [WebPages.follow] reads them. */
data class SessionWebViews(
    /** The `web_view` of each session (null: none). */
    val views: Map<SessionRef, WebView?>,
    /** The engines whose sessions are all in [views]: connected, with the list of this connection. */
    val current: Set<String> = emptySet(),
)

/** The `web_view` of every session [state] holds now. */
fun sessionWebViews(state: ClientState): SessionWebViews = SessionWebViews(
    views = buildMap {
        for (engine in state.engines) {
            for (session in engine.state.sessions.values) put(SessionRef(engine.engineId, session.id), session.webView)
        }
    },
    current = state.engines.filter { it.state.sessionsCurrent }.mapTo(HashSet()) { it.engineId },
)

/**
 * The web views of the sessions: one object in the app's graph, alive
 * as long as the app, not part of the engines' state. For each session that has a page:
 * - its [WebPage], in [pages] (what the screen reads); [offered] are the sessions whose chat offers «Web»;
 * - its console ([console]), fed by the page's script while the screen shows it, so `webview.console_logs`
 *   reads it even when the screen is gone;
 * - its live view, while the screen is composed ([attach]/[detach]): what `navigate`, `screenshot`
 *   and the history moves need.
 *
 * The page of a session is the same on every client: the engine keeps it in `Session.web_view` (as the desktop's
 * `WebPages`). What this device opens (an agent's `webview.open` or `navigate`, a link the user opens) is published
 * with [publisher]; what another client publishes arrives in the state ([follow]) and becomes the page without being
 * published again. A `web_view` cleared takes the page with it, at once: the engine clears it before each call that
 * opens a page, and the call that follows brings the page back. While the screen shows the page it only stops being
 * offered ([WebPage.closed]), so the screen stays and loads the next page the call brings.
 *
 * An engine also has a page of its own, outside every session ([enginePage]): a `localhost` link with no session (a
 * process's address, `browser.open_url` without one) opens there, and it is never published.
 *
 * [pages], [follow] and the live views are used on the main thread; the console from any.
 */
class WebPages(
    private val publisher: WebViewPublisher = WebViewPublisher.NONE,
    private val clock: () -> Long = System::currentTimeMillis,
) {
    private val _pages = MutableStateFlow<Map<SessionRef, WebPage>>(emptyMap())

    /** The page of each session that has one, also the [WebPage.closed] ones their screen still shows. */
    val pages: StateFlow<Map<SessionRef, WebPage>> = _pages.asStateFlow()

    /** The sessions whose page is theirs ([WebPage.closed] is not): the ones whose chat offers «Web». */
    val offered: Flow<Set<SessionRef>> =
        pages.map { pages -> pages.filterValues { !it.closed }.keys }.distinctUntilChanged()

    private val consoles = ConcurrentHashMap<SessionRef, WebConsole>()

    private val views = HashMap<SessionRef, WebPageController>()

    /** The `web_view` of each session as [follow] last saw it. */
    private val seen = HashMap<SessionRef, WebView>()

    /** The sessions [follow] has seen and that were not deleted since. */
    private val known = HashSet<SessionRef>()

    fun page(ref: SessionRef): WebPage? = _pages.value[ref]

    /** The session's live view, while its screen is composed. */
    fun view(ref: SessionRef): WebPageController? = views[ref]

    /** `webview.open`: [url] is now the session's page, with the engine's [title]; a live view loads it. Published. */
    fun open(ref: SessionRef, url: String, title: String?, presentation: String?) {
        place(ref, WebPage(url = url, title = title, presentation = presentation))
        publish(ref)
    }

    /**
     * `webview.navigate` to [url]: the live view loads it (true), or, without one, it is the page the
     * screen opens next (false), keeping the engine's title. Published.
     */
    fun navigate(ref: SessionRef, url: String): Boolean {
        val before = page(ref)
        val loaded = place(ref, WebPage(url = url, title = before?.title, presentation = before?.presentation))
        publish(ref)
        return loaded
    }

    /** The user opened [url] in the session (a link of its chat or terminal): as [open], with no title. Published. */
    fun openByUser(ref: SessionRef, url: String) {
        place(ref, WebPage(url = url, presentation = page(ref)?.presentation))
        publish(ref)
    }

    /**
     * The agent moved the page through its history (`webview.navigate` back, forward or reload): the engine cleared
     * the session's page before the call, so the page there is is the session's again, and published.
     */
    fun republish(ref: SessionRef) {
        _pages.update { pages ->
            val page = pages[ref] ?: return@update pages
            pages + (ref to page.copy(closed = false))
        }
        publish(ref)
    }

    /** The user closed the session's page: it goes here and, if it was still the session's, on the engine. */
    fun close(ref: SessionRef) {
        val page = page(ref) ?: return
        release(ref)
        if (!page.closed && isSession(ref)) publisher.publish(ref, null)
    }

    /** The screen shows [url] now, titled [pageTitle] by the page (the user moved, or it redirected). */
    fun shown(ref: SessionRef, url: String, pageTitle: String?) {
        _pages.update { pages ->
            val page = pages[ref] ?: return@update pages
            pages + (ref to page.copy(shownUrl = url, pageTitle = pageTitle))
        }
    }

    /** The screen of [ref] is composed: [view] is its web view. */
    fun attach(ref: SessionRef, view: WebPageController) {
        views[ref] = view
    }

    /**
     * The screen of [ref] is gone, and a [WebPage.closed] page with it. Only if [view] is still the registered one:
     * a new screen of the same session may attach before the old one detaches (the iPhone's
     * `WebViewRegistry.unregister`).
     */
    fun detach(ref: SessionRef, view: WebPageController) {
        if (views[ref] !== view) return
        views.remove(ref)
        if (page(ref)?.closed != true) return
        _pages.update { it - ref }
        // Its session was deleted while the screen showed it.
        if (ref !in known) consoles.remove(ref)
    }

    /**
     * The sessions' `web_view`s now ([sessionWebViews]). A new one that is not the session's page already becomes
     * it, never published again (a live view loads it). One cleared takes the page with it when the page is that
     * one, not a newer one of this device. A session deleted takes its page and its console; one the state does not
     * hold because its engine dropped, or that it has never held (just made), keeps them.
     */
    fun follow(sessions: SessionWebViews) {
        for ((ref, now) in sessions.views) {
            val before = seen[ref]
            if (now == before) continue
            if (now == null) seen.remove(ref) else seen[ref] = now
            val page = page(ref)
            if (now != null) {
                val url = previewUrl(now.url)
                if (page?.url == url) {
                    // This device's own page coming back, or the same page again: it is the session's.
                    _pages.update { pages -> pages + (ref to page.copy(title = now.title ?: page.title, closed = false)) }
                } else {
                    place(ref, WebPage(url = url, title = now.title, presentation = now.presentation))
                }
            } else if (page != null && before != null && page.url == previewUrl(before.url)) {
                release(ref)
            }
        }
        known += sessions.views.keys
        known.filter { it.engineId in sessions.current && it !in sessions.views }.forEach(::forget)
    }

    /** The session was deleted: nothing of it stays, but the page its screen shows, until it leaves ([detach]). */
    private fun forget(ref: SessionRef) {
        known -= ref
        seen -= ref
        release(ref)
        if (page(ref) == null) consoles.remove(ref)
    }

    /** Only the pages and consoles of [engineIds] stay: an engine unpaired leaves nothing behind. */
    fun keepEngines(engineIds: Set<String>) {
        _pages.update { pages -> pages.filterKeys { it.engineId in engineIds } }
        consoles.keys.removeAll { it.engineId !in engineIds }
        seen.keys.removeAll { it.engineId !in engineIds }
        known.removeAll { it.engineId !in engineIds }
    }

    /** The console of [ref] (empty until its page writes). */
    fun console(ref: SessionRef): WebConsole = consoles[ref] ?: WebConsole()

    /** The page of [ref] wrote [message] at [level] (from its script, on any thread); nothing once the page is gone. */
    fun log(ref: SessionRef, level: String, message: String) {
        // A page always goes before its console, so a late message cannot bring the console back.
        val console = consoles.compute(ref) { _, console -> console ?: if (page(ref) != null) WebConsole() else null }
        console?.add(ConsoleEntry(level = level, message = message, timestamp = clock()))
    }

    /** [page] is now the session's; a live view loads it (true), else its screen opens on it (false). */
    private fun place(ref: SessionRef, page: WebPage): Boolean {
        _pages.update { it + (ref to page) }
        val view = views[ref] ?: return false
        view.load(page.url)
        return true
    }

    /** The session's page is no longer its own: gone, or only closed while its screen shows it. */
    private fun release(ref: SessionRef) {
        _pages.update { pages ->
            val page = pages[ref] ?: return@update pages
            if (views[ref] != null) pages + (ref to page.copy(closed = true)) else pages - ref
        }
    }

    /** `session.set_web_view` with the session's page, as given; an engine's own page has no session to publish to. */
    private fun publish(ref: SessionRef) {
        if (!isSession(ref)) return
        val page = page(ref) ?: return
        publisher.publish(ref, WebView(url = page.url, title = page.title, presentation = page.presentation))
    }

    companion object {
        /** The id of an engine's own page in place of a session's: never a session's, which are UUIDs. */
        const val ENGINE_PAGE = "engine"

        /** Engine [engineId]'s own page, outside its sessions: what a `localhost` link with no session opens. */
        fun enginePage(engineId: String): SessionRef = SessionRef(engineId, ENGINE_PAGE)

        /** Whether [ref] is a session's page, not an engine's own ([enginePage]). */
        fun isSession(ref: SessionRef): Boolean = ref.sessionId != ENGINE_PAGE
    }
}
