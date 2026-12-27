// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.chat.AgentMarkdown
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performScrollToIndex
import org.junit.Rule
import org.junit.Test

class MarkdownDocumentTest {
    @get:Rule val compose = createComposeRule()

    @Test fun aLongDocumentComposesOnlyVisibleBlocks() {
        val source = (1..1000).joinToString("") { "# Section $it\n\n- [x] Done\n- Item\n\n" }
        val start = System.nanoTime()
        compose.setContent { AgentMarkdown(source, lazyDocument = true) }
        UiWaits(compose).waitFor(hasText("Section 1"))
        android.util.Log.i("MarkdownDocument", "5000 lines to first heading (ms): ${(System.nanoTime() - start) / 1_000_000}")
        compose.onNodeWithText("Section 1000").assertDoesNotExist()
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(1998)
        compose.onNodeWithText("Section 1000").assertIsDisplayed()
    }
}
