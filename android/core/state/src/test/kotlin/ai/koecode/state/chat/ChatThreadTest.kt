// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.chat

import ai.koecode.koewire.ChatUpsert
import ai.koecode.koewire.Frame
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The work thread's rule on what the common table does not hold (`assets/chat-thread`). */
class ChatThreadTest {
    private val dir = File(System.getProperty("koecode.koewire.fixturesDir") ?: error("koecode.koewire.fixturesDir not set"))

    private fun item(name: String) = (Frame.decode(File(dir, "chat.upsert@$name.msgpack").readBytes()).message as ChatUpsert).item

    @Test
    fun `a linked child replaces its launch and keeps a blocked call visible`() {
        val card = ChatEntry.from(item("subagent")) as ChatEntry.Subagent
        val tool = ChatEntry.from(item("tool_failed")) as ChatEntry.Tool
        val launch = tool.copy(tool = tool.tool.copy(toolUseId = card.subagent.toolUseId))
        val denied = ChatEntry.from(item("tool_denied")) as ChatEntry.Tool
        val blocked = denied.copy(tool = denied.tool.copy(agentId = card.subagent.agentId))
        val rows = ChatThread.blocks(listOf(launch, card, blocked), false).filterNot { it is ChatThreadBlock.Meta }
        assertEquals(listOf(card.id, blocked.id), rows.map { it.id })
    }

    @Test
    fun `child calls do not split the main steps or change their clock`() {
        val main = ChatEntry.from(item("tool_failed")) as ChatEntry.Tool
        val child = ChatEntry.from(item("tool_running")) as ChatEntry.Tool
        assertNotNull(child.tool.agentId)
        assertNull(main.tool.agentId)
        val card = assertNotNull(ChatEntry.from(item("subagent")))
        for (working in listOf(true, false)) {
            val rows = listOf(main, card)
            assertEquals(ChatThread.blocks(rows, working), ChatThread.blocks(rows + child, working))
            assertTrue(ChatThread.blocks(listOf(child), working).isEmpty())
        }
    }

    /**
     * The schema's `chat.upsert` fixtures with no kind, output, plan nor thought: the rule groups none of them and
     * opens none.
     */
    @Test
    fun `calls without a kind or an output are drawn plain, none grouped nor open`() {
        val names = listOf(
            "user", "user_delivered", "assistant", "tool_running", "tool_diff", "tool_auto_approved", "tool_failed",
            "tool_denied", "permission", "peer", "subagent", "status_session_started", "status_cancelled",
            "status_command_unsupported", "status_voice_ended", "error",
        )
        val entries = names.map { name ->
            val item = item(name)
            assertNull(item.tool?.kind, name)
            assertNull(item.tool?.output, name)
            assertNotNull(ChatEntry.from(item), name)
        }
        assertFalse(entries.any { it is ChatEntry.Thought || it is ChatEntry.Plan })

        val blocks = ChatThread.blocks(entries, working = false)
        val steps = blocks.filterIsInstance<ChatThreadBlock.Steps>().flatMap { it.steps }
        assertTrue(steps.none { it is ChatThreadStep.Group }, "nothing is grouped")
        val calls = steps.filterIsInstance<ChatThreadStep.Tool>()
        assertTrue(calls.isNotEmpty())
        assertTrue(calls.none { it.opensByDefault }, "nothing opens without the thread's data")
        // The two child calls belong to the subagent card.
        val drawn = blocks.flatMap { block ->
            when (block) {
                is ChatThreadBlock.Steps -> block.steps.flatMap { step ->
                    when (step) {
                        is ChatThreadStep.Group -> step.calls.map { it.id }
                        is ChatThreadStep.Tool -> listOfNotNull(step.call.id, step.permission?.id)
                        is ChatThreadStep.Permission -> listOf(step.entry.id)
                    }
                }
                is ChatThreadBlock.Permission -> listOfNotNull(block.entry.id, block.call?.id)
                is ChatThreadBlock.Meta -> emptyList()
                else -> listOf(block.id)
            }
        }
        val visible = names.zip(entries).filterNot { (name, _) -> name == "tool_running" || name == "tool_diff" }
        assertEquals(visible.map { (_, entry) -> entry.id }.toSet(), drawn.toSet())
    }
}
