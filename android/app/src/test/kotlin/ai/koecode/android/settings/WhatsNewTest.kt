// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class WhatsNewTest {
    private fun v(text: String) = AppVersion.parse(text)!!

    private val notes = listOf("1.0.0", "1.1.0", "1.2.0", "1.3.0", "1.4.0").map(::v)

    @Test
    fun aFreshInstallShowsNothingAndStoresTheCurrentVersion() {
        val decision = WhatsNew.decide(lastSeen = null, current = v("1.4.0"), freshInstall = true, withNotes = notes)
        assertEquals(emptyList<AppVersion>(), decision.show)
        assertTrue(decision.markSeen)
    }

    @Test
    fun anUpdateShowsTheNewVersionsNotesOnce() {
        val decision = WhatsNew.decide(v("1.3.0"), v("1.4.0"), freshInstall = false, withNotes = notes)
        assertEquals(listOf(v("1.4.0")), decision.show)
        assertFalse(decision.markSeen)
        // Once seen, the next launch shows nothing.
        val next = WhatsNew.decide(v("1.4.0"), v("1.4.0"), freshInstall = false, withNotes = notes)
        assertEquals(emptyList<AppVersion>(), next.show)
        assertFalse(next.markSeen)
    }

    @Test
    fun skippingSeveralVersionsShowsAtMostTheLastThreeNewestFirst() {
        val decision = WhatsNew.decide(v("1.0.0"), v("1.4.0"), freshInstall = false, withNotes = notes)
        assertEquals(listOf(v("1.4.0"), v("1.3.0"), v("1.2.0")), decision.show)
    }

    @Test
    fun versionsAfterTheCurrentOneAreNotShown() {
        val decision = WhatsNew.decide(v("1.1.0"), v("1.2.0"), freshInstall = false, withNotes = notes)
        assertEquals(listOf(v("1.2.0")), decision.show)
    }

    @Test
    fun aVersionWithoutNotesShowsNothingAndIsMarkedSeen() {
        val decision = WhatsNew.decide(v("1.4.0"), v("1.4.1"), freshInstall = false, withNotes = notes)
        assertEquals(emptyList<AppVersion>(), decision.show)
        assertTrue(decision.markSeen)
    }

    @Test
    fun skippedVersionsWithoutNotesAreLeftOut() {
        val decision = WhatsNew.decide(v("1.2.0"), v("1.5.0"), freshInstall = false, withNotes = notes)
        assertEquals(listOf(v("1.4.0"), v("1.3.0")), decision.show)
    }

    @Test
    fun anUpdateFromBeforeTheRuleShowsOnlyTheNewestNotes() {
        val decision = WhatsNew.decide(lastSeen = null, current = v("1.4.0"), freshInstall = false, withNotes = notes)
        assertEquals(listOf(v("1.4.0")), decision.show)
    }

    @Test
    fun aDowngradeShowsNothingAndKeepsTheStoredVersion() {
        val decision = WhatsNew.decide(v("1.4.0"), v("1.3.0"), freshInstall = false, withNotes = notes)
        assertEquals(emptyList<AppVersion>(), decision.show)
        assertFalse(decision.markSeen)
    }

    @Test
    fun aSeenVersionIsNotShownEvenIfTheFirstRunIsNotOver() {
        val decision = WhatsNew.decide(v("1.3.0"), v("1.4.0"), freshInstall = true, withNotes = notes)
        assertEquals(listOf(v("1.4.0")), decision.show)
    }

    @Test
    fun settingsShowsTheCurrentVersionsNotesElseTheNewestBefore() {
        assertEquals(v("1.4.0"), WhatsNew.current(v("1.4.0"), notes))
        assertEquals(v("1.4.0"), WhatsNew.current(v("2.0.0"), notes))
        assertNull(WhatsNew.current(v("0.9.0"), notes))
    }

    @Test
    fun versionsParseAndCompareByNumber() {
        assertEquals(AppVersion(1, 10, 0), AppVersion.parse("1.10.0"))
        assertEquals(AppVersion(0, 1, 0), AppVersion.parse("0.1.0-minified"))
        assertTrue(v("1.10.0") > v("1.9.3"))
        assertNull(AppVersion.parse("1.2"))
        assertNull(AppVersion.parse("one.two.three"))
        assertNull(AppVersion.parse(null))
    }

    @Test
    fun theNotesAreFoundByTheirFileNames() {
        val names = listOf("whatsnew-1.2.0.en.md", "whatsnew-1.2.0.es.md", "whatsnew-1.10.0.en.md", "whatsnew-2.0.0.es.md", "README.md")
        assertEquals(listOf(v("1.10.0"), v("1.2.0")), WhatsNew.versions(names))
        assertEquals("whatsnew/whatsnew-1.2.0.es.md", WhatsNew.path(v("1.2.0"), "es"))
    }

    // The bundled texts: every version's notes in both languages (the guide's: GuideAssetsTest).

    private val assets = File("src/main/assets")

    @Test
    fun everyVersionsNotesComeInBothLanguages() {
        val names = File(assets, WhatsNew.FOLDER).list().orEmpty().toList()
        val versions = WhatsNew.versions(names)
        assertTrue("The app bundles no notes", versions.isNotEmpty())
        for (version in versions) for (language in LANGUAGES) {
            val file = File(assets, WhatsNew.path(version, language))
            assertTrue("Missing ${file.path}", file.isFile && file.readText().isNotBlank())
        }
        val current = AppVersion.parse(File("../gradle.properties").readLines().first { it.startsWith("koecode.versionName=") }.substringAfter('='))!!
        assertEquals("The current version has no notes", current, WhatsNew.current(current, versions))
    }

    private companion object {
        val LANGUAGES = listOf("en", "es")
    }
}
