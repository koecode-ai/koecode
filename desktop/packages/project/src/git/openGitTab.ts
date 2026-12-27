/*
 * How another part of the app opens the Git tab: on one repository of the session's folder (the
 * status bar's summary), or on a commit by its sha, read only (a link in the chat, a plan's commit). A package that
 * does not depend on this one goes through the registry of targets: `navigate({ kind: "target", targetId:
 * GIT_TARGET_ID, data: { engineId, sessionId, sha?, repoRoot? } })`.
 */
import type { AppContext, NotificationTarget } from "@koe/shell";
import { type SessionRef, sessionRef } from "@koe/state";
import { type GitTabRequest, gitTabMemoryOf } from "./GitTabMemory";

export const GIT_TARGET_ID = "project.git";

/** What the target «Git» leads to: a session, and in it a repository and a commit. */
export interface GitTargetData extends GitTabRequest {
  readonly engineId: string;
  readonly sessionId: string;
}

/** A commit's sha as git takes it: 4 to 64 hexadecimal characters (KoeWire's `git.commit_diff`). */
export function isCommitSha(sha: string): boolean {
  return /^[0-9a-fA-F]{4,64}$/.test(sha);
}

/**
 * Opens `ref`'s Git tab on `request` (its repository, its commit; the working tree without a sha). False when the
 * session is gone or the sha is not one.
 */
export function openGitTab(app: Pick<AppContext, "client" | "navigate">, ref: SessionRef, request: GitTabRequest = {}): boolean {
  if (request.sha !== undefined && !isCommitSha(request.sha)) return false;
  if (app.client.state.value.session(ref) === undefined) return false;
  gitTabMemoryOf(app.client).request(ref, request);
  return app.navigate({ kind: "session", ref, tab: "git" });
}

function isTargetData(data: unknown): data is GitTargetData {
  if (typeof data !== "object" || data === null) return false;
  const fields = data as Record<string, unknown>;
  const optional = (name: string) => fields[name] === undefined || typeof fields[name] === "string";
  return typeof fields["engineId"] === "string" && typeof fields["sessionId"] === "string" && optional("sha") && optional("repoRoot");
}

/** The destination «Git»: the session's Git tab on that repository and commit. False when the session is gone. */
export const gitTarget: NotificationTarget = {
  id: GIT_TARGET_ID,
  open(data, app) {
    if (!isTargetData(data)) return false;
    const { engineId, sessionId, ...request } = data;
    return openGitTab(app, sessionRef(engineId, sessionId), {
      ...(request.repoRoot === undefined ? {} : { repoRoot: request.repoRoot }),
      ...(request.sha === undefined ? {} : { sha: request.sha }),
    });
  },
};
