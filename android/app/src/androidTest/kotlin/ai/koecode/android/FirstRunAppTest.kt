// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.settings.OnboardingStep
import ai.koecode.testtags.OnboardingTestTags
import ai.koecode.testtags.SessionsTestTags
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The app without an engine paired and the first run not over: it starts on the welcome, not on the list. */
@RunWith(AndroidJUnit4::class)
class FirstRunAppTest {

    @get:Rule
    val compose = createEmptyComposeRule()

    private val context = InstrumentationRegistry.getInstrumentation().targetContext

    @Test
    fun aFreshInstallStartsOnTheWelcomeAndItsButtonOpensPairing() {
        val graph = context.appGraph
        FakeHosts.unpairAll(graph)
        runBlocking { graph.settings.setOnboardingStep(OnboardingStep.Welcome) }
        val activity = ActivityScenario.launch(MainActivity::class.java)
        try {
            val ui = UiWaits(compose)
            ui.waitForTag(OnboardingTestTags.WELCOME)
            assertTrue("no session list behind the welcome", !ui.exists(SessionsTestTags.EMPTY))
            ui.tap(OnboardingTestTags.START)
            ui.waitUntilGone(hasTestTag(OnboardingTestTags.WELCOME))
            ui.waitFor(hasText(context.getString(R.string.welcome_connect), substring = true))
            assertEquals(OnboardingStep.Pairing, runBlocking { graph.settings.onboardingStep.first() })
        } finally {
            activity.close()
            runBlocking { graph.settings.setOnboardingStep(OnboardingStep.Done) }
        }
    }
}
