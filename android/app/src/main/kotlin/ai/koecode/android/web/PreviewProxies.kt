// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.connection.tunnel.LoopbackProxy
import ai.koecode.connection.tunnel.LoopbackTunnelDialer
import ai.koecode.connection.tunnel.TunnelException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * WebView's proxy override, which is the whole process's: only the loopback hosts go to the proxy, every other
 * host goes direct. The app's is [AndroidProxyOverride]. Called on the main thread.
 */
interface ProxyOverride {
    /** Whether this WebView can send only loopback to a proxy (`PROXY_OVERRIDE` and its reverse bypass). */
    val isSupported: Boolean

    /** Sends loopback to the proxy on [host]:[port]; [done] runs on the main thread, true once it is in force. */
    fun set(host: String, port: Int, done: (Boolean) -> Unit)

    /** Back to no override. */
    fun clear()
}

/** What the preview on screen can do with the engine computer's loopback now. */
sealed interface PreviewRoute {
    /** The override is being set: nothing loads until it is in force. */
    data object Starting : PreviewRoute

    /** Loopback goes to [proxy], whose challenge [auth] answers. */
    class Ready(val proxy: LoopbackProxy, val auth: ProxyAuth) : PreviewRoute

    /**
     * WebView cannot send loopback to the proxy (no override in this WebView, it failed, or the engine is not
     * paired): no loopback page loads, so the device's own loopback is never reached.
     */
    data object Unavailable : PreviewRoute

    /** The preview left the screen or the app went to the background: no proxy, no override. */
    data object Stopped : PreviewRoute
}

/**
 * The preview's proxies: one at a time, for the preview on screen, and only while it is on screen with the app in
 * the foreground. The screen [open]s a [PreviewLease] when it starts and closes it when it stops; opening another
 * (another engine's preview) closes the one before. Each lease starts a new [LoopbackProxy] on its engine's tunnel
 * dialer (new port, new credentials), sets the override to it and is [PreviewRoute.Ready] only once WebView says
 * the override is in force. Closing stops the proxy (no connection or tunnel stays open, its port takes nothing).
 *
 * Every preview page is a remote engine's, and WebView may keep it running after its screen stopped: while any
 * page lives ([pageOpened] to [pageClosed]) the override is never cleared. With no lease open it points loopback
 * at a [RefusingListener], so nothing of a page reaches the device's own loopback; once no page lives, it is
 * cleared.
 *
 * Main thread only, except [loopbackReady] and [PreviewLease.route], which any thread may use.
 */
class PreviewProxies(
    /** The tunnel dialer of a paired engine; null for one that is not paired. */
    private val dialer: (engineId: String) -> LoopbackTunnelDialer?,
    private val override: ProxyOverride,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val start: (LoopbackTunnelDialer, (Int, TunnelException) -> Unit) -> LoopbackProxy = { tunnels, failed ->
        LoopbackProxy.start(tunnels, logger = logger, onTunnelFailed = failed)
    },
) {
    @Volatile private var current: PreviewLease? = null
    private var loggedUnsupported = false

    /** Preview pages alive now. */
    private var pages = 0

    /** Where the override points loopback while pages live and no lease is open. */
    private var refusal: RefusingListener? = null

    /** The lease open now, if any. */
    val active: PreviewLease? get() = current

    /**
     * Whether loopback reaches [engineId]'s computer now: its lease is open and [PreviewRoute.Ready]. Null for any
     * engine (a WebView profile they share). Any thread.
     */
    fun loopbackReady(engineId: String?): Boolean {
        val lease = current ?: return false
        return (engineId == null || lease.engineId == engineId) && lease.state.value is PreviewRoute.Ready
    }

    /** A preview page was created: until [pageClosed], loopback never goes direct to this device. */
    fun pageOpened() {
        pages++
        if (current == null) refuse()
    }

    /** A preview page was destroyed: with none left and no lease open, the override is cleared. */
    fun pageClosed() {
        check(pages > 0) { "pageClosed without pageOpened" }
        pages--
        if (pages == 0 && current == null) release()
    }

    /** Points loopback at the [RefusingListener]. */
    private fun refuse() {
        if (!override.isSupported) return
        val listener = refusal ?: RefusingListener.start().also { refusal = it }
        override.set(listener.host, listener.port) { inForce ->
            if (!inForce) logger.log("preview_proxy_refusal_failed")
        }
    }

    /** No page lives: back to no override, and no listener. */
    private fun release() {
        if (override.isSupported) override.clear()
        refusal?.close()
        refusal = null
    }

    /**
     * A proxy for the preview of [engineId], on screen now. [onTunnelFailed] hears each tunnel its proxy could not
     * open (on the proxy's thread), for the preview's error pages.
     */
    fun open(engineId: String, onTunnelFailed: (port: Int, failure: TunnelException) -> Unit = { _, _ -> }): PreviewLease {
        current?.close()
        val lease = PreviewLease(engineId)
        current = lease
        if (!override.isSupported) {
            if (!loggedUnsupported) logger.log("preview_proxy_unsupported")
            loggedUnsupported = true
            lease.route.value = PreviewRoute.Unavailable
            return lease
        }
        val tunnels = dialer(engineId)
        if (tunnels == null) {
            lease.route.value = PreviewRoute.Unavailable
            return lease
        }
        val proxy = start(tunnels, onTunnelFailed)
        lease.proxy = proxy
        override.set(proxy.host, proxy.port) { inForce ->
            if (current !== lease) return@set
            if (inForce) {
                lease.route.value = PreviewRoute.Ready(proxy, ProxyAuth(proxy.host, proxy.credentials.realm))
            } else {
                logger.log("preview_proxy_override_failed", "engine_id" to engineId)
                proxy.stop()
                lease.route.value = PreviewRoute.Unavailable
            }
        }
        return lease
    }

    /** One stay of a preview on screen. */
    inner class PreviewLease internal constructor(val engineId: String) {
        internal val route = MutableStateFlow<PreviewRoute>(PreviewRoute.Starting)

        /** Its proxy, from [open] to [close]. */
        @Volatile internal var proxy: LoopbackProxy? = null

        /** What loopback can do now. */
        val state: StateFlow<PreviewRoute> = route.asStateFlow()

        /**
         * The preview left the screen: its proxy stops and, if it is still the open one, the override points
         * loopback at the [RefusingListener] while a page lives, or is cleared when none does.
         */
        fun close() {
            proxy?.stop()
            proxy = null
            route.value = PreviewRoute.Stopped
            if (current !== this) return
            current = null
            if (pages > 0) refuse() else release()
        }
    }
}
