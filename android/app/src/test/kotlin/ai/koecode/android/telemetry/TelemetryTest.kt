// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.telemetry

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TelemetryTest {

    @Test
    fun aBuildWithoutTheAppIdNeverStartsTelemetryDeck() {
        for (raw in listOf("", "  ", "\n")) {
            val app = PublisherConfig.telemetryDeck(appId = raw, namespace = NAMESPACE)
            assertNull("'$raw' is no app id", app)
            assertFalse(Telemetry.start(app) { error("TelemetryDeck started without an app id") })
        }
    }

    @Test
    fun aBuildWithTheAppIdStartsItWithThatIdAndNamespace() {
        val started = mutableListOf<TelemetryDeckApp>()
        assertTrue(Telemetry.start(PublisherConfig.telemetryDeck(" $APP_ID ", " $NAMESPACE ")) { started += it })
        assertEquals(listOf(TelemetryDeckApp(APP_ID, NAMESPACE)), started)
    }

    @Test
    fun theNamespaceIsOptional() {
        assertEquals(TelemetryDeckApp(APP_ID, null), PublisherConfig.telemetryDeck(APP_ID, " "))
    }

    private companion object {
        const val APP_ID = "00000000-0000-0000-0000-000000000000"
        const val NAMESPACE = "org.example"
    }
}
