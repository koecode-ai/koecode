/*
 * The Mac's scope of the Git tab (`GitDiffSplitView`'s «esta carpeta / todo el repo»): when the session's
 * folder is inside the repository (and is not its root), the tab shows only the changes under that folder unless the
 * user asks for the whole repository. The paths are relative to the repository, as `git.changes` gives them; the
 * folder and the root are absolute, as the session and `git.repos` give them (symbolic links not resolved, so a
 * prefix tells).
 */
import type { GitFile, GitSections } from "./GitChanges";

/**
 * The session's folder relative to the repository, with its final slash ("backend/"): the Mac's
 * `WorkspaceRepo.relativeScope(for:)`. Undefined when the folder is the root or not inside it.
 */
export function gitScopePrefix(repoRoot: string, folder: string): string | undefined {
  const root = trimSlashes(repoRoot);
  const cwd = trimSlashes(folder);
  if (cwd === root) return undefined;
  const prefix = `${root}/`;
  if (!cwd.startsWith(prefix)) return undefined;
  const relative = cwd.slice(prefix.length);
  return relative === "" ? undefined : `${relative}/`;
}

/** Whether `path` (relative to the repository) is under `prefix`: "backend/" takes "backend/a.go" and "backend". */
export function inGitScope(path: string, prefix: string | undefined): boolean {
  if (prefix === undefined) return true;
  return path === prefix.slice(0, -1) || path.startsWith(prefix);
}

/** The sections with only what is under `prefix` (all of them without one). */
export function scopedSections(sections: GitSections, prefix: string | undefined): GitSections {
  if (prefix === undefined) return sections;
  const keep = (files: readonly GitFile[]) => files.filter((file) => inGitScope(file.path, prefix));
  return { staged: keep(sections.staged), changes: keep(sections.changes) };
}

/** How the tab writes `path` under the scope: relative to the session's folder ("." for the folder itself). */
export function scopedPath(path: string, prefix: string | undefined): string {
  if (prefix === undefined || !path.startsWith(prefix)) return path;
  const stripped = path.slice(prefix.length);
  return stripped === "" ? "." : stripped;
}

/** The scope as `git.action`'s `pathspec` wants it: a literal folder, without its final slash. */
export function scopePathspec(prefix: string | undefined): string | undefined {
  return prefix === undefined ? undefined : prefix.slice(0, -1);
}

function trimSlashes(path: string): string {
  return path.length > 1 ? path.replace(/\/+$/, "") : path;
}
