// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.common.isWebUrl
import ai.koecode.android.device.Browser
import ai.koecode.android.device.LinkOpener
import ai.koecode.android.navigation.AppLink
import ai.koecode.connection.tunnel.Loopback
import ai.koecode.state.SessionRef

/** Where a link to a URL goes ([linkDestination]). */
sealed interface LinkDestination {
    /** The app's preview: [url] as the page of [ref], a session's or its engine's own ([WebPages.enginePage]). */
    data class Preview(val ref: SessionRef, val url: String) : LinkDestination {
        /** The preview's screen. */
        val link: AppLink.Web get() = AppLink.Web(ref.engineId, ref.sessionId)
    }

    /** The system browser, with [url] as it is. */
    data class Browser(val url: String) : LinkDestination
}

/**
 * Where a link to [url] from engine [engineId] goes, in [session] when it has one: the one decision for every link
 * of an engine (a process's address, the terminal's and the chat's links, `browser.open_url`). A loopback http(s)
 * URL is the engine computer's, which only the preview reaches (through the engine's tunnel; the system browser
 * would load this phone's): the session's page, or the engine's own without a session, loaded as [previewUrl] says.
 * Anything else goes to the system browser, as it is.
 */
fun linkDestination(url: String, engineId: String, session: SessionRef?): LinkDestination =
    if (isWebUrl(url) && Loopback.isLoopbackUrl(url)) {
        LinkDestination.Preview(session ?: WebPages.enginePage(engineId), previewUrl(url))
    } else {
        LinkDestination.Browser(url)
    }

/**
 * Opens an engine's links where [linkDestination] says, with the app in the foreground: a preview becomes its page in
 * [webPages] (a session's is published, as one the user opens) and its screen opens through [screens]; anything else
 * goes to [browser]. One per app ([ai.koecode.android.AppGraph.webLinks]).
 */
class WebLinks(
    private val webPages: WebPages,
    private val screens: LinkOpener,
    private val browser: Browser,
) {
    /** Opens [url] from engine [engineId], in [session] when it has one. False when no app could open it. */
    fun open(url: String, engineId: String, session: SessionRef?): Boolean = open(linkDestination(url, engineId, session))

    /** Opens [destination]. False when no app could open it (a browser one). */
    fun open(destination: LinkDestination): Boolean = when (destination) {
        is LinkDestination.Preview -> {
            screens.open(place(destination))
            true
        }
        is LinkDestination.Browser -> browser.open(destination.url)
    }

    /** [preview]'s page, kept without showing it (the app in the background): its screen's link, for a notification. */
    fun place(preview: LinkDestination.Preview): AppLink.Web {
        webPages.openByUser(preview.ref, preview.url)
        return preview.link
    }
}
