/*
 * The raw output of `git diff` as files and hunks, translated from Android's `GitDiffParser`
 * (android/core/state `git/GitDiffParser.kt`, itself the iPhone's, adapted from swifty-diff, MIT). `git.changes` sends
 * the diffs unparsed (protocol/schema/koewire/rpc/git.changes.json) and each client parses them. A binary file has no hunks; a
 * combined diff (`diff --cc`, a merge conflict) is skipped, as on the iPhone.
 */
import type { Diff, DiffHunk } from "@koecode/koewire";

/** What git says happened to a file (the Mac's letters: A, M, D, R, C; U for untracked). */
export const GitChangeKind = {
  Added: "A",
  Modified: "M",
  Deleted: "D",
  Renamed: "R",
  Copied: "C",
  Untracked: "U",
} as const;
export type GitChangeKind = (typeof GitChangeKind)[keyof typeof GitChangeKind];

/** One file of `git diff`: its path (and the old one when renamed or copied), what happened, and its hunks as a KoeWire {@link Diff}. */
export interface GitFileDiff {
  readonly path: string;
  readonly oldPath: string | undefined;
  readonly kind: GitChangeKind;
  readonly diff: Diff;
}

/** The hunk's header as unified diff writes it: `@@ -old,count +new,count @@`. */
export function hunkHeader(hunk: DiffHunk): string {
  return `@@ -${hunk.oldStart},${hunk.oldLines} +${hunk.newStart},${hunk.newLines} @@`;
}

/** How many lines `hunks` add. */
export function addedLines(hunks: readonly DiffHunk[]): number {
  return hunks.reduce((sum, hunk) => sum + hunk.lines.filter((line) => line.startsWith("+")).length, 0);
}

/** How many lines `hunks` remove. */
export function removedLines(hunks: readonly DiffHunk[]): number {
  return hunks.reduce((sum, hunk) => sum + hunk.lines.filter((line) => line.startsWith("-")).length, 0);
}

const HUNK_HEADER = /@@\s*-([0-9]+),?([0-9]*)\s*\+([0-9]+),?([0-9]*)\s*@@/;
const FILE_HEADER = /^diff --git a\/(.+) b\/(.+)$/;

function parseHunk(lines: readonly string[], start: number): [DiffHunk | undefined, number] {
  const match = HUNK_HEADER.exec(lines[start]!);
  if (match === null) return [undefined, start + 1];
  const [, oldStart, oldCount, newStart, newCount] = match as unknown as [string, string, string, string, string];
  let i = start + 1;
  const body: string[] = [];
  while (i < lines.length) {
    const line = lines[i]!;
    if (line.startsWith("@@") || line.startsWith("diff --git")) break;
    if (line.startsWith("+") || line.startsWith("-") || line.startsWith(" ")) body.push(line);
    // "\ No newline at end of file" is about the line before, not a line of the file.
    else if (line.startsWith("\\")) {
      /* skipped */
    }
    // An empty line, or one an editor stripped of its leading space: context.
    else body.push(` ${line}`);
    i++;
  }
  // The output's last newline leaves an empty last element, which is no line of the hunk.
  if (i === lines.length && body[body.length - 1] === " ") body.pop();
  const hunk: DiffHunk = {
    oldStart: Number(oldStart),
    oldLines: oldCount === "" ? 1 : Number(oldCount),
    newStart: Number(newStart),
    newLines: newCount === "" ? 1 : Number(newCount),
    lines: body,
  };
  return [hunk, i];
}

function parseFile(lines: readonly string[], start: number): [GitFileDiff | undefined, number] {
  let i = start;
  let path = "";
  let oldPath: string | undefined;
  let kind: GitChangeKind = GitChangeKind.Modified;
  const hunks: DiffHunk[] = [];

  // "diff --git a/path b/path"; a path may have spaces (a rename's paths come again below).
  const header = FILE_HEADER.exec(lines[i]!);
  if (header !== null) {
    oldPath = header[1];
    path = header[2]!;
  }
  i++;
  while (i < lines.length) {
    const line = lines[i]!;
    if (line.startsWith("diff --git")) break;
    if (line.startsWith("new file mode")) kind = GitChangeKind.Added;
    else if (line.startsWith("deleted file mode")) kind = GitChangeKind.Deleted;
    else if (line.startsWith("rename from ")) {
      kind = GitChangeKind.Renamed;
      oldPath = line.slice("rename from ".length);
    } else if (line.startsWith("rename to ")) path = line.slice("rename to ".length);
    else if (line.startsWith("copy from ")) {
      kind = GitChangeKind.Copied;
      oldPath = line.slice("copy from ".length);
    } else if (line.startsWith("copy to ")) path = line.slice("copy to ".length);
    else if (line.startsWith("@@")) {
      const [hunk, next] = parseHunk(lines, i);
      if (hunk !== undefined) hunks.push(hunk);
      i = next;
      continue;
    }
    i++;
  }
  if (path === "") return [undefined, i];
  const diff: Diff = { filePath: path, isNewFile: kind === GitChangeKind.Added, hunks };
  return [{ path, oldPath: oldPath !== path ? oldPath : undefined, kind, diff }, i];
}

/** The files of `output`, the raw text of `git diff`, in its order. */
export function parseGitDiff(output: string): GitFileDiff[] {
  const lines = output.split("\n");
  const files: GitFileDiff[] = [];
  let i = 0;
  while (i < lines.length) {
    if (lines[i]!.startsWith("diff --git")) {
      const [file, next] = parseFile(lines, i);
      if (file !== undefined) files.push(file);
      i = next;
    } else {
      i++;
    }
  }
  return files;
}

/** Android's `GitDiffParser` object, by its name. */
export const GitDiffParser = { parse: parseGitDiff } as const;
