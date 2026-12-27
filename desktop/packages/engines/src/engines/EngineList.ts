/*
 * What the Motores section works on beyond the registry: the engines that no longer recognize this computer, kept in
 * sight until the user pairs them again or removes them, and removing an engine the way the user asks it.
 */
import {
  CallError,
  ConnectionError,
  EngineConnections,
  type EngineRegistry,
  type PairedEngine,
  type ReadonlyState,
  Spki,
  StateValue,
  call,
  hexToBytes,
  pairedEngine,
} from "@koe/koewire-client";
import { type FeatureStore, type StoredValue } from "@koe/shell";
import { type ClientStore, type EngineStore, type PathHistory, type Failure, failureOf } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";

export type ForgottenEngine = PairedEngine & { readonly failure: Failure; readonly history?: PathHistory };

const NONE: readonly ForgottenEngine[] = [];

/** The key of the feature's store where the engines that forgot this computer are kept between launches. */
export const FORGOTTEN_KEY = "forgotten";

/**
 * The engines that no longer recognize this computer (they closed with `revoked`, or their `welcome` is not
 * authenticated: they revoked it, or the identity was lost and a new one made). The connection of such an engine
 * stops and the engine leaves the registry, so nothing retries it on its own; here it stays in sight, with what is
 * needed to pair it again, until the user does so (it is back in the registry) or removes it.
 */
export class ForgottenEngines {
  private readonly mutable = new StateValue<readonly ForgottenEngine[]>([]);
  private readonly shownState = new StateValue<readonly ForgottenEngine[]>([]);
  private store: FeatureStore | null = null;
  private readonly stops: (() => void)[] = [];
  private readonly registry: EngineRegistry;
  private readonly sources = new WeakMap<PairedEngine, EngineStore>();

  /** Registry removal is published after the store has left ClientStore. Retain its final snapshot by entry identity. */
  followHistory(client: ClientStore): () => void {
    const remember = () => {
      for (const entry of this.registry.engines) {
        const store = client.store(entry.id);
        if (store) this.sources.set(entry, store);
      }
    };
    remember();
    const entries = this.registry.entries.subscribe(remember);
    const stores = client.engineStores.subscribe(remember);
    return () => { entries(); stores(); };
  }

  constructor(registry: EngineRegistry) {
    this.registry = registry;
    this.stops.push(
      registry.removed.subscribe(({ engine, reason }) => {
        if (reason?.forgetsHost !== true) return;
        const last = this.sources.get(engine)?.snapshot.value.history;
        const history = last && { ...last, lostAt: last.lostAt ?? Date.now() };
        this.set([...this.mutable.value.filter((e) => !same(e, engine)), {
          ...engine, failure: failureOf(reason), ...(history ? { history } : {}),
        }]);
      }),
      registry.entries.subscribe(() => this.dropPaired()),
      this.mutable.subscribe(() => this.showAgain()),
      registry.several.subscribe(() => this.showAgain()),
    );
  }

  /**
   * The ones the app shows: all of them while several engines are allowed (the account's Pro), none otherwise, as the
   * registry shows its paired engines ({@link EngineRegistry.shown}); they stay kept.
   */
  get shown(): ReadonlyState<readonly ForgottenEngine[]> {
    return this.shownState;
  }

  private showAgain(): void {
    this.shownState.set(this.registry.several.value ? this.mutable.value : NONE);
  }

  /** The engines that forgot this computer, in the order they did. */
  get engines(): ReadonlyState<readonly ForgottenEngine[]> {
    return this.mutable;
  }

  /** Keeps the list in `store` from now on, and brings back what it held (but the engines paired again meanwhile). */
  keepIn(store: FeatureStore): void {
    this.store = store;
    const kept: ForgottenEngine[] = [];
    for (const raw of store.get<StoredValue[]>(FORGOTTEN_KEY) ?? []) {
      try {
        const engine = pairedEngine(raw as unknown as PairedEngine);
        const revoked = "revoked" in engine && engine.revoked === true;
        kept.push({ ...engine, failure: failureOf(ConnectionError.unpaired("", revoked ? "revoked" : "pairing_required")) });
      } catch {
        // Not an engine any more: left out.
      }
    }
    const current = this.mutable.value;
    this.set([...kept.filter((k) => !current.some((e) => same(e, k))), ...current]);
  }

