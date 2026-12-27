// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

/** An app version, `MAJOR.MINOR.PATCH`; anything after a `-` (a build's suffix, such as `-minified`) is ignored. */
data class AppVersion(val major: Int, val minor: Int, val patch: Int) : Comparable<AppVersion> {
    override fun compareTo(other: AppVersion): Int = compareValuesBy(this, other, { it.major }, { it.minor }, { it.patch })

    override fun toString(): String = "$major.$minor.$patch"

    companion object {
        fun parse(text: String?): AppVersion? {
            val parts = text?.trim()?.substringBefore('-')?.split('.') ?: return null
            if (parts.size != 3) return null
            val numbers = parts.map { it.toIntOrNull()?.takeIf { n -> n >= 0 } ?: return null }
            return AppVersion(numbers[0], numbers[1], numbers[2])
        }
    }
}

/**
 * What the app shows after a launch: the notes of [show] (newest first; empty for nothing) and whether the current
 * version is stored as seen right away ([markSeen]). Notes that are shown are marked seen when they are shown.
 */
data class WhatsNewDecision(val show: List<AppVersion>, val markSeen: Boolean)

/**
 * When «What's new» shows, as on the iPhone: once after an update, never on a fresh install (the first run covers
 * it). The notes are bundled per version (`assets/whatsnew/whatsnew-<version>.<language>.md`).
 */
object WhatsNew {
    /** The most versions shown at once after skipping several updates. */
    const val MAX_SHOWN = 3

    /**
     * The decision at launch, from the version last seen ([lastSeen], null when none was ever stored), the app's
     * [current] version, whether this is a fresh install ([freshInstall]: the first run is not over) and the
     * versions that have notes ([withNotes]).
     *
     * - Fresh install, nothing seen: nothing shown, the current version stored.
     * - Nothing seen, the first run over (an update from a version without this rule): the newest notes up to the
     *   current version.
     * - Seen an older version: every version with notes after it, up to the current one, newest first, at most
     *   [MAX_SHOWN].
     * - Seen this version or a newer one (a downgrade): nothing, and nothing stored.
     *
     * When no version is left to show, the current one is stored as seen: versions without notes count as seen.
     */
    fun decide(lastSeen: AppVersion?, current: AppVersion, freshInstall: Boolean, withNotes: Collection<AppVersion>): WhatsNewDecision {
        if (lastSeen != null && lastSeen >= current) return WhatsNewDecision(emptyList(), markSeen = false)
        if (lastSeen == null && freshInstall) return WhatsNewDecision(emptyList(), markSeen = true)
        val upToCurrent = withNotes.filter { it <= current && (lastSeen == null || it > lastSeen) }.distinct().sortedDescending()
        val show = upToCurrent.take(if (lastSeen == null) 1 else MAX_SHOWN)
        return WhatsNewDecision(show, markSeen = show.isEmpty())
    }

    /** The version whose notes Settings › Help and About › What's new shows: the current one's, else the newest before it. */
    fun current(current: AppVersion, withNotes: Collection<AppVersion>): AppVersion? = withNotes.filter { it <= current }.maxOrNull()

    /** The folder of the notes in the app's assets. */
    const val FOLDER = "whatsnew"

    private val fileName = Regex("""whatsnew-(\d+\.\d+\.\d+)\.([a-z]{2})\.md""")

    /** The versions with notes, from the file names in [FOLDER] (each version in English at least). */
    fun versions(fileNames: Collection<String>): List<AppVersion> = fileNames
        .mapNotNull { name -> fileName.matchEntire(name)?.takeIf { it.groupValues[2] == FALLBACK_LANGUAGE } }
        .mapNotNull { AppVersion.parse(it.groupValues[1]) }
        .sortedDescending()

    /** The notes of [version] in [language], as a path in the assets. */
    fun path(version: AppVersion, language: String): String = "$FOLDER/whatsnew-$version.$language.md"

    /** The language a text falls back to when the app's language has none. */
    const val FALLBACK_LANGUAGE = "en"
}
