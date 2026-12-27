// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.feature.web.PageState
import ai.koecode.android.feature.web.PreviewPage
import ai.koecode.android.web.ProbeWebView.Companion.onMain
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tunnel.LoopbackTunnelDialer
import ai.koecode.connection.tunnel.TunnelSocketOpener
import ai.koecode.connection.tunnel.TunnelWay
import ai.koecode.testing.control.pollUntil
import android.os.Build
import android.os.SystemClock
import android.util.Log
import android.webkit.WebView
import androidx.activity.ComponentActivity
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.webkit.ProfileStore
import androidx.webkit.ProxyConfig
import androidx.webkit.ProxyController
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executor
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.launch
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * What the system WebView does with loopback URLs when the app sets a proxy on it with `ProxyController`: which
 * requests reach the app's proxy, in which form (a request in absolute form or a `CONNECT`) and with which host,
 * and which skip it. A preview that carries a page of another computer's `localhost` through the app's own proxy
 * rests on these facts, so a WebView that changes them fails here.
 *
 * Nothing listens on the targets' ports on the emulator's loopback: a request that skips the proxy fails to load,
 * and only the proxy's record says that a request reached it. The one test that listens there, on a port of its
 * own, does so to show that a stopped preview never reaches it. The proxy override is the whole process's, so
 * every test removes it when it ends, also when it fails, and loads only after the override's listener ran.
 *
 * It needs no fake hosts. On its own:
 *
 *   ./gradlew connectedDebugAndroidTest \
 *       -Pandroid.testInstrumentationRunnerArguments.class=ai.koecode.android.web.LoopbackProxyWebViewTest
 */
@RunWith(AndroidJUnit4::class)
class LoopbackProxyWebViewTest {

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private lateinit var proxy: RecordingProxy
    private lateinit var page: ProbeWebView

