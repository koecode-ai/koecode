// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.settings.OnboardingStep
import ai.koecode.testtags.LicensesTestTags
import ai.koecode.testtags.SettingsTestTags
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource
import org.junit.runner.RunWith

/**
 * Settings › Acerca de › Licencias, on an emulator or a device, with no host: the screen opens from Acerca de and shows
 * KoeCode's GPLv3 with its source link, the third-party components the app ships, and a license's full text
 * (Parakeet's CC BY 4.0, KoeCode's GPL).
 *
 *   ./gradlew connectedDebugAndroidTest   (or scripts/check.sh with KOECODE_CHECK_DEVICE=<serial>)
 */
@RunWith(AndroidJUnit4::class)
class LicensesUiTest {

    @get:Rule(order = 0)
    val firstRunOver = object : ExternalResource() {
        override fun before() = runBlocking {
            InstrumentationRegistry.getInstrumentation().targetContext.appGraph.settings.setOnboardingStep(OnboardingStep.Done)
            FakeHosts.markWhatsNewSeen(InstrumentationRegistry.getInstrumentation().targetContext.appGraph)
        }
    }

    @get:Rule(order = 1)
    val compose = createAndroidComposeRule<MainActivity>()

    private fun text(id: Int) = compose.activity.getString(id)

    private fun openLicenses() {
        // The first screen comes once the stored first-run step is read.
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasContentDescription(text(R.string.settings)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithContentDescription(text(R.string.settings), useUnmergedTree = true).performClick()
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasTestTag(SettingsTestTags.ABOUT)).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag(SettingsTestTags.ABOUT).performScrollTo().performClick()
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasTestTag(SettingsTestTags.LICENSES)).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag(SettingsTestTags.LICENSES).performScrollTo().performClick()
        awaitList()
    }

    /**
     * Waits for the list of licenses. The screen reads its catalog off the main thread each time it enters the
     * composition (on opening it, and again on coming back from a license's text), and shows no list until then:
     * Compose's idling does not wait for that read.
     */
    private fun awaitList() {
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasTestTag(LicensesTestTags.LIST)).fetchSemanticsNodes().isNotEmpty()
        }
    }

    @Test
    fun showsKoeCodeAndTheThirdPartyLicenses() {
        openLicenses()
        compose.onNodeWithText(text(R.string.licenses_koecode_free_software)).assertIsDisplayed()
        compose.onNodeWithTag(LicensesTestTags.SOURCE_CODE).assertIsDisplayed()
        compose.onNodeWithTag(LicensesTestTags.KOECODE_LICENSE).assertIsDisplayed()
        val list = compose.onNodeWithTag(LicensesTestTags.LIST)
        for (id in listOf("termux", "sherpa-onnx", "silero-vad", "parakeet", "okhttp", "androidx", "kotlin", "camerax", "zxing-cpp")) {
            list.performScrollToNode(hasTestTag(LicensesTestTags.component(id)))
            compose.onNodeWithTag(LicensesTestTags.component(id)).assertIsDisplayed()
        }
    }

    @Test
    fun opensALicenseInFull() {
        openLicenses()
        val list = compose.onNodeWithTag(LicensesTestTags.LIST)
        list.performScrollToNode(hasTestTag(LicensesTestTags.component("parakeet")))
        compose.onNodeWithTag(LicensesTestTags.component("parakeet")).performClick()
        awaitLicenseText("Attribution 4.0 International")
        compose.onNodeWithText(text(R.string.license_note_parakeet)).assertIsDisplayed()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitList()
        compose.onNodeWithTag(LicensesTestTags.LIST).performScrollToNode(hasTestTag(LicensesTestTags.KOECODE_LICENSE))
        compose.onNodeWithTag(LicensesTestTags.KOECODE_LICENSE).performClick()
        awaitLicenseText("GNU GENERAL PUBLIC LICENSE Version 3, 29 June 2007", loaded = "KoeCode for Android Copyright")
    }

    /** Waits for the license's text, read off the main thread, and scrolls to the paragraph [start]. */
    private fun awaitLicenseText(start: String, loaded: String = start) {
        // The linking permission precedes the GPL heading, which may be outside the lazy viewport.
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasText(loaded, substring = true)).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag(LicensesTestTags.TEXT).performScrollToNode(hasText(start, substring = true))
        compose.onNodeWithText(start, substring = true).assertIsDisplayed()
    }
}
