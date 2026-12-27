// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.notifications.NotificationChannels
import ai.koecode.android.notifications.channelSettingsIntent
import android.provider.Settings
import org.junit.Assert.assertEquals
import ai.koecode.android.settings.AppVersion
import ai.koecode.android.settings.OnboardingStep
import ai.koecode.testtags.AboutTestTags
import ai.koecode.testtags.LicensesTestTags
import ai.koecode.testtags.NotificationSettingsTestTags
import ai.koecode.testtags.SettingsTestTags
import android.Manifest
import android.app.NotificationManager
import android.content.Context
import android.os.Build
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource
import org.junit.runner.RunWith

/**
 * Settings › Notificaciones and Settings › Acerca de, on an emulator or a device, with no host and
 * notifications allowed: the section's rows, the engine's switches locked without an engine, channel sounds, the test notification
 * posted (always this phone's own, with or without an engine: the engine's `alert.test` is only for its local
 * clients), and Acerca de with the version and the way to Licencias.
 *
 *   ./gradlew connectedDebugAndroidTest   (or scripts/check.sh with KOECODE_CHECK_DEVICE=<serial>)
 */
@RunWith(AndroidJUnit4::class)
class NotificationSettingsUiTest {

    private val context: Context get() = InstrumentationRegistry.getInstrumentation().targetContext

    @get:Rule(order = 0)
    val setUp = object : ExternalResource() {
        override fun before() = runBlocking {
            val settings = context.appGraph.settings
            settings.setOnboardingStep(OnboardingStep.Done)
            settings.setWhatsNewLastSeen(AppVersion.parse(BuildConfig.VERSION_NAME)!!)
            if (Build.VERSION.SDK_INT >= 33) {
                InstrumentationRegistry.getInstrumentation().uiAutomation
                    .grantRuntimePermission(context.packageName, Manifest.permission.POST_NOTIFICATIONS)
            }
            context.getSystemService(NotificationManager::class.java).cancelAll()
        }
    }

    @get:Rule(order = 1)
    val compose = createAndroidComposeRule<MainActivity>()

    private fun text(id: Int) = compose.activity.getString(id)

    private fun openSettingsRow(tag: String, screen: String) {
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasContentDescription(text(R.string.settings)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithContentDescription(text(R.string.settings), useUnmergedTree = true).performClick()
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag(tag).performScrollTo().performClick()
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(hasTestTag(screen)).fetchSemanticsNodes().isNotEmpty() }
    }


    @Test
    fun showsTheSection() {
        openSettingsRow(SettingsTestTags.NOTIFICATIONS, NotificationSettingsTestTags.SCREEN)
        compose.onNodeWithText(text(R.string.notifications_permission_allowed)).assertIsDisplayed()
        if (context.appGraph.client.state.value.engines.none { it.isConnected }) {
            for (tag in listOf(NotificationSettingsTestTags.NEEDS_YOU, NotificationSettingsTestTags.PLAN, NotificationSettingsTestTags.KOE)) {
                compose.onNodeWithTag(tag).performScrollTo().assertIsOn().assertIsNotEnabled()
            }
            compose.onNodeWithTag(NotificationSettingsTestTags.TURN).performScrollTo().assertIsOff().assertIsNotEnabled()
        }
        compose.onNodeWithTag(NotificationSettingsTestTags.TEST).performScrollTo().assertIsDisplayed()
    }

    @Test
    fun channelsKeepTheirSoundAndOpenTheirOwnSettings() {
        val manager = context.getSystemService(NotificationManager::class.java)
        for ((id, tone) in listOf(NotificationChannels.ATTENTION to R.raw.notice_chime, NotificationChannels.TURNS to R.raw.notice_soft)) {
            val sound = manager.getNotificationChannel(id).sound
            NotificationChannels.ensure(context)
            assertEquals(sound, manager.getNotificationChannel(id).sound)
            val intent = channelSettingsIntent(context, id)
            assertEquals(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS, intent.action)
            assertEquals(id, intent.getStringExtra(Settings.EXTRA_CHANNEL_ID))
            context.contentResolver.openInputStream(NotificationChannels.tone(context, tone))!!.use { assertTrue(it.read() >= 0) }
        }
    }

    @Test
    fun sendsATestNotification() {
        openSettingsRow(SettingsTestTags.NOTIFICATIONS, NotificationSettingsTestTags.SCREEN)
        compose.onNodeWithTag(NotificationSettingsTestTags.TEST).performScrollTo().performClick()
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(hasText(text(R.string.notifications_test_sent))).fetchSemanticsNodes().isNotEmpty() }
        val posted = context.getSystemService(NotificationManager::class.java).activeNotifications
        assertTrue(posted.any { it.tag == "test" && it.notification.channelId == "attention" })
    }

    @Test
    fun aboutShowsTheVersionAndTheLicenses() {
        openSettingsRow(SettingsTestTags.ABOUT, AboutTestTags.SCREEN)
        compose.onNodeWithText(BuildConfig.VERSION_NAME).assertIsDisplayed()
        compose.onNodeWithTag(SettingsTestTags.LICENSES).performClick()
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(hasTestTag(LicensesTestTags.LIST)).fetchSemanticsNodes().isNotEmpty() }
    }
}
