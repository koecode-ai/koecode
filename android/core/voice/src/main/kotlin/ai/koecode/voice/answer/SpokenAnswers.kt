// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.answer

import ai.koecode.text.MarkdownText
import ai.koecode.voice.spoken.SpokenTable

/**
 * What a spoken answer to a permission says (Swift's `detectPermissionResponse` tuple): «always» is checked
 * first, then «no», then «yes».
 */
enum class PermissionWord { Always, Negative, Affirmative, None }

/** What to do with the answer to a permission prompt (Swift's `processPermissionTranscription`, permissions). */
sealed interface PermissionReply {
    /** Allow, once or always. «Always» on a permission that does not offer it allows once, as on the iPhone. */
    data class Granted(val always: Boolean) : PermissionReply

    data object Denied : PermissionReply

    /** Nothing recognisable: say «not understood» and the options again. */
    data object NotUnderstood : PermissionReply
}

/** What to do with the answer to a question (Swift's `processPermissionTranscription`, `AskUserQuestion`). */
sealed interface QuestionReply {
    /** Answer with the option at [index] (0-based). */
    data class Option(val index: Int) : QuestionReply

    /** Cancel the question: «no» said before any of its parts was answered. */
    data object Cancel : QuestionReply

    /** Nothing recognisable: read the question again. */
    data object NotUnderstood : QuestionReply
}

/**
 * The spoken answers to permissions and questions, translated from the iPhone (`VoiceLocalization`'s
 * `detectPermissionResponse` and `VoiceServicesAdapter`'s `matchOptionLabel` and `parseSpokenNumber`). The words
 * («yes», «cancel», «always», the numbers 1 to 5) are not here: they are the common catalog's, in
 * [SpokenTable]; how an answer is matched is this code. Pure: the language is the voice's ISO 639-1 code
 * («es», «en»…), and the words are what a recognizer may hear, not text shown to the user.
 */
object SpokenAnswers {
    /**
     * What [text] answers to a permission: first in [language] (always, then no, then yes), then in every
     * other voice language that has words, in the table's order.
     */
    fun detectPermissionResponse(text: String, language: String? = null): PermissionWord {
        val own = language?.let(::languageCode)
        if (own != null) classify(text, own)?.let { return it }
        val table = SpokenTable.shared
        for (code in table.languages) {
            if (code == own || !table.hasWords(code)) continue
            classify(text, code)?.let { return it }
        }
        return PermissionWord.None
    }

    private fun classify(text: String, language: String): PermissionWord? = when {
        isAlways(text, language) -> PermissionWord.Always
        isNegative(text, language) -> PermissionWord.Negative
        isAffirmative(text, language) -> PermissionWord.Affirmative
        else -> null
    }

    /** «Allow once» in [language], and never when it also says «always». */
    fun isAffirmative(text: String, language: String): Boolean =
        !isAlways(text, language) && matchesAny(text, SpokenTable.shared.words(language).affirmative)

    fun isNegative(text: String, language: String): Boolean = matchesAny(text, SpokenTable.shared.words(language).negative)

    fun isAlways(text: String, language: String): Boolean = matchesAny(text, SpokenTable.shared.words(language).always)

    /**
     * Every answer word of [language] (always, no, yes), to bias the recognizer while a permission waits
     * (`VoiceAudioSettings.permissionPhrases`).
     */
    fun vocabulary(language: String): List<String> = SpokenTable.shared.words(languageCode(language)).let { words ->
        (words.always + words.negative + words.affirmative).distinct()
    }

    /**
     * The answer to a permission prompt, as `processPermissionTranscription` reads it: «always» (allow once
     * when [allowAlways] is false), «no», «yes», or not understood.
     */
    fun interpretPermission(text: String, language: String?, allowAlways: Boolean): PermissionReply =
        when (detectPermissionResponse(text, language)) {
            PermissionWord.Always -> PermissionReply.Granted(always = allowAlways)
            PermissionWord.Negative -> PermissionReply.Denied
            PermissionWord.Affirmative -> PermissionReply.Granted(always = false)
            PermissionWord.None -> PermissionReply.NotUnderstood
        }

