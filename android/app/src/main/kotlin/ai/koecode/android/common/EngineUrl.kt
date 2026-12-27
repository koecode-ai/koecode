// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.common

/**
 * Whether [url] is http or https: all the browser call and the web view open. WebView runs a `javascript:` URL
 * in the page it shows (with its cookies; WKWebView does not) and reads `file:` and `content:` ones; the browser
 * hands any other scheme to the app that takes it (`tel:` the dialer, `koecode://` the pairing).
 */
fun isWebUrl(url: String): Boolean = WEB_URL.containsMatchIn(url)

private val WEB_URL = Regex("^https?://", RegexOption.IGNORE_CASE)
