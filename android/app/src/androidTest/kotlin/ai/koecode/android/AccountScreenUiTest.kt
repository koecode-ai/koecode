// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.account.ProState
import ai.koecode.android.settings.OnboardingStep
import ai.koecode.android.settings.AppVersion
import ai.koecode.testtags.AccountTestTags
import ai.koecode.testtags.SettingsTestTags
import android.content.Context
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource
import org.junit.runner.RunWith

/**
 * Settings › Account signed out: reached from Settings, the address first, «Send
 * code» only for an address, and what Pro gives said with nothing of buying. It sends no code: the sign-in itself is
 * AccountBillingLocalTest's, against appsim.
 */
@RunWith(AndroidJUnit4::class)
class AccountScreenUiTest {
    private val context: Context get() = InstrumentationRegistry.getInstrumentation().targetContext

    @get:Rule(order = 0)
    val setUp = object : ExternalResource() {
        override fun before() = runBlocking {
            context.appGraph.settings.setOnboardingStep(OnboardingStep.Done)
            context.appGraph.settings.setWhatsNewLastSeen(AppVersion.parse(BuildConfig.VERSION_NAME)!!)
        }
    }

    @get:Rule(order = 1)
    val compose = createAndroidComposeRule<MainActivity>()

    private fun text(id: Int) = compose.activity.getString(id)

    @Test
    fun signedOutAsksForTheAddressFirst() {
        assumeTrue("an account signed in on this emulator", context.appGraph.account.account.view.value.state == ProState.SignedOut)
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasContentDescription(text(R.string.settings)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithContentDescription(text(R.string.settings), useUnmergedTree = true).performClick()
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(hasTestTag(SettingsTestTags.ACCOUNT)).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag(SettingsTestTags.ACCOUNT).performScrollTo().performClick()
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(hasTestTag(AccountTestTags.SCREEN)).fetchSemanticsNodes().isNotEmpty() }

        compose.onNodeWithText(text(R.string.pro_mobile_info)).assertIsDisplayed()
        compose.onNodeWithTag(AccountTestTags.SEND_CODE).assertIsNotEnabled()
        compose.onNodeWithTag(AccountTestTags.ADDRESS).performTextReplacement("not an address")
        compose.onNodeWithTag(AccountTestTags.SEND_CODE).assertIsNotEnabled()
        compose.onNodeWithTag(AccountTestTags.ADDRESS).performTextReplacement("ana@example.com")
        compose.onNodeWithTag(AccountTestTags.SEND_CODE).assertIsEnabled()
    }
}
