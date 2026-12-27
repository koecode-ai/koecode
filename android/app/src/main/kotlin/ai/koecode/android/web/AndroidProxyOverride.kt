// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import android.content.Context
import androidx.core.content.ContextCompat
import androidx.webkit.ProxyConfig
import androidx.webkit.ProxyController
import androidx.webkit.WebViewFeature

/**
 * [ProxyOverride] through [ProxyController], the reverse override: only the hosts of [LOOPBACK_RULES] go to the
 * proxy, every other one goes direct from WebView as with no proxy. The implicit rules stay: removing them adds
 * `<-loopback>` to the list, which the reverse override reads the other way round, and loopback would go direct
 * again. A load started before WebView confirms the override could skip it, so [set] reports when it is in force.
 */
class AndroidProxyOverride(context: Context) : ProxyOverride {
    private val main = ContextCompat.getMainExecutor(context)

    override val isSupported: Boolean
        get() = WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE) &&
            WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE_REVERSE_BYPASS)

    override fun set(host: String, port: Int, done: (Boolean) -> Unit) {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE)) return done(false)
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE_REVERSE_BYPASS)) return done(false)
        val config = ProxyConfig.Builder()
            .addProxyRule("$host:$port")
            .apply { LOOPBACK_RULES.forEach(::addBypassRule) }
            .setReverseBypassEnabled(true)
            .build()
        try {
            ProxyController.getInstance().setProxyOverride(config, main) { done(true) }
        } catch (_: IllegalArgumentException) {
            done(false)
        } catch (_: UnsupportedOperationException) {
            done(false)
        }
    }

    override fun clear() {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE)) return
        try {
            ProxyController.getInstance().clearProxyOverride(main) {}
        } catch (_: UnsupportedOperationException) {
            // Never set, then.
        }
    }

    companion object {
        /**
         * The hosts sent to the proxy: every loopback host as written ([ai.koecode.connection.tunnel.Loopback]).
         * Chromium writes every IPv4 form as dotted decimal and matches IP literals by range, `127.0.0.0/8`
         * included (an IPv4-mapped address too), and names by pattern, keeping a trailing dot: without the
         * `localhost.` rules, those names would fall to the implicit rules and go direct to this device.
         */
        val LOOPBACK_RULES = listOf(
            "localhost", "*.localhost", "localhost.", "*.localhost.", "127.0.0.1", "127.0.0.0/8", "[::1]", "0.0.0.0", "[::]",
        )
    }
}
