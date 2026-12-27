// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class SentenceSplitterTest {
    private val splitter = SentenceSplitter()

    private fun split(text: String) = splitter.split(text)

    @Test
    fun splitsAtTheEndOfEachSentence() {
        assertEquals(
            listOf("He terminado.", "¿Quieres que lo pruebe?", "¡Vale!", "Sigo…", "Ya está."),
            split("He terminado. ¿Quieres que lo pruebe? ¡Vale! Sigo… Ya está."),
        )
    }

    @Test
    fun aTextWithoutTerminatorIsOneSentence() {
        assertEquals(listOf("Listo"), split("  Listo  "))
        assertEquals(emptyList(), split(""))
        assertEquals(emptyList(), split("  \n . \n"))
    }

    @Test
    fun numbersDoNotSplit() {
        assertEquals(
            listOf("Pi vale 3.14 y hay 1.000 ficheros.", "La versión 2.0.1 sale hoy."),
            split("Pi vale 3.14 y hay 1.000 ficheros. La versión 2.0.1 sale hoy."),
        )
        assertEquals(listOf("Son las 10.30.", "Vamos."), split("Son las 10.30. Vamos."))
        assertEquals(listOf("Mira koecode.ai, es la web."), split("Mira koecode.ai, es la web."))
    }

    @Test
    fun aSentenceCanStartWithANumber() {
        assertEquals(listOf("Hay tres errores.", "2 son de tipos."), split("Hay tres errores. 2 son de tipos."))
    }

    @Test
    fun abbreviationsDoNotSplit() {
        assertEquals(listOf("El Sr. García y la Dra. López llegan."), split("El Sr. García y la Dra. López llegan."))
        assertEquals(listOf("Usa un mapa, p. ej. Un HashMap."), split("Usa un mapa, p. ej. Un HashMap."))
        assertEquals(listOf("Viven en EE. UU. desde 2020."), split("Viven en EE. UU. desde 2020."))
        assertEquals(listOf("Use a map, e.g. A HashMap, i.e. Fast."), split("Use a map, e.g. A HashMap, i.e. Fast."))
        assertEquals(listOf("Lo escribió J. R. R. Tolkien."), split("Lo escribió J. R. R. Tolkien."))
        assertEquals(listOf("Mira la pág. 12 del manual."), split("Mira la pág. 12 del manual."))
    }

    @Test
    fun aPeriodBeforeALowercaseWordDoesNotSplit() {
        assertEquals(listOf("Quedamos a las 10 a. m. y luego comemos."), split("Quedamos a las 10 a. m. y luego comemos."))
    }

    @Test
    fun noInSpanishEndsTheSentence() {
        assertEquals(listOf("Te dije que no.", "Luego vemos."), split("Te dije que no. Luego vemos."))
    }

    @Test
    fun closingQuotesAndBracketsStayWithTheirSentence() {
        assertEquals(
            listOf("Dijo «hecho».", "(Todo bien.)", "\"Sí.\"", "Fin."),
            split("Dijo «hecho». (Todo bien.) \"Sí.\" Fin."),
        )
    }

    @Test
    fun openingMarksStartANewSentence() {
        assertEquals(listOf("Hecho.", "«Perfecto», dijo."), split("Hecho. «Perfecto», dijo."))
    }

    @Test
    fun lineBreaksSplitAndListNumbersStayWithTheirItem() {
        assertEquals(
            listOf("Pasos:", "1. Abre el fichero", "2. Guarda"),
            split("Pasos:\n1. Abre el fichero\n\n2. Guarda"),
        )
    }

    @Test
    fun aLongSentenceIsCutAtAPauseOrASpace() {
        val small = SentenceSplitter(maxChars = 40)
        val text = "Primero reviso los tests del módulo, después compilo la app entera y por último lo subo."
        val parts = small.split(text)
        assertTrue(parts.all { it.length <= 40 }, parts.toString())
        assertEquals("Primero reviso los tests del módulo,", parts.first())
        assertEquals(text, parts.joinToString(" "))

        val noPause = "a".repeat(30) + " " + "b".repeat(30)
        assertEquals(listOf("a".repeat(30), "b".repeat(30)), small.split(noPause))
        assertEquals(listOf("c".repeat(40), "c".repeat(10)), small.split("c".repeat(50)))
    }

    @Test
    fun maxCharsHasAFloor() {
        assertFailsWith<IllegalArgumentException> { SentenceSplitter(maxChars = 5) }
    }
}
