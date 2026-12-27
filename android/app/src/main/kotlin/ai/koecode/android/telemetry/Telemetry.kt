// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.telemetry

import ai.koecode.android.BuildConfig
import android.content.Context
import com.telemetrydeck.sdk.TelemetryDeck

/** The publisher's TelemetryDeck app: its [appId], and the [namespace] of their organization, if they use one. */
data class TelemetryDeckApp(val appId: String, val namespace: String?)

/**
 * Services tied to whoever publishes the build, as the Apple apps' `PublisherConfig`: their TelemetryDeck app. The values
 * come from the build (koecode.telemetryDeck* in local.properties, or KOECODE_TELEMETRYDECK_*); a build without the app
 * id (any fork, a fresh clone) runs with telemetry off.
 */
object PublisherConfig {
    /** The build's TelemetryDeck app, or null when it has no app id. */
    fun telemetryDeck(
        appId: String = BuildConfig.TELEMETRYDECK_APP_ID,
        namespace: String = BuildConfig.TELEMETRYDECK_NAMESPACE,
    ): TelemetryDeckApp? {
        val id = appId.trim().takeIf { it.isNotEmpty() } ?: return null
        return TelemetryDeckApp(id, namespace.trim().takeIf { it.isNotEmpty() })
    }
}

/**
 * Anonymous usage statistics through TelemetryDeck, as on the Mac and the iPhone: the SDK's own signals only (a new
 * session, the app's version, the OS), no signal of the app's. Started only when the build has the publisher's app id;
 * without it the SDK is never started and sends nothing (its own start from the manifest is removed).
 */
object Telemetry {
    /** Starts TelemetryDeck when the build has an app id. */
    fun start(context: Context) {
        start(PublisherConfig.telemetryDeck()) { app ->
            val builder = TelemetryDeck.Builder().appID(app.appId)
            app.namespace?.let { builder.namespace(it) }
            TelemetryDeck.start(context.applicationContext, builder)
        }
    }

    /** Calls [startDeck] with [app] only when there is one; true when it did. */
    internal fun start(app: TelemetryDeckApp?, startDeck: (TelemetryDeckApp) -> Unit): Boolean {
        startDeck(app ?: return false)
        return true
    }
}
