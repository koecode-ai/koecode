// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.licenses

import android.content.res.AssetManager
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/**
 * KoeCode's license and the third-party software it ships, as Settings › Licencias shows them:
 * `assets/licenses/catalog.json`, with each license's text beside it (`assets/licenses/<id>.txt`).
 *
 * Every library of the release's classpath is named in some component's [LicensedComponent.artifacts];
 * LicenseCatalogTest fails the JVM tests when a new one is not. The names, notices and license texts are legal
 * data, kept as their authors wrote them (in English); what the screen says around them is localized.
 */
@Serializable
data class LicenseCatalog(val components: List<LicensedComponent>) {

    /** KoeCode itself, GPLv3: the screen shows it apart, with the link to its code. */
    val koecode: LicensedComponent
        get() = components.first { it.id == KOECODE }

    /** The third-party components, by name. */
    val thirdParty: List<LicensedComponent>
        get() = components.filter { it.id != KOECODE }.sortedBy { it.name.lowercase() }

    fun component(id: String): LicensedComponent? = components.firstOrNull { it.id == id }

    companion object {
        const val KOECODE = "koecode"
        const val FOLDER = "licenses"
        const val CATALOG = "$FOLDER/catalog.json"

        private val json = Json { ignoreUnknownKeys = true }
        private val SEPARATOR = Regex("""[=_-]{5,}""")

        fun parse(text: String): LicenseCatalog = json.decodeFromString(serializer(), text)

        fun load(assets: AssetManager): LicenseCatalog =
            parse(assets.open(CATALOG).bufferedReader().use { it.readText() })

        /** The full text of [component]'s license. */
        fun licenseText(assets: AssetManager, component: LicensedComponent): String =
            assets.open(component.licenseTextAsset).bufferedReader().use { it.readText() }

        /**
         * A license's [text] as paragraphs for a phone's width: blank lines split them, and the lines of a
         * paragraph (wrapped at ~72 columns in the file) are joined with spaces. A line that starts a bullet
         * (`*`, `-`) keeps its own line, and a separator line (`=====`) is dropped.
         */
        fun paragraphs(text: String): List<String> =
            text.replace("\r\n", "\n").split(Regex("""\n[ \t]*\n""")).mapNotNull { block ->
                val lines = block.lines().map { it.trim() }.filter { it.isNotEmpty() && !SEPARATOR.matches(it) }
                if (lines.isEmpty()) return@mapNotNull null
                buildString {
                    for (line in lines) {
                        if (isNotEmpty()) append(if (line.startsWith("* ") || line.startsWith("- ")) '\n' else ' ')
                        append(line)
                    }
                }
            }
    }
}

/**
 * One piece of software and its license.
 *
 * @property id stable identifier, for the route and the localized note.
 * @property license SPDX identifier (`Apache-2.0`, `MIT`, `GPL-3.0-or-later`, `CC-BY-4.0`…), or `Android-SDK-License` for the terms SPDX does not list (Google Play services).
 * @property notice its copyright and attribution, as the license asks to keep them.
 * @property licenseText the asset with the license's text, when it is not the generic one of [license]
 *   (`assets/licenses/<licenseText>.txt`).
 * @property artifacts what the release ships of it: `group:name` for a library, the Gradle path for a project
 *   (`:core:ui`). Empty for what comes inside another artifact (ONNX Runtime) or as a model file.
 */
@Serializable
data class LicensedComponent(
    val id: String,
    val name: String,
    val license: String,
    val url: String,
    val notice: String,
    val licenseText: String? = null,
    val artifacts: List<String> = emptyList(),
) {
    val licenseTextAsset: String
        get() = "${LicenseCatalog.FOLDER}/${licenseText ?: license}.txt"
}
