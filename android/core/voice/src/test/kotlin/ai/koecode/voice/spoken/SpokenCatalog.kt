// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.spoken

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The catalog's area `spoken` as written, ../assets/texts/source/spoken.<lang>.arb (the test task passes the folder
 * as `koecode.spokenSources`), so the tests compare what the app reads from the generated table with the source, and
 * with the rule of assets/texts/README.md for a missing phrase.
 */
object SpokenCatalog {
    private val SOURCES: File by lazy {
        File(checkNotNull(System.getProperty("koecode.spokenSources")) { "koecode.spokenSources is not set: run the tests through Gradle" })
    }

    private fun arb(language: String): JsonObject = Json.parseToJsonElement(File(SOURCES, "spoken.$language.arb").readText()).jsonObject

    private val template: JsonObject by lazy { arb("en") }

    /** `@@x-languages` of spoken.en.arb: the voice's languages, in order. */
    val languages: List<String> by lazy { template.getValue("@@x-languages").jsonArray.map { it.jsonPrimitive.content } }

    /** The phrases' keys, as the English template has them. */
    val keys: List<String> by lazy { template.keys.filter { it.startsWith("spoken_") } }

    private val phrases: Map<String, Map<String, String>> by lazy {
        languages.associateWith { language ->
            arb(language).filter { (key, value) -> key.startsWith("spoken_") && value is JsonPrimitive }
                .mapValues { it.value.jsonPrimitive.content }
        }
    }

    /**
     * The phrase [key] in [language] by the README's rule: the language's own, else the phrase's `x-fallback`, else
     * the English; a code outside the voice's languages says the same as a language that lacks the phrase.
     */
    fun expected(key: String, language: String): String =
        phrases[language]?.get(key)
            ?: template["@$key"]?.jsonObject?.get("x-fallback")?.jsonPrimitive?.content
            ?: template.getValue(key).jsonPrimitive.content

    /** `@@x-words` of [language], or null when it has none: affirmative, negative, always. */
    fun words(language: String): SpokenWords? {
        val words = arb(language)["@@x-words"]?.jsonObject ?: return null
        fun list(name: String) = words[name]?.jsonArray?.map { it.jsonPrimitive.content }.orEmpty()
        return SpokenWords(list("affirmative"), list("negative"), list("always"))
    }

    /** Every number word of every language, with the number it names. */
    fun numbers(): Map<String, Int> = languages.flatMap { language ->
        val numbers = arb(language)["@@x-words"]?.jsonObject?.get("numbers")?.jsonObject ?: return@flatMap emptyList()
        numbers.flatMap { (number, words) -> words.jsonArray.map { it.jsonPrimitive.content to number.toInt() } }
    }.toMap()
}
