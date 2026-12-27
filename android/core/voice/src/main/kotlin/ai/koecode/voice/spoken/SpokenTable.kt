// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.spoken

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * What the voice says and the words it understands, in every language of the voice: spoken.json, which the build
 * generates from the common catalog's area `spoken` (../assets/texts, README «The voice: `spoken`») into this
 * module's resources. The table is complete: the generator already applied the rule for a missing phrase, so a
 * phrase is `texts[language]`, or `fallback` for a language the voice does not have, and the words are
 * `words[language]`, or `fallbackWords`. Swift's `SpokenTable` reads the same table.
 *
 * The phrases are named by their literal key («spoken_permission_read»), as the catalog writes it.
 */
class SpokenTable(json: String) {
    private val root: JsonObject = Json.parseToJsonElement(json).jsonObject

    /** The voice's languages, in the catalog's order: the order in which the other languages' words are tried. */
    val languages: List<String> = root.getValue("languages").jsonArray.map { it.jsonPrimitive.content }

    private val fallback: Map<String, String> = strings(root.getValue("fallback").jsonObject)

    private val texts: Map<String, Map<String, String>> =
        root.getValue("texts").jsonObject.mapValues { (_, phrases) -> strings(phrases.jsonObject) }

    private val fallbackWords: SpokenWords = words(root.getValue("fallbackWords").jsonObject)

    private val words: Map<String, SpokenWords> =
        root.getValue("words").jsonObject.mapValues { (_, lists) -> words(lists.jsonObject) }

    /** The phrases' keys: every language has them all. */
    val keys: Set<String> get() = fallback.keys

    private val numbers: Map<String, Int> = root.getValue("numbers").jsonObject.mapValues { it.value.jsonPrimitive.int }

    /**
     * The phrase [key] in [language] (an ISO 639-1 code: «es», «en»…), with its `{name}` arguments filled from
     * [arguments]. A key the table lacks is a programming error: every key the code names is in the catalog.
     */
    fun text(key: String, language: String, arguments: Map<String, String> = emptyMap()): String {
        val template = (texts[language] ?: fallback)[key] ?: error("$key is not in spoken.json")
        return fill(template, arguments)
    }

    /** The words of [language]: its own, or the fallback's (the English) when it has none. */
    fun words(language: String): SpokenWords = words[language] ?: fallbackWords

    /** Whether [language] has words of its own. */
    fun hasWords(language: String): Boolean = language in words

    /** The number a spoken word names (1 to 5, in any language of the voice), or null. */
    fun number(word: String): Int? = numbers[word]

    companion object {
        /**
         * Where the build puts the table (GenerateSpokenTable.FOLDER): an absolute path, since R8 may move this class
         * to another package.
         */
        const val RESOURCE = "/ai/koecode/voice/spoken/spoken.json"

        /** The table the build generated, read once. */
        val shared: SpokenTable by lazy {
            val stream = checkNotNull(SpokenTable::class.java.getResourceAsStream(RESOURCE)) {
                "$RESOURCE is not among the resources: core/voice's build generates it from assets/texts"
            }
            SpokenTable(stream.use { it.readBytes().toString(Charsets.UTF_8) })
        }

        /**
         * Replaces each `{name}` of [template] with its argument, in one pass, so an argument that holds braces is
         * said as it is. A name without an argument stays as written.
         */
        fun fill(template: String, arguments: Map<String, String>): String {
            if (arguments.isEmpty() || '{' !in template) return template
            val out = StringBuilder()
            var rest = 0
            while (true) {
                val open = template.indexOf('{', rest)
                val close = if (open < 0) -1 else template.indexOf('}', open)
                if (close < 0) break
                out.append(template, rest, open)
                out.append(arguments[template.substring(open + 1, close)] ?: template.substring(open, close + 1))
                rest = close + 1
            }
            return out.append(template, rest, template.length).toString()
        }

        private fun strings(table: JsonObject): Map<String, String> = table.mapValues { it.value.jsonPrimitive.content }

        private fun words(lists: JsonObject): SpokenWords {
            fun list(name: String) = lists[name]?.jsonArray?.map { it.jsonPrimitive.content }.orEmpty()
            return SpokenWords(affirmative = list("affirmative"), negative = list("negative"), always = list("always"))
        }
    }
}

/** A language's words for answering a permission: allow once, cancel, allow for good. */
data class SpokenWords(val affirmative: List<String>, val negative: List<String>, val always: List<String>)
