// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.device

import ai.koecode.android.navigation.AppLink

/*
 * What the device calls ([DeviceRpcs]) need from Android, each behind a small interface so the JVM
 * tests answer every method with doubles. The Android side is in
 * AndroidDevice.kt and notifications/DeviceNotifications.kt. Called on the main thread.
 */

/** The system clipboard (`clipboard.copy`). */
fun interface Clipboard {
    fun copy(text: String)
}

/** The system browser (`browser.open_url`). */
fun interface Browser {
    /** Opens [url]; false when no app on the device can open it. */
    fun open(url: String): Boolean
}

/** Opens one of the app's links on screen, as a tap on it would (only with the app in the foreground). */
fun interface LinkOpener {
    fun open(link: AppLink)
}

/**
 * What the engine asks to open while the app is in the background, which Android does not let it open by itself: a
 * notification that opens it with a tap. Not alerts (those are the engine's, [ai.koecode.android.notifications.EngineAlerts]).
 * Without the notifications permission they post nothing.
 */
interface DeviceNotices {
    /** `app.select_session` in the background: a tap opens [link], the session named [sessionName]. */
    fun sessionAsked(link: AppLink.Session, sessionName: String?)

    /** `browser.open_url` in the background: a tap opens [url] in the browser. */
    fun urlAsked(url: String)

    /** `webview.open` in the background: «Página abierta: [pageName]»; a tap opens the page ([link]). */
    fun pageOpened(link: AppLink.Web, pageName: String)
}
