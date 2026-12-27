// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

/**
 * Cuts a message into the sentences the TTS synthesizes one by one, so the first one sounds while the
 * next ones are synthesized (on the Pixel a long message took ~2 s to its first sound).
 *
 * A sentence ends at `.`, `!`, `?`, `…` (with the closing quotes and brackets after them) when what follows
 * is a space and then the start of a new sentence (a capital, a digit, `¿`, `¡`, an opening quote), or the
 * end of the text; and at every line break. A period does not end a sentence:
 * - inside a number or a name (`3.14`, `1.000`, `v2.0.1`, `koecode.ai`): no space follows;
 * - after an abbreviation (`Sr.`, `p. ej.`, `EE. UU.`, `e.g.`…) or a single letter (`J. R. R. Tolkien`);
 * - after the number of a list item (`1. Abre el fichero`);
 * - before a lowercase word (`10 a. m. y`).
 *
 * A sentence longer than [maxChars] is cut at its last comma, semicolon, colon or space before the limit,
 * so neither the engine's input limit nor the time to the first sound grow with it.
 */
class SentenceSplitter(private val maxChars: Int = DEFAULT_MAX_CHARS) {
    init {
        require(maxChars >= MIN_MAX_CHARS) { "maxChars $maxChars < $MIN_MAX_CHARS" }
    }

    fun split(text: String): List<String> {
        val out = mutableListOf<String>()
        for (line in text.split('\n')) splitLine(line, out)
        return out
    }

    private fun splitLine(line: String, out: MutableList<String>) {
        var start = 0
        var i = 0
        while (i < line.length) {
            if (line[i] !in TERMINATORS) {
                i++
                continue
            }
            var end = i + 1
            while (end < line.length && (line[end] in TERMINATORS || line[end] in CLOSERS)) end++
            if (endsSentence(line, start, i, end)) {
                add(line.substring(start, end), out)
                start = end
            }
            i = end
        }
        add(line.substring(start), out)
    }

    /** Whether the terminators at [at] (up to [end], closers included) end the sentence begun at [start]. */
    private fun endsSentence(line: String, start: Int, at: Int, end: Int): Boolean {
        var next = end
        while (next < line.length && line[next].isWhitespace()) next++
        if (next == line.length) return true
        if (next == end) return false // «3.14», «koecode.ai», «¿sí?»: no space after it.
        val first = line[next]
        if (!(first.isUpperCase() || first.isDigit() || first in OPENERS)) return false
        // Only a lone period can belong to an abbreviation: «?», «!» and «…» always end the sentence.
        if (line.substring(at, end).trimEnd(*CLOSERS.toCharArray()) != ".") return true
        // «1. Abre el fichero»: a list number is not a sentence.
        if (line.substring(start, at).trim().all { it.isDigit() }) return false
        var from = at
        while (from > 0 && (line[from - 1].isLetterOrDigit() || line[from - 1] == '.')) from--
        return !isAbbreviation(line.substring(from, at))
    }

    private fun isAbbreviation(word: String): Boolean = when {
        // «e.g.», «i.e.», «a.m.», «EE.UU.», «p.ej.»: short letter groups joined by periods.
        word.contains('.') -> word.split('.').all { part -> part.length in 1..2 && part.all { it.isLetter() } }
        // An initial: «J. R. R. Tolkien».
        word.length == 1 -> word[0].isLetter()
        else -> word.lowercase() in ABBREVIATIONS
    }

    private fun add(piece: String, out: MutableList<String>) {
        var rest = piece.trim()
        while (rest.length > maxChars) {
            val cut = cutPoint(rest)
            add(rest.substring(0, cut).trim(), out)
            rest = rest.substring(cut).trim()
        }
        if (rest.any { it.isLetterOrDigit() }) out += rest
    }

    /** Where to cut a [text] longer than [maxChars]: after the last pause, else the last space, else hard. */
    private fun cutPoint(text: String): Int {
        val window = text.substring(0, maxChars + 1)
        val pause = PAUSES.maxOf { window.lastIndexOf("$it ") }
        if (pause >= maxChars / 2) return pause + 1
        val space = window.lastIndexOf(' ')
        return if (space > 0) space else maxChars
    }

    companion object {
        /** Long enough for a normal sentence, short enough for a quick first sound. */
        const val DEFAULT_MAX_CHARS = 300
        const val MIN_MAX_CHARS = 20

        private const val TERMINATORS = ".!?…"
        private const val CLOSERS = "\"'”’»)]"
        private const val OPENERS = "¿¡\"'“‘«(["
        private val PAUSES = listOf(';', ':', ',')

        /** Abbreviations of Spanish and English that end in a period, lowercase and without inner dots. */
        val ABBREVIATIONS: Set<String> = setOf(
            // Spanish
            "sr", "sra", "srta", "sres", "dr", "dra", "dres", "d", "dña", "ud", "uds", "vd", "vds", "lic", "ing",
            "arq", "prof", "profa", "pág", "págs", "núm", "art", "cap", "fig", "vol", "tel", "av", "avda", "aprox",
            "ej", "admón", "dpto", "depto", "ee", "uu", "cía", "excmo", "excma", "ilmo", "ilma", "sto", "sta",
            "pp", "vid", "op", "cit", "máx", "mín",
            // English («no.» is left out: in Spanish it ends sentences)
            "mr", "mrs", "ms", "st", "jr", "vs", "approx", "dept", "est", "inc", "ltd", "co", "corp",
        )
    }
}
