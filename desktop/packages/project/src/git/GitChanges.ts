/*
 * What `git.changes` means to the app, from its raw output through {@link parseGitDiff}: the Git tab's two sections
 * (Android's `GitFile.sections`, `feature/git/GitModel.kt`) and a repository's summary for the status bar
 * (the Mac's `GitStatusSummary`, `apple/Shared/GitDiff/Models/GitDiffModels.swift`). Both come from the
 * same parsed files, so the summary's `+N −M` are the sums of the lines the view shows.
 */
import type { DiffHunk, GitChangesResult } from "@koecode/koewire";
import { GitChangeKind, addedLines, parseGitDiff, removedLines } from "./GitDiffParser";

/** One row of the Git tab: a file in «Preparados» (`staged`) or in «Cambios». */
export interface GitFile {
  readonly path: string;
  readonly oldPath: string | undefined;
  readonly kind: GitChangeKind;
  readonly staged: boolean;
  /** Its hunks; empty for an untracked file (its content is asked when it opens) or a binary one. */
  readonly hunks: readonly DiffHunk[];
}

/** The row's key: the same path can be in both sections. */
export function gitFileKey(file: Pick<GitFile, "path" | "staged">): string {
  return `${file.staged ? "staged" : "changes"}:${file.path}`;
}

/** The file's name and its folder ("" at the root), as the Mac's row shows them. */
export function gitFileName(path: string): { name: string; folder: string } {
  const slash = path.lastIndexOf("/");
  return slash < 0 ? { name: path, folder: "" } : { name: path.slice(slash + 1), folder: path.slice(0, slash) };
}

/** The Git tab's sections: «Preparados», and «Cambios» (unstaged, then untracked). */
export interface GitSections {
  readonly staged: readonly GitFile[];
  readonly changes: readonly GitFile[];
}

/** «Preparados» and «Cambios» from `git.changes`' raw output. */
export function gitSections(changes: GitChangesResult): GitSections {
  const parsed = (output: string, staged: boolean): GitFile[] =>
    parseGitDiff(output).map((f) => ({ path: f.path, oldPath: f.oldPath, kind: f.kind, staged, hunks: f.diff.hunks }));
  const untracked: GitFile[] = changes.untracked.map((path) => ({ path, oldPath: undefined, kind: GitChangeKind.Untracked, staged: false, hunks: [] }));
  return { staged: parsed(changes.stagedDiff, true), changes: [...parsed(changes.unstagedDiff, false), ...untracked] };
}

/** A repository's line in the session's status bar and row: its branch and how much its working tree differs from HEAD. */
export interface GitSummary {
  /** Undefined when git cannot tell (no commit yet) or before it is known. */
  readonly branch: string | undefined;
  readonly filesChanged: number;
  readonly additions: number;
  readonly deletions: number;
}

/**
 * The Mac's `GitStatusSummary(branch:changes:)`: a file both staged and unstaged counts once, its lines as the two
 * diffs add up (close to `git diff HEAD`, which the engine does not send); an untracked file counts as a file, not
 * by its lines.
 */
export function gitSummary(branch: string | undefined, sections: GitSections): GitSummary {
  const tracked = [...sections.staged, ...sections.changes.filter((f) => f.kind !== GitChangeKind.Untracked)];
  const untracked = sections.changes.filter((f) => f.kind === GitChangeKind.Untracked).length;
  return {
    branch,
    filesChanged: new Set(tracked.map((f) => f.path)).size + untracked,
    additions: tracked.reduce((sum, f) => sum + addedLines(f.hunks), 0),
    deletions: tracked.reduce((sum, f) => sum + removedLines(f.hunks), 0),
  };
}
