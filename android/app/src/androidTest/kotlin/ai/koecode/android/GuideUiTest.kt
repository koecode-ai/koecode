// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.guide.GuideIndex
import ai.koecode.android.feature.guide.GuidePage
import ai.koecode.android.settings.AppVersion
import ai.koecode.android.settings.OnboardingStep
import ai.koecode.testtags.GuideTestTags
import ai.koecode.testtags.SettingsTestTags
import ai.koecode.testtags.WhatsNewTestTags
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performFirstLinkClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.text.LinkAnnotation
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource
import org.junit.runner.RunWith

/**
 * Settings › Help and About › User Guide and What's new, on an emulator or a device, with no host: the APK packages the generated guide's
 * pages, each page opens from Settings with no other platform's markup, a `koe-guide:` link opens its page, and
 * What's new shows the current version's notes.
 *
 *   ./gradlew connectedDebugAndroidTest   (or scripts/check.sh with KOECODE_CHECK_DEVICE=<serial>)
 */
@RunWith(AndroidJUnit4::class)
class GuideUiTest {

    @get:Rule(order = 0)
    val firstRunOver = object : ExternalResource() {
        override fun before() = runBlocking {
            val settings = InstrumentationRegistry.getInstrumentation().targetContext.appGraph.settings
            settings.setOnboardingStep(OnboardingStep.Done)
            settings.setWhatsNewLastSeen(AppVersion.parse(BuildConfig.VERSION_NAME)!!)
        }
    }

    @get:Rule(order = 1)
    val compose = createAndroidComposeRule<MainActivity>()

    private fun text(id: Int) = compose.activity.getString(id)

    private fun waitForTag(tag: String) = compose.waitUntil(UI_TIMEOUT_MS) {
        compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty()
    }

    private fun openSection(section: String) {
        // The first screen comes once the stored first-run step is read.
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasContentDescription(text(R.string.settings)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithContentDescription(text(R.string.settings), useUnmergedTree = true).performClick()
        waitForTag(SettingsTestTags.ABOUT)
        compose.onNodeWithTag(section).performScrollTo().performClick()
    }

    @Test
    fun sectionHelpOpensItsGuidePage() {
        openSection(SettingsTestTags.AGENTS)
        val label = compose.activity.getString(R.string.guide_open_page, text(R.string.agents_settings_title))
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(hasContentDescription(label)).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithContentDescription(label).performClick()
        waitForTag(GuideTestTags.PAGE)
        val page = checkNotNull(index.page(GuidePage.Agents))
        compose.onNode(hasText(page.title(text(R.string.content_language))) and !hasAnyAncestor(hasTestTag(GuideTestTags.PAGE))).assertIsDisplayed()
    }

    private fun openSettingsRow(tag: String) {
        openSection(SettingsTestTags.ABOUT)
        waitForTag(tag)
        compose.onNodeWithTag(tag).performScrollTo().performClick()
    }

    private val assets get() = InstrumentationRegistry.getInstrumentation().targetContext.assets

    private val index: GuideIndex get() = checkNotNull(GuideIndex.bundled(assets)) { "the app packages no guide index" }

    /** What the APK packages under guide/ is exactly what the generated index lists, in both languages. */
    @Test
    fun theApkPackagesTheIndexsPages() {
        val expected = index.pages.filter { it.body }
            .flatMap { page -> index.languages.map { GuidePage(page.id).path(it).removePrefix("${GuidePage.FOLDER}/") } }
            .plus(GuideIndex.PATH.removePrefix("${GuidePage.FOLDER}/")).toSortedSet()
        assertEquals(expected, assets.list(GuidePage.FOLDER).orEmpty().toSortedSet())
    }

    @Test
    fun everyGuidePageOpensFromSettings() {
        openSettingsRow(SettingsTestTags.GUIDE)
        waitForTag(GuideTestTags.SCREEN)
        for (section in index.sections) compose.onNodeWithTag(GuideTestTags.section(section.id)).performScrollTo()
        for (page in index.pages.filter { it.body }) {
            compose.onNodeWithTag(GuideTestTags.page(page.id)).performScrollTo().performClick()
            waitForTag(GuideTestTags.PAGE)
            // The page's text, read from the bundled Markdown, with no other platform's markup left.
            compose.waitUntil(UI_TIMEOUT_MS) {
                compose.onAllNodes(hasAnyAncestor(hasTestTag(GuideTestTags.PAGE)) and hasText("", substring = true)).fetchSemanticsNodes().isNotEmpty()
            }
            for (markup in listOf("sf:", "![](")) {
                assertTrue(
                    "«${page.id}» shows $markup",
                    compose.onAllNodes(hasAnyAncestor(hasTestTag(GuideTestTags.PAGE)) and hasText(markup, substring = true)).fetchSemanticsNodes().isEmpty(),
                )
            }
            compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
            waitForTag(GuideTestTags.SCREEN)
        }
    }

    /** A `koe-guide:` link in a page's text opens the page it names: the first link of the guide, in its order. */
    @Test
    fun aGuideLinkOpensItsPage() {
        val language = text(R.string.content_language)
        val linkPattern = Regex("""\[([^\]]+)]\((${Regex.escape(GuidePage.LINK_SCHEME)}[^)\s]+)\)""")
        val (from, link) = index.pages.filter { it.body }.firstNotNullOf { page ->
            val markdown = assets.open(GuidePage(page.id).path(language)).bufferedReader().use { it.readText() }
            linkPattern.find(markdown)?.let { page to it }
        }
        val (label, url) = link.destructured
        val to = index.page(checkNotNull(GuidePage.ofLink(url)))!!
        openSettingsRow(SettingsTestTags.GUIDE)
        waitForTag(GuideTestTags.SCREEN)
        compose.onNodeWithTag(GuideTestTags.page(from.id)).performScrollTo().performClick()
        waitForTag(GuideTestTags.PAGE)
        val paragraph = hasAnyAncestor(hasTestTag(GuideTestTags.PAGE)) and hasText(label.replace("**", ""), substring = true)
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(paragraph).fetchSemanticsNodes().isNotEmpty() }
        compose.onAllNodes(paragraph).onFirst().performScrollTo()
            .performFirstLinkClick { (it.item as? LinkAnnotation.Url)?.url == url }
        // The top bar names the page the link opened.
        val title = hasText(to.title(language)) and !hasAnyAncestor(hasTestTag(GuideTestTags.PAGE))
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(title).fetchSemanticsNodes().isNotEmpty() }
    }

    @Test
    fun whatsNewShowsTheCurrentVersionsNotes() {
        openSettingsRow(SettingsTestTags.WHATS_NEW)
        waitForTag(WhatsNewTestTags.SCREEN)
        val version = AppVersion.parse(BuildConfig.VERSION_NAME)!!.toString()
        waitForTag(WhatsNewTestTags.notes(version))
        compose.onNodeWithTag(WhatsNewTestTags.notes(version)).assertIsDisplayed()
        // Read from Settings, without «Continue».
        assertTrue(compose.onAllNodes(hasTestTag(WhatsNewTestTags.CONTINUE)).fetchSemanticsNodes().isEmpty())
    }
}
