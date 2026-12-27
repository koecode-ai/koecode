// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.connection.tunnel.Loopback
import ai.koecode.connection.tunnel.TunnelException
import kotlinx.coroutines.flow.Flow

/** What the preview asks the engine of its page about that engine's loopback. The app's is in its graph. */
interface PreviewEngine {
    /** Whether [engineId] has the loopback tunnel (`localhost_tunnel`); null while it is not connected. */
    fun tunnelSupported(engineId: String): Boolean?

    /** The ports a tunnel of [engineId] may reach now (`loopback.ports`); null when it could not be asked. */
    suspend fun ports(engineId: String): Set<Int>?

    /** Every later list of those ports (`loopback.ports_changed`), while connected. */
    fun portsChanged(engineId: String): Flow<Set<Int>>
}

/**
 * Why the preview shows a page of its own instead of the agent's, chosen from structured signals only. Each one has
 * the key of the same cause on the iPhone, the Mac and the desktop (`web_preview_*`, imported from the Apple app).
 */
sealed interface PreviewProblem {
    /** The engine is older than the tunnel: it cannot show its computer's loopback on this device. */
    data object UpdateEngine : PreviewProblem

    /**
     * The engine does not serve [port] to this device: it is not in `loopback.ports`, or the engine refused its
     * tunnel (`403`, or `502` when nothing answered there). Which of its reasons (nothing listens, below 1024, its
     * own, another user's) is not told apart: the text holds for all.
     */
    data class PortNotServed(val port: Int) : PreviewProblem

    /** The engine's limit of tunnels at once (`429`, `503`). */
    data object TooManyConnections : PreviewProblem

    /** The engine could not open the page's tunnel for any other reason: not connected, revoked, no answer… */
    data object EngineOffline : PreviewProblem

    /** This WebView cannot send loopback to the engine (no proxy override, or it failed). */
    data object Unavailable : PreviewProblem
}

/** Whether the preview loads a URL now. */
sealed interface PreviewLoad {
    data object Now : PreviewLoad

    /** Once the proxy is in force. */
    data object Later : PreviewLoad

    /** Never: [problem] shows instead, and nothing reaches the device's own loopback. */
    data class Blocked(val problem: PreviewProblem) : PreviewLoad
}

/**
 * The preview's decisions about loopback, on what the engine, the proxy and WebView report: never on the text of
 * an error. One per preview on screen; main thread.
 *
 * - Before a load ([beforeLoad]): a page that is not loopback loads at once. A loopback one waits for the proxy to
 *   be in force, and never loads without it or with an engine older than the tunnel.
 * - After a main frame that failed ([afterFailure]): the engine's answer to its tunnel, or a port the engine does
 *   not list, picks its page, with the same rule as the Mac's and the desktop's proxies (`403`/`502`: port not
 *   served; `429`/`503`: too many connections; anything else: engine offline). A port not served is watched
 *   ([portsChanged]) and the page reloads once, when the engine lists that port.
 */
class PreviewProblems {
    /** The tunnels that failed since the main frame started loading, by port: the last reason. */
    private val failures = HashMap<Int, TunnelException>()

    /** The port of a [PreviewProblem.PortNotServed] shown, until the engine lists it. */
    private var waitingFor: Int? = null

    fun beforeLoad(url: String, tunnelSupported: Boolean?, route: PreviewRoute): PreviewLoad {
        if (!Loopback.isLoopbackUrl(url)) return PreviewLoad.Now
        if (tunnelSupported == false) return PreviewLoad.Blocked(PreviewProblem.UpdateEngine)
        return when (route) {
            is PreviewRoute.Ready -> PreviewLoad.Now
            PreviewRoute.Starting, PreviewRoute.Stopped -> PreviewLoad.Later
            PreviewRoute.Unavailable -> PreviewLoad.Blocked(PreviewProblem.Unavailable)
        }
    }

    /**
     * A main frame is being requested: the failures before it are not its own. Told before its request goes out
     * (WebView's `onPageStarted` comes only once the response commits, after its tunnel failed).
     */
    fun started() {
        failures.clear()
        waitingFor = null
    }

    /** The proxy could not open a tunnel to [port]. */
    fun tunnelFailed(port: Int, failure: TunnelException) {
        failures[port] = failure
    }

    /** Whether a tunnel to the port of [url] failed since its load started: then its failure is the tunnel's. */
    fun failedByTunnel(url: String): Boolean = Loopback.loopbackPortOf(url)?.let { it in failures } == true

    /**
     * The main frame [url] failed, and its tunnel did ([failedByTunnel]); [admitted] is `loopback.ports` (null when it
     * could not be asked). The page to show.
     */
    fun afterFailure(url: String, admitted: Set<Int>?): PreviewProblem {
        val port = Loopback.loopbackPortOf(url) ?: return PreviewProblem.EngineOffline
        val failure = failures[port]
        if (failure is TunnelException.Unsupported) return PreviewProblem.UpdateEngine
        val refused = (failure as? TunnelException.Refused)?.status
        if ((admitted != null && port !in admitted) || refused == 403 || refused == 502) {
            waitingFor = port
            return PreviewProblem.PortNotServed(port)
        }
        if (refused == 429 || refused == 503) return PreviewProblem.TooManyConnections
        return PreviewProblem.EngineOffline
    }

    /** The engine lists [ports] now: true, once, when they include the port of the [PreviewProblem.PortNotServed] shown. */
    fun portsChanged(ports: Set<Int>): Boolean {
        val port = waitingFor ?: return false
        if (port !in ports) return false
        waitingFor = null
        return true
    }
}
