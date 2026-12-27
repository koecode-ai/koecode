// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.voice.spoken.SpokenTable
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.w3c.dom.Element

/**
 * The app's texts as the tests over them read them (NoPurchaseTextsTest, NoAccountTextsTest): the table the build
 * generated from assets/texts ([AppStrings.APP_TEXTS]), as the app packages it, and the voice's phrases in every
 * language of the voice ([SpokenTable], the spoken.json :core:voice generates from assets/texts).
 */
internal object AppTexts {
    /** The folders of the app's texts: English and Spanish. */
    val FOLDERS = listOf("values", "values-es")

    /** The file of [folder] that holds the app's texts: the generated table. */
    fun files(folder: String): List<File> = listOf(File(AppStrings.APP_TEXTS, "$folder/strings.xml"))

    /** Every text of [folder] by resource name: strings, and each item of plurals and string arrays. */
    fun texts(folder: String): List<Pair<String, String>> = files(folder).flatMap(::texts)

    /** Every phrase the voice says, in each of its languages and for a language it does not have: «<lang>/<key>». */
    fun spoken(): List<Pair<String, String>> {
        val table = SpokenTable.shared
        return (table.languages + UNKNOWN_LANGUAGE).flatMap { language ->
            table.keys.map { key -> "$language/$key" to table.text(key, language) }
        }
    }

    /** A code the voice does not have, which says the catalog's fallback. */
    private const val UNKNOWN_LANGUAGE = "xx"

    private fun texts(file: File): List<Pair<String, String>> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file)
        val strings = document.getElementsByTagName("string").let { list ->
            (0 until list.length).map { list.item(it) as Element }.map { it.getAttribute("name") to it.textContent }
        }
        val items = document.getElementsByTagName("item").let { list ->
            (0 until list.length).map { list.item(it) as Element }
                .map { (it.parentNode as Element).getAttribute("name") + "[" + it.getAttribute("quantity") + "]" to it.textContent }
        }
        return strings + items
    }
}
