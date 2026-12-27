/*
 * What the Git tab remembers of each session while the app runs, so leaving the tab (another tab, another session)
 * and coming back finds it as it was: the repository chosen, the commit shown instead of the working tree, the scope
 * («this folder» or the whole repository), the file open in the diff, what was typed over its files and not saved
 * ({@link GitDrafts}) and the commit message being written. The diff's
 * layout (side by side or inline) is the window's, for every session.
 *
 * It is also how the rest of the app opens the tab on something ({@link request}): the status bar's summary on one
 * repository, a link on a commit. The tab, mounted or not, takes the request from here.
 */
import type { ReadonlyState } from "@koe/koewire-client";
import type { ClientStore, SessionRef } from "@koe/state";
import { refKey } from "@koe/state";
import { onSessionsGone } from "../common/sessionsGone";
import { type UnsavedText, UnsavedTexts } from "../common/unsavedTexts";
import { GitDrafts } from "./GitDrafts";

/** A session's Git tab. */
export interface GitTabSession {
  /** The repository chosen in the picker; undefined: the first. */
  repoRoot: string | undefined;
  /** The commit shown, read only, instead of the working tree (its sha); undefined: the working tree. */
  commit: string | undefined;
  /** «Todo el repo» chosen over the session's folder (the Mac's scope), when the folder is inside the repository. */
  wholeRepo: boolean;
  /** The file open in the diff (`gitFileKey`), of the working tree or of the commit shown. */
  selected: string | undefined;
  /** The commit message being written. */
  message: string;
  /** What was typed over its diffs and is not saved. */
  readonly drafts: GitDrafts;
}

/** What to open the Git tab on: a repository of the session's folder, and a commit of it by its sha. */
export interface GitTabRequest {
  readonly repoRoot?: string;
  readonly sha?: string;
}

export class GitTabMemory {
  private readonly sessions = new Map<string, GitTabSession & { readonly ref: SessionRef; readonly stop: () => void }>();
  private readonly unsavedTexts = new UnsavedTexts();
  private readonly listeners = new Map<string, Set<() => void>>();
  /** The diff side by side (`true`, the Mac's default) or inline. */
  sideBySide = true;

  /** `ref`'s memory, made empty the first time. */
  of(ref: SessionRef): GitTabSession {
    const key = refKey(ref);
    let session = this.sessions.get(key);
    if (session === undefined) {
      const drafts = new GitDrafts();
      const stop = drafts.all.subscribe(() => this.listUnsaved());
      session = { ref, stop, repoRoot: undefined, commit: undefined, wholeRepo: false, selected: undefined, message: "", drafts };
      this.sessions.set(key, session);
    }
    return session;
  }

  /**
   * Makes `ref`'s tab show `request`: its repository (when given; otherwise the one chosen stays) and its commit, or
   * the working tree without a sha. The file chosen is forgotten. A tab on screen follows at once ({@link onRequest}).
   */
  request(ref: SessionRef, request: GitTabRequest): void {
    const session = this.of(ref);
    if (request.repoRoot !== undefined) session.repoRoot = request.repoRoot;
    session.commit = request.sha;
    session.selected = undefined;
    for (const listener of [...(this.listeners.get(refKey(ref)) ?? [])]) listener();
  }

  /** A session gone for good takes its memory with it; `client` tells, when given. */
  constructor(client?: ClientStore) {
    if (client === undefined) return;
    onSessionsGone(client, (isGone) => {
      for (const [key, { ref, stop }] of [...this.sessions]) if (isGone(ref.engineId, ref.sessionId)) {
        stop();
        this.sessions.delete(key);
      }
      this.listUnsaved();
    });
  }

  /** The files with a draft, of every session. */
  get unsaved(): ReadonlyState<readonly UnsavedText[]> {
    return this.unsavedTexts.all;
  }

  private listUnsaved(): void {
    this.unsavedTexts.set([...this.sessions.values()].flatMap(({ ref, drafts }) => drafts.all.value.map(({ repoRoot, file }) => ({ ref, path: `${repoRoot}/${file.path}` }))));
  }

  /** Whether `ref` has a memory (the tests'). */
  has(ref: SessionRef): boolean {
    return this.sessions.has(refKey(ref));
  }

  /** `listener` runs on each {@link request} for `ref`. The function returned stops it. */
  onRequest(ref: SessionRef, listener: () => void): () => void {
    const key = refKey(ref);
    const listeners = this.listeners.get(key) ?? new Set();
    this.listeners.set(key, listeners);
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
      if (listeners.size === 0 && this.listeners.get(key) === listeners) this.listeners.delete(key);
    };
  }
}

const byClient = new WeakMap<ClientStore, GitTabMemory>();

/** The Git tab's memory of the app whose state is `client`: one per window. */
export function gitTabMemoryOf(client: ClientStore): GitTabMemory {
  let memory = byClient.get(client);
  if (memory === undefined) {
    memory = new GitTabMemory(client);
    byClient.set(client, memory);
  }
  return memory;
}
