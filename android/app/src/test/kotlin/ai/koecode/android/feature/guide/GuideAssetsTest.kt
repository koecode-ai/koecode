// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.guide

import ai.koecode.android.navigation.SettingsSection
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/**
 * The guide this build packages, as its generator wrote it (app/build.gradle.kts passes its folder as
 * `koecode.guide`): exactly the pages its index lists, in both languages, and nothing else; every page the app
 * opens and every `koe-guide:` link goes to a page of the index; every symbol has its icon; and none of the other
 * platforms' markup is left.
 */
class GuideAssetsTest {
    private val folder = File(
        checkNotNull(System.getProperty("koecode.guide")) { "koecode.guide is not set: run the tests through Gradle" },
    )

    private val index: GuideIndex by lazy { GuideIndex.parse(File(folder, "guide-index.json").readText()) }

    private fun bodies(): List<Pair<GuideIndex.Page, String>> = index.pages.filter { it.body }.flatMap { page ->
        index.languages.map { language -> page to GuidePage(page.id).path(language).removePrefix("${GuidePage.FOLDER}/") }
    }

    @Test
    fun theGuideIsAndroidsInBothLanguages() {
        assertEquals("android", index.target)
        assertEquals(listOf("en", "es"), index.languages)
        assertTrue("The index has no pages", index.pages.isNotEmpty())
        for (page in index.pages) for (language in index.languages) {
            assertTrue("«${page.id}» has no title in $language", page.title(language).isNotBlank() && language in page.title)
        }
    }

    @Test
    fun thePackagedPagesAreTheIndexs() {
        val expected = (bodies().map { it.second } + "guide-index.json").toSortedSet()
        val packaged = folder.list().orEmpty().toSortedSet()
        assertEquals("Pages packaged but not in the index", emptySet<String>(), packaged - expected)
        assertEquals("Pages of the index not packaged", emptySet<String>(), expected - packaged)
        for ((_, name) in bodies()) assertTrue("$name is empty", File(folder, name).readText().isNotBlank())
    }

    @Test
    fun theLinkedPagesExist() {
        val ids = index.pages.map { it.id }.toSet()
        for (page in GuidePage.linked) assertNotNull("The app opens «${page.id}», which the guide does not have", index.page(page))
        assertEquals("What's new has no text of its own", false, index.page(GuidePage.WhatsNew)?.body)
        val link = Regex("""\]\((${Regex.escape(GuidePage.LINK_SCHEME)}[^)\s]*)\)""")
        for ((_, name) in bodies()) for (match in link.findAll(File(folder, name).readText())) {
            val target = GuidePage.ofLink(match.groupValues[1])
            assertTrue("$name links to ${match.groupValues[1]}, which the guide does not have", target?.id in ids)
        }
        assertEquals(GuidePage.Plans, GuidePage.ofLink("koe-guide:plans"))
        assertEquals(null, GuidePage.ofLink("https://example.com"))
        assertEquals(null, GuidePage.ofLink("koe-guide:"))
    }

    /** The «?» of each Settings section opens the page about that section. */
    @Test
    fun everySettingsSectionOpensItsOwnPage() {
        val pages = SettingsSection.entries.associateWith { it.guidePage.id }
        assertEquals(
            mapOf(
                SettingsSection.General to "general",
                SettingsSection.Account to "account",
                SettingsSection.Connection to "engines",
                SettingsSection.Conversation to "conversation",
                SettingsSection.Notifications to "notifications",
                SettingsSection.Agents to "agents",
                SettingsSection.Mcp to "mcp",
                SettingsSection.About to "help",
            ),
            pages,
        )
        for (page in SettingsSection.entries.map { it.guidePage }) {
            assertTrue("The guide has no text for «${page.id}»", index.page(page)?.body == true)
        }
    }

    @Test
    fun everySymbolHasItsIcon() {
        for (page in index.pages) assertNotNull("No icon for «${page.symbol}» («${page.id}»)", GuideIcons.of(page.symbol))
    }

    @Test
    fun noOtherPlatformsMarkupIsLeft() {
        for ((_, name) in bodies()) {
            val text = File(folder, name).readText()
            assertFalse("$name has an SF Symbol (sf:)", text.contains("sf:"))
            assertFalse("$name has an image (![](…))", text.contains("![]("))
            assertFalse("$name has a block fence (:::)", text.lines().any { it.startsWith(":::") })
            assertFalse("$name speaks of «your Mac»", text.contains(Regex("""(?i)\b(your|tu) mac\b""")))
        }
    }
}
