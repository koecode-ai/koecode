/*
 * What the app watches on its engines (`git.watch`, `files.watch`): one watch per engine and thing while something
 * needs it, whatever the number of views that follow it, and the engine's word that it changed to each of them. The
 * last one to leave drops it. A new connection to the engine watches again what is followed (the engine's watches are
 * per connection) and tells the followers, since changes may have been missed meanwhile; so does a resync with a gap.
 * An engine that leaves the registry takes its watches with it: nothing is watched again there.
 *
 * Calls go on the engine's protocol session inside its store's queue (`EngineStore.exclusive` and `beforeEvents`), as
 * the terminals' subscriptions do, so a watch is in place before the events read after it, and the engine's word on it
 * waits for its answer.
 */
import { CallError, type ConnectionLogger, NO_LOGGER, type ProtocolSession, call } from "@koe/koewire-client";
import type { ClientStore, EngineStore } from "@koe/state";
import type { Capability, Message, RpcMethod } from "@koecode/koewire";

/** Where what a watch names is: a session's folder or a project's root (exactly one). */
export interface WatchScope {
  readonly sessionId?: string | undefined;
  readonly projectId?: string | undefined;
}

/** A follower of a watch: told each time what it follows changed, and after a reconnection. */
export type ChangedListener = () => void;

/** One kind of thing the engine watches; `P` is what names one, the params of its two calls. */
export interface WatchKind<P extends WatchScope> {
  /** In the log. */
  readonly name: string;
  readonly watch: RpcMethod<P, unknown>;
  readonly unwatch: RpcMethod<P, unknown>;
  /** What an engine that has them announces, when not all have; the others are not asked. */
  readonly capability?: Capability;
  /** What tells one from another within its scope. */
  id(params: P): string;
  /** What `message` says of one of them; undefined when it is another message. `ended`: the engine dropped its watches. */
  changed(message: Message): { readonly params: P; readonly ended?: boolean | undefined } | undefined;
}

/** A view's place among the followers of a watch. */
export interface Following {
  /** Once the engine was asked: whether it watches it, so that a read made from then on misses no change. */
  readonly ready: Promise<boolean>;
  leave(): void;
}

interface Watch<P> {
  readonly params: P;
  readonly listeners: Set<ChangedListener>;
  /** The protocol session the engine has it on; null until its call succeeded there. */
  on: ProtocolSession | null;
}

/** The watches of one kind on one engine, over its store. */
export class EngineWatches<P extends WatchScope> {
  readonly engineId: string;
  private readonly kind: WatchKind<P>;
  private readonly store: EngineStore;
  private readonly logger: ConnectionLogger;
  private readonly watches = new Map<string, Watch<P>>();
  private readonly stops: (() => void)[];
  private ended = false;

  constructor(kind: WatchKind<P>, store: EngineStore, logger: ConnectionLogger = NO_LOGGER) {
    this.kind = kind;
    this.store = store;
    this.engineId = store.engineId;
    this.logger = logger;
    this.stops = [
      store.beforeEvents((session) => this.rewatch(session)),
      store.events.subscribe((event) => {
        // Events were lost (the engine's buffer did not reach back): a change may be among them.
        if (event.kind === "resynced") {
          if (event.gap) for (const watch of [...this.watches.values()]) if (watch.on !== null) this.notify(watch);
          return;
        }
        const changed = kind.changed(event.frame.message);
        const watch = changed === undefined ? undefined : this.watches.get(this.key(changed.params));
        if (watch === undefined) return;
        if (changed?.ended !== true) return this.notify(watch);
        // The engine has none any more: there is nothing to unwatch, and it is asked again before the followers read.
        watch.on = null;
        void this.ask(watch).then(() => this.notify(watch));
      }),
    ];
  }

  /** `listener` follows what `params` names; the first follower watches it. */
  follow(params: P, listener: ChangedListener): Following {
    if (this.ended) return NOWHERE;
    const key = this.key(params);
    const watch: Watch<P> = this.watches.get(key) ?? { params, listeners: new Set(), on: null };
    this.watches.set(key, watch);
    // Its own even when the function is another follower's.
    const told = () => listener();
    watch.listeners.add(told);
    return {
      ready: this.ask(watch),
      leave: () => {
        if (!watch.listeners.delete(told) || watch.listeners.size > 0 || this.watches.get(key) !== watch) return;
        this.watches.delete(key);
        // After its call, if that is still on its way: each watch the engine took needs its own unwatch.
        void this.queued(async () => {
          if (watch.on !== null) await this.call(this.kind.unwatch, watch, watch.on);
        });
      },
    };
  }

  /**
   * The engine reaches what `params` names now: followed without a watch (it was refused, or the engine dropped it), it
   * is asked again, and its followers read what changed before.
   */
  reached(params: P): void {
    const watch = this.watches.get(this.key(params));
    if (watch === undefined || watch.on !== null) return;
    void this.ask(watch, () => this.notify(watch));
  }

