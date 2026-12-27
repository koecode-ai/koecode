// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.android.R
import java.io.File
import java.time.ZoneOffset
import java.util.Locale
import javax.xml.parsers.DocumentBuilderFactory
import org.w3c.dom.Element

/**
 * The app's real strings for JVM tests, without Android: what `Resources.getString` gives for an id in English
 * (values/) or in Spanish (values-es/, falling back to values/ as Android does), and an [EngineTextRenderer] over
 * them. They are the ones the build packages, never a copy: the interface's and the engine's texts the build generated
 * from assets/texts (generate<Variant>Texts and generate<Variant>EngineTexts, whose outputs the test task passes as
 * `koecode.appTexts` and `koecode.engineTexts`). The voice's phrases are not resources: SpokenTable reads them.
 */
object AppStrings {
    /** The resources' root the build generated the interface's texts into: values/ and values-es/strings.xml. */
    val APP_TEXTS: File by lazy { generated("koecode.appTexts") }

    /** The resources' root the build generated the engine's texts into: values/ and values-es/engine_texts.xml. */
    val ENGINE_TEXTS: File by lazy { generated("koecode.engineTexts") }

    private fun generated(property: String): File {
        val path = checkNotNull(System.getProperty(property)) {
            "$property is not set: run the tests through Gradle, which generates the texts from assets/texts first"
        }
        return File(path)
    }

    /** `R.string`'s ids by name, to read a string of the real strings.xml by its id. */
    private val names: Map<Int, String> by lazy {
        R.string::class.java.fields.associate { it.getInt(null) to it.name }
    }

    /** `getString(id)` in English. */
    val englishString: (Int) -> String by lazy { lookup("values") }

    /** `getString(id)` in Spanish. */
    val spanishString: (Int) -> String by lazy { lookup("values-es") }

    /** Engine texts resolved in English. */
    internal val english: EngineTextRenderer by lazy { EngineTextRenderer(Locale.ENGLISH, ZoneOffset.UTC, englishString) }

    /** Engine texts resolved in Spanish. */
    internal val spanish: EngineTextRenderer by lazy { EngineTextRenderer(Locale.forLanguageTag("es-ES"), ZoneOffset.UTC, spanishString) }

    private fun lookup(folder: String): (Int) -> String {
        val strings = strings("values") + engineTexts("values") + strings(folder) + engineTexts(folder)
        return { id ->
            val name = names.getValue(id)
            strings[name] ?: error("$folder has no $name")
        }
    }

    /** The strings of [folder]'s generated strings.xml, as Resources.getString gives them (quotes and escapes resolved). */
    fun strings(folder: String): Map<String, String> = strings(File(APP_TEXTS, "$folder/strings.xml"))

    /**
     * The engine's texts the build generated for [folder] (`values` or `values-es`), engine_text_<code> → its
     * template, as Resources.getString gives them.
     */
    fun engineTexts(folder: String): Map<String, String> = strings(File(ENGINE_TEXTS, "$folder/engine_texts.xml"))

    private fun strings(file: File): Map<String, String> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file)
        val strings = document.getElementsByTagName("string")
        return (0 until strings.length).map { strings.item(it) as Element }
            .associate { it.getAttribute("name") to unescape(it.textContent) }
    }

    /** The items of the plural [name] in [folder]'s generated strings.xml, by quantity (`one`, `other`…). */
    fun plurals(folder: String, name: String): Map<String, String> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File(APP_TEXTS, "$folder/strings.xml"))
        val plurals = document.getElementsByTagName("plurals")
        val plural = (0 until plurals.length).map { plurals.item(it) as Element }.single { it.getAttribute("name") == name }
        val items = plural.getElementsByTagName("item")
        return (0 until items.length).map { items.item(it) as Element }
            .associate { it.getAttribute("quantity") to unescape(it.textContent) }
    }

    private fun unescape(raw: String): String {
        val quoted = raw.length >= 2 && raw.startsWith('"') && raw.endsWith('"')
        val value = if (quoted) raw.substring(1, raw.length - 1) else raw.trim()
        return value.replace(Regex("""\\(u[0-9a-fA-F]{4}|.)""")) { match ->
            when (val c = match.groupValues[1]) {
                "n" -> "\n"
                "t" -> "\t"
                else -> if (c.length == 5) c.substring(1).toInt(16).toChar().toString() else c
            }
        }
    }
}