  /** The user removes engine `id` from the list; it was already out of the registry. */
  dismiss(id: string): void {
    this.set(this.mutable.value.filter((e) => e.id !== id));
  }

  dispose(): void {
    for (const stop of this.stops.splice(0)) stop();
  }

  private dropPaired(): void {
    const paired = this.registry.engines;
    const left = this.mutable.value.filter((e) => !paired.some((p) => same(p, e)));
    if (left.length !== this.mutable.value.length) this.set(left);
  }

  private set(engines: readonly ForgottenEngine[]): void {
    const paired = this.registry.engines;
    const next = engines.filter((e) => !paired.some((p) => same(p, e)));
    this.mutable.set(next);
    this.store?.set(FORGOTTEN_KEY, next.map(stored));
  }
}

/** The same engine: the same id, or the same pinned key under another id (as the registry tells them apart). */
function same(a: PairedEngine, b: PairedEngine): boolean {
  return a.id === b.id || a.spkiPin === b.spkiPin;
}

function stored(engine: ForgottenEngine): StoredValue {
  return {
    ...(engine.failure.detail === "revoked" ? { revoked: true } : {}),
    id: engine.id,
    name: engine.name,
    hosts: [...engine.hosts],
    routes: {
      version: engine.routes.version,
      source: engine.routes.source,
      rows: engine.routes.rows.map(({ host, port, kind }) => ({ host, port, ...(typeof kind === "string" ? { kind } : {}) })),
      ...(engine.routes.app ? { app: { ...engine.routes.app } } : {}),
    },
    port: engine.port,
    spkiPin: engine.spkiPin,
    addedAt: engine.addedAt,
    ...(engine.deviceId === undefined ? {} : { deviceId: engine.deviceId }),
    ...(engine.lastConnectedAt === undefined ? {} : { lastConnectedAt: engine.lastConnectedAt }),
    // Kept to pair it again from anywhere; the store's file is for the owner only.
    ...(engine.tailcat === undefined ? {} : { tailcat: engine.tailcat }),
  };
}

/** How removing an engine went: `told` when the engine took `device.unpair`; otherwise it still has this device. */
export interface RemovedEngine {
  readonly told: boolean;
}

/**
 * The user removes paired engine `engineId` (confirmed): `device.unpair` on its open session, if there is one,
 * waiting at most `EngineConnections.UNPAIR_NOTICE_MS`; then its connection is closed, which drops whatever it had
 * queued, and it leaves the registry, whether the engine took it or not. The other engines are not touched.
 */
export async function removeEngine(connections: EngineConnections, engineId: string): Promise<RemovedEngine> {
  let told = false;
  const connection = connections.get(engineId);
  if (connection !== undefined) {
    await connection.leave(async (session) => {
      try {
        await call(session, RpcMethods.DeviceUnpair, {}, EngineConnections.UNPAIR_NOTICE_MS);
        told = true;
      } catch (e) {
        if (!(e instanceof CallError)) throw e;
        // Not answered (gone meanwhile, or too slow): the engine keeps this device until revoked there.
      }
    });
  }
  await connections.unpair(engineId);
  return { told };
}

/** The engine's short fingerprint (`1A2B 3C4D 5E6F 7A8B`), as pairing showed it. */
export function shortFingerprint(spkiPin: string): string {
  return Spki.shortFingerprint(hexToBytes(spkiPin));
}

/** The engine's whole fingerprint: its 64 hex digits, upper case in groups of four. */
export function fullFingerprint(spkiPin: string): string {
  return (spkiPin.toUpperCase().match(/.{1,4}/g) ?? []).join(" ");
}