    /**
     * The answer to a question with [labels], as `processPermissionTranscription` reads it. The option comes
     * first (a number, a number word or its label), so «uno» is never the «no» inside it; then «no» cancels
     * while no part of the question was answered ([anyAnswered] false); then «yes» picks the first option.
     */
    fun interpretQuestion(text: String, labels: List<String>, language: String?, anyAnswered: Boolean): QuestionReply {
        matchOptionLabel(text, labels)?.let { return QuestionReply.Option(it) }
        val word = detectPermissionResponse(text, language)
        return when {
            word == PermissionWord.Negative && !anyAnswered -> QuestionReply.Cancel
            word == PermissionWord.Affirmative && labels.isNotEmpty() -> QuestionReply.Option(0)
            else -> QuestionReply.NotUnderstood
        }
    }

    /**
     * The 0-based index of the option [text] names, or null: a number (1-based) said alone or as one of its
     * words («el uno», «number two»), then a label equal to the text, inside it, or containing it.
     */
    fun matchOptionLabel(text: String, labels: List<String>): Int? {
        val normalized = text.lowercase().trim { it.isWhitespace() || it.isPunctuation() }
        if (normalized.isEmpty()) return null

        fun option(number: Int?): Int? = number?.takeIf { it in 1..labels.size }?.minus(1)

        option(parseSpokenNumber(normalized))?.let { return it }
        for (word in normalized.split(' ')) {
            val clean = word.trim { it.isPunctuation() }
            if (clean.isEmpty()) continue
            option(parseSpokenNumber(clean))?.let { return it }
        }
        labels.forEachIndexed { index, raw ->
            // As it was read: without its markdown («Usar **Postgres** 16» is said «usar postgres 16»).
            val label = MarkdownText.plain(raw).lowercase().trim { it.isPunctuation() }
            if (label.isEmpty()) return@forEachIndexed
            if (normalized == label || label in normalized || normalized in label) return index
        }
        return null
    }

    /** A spoken number: digits, or the words for 1–5 of every voice language. */
    fun parseSpokenNumber(text: String): Int? {
        val trimmed = text.trim()
        return trimmed.toIntOrNull() ?: SpokenTable.shared.number(trimmed)
    }

    /**
     * The question read aloud with its options numbered (Swift's `speakCurrentQuestion`):
     * «question\n\n1. A.\n\n2. B.». The agent's words lose their markdown ([MarkdownText.plain]); the numbers
     * are ours and stay.
     */
    fun questionPrompt(question: String, labels: List<String>): String =
        "${MarkdownText.plain(question)}\n\n" +
            labels.withIndex().joinToString(".\n\n") { (i, label) -> "${i + 1}. ${MarkdownText.plain(label)}" } + "."

    /** «es-ES», «es_ES» or «ES» → «es». */
    fun languageCode(language: String): String = language.substringBefore('-').substringBefore('_').lowercase()

    // Swift's `textMatchesKeyword`: a phrase («por supuesto») inside the text, a single word among its
    // words (so «siempre» is never «si»).
    private fun matchesAny(text: String, keywords: List<String>): Boolean {
        val normalized = text.lowercase().trim().trim { it.isPunctuation() }
        val textWords by lazy { normalized.split(WHITESPACE) }
        return keywords.any { keyword ->
            when {
                normalized == keyword -> true
                ' ' in keyword -> keyword in normalized
                else -> keyword in textWords
            }
        }
    }

    private val WHITESPACE = Regex("""\s""")

    /** Swift's `CharacterSet.punctuationCharacters`: the Unicode P* categories. */
    private fun Char.isPunctuation(): Boolean = when (category) {
        CharCategory.CONNECTOR_PUNCTUATION, CharCategory.DASH_PUNCTUATION, CharCategory.START_PUNCTUATION,
        CharCategory.END_PUNCTUATION, CharCategory.INITIAL_QUOTE_PUNCTUATION,
        CharCategory.FINAL_QUOTE_PUNCTUATION, CharCategory.OTHER_PUNCTUATION,
        -> true
        else -> false
    }
}
