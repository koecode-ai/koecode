// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import android.content.pm.PackageManager
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.telemetrydeck.sdk.TelemetryDeck
import java.util.UUID
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * TelemetryDeck in the installed app, already started in this process: a build without the publisher's app id (every
 * checkout, and CI) never starts it, and one with it does, with its id and namespace. Either way the SDK's own start
 * from the manifest is removed. Each test runs only in the build it is about.
 */
@RunWith(AndroidJUnit4::class)
class TelemetryStartTest {

    @Test
    fun theSdkCannotStartItself() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val providers = context.packageManager
            .getPackageInfo(context.packageName, PackageManager.PackageInfoFlags.of(PackageManager.GET_PROVIDERS.toLong()))
            .providers.orEmpty()
            .map { it.name }
            .filter { it.startsWith("com.telemetrydeck.") }
        assertEquals("TelemetryDeck's providers in the manifest", emptyList<String>(), providers)
    }

    @Test
    fun aBuildWithoutTheAppIdNeverStartsTelemetryDeck() {
        assumeTrue("this build has a TelemetryDeck app id", BuildConfig.TELEMETRYDECK_APP_ID.isBlank())
        assertNull("TelemetryDeck was started", TelemetryDeck.getInstance())
    }

    @Test
    fun aBuildWithTheAppIdStartsTelemetryDeck() {
        assumeTrue("this build has no TelemetryDeck app id", BuildConfig.TELEMETRYDECK_APP_ID.isNotBlank())
        val deck = TelemetryDeck.getInstance()
        assertNotNull("TelemetryDeck was not started", deck)
        val configuration = deck!!.configuration
        assertEquals(UUID.fromString(BuildConfig.TELEMETRYDECK_APP_ID), configuration.telemetryAppID)
        assertEquals(BuildConfig.TELEMETRYDECK_NAMESPACE.ifBlank { null }, configuration.namespace)
    }
}
