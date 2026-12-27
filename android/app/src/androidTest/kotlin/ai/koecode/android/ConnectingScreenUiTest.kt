// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.sessions.Connecting
import ai.koecode.android.feature.sessions.ConnectingEngine
import ai.koecode.android.feature.sessions.ConnectingScreen
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.ui.theme.KoeCodeTheme
import android.content.res.Configuration
import android.os.ParcelFileDescriptor
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The connection screen with made-up engines; with `connectionShots` it saves each case in both themes. */
@RunWith(AndroidJUnit4::class)
class ConnectingScreenUiTest {
    @get:Rule val compose = createComposeRule()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val spanish = context.createConfigurationContext(Configuration(context.resources.configuration).apply {
        setLocale(Locale.forLanguageTag("es"))
    }).resources

    private fun engine(id: String, reason: ConnectionReason?, name: String = id) = ConnectingEngine(
        id, name, reason?.let(ConnectionNotice::Failed) ?: ConnectionNotice.Connecting, attemptFailed = reason != null,
    )

    @Test
    fun retryTriesEveryEngineAndShowsItUntilTheyFailAgain() {
        val down = listOf(engine("a", ConnectionReason.Unreachable), engine("b", ConnectionReason.Unreachable))
        var shown by mutableStateOf(Connecting(down))
        val retried = mutableListOf<String>()
        var settings = 0
        compose.setContent { KoeCodeTheme { ConnectingScreen(shown, { retried += it }, {}, { settings++ }) } }
        val title = compose.onNodeWithText(context.getString(R.string.connection_failed_engines)).assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.settings)).performClick()
        assertEquals(1, settings)

        // An automatic retry says nothing.
        shown = Connecting(down.map { it.copy(attemptFailed = false) })
        title.assertIsDisplayed()
        shown = Connecting(down)
        compose.onNodeWithText(context.getString(R.string.retry)).performClick()
        assertEquals(listOf("a", "b"), retried)

        shown = Connecting(down.map { it.copy(attemptFailed = false) })
        compose.onNodeWithText(context.getString(R.string.connecting)).assertIsDisplayed()
        shown = Connecting(listOf(down[0], down[1].copy(attemptFailed = false)))
        compose.onNodeWithText(context.getString(R.string.connecting)).assertIsDisplayed()
        shown = Connecting(down)
        title.assertIsDisplayed()
        shown = Connecting(down.map { it.copy(attemptFailed = false) })
        title.assertIsDisplayed()
    }

    @Test
    fun captures() {
        assumeTrue(connectionShots)
        val studio = "Estudio"
        val long = "MacBook Pro de la sala de reuniones"
        val cases = mapOf(
            "connecting" to Connecting(listOf(engine("a", null, studio))),
            "connectingSeveral" to Connecting(listOf(engine("a", null), engine("b", ConnectionReason.Unreachable))),
            "failed" to Connecting(listOf(engine("a", ConnectionReason.Unreachable, studio))),
            "failedSeveral" to Connecting(listOf(engine("a", ConnectionReason.Unreachable), engine("b", ConnectionReason.Unreachable))),
            "failedMixed" to Connecting(listOf(engine("a", ConnectionReason.Unreachable), engine("b", ConnectionReason.PairAgain))),
            "pairAgain" to Connecting(listOf(engine("a", ConnectionReason.PairAgain, studio))),
            "updateEngine" to Connecting(listOf(engine("a", ConnectionReason.UpdateEngine, studio))),
            "updateApp" to Connecting(listOf(engine("a", ConnectionReason.UpdateApp, studio))),
            "noNetwork" to Connecting(listOf(engine("a", ConnectionReason.Unreachable, studio)), online = false),
            "longName" to Connecting(listOf(engine("a", ConnectionReason.Unreachable, long))),
        )
        var case by mutableStateOf("connecting")
        var dark by mutableStateOf(true)
        compose.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(
                LocalResources provides spanish,
                LocalDensity provides Density(density.density, if (case == "longName") 1.8f else density.fontScale),
            ) {
                ConnectionCaptureBars(dark)
                KoeCodeTheme(darkTheme = dark) { ConnectingScreen(cases.getValue(case), {}, {}, {}) }
            }
        }
        for (name in cases.keys) for (night in listOf(true, false)) {
            case = name
            dark = night
            compose.waitForIdle()
            Thread.sleep(400)
            if (name == "longName") compose.onNodeWithText(spanish.getString(R.string.settings)).performScrollTo().assertIsDisplayed()
            val file = "/sdcard/Download/connecting-$name-${if (night) "dark" else "light"}.png"
            instrumentation.uiAutomation.executeShellCommand("screencap -p $file").use {
                ParcelFileDescriptor.AutoCloseInputStream(it).readBytes()
            }
        }
    }
}
