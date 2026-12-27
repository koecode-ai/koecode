// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/**
 * The `Text` fixtures (`rpc_result@error_detail*`): a detail with string and
 * int arguments, nested `text` and `text_list` arguments, and a code no
 * catalog has, read from the `.msgpack` and the `.json` alike.
 */
class TextTest {
    private val fixturesDir = File(System.getProperty("koewire.fixturesDir") ?: "../../../schema/koewire/fixtures").canonicalFile

    /** The error of fixture `rpc_result@<variant>`, the same from both files. */
    private fun error(variant: String): RpcError {
        val errors = listOf("msgpack", "json").map { ext ->
            val frame = Frame.decode(File(fixturesDir, "rpc_result@$variant.$ext").readBytes())
            val result = assertIs<RpcResult>(frame.message, "$variant.$ext")
            assertNotNull(result.error, "$variant.$ext: not an error answer")
        }
        assertEquals(errors[0], errors[1], "$variant: msgpack and json differ")
        return errors[0]
    }

    @Test
    fun detailWithStringAndInt() {
        val e = error("error_detail")
        assertEquals(RpcErrorCode.Unavailable, e.code)
        val d = assertNotNull(e.detail)
        assertEquals("agent_start_timeout", d.code)
        assertEquals("Codex did not start within 30 s.", d.text)
        assertEquals("Codex", d.argString("agent"))
        assertEquals(30L, d.argInt("seconds"))
        assertEquals(2, d.args?.size)
        // Another kind than the one asked for is only absent.
        assertNull(d.argInt("agent"))
        assertNull(d.argText("seconds"))
    }

    @Test
    fun nestedTextAndList() {
        val d = assertNotNull(error("error_detail_nested").detail)
        assertEquals("sample_missing", d.code)
        assertEquals(Text(code = "sample_design", text = "Design"), d.argText("item"))
        assertNull(d.argText("item")?.args, "absent args stay absent")
        val missing = assertNotNull(d.argTextList("missing"))
        assertEquals(listOf("sample_requirements", "sample_group"), missing.map { it.code })
        assertEquals("Requirements", missing[0].text)
        assertEquals("Entries of group #1", missing[1].text)
        assertEquals(1L, missing[1].argInt("group"))
        assertEquals(Text(code = "sample_breakdown", text = "Entries"), missing[1].argText("item"))

        // Built in Kotlin, the same text is the same value.
        val built = Text(
            code = d.code,
            args = mapOf(
                "item" to Text(code = "sample_design", text = "Design").toValue(),
                "missing" to listOf(
                    Text(code = "sample_requirements", text = "Requirements"),
                    Text(
                        code = "sample_group",
                        args = mapOf(
                            "item" to Text(code = "sample_breakdown", text = "Entries").toValue(),
                            "group" to KoeValue.Int(1),
                        ),
                        text = "Entries of group #1",
                    ),
                ).toListValue(),
            ),
            text = d.text,
        )
        assertEquals(built, d)
    }

    @Test
    fun unknownCodeKeepsItsArgsAndFallback() {
        val d = assertNotNull(error("error_detail_unknown").detail)
        assertEquals("update_error_from_a_newer_engine", d.code)
        assertEquals("Update 9.1.0 failed 3 times: a reason this client does not know", d.text)
        assertEquals(
            mapOf(
                "version" to KoeValue.Str("9.1.0"),
                "attempts" to KoeValue.Int(3),
                "since" to KoeValue.Int(1_763_030_400_000),
                "reason" to KoeValue.obj("code" to "update_reason_not_known_either", "text" to "a reason this client does not know"),
            ),
            d.args,
        )
        assertEquals("a reason this client does not know", d.argText("reason")?.text)
    }

    @Test
    fun errorWithoutDetail() {
        assertNull(error("error").detail)
    }
}
