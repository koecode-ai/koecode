// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.settings.AppVersion
import ai.koecode.android.settings.OnboardingStep
import ai.koecode.testtags.SettingsTestTags
import ai.koecode.voice.recognition.RecognizerChoice
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isPopup
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource

class RecognizerPickerUiTest {
    private val settings get() = InstrumentationRegistry.getInstrumentation().targetContext.appGraph.settings

    @get:Rule(order = 0)
    val setup = object : ExternalResource() {
        private lateinit var original: RecognizerChoice

        override fun before() = runBlocking {
            original = settings.voice.first().recognizer
            settings.setOnboardingStep(OnboardingStep.Done)
            settings.setWhatsNewLastSeen(AppVersion.parse(BuildConfig.VERSION_NAME)!!)
            settings.setRecognizer(RecognizerChoice.System)
        }

        override fun after() = runBlocking { settings.setRecognizer(original) }
    }

    @get:Rule(order = 1)
    val compose = createAndroidComposeRule<MainActivity>()

    @Test
    fun choosingParakeetPersistsWhenConversationReopens() {
        val ui = UiWaits(compose)
        val activity = compose.activity
        val settingsButton = hasContentDescription(activity.getString(R.string.settings))
        compose.waitUntil(10_000) { compose.onAllNodes(settingsButton, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }
        compose.onNode(settingsButton, useUnmergedTree = true).performClick()
        fun conversation() {
            ui.waitForTag(SettingsTestTags.CONVERSATION)
            compose.onNodeWithTag(SettingsTestTags.CONVERSATION).performScrollTo().performClick()
        }
        conversation()
        val picker = hasText(activity.getString(R.string.voice_settings_recognizer))
        val parakeet = hasText(activity.getString(R.string.voice_recognizer_parakeet))
        ui.waitFor(picker)
        compose.onNode(picker).performScrollTo().performClick()
        val system = hasText(activity.getString(R.string.voice_recognizer_system))
        compose.onNode(system and hasAnyAncestor(isPopup()) and isSelected()).assertExists()
        compose.onNode(parakeet).performClick()
        runBlocking { withTimeout(10_000) { settings.voice.first { it.recognizer == RecognizerChoice.Parakeet } } }
        compose.runOnIdle { activity.onBackPressedDispatcher.onBackPressed() }
        conversation()
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(picker and parakeet).fetchSemanticsNodes().isNotEmpty() }
    }
}
