/*
 * What the app knows of each watched repository: one state per engine, scope and repository, shared by
 * whatever shows it (the Git tab, the status bar's summary), however many they are. The first
 * observer follows the repository through the app's {@link GitWatches} (one `git.watch`) and loads it: `git.fingerprint`,
 * then `git.branch` and `git.changes`. Each `git.changed` (and a reconnection, or a resync with a gap) asks
 * `git.fingerprint` and `git.branch` again, and `git.changes` only when the fingerprint moved. The last observer to
 * leave lets the watch go (`git.unwatch` when nothing else follows it), and an engine that leaves the registry takes
 * its states with it.
 *
 * Checks never overlap: one runs at a time, and what arrives meanwhile leaves one more to run after it (a burst of
 * `git.changed` costs at most two checks, without a timer). The branch is asked with the fingerprint because the
 * engine's fingerprint (`git status --porcelain` + `git diff HEAD --numstat`) does not move on a checkout of a clean
 * tree.
 *
 * Every call goes through the app's dispatcher (`request`) with the engine's id; the watch itself is
 * {@link GitWatches}'s, on the engine's protocol session.
 */
import type { EngineId } from "@koe/koewire-client";
import type { ActionResult, ClientDispatcher, ClientStore, EngineStore } from "@koe/state";
import { type GitChangesResult, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { type GitSections, type GitSummary, gitSections, gitSummary } from "./GitChanges";
import { type GitScope, type GitWatches, gitWatchesOf } from "./GitWatches";

/** Where a repository's state is: its first load, loaded, or that load failed (the engine's answer in `problem`). */
export type GitRepoPhase = "loading" | "ready" | "failed";

/** An answer that was not done. */
export type GitProblem = Exclude<ActionResult<unknown>, { kind: "done" }>;

/** What the app knows of a repository. */
export interface GitRepoState {
  readonly phase: GitRepoPhase;
  /** Undefined until known, and when git cannot tell (no commit yet). */
  readonly branch: string | undefined;
  /** «Preparados» and «Cambios»; empty until loaded. */
  readonly sections: GitSections;
  /** The status bar's line, from the same sections; shown only once `phase` is `ready`, so git unavailable leaves the slot empty. */
  readonly summary: GitSummary;
  /** The engine cut the diffs to fit: some files may be missing. */
  readonly truncated: boolean;
  /** Of the last load; undefined when the engine did not give it (the next `git.changed` loads again). */
  readonly fingerprint: string | undefined;
  /** Why the last load did not give the changes; the sections are the last ones loaded, if any. */
  readonly problem: GitProblem | undefined;
}

const EMPTY_SECTIONS: GitSections = Object.freeze({ staged: [], changes: [] });

/** Before the first load. */
export const LOADING_GIT_REPO: GitRepoState = Object.freeze({
  phase: "loading",
  branch: undefined,
  sections: EMPTY_SECTIONS,
  summary: gitSummary(undefined, EMPTY_SECTIONS),
  truncated: false,
  fingerprint: undefined,
  problem: undefined,
});

/** The dispatcher's `request`, which is all this needs of it. */
export type GitRequest = <P, R>(engineId: EngineId, method: RpcMethod<P, R>, params: P) => Promise<ActionResult<R>>;

type Work = "check" | "load";

interface Entry {
  readonly store: EngineStore;
  readonly engineId: EngineId;
  readonly scope: GitScope;
  readonly repoRoot: string;
  readonly listeners: Set<(state: GitRepoState) => void>;
  state: GitRepoState;
  leaveWatch: () => void;
  /** What runs after the work in flight; null when nothing is asked. */
  next: Work | null;
  running: Promise<void> | null;
  gone: boolean;
}

function entryKey(engineId: EngineId, scope: GitScope, repoRoot: string): string {
  return `${engineId}\n${scope.sessionId !== undefined ? `s:${scope.sessionId}` : `p:${scope.projectId}`}\n${repoRoot}`;
}

export class GitRepositories {
  private readonly client: ClientStore;
  private readonly watches: GitWatches;
  private readonly request: GitRequest;
  private readonly entries = new Map<string, Entry>();
  private readonly stop: () => void;

  constructor(client: ClientStore, request: GitRequest, watches: GitWatches = gitWatchesOf(client)) {
    this.client = client;
    this.request = request;
    this.watches = watches;
    this.stop = client.engineStores.subscribe((stores) => this.forgetGone(stores));
  }

  /**
   * `listener` is told each new state of `repoRoot` of `scope` on `engineId` ({@link state} gives the current one);
   * the first observer watches and loads it. The function returned leaves. Nothing when the engine is not in the
   * registry.
   */
  observe(engineId: EngineId, scope: GitScope, repoRoot: string, listener: (state: GitRepoState) => void): () => void {
    const store = this.client.store(engineId);
    if (store === undefined) return () => {};
    const key = entryKey(engineId, scope, repoRoot);
    let entry = this.entries.get(key);
    if (entry === undefined) {
      const created: Entry = { store, engineId, scope, repoRoot, listeners: new Set(), state: LOADING_GIT_REPO, leaveWatch: () => {}, next: null, running: null, gone: false };
      entry = created;
      this.entries.set(key, created);
      created.leaveWatch = this.watches.follow(engineId, { ...scope, repoRoot }, () => void this.schedule(created, "check")).leave;
      void this.schedule(created, "load");
    }
    const observed = entry;
    observed.listeners.add(listener);
    let left = false;
    return () => {
      if (left) return;
      left = true;
      observed.listeners.delete(listener);
      if (observed.listeners.size > 0 || this.entries.get(key) !== observed) return;
      this.entries.delete(key);
      this.end(observed);
    };
  }

  /** The state of `repoRoot` of `scope` on `engineId`; undefined when nothing observes it. */
  state(engineId: EngineId, scope: GitScope, repoRoot: string): GitRepoState | undefined {
    return this.entries.get(entryKey(engineId, scope, repoRoot))?.state;
  }

  /**
   * Loads `repoRoot` again whatever its fingerprint (after an action of the Git tab, «Reintentar»); resolves once it
   * is loaded. Nothing when nothing observes it.
   */
  reload(engineId: EngineId, scope: GitScope, repoRoot: string): Promise<void> {
    const entry = this.entries.get(entryKey(engineId, scope, repoRoot));
    return entry === undefined ? Promise.resolve() : this.schedule(entry, "load");
  }

  /** How many observe `repoRoot` of `scope` on `engineId` (the tests'). */
  observersOf(engineId: EngineId, scope: GitScope, repoRoot: string): number {
    return this.entries.get(entryKey(engineId, scope, repoRoot))?.listeners.size ?? 0;
  }

  close(): void {
    this.stop();
    this.forgetGone([]);
  }

  // --- Loading -----------------------------------------------------------------------------------------------------

  /** Asks for `work` (a load wins over a check) after what is in flight; resolves when the queue is empty. */
  private schedule(entry: Entry, work: Work): Promise<void> {
    if (entry.gone) return Promise.resolve();
    entry.next = entry.next === "load" || work === "load" ? "load" : "check";
    entry.running ??= this.drain(entry).finally(() => {
      entry.running = null;
    });
    return entry.running;
  }

  private async drain(entry: Entry): Promise<void> {
    // One turn later: what is asked in the same turn (a burst of events, a load and a check) runs once.
    await Promise.resolve();
    while (entry.next !== null && !entry.gone) {
      const work = entry.next;
      entry.next = null;
      if (work === "load") await this.load(entry);
      else await this.check(entry);
    }
  }

  /** After a `git.changed`: the fingerprint and the branch, and the changes only when the fingerprint moved. */
  private async check(entry: Entry): Promise<void> {
    const params = { ...entry.scope, repoRoot: entry.repoRoot };
    const [fingerprint, branch] = await Promise.all([
      this.request(entry.engineId, RpcMethods.GitFingerprint, params),
      this.request(entry.engineId, RpcMethods.GitBranch, params),
    ]);
    if (entry.gone) return;
    const now = fingerprint.kind === "done" ? fingerprint.value.fingerprint : undefined;
    if (entry.state.phase !== "ready" || now === undefined || now !== entry.state.fingerprint) {
      await this.load(entry, { fingerprint: now, branch: branch.kind === "done" ? branch.value.branch : entry.state.branch });
      return;
    }
    if (branch.kind === "done" && branch.value.branch !== entry.state.branch) {
      this.set(entry, { ...entry.state, branch: branch.value.branch, summary: { ...entry.state.summary, branch: branch.value.branch } });
    }
  }

  /** The fingerprint (unless a check just gave it), then the branch and the changes. */
  private async load(entry: Entry, known?: { fingerprint: string | undefined; branch: string | undefined }): Promise<void> {
    const params = { ...entry.scope, repoRoot: entry.repoRoot };
    let fingerprint = known?.fingerprint;
    if (known === undefined) {
      const asked = await this.request(entry.engineId, RpcMethods.GitFingerprint, params);
      if (entry.gone) return;
      fingerprint = asked.kind === "done" ? asked.value.fingerprint : undefined;
    }
    const [branch, changes] = await Promise.all([
      known === undefined ? this.request(entry.engineId, RpcMethods.GitBranch, params) : undefined,
      this.request(entry.engineId, RpcMethods.GitChanges, params),
    ]);
    if (entry.gone) return;
    const branchNow = known !== undefined ? known.branch : branch?.kind === "done" ? branch.value.branch : entry.state.branch;
    if (changes.kind !== "done") {
      // The engine did not give them: what was loaded stays, and the next `git.changed` loads again.
      this.set(entry, { ...entry.state, phase: entry.state.phase === "ready" ? "ready" : "failed", fingerprint: undefined, problem: changes });
      return;
    }
    this.set(entry, loaded(branchNow, changes.value, fingerprint));
  }

  private set(entry: Entry, state: GitRepoState): void {
    if (entry.gone) return;
    entry.state = state;
    for (const listener of [...entry.listeners]) listener(state);
  }

  private end(entry: Entry): void {
    entry.gone = true;
    entry.next = null;
    entry.leaveWatch();
  }

  private forgetGone(stores: readonly EngineStore[]): void {
    for (const [key, entry] of [...this.entries]) {
      if (stores.includes(entry.store)) continue;
      this.entries.delete(key);
      // The engine's watches went with it (GitWatches forgets them): nothing to unwatch.
      entry.gone = true;
      entry.next = null;
    }
  }
}

/** A repository's state from its loaded changes. */
export function loaded(branch: string | undefined, changes: GitChangesResult, fingerprint: string | undefined): GitRepoState {
  const sections = gitSections(changes);
  return { phase: "ready", branch, sections, summary: gitSummary(branch, sections), truncated: changes.truncated === true, fingerprint, problem: undefined };
}

const byClient = new WeakMap<ClientStore, GitRepositories>();

/** The repositories of the app whose state is `client` and calls go through `dispatcher`: one per window. */
export function gitRepositoriesOf(app: { readonly client: ClientStore; readonly dispatcher: ClientDispatcher }): GitRepositories {
  let repositories = byClient.get(app.client);
  if (repositories === undefined) {
    const dispatcher = app.dispatcher;
    repositories = new GitRepositories(app.client, (engineId, method, params) => dispatcher.request(engineId, method, params));
    byClient.set(app.client, repositories);
  }
  return repositories;
}
