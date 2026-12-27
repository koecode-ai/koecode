// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.TestFixtures
import ai.koecode.android.text.AppStrings
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.SessionActivity
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * A block of auto mode says why (the denied tool's row). The values are the KoeWire fixture `chat.upsert@tool_denied`'s.
 */
class AutoModeBlockTest {
    private val es = AppStrings.spanishString
    private val ref = SessionRef("e1", "s")

    private fun state(vararg sessions: ai.koecode.koewire.Session, chats: Map<String, SessionChat> = emptyMap()) =
        ClientState(listOf(TestFixtures.engine("e1", sessions = sessions.toList(), chats = chats)))

    // --- The denied tool's row ----------------------------------------------------------------------

    private fun tool(state: ChatToolState, reason: String?) = ChatItem(
        id = "toolu_01DEPLOY", sessionId = "s", rev = 2, ts = 1_762_780_803_100, kind = ChatItemKind.Tool,
        tool = ChatTool(
            toolUseId = "toolu_01DEPLOY",
            name = "Bash",
            input = mapOf("command" to KoeValue.Str("./deploy.sh production")),
            state = state,
            denialReason = reason,
        ),
    )

    private fun shownReason(item: ChatItem): String? {
        // Live and from the wire (history): the reason survives both.
        val live = SessionChat().upsert(ChatEntry.from(item)!!)
        val history = SessionChat().upsertAll(listOf(ChatEntry.from(ChatItem.fromValue(item.toValue()))!!))
        val reasons = listOf(live, history).map { chat ->
            val page = ChatPageModel.of(state(TestFixtures.session("s"), chats = mapOf("s" to chat)), ref)!!
            toolDenialReason(page.entries.filterIsInstance<ChatEntry.Tool>().single().tool)
        }
        assertEquals(reasons[0], reasons[1])
        return reasons[0]
    }

    @Test
    fun `a denied tool shows the engine's reason verbatim`() {
        assertEquals("[Destructive or Unwanted Actions]", shownReason(tool(ChatToolState.Denied, "[Destructive or Unwanted Actions]")))
        // Never read as markdown nor trimmed into another text: what the classifier said.
        val markdown = "**Deploys** to `production` need\nthe user's word"
        assertEquals(markdown, shownReason(tool(ChatToolState.Denied, markdown)))
    }

    @Test
    fun `without a reason the row is as today`() {
        assertNull("no reason", shownReason(tool(ChatToolState.Denied, null)))
        assertNull("a blank reason", shownReason(tool(ChatToolState.Denied, "  ")))
        assertNull("a reason only counts on a denied call", shownReason(tool(ChatToolState.Failed, "[Destructive or Unwanted Actions]")))
    }

    @Test
    fun `the note's title is the iPhone's`() {
        assertEquals("Bloqueado por el modo automático del agente", es(R.string.tool_blocked_by_auto_mode))
        assertEquals("Blocked by the agent's automatic mode", AppStrings.englishString(R.string.tool_blocked_by_auto_mode))
    }

    // --- A permission's card ------------------------------------------------------------------------

    private fun page(pending: ai.koecode.koewire.PendingPermission) =
        ChatPageModel.of(state(TestFixtures.session("s", activity = SessionActivity.WaitingPermission, pending = pending)), ref)!!

    @Test
    fun `a permission offers always as the engine says`() {
        val card = page(TestFixtures.permission("Bash")).permission!!
        assertTrue(card.allowAlways)
        assertTrue("answered with permission.answer", card.canAnswer)
        assertFalse(page(TestFixtures.permission("Bash", allowAlways = false)).permission!!.allowAlways)
    }
}
