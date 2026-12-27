// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.common.*
import ai.koecode.android.feature.onboarding.OnboardingDoneScreen
import ai.koecode.android.feature.onboarding.WelcomeScreen
import ai.koecode.android.feature.onboarding.WelcomeSummary
import ai.koecode.android.connection.DiscoveredHost
import ai.koecode.android.feature.pairing.ChooseWay
import ai.koecode.android.feature.pairing.ConfirmLink
import ai.koecode.android.feature.pairing.PairingStep
import ai.koecode.testtags.PairingTestTags
import androidx.compose.foundation.layout.Column
import ai.koecode.testtags.OnboardingTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class FirstRunUiTest {

    @get:Rule
    val compose = createComposeRule()

    private val context = InstrumentationRegistry.getInstrumentation().targetContext

    @Test fun welcomeConfirmsByNameWithoutExposingConnectionDetails() {
        val link = PairingStep.ConfirmLink("Studio", "studio.local", "ABAB ABAB ABAB ABAB", remote = true)
        var confirmed = false
        compose.setContent {
            KoeCodeTheme(darkTheme = false) {
                Column { ConfirmLink(link, onConfirm = { confirmed = true }, onCancel = {}) }
            }
        }
        compose.onNodeWithText("Studio").assertIsDisplayed()
        compose.onNodeWithText(link.host, substring = true).assertDoesNotExist()
        compose.onNodeWithText(link.fingerprint, substring = true).assertDoesNotExist()
        compose.onNodeWithTag(PairingTestTags.CONFIRM_LINK).performClick()
        assertTrue(confirmed)
    }

    /** Google Play's payments policy: the address is only text, and nothing on the screen opens the web. */
    @Test
    fun choosingHowToPairOpensNoLink() {
        val opened = mutableListOf<String>()
        val links = object : UriHandler {
            override fun openUri(uri: String) { opened += uri }
        }
        var ways = 0
        compose.setContent {
            CompositionLocalProvider(LocalUriHandler provides links) {
                KoeCodeTheme(darkTheme = false) {
                    Column {
                        ChooseWay(listOf(DiscoveredHost("Studio", "studio.local", 8765)),
                            scan = { ways++ }, paste = { ways++ }, manual = { ways++ }, connect = { _, _ -> ways++ })
                    }
                }
            }
        }
        compose.onNodeWithText(context.getString(R.string.welcome_connect_download))
            .assertIsDisplayed()
            .assertHasNoClickAction()
            .assert(SemanticsMatcher.keyNotDefined(SemanticsProperties.Role))
            .performTouchInput { click() }
        val actions = compose.onAllNodes(hasClickAction())
        val count = actions.fetchSemanticsNodes().size
        repeat(count) { actions[it].performClick() }
        assertEquals("each action is a way to pair", 4, count)
        assertEquals("each action was one of the four ways", 4, ways)
        assertEquals("links opened", emptyList<String>(), opened)
    }

    @Test
    fun theWelcomeSaysWhatKoeCodeIsAndGoesOn() {
        var started = false
        compose.setContent { KoeCodeTheme(darkTheme = true) { WelcomeScreen(onStart = { started = true }) } }
        compose.onNodeWithTag(OnboardingTestTags.WELCOME).assertIsDisplayed()
        compose.onNodeWithTag(OnboardingTestTags.START).performClick()
        assertTrue("«Continue» goes on to pairing", started)
    }

    @Test
    fun theFinalPageNamesTheEngineAndTheVoiceTest() {
        var finished = false
        compose.setContent {
            KoeCodeTheme(darkTheme = true) { OnboardingDoneScreen(WelcomeSummary("Studio", false, false, false), previous = {}, onFinish = { finished = true }) }
        }
        compose.onNodeWithTag(OnboardingTestTags.FINAL_ENGINE, useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText("Studio").assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.welcome_summary_pending)).assertIsDisplayed()
        compose.onNodeWithTag(OnboardingTestTags.FINISH).performClick()
        assertTrue(finished)
    }
}
