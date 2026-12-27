// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.spoken

/**
 * The phrases the voice says, in a language of the voice (an ISO 639-1 code: «es», «en»…), from [table]: Swift's
 * `VoiceLocalization` phrases, with the same choice of phrase. Each phrase is named by its literal key of the
 * catalog's area `spoken`; the texts are only there.
 */
class SpokenText(private val table: SpokenTable = SpokenTable.shared) {
    /**
     * The whole permission request: what the agent asks for, then the answers on offer (Swift's
     * `permissionMessage`). [detail] is what the request names (a file, a command), if anything.
     */
    fun permissionMessage(tool: String, detail: String?, language: String, allowAlways: Boolean): String =
        "${toolAction(tool, detail, language)} ${permissionOptions(language, allowAlways)}"

    /**
     * What the agent asks for: its tool's phrase, with what the request names when it names something. A tool
     * without a phrase of its own is said by its name, as the agent gives it (Swift's `toolAction`).
     */
    fun toolAction(tool: String, detail: String?, language: String): String {
        val named = detail.orEmpty()
        fun pick(bare: String, withDetail: String): String =
            if (named.isEmpty()) table.text(bare, language) else table.text(withDetail, language, mapOf("detail" to named))
        return when (tool.lowercase()) {
            "read" -> pick("spoken_permission_read", "spoken_permission_read_detail")
            "write" -> pick("spoken_permission_write", "spoken_permission_write_detail")
            "edit" -> pick("spoken_permission_edit", "spoken_permission_edit_detail")
            "bash" -> pick("spoken_permission_bash", "spoken_permission_bash_detail")
            "glob" -> pick("spoken_permission_glob", "spoken_permission_glob_detail")
            "grep" -> pick("spoken_permission_grep", "spoken_permission_grep_detail")
            "webfetch" -> pick("spoken_permission_webfetch", "spoken_permission_webfetch_detail")
            "websearch" -> pick("spoken_permission_websearch", "spoken_permission_websearch_detail")
            "task" -> table.text("spoken_permission_task", language)
            else -> if (named.isEmpty()) {
                table.text("spoken_permission_other", language, mapOf("tool" to tool))
            } else {
                table.text("spoken_permission_other_detail", language, mapOf("tool" to tool, "detail" to named))
            }
        }
    }

    /** The answers on offer: with «always», or without it when it is not on offer. */
    fun permissionOptions(language: String, allowAlways: Boolean): String =
        table.text(if (allowAlways) "spoken_permission_options_always" else "spoken_permission_options", language)

    /** That the answer was not understood, and the options again. */
    fun permissionNotUnderstood(language: String, allowAlways: Boolean): String =
        table.text("spoken_permission_not_understood", language, mapOf("options" to permissionOptions(language, allowAlways)))

    /** That the agent compacts its conversation. */
    fun compactingSession(language: String): String = table.text("spoken_compacting_session", language)

    fun messageNotSent(language: String): String = table.text("spoken_message_not_sent", language)

    /** The voice test: the call to speak, what it heard read back, and the phrase that tries a voice. */
    fun speakNow(language: String): String = table.text("spoken_speak_now", language)

    fun testResponse(heard: String, language: String): String =
        table.text("spoken_test_response", language, mapOf("text" to heard))

    fun testPhrase(language: String): String = table.text("spoken_test_phrase", language)
}
