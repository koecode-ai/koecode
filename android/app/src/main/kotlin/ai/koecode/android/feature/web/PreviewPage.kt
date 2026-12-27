// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.web

import ai.koecode.android.R
import ai.koecode.android.web.PageNavigation
import ai.koecode.android.web.PreviewLoad
import ai.koecode.android.web.PreviewProblem
import ai.koecode.android.web.PreviewProblems
import ai.koecode.android.web.PreviewProxies
import ai.koecode.android.web.PreviewRefusal
import ai.koecode.android.web.PreviewRoute
import ai.koecode.android.web.WebConsoleBridge
import ai.koecode.android.web.WebPageController
import ai.koecode.android.web.WebPages
import ai.koecode.android.web.WebPreview
import ai.koecode.android.web.WebViewController
import ai.koecode.connection.tunnel.Loopback
import ai.koecode.state.SessionRef
import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Bitmap
import android.webkit.HttpAuthHandler
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.launch

/** What the screen shows of the page as it loads (the iPhone's `WebViewState`). */
@Stable
internal class PageState {
    var loading by mutableStateOf(false)

    /** 0 to 1. */
    var progress by mutableFloatStateOf(0f)
    var canGoBack by mutableStateOf(false)
    var canGoForward by mutableStateOf(false)

    /** Why the page did not load, as WebView says it, until the next load starts. */
    var loadError by mutableStateOf<String?>(null)

    /** The preview's own page instead of the agent's ([PreviewProblem]), for [problemUrl]. */
    var problem by mutableStateOf<PreviewProblem?>(null)
        private set

    /** The URL [problem] is about. */
    var problemUrl: String? = null
        private set

    fun show(problem: PreviewProblem?, url: String?) {
        this.problem = problem
        problemUrl = url.takeIf { problem != null }
    }
}

/**
 * One preview on screen: the session's [WebView] and what joins it to the engine computer's loopback.
 *
 * - **Proxy.** While the screen is started ([start] to [stop]: on screen, the app in the foreground) it holds a
 *   lease of [WebPreview.proxies]: a proxy of its own and WebView's override to it. A loopback page loads only
 *   once that override is in force ([load] waits); before, after, or without it, every loopback request is
 *   answered here with a `403` and never reaches the device's own loopback.
 * - **Stopped.** What [PageClient.shouldInterceptRequest] never sees (a WebSocket, a service worker) is held
 *   apart too: on [stop] the view pauses, its timers with it, and runs again only once the route is
 *   [PreviewRoute.Ready]; its profile's service workers are refused loopback meanwhile ([WebPreview.profiles]);
 *   and while the page lives ([WebPreview.proxies]' `pageOpened` to [destroy]) WebView's override sends loopback
 *   to a listener that refuses everything instead of the device's own.
 * - **Any page.** The proxy tunnels loopback for whatever the main frame shows while the screen is started, as a
 *   browser on the engine's computer would: a site of the internet reaches its admitted ports too, and a sign-in
 *   that comes back to `localhost` reaches the page's server.
 * - **Credentials.** The proxy's `407` is answered once, for its host and realm ([ai.koecode.android.web.ProxyAuth]);
 *   every other request for credentials is cancelled.
 * - **Profile.** The engine's own WebView profile ([WebPreview.profiles]).
 * - **Problems.** Its own pages ([PreviewProblem]) for an engine older than the tunnel, a port where nothing
 *   listens (reloaded once when the engine lists it) and a WebView without the override.
 *
 * Main thread, except what WebView calls on its own threads ([PageClient.shouldInterceptRequest]).
 */
