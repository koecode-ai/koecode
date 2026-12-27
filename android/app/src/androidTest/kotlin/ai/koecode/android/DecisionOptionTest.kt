// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.sessions.AnswerAttempt
import ai.koecode.android.feature.sessions.DecisionDetailSheet
import ai.koecode.android.feature.sessions.InboxItem
import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionKind
import ai.koecode.koewire.DecisionOption
import ai.koecode.koewire.DecisionStatus
import ai.koecode.koewire.DecisionUrgency
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.Density
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class DecisionOptionTest {
    @get:Rule val compose = createComposeRule()

    @Test fun deliveryKeepsOptionHeight() {
        val attempt = mutableStateOf<AnswerAttempt?>(null)
        val large = mutableStateOf(false)
        val decision = Decision(
            id = "d1", kind = DecisionKind.Decision, title = "Which payment provider should we use?",
            context = "Choose a provider for the checkout.", recommendation = 0,
            options = listOf(
                DecisionOption(label = "Stripe", detail = "Use the existing account"),
                DecisionOption(label = "Use a different payment provider for this project"),
            ),
            urgency = DecisionUrgency.Blocking, status = DecisionStatus.Open, createdAt = 10,
        )
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, if (large.value) 1.6f else 1f)) {
                KoeCodeTheme(darkTheme = false) {
                    DecisionDetailSheet(InboxItem("engine", decision, "Web", null, true, attempt.value), { _, _ -> }, {}, {})
                }
            }
        }
        fun heights() = decision.options.indices.map {
            compose.onNodeWithTag(SessionsTestTags.decisionOption(it)).fetchSemanticsNode().size.height
        }
        for (scaled in listOf(false, true)) {
            compose.runOnIdle {
                large.value = scaled
                attempt.value = null
            }
            val before = heights()
            for (index in decision.options.indices) {
                compose.runOnIdle { attempt.value = AnswerAttempt(index) }
                assertEquals(before, heights())
            }
            compose.runOnIdle { attempt.value = AnswerAttempt(0, failed = true) }
            assertTrue(heights().first() > before.first())
        }
    }
}
