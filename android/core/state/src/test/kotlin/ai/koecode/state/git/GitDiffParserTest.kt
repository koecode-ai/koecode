// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.git

import ai.koecode.koewire.DiffHunk
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The raw `git diff` of `git.changes` as files and hunks, as the iPad parses it. */
class GitDiffParserTest {

    @Test
    fun `a modified file gives its hunks, its counts, and skips the no-newline marker`() {
        val output = """
            diff --git a/src/a.go b/src/a.go
            index 1111111..2222222 100644
            --- a/src/a.go
            +++ b/src/a.go
            @@ -1,3 +1,3 @@ package main
             package main
            -func a() {}
            +func a() { return }
            @@ -10 +10,2 @@
            -old
            +new
            +more
            \ No newline at end of file
        """.trimIndent() + "\n"

        val file = GitDiffParser.parse(output).single()
        assertEquals("src/a.go", file.path)
        assertNull(file.oldPath, "the same path is no rename")
        assertEquals(GitChangeKind.Modified, file.kind)
        assertEquals(false, file.diff.isNewFile)
        assertEquals(
            listOf(
                DiffHunk(oldStart = 1, oldLines = 3, newStart = 1, newLines = 3, lines = listOf(" package main", "-func a() {}", "+func a() { return }")),
                DiffHunk(oldStart = 10, oldLines = 1, newStart = 10, newLines = 2, lines = listOf("-old", "+new", "+more")),
            ),
            file.diff.hunks,
        )
        assertEquals(3, addedLines(file.diff.hunks))
        assertEquals(2, removedLines(file.diff.hunks))
        assertEquals("@@ -10,1 +10,2 @@", file.diff.hunks[1].header)
    }

    @Test
    fun `new, deleted, renamed, copied and binary files, one after another`() {
        val output = """
            diff --git a/new.txt b/new.txt
            new file mode 100644
            --- /dev/null
            +++ b/new.txt
            @@ -0,0 +1,2 @@
            +uno
            +dos
            diff --git a/gone.txt b/gone.txt
            deleted file mode 100644
            --- a/gone.txt
            +++ /dev/null
            @@ -1 +0,0 @@
            -adiós
            diff --git a/old name.md b/new name.md
            similarity index 100%
            rename from old name.md
            rename to new name.md
            diff --git a/a.txt b/b.txt
            similarity index 100%
            copy from a.txt
            copy to b.txt
            diff --git a/logo.png b/logo.png
            index 1111111..2222222 100644
            Binary files a/logo.png and b/logo.png differ
        """.trimIndent()

        val files = GitDiffParser.parse(output)
        assertEquals(listOf("new.txt", "gone.txt", "new name.md", "b.txt", "logo.png"), files.map { it.path })
        assertEquals(
            listOf(GitChangeKind.Added, GitChangeKind.Deleted, GitChangeKind.Renamed, GitChangeKind.Copied, GitChangeKind.Modified),
            files.map { it.kind },
        )
        assertTrue(files[0].diff.isNewFile)
        assertEquals(listOf("+uno", "+dos"), files[0].diff.hunks.single().lines)
        assertEquals(0L, files[1].diff.hunks.single().newLines)
        assertEquals("old name.md", files[2].oldPath, "the rename's old path, spaces and all")
        assertEquals("a.txt", files[3].oldPath)
        assertTrue(files[4].diff.hunks.isEmpty(), "a binary file has no hunks")
    }

    @Test
    fun `an empty context line is kept, the output's last newline is not a line, and no diff is no file`() {
        val output = "diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1,3 +1,3 @@\n uno\n\n-tres\n+cuatro\n"
        assertEquals(listOf(" uno", " ", "-tres", "+cuatro"), GitDiffParser.parse(output).single().diff.hunks.single().lines)
        assertEquals("mis notas.md", GitDiffParser.parse("diff --git a/mis notas.md b/mis notas.md\n@@ -1 +1 @@\n-a\n+b\n").single().path)
        assertEquals(emptyList(), GitDiffParser.parse(""))
        assertEquals(emptyList(), GitDiffParser.parse("diff --cc conflict.txt\n@@@ -1,1 -1,1 +1,1 @@@\n"))
    }
}
