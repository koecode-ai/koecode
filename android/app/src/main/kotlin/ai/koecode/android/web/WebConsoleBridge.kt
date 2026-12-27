// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.state.SessionRef
import android.webkit.JavascriptInterface

/**
 * What the page's console script (`res/raw/web_console.js`) sees as `window.koeConsole`: its only way
 * out of the page, and only into the session's console in [webPages]. Called
 * on the WebView's JavaScript thread; [WebPages.log] takes any.
 */
class WebConsoleBridge(private val webPages: WebPages, private val ref: SessionRef) {
    /** The page wrote [message] at [level] (`log`, `info`, `warn`, `error`, `debug`). */
    @JavascriptInterface
    fun post(level: String?, message: String?) {
        webPages.log(ref, level ?: DEFAULT_LEVEL, message.orEmpty())
    }

    companion object {
        /** The name the script calls it by. */
        const val NAME = "koeConsole"

        private const val DEFAULT_LEVEL = "log"
    }
}
