// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

/** A file read for a viewer: the files' viewer, or an untracked file in the git diff. */
sealed interface ReadFile {
    /** A text file, by lines (shown lazily), and the length of its longest line (the width of the sideways scroll). */
    data class Text(val lines: List<String>, val longest: Int) : ReadFile {
        companion object {
            /** The longest line kept: a longer one (minified code) is cut, so laying it out stays cheap. */
            const val MAX_COLUMNS = 8_000

            fun of(content: String): Text {
                val lines = content.removeSuffix("\n").lines().map { if (it.length > MAX_COLUMNS) it.take(MAX_COLUMNS) + "…" else it }
                return Text(lines, lines.maxOfOrNull { it.length } ?: 0)
            }
        }
    }

    /** An image's bytes, decoded by the screen, and the file's size. */
    class Image(val data: ByteArray, val bytes: Long) : ReadFile

    /** Not UTF-8: only its size. */
    data class Binary(val bytes: Long) : ReadFile

    /** Over the engine's limits: its size, when the engine tells it. */
    data class TooLarge(val bytes: Long?) : ReadFile

    /** It does not exist or cannot be read, or the engine answered a kind this version does not know. */
    data object Unreadable : ReadFile
}
