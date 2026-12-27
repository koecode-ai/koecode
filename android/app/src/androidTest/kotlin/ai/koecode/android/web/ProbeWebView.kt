// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import android.util.Log
import android.webkit.ConsoleMessage
import android.webkit.HttpAuthHandler
import android.webkit.JavascriptInterface
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.ComponentActivity
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

/**
 * A web view for the proxy tests that records what its loads end in, every call to
 * `onReceivedHttpAuthRequest` and the messages its pages send through `probe.report(…)`.
 */
class ProbeWebView private constructor(
    private val activity: ActivityScenario<ComponentActivity>,
    private val view: WebView,
) : AutoCloseable {

    /**
     * How a main-frame load ended: [error] is WebView's description (`net::ERR_…`), null when it loaded; [status]
     * the HTTP status of a main-frame answer of 400 or more, null when there was none.
     */
    data class Load(val url: String, val error: String?, val status: Int? = null)

    /** A call to `onReceivedHttpAuthRequest`. */
    data class AuthCall(val host: String, val realm: String)

    private sealed interface PageEvent {
        data class Finished(val url: String) : PageEvent
        data class Failed(val url: String, val description: String) : PageEvent
        data class HttpError(val status: Int) : PageEvent
    }

    private val pageEvents = LinkedBlockingQueue<PageEvent>()
    private val messages = mutableListOf<String>()
    private val messageLock = Object()
    private val authCalls = mutableListOf<AuthCall>()

    /** What the client answers to an authentication request: a user and password, or null to cancel it. */
    @Volatile
    var answerAuth: (AuthCall) -> Pair<String, String>? = { null }

    init {
        view.addJavascriptInterface(Probe(), "probe")
        // The page's console in the log: what WebView says when a request of the page fails.
        view.webChromeClient = object : WebChromeClient() {
            override fun onConsoleMessage(message: ConsoleMessage): Boolean {
                Log.i(TAG, "console ${message.messageLevel()}: ${message.message()}")
                return true
            }
        }
        view.webViewClient = object : WebViewClient() {
            override fun onPageFinished(view: WebView, url: String) {
                pageEvents += PageEvent.Finished(url)
            }

            override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                if (request.isForMainFrame) pageEvents += PageEvent.Failed(request.url.toString(), error.description.toString())
            }

            override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, errorResponse: WebResourceResponse) {
                if (request.isForMainFrame) pageEvents += PageEvent.HttpError(errorResponse.statusCode)
            }

            override fun onReceivedHttpAuthRequest(view: WebView, handler: HttpAuthHandler, host: String, realm: String) {
                val call = AuthCall(host, realm)
                synchronized(authCalls) { authCalls += call }
                val answer = answerAuth(call)
                if (answer != null) handler.proceed(answer.first, answer.second) else handler.cancel()
            }
        }
    }

    /** Loads [url] and waits until its main frame finished, loaded or failed. */
    fun load(url: String): Load {
        endTheLastLoad()
        onMain { view.loadUrl(url) }
        var failure: String? = null
        var status: Int? = null
        while (true) {
            val event = pageEvents.poll(RecordingProxy.WAIT_MS, TimeUnit.MILLISECONDS)
            Log.d(TAG, "load $url: $event")
            when (event) {
                null -> error("Timed out loading $url")
                is PageEvent.Failed -> failure = event.description
                is PageEvent.HttpError -> status = event.status
                is PageEvent.Finished -> if (event.url != BLANK) return Load(url, failure, status)
            }
        }
    }

    /**
     * Loads a blank page and waits for its end. A load can still send events after [load] returned (a failed one can
     * finish twice, a few milliseconds apart), and the next load of the same URL would take them as its own; once
     * the blank page has finished, the last load's page is gone and every later event is the next load's.
     */
    private fun endTheLastLoad() {
        onMain { view.loadUrl(BLANK) }
        while (true) {
            val event = pageEvents.poll(RecordingProxy.WAIT_MS, TimeUnit.MILLISECONDS) ?: error("Timed out loading $BLANK")
            if (event is PageEvent.Finished && event.url == BLANK) return
            Log.d(TAG, "before the next load, the last one's: $event")
        }
    }

    /** Waits until the page has sent a message that [matches], since it was created. */
    fun awaitMessage(what: String, matches: (String) -> Boolean): String {
        val until = System.currentTimeMillis() + RecordingProxy.WAIT_MS
        synchronized(messageLock) {
            while (true) {
                messages.firstOrNull(matches)?.let { return it }
                val left = until - System.currentTimeMillis()
                check(left > 0) { "Timed out waiting for $what; the page sent $messages" }
                messageLock.wait(left)
            }
        }
    }

    /** Runs [script] in the page, without waiting for it. */
    fun run(script: String) = onMain { view.evaluateJavascript(script, null) }

    /** The calls to `onReceivedHttpAuthRequest` so far. */
    fun authCalls(): List<AuthCall> = synchronized(authCalls) { authCalls.toList() }

    override fun close() {
        onMain {
            view.stopLoading()
            view.destroy()
        }
        activity.close()
    }

    private inner class Probe {
        @JavascriptInterface
        fun report(message: String) {
            Log.i(TAG, "page: $message")
            synchronized(messageLock) {
                messages += message
                messageLock.notifyAll()
            }
        }
    }

    companion object {
        private const val BLANK = "about:blank"
        private const val TAG = "LoopbackProxy"

        /**
         * The web view on screen, the whole content of an empty activity: off screen, WebView treats a page as
         * hidden and may hold back its scripts' events.
         */
        fun create(): ProbeWebView {
            val activity = ActivityScenario.launch(ComponentActivity::class.java)
            var view: WebView? = null
            activity.onActivity {
                view = WebView(it).apply {
                    @Suppress("SetJavaScriptEnabled") // the tests' own pages, served by the tests
                    settings.javaScriptEnabled = true
                    settings.cacheMode = WebSettings.LOAD_NO_CACHE
                }
                it.setContentView(view)
            }
            return onMain { ProbeWebView(activity, checkNotNull(view)) }
        }

        fun <T> onMain(block: () -> T): T {
            var result: Result<T>? = null
            InstrumentationRegistry.getInstrumentation().runOnMainSync { result = runCatching(block) }
            return result!!.getOrThrow()
        }
    }
}
