// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.text

/**
 * The agent's markdown as plain text: what the voice reads of the agent's words and what the app shows on one line
 * (a row of the sessions list, a notification). One rule for both. Not
 * thread-bound; regexes compiled once.
 */
object MarkdownText {
    /**
     * [text] without its markdown, keeping every word:
     * - no `**`, `__`, `*`, `_` or `~~` around emphasis;
     * - no `#` before a heading, no bullet or number before a list item (nor its `[ ]`), no `>` before a quote;
     * - no backticks or code fences, the code kept;
     * - a link's or an image's text without its address;
     * - a table's cells joined by commas, its separator row and rule lines (`---`) gone.
     *
     * What is not markdown is left as it is: `snake_case`, `2 * 3`, a lone asterisk. Each line stays a line,
     * so the voice's `SentenceSplitter` still ends a sentence at a heading or an item.
     */
    fun plain(text: String): String {
        val code = mutableListOf<String>()
        val lines = mutableListOf<String>()
        var fence: String? = null
        for (line in text.split('\n')) {
            val marker = FENCE.matchEntire(line)?.groupValues?.let { it[1].ifEmpty { it[2] } }
            when {
                fence != null && marker != null && marker.startsWith(fence) -> fence = null
                fence != null -> lines += keep(line, code)
                marker != null -> fence = marker
                else -> plainLine(line, code)?.let(lines::add)
            }
        }
        return lines.joinToString("\n").replace(KEPT) { code[it.groupValues[1].toInt()] }
    }

    /** One line outside a code block without its markdown; null for a line that is only markup (a rule). */
    private fun plainLine(line: String, code: MutableList<String>): String? {
        if (RULE.matches(line) || TABLE_SEPARATOR.matches(line)) return null
        var out = CODE.replace(line) { keep(it.groupValues[2], code) }
        out = HEADING.replace(out, "$1")
        out = QUOTE.replace(out, "")
        out = ITEM.replace(out, "")
        if (TABLE_ROW.matches(out)) {
            out = out.trim().removePrefix("|").removeSuffix("|").split('|').map(String::trim).filter(String::isNotEmpty).joinToString(", ")
        }
        out = IMAGE.replace(out, "$1")
        out = LINK.replace(out, "$1")
        // Twice: emphasis inside emphasis («**muy _importante_**»).
        repeat(2) {
            out = STRONG.replace(out, "$2")
            out = STRIKE.replace(out, "$1")
            out = EMPHASIS_STAR.replace(out, "$1")
            out = EMPHASIS_UNDERSCORE.replace(out, "$1")
        }
        return out
    }

    /** [code] set aside, so nothing in it reads as markdown; [plain] puts it back at the end. */
    private fun keep(code: String, kept: MutableList<String>): String {
        kept += code
        return "\u0000${kept.size - 1}\u0000"
    }

    private val KEPT = Regex("\u0000(\\d+)\u0000")
    // A backtick fence's info string has no backtick (CommonMark): «```npm test```» is inline code, not a fence.
    private val FENCE = Regex("""\s*(?:(`{3,})[^`]*|(~{3,}).*)""")
    private val CODE = Regex("""(`+)(.+?)\1""")
    private val HEADING = Regex("""^\s{0,3}#{1,6}\s+(.*?)(\s+#+)?\s*$""")
    private val QUOTE = Regex("""^\s*(>\s?)+""")
    private val ITEM = Regex("""^\s*([-*+•]|\d{1,3}[.)])\s+(\[[ xX]]\s+)?""")
    private val RULE = Regex("""\s*([-*_])(\s*\1){2,}\s*""")
    private val TABLE_ROW = Regex("""\s*\|.*\|\s*""")
    private val TABLE_SEPARATOR = Regex("""\s*\|?(\s*:?-+:?\s*\|)+(\s*:?-+:?\s*)?\|?\s*""")
    private val IMAGE = Regex("""!\[([^\]]*)]\([^)]*\)""")
    private val LINK = Regex("""\[([^\]]+)]\((?:[^()]|\([^)]*\))*\)""")
    // Not inside a word, nor before an extension: «__init__.py», «2**10».
    private val STRONG = Regex("""(?<![\w*])(\*\*|__)(?=\S)(.+?)(?<=\S)\1(?![\w*]|\.\w)""")
    private val STRIKE = Regex("""~~(?=\S)(.+?)(?<=\S)~~""")
    // Not in a path or a glob either: «src/*.kt».
    private val EMPHASIS_STAR = Regex("""(?<![\w*/])\*(?=[^\s*/])([^*\n]*?[^\s*/])\*(?![\w*/]|\.\w)""")
    private val EMPHASIS_UNDERSCORE = Regex("""(?<![\w_])_(?=[^\s_])([^_\n]*?[^\s_])_(?![\w_]|\.\w)""")
}
