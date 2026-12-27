/*
 * The git summary of each session the app knows in this run: per repository of the session's folder, its
 * branch and `+N −M`, as the Mac's status bar (`SharedStatusBarView`) shows them. The sums are the
 * {@link GitRepositories} state's, the same one the Git tab shows, so the two always agree.
 *
 * A session is known once something {@link remember}s it (the selected one, a visited one): its repositories are asked
 * once (`git.repos`) and each one is observed from then on, so its summary follows its `git.changed`. The
 * other sessions cost no `git.*` at start. A session that leaves its engine, or an engine that leaves
 * the registry, is forgotten with its observations (and `git.unwatch` when nothing else needs the watch).
 */
import { type ClientDispatcher, type ClientStore, type EngineStore, type SessionRef, refKey } from "@koe/state";
import { type GitRepo, RpcMethods } from "@koecode/koewire";
import { type GitRepoState, type GitRepositories, gitRepositoriesOf } from "./GitRepositories";

/** One repository of a session and what the app knows of it. */
export interface GitRepoSummary {
  readonly repo: GitRepo;
  readonly state: GitRepoState;
}

/** A session's repositories: undefined until `git.repos` answered, empty when its folder has none. */
export type SessionGitSummaries = readonly GitRepoSummary[] | undefined;

interface Known {
  readonly ref: SessionRef;
  readonly store: EngineStore;
  repos: readonly GitRepo[] | undefined;
  summaries: SessionGitSummaries;
  readonly leaves: (() => void)[];
  asking: boolean;
  gone: boolean;
}

export class GitSummaries {
  private readonly client: ClientStore;
  private readonly dispatcher: ClientDispatcher;
  private readonly repositories: GitRepositories;
  private readonly known = new Map<string, Known>();
  /** Who follows each session's summaries, by ref key (known or not yet). */
  private readonly listeners = new Map<string, Set<() => void>>();
  /** Who follows every session's ({@link subscribeAll}). */
  private readonly everyListener = new Set<() => void>();
  private readonly stops: (() => void)[] = [];
  private readonly storeStops = new Map<EngineStore, () => void>();

  constructor(client: ClientStore, dispatcher: ClientDispatcher, repositories: GitRepositories) {
    this.client = client;
    this.dispatcher = dispatcher;
    this.repositories = repositories;
    this.stops.push(client.engineStores.subscribe((stores) => this.forgetGone(stores)));
  }

  /**
   * Knows `ref` from now on: asks its repositories (once; again on a later call if the engine did not answer) and
   * observes each one. Nothing before the engine's first connection.
   */
  remember(ref: SessionRef): void {
    const store = this.client.store(ref.engineId);
    if (store === undefined || !this.dispatcher.canCall(ref.engineId, RpcMethods.GitRepos)) return;
    const key = refKey(ref);
    let known = this.known.get(key);
    if (known === undefined) {
      known = { ref, store, repos: undefined, summaries: undefined, leaves: [], asking: false, gone: false };
      this.known.set(key, known);
      this.followSessions(store);
    }
    if (known.repos === undefined && !known.asking) void this.ask(known);
  }

  /** What the app knows of `ref`'s repositories; undefined when it is not known (or its repositories not yet). */
  summaries(ref: SessionRef): SessionGitSummaries {
    return this.known.get(refKey(ref))?.summaries;
  }

  /**
   * The repositories of `ref`'s folder (`git.repos`): undefined until the engine answered (or when `ref` is not
   * known), empty when the folder is not in one.
   */
  repos(ref: SessionRef): readonly GitRepo[] | undefined {
    return this.known.get(refKey(ref))?.repos;
  }

  /** `listener` runs each time {@link summaries} or {@link repos} of any session changes. The function returned stops it. */
  subscribeAll(listener: () => void): () => void {
    this.everyListener.add(listener);
    return () => this.everyListener.delete(listener);
  }

  /** `listener` runs each time {@link summaries} of `ref` changes. The function returned stops it. */
  subscribe(ref: SessionRef, listener: () => void): () => void {
    const key = refKey(ref);
    const listeners = this.listeners.get(key) ?? new Set();
    this.listeners.set(key, listeners);
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
      if (listeners.size === 0 && this.listeners.get(key) === listeners) this.listeners.delete(key);
    };
  }

  /** Stops knowing `ref`: its observations end. */
  forget(ref: SessionRef): void {
    const known = this.known.get(refKey(ref));
    if (known !== undefined) this.drop(refKey(ref), known);
  }

  close(): void {
    for (const stop of this.stops) stop();
    this.forgetGone([]);
  }

  // ------------------------------------------------------------------------------------------------------------------

  private async ask(known: Known): Promise<void> {
    known.asking = true;
    const { engineId, sessionId } = known.ref;
    const result = await this.dispatcher.request(engineId, RpcMethods.GitRepos, { sessionId });
    known.asking = false;
    if (known.gone || result.kind !== "done") return;
    known.repos = result.value.repos;
    for (const repo of known.repos) {
      known.leaves.push(this.repositories.observe(engineId, { sessionId }, repo.root, () => this.update(known)));
    }
    this.update(known);
  }

  private update(known: Known): void {
    if (known.gone || known.repos === undefined) return;
    const { engineId, sessionId } = known.ref;
    known.summaries = known.repos.flatMap((repo) => {
      const state = this.repositories.state(engineId, { sessionId }, repo.root);
      return state === undefined ? [] : [{ repo, state }];
    });
    this.notify(refKey(known.ref));
  }

  private drop(key: string, known: Known): void {
    this.known.delete(key);
    known.gone = true;
    for (const leave of known.leaves.splice(0)) leave();
    known.summaries = undefined;
    this.notify(key);
  }

  private notify(key: string): void {
    for (const listener of [...(this.listeners.get(key) ?? []), ...this.everyListener]) listener();
  }

  /** A session that leaves its engine's list is forgotten. */
  private followSessions(store: EngineStore): void {
    if (this.storeStops.has(store)) return;
    this.storeStops.set(
      store,
      store.state.subscribe((state) => {
        if (!state.sessionsLoaded) return;
        for (const [key, known] of [...this.known]) {
          if (known.store === store && !state.sessions.has(known.ref.sessionId)) this.drop(key, known);
        }
      }),
    );
  }

  private forgetGone(stores: readonly EngineStore[]): void {
    for (const [store, stop] of [...this.storeStops]) {
      if (stores.includes(store)) continue;
      stop();
      this.storeStops.delete(store);
    }
    for (const [key, known] of [...this.known]) {
      if (!stores.includes(known.store)) this.drop(key, known);
    }
  }
}

const byClient = new WeakMap<ClientStore, GitSummaries>();

/** The summaries of the app whose state is `client`: one per window, kept while the app runs. */
export function gitSummariesOf(app: { readonly client: ClientStore; readonly dispatcher: ClientDispatcher }): GitSummaries {
  let summaries = byClient.get(app.client);
  if (summaries === undefined) {
    summaries = new GitSummaries(app.client, app.dispatcher, gitRepositoriesOf(app));
    byClient.set(app.client, summaries);
  }
  return summaries;
}
