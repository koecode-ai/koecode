// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.guide

import ai.koecode.android.settings.WhatsNew
import android.content.res.AssetManager
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.CallSplit
import androidx.compose.material.icons.automirrored.filled.HelpOutline
import androidx.compose.material.icons.automirrored.filled.MenuBook
import androidx.compose.material.icons.filled.AccountCircle
import androidx.compose.material.icons.filled.AccountTree
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.Build
import androidx.compose.material.icons.filled.CardGiftcard
import androidx.compose.material.icons.filled.Checklist
import androidx.compose.material.icons.filled.Computer
import androidx.compose.material.icons.filled.Devices
import androidx.compose.material.icons.filled.Extension
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.Forum
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Keyboard
import androidx.compose.material.icons.filled.Memory
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.Pets
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.SlowMotionVideo
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.filled.Storage
import androidx.compose.material.icons.filled.VerticalSplit
import androidx.compose.ui.graphics.vector.ImageVector
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/**
 * A page of the guide (Settings › Help and About › User Guide), by its id in the guide's one source (../assets/guide/source/index.json).
 * The pages, their titles, sections and symbols are not listed here: the build generates them for Android
 * (`guide generate -target android`) into the assets, `guide/guide-<id>.<language>.md` and `guide/guide-index.json`,
 * which [GuideIndex] reads. The constants are only the pages the app links to, and a test checks they exist.
 */
@JvmInline
value class GuidePage(val id: String) {
    /** The page's text in [language], as a path in the assets. */
    fun path(language: String): String = "$FOLDER/guide-$id.$language.md"

    companion object {
        const val FOLDER = "guide"

        /** The links of the guide's own text: `koe-guide:<id>`. */
        const val LINK_SCHEME = "koe-guide:"

        val Plans = GuidePage("plans")
        val Knowledge = GuidePage("knowledge")
        val Engines = GuidePage("engines")
        val Agents = GuidePage("agents")
        val Mcp = GuidePage("mcp")
        val General = GuidePage("general")
        val Account = GuidePage("account")
        val Conversation = GuidePage("conversation")
        val Notifications = GuidePage("notifications")
        val Help = GuidePage("help")

        /** The empty home's: «How voice works» and «What Koe can do». */
        val Voice = GuidePage("voice")
        val Koe = GuidePage("koe")

        /** The page whose place is What's new, not a text of its own (`"body": false`). */
        val WhatsNew = GuidePage("whats-new")

        /** Every page the app opens by its id (the «?» of the project screens, the home, What's new): each must be in the index. */
        val linked = listOf(Plans, Knowledge, Voice, Koe, WhatsNew, General, Account, Conversation, Notifications,
            Engines, Agents, Mcp, Help)

        /** The page a `koe-guide:<id>` link names, or null for any other address. */
        fun ofLink(uri: String): GuidePage? = uri.removePrefix(LINK_SCHEME).takeIf { it != uri && it.isNotBlank() }?.let(::GuidePage)
    }
}

/** The guide's index as the generator writes it for Android: its sections, in order, with their pages. */
@Serializable
data class GuideIndex(val target: String, val languages: List<String>, val sections: List<Section>) {
    @Serializable
    data class Section(val id: String, val title: Map<String, String>, val pages: List<Page>) {
        fun title(language: String): String = title.localized(language)
    }

    /** A page: [symbol] is an SF Symbol's name, the source's, which [GuideIcons] draws; [body] false: no text of its own. */
    @Serializable
    data class Page(val id: String, val title: Map<String, String>, val symbol: String, val body: Boolean = true) {
        val page: GuidePage get() = GuidePage(id)

        fun title(language: String): String = title.localized(language)
    }

    val pages: List<Page> get() = sections.flatMap { it.pages }

    fun page(page: GuidePage): Page? = pages.firstOrNull { it.id == page.id }

    companion object {
        const val PATH = "${GuidePage.FOLDER}/guide-index.json"

        private val json = Json { ignoreUnknownKeys = true }

        fun parse(text: String): GuideIndex = json.decodeFromString(serializer(), text)

        @Volatile
        private var bundled: GuideIndex? = null

        /** The index the app bundles; read once. Null only if the build packaged no guide. */
        fun bundled(assets: AssetManager): GuideIndex? = bundled ?: runCatching {
            assets.open(PATH).bufferedReader().use { parse(it.readText()) }
        }.getOrNull()?.also { bundled = it }
    }
}

private fun Map<String, String>.localized(language: String): String = get(language) ?: get(WhatsNew.FALLBACK_LANGUAGE).orEmpty()

/**
 * Android's drawing of the guide's symbols. The source names each page's icon with an SF Symbol (the Apple apps
 * draw it as it is); here each one has its Material icon, and a test checks every symbol of the index is here.
 */
object GuideIcons {
    private val icons: Map<String, ImageVector> = mapOf(
        "sparkles" to Icons.Filled.AutoAwesome,
        "info.circle" to Icons.Filled.Info,
        "star.circle" to Icons.Filled.Star,
        "waveform" to Icons.Filled.GraphicEq,
        "cpu" to Icons.Filled.Memory,
        "folder" to Icons.Filled.Folder,
        "rectangle.split.2x1" to Icons.Filled.VerticalSplit,
        "arrow.triangle.branch" to Icons.AutoMirrored.Filled.CallSplit,
        "checklist" to Icons.Filled.Checklist,
        "play.rectangle" to Icons.Filled.SlowMotionVideo,
        "books.vertical" to Icons.AutoMirrored.Filled.MenuBook,
        "puzzlepiece.extension" to Icons.Filled.Extension,
        "point.3.connected.trianglepath.dotted" to Icons.Filled.AccountTree,
        "internaldrive" to Icons.Filled.Storage,
        "bubble.left.and.bubble.right" to Icons.Filled.Forum,
        "pawprint" to Icons.Filled.Pets,
        "desktopcomputer" to Icons.Filled.Computer,
        "ipad.and.iphone" to Icons.Filled.Devices,
        "gearshape" to Icons.Filled.Settings,
        "person.crop.circle" to Icons.Filled.AccountCircle,
        "bell.badge" to Icons.Filled.Notifications,
        "questionmark.circle" to Icons.AutoMirrored.Filled.HelpOutline,
        "keyboard" to Icons.Filled.Keyboard,
        "wrench.and.screwdriver" to Icons.Filled.Build,
        "gift" to Icons.Filled.CardGiftcard,
    )

    fun of(symbol: String): ImageVector? = icons[symbol]
}

/** Bundled Markdown in the app's language ([language], the strings' `content_language`), else in English. */
internal object BundledText {
    fun read(assets: AssetManager, path: (String) -> String, language: String): String? =
        listOf(language, WhatsNew.FALLBACK_LANGUAGE).distinct().firstNotNullOfOrNull { lang ->
            runCatching { assets.open(path(lang)).bufferedReader().use { it.readText() } }.getOrNull()
        }
}
