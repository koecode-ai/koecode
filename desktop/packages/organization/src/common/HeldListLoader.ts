import { type EngineId, type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { ActionResult, ClientState, HeldListKind } from "@koe/state";

/** What a loader needs of the app: the state, the stores (to let a list go) and `loadList` (the dispatcher's). */
export interface ListClient {
  readonly state: ReadonlyState<ClientState>;
  store(engineId: EngineId): { release<Key>(kind: HeldListKind<Key>, key: Key): void } | undefined;
}

export interface ListCalls {
  loadList<Key, Params, Result>(engineId: EngineId, kind: HeldListKind<Key, Params, Result>, key: Key): Promise<ActionResult<void>>;
}

/**
 * Loads the held list a screen shows into its engine's state (Android's `HeldListLoader`): it is asked for
 * when the engine is connected, may answer it, and the state does not hold it. That is when the screen
 * opens or turns to another list, and when the engine comes back, so a list that failed is asked again by
 * itself after a reconnection. One load at a time; one that failed stays {@link failed} until it is asked
 * again ({@link retry}, or the engine back). {@link dispose} lets the lists it loaded go.
 *
 * The shell's `useHeldList` asks once, when the component appears; a tab that is open while its engine connects
 * or comes back needs this instead.
 */
export class HeldListLoader<Key> {
  /** Whether the last load of the list on screen failed. */
  readonly failed = new StateValue(false);

  private readonly loaded = new Map<string, Key>();
  private loading: string | null = null;
  private wanted: string | null = null;
  private stop: (() => void) | null = null;
  private disposed = false;
  private readonly client: ListClient;
  private readonly calls: ListCalls;
  private readonly engineId: EngineId;
  private readonly kind: HeldListKind<Key>;
  private readonly failure: (result: ActionResult<void>) => void;

  /** `failure`: a load that did not end done, for a screen that tells it. */
  constructor(client: ListClient, calls: ListCalls, engineId: EngineId, kind: HeldListKind<Key>, failure: (result: ActionResult<void>) => void = () => {}) {
    this.client = client;
    this.calls = calls;
    this.engineId = engineId;
    this.kind = kind;
    this.failure = failure;
  }

  /** Loads the list `shown` names in each state (null: none) whenever it is needed, until {@link dispose}. */
  follow(shown: (state: ClientState) => Key | null): void {
    const check = (state: ClientState) => {
      const key = shown(state);
      const needed = key !== null && this.needed(state, key) ? key : null;
      const text = needed === null ? null : this.kind.keyOf(needed);
      // Distinct: a list still needed after a failed load is not asked again until something changes.
      if (text === this.wanted) return;
      this.wanted = text;
      if (needed !== null) void this.load(needed);
    };
    this.stop = this.client.state.subscribe(check);
    check(this.client.state.value);
  }

  /** «Reintentar». */
  retry(key: Key): Promise<void> {
    return this.load(key);
  }

  /** Stops following, and lets go the lists it loaded. */
  dispose(): void {
    this.disposed = true;
    this.stop?.();
    this.stop = null;
    for (const key of this.loaded.values()) this.client.store(this.engineId)?.release(this.kind, key);
    this.loaded.clear();
  }

  private needed(state: ClientState, key: Key): boolean {
    const engine = state.engine(this.engineId);
    if (engine === undefined || !engine.isConnected || !engine.state.canCall(this.kind.method)) return false;
    return engine.state.heldList(this.kind, key) === undefined;
  }

  private async load(key: Key): Promise<void> {
    const text = this.kind.keyOf(key);
    if (this.loading === text || this.disposed) return;
    this.loading = text;
    this.failed.set(false);
    this.loaded.set(text, key);
    try {
      const result = await this.calls.loadList(this.engineId, this.kind, key);
      if (result.kind !== "done" && !this.disposed) {
        this.failed.set(true);
        this.failure(result);
      }
    } finally {
      if (this.loading === text) this.loading = null;
    }
  }
}

/** `client` whose state also tells its listeners when `other` changes (with the same state). */
export function alsoOn(client: ListClient, other: ReadonlyState<unknown>): ListClient {
  const state: ReadonlyState<ClientState> = {
    get value() {
      return client.state.value;
    },
    subscribe(listener) {
      const stops = [client.state.subscribe(listener), other.subscribe(() => listener(client.state.value))];
      return () => {
        for (const stop of stops) stop();
      };
    },
    first: (predicate) => client.state.first(predicate),
  };
  return { state, store: (engineId) => client.store(engineId) };
}
