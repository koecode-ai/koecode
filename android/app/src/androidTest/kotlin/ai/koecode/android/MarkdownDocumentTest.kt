// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.chat.AgentMarkdown
import ai.koecode.android.feature.chat.PeerMessage
import ai.koecode.koewire.ChatPeer
import ai.koecode.koewire.ChatPeerKind
import ai.koecode.state.chat.ChatEntry
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performScrollToIndex
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class MarkdownDocumentTest {
    @get:Rule val compose = createComposeRule()

    @Test fun appNoticeExpandsAndFoldsItsFormattedBody() {
        val text = "**Checkout**\n\n- Web\n- Android\n- Apple\n\nFinished"
        val peer = ChatPeer("notice", text, outgoing = false, peerKind = ChatPeerKind.App)
        // Distinguish the card's inherited content color from the document's text color.
        val scheme = darkColorScheme(onSurface = Color.Gray, onBackground = Color.White)
        compose.setContent {
            MaterialTheme(colorScheme = scheme) {
                PeerMessage(ChatEntry.Peer("id", "session", 1, 1, peer), Modifier)
            }
        }
        fun bodyColor(): Color {
            val node = compose.onNodeWithText("Checkout", substring = true, useUnmergedTree = true).fetchSemanticsNode()
            val layouts = mutableListOf<TextLayoutResult>()
            checkNotNull(node.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action).invoke(layouts)
            return layouts.single().layoutInput.style.color
        }
        UiWaits(compose).waitFor(hasText("Checkout", substring = true))
        val foldedColor = bodyColor()
        val end = compose.onNodeWithText("Finished")
        end.assertDoesNotExist()
        compose.onNode(hasClickAction()).performClick()
        end.assertIsDisplayed()
        assertEquals(bodyColor(), foldedColor)
        compose.onNode(hasClickAction()).performClick()
        end.assertDoesNotExist()
    }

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
