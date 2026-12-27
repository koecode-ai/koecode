// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.AppGraph
import ai.koecode.android.FakeHosts
import ai.koecode.android.feature.web.PreviewPage
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.engine.PairingLink
import ai.koecode.koewire.LoopbackPortsParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.SessionRef
import ai.koecode.testing.control.pollUntil
import android.util.Base64
import android.webkit.WebView
import androidx.test.platform.app.InstrumentationRegistry
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

/**
 * The real engine the preview's device tests run against: scripts/preview-engine.sh on the computer, with the
 * daemon's development server on its `::1` only and its test relay for the Tailcat route. Its instrumentation
 * arguments (scripts/common.sh, `preview_args`):
 *
 * - `koecodePreviewLink`: a fresh pairing link of the engine, base64url (one pairing window at a time);
 * - `koecodePreviewHost`: how the device reaches the computer (10.0.2.2 from the emulator);
 * - `koecodePreviewPagePort`, `koecodePreviewApiPort`: the development server's page and API on the computer's
 *   loopback, which nothing on the device listens on;
 * - `koecodePreviewRoute`: the route a run tests, `host` or `tailcat` (one per run: the link pairs once).
 */
class PreviewEngineDevice private constructor(
    /** The engine's pairing link as the engine wrote it. */
    val link: PairingLink,
    /** The computer, as the device reaches it. */
    val host: String,
    val pagePort: Int,
    val apiPort: Int,
    /** The route asked for, `host` or `tailcat`; null when none was. */
    val route: String?,
) {
    /** The link for [route]: by the computer's [host] on the engine's port, or by its Tailcat address alone. */
    fun linkFor(route: String): PairingLink = when (route) {
        ROUTE_HOST -> PairingLink(listOf(host), link.port, link.spkiSha256, link.token, link.name, null)
        // The engine listens on 8765 inside its tunnel, as in production, whatever its port on the computer.
        ROUTE_TAILCAT -> PairingLink(emptyList(), PairingLink.DEFAULT_PORT, link.spkiSha256, link.token, link.name, link.tailcat)
        else -> error("no route «$route»")
    }

    companion object {
        const val ROUTE_HOST = "host"
        const val ROUTE_TAILCAT = "tailcat"
        const val TIMEOUT_MS = 60_000L

        /** The engine given to this run, or null (the tests that need it are skipped). */
        fun fromArguments(): PreviewEngineDevice? {
            val arguments = InstrumentationRegistry.getArguments()
            val encoded = arguments.getString("koecodePreviewLink") ?: return null
            val text = String(Base64.decode(encoded, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP))
            return PreviewEngineDevice(
                link = PairingLink.parse(text),
                host = arguments.getString("koecodePreviewHost") ?: "10.0.2.2",
                pagePort = arguments.getString("koecodePreviewPagePort")!!.toInt(),
                apiPort = arguments.getString("koecodePreviewApiPort")!!.toInt(),
                route = arguments.getString("koecodePreviewRoute"),
            )
        }

        /**
         * The Tailcat client's trust of a test relay (internal to the client, so no app code reaches it): the
         * test relay's certificate is a test one.
         */
        fun trustTestRelay(enabled: Boolean) {
            val type = Class.forName("io.tailcat.InsecureRelayTrust")
            val instance = type.getField("INSTANCE").get(null)
            type.getMethod("setEnabledForTests", Boolean::class.javaPrimitiveType).invoke(instance, enabled)
        }

        /** Pairs [graph] with [link] and waits until it is connected by a route that [accept]s, with its tunnel. */
        fun pair(graph: AppGraph, link: PairingLink, accept: (ConnectionRoute) -> Boolean): PairedEngine = runBlocking {
            val paired = withTimeout(TIMEOUT_MS) { graph.pairing.pair(link) }
            FakeHosts.markWhatsNewSeen(graph)
            pollUntil("connected to the engine by the route asked for", TIMEOUT_MS, 100) {
                val connection = graph.connections[paired.id]
                val state = connection?.state?.value as? ConnectionState.Connected
                state != null && accept(state.route) && connection.tunnels.isReady
            }
            paired
        }

        /** The route [engineId]'s connection has now. */
        fun route(graph: AppGraph, engineId: String): ConnectionRoute? =
            (graph.connections[engineId]?.state?.value as? ConnectionState.Connected)?.route

        /** A port of the engine's computer where nothing of the user listens (not in `loopback.ports`), from 5173 up. */
        fun closedPort(graph: AppGraph, engineId: String): Int = runBlocking {
            val result = graph.engineCalls.request(engineId, RpcMethods.LoopbackPorts, LoopbackPortsParams())
            val listed = (result as ActionResult.Done).value.ports.map { it.port.toInt() }.toSet()
            (5173..5199).first { it !in listed }
        }

        /** The preview's page of [ref] once its screen shows it. */
        internal fun previewPage(graph: AppGraph, ref: SessionRef): PreviewPage {
            var page: PreviewPage? = null
            pollUntil("the preview on screen", TIMEOUT_MS, 100) {
                InstrumentationRegistry.getInstrumentation().runOnMainSync { page = graph.webPages.view(ref) as? PreviewPage }
                page != null
            }
            return page!!
        }

        /** [script]'s value in [webView], as JSON; null when the page does not answer (it was navigating away). */
        fun evaluate(webView: WebView, script: String): String? {
            var value: String? = null
            val done = CountDownLatch(1)
            InstrumentationRegistry.getInstrumentation().runOnMainSync {
                webView.evaluateJavascript(script) {
                    value = it
                    done.countDown()
                }
            }
            return if (done.await(5, TimeUnit.SECONDS)) value else null
        }
    }
}
