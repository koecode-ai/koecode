/*
 * The Git tab's calls to the session's engine: `git.repos`, `git.content`, `git.save`, `git.action`,
 * `git.commit`, and a past commit's `git.commit_diff` and `git.commit_subject`, through the app's dispatcher with the
 * session's `SessionRef` and its id as scope. The loads and the watch
 * are {@link GitRepositories}'.
 */
import type { AppContext } from "@koe/shell";
import type { ActionResult, SessionRef } from "@koe/state";
import {
  type GitActionKind,
  type GitCommitDiffResult,
  type GitCommitResult,
  type GitCommitSubjectResult,
  type GitContentKind,
  type GitContentResult,
  type GitRepo,
  type GitSaveResult,
  RpcMethods,
} from "@koecode/koewire";

export interface GitCalls {
  repos(): Promise<ActionResult<{ readonly repos: readonly GitRepo[] }>>;
  /** A file's version; `sha` names the commit of `commit_parent` and `commit`. */
  content(repoRoot: string, path: string, kind: GitContentKind, sha?: string): Promise<ActionResult<GitContentResult>>;
  /** `git.save`; with `ifVersion`, only over that version. */
  save(repoRoot: string, path: string, content: string, ifVersion?: string): Promise<ActionResult<GitSaveResult>>;
  /** `path` for one file's action; `pathspec` limits `stage_all`, `unstage_all` and `discard_all` to a folder. */
  action(repoRoot: string, action: GitActionKind, target?: { readonly path?: string; readonly pathspec?: string }): Promise<ActionResult<unknown>>;
  commit(repoRoot: string, message: string): Promise<ActionResult<GitCommitResult>>;
  commitDiff(repoRoot: string, sha: string): Promise<ActionResult<GitCommitDiffResult>>;
  commitSubject(repoRoot: string, sha: string): Promise<ActionResult<GitCommitSubjectResult>>;
}

export function gitCalls(app: Pick<AppContext, "dispatcher">, ref: SessionRef): GitCalls {
  const sessionId = ref.sessionId;
  const d = app.dispatcher;
  return {
    repos: () => d.request(ref, RpcMethods.GitRepos, { sessionId }),
    content: (repoRoot, path, kind, sha) => d.request(ref, RpcMethods.GitContent, sha === undefined ? { sessionId, repoRoot, path, kind } : { sessionId, repoRoot, path, kind, sha }),
    save: (repoRoot, path, content, ifVersion) => d.request(ref, RpcMethods.GitSave, { sessionId, repoRoot, path, content, ...(ifVersion === undefined ? {} : { ifVersion }) }),
    action: (repoRoot, action, target = {}) =>
      d.request(ref, RpcMethods.GitAction, {
        sessionId,
        repoRoot,
        action,
        ...(target.path === undefined ? {} : { path: target.path }),
        ...(target.pathspec === undefined ? {} : { pathspec: target.pathspec }),
      }),
    commit: (repoRoot, message) => d.request(ref, RpcMethods.GitCommit, { sessionId, repoRoot, message }),
    commitDiff: (repoRoot, sha) => d.request(ref, RpcMethods.GitCommitDiff, { sessionId, repoRoot, sha }),
    commitSubject: (repoRoot, sha) => d.request(ref, RpcMethods.GitCommitSubject, { sessionId, repoRoot, sha }),
  };
}

/**
 * The engine's reason when git refused (`conflict`, with git's own message, as Android's `EngineRefusal`): its
 * `detail` in the app's language when it gave one, otherwise the `message` as it came; undefined for any other end
 * (the caller shows its localized line).
 */
export function gitRefusalMessage(result: ActionResult<unknown>): string | undefined {
  if (result.kind !== "failed" || result.error.kind !== "remote") return undefined;
  const error = result.error.error;
  if (error === undefined || error.detail !== undefined) return undefined;
  const message = error.message.trim();
  return message === "" ? undefined : message;
}