  /** How many followers what `params` names has (the tests'). */
  followersOf(params: P): number {
    return this.watches.get(this.key(params))?.listeners.size ?? 0;
  }

  /** The engine left the registry (or the app closes): no watch is asked again, no follower told. */
  end(): void {
    this.ended = true;
    for (const stop of this.stops) stop();
    this.watches.clear();
  }

  private key(params: P): string {
    return `${params.sessionId !== undefined ? `s:${params.sessionId}` : `p:${params.projectId}`}\n${this.kind.id(params)}`;
  }

  private notify(watch: Watch<P>): void {
    for (const listener of [...watch.listeners]) listener();
  }

  /** In the store's queue; what stops it is logged. */
  private queued(run: (session: ProtocolSession | null) => Promise<void>): Promise<void> {
    return this.store.exclusive(run).catch((e: unknown) => this.logger(`${this.kind.name}_watch_failed`, { engine_id: this.engineId, error: String(e) }));
  }

  /** Watches it where it is not yet, while someone follows it; `taken` runs when the engine takes it now. Whether it is watched. */
  private async ask(watch: Watch<P>, taken?: () => void): Promise<boolean> {
    await this.queued(async (session) => {
      if (session === null || watch.on === session || this.watches.get(this.key(watch.params)) !== watch) return;
      await this.watch(watch, session);
      if (watch.on === session) taken?.();
    });
    return watch.on !== null;
  }

  /**
   * A new connection: everything followed is watched there, and its followers refresh (changes may have been missed
   * meanwhile, or, for what was followed while the engine was away, never loaded), also when it is refused now.
   */
  private async rewatch(session: ProtocolSession): Promise<void> {
    for (const watch of [...this.watches.values()]) {
      if (watch.on === session) continue;
      watch.on = null;
      if (await this.watch(watch, session)) this.notify(watch);
    }
  }

  /** Whether the engine answered. */
  private async watch(watch: Watch<P>, session: ProtocolSession): Promise<boolean> {
    if (this.kind.capability !== undefined && !session.host.capabilities.has(this.kind.capability)) return false;
    const answer = await this.call(this.kind.watch, watch, session);
    if (answer === "done") watch.on = session;
    return answer !== "disconnected";
  }

  private async call(method: RpcMethod<P, unknown>, watch: Watch<P>, session: ProtocolSession): Promise<"done" | "failed" | "disconnected"> {
    try {
      await call(session, method, watch.params);
      return "done";
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      if (e.kind === "disconnected") return "disconnected";
      this.logger(`${this.kind.name}_watch_failed`, { engine_id: this.engineId, method: method.name, what: this.kind.id(watch.params), error: e.kind, message: e.message });
      return "failed";
    }
  }
}

const NOWHERE: Following = { ready: Promise.resolve(false), leave: () => {} };

/** The watches of one kind on every engine of a client, each forgotten when its engine leaves the registry. */
export class ClientWatches<P extends WatchScope> {
  private readonly kind: WatchKind<P>;
  private readonly client: ClientStore;
  private readonly logger: ConnectionLogger;
  private readonly engines = new Map<EngineStore, EngineWatches<P>>();
  private readonly stop: () => void;

  constructor(kind: WatchKind<P>, client: ClientStore, logger: ConnectionLogger = NO_LOGGER) {
    this.kind = kind;
    this.client = client;
    this.logger = logger;
    this.stop = client.engineStores.subscribe((stores) => this.forgetGone(stores));
  }

  /** The watches of `engineId`; undefined when the engine is not in the registry. */
  engine(engineId: string): EngineWatches<P> | undefined {
    const store = this.client.store(engineId);
    if (store === undefined) return undefined;
    let watches = this.engines.get(store);
    if (watches === undefined) {
      watches = new EngineWatches(this.kind, store, this.logger);
      this.engines.set(store, watches);
    }
    return watches;
  }

  /** `listener` follows what `params` names on `engineId` (nothing when the engine is gone). */
  follow(engineId: string, params: P, listener: ChangedListener): Following {
    return this.engine(engineId)?.follow(params, listener) ?? NOWHERE;
  }

  close(): void {
    this.stop();
    this.forgetGone([]);
  }

  private forgetGone(stores: readonly EngineStore[]): void {
    for (const [store, watches] of [...this.engines]) {
      if (stores.includes(store)) continue;
      watches.end();
      this.engines.delete(store);
    }
  }
}

/** One set of watches of `kind` per client: per window, kept while the app runs. */
export function watchesByClient<P extends WatchScope>(kind: WatchKind<P>): (client: ClientStore) => ClientWatches<P> {
  const byClient = new WeakMap<ClientStore, ClientWatches<P>>();
  return (client) => {
    let watches = byClient.get(client);
    if (watches === undefined) {
      watches = new ClientWatches(kind, client);
      byClient.set(client, watches);
    }
    return watches;
  };
}
