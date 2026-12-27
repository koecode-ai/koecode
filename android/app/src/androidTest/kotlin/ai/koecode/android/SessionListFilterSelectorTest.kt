// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.sessions.SessionListFilterSelector
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The list's view selector: the count of what waits is drawn whole. */
@RunWith(AndroidJUnit4::class)
class SessionListFilterSelectorTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun theCountsCapsuleIsWholeWithOneTwoAndThreeCharacters() {
        var count by mutableIntStateOf(1)
        compose.setContent {
            KoeCodeTheme(darkTheme = false) {
                Box(Modifier.background(MaterialTheme.colorScheme.surface).padding(8.dp)) {
                    SessionListFilterSelector(SessionListFilter.Inbox, onSelect = {}, waitingCount = count)
                }
            }
        }
        for (shown in listOf(1, 12, 100)) {
            count = shown
            compose.waitForIdle()
            // The capsule ends at the button's top right corner, and is as high as its text.
            val height = compose.onNodeWithTag(SessionsTestTags.WAITING_COUNT, useUnmergedTree = true).fetchSemanticsNode().size.height
            val button = compose.onNodeWithTag(SessionsTestTags.filter("inbox")).captureToImage().toPixelMap()
            // On the diagonal of its two right corners, well inside their curve.
            val inset = (height / 2f * 0.4f).toInt()
            val right = button.width - 1 - inset
            assertEquals("$shown, top right", SystemColor.Orange.light, button[right, inset])
            assertEquals("$shown, bottom right", SystemColor.Orange.light, button[right, height - 1 - inset])
        }
    }
}
