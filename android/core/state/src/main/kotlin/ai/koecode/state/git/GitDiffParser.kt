// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.git

import ai.koecode.koewire.Diff
import ai.koecode.koewire.DiffHunk

/** What git says happened to a file (the iPad's letters: A, M, D, R, C; U for untracked). */
enum class GitChangeKind(val letter: Char) {
    Added('A'),
    Modified('M'),
    Deleted('D'),
    Renamed('R'),
    Copied('C'),
    Untracked('U'),
}

/** One file of `git diff`: its path (and the old one when renamed), what happened, and its hunks as a KoeWire [Diff]. */
data class GitFileDiff(
    val path: String,
    val oldPath: String?,
    val kind: GitChangeKind,
    val diff: Diff,
)

/** The hunk's header as unified diff writes it: `@@ -old,count +new,count @@`. */
val DiffHunk.header: String get() = "@@ -$oldStart,$oldLines +$newStart,$newLines @@"

/** How many lines [hunks] add. */
fun addedLines(hunks: List<DiffHunk>): Int = hunks.sumOf { hunk -> hunk.lines.count { it.startsWith("+") } }

/** How many lines [hunks] remove. */
fun removedLines(hunks: List<DiffHunk>): Int = hunks.sumOf { hunk -> hunk.lines.count { it.startsWith("-") } }

/**
 * The raw output of `git diff` as files and hunks: the iPhone's `GitDiffParser` (adapted from
 * swifty-diff, MIT), ported. `git.changes` sends the diff unparsed (protocol/schema/koewire/rpc/git.changes.json), and
 * each client parses it. A binary file has no hunks; a combined diff (`diff --cc`, a merge conflict) is
 * skipped, as on the iPhone.
 */
object GitDiffParser {
    private val HUNK_HEADER = Regex("""@@\s*-([0-9]+),?([0-9]*)\s*\+([0-9]+),?([0-9]*)\s*@@""")
    private val FILE_HEADER = Regex("""^diff --git a/(.+) b/(.+)$""")

    fun parse(output: String): List<GitFileDiff> {
        val lines = output.split("\n")
        val files = mutableListOf<GitFileDiff>()
        var i = 0
        while (i < lines.size) {
            if (lines[i].startsWith("diff --git")) {
                val (file, next) = parseFile(lines, i)
                file?.let(files::add)
                i = next
            } else {
                i++
            }
        }
        return files
    }

    private fun parseFile(lines: List<String>, start: Int): Pair<GitFileDiff?, Int> {
        var i = start
        var path = ""
        var oldPath: String? = null
        var kind = GitChangeKind.Modified
        val hunks = mutableListOf<DiffHunk>()

        // "diff --git a/path b/path"; a path may have spaces (a rename's paths come again below).
        FILE_HEADER.find(lines[i])?.let { match ->
            oldPath = match.groupValues[1]
            path = match.groupValues[2]
        }
        i++
        while (i < lines.size) {
            val line = lines[i]
            when {
                line.startsWith("diff --git") -> break
                line.startsWith("new file mode") -> kind = GitChangeKind.Added
                line.startsWith("deleted file mode") -> kind = GitChangeKind.Deleted
                line.startsWith("rename from ") -> {
                    kind = GitChangeKind.Renamed
                    oldPath = line.removePrefix("rename from ")
                }
                line.startsWith("rename to ") -> path = line.removePrefix("rename to ")
                line.startsWith("copy from ") -> {
                    kind = GitChangeKind.Copied
                    oldPath = line.removePrefix("copy from ")
                }
                line.startsWith("copy to ") -> path = line.removePrefix("copy to ")
                line.startsWith("@@") -> {
                    val (hunk, next) = parseHunk(lines, i)
                    hunk?.let(hunks::add)
                    i = next
                    continue
                }
            }
            i++
        }
        if (path.isEmpty()) return null to i
        val diff = Diff(filePath = path, isNewFile = kind == GitChangeKind.Added, hunks = hunks)
        return GitFileDiff(path, oldPath?.takeIf { it != path }, kind, diff) to i
    }

    private fun parseHunk(lines: List<String>, start: Int): Pair<DiffHunk?, Int> {
        val match = HUNK_HEADER.find(lines[start]) ?: return null to start + 1
        val (oldStart, oldCount, newStart, newCount) = match.destructured
        var i = start + 1
        val body = mutableListOf<String>()
        while (i < lines.size) {
            val line = lines[i]
            if (line.startsWith("@@") || line.startsWith("diff --git")) break
            when {
                line.startsWith("+") || line.startsWith("-") || line.startsWith(" ") -> body += line
                // "\ No newline at end of file" is about the line before, not a line of the file.
                line.startsWith("\\") -> Unit
                // An empty line, or one an editor stripped of its leading space: context.
                else -> body += " $line"
            }
            i++
        }
        // The output's last newline leaves an empty last element, which is no line of the hunk.
        if (i == lines.size && body.lastOrNull() == " ") body.removeAt(body.lastIndex)
        val hunk = DiffHunk(
            oldStart = oldStart.toLong(),
            oldLines = oldCount.toLongOrNull() ?: 1,
            newStart = newStart.toLong(),
            newLines = newCount.toLongOrNull() ?: 1,
            lines = body,
        )
        return hunk to i
    }
}
