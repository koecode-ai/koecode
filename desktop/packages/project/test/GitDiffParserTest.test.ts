/*
 * Android's `GitDiffParserTest` (android/core/state `git/GitDiffParserTest.kt`), every case with its name: the
 * raw `git diff` of `git.changes` as files and hunks, as the Mac and the iPhone parse it.
 *
 * What changes: Kotlin's `trimIndent()` is the `dedent` below, `DiffHunk.header` is `hunkHeader(hunk)`, the change
 * kinds are their letters, and a missing old path is `undefined`.
 */
import type { DiffHunk } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { GitChangeKind, GitDiffParser, addedLines, hunkHeader, removedLines } from "../src/index";

/** Kotlin's `trimIndent`: the common indentation off every line, and the first and last blank lines away. */
function dedent(text: string): string {
  const lines = text.split("\n");
  if (lines[0]!.trim() === "") lines.shift();
  if (lines[lines.length - 1]!.trim() === "") lines.pop();
  const indent = Math.min(...lines.filter((l) => l.trim() !== "").map((l) => l.length - l.trimStart().length));
  return lines.map((l) => l.slice(indent)).join("\n");
}

describe("GitDiffParserTest", () => {
  it("a modified file gives its hunks, its counts, and skips the no-newline marker", () => {
    const output = `${dedent(String.raw`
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
    `)}\n`;

    const files = GitDiffParser.parse(output);
    expect(files).toHaveLength(1);
    const file = files[0]!;
    expect(file.path).toBe("src/a.go");
    expect(file.oldPath, "the same path is no rename").toBeUndefined();
    expect(file.kind).toBe(GitChangeKind.Modified);
    expect(file.diff.isNewFile).toBe(false);
    expect(file.diff.hunks).toEqual<DiffHunk[]>([
      { oldStart: 1, oldLines: 3, newStart: 1, newLines: 3, lines: [" package main", "-func a() {}", "+func a() { return }"] },
      { oldStart: 10, oldLines: 1, newStart: 10, newLines: 2, lines: ["-old", "+new", "+more"] },
    ]);
    expect(addedLines(file.diff.hunks)).toBe(3);
    expect(removedLines(file.diff.hunks)).toBe(2);
    expect(hunkHeader(file.diff.hunks[1]!)).toBe("@@ -10,1 +10,2 @@");
  });

  it("new, deleted, renamed, copied and binary files, one after another", () => {
    const output = dedent(`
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
    `);

    const files = GitDiffParser.parse(output);
    expect(files.map((f) => f.path)).toEqual(["new.txt", "gone.txt", "new name.md", "b.txt", "logo.png"]);
    expect(files.map((f) => f.kind)).toEqual([GitChangeKind.Added, GitChangeKind.Deleted, GitChangeKind.Renamed, GitChangeKind.Copied, GitChangeKind.Modified]);
    expect(files[0]!.diff.isNewFile).toBe(true);
    expect(files[0]!.diff.hunks.map((h) => h.lines)).toEqual([["+uno", "+dos"]]);
    expect(files[1]!.diff.hunks).toHaveLength(1);
    expect(files[1]!.diff.hunks[0]!.newLines).toBe(0);
    expect(files[2]!.oldPath, "the rename's old path, spaces and all").toBe("old name.md");
    expect(files[3]!.oldPath).toBe("a.txt");
    expect(files[4]!.diff.hunks, "a binary file has no hunks").toEqual([]);
  });

  it("an empty context line is kept, the output's last newline is not a line, and no diff is no file", () => {
    const output = "diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1,3 +1,3 @@\n uno\n\n-tres\n+cuatro\n";
    expect(GitDiffParser.parse(output).map((f) => f.diff.hunks.map((h) => h.lines))).toEqual([[[" uno", " ", "-tres", "+cuatro"]]]);
    expect(GitDiffParser.parse("diff --git a/mis notas.md b/mis notas.md\n@@ -1 +1 @@\n-a\n+b\n").map((f) => f.path)).toEqual(["mis notas.md"]);
    expect(GitDiffParser.parse("")).toEqual([]);
    expect(GitDiffParser.parse("diff --cc conflict.txt\n@@@ -1,1 -1,1 +1,1 @@@\n")).toEqual([]);
  });
});
