// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.settings.OnboardingStep
import ai.koecode.testtags.SessionsTestTags
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource
import org.junit.runner.RunWith

/**
 * The smoke test, on an emulator or a device: the app starts (Application, AppGraph, theme, navigation)
 * and, once the first run is over (FirstRunAppTest covers the first run), shows the empty session list with its
 * way to pair.
 *
 *   ./gradlew connectedDebugAndroidTest   (or scripts/check.sh with KOECODE_CHECK_DEVICE=<serial>)
 */
@RunWith(AndroidJUnit4::class)
class SmokeTest {

    /** The first run over, before the activity starts. */
    @get:Rule(order = 0)
    val firstRunOver = object : ExternalResource() {
        override fun before() = runBlocking {
            InstrumentationRegistry.getInstrumentation().targetContext.appGraph.settings.setOnboardingStep(OnboardingStep.Done)
            FakeHosts.markWhatsNewSeen(InstrumentationRegistry.getInstrumentation().targetContext.appGraph)
        }
    }

    @get:Rule(order = 1)
    val compose = createAndroidComposeRule<MainActivity>()

    @Test
    fun startsOnTheEmptySessionList() {
        // The first screen waits for the stored first-run step, read off the main thread, which Compose's idling
        // does not track: on a cold start the list can come a moment after the activity.
        compose.waitUntil(10_000) { compose.onAllNodes(hasTestTag(SessionsTestTags.EMPTY)).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag(SessionsTestTags.EMPTY).assertIsDisplayed()
        compose.onNodeWithText(compose.activity.getString(R.string.sessions_empty_message)).assertIsDisplayed()
        compose.onNodeWithTag(SessionsTestTags.PAIR).assertIsDisplayed()
    }
}
