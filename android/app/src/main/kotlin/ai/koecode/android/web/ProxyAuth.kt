// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import java.util.concurrent.atomic.AtomicBoolean

/**
 * Who gets the preview proxy's credentials. WebView asks for them in `onReceivedHttpAuthRequest`, with the proxy
 * rule's host ([host], no port) and the proxy's [realm], once: after that it sends them with every request. A
 * page's own `401` comes to the same place, and a page on `127.0.0.1` that copies the realm asks exactly as the
 * proxy does. So only the first call with this proxy's host and realm is answered; every later one, and every
 * other call, is cancelled. That also ends WebView's endless asking when an answer is refused.
 *
 * One per proxy: a new proxy has a new realm and a new [ProxyAuth].
 */
class ProxyAuth(private val host: String, private val realm: String) {
    private val answered = AtomicBoolean(false)

    /** Whether the call for [host] and [realm] gets the proxy's credentials; false: cancel it. */
    fun answers(host: String?, realm: String?): Boolean =
        host == this.host && realm == this.realm && answered.compareAndSet(false, true)
}
