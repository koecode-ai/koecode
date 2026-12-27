// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.spoken

import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * What the voice says, read from the spoken.json the build generated, against the catalog's sources (assets/texts,
 * area `spoken`): the same phrases as Swift's `VoiceLocalization`, in every language of the voice and in one it
 * does not have.
 */
class SpokenTextTest {
    private val spoken = SpokenText()

    /** The languages the tests ask by name, and a code the voice does not have. */
    private val asked = listOf("es", "fr", "ja", "en", "xx")

    private val tools = listOf(
        "read" to "spoken_permission_read", "write" to "spoken_permission_write", "edit" to "spoken_permission_edit",
        "bash" to "spoken_permission_bash", "glob" to "spoken_permission_glob", "grep" to "spoken_permission_grep",
        "webfetch" to "spoken_permission_webfetch", "websearch" to "spoken_permission_websearch",
    )

    private fun expected(key: String, language: String, vararg arguments: Pair<String, String>): String =
        arguments.fold(SpokenCatalog.expected(key, language)) { text, (name, value) -> text.replace("{$name}", value) }

    @Test
    fun `each tool's request, with and without what it names, in each language asked`() {
        for (language in asked) {
            for ((tool, key) in tools) {
                assertEquals(expected(key, language), spoken.toolAction(tool, null, language), "$language $tool")
                assertEquals(expected(key, language), spoken.toolAction(tool, "", language), "$language $tool, empty detail")
                assertEquals(
                    expected("${key}_detail", language, "detail" to "src/main.kt"),
                    spoken.toolAction(tool.uppercase(), "src/main.kt", language),
                    "$language $tool with its detail",
                )
            }
            // A task has no detail; any other tool is said by its name.
            assertEquals(expected("spoken_permission_task", language), spoken.toolAction("Task", "x", language))
            assertEquals(expected("spoken_permission_other", language, "tool" to "mcp__x"), spoken.toolAction("mcp__x", null, language))
            assertEquals(
                expected("spoken_permission_other_detail", language, "tool" to "mcp__x", "detail" to "list"),
                spoken.toolAction("mcp__x", "list", language),
            )
        }
    }

    @Test
    fun `the request with its options, and the other phrases, in each language asked`() {
        for (language in asked) {
            val always = expected("spoken_permission_options_always", language)
            val once = expected("spoken_permission_options", language)
            assertEquals(always, spoken.permissionOptions(language, allowAlways = true))
            assertEquals(once, spoken.permissionOptions(language, allowAlways = false))
            assertEquals("${expected("spoken_permission_edit", language)} $always", spoken.permissionMessage("Edit", null, language, true))
            assertEquals(
                "${expected("spoken_permission_read_detail", language, "detail" to "a.txt")} $once",
                spoken.permissionMessage("Read", "a.txt", language, false),
            )
            assertEquals(expected("spoken_permission_not_understood", language, "options" to once), spoken.permissionNotUnderstood(language, false))
            assertEquals(expected("spoken_permission_not_understood", language, "options" to always), spoken.permissionNotUnderstood(language, true))
            assertEquals(expected("spoken_compacting_session", language), spoken.compactingSession(language))
            assertEquals(expected("spoken_speak_now", language), spoken.speakNow(language))
            assertEquals(expected("spoken_test_response", language, "text" to "hola"), spoken.testResponse("hola", language))
            assertEquals(expected("spoken_test_phrase", language), spoken.testPhrase(language))
        }
    }

    @Test
    fun `what the catalog says, word for word`() {
        assertEquals(
            "Necesito permiso para editar. Di: permitir, cancelar, o siempre.",
            spoken.permissionMessage("Edit", null, "es", allowAlways = true),
        )
        assertEquals("Necesito permiso para mcp__x. Di: permitir o cancelar.", spoken.permissionMessage("mcp__x", null, "es", false))
        assertEquals("Compactando sesión.", spoken.compactingSession("es"))
        assertEquals("J'ai besoin de permission pour modifier.", spoken.toolAction("edit", null, "fr"))
        assertEquals("Compactage de la session.", spoken.compactingSession("fr"))
        assertEquals("ファイルを編集する許可が必要です。", spoken.toolAction("edit", null, "ja"))
        assertEquals("I need permission to run. Say: allow, cancel, or always.", spoken.permissionMessage("Bash", null, "en", true))
        assertEquals("I didn't understand. Say: allow, cancel, or always.", spoken.permissionNotUnderstood("en", true))
        // A code the voice does not have says the English, but for the test phrase, whose English says «in English».
        assertEquals("I need permission to run. Say: allow, cancel, or always.", spoken.permissionMessage("Bash", null, "xx", true))
        assertEquals("1, 2, 3, 4, 5, 6, 7, 8, 9, 10.", spoken.testPhrase("xx"))
        assertEquals("Hello, this is a voice test in English.", spoken.testPhrase("en"))
    }

    @Test
    fun `every phrase of every language of the voice is the catalog's`() {
        val table = SpokenTable.shared
        assertEquals(SpokenCatalog.languages, table.languages)
        assertEquals(SpokenCatalog.keys.toSet(), table.keys)
        for (language in SpokenCatalog.languages + "xx") {
            for (key in SpokenCatalog.keys) {
                assertEquals(SpokenCatalog.expected(key, language), table.text(key, language), "$language $key")
            }
        }
    }

    @Test
    fun `arguments are filled by name, once`() {
        assertEquals("a {b} c", SpokenTable.fill("a {x} c", mapOf("x" to "{b}")))
        assertEquals("a {y} c", SpokenTable.fill("a {y} c", mapOf("x" to "z")))
        assertEquals("no braces", SpokenTable.fill("no braces", emptyMap()))
    }
}