    @Before
    fun start() {
        val webView = WebViewCompat.getCurrentWebViewPackage(context)
        Log.i(TAG, "WebView ${webView?.packageName} ${webView?.versionName}, Android ${Build.VERSION.RELEASE} (${Build.FINGERPRINT})")
        Log.i(TAG, "PROXY_OVERRIDE ${WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE)}, " +
            "PROXY_OVERRIDE_REVERSE_BYPASS ${WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE_REVERSE_BYPASS)}")
        assumeTrue("this WebView has no proxy override", WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE))
        proxy = RecordingProxy()
        page = ProbeWebView.create()
    }

    @After
    fun stop() {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE)) return
        try {
            awaitListener("clearing the proxy override") { executor, done -> ProxyController.getInstance().clearProxyOverride(executor, done) }
        } finally {
            if (::page.isInitialized) page.close()
            if (::proxy.isInitialized) proxy.close()
        }
    }

    /** https to loopback goes to the proxy as a `CONNECT` to the literal host, with the TLS inside the tunnel. */
    @Test
    fun httpsToLoopbackIsAConnect() {
        setOverride(ProxyConfig.Builder().addProxyRule(proxyRule()).removeImplicitRules().build())
        val port = freePort()
        val row = measure("https://localhost:$port/")
        assertNotNull(row.toString(), row.load.error)
        // WebView retries the handshake once on a new tunnel, so the CONNECT can come twice: always the same one.
        val connects = row.lines.filter { it != RecordingProxy.TLS_LINE }
        assertTrue(row.toString(), connects.isNotEmpty() && connects.all { it == "CONNECT localhost:$port HTTP/1.1" })
        proxy.await("the TLS handshake inside the tunnel") { it.tunnelled && it.line == RecordingProxy.TLS_LINE }
    }

    /** The app's own rules send every loopback name the app tunnels to the proxy, a trailing dot included. */
    @Test
    fun theAppsRulesSendEveryLoopbackNameToTheProxy() {
        assumeTrue("this WebView has no reverse proxy override", WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE_REVERSE_BYPASS))
        setOverride(reverseOverride(AndroidProxyOverride.LOOPBACK_RULES))
        val port = freePort()
        for (host in LOOPBACK + listOf("127.0.0.2", "preview.localhost", "localhost.", "preview.localhost.")) assertProxied(host, port)
        assertNothingProxiedFromOutside()
    }

    /**
     * A proxy that asks for credentials: its `407` reaches the client's `onReceivedHttpAuthRequest` once, with the
     * proxy's host and its realm, and WebView sends the page's request again with the client's answer.
     */
    @Test
    fun theProxysChallengeReachesTheClientAndItsAnswerLoadsThePage() {
        val credentials = useAuthenticatingProxy()
        page.answerAuth = { if (it.realm == credentials.realm) credentials.user to credentials.password else null }
        setOverride(ProxyConfig.Builder().addProxyRule(proxyRule()).removeImplicitRules().build())
        val port = freePort()
        val url = "http://localhost:$port/"
        val row = measure(url)
        assertNull(row.toString(), row.load.error)
        assertNull(row.toString(), row.load.status)
        assertEquals(listOf(ProbeWebView.AuthCall(PROXY_HOST, credentials.realm)), page.authCalls())
        assertEquals(row.toString(), listOf("GET $url HTTP/1.1", "GET $url HTTP/1.1"), row.lines)
        val (asked, answered) = proxy.received().filter { it.line == "GET $url HTTP/1.1" }
        assertNull(asked.headers["proxy-authorization"])
        assertEquals(credentials.header, answered.headers["proxy-authorization"])
        assertEquals(listOf("localhost:$port"), proxy.opened())
    }

    /**
     * Once answered, WebView sends the proxy's credentials with every later request without asking again: a new
     * page, its fetch to another port (in absolute form) and its WebSocket's `CONNECT`. They never go inside the
     * tunnel, where the target would read them.
     */
    @Test
    fun afterTheChallengeEveryRequestCarriesTheProxysCredentials() {
        val credentials = useAuthenticatingProxy()
        page.answerAuth = { if (it.realm == credentials.realm) credentials.user to credentials.password else null }
        setOverride(ProxyConfig.Builder().addProxyRule(proxyRule()).removeImplicitRules().build())
        val port = freePort()
        assertNull(measure("http://localhost:$port/").load.error)
        val first = proxy.received().size
        val api = freePort(except = port)
        val row = measure("http://localhost:$port/app?api=$api") {
            page.awaitMessage("the fetch's answer") { it.startsWith("fetch") }
                .let { assertEquals("fetch:${RecordingProxy.API_BODY}", it) }
            page.awaitMessage("the WebSocket's echo") { it.startsWith("ws:ping") || it == "ws-error" }
                .let { assertEquals("ws:ping", it) }
        }
        assertNull(row.toString(), row.load.error)
        assertEquals(listOf(ProbeWebView.AuthCall(PROXY_HOST, credentials.realm)), page.authCalls())
        val later = proxy.received().drop(first).filterNot { it.line.contains(FAVICON) }
        assertEquals(
            later.map { it.line }.toString(),
            listOf("GET http://localhost:$port/app?api=$api HTTP/1.1", "GET http://localhost:$api/api HTTP/1.1", "CONNECT localhost:$port HTTP/1.1", "GET /hmr HTTP/1.1"),
            later.map { it.line }.sortedBy { order(it) },
        )
        for (request in later) {
            val expected = if (request.tunnelled) null else credentials.header
            assertEquals(request.line, expected, request.headers["proxy-authorization"])
        }
    }

    /** Cancelling the proxy's challenge fails the page, and the proxy opens nothing. */
    @Test
    fun cancellingTheProxysChallengeFailsThePage() {
        val credentials = useAuthenticatingProxy()
        page.answerAuth = { null }
        setOverride(ProxyConfig.Builder().addProxyRule(proxyRule()).removeImplicitRules().build())
        val port = freePort()
        val url = "http://localhost:$port/"
        val row = measure(url)
        Log.i(TAG, "cancelled: $row; auth calls ${page.authCalls()}")
        assertEquals(listOf(ProbeWebView.AuthCall(PROXY_HOST, credentials.realm)), page.authCalls())
        // The page is the proxy's 407 answer itself: an HTTP error of the main frame, not a network error.
        assertEquals(row.toString(), 407, row.load.status)
        assertNull(row.toString(), row.load.error)
        assertEquals(row.toString(), listOf("GET $url HTTP/1.1"), row.lines)
        assertTrue(row.toString(), proxy.received().none { it.headers.containsKey("proxy-authorization") })
        assertEquals(emptyList<String>(), proxy.opened())
    }

    /**
     * Wrong credentials make the proxy answer `407` again, and WebView sends each one and asks the client again,
     * [WRONG_ANSWERS] times without stopping on its own: the client has to stop answering. Here it cancels then, and
     * the page ends in the proxy's `407`.
     */
    @Test
    fun wrongCredentialsAreAskedForAgainUntilTheClientCancels() {
        val credentials = useAuthenticatingProxy()
        var answers = 0
        page.answerAuth = { if (answers++ < WRONG_ANSWERS) credentials.user to "wrong" else null }
        setOverride(ProxyConfig.Builder().addProxyRule(proxyRule()).removeImplicitRules().build())
        val port = freePort()
        val row = measure("http://localhost:$port/")
        Log.i(TAG, "wrong: $row; auth calls ${page.authCalls()}")
        assertEquals(List(WRONG_ANSWERS + 1) { ProbeWebView.AuthCall(PROXY_HOST, credentials.realm) }, page.authCalls())
        assertEquals(row.toString(), 407, row.load.status)
        assertNull(row.toString(), row.load.error)
        val wrong = RecordingProxy.basic(credentials.user, "wrong")
        assertEquals(
            listOf(null) + List(WRONG_ANSWERS) { wrong },
            proxy.received().map { it.headers["proxy-authorization"] },
        )
        assertEquals(emptyList<String>(), proxy.opened())
    }

    /**
     * A page behind the authenticated proxy that asks for credentials with a `401`: WebView asks the client with the
     * page's host and realm. Its host is the proxy's own when the page is on `127.0.0.1`, so only the realm tells the
     * two apart; and a page that copies the proxy's realm makes the very same call, so a client that answers by
     * host and realm gives it the proxy's credentials. WebView asks for the proxy's realm once, before any page
     * answered: a client that answers it only that first time gives them to no page.
     */
    @Test
    fun aPagesChallengeIsToldApartFromTheProxysOnlyByItsRealm() {
        val credentials = useAuthenticatingProxy()
        var proxyAnswered = false
        page.answerAuth = { call ->
            if (call.host == PROXY_HOST && call.realm == credentials.realm && !proxyAnswered) {
                proxyAnswered = true
                credentials.user to credentials.password
            } else {
                null
            }
        }
        setOverride(ProxyConfig.Builder().addProxyRule(proxyRule()).removeImplicitRules().build())
        val port = freePort()
        assertNull(measure("http://localhost:$port/").load.error)
        val pages = listOf(
            "http://localhost:$port/private",
            "http://127.0.0.1:$port/private",
            "http://127.0.0.1:$port/private?realm=${credentials.realm}",
        )
        for (url in pages) {
            val row = measure(url)
            assertEquals(row.toString(), 401, row.load.status)
        }
        Log.i(TAG, "challenges: ${page.authCalls()}")
        val proxyCall = ProbeWebView.AuthCall(PROXY_HOST, credentials.realm)
        assertEquals(
            listOf(
                proxyCall,
                ProbeWebView.AuthCall("localhost", RecordingProxy.PAGE_REALM),
                ProbeWebView.AuthCall("127.0.0.1", RecordingProxy.PAGE_REALM),
                proxyCall,
            ),
            page.authCalls(),
        )
        assertTrue(proxy.received().none { it.headers.containsKey("authorization") })

        page.answerAuth = { call -> if (call.host == PROXY_HOST && call.realm == credentials.realm) credentials.user to credentials.password else null }
        val copied = "http://127.0.0.1:$port/private?realm=${credentials.realm}&again"
        assertNull(measure(copied).load.status)
        assertEquals(proxyCall, page.authCalls().last())
        val leaked = proxy.received().single { it.line == "GET $copied HTTP/1.1" && it.headers.containsKey("authorization") }
        assertEquals(credentials.header, leaked.headers["authorization"])
    }

    /**
     * Another app on the device that talks to the proxy itself gets `407` and nothing more: a `CONNECT` without
     * credentials or with wrong ones, and a request that is not in proxy form. The same `CONNECT` with the right
     * credentials opens the tunnel, so the check is the proxy's, not the request's.
     */
    @Test
    fun anotherAppWithoutTheCredentialsGetsA407AndReachesNothing() {
        val credentials = useAuthenticatingProxy()
        val port = freePort()
        val connect = "CONNECT localhost:$port HTTP/1.1\r\nHost: localhost:$port\r\n"
        val wrong = "Proxy-Authorization: ${RecordingProxy.basic(credentials.user, "wrong")}\r\n"
        val requests = listOf(
            "$connect\r\n",
            "$connect$wrong\r\n",
            "GET / HTTP/1.1\r\nHost: localhost:$port\r\n\r\n",
            "GET http://localhost:$port/ HTTP/1.1\r\nHost: localhost:$port\r\n\r\n",
        )
        for (request in requests) {
            val answer = talkToTheProxy(request)
            Log.i(TAG, "another app: ${request.substringBefore("\r\n")} -> ${answer.substringBefore("\r\n")}")
            assertTrue(answer, answer.startsWith("HTTP/1.1 407 "))
            assertTrue(answer, answer.contains("\r\nProxy-Authenticate: Basic realm=\"${credentials.realm}\"\r\n"))
        }
        assertEquals(emptyList<String>(), proxy.opened())

        val right = talkToTheProxy("${connect}Proxy-Authorization: ${credentials.header}\r\n\r\n")
        assertTrue(right, right.startsWith("HTTP/1.1 200 "))
        assertEquals(listOf("localhost:$port"), proxy.opened())
    }

    /**
     * A preview stopped (its screen left, the app in the background) whose page opens a WebSocket to loopback, as a
     * development server's page reconnects its HMR socket: nothing reaches a server on the device's own
     * `127.0.0.1`, neither while the view is paused nor if it ran anyway, since WebView's override sends loopback to
     * a listener that refuses everything while the page lives. The control: the same WebSocket from a page with no
     * preview alive, and so no override, reaches that server.
     */
    @Test
    fun aStoppedPreviewsWebSocketReachesNothingOnTheDevice() {
        assumeTrue("this WebView has no reverse proxy override", WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE_REVERSE_BYPASS))
        DirectServer().use { direct ->
            DeviceServer().use { device ->
                val socket = "new WebSocket('ws://127.0.0.1:${device.port}/hmr')"
                assertNull(page.load(direct.url).error)
                page.run(socket)
                pollUntil("the control's WebSocket on the device", RecordingProxy.WAIT_MS, 100) { device.connections() == 1 }

                PreviewOnScreen().use { preview ->
                    preview.loadAndWait(direct.url)
                    preview.stop()
                    // Paused: its scripts may not run at all, and nothing they open may reach the device.
                    preview.run("window.hmr = $socket")
                    Thread.sleep(QUIET_MS)
                    assertEquals(1, device.connections())
                    // Running all the same, as a page's event might: the override still refuses its loopback.
                    preview.resumeByHand()
                    preview.run("window.hmr = $socket")
                    pollUntil("the stopped preview's WebSocket closed", RecordingProxy.WAIT_MS, 100) {
                        PreviewEngineDevice.evaluate(preview.webView, "window.hmr ? window.hmr.readyState : -1") == "3"
                    }
                    Thread.sleep(QUIET_MS)
                    assertEquals(1, device.connections())
                }
            }
        }
    }

    /**
     * The first load of a loopback page whose `/` redirects to `/login`, in the app's preview with its own proxy,
     * loads at once, and so does a navigation that a page outside loopback starts, redirected to another port: a
     * sign-in on a site of the internet that comes back to `localhost` (OAuth).
     */
    @Test
    fun aPreviewsLoopbackNavigationFollowsItsRedirectsAtOnce() {
        assumeTrue("this WebView has no reverse proxy override", WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE_REVERSE_BYPASS))
        TunnelEngine().use { engine ->
            PreviewOnScreen(engine).use { preview ->
                val port = 5173
                val other = 5174
                var started = SystemClock.elapsedRealtime()
                preview.load("http://localhost:$port/")
                preview.awaitPage("http://localhost:$port/login", RecordingProxy.LOGIN_TITLE)
                val first = SystemClock.elapsedRealtime() - started
                Log.i(TAG, "first load with a redirect: $first ms; the engine served ${engine.lines()}")
                assertTrue("$first ms", first < REDIRECT_MS)
                assertEquals(listOf("$port GET / HTTP/1.1", "$port GET /login HTTP/1.1"), engine.lines())

                DirectServer().use { outside ->
                    preview.load(outside.url)
                    preview.awaitPage(outside.url, "direct")
                    started = SystemClock.elapsedRealtime()
                    preview.run("location.href = 'http://localhost:$port/redirect?port=$other'")
                    preview.awaitPage("http://localhost:$other/login", RecordingProxy.LOGIN_TITLE)
                    val crossSite = SystemClock.elapsedRealtime() - started
                    Log.i(TAG, "from outside, a redirect to another port: $crossSite ms; the engine served ${engine.lines()}")
                    assertTrue("$crossSite ms", crossSite < REDIRECT_MS)
                    assertEquals(
                        listOf("$port GET /redirect?port=$other HTTP/1.1", "$other GET /login HTTP/1.1"),
                        engine.lines().drop(2),
                    )
                }
            }
        }
    }

    @Test
    fun retryAfterAnOfflineResume() {
        TunnelEngine().use { engine ->
            PreviewOnScreen(engine).use { preview ->
                val url = "http://localhost:49471/offline"
                preview.background()
                preview.disconnect(engine)
                preview.load(url)
                preview.restart()
                preview.awaitOffline()
                // A new failure of the same URL must still be visible.
                preview.reload()
                preview.awaitOffline()
                assertTrue(engine.lines().isEmpty())
                preview.reconnect(engine)
                preview.reload()
                preview.awaitPage(url, "proxied")
                assertEquals(listOf("49471 GET /offline HTTP/1.1"), engine.lines())
                assertNull(preview.problem())
            }
        }
    }

    @Test
    fun foregroundDisconnectPreservesTheDocument() {
        TunnelEngine().use { engine ->
            PreviewOnScreen(engine).use { preview ->
                val url = "http://localhost:62555/form"
                preview.load(url)
                preview.awaitPage(url, "proxied")
                PreviewEngineDevice.evaluate(preview.webView, "window.draft = 42")
                preview.disconnect(engine)
                assertEquals("42", PreviewEngineDevice.evaluate(preview.webView, "window.draft"))
                preview.reconnect(engine)
                assertEquals("42", PreviewEngineDevice.evaluate(preview.webView, "window.draft"))
                assertEquals(listOf("62555 GET /form HTTP/1.1"), engine.lines())
                assertNull(preview.problem())
            }
        }
    }

    /**
     * A [PreviewPage] of the app as its screen holds it, on screen in an activity of its own and started until
     * [stop]: of [tunnelEngine]'s engine, or of one whose tunnel opens nothing. Closing it destroys it as the screen does,
     * then lets every WebView's timers run again for the next tests.
     */
    private inner class PreviewOnScreen(tunnelEngine: TunnelEngine? = null) : AutoCloseable {
        /** One id for every run: its profile is the only one this test leaves, when WebView still holds it. */
        private val engineId = "test-stopped-preview"
        private val link = if (tunnelEngine == null) {
            LoopbackTunnelDialer(engineId, { _, _ -> throw IOException("no engine in this test") })
        } else {
            LoopbackTunnelDialer(engineId, tunnelEngine.opener).apply { attach(tunnelEngine, tunnelEngine.way, supported = true) }
        }
        private val proxies = PreviewProxies(
            dialer = { link },
            override = AndroidProxyOverride(context),
        )
        private val profiles = PreviewProfiles(loopbackReady = proxies::loopbackReady)
        private val engine = object : PreviewEngine {
            override fun tunnelSupported(engineId: String): Boolean = true
            override suspend fun ports(engineId: String): Set<Int>? = null
            override fun portsChanged(engineId: String) = emptyFlow<Set<Int>>()
        }
        private val scope = CoroutineScope(Dispatchers.Main)
        private val activity = ActivityScenario.launch(ComponentActivity::class.java)
        private val screen = PageState()
        private val previewPage: PreviewPage
        val webView: WebView get() = previewPage.webView

        init {
            var created: PreviewPage? = null
            activity.onActivity {
                created = PreviewPage(it, WebPages.enginePage(engineId), WebPages(), WebPreview(proxies, profiles, engine), screen, scope)
                it.setContentView(created!!.webView)
            }
            previewPage = checkNotNull(created)
            onMain {
                previewPage.start()
                scope.launch { previewPage.followRoute() }
            }
            pollUntil("the preview's proxy in force", RecordingProxy.WAIT_MS, 50) { onMain { proxies.loopbackReady(engineId) } }
        }

        fun loadAndWait(url: String) {
            load(url)
            pollUntil("the preview's page of $url", RecordingProxy.WAIT_MS, 100) {
                PreviewEngineDevice.evaluate(webView, "location.href + ' ' + document.readyState") == "\"$url complete\""
            }
        }

        fun load(url: String) = onMain { previewPage.load(url) }

        /** Until the page shown is [url], loaded, with [title]. */
        fun awaitPage(url: String, title: String) {
            pollUntil("the preview's page of $url", RecordingProxy.WAIT_MS, 50) {
                PreviewEngineDevice.evaluate(webView, "location.href + ' ' + document.readyState + ' ' + document.title") ==
                    "\"$url complete $title\""
            }
        }

        fun disconnect(engine: TunnelEngine) = link.detach(engine)
        fun reconnect(engine: TunnelEngine) = link.attach(engine, engine.way, supported = true)
        fun reload() = onMain {
            previewPage.reload()
            assertNull(screen.problem)
        }
        fun problem() = onMain { screen.problem }
        fun awaitOffline() = pollUntil("offline error", RecordingProxy.WAIT_MS, 50) { problem() == PreviewProblem.EngineOffline }

        fun background() {
            stop()
            activity.moveToState(Lifecycle.State.CREATED)
        }

        fun restart() {
            activity.moveToState(Lifecycle.State.RESUMED)
            onMain { previewPage.start() }
            pollUntil("the proxy resumed", RecordingProxy.WAIT_MS, 50) { onMain { proxies.loopbackReady(engineId) } }
        }

        fun stop() = onMain { previewPage.stop() }

        fun run(script: String) = onMain { webView.evaluateJavascript(script, null) }

        fun resumeByHand() = onMain {
            webView.onResume()
            webView.resumeTimers()
        }

        override fun close() {
            onMain {
                scope.cancel()
                previewPage.destroy()
                // Only this test's profile: the app's own engines keep theirs. WebView may hold it a while after
                // the view's destruction, and then the next run uses it again.
                if (WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)) {
                    runCatching { ProfileStore.getInstance().deleteProfile(PreviewProfiles.nameOf(engineId)) }
                }
                // Timers are every WebView's: the next tests' views need them.
                WebView(context).apply {
                    resumeTimers()
                    destroy()
                }
            }
            activity.close()
        }
    }

    /**
     * The engine's side of the loopback tunnel, in this process: each tunnel the dialer opens (with [opener], never
     * the web view) gets `200` to its `CONNECT localhost:<port>`, and then the [RecordingProxy]'s pages of that port,
     * a `302` for `/` to `/login` among them. [lines] lists the requests it served, each with its port.
     */
    private class TunnelEngine : AutoCloseable {
        private val server = ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"))
        private val lines = mutableListOf<String>()
        val opener = TunnelSocketOpener { _, _ -> Socket(InetAddress.getByName("127.0.0.1"), server.localPort) }
        val way = TunnelWay(ConnectionRoute.Host("127.0.0.1"), server.localPort, ServerTrustPolicy.TrustOnFirstUse)

        init {
            thread(name = "tunnel-engine", isDaemon = true) {
                while (!server.isClosed) {
                    val socket = runCatching { server.accept() }.getOrNull() ?: break
                    thread(isDaemon = true) { runCatching { serve(socket) } }
                }
            }
        }

        fun lines(): List<String> = synchronized(lines) { lines.filterNot { it.contains(FAVICON) } }

        private fun serve(socket: Socket) = socket.use {
            val input = it.getInputStream()
            val output = it.getOutputStream()
            val connect = readHead(input) ?: return
            val port = connect.substringAfter("CONNECT localhost:").substringBefore(' ')
            output.write("HTTP/1.1 200 Connection Established\r\n\r\n".toByteArray())
            output.flush()
            while (true) {
                val head = readHead(input) ?: return
                val line = head.substringBefore("\r\n")
                synchronized(lines) { lines += "$port $line" }
                val target = line.split(' ').getOrElse(1) { "/" }
                val (status, extra, body) = when (val path = target.substringBefore('?')) {
                    "/" -> Triple("302 Found", "Location: /login\r\n", "")
                    "/redirect" -> Triple("302 Found", "Location: http://localhost:${target.substringAfter("port=")}/login\r\n", "")
                    else -> Triple("200 OK", "", RecordingProxy.page(if (path == "/login") RecordingProxy.LOGIN_TITLE else "proxied"))
                }
                val bytes = body.toByteArray()
                output.write(
                    ("HTTP/1.1 $status\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: ${bytes.size}\r\n" +
                        "Cache-Control: no-store\r\n$extra\r\n").toByteArray(),
                )
                output.write(bytes)
                output.flush()
            }
        }

        private fun readHead(input: java.io.InputStream): String? {
            val head = ByteArrayOutputStream()
            while (!String(head.toByteArray(), Charsets.ISO_8859_1).endsWith("\r\n\r\n")) {
                val b = input.read()
                if (b < 0) return null
                head.write(b)
            }
            return String(head.toByteArray(), Charsets.ISO_8859_1)
        }

        override fun close() = server.close()
    }

    /** A server on the device's own `127.0.0.1` that counts the connections it accepts. */
    private class DeviceServer : AutoCloseable {
        private val server = ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"))
        val port: Int = server.localPort

        @Volatile private var accepted = 0

        init {
            thread(name = "device-loopback", isDaemon = true) {
                while (!server.isClosed) {
                    val socket = runCatching { server.accept() }.getOrNull() ?: break
                    accepted++
                    Log.i(TAG, "the device's loopback accepted a connection from ${socket.remoteSocketAddress}")
                    runCatching { socket.close() }
                }
            }
        }

        fun connections(): Int = accepted

        override fun close() = server.close()
    }

    /** Sends [request] to the proxy on a socket of its own and returns the head of its answer. */
    private fun talkToTheProxy(request: String): String = Socket(InetAddress.getByName("127.0.0.1"), proxy.port).use { socket ->
        socket.soTimeout = RecordingProxy.WAIT_MS.toInt()
        socket.getOutputStream().apply {
            write(request.toByteArray(Charsets.ISO_8859_1))
            flush()
        }
        val head = ByteArrayOutputStream()
        val input = socket.getInputStream()
        while (!String(head.toByteArray(), Charsets.ISO_8859_1).endsWith("\r\n\r\n")) {
            val b = input.read()
            if (b < 0) break
            head.write(b)
        }
        String(head.toByteArray(), Charsets.ISO_8859_1)
    }

    /** Replaces the test's proxy with one that asks for new random credentials, and returns them. */
    private fun useAuthenticatingProxy(): RecordingProxy.Credentials {
        proxy.close()
        val credentials = RecordingProxy.Credentials.random()
        proxy = RecordingProxy(credentials)
        return credentials
    }

    private fun reverseOverride(hosts: List<String>): ProxyConfig =
        ProxyConfig.Builder().addProxyRule(proxyRule())
            .apply { hosts.forEach { addBypassRule(it) } }
            .setReverseBypassEnabled(true)
            .build()

    /** [host] went to the proxy, as written and in absolute form, and its page loaded from it. */
    private fun assertProxied(host: String, port: Int) {
        val row = measure("http://$host:$port/")
        assertNull("$host: $row", row.load.error)
        assertEquals("$host: $row", listOf("GET http://$host:$port/ HTTP/1.1"), row.lines)
    }

    /** An outside address and a name that does not resolve both go direct, never to the proxy. */
    private fun assertNothingProxiedFromOutside() {
        DirectServer().use { direct ->
            val row = measure(direct.url)
            assertNull(row.toString(), row.load.error)
            assertEquals(row.toString(), emptyList<String>(), row.lines)
            assertEquals(listOf("GET / HTTP/1.1"), direct.lines())
        }
        val name = measure("http://rebind.invalid:${freePort()}/")
        assertEquals(name.toString(), "net::ERR_NAME_NOT_RESOLVED", name.load.error)
        assertEquals(name.toString(), emptyList<String>(), name.lines)
    }

    /** A load and the request lines the proxy received meanwhile, written to the log for the record. */
    private data class Row(val load: ProbeWebView.Load, val lines: List<String>)

    private fun measure(url: String, alsoWait: () -> Unit = {}): Row {
        val before = proxy.received().size
        val load = page.load(url)
        try {
            alsoWait()
        } finally {
            Log.i(TAG, "$url -> ${load.error ?: "loaded"}; proxy: ${proxy.received().drop(before).map { it.line }}")
        }
        return Row(load, proxy.received().drop(before).map { it.line }.filterNot { it.contains(FAVICON) })
    }

    private fun proxyRule() = "127.0.0.1:${proxy.port}"

    private fun setOverride(config: ProxyConfig) =
        awaitListener("setting the proxy override") { executor, done -> ProxyController.getInstance().setProxyOverride(config, executor, done) }

    private fun awaitListener(what: String, call: (Executor, Runnable) -> Unit) {
        val done = CountDownLatch(1)
        onMain { call(Executor { it.run() }, Runnable { done.countDown() }) }
        check(done.await(RecordingProxy.WAIT_MS, TimeUnit.MILLISECONDS)) { "Timed out $what" }
    }

    /** The order the page's requests are listed in, whatever order they arrived in. */
    private fun order(line: String) = when {
        line.contains("/app?") -> 0
        line.contains("/api ") -> 1
        line.startsWith("CONNECT") -> 2
        else -> 3
    }

    /** A port where nothing listens on the emulator's loopback (neither `127.0.0.1` nor `::1`). */
    private fun freePort(except: Int = 0): Int {
        while (true) {
            val port = ServerSocket(0, 1, InetAddress.getByName("127.0.0.1")).use { it.localPort }
            if (port != except && nobodyListens(port)) return port
        }
    }

    private fun nobodyListens(port: Int) = listOf("127.0.0.1", "::1").none { address ->
        runCatching { Socket().use { it.connect(InetSocketAddress(InetAddress.getByName(address), port), 1_000) } }.isSuccess
    }

    /** A page on the emulator's own IPv4 address, not loopback, that records the request lines it serves. */
    private class DirectServer : AutoCloseable {
        private val server = ServerSocket().apply { bind(InetSocketAddress(emulatorAddress(), 0)) }
        val url = "http://${server.inetAddress.hostAddress}:${server.localPort}/"
        private val lines = mutableListOf<String>()

        init {
            thread(name = "direct-pages", isDaemon = true) {
                while (!server.isClosed) {
                    val socket = runCatching { server.accept() }.getOrNull() ?: break
                    runCatching { serve(socket) }
                }
            }
        }

        fun lines(): List<String> = synchronized(lines) { lines.filterNot { it.contains(FAVICON) } }

        private fun serve(socket: Socket) {
            socket.use {
                val input = it.getInputStream()
                val head = ByteArrayOutputStream()
                while (!String(head.toByteArray(), Charsets.ISO_8859_1).endsWith("\r\n\r\n")) {
                    val b = input.read()
                    if (b < 0) return
                    head.write(b)
                }
                synchronized(lines) { lines += String(head.toByteArray(), Charsets.ISO_8859_1).substringBefore("\r\n") }
                val body = "<!doctype html><html><head>${RecordingProxy.HEAD}<title>direct</title></head><body>direct</body></html>".toByteArray()
                it.getOutputStream().apply {
                    write("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nContent-Length: ${body.size}\r\nConnection: close\r\n\r\n".toByteArray())
                    write(body)
                    flush()
                }
            }
        }

        override fun close() = server.close()

        private fun emulatorAddress(): InetAddress = NetworkInterface.getNetworkInterfaces().toList()
            .filter { it.isUp && !it.isLoopback }
            .flatMap { it.inetAddresses.toList() }
            .first { it is Inet4Address && !it.isLoopbackAddress }
    }

    private companion object {
        const val TAG = "LoopbackProxy"

        /**
         * WebView asks a page's host for its icon after the page loaded. The tests' pages name an empty one, so none
         * is expected; should a WebView ask anyway, the request is not part of what a test measures.
         */
        const val FAVICON = "/favicon.ico "

        /** The host WebView names when the proxy asks for credentials: the proxy rule's, without its port. */
        const val PROXY_HOST = "127.0.0.1"

        /** How long a load with a redirect may take: at once, with no wait of the proxy's. */
        const val REDIRECT_MS = 5_000L

        /** How long a stopped preview's page is given to reach the device's loopback, which it must not. */
        const val QUIET_MS = 3_000L

        /** How many wrong credentials the client gives before it cancels. */
        const val WRONG_ANSWERS = 10

        /** The address a server listening on every interface prints, which pages write as a host too. */
        const val ANY = "0.0.0.0"

        /** The loopback literals WebView's implicit rules send direct, unless removed. */
        val IMPLICIT = listOf("localhost", "127.0.0.1", "[::1]")

        /** The loopback literals a page can write. */
        val LOOPBACK = IMPLICIT + ANY
    }
}
