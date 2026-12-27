// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.android.R
import ai.koecode.koewire.CatalogText
import ai.koecode.koewire.CatalogTextArgument
import ai.koecode.koewire.CatalogTextArgumentKind
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/**
 * The engine's texts as this build carries them: the table the build generated from assets/texts
 * (generate<Variant>EngineTexts, read through [AppStrings]), not a copy of the app's. Whether the catalog itself is
 * right (every code translated, each text with its code's arguments and no other) is `texts check`'s, in
 * assets/texts; what is left here is what only the app can test: that its build has a template for every code it
 * knows, in English and in Spanish, and that its renderer (EngineTextTemplates.kt, written by hand) puts each
 * argument of each code in its place.
 */
class EngineTextsCatalogTest {

    @Test
    fun everyKnownCodeHasItsTemplateInEnglishAndSpanish() {
        val problems = missing(CatalogText.knownCodes, LANGUAGES.mapValues { (_, folder) -> AppStrings.engineTexts(folder) })
        if (problems.isNotEmpty()) {
            fail("The engine's texts this build generated from assets/texts lack:\n" + problems.joinToString("\n") { "  $it" })
        }
        assertTrue("the generated table read from the wrong place: ${CatalogText.knownCodes.size} codes", CatalogText.knownCodes.size > 50)
    }

    @Test
    fun aMissingTemplateNamesTheLanguageAndTheCode() {
        val problems = missing(
            listOf("agent_not_found", "device_unpaired"),
            mapOf(
                "en" to mapOf("engine_text_agent_not_found" to "x", "engine_text_device_unpaired" to "y"),
                "es" to mapOf("engine_text_device_unpaired" to "z"),
            ),
        )
        assertEquals(listOf("es: no engine_text_agent_not_found for the code agent_not_found"), problems)
    }

    /**
     * Every code, in English with a different value for each argument, reads as texts.yaml's English template (the
     * engine's client carries it) with those values in their places, so two arguments swapped in
     * EngineTextTemplates.kt, or the wrong one, fail here, naming the code.
     */
    @Test
    fun everyCodeIsTheEnglishOfTextsYamlWithEachArgumentInItsPlace() {
        val wrong = CatalogText.arguments.mapNotNull { (code, args) ->
            val values = samples(args)
            val expected = values.fold(CatalogText.englishTemplates.getValue(code)) { template, (name, value) ->
                template.replace("{$name}", value.english)
            }
            val rendered = AppStrings.english.render(text(code, values))
            if (rendered == expected) null else "$code:\n    expected $expected\n    rendered $rendered"
        }
        if (wrong.isNotEmpty()) fail("Codes whose English does not put each argument in its place:\n" + wrong.joinToString("\n"))
    }

    /** In Spanish, every code shows each of its arguments, and no format marker is left. */
    @Test
    fun everyCodeInSpanishShowsEachArgument() {
        val wrong = CatalogText.arguments.mapNotNull { (code, args) ->
            val values = samples(args)
            val rendered = AppStrings.spanish.render(text(code, values))
            val lost = values.filter { (_, value) -> value.spanish !in rendered }.map { it.first }
            when {
                rendered == FALLBACK -> "$code: the English fallback, not its Spanish"
                MARKER.containsMatchIn(rendered) -> "$code: a format marker left in «$rendered»"
                lost.isNotEmpty() -> "$code: «$rendered» does not show $lost"
                else -> null
            }
        }
        if (wrong.isNotEmpty()) fail("Codes whose Spanish does not show each argument:\n" + wrong.joinToString("\n"))
    }

    private companion object {
        /** Language → its resources folder. */
        val LANGUAGES = mapOf("en" to "values", "es" to "values-es")
        const val PREFIX = "engine_text_"
        const val FALLBACK = "fallback"
        val MARKER = Regex("""%(\d+\$)?[sd]""")

        /** The codes without arguments, to nest in a `text` or `text_list` argument. */
        val plain: List<String> by lazy { CatalogText.arguments.filterValues { it.isEmpty() }.keys.sorted() }

        /** Every code of [codes] without its template in a language of [languages] (language → name → template). */
        fun missing(codes: List<String>, languages: Map<String, Map<String, String>>): List<String> =
            languages.flatMap { (language, entries) ->
                codes.sorted().filter { "$PREFIX$it" !in entries }.map { "$language: no $PREFIX$it for the code $it" }
            }

        /** An argument's value: as it goes on the wire, and as it reads in its place in English and in Spanish. */
        class Sample(val wire: KoeValue, val english: String, val spanish: String)

        fun samples(args: List<CatalogTextArgument>): List<Pair<String, Sample>> =
            args.mapIndexed { i, arg -> arg.name to sample(arg.kind, i) }

        fun text(code: String, values: List<Pair<String, Sample>>) =
            Text(code = code, args = values.associate { (name, value) -> name to value.wire }.ifEmpty { null }, text = FALLBACK)

        /** A value of [kind] for the [index]th argument of a code, different from the other arguments'. */
        fun sample(kind: CatalogTextArgumentKind, index: Int): Sample {
            val english = AppStrings.english
            val spanish = AppStrings.spanish
            return when (kind) {
                CatalogTextArgumentKind.STRING -> "arg${index + 1}".let { Sample(KoeValue.Str(it), it, it) }
                CatalogTextArgumentKind.INT -> (1_111L * (index + 1)).let { Sample(KoeValue.Int(it), it.toString(), it.toString()) }
                CatalogTextArgumentKind.DURATION_MS -> (1_000L * (index + 1)).let {
                    Sample(KoeValue.Int(it), english.format(EngineTextArg.Duration(it)), spanish.format(EngineTextArg.Duration(it)))
                }
                CatalogTextArgumentKind.TIME_MS -> (86_400_000L * (index + 1)).let {
                    Sample(KoeValue.Int(it), english.format(EngineTextArg.Time(it)), spanish.format(EngineTextArg.Time(it)))
                }
                CatalogTextArgumentKind.TEXT -> nested(plain[index]).let { Sample(it.wire, it.english, it.spanish) }
                CatalogTextArgumentKind.TEXT_LIST -> listOf(nested(plain[2 * index]), nested(plain[2 * index + 1])).let { list ->
                    Sample(
                        KoeValue.Arr(list.map { it.wire }),
                        list.joinToString(AppStrings.englishString(R.string.engine_list_separator)) { it.english },
                        list.joinToString(AppStrings.spanishString(R.string.engine_list_separator)) { it.spanish },
                    )
                }
            }
        }

        /** A text of the argumentless [code]: its English from texts.yaml, its Spanish from the generated table. */
        private fun nested(code: String): Sample = Sample(
            Text(code = code, text = FALLBACK).toValue(),
            CatalogText.englishTemplates.getValue(code),
            AppStrings.engineTexts("values-es").getValue("$PREFIX$code"),
        )
    }
}
