// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.common.isWebUrl

/**
 * What the web view does with a page that leaves for [url] (a link, a redirect, `location`): an http(s) URL
 * loads as it is (a `localhost` one through the engine's tunnel, as the page the engine opened), and anything
 * else (`file:`, `content:`, `intent:`, `tel:`, `koecode://`) is refused.
 */
sealed interface PageNavigation {
    /** WebView loads it as it is. */
    data object Load : PageNavigation

    /** Nothing loads. */
    data object Refuse : PageNavigation

    companion object {
        fun of(url: String): PageNavigation = if (isWebUrl(url)) Load else Refuse
    }
}
