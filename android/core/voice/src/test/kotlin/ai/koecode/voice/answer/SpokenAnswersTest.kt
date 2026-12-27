// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.answer

import ai.koecode.voice.spoken.SpokenCatalog
import ai.koecode.voice.spoken.SpokenTable
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The spoken answers to permissions and questions, as the iPhone reads them (`VoiceLocalization`, `VoiceServicesAdapter`),
 * with the words of the catalog's area `spoken` (assets/texts), which the build generates into spoken.json.
 */
class SpokenAnswersTest {
    @Test
    fun `yes, no and always in the voice's language`() {
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("Sí.", "es"))
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("¡Vale, adelante!", "es"))
        assertEquals(PermissionWord.Negative, SpokenAnswers.detectPermissionResponse("No", "es"))
        assertEquals(PermissionWord.Always, SpokenAnswers.detectPermissionResponse("siempre", "es"))
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("por supuesto que sí", "es"))
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("Yes", "en"))
        assertEquals(PermissionWord.Always, SpokenAnswers.detectPermissionResponse("every time", "en"))
    }

    @Test
    fun `always wins over yes, and a single word must be a whole word`() {
        // «siempre» contains «si»: only whole words count, and «always» is checked first.
        assertEquals(PermissionWord.Always, SpokenAnswers.detectPermissionResponse("sí, siempre", "es"))
        assertTrue(!SpokenAnswers.isAffirmative("siempre", "es"))
        // «uno» contains «no»: not a negative.
        assertEquals(PermissionWord.None, SpokenAnswers.detectPermissionResponse("uno", "es"))
    }

    @Test
    fun `another language is the fallback, and a region or case in the language is ignored`() {
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("oui", "es"))
        assertEquals(PermissionWord.Negative, SpokenAnswers.detectPermissionResponse("cancel", "es-ES"))
        assertEquals(PermissionWord.Always, SpokenAnswers.detectPermissionResponse("siempre", "en_US"))
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("ja"))
        assertEquals(PermissionWord.None, SpokenAnswers.detectPermissionResponse("el tiempo está nublado", "es"))
    }

    @Test
    fun `a permission answer, with and without always on offer`() {
        assertEquals(PermissionReply.Granted(always = true), SpokenAnswers.interpretPermission("siempre", "es", allowAlways = true))
        // «Always» where it is not offered allows once, as on the iPhone.
        assertEquals(PermissionReply.Granted(always = false), SpokenAnswers.interpretPermission("siempre", "es", allowAlways = false))
        assertEquals(PermissionReply.Granted(always = false), SpokenAnswers.interpretPermission("permitir", "es", allowAlways = true))
        assertEquals(PermissionReply.Denied, SpokenAnswers.interpretPermission("cancela", "es", allowAlways = true))
        assertEquals(PermissionReply.NotUnderstood, SpokenAnswers.interpretPermission("¿qué?", "es", allowAlways = true))
    }

    @Test
    fun `an option by digit, by number word, inside a sentence, or by its label`() {
        val labels = listOf("Rojo", "Verde", "Azul")
        assertEquals(0, SpokenAnswers.matchOptionLabel("1", labels))
        assertEquals(1, SpokenAnswers.matchOptionLabel("Dos.", labels))
        assertEquals(2, SpokenAnswers.matchOptionLabel("la tres", labels))
        assertEquals(1, SpokenAnswers.matchOptionLabel("number two", labels))
        assertEquals(2, SpokenAnswers.matchOptionLabel("azul", labels))
        assertEquals(0, SpokenAnswers.matchOptionLabel("el rojo, por favor", labels))
        // The text inside a label also matches it.
        assertEquals(1, SpokenAnswers.matchOptionLabel("verd", labels))
    }

    @Test
    fun `a number out of range or nothing known is no option`() {
        val labels = listOf("Rojo", "Verde")
        assertNull(SpokenAnswers.matchOptionLabel("cinco", labels))
        assertNull(SpokenAnswers.matchOptionLabel("0", labels))
        assertNull(SpokenAnswers.matchOptionLabel("  ¿?  ", labels))
        assertNull(SpokenAnswers.matchOptionLabel("ninguno", labels))
    }

    @Test
    fun `spoken numbers in several languages`() {
        assertEquals(3, SpokenAnswers.parseSpokenNumber("tres"))
        assertEquals(4, SpokenAnswers.parseSpokenNumber("vier"))
        assertEquals(2, SpokenAnswers.parseSpokenNumber("два"))
        assertEquals(5, SpokenAnswers.parseSpokenNumber("五"))
        assertEquals(12, SpokenAnswers.parseSpokenNumber(" 12 "))
        assertNull(SpokenAnswers.parseSpokenNumber("seis"))
    }

    @Test
    fun `a question answer tries the option first, then no and yes`() {
        val labels = listOf("Sí, continúa", "No, para")
        // «uno» is option 1, never the «no» inside it.
        assertEquals(QuestionReply.Option(0), SpokenAnswers.interpretQuestion("uno", labels, "es", anyAnswered = false))
        // A label that contains «no» is still that option.
        assertEquals(QuestionReply.Option(1), SpokenAnswers.interpretQuestion("no, para", labels, "es", anyAnswered = false))
        assertEquals(QuestionReply.Cancel, SpokenAnswers.interpretQuestion("cancela", labels, "es", anyAnswered = false))
        // After a part was answered «no» no longer cancels the question.
        assertEquals(QuestionReply.NotUnderstood, SpokenAnswers.interpretQuestion("cancela", labels, "es", anyAnswered = true))
        // «Yes» with no option picks the first.
        assertEquals(QuestionReply.Option(0), SpokenAnswers.interpretQuestion("vale", listOf("Primero", "Segundo"), "es", anyAnswered = true))
        assertEquals(QuestionReply.NotUnderstood, SpokenAnswers.interpretQuestion("hmm", listOf("Primero", "Segundo"), "es", anyAnswered = false))
    }

    @Test
    fun `the question is read with its options numbered`() {
        assertEquals(
            "¿Qué color?\n\n1. Rojo.\n\n2. Verde.",
            SpokenAnswers.questionPrompt("¿Qué color?", listOf("Rojo", "Verde")),
        )
        // The agent's markdown goes, our numbers stay.
        assertEquals(
            "¿Qué base usamos?\n\n1. Postgres.\n\n2. sqlite3.",
            SpokenAnswers.questionPrompt("¿Qué **base** usamos?", listOf("*Postgres*", "`sqlite3`")),
        )
    }

    @Test
    fun `the vocabulary of a language holds its three kinds of answer`() {
        val words = SpokenAnswers.vocabulary("es-ES")
        assertTrue("siempre" in words && "no" in words && "sí" in words)
        assertTrue("always" in SpokenAnswers.vocabulary("xx"))
    }

    @Test
    fun `the words of each language asked are the catalog's, and a language without words hears the English`() {
        val english = checkNotNull(SpokenCatalog.words("en"))
        for (language in listOf("es", "fr", "ja", "en", "xx")) {
            val words = (if (language in SpokenCatalog.languages) SpokenCatalog.words(language) else null) ?: english
            assertEquals(words, SpokenTable.shared.words(language), language)
            assertEquals((words.always + words.negative + words.affirmative).distinct(), SpokenAnswers.vocabulary(language), language)
            words.always.forEach { assertEquals(PermissionWord.Always, SpokenAnswers.detectPermissionResponse(it, language), "$language «$it»") }
        }
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("oui", "fr"))
        assertEquals(PermissionWord.Negative, SpokenAnswers.detectPermissionResponse("いいえ", "ja"))
        assertEquals(PermissionWord.Negative, SpokenAnswers.detectPermissionResponse("cancel", "xx"))
        // A voice language without words of its own (Arabic) hears the English ones, then every other language's.
        assertEquals(PermissionWord.Affirmative, SpokenAnswers.detectPermissionResponse("yes", "ar"))
        assertEquals(PermissionWord.Negative, SpokenAnswers.detectPermissionResponse("nein", "ar"))
    }

    @Test
    fun `every language of the voice has the catalog's words, in the catalog's order, and so do the numbers`() {
        val table = SpokenTable.shared
        assertEquals(SpokenCatalog.languages, table.languages)
        for (language in SpokenCatalog.languages) {
            assertEquals(SpokenCatalog.words(language) != null, table.hasWords(language), language)
            SpokenCatalog.words(language)?.let { assertEquals(it, table.words(language), language) }
        }
        SpokenCatalog.numbers().forEach { (word, number) -> assertEquals(number, SpokenAnswers.parseSpokenNumber(word), word) }
    }
}
