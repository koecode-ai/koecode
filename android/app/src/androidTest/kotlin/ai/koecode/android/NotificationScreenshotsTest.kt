// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.settings.NotificationForm
import ai.koecode.android.feature.settings.NotificationSwitches
import ai.koecode.android.feature.settings.channelSound
import ai.koecode.android.navigation.FormWidth
import ai.koecode.android.notifications.NotificationChannels
import ai.koecode.android.notifications.NotificationPermissionState
import ai.koecode.android.push.PushAvailability
import ai.koecode.testtags.NotificationSettingsTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import android.app.LocaleManager
import android.os.LocaleList
import android.graphics.Color
import androidx.activity.SystemBarStyle
import androidx.activity.ComponentActivity
import androidx.compose.runtime.LaunchedEffect
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performScrollTo
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test

/** The real notification form with simulated engine, permission and delivery states. */
class NotificationScreenshotsTest {
    @get:Rule val compose = createEmptyComposeRule()

    @Test
    fun notifications() {
        val folder = InstrumentationRegistry.getArguments().getString("koecodeScreenshots").orEmpty()
        assumeTrue(folder.isNotBlank())
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val locales = context.getSystemService(LocaleManager::class.java)
        val before = locales.applicationLocales
        val channels = listOf(NotificationChannels.ATTENTION, NotificationChannels.TURNS)
        var page by mutableStateOf("allowed")
        var dark by mutableStateOf(false)
        shell("mkdir -p $folder")
        try {
            locales.applicationLocales = LocaleList.forLanguageTags("es")
            for (device in listOf("movil", "tableta")) {
                if (device == "tableta") {
                    shell("wm size 2560x1600")
                    shell("wm density 320")
                }
                Thread.sleep(800)
                ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
                    scenario.onActivity { activity ->
                        activity.enableEdgeToEdge()
                        val sounds = channels.associateWith { channelSound(activity, it) }
                        activity.setContent {
                            LaunchedEffect(dark) {
                                val style = if (dark) SystemBarStyle.dark(Color.TRANSPARENT)
                                    else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
                                activity.enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
                            }
                            KoeCodeTheme(darkTheme = dark) {
                                FormWidth {
                                    key(page, dark) {
                                        NotificationForm(
                                            permission = when (page) {
                                                "pending" -> NotificationPermissionState.NotAsked
                                                "denied" -> NotificationPermissionState.Denied
                                                else -> NotificationPermissionState.Granted
                                            },
                                            switches = NotificationSwitches(true, true, true, false, null),
                                            push = if (page == "offline") PushAvailability.NoGooglePlay else PushAvailability.Ready,
                                            hasPush = page != "open",
                                            sounds = sounds,
                                            snackbar = remember { SnackbarHostState() },
                                            onHelp = {}, onBack = {}, allow = {}, openChannel = {}, test = {}, set = { _, _ -> },
                                        )
                                    }
                                }
                            }
                        }
                    }
                    for (mode in listOf("claro", "oscuro")) {
                        for (state in listOf("allowed", "open", "pending", "denied", "offline")) {
                            compose.runOnIdle { dark = mode == "oscuro"; page = state }
                            compose.waitForIdle()
                            compose.onNodeWithTag(NotificationSettingsTestTags.TURN).assertIsEnabled()
                            if (state == "pending" || state == "denied") {
                                compose.onNodeWithTag(NotificationSettingsTestTags.TEST).assertIsNotEnabled()
                            }
                            fun capture(part: String) {
                                compose.waitForIdle()
                                Thread.sleep(450)
                                shell("screencap -p $folder/android-$device-$state$part-$mode.png")
                            }
                            capture("")
                            if (state in listOf("allowed", "denied", "pending", "offline")) {
                                compose.onNodeWithTag(NotificationSettingsTestTags.TURN).performScrollTo()
                                capture("-end")
                            }
                        }
                    }
                }
            }
        } finally {
            shell("wm size reset")
            shell("wm density reset")
            locales.applicationLocales = before
        }
    }
}