internal class PreviewPage(
    context: Context,
    private val ref: SessionRef,
    private val webPages: WebPages,
    private val preview: WebPreview,
    val state: PageState,
    private val scope: CoroutineScope,
) : WebPageController {
    private val problems = PreviewProblems()

    /** The lease of the proxy while the screen is started. */
    private val leases = MutableStateFlow<PreviewProxies.PreviewLease?>(null)

    /** A loopback URL to load once the proxy is in force. */
    private var pending: String? = null

    /** Main frames started: a failure's page applies only if no other started meanwhile. */
    private var loads = 0

    private var destroyed = false

    init {
        // Before the view exists: from now until [destroy], loopback never goes direct to this device.
        preview.proxies.pageOpened()
    }

    val webView: WebView = pageView(context)

    private val view = WebViewController(webView)

    /** The route of loopback now: none while the screen is stopped. Any thread. */
    private val route: PreviewRoute get() = leases.value?.state?.value ?: PreviewRoute.Stopped

    override fun load(url: String) {
        pending = null
        loads++
        when (val load = problems.beforeLoad(url, preview.engine.tunnelSupported(ref.engineId), route)) {
            PreviewLoad.Now -> {
                state.show(null, null)
                webView.loadUrl(url)
            }
            PreviewLoad.Later -> pending = url
            is PreviewLoad.Blocked -> {
                state.loading = false
                state.show(load.problem, url)
                if (load.problem == PreviewProblem.UpdateEngine) {
                    webPages.log(ref, "error", "Navigation refused: $url (the engine must be updated to preview localhost)")
                }
            }
        }
    }

    override fun canGoBack(): Boolean = view.canGoBack()

    override fun canGoForward(): Boolean = view.canGoForward()

    override fun goBack() = view.goBack()

    override fun goForward() = view.goForward()

    override fun reload() {
        // Retry through the proxy decision. Only starting a new attempt clears the
        // old problem, so a failure reported before onPageStarted still applies.
        val retry = pending ?: state.problemUrl
        if (retry != null) load(retry) else view.reload()
    }

    override suspend fun capture(): ByteArray? = view.capture()

    /** The screen is on screen with the app in the foreground: a proxy of its own, for the page shown now. */
    fun start() {
        leases.value = preview.proxies.open(ref.engineId) { port, failure -> webView.post { problems.tunnelFailed(port, failure) } }
    }

    /**
     * The screen left or the app went to the background: no proxy, no tunnel, and the page paused, so its scripts
     * do not try loopback again meanwhile. Runs again once the route is ready ([followRoute]).
     */
    fun stop() {
        leases.value?.close()
        leases.value = null
        pause()
    }

    /** The session no longer needs this preview: the view is destroyed, and the page no longer lives. Main thread. */
    fun destroy() {
        if (destroyed) return
        pause()
        destroyed = true
        webView.destroy()
        preview.proxies.pageClosed()
    }

    /**
     * Loads what waits for the proxy as soon as it is in force (or shows why it cannot be), and runs the page
     * paused by [stop] again once it may. Until cancelled.
     */
    @OptIn(ExperimentalCoroutinesApi::class)
    suspend fun followRoute() {
        leases.flatMapLatest { it?.state ?: flowOf(PreviewRoute.Stopped) }.collect { route ->
            if (mayRun(route)) run()
            val url = pending ?: return@collect
            if (route is PreviewRoute.Ready || route == PreviewRoute.Unavailable) load(url)
        }
    }

    /**
     * Whether the page may run on [route]: with the proxy in force; or, with none possible (a WebView without the
     * override, an engine not paired), while the page shown is not loopback, as it could not be one of the
     * engine's ([PageClient.shouldInterceptRequest] refuses them) and its scripts would otherwise never run again.
     */
    private fun mayRun(route: PreviewRoute): Boolean = when (route) {
        is PreviewRoute.Ready -> true
        PreviewRoute.Unavailable -> committedUrl()?.let(Loopback::isLoopbackUrl) != true
        PreviewRoute.Starting, PreviewRoute.Stopped -> false
    }

    /** The view and its timers run. Timers are every WebView's: they run while any preview page runs. */
    private fun run() {
        if (destroyed || this in runningPages) return
        webView.onResume()
        if (runningPages.isEmpty()) webView.resumeTimers()
        runningPages += this
    }

    /** The view and, if no other preview page runs, every WebView's timers pause: no scripts, no layout. */
    private fun pause() {
        if (destroyed) return
        webView.onPause()
        runningPages -= this
        if (runningPages.isEmpty()) webView.pauseTimers()
    }

    /** The engine lists [ports] now: the page of a port not served reloads once when it is among them. */
    fun portsChanged(ports: Set<Int>) {
        if (!problems.portsChanged(ports)) return
        state.problemUrl?.let(::load)
    }

    /** A main frame is about to be requested: the tunnel failures of the one before no longer count. Any thread. */
    private fun mainFrameRequested() {
        webView.post {
            loads++
            problems.started()
        }
    }

    /**
     * The URL of the document the main frame shows: the history's committed entry, never a navigation still
     * pending (which [WebView.getUrl] gives for one the app started). Null before any. Main thread.
     */
    private fun committedUrl(): String? = webView.copyBackForwardList().currentItem?.url

    /** The main frame [url] failed: if its tunnel did, the engine says why ([PreviewProblems.afterFailure]). */
    private fun mainFrameFailed(url: String) {
        if (!problems.failedByTunnel(url)) return
        val load = loads
        scope.launch {
            val admitted = preview.engine.ports(ref.engineId)
            if (destroyed || load != loads) return@launch
            val problem = problems.afterFailure(url, admitted)
            state.show(problem, url)
            // WebView's own error page may have titled it meanwhile: the preview's page is not titled so.
            if (problem != null) webPages.shown(ref, url, null)
        }
    }

    /**
     * The session's [WebView]: its engine's profile first, JavaScript and storage on (pages are web apps), the
     * console script run before each document's own scripts, and its only bridge, to [webPages]'s console.
     */
    // JavaScript: the pages are the agent's web apps; their only way out is WebConsoleBridge.
    @SuppressLint("SetJavaScriptEnabled")
    private fun pageView(context: Context): WebView {
        val script = context.resources.openRawResource(R.raw.web_console).bufferedReader().use { it.readText() }
        return WebView(context).apply {
            // Before any other use of the view, as WebView requires.
            preview.profiles.apply(this, ref.engineId)
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            // The pages are the agent's web apps on the engine's machine: nothing of this device's files.
            settings.allowFileAccess = false
            settings.allowContentAccess = false
            addJavascriptInterface(WebConsoleBridge(webPages, ref), WebConsoleBridge.NAME)
            // Before any of the page's scripts, as the iPhone's WKUserScript (atDocumentStart): a page that
            // logs while it parses would otherwise log before onPageStarted's injection runs.
            if (WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT)) {
                WebViewCompat.addDocumentStartJavaScript(this, script, ALL_ORIGINS)
            }
            webViewClient = PageClient(script)
            webChromeClient = object : WebChromeClient() {
                override fun onProgressChanged(view: WebView, newProgress: Int) {
                    state.progress = newProgress / 100f
                }

                override fun onReceivedTitle(view: WebView, title: String?) {
                    val shown = view.url ?: return
                    if (state.loadError == null && state.problem == null) webPages.shown(ref, shown, title)
                }
            }
        }
    }

    private inner class PageClient(private val consoleScript: String) : WebViewClient() {
        override fun onPageStarted(view: WebView, url: String?, favicon: Bitmap?) {
            state.loading = true
            state.loadError = null
            // A problem found for this very URL may arrive before its error page starts.
            if (url != state.problemUrl) state.show(null, null)
            // Also here and when it finishes, for a WebView without document-start scripts: the script
            // installs itself once per document.
            view.evaluateJavascript(consoleScript, null)
        }

        override fun onPageFinished(view: WebView, url: String?) {
            state.loading = false
            // Again, in case the start's ran too early for the new document: the script installs itself once.
            view.evaluateJavascript(consoleScript, null)
            updateHistory(view)
            // A failed load's page is WebView's own error page: its title is not the page's.
            val failed = state.loadError != null || state.problem != null
            if (url != null) webPages.shown(ref, url, view.title.takeIf { !failed })
        }

        override fun doUpdateVisitedHistory(view: WebView, url: String?, isReload: Boolean) {
            updateHistory(view)
        }

        /**
         * Every request, on a WebView thread. A loopback request while the proxy is not in force is refused here, so
         * it never reaches the device's loopback.
         */
        override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
            val url = request.url.toString()
            if (request.isForMainFrame) mainFrameRequested()
            if (route !is PreviewRoute.Ready && Loopback.isLoopbackUrl(url)) return PreviewRefusal.response()
            return null
        }

        override fun onReceivedHttpAuthRequest(view: WebView, handler: HttpAuthHandler, host: String?, realm: String?) {
            val ready = route as? PreviewRoute.Ready
            if (ready != null && ready.auth.answers(host, realm)) {
                handler.proceed(ready.proxy.credentials.username, ready.proxy.credentials.password)
            } else {
                handler.cancel()
            }
        }

        override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, errorResponse: WebResourceResponse) {
            if (request.isForMainFrame) mainFrameFailed(request.url.toString())
        }

        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            if (!request.isForMainFrame) return
            val description = error.description?.toString().orEmpty()
            state.loadError = description
            // WebView's error page titles itself («Webpage not available») before or after this: not the page's.
            webPages.shown(ref, request.url.toString(), null)
            // In the console too, so the agent sees it even when the page never ran (the iPhone's).
            webPages.log(ref, "error", "Navigation failed: $description [WebViewClient ${error.errorCode}]")
            mainFrameFailed(request.url.toString())
        }

        /** A page's link to anything but http(s) does not load ([PageNavigation]). */
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            if (!request.isForMainFrame) return false
            val url = request.url.toString()
            return when (PageNavigation.of(url)) {
                PageNavigation.Load -> false
                PageNavigation.Refuse -> {
                    // In the console, so the agent knows why its page stayed (protocol text, never on screen).
                    webPages.log(ref, "warn", "Navigation refused: $url (only http and https)")
                    true
                }
            }
        }

        private fun updateHistory(view: WebView) {
            state.canGoBack = view.canGoBack()
            state.canGoForward = view.canGoForward()
        }
    }

    private companion object {
        /** The origins the console script runs in: every page (WebViewCompat's rule for any origin). */
        val ALL_ORIGINS = setOf("*")

        /** The preview pages that run now ([run]); WebView's timers are paused while none does. Main thread. */
        val runningPages = mutableSetOf<PreviewPage>()
    }
}
