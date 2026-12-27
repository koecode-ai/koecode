// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

/** A live web view for the tests: a history of URLs, and a capture that is [png] (null: not drawn yet). */
class FakeWebView(var png: ByteArray? = byteArrayOf(1, 2, 3)) : WebPageController {
    val history = mutableListOf<String>()
    var index = -1
    var reloads = 0

    val current: String? get() = history.getOrNull(index)

    override fun load(url: String) {
        while (history.size > index + 1) history.removeAt(history.lastIndex)
        history += url
        index = history.lastIndex
    }

    override fun canGoBack(): Boolean = index > 0

    override fun canGoForward(): Boolean = index < history.lastIndex

    override fun goBack() {
        index--
    }

    override fun goForward() {
        index++
    }

    override fun reload() {
        reloads++
    }

    override suspend fun capture(): ByteArray? = png
}
