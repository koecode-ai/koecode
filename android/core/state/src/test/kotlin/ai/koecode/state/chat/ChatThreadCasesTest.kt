// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.chat

import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.KoeValue
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull

/**
 * The work thread's rule, [ChatThread.blocks], against the common table `assets/chat-thread/cases.json` (read where it
 * is, never copied): each case's KoeWire items become the chat's entries through [ChatEntry.from], the conversion the
 * live chat (`chat.upsert`) and the history (`chat.history`) use, and the rule gives the case's blocks.
 */
class ChatThreadCasesTest {
    private class Case(val name: String, val working: Boolean, val items: List<ChatItem>, val blocks: KoeValue)

    private fun table(): List<Case> {
        val path = System.getProperty("koecode.chatThreadCases") ?: error("koecode.chatThreadCases not set")
        val root = KoeJson.read(File(path).readText()).obj()
        assertEquals(KoeValue.Int(1), root["version"])
        return root.getValue("cases").arr().map { value ->
            val case = value.obj()
            Case(
                name = case.getValue("name").str(),
                working = (case.getValue("working") as KoeValue.Bool).value,
                items = case.getValue("items").arr().map { item ->
                    // The table leaves out `session_id` and `rev`: a reader fills any.
                    val fields = LinkedHashMap(item.obj())
                    fields.putIfAbsent("session_id", KoeValue.Str("6f9619ff-8b86-d011-b42d-00c04fc964ff"))
                    fields.putIfAbsent("rev", KoeValue.Int(1))
                    ChatItem.fromValue(KoeValue.Obj(fields))
                },
                blocks = case.getValue("blocks"),
            )
        }
    }

    private fun entries(case: Case): List<ChatEntry> = case.items.map { item ->
        assertNotNull(ChatEntry.from(item), "${case.name}: item ${item.id} has no entry")
    }

    @Test
    fun `the table has every case it had`() {
        val cases = table()
        // Removing a case fails here; adding one is a change every app's test takes in the same commit.
        assertEquals(CASE_COUNT, cases.size)
        assertEquals(cases.size, cases.map { it.name }.toSet().size, "a case named twice")
    }

    @Test
    fun `every case of the table gives its blocks`() {
        for (case in table()) {
            val blocks = ChatThread.blocks(entries(case), case.working)
            assertEquals(case.blocks, KoeValue.Arr(blocks.map(::value)), case.name)
        }
    }

    /** The blocks' and steps' ids are unique, so a view can key them (and its open steps) by id. */
    @Test
    fun `the blocks and steps of every case have unique ids`() {
        for (case in table()) {
            val blocks = ChatThread.blocks(entries(case), case.working)
            val ids = blocks.map { it.id } + blocks.filterIsInstance<ChatThreadBlock.Steps>().flatMap { block ->
                block.steps.map { it.id }
            }
            assertEquals(ids.size, ids.toSet().size, "${case.name}: $ids")
        }
    }

    /** A block as the table writes it. */
    private fun value(block: ChatThreadBlock): KoeValue = when (block) {
        is ChatThreadBlock.User -> item("user", block.id)
        is ChatThreadBlock.Text -> item("text", block.id)
        is ChatThreadBlock.Row -> item("row", block.id)
        is ChatThreadBlock.Permission -> obj(
            "block" to str("permission"),
            "item" to str(block.entry.id),
            "tool" to block.call?.let { str(it.id) },
        )
        is ChatThreadBlock.Meta -> obj(
            "block" to str("meta"),
            "start" to KoeValue.Int(block.start),
            "end" to KoeValue.Int(block.end),
            "steps" to KoeValue.Int(block.steps.toLong()),
            "working" to KoeValue.Bool(block.working),
            "thinking" to KoeValue.Bool(block.thinking),
        )
        is ChatThreadBlock.Steps -> obj(
            "block" to str("steps"),
            "steps" to KoeValue.Arr(block.steps.map(::value)),
        )
    }

    private fun value(step: ChatThreadStep): KoeValue = when (step) {
        is ChatThreadStep.Group -> obj(
            "step" to str("group"),
            "items" to KoeValue.Arr(step.calls.map { str(it.id) }),
            "reads" to KoeValue.Int(step.reads.toLong()),
            "searches" to KoeValue.Int(step.searches.size.toLong()),
        )
        is ChatThreadStep.Tool -> obj(
            "step" to str("tool"),
            "item" to str(step.call.id),
            "open" to KoeValue.Bool(step.opensByDefault),
            "permission" to step.permission?.let { str(it.id) },
        )
        is ChatThreadStep.Permission -> obj("step" to str("permission"), "item" to str(step.entry.id))
    }

    private fun item(block: String, id: String) = obj("block" to str(block), "item" to str(id))

    private fun str(text: String) = KoeValue.Str(text)

    private fun obj(vararg fields: Pair<String, KoeValue?>): KoeValue =
        KoeValue.Obj(fields.mapNotNull { (key, value) -> value?.let { key to it } }.toMap())

    private fun KoeValue.obj(): Map<String, KoeValue> = (this as KoeValue.Obj).value

    private fun KoeValue.arr(): List<KoeValue> = (this as KoeValue.Arr).value

    private fun KoeValue.str(): String = (this as KoeValue.Str).value

    private companion object {
        /** How many cases the table has. */
        const val CASE_COUNT = 28
    }
}
