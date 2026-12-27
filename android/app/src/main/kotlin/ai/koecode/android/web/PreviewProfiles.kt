// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.connection.tunnel.Loopback
import android.webkit.ServiceWorkerClient
import android.webkit.ServiceWorkerController
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import androidx.webkit.ProfileStore
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature

/**
 * The previews' WebView profiles, one per engine and kept on disk: every engine's pages are `localhost`, so with
 * one cookie jar the cookies and storage of `localhost:5173` on one engine would show on another. Each engine's
 * profile is named after its id ([nameOf]) and deleted when the engine is forgotten ([keepEngines]).
 *
 * A WebView without profiles (`MULTI_PROFILE`) uses the default one for every engine, logged once: its pages
 * keep their cookies, but two engines' `localhost` share them (a documented limitation).
 *
 * Each profile's service workers are guarded: their requests never pass through a page's WebViewClient, so the
 * profile's [ServiceWorkerClient] refuses a loopback request (an empty `403`) unless [loopbackReady] says the
 * proxy of that engine is in force ([PreviewProxies.loopbackReady]; null for the default profile, any engine's).
 *
 * Main thread only. The profile store loads WebView, so nothing here touches it before a preview opens, or an
 * engine is forgotten.
 */
class PreviewProfiles(
    private val loopbackReady: (engineId: String?) -> Boolean = { false },
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) {
    private var loggedDefault = false
    private var used = false
    private var engines: Set<String>? = null

    /** The profiles whose service workers are guarded already (null: the default one). */
    private val guarded = mutableSetOf<String?>()

    /** Gives [webView] the profile of [engineId]. Right after creating it, before any other use of it. */
    fun apply(webView: WebView, engineId: String) {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)) return defaultProfile()
        val name = nameOf(engineId)
        val profile = ProfileStore.getInstance().getOrCreateProfile(name)
        WebViewCompat.setProfile(webView, name)
        if (guarded.add(name)) profile.serviceWorkerController.setServiceWorkerClient(ServiceWorkerGuard(engineId))
        if (!used) {
            used = true
            // Profiles of engines forgotten while the app was not running.
            engines?.let(::sweep)
        }
    }

    private fun defaultProfile() {
        if (guarded.add(null)) ServiceWorkerController.getInstance().setServiceWorkerClient(ServiceWorkerGuard(null))
        if (!loggedDefault) logger.log("web_profile_default")
        loggedDefault = true
    }

    /** The service workers of [engineId]'s profile (null: the default one's) reach loopback only through its proxy. */
    private inner class ServiceWorkerGuard(private val engineId: String?) : ServiceWorkerClient() {
        override fun shouldInterceptRequest(request: WebResourceRequest): WebResourceResponse? =
            if (Loopback.isLoopbackUrl(request.url.toString()) && !loopbackReady(engineId)) PreviewRefusal.response() else null
    }

    /** The paired engines are [engineIds]: the profile of any other one is deleted. */
    fun keepEngines(engineIds: Set<String>) {
        val before = engines
        engines = engineIds
        val forgotten = before != null && !engineIds.containsAll(before)
        if (used || forgotten) sweep(engineIds)
    }

    private fun sweep(engineIds: Set<String>) {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)) return
        val store = ProfileStore.getInstance()
        for (name in store.allProfileNames) {
            val engineId = engineIdOf(name) ?: continue
            if (engineId in engineIds) continue
            try {
                store.deleteProfile(name)
                guarded.remove(name)
                logger.log("web_profile_deleted", "engine_id" to engineId)
            } catch (_: IllegalStateException) {
                // A preview still shows it; the next sweep deletes it.
                logger.log("web_profile_in_use", "engine_id" to engineId)
            }
        }
    }

    companion object {
        private const val PREFIX = "engine-"

        /** The profile of [engineId]. */
        fun nameOf(engineId: String): String = PREFIX + engineId

        /** The engine of a profile [name], null for a profile that is not an engine's. */
        fun engineIdOf(name: String): String? = name.takeIf { it.startsWith(PREFIX) }?.removePrefix(PREFIX)?.takeIf { it.isNotEmpty() }
    }
}
