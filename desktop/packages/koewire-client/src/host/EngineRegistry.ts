import type { DirectAddress } from "@koecode/koewire";
import { type EngineRoutes, type Endpoint, directSnapshot, endpoint, engineRows, readRoutes, validPort } from "./EngineRoutes";
import type { ConnectionError } from "../ConnectionError";
import { type ConnectionLogger, NO_LOGGER } from "../ConnectionLogger";
import { Emitter, type ReadonlyState, StateValue } from "../observable";
import { PairingLink } from "./PairingLink";
import { type EngineId, OWN_ENGINE_ID } from "../transport";

/**
 * The engine of this computer: always in the registry, always first, never removed. Its id is
 * the constant `own`, so the selection and the layouts saved for it survive
 * a change of its identity; its real `engine_id` is kept to tell that a remote engine is the same one.
 */
export interface OwnEngine {
  readonly kind: "own";
  readonly id: typeof OWN_ENGINE_ID;
  /** Its `engine_id`, as its last `welcome` said. */
  readonly engineId?: string;
  /** Its name (`engine_name`), as its last `welcome` said. */
  readonly name?: string;
  /** Its colour, as it last said it. */
  readonly color?: string;
  /** Milliseconds since 1970-01-01 UTC. */
  readonly lastConnectedAt?: number;
  /** Its Unix socket, as the supervisor says (not stored); without it, it cannot be dialled yet. */
  readonly socket?: string;
}

/**
 * A paired remote engine (Android's `PairedEngine`), as stored in the app's data.
 *
 * - `id`: the engine's `engine_id`.
 * - `hosts`: projection of the source rows for older callers. Dial the snapshot for effective ports.
 * - `port`: original service port, independent of changes to the direct routes.
 * - `tailcat`: its remote access address (the `tc` of its link, or what `remote.tailcat` answered), reached
 *   through a forward of the own engine. A bearer secret: never logged, kept in files for the owner only.
 * - `spkiPin`: the SHA-256 of the engine's SPKI, 64 hex digits: the only check of the server on every
 *   connection.
 * - `deviceId`: this client's id on the engine.
 * - `addedAt`, `lastConnectedAt`: milliseconds since 1970-01-01 UTC.
 * - `color`: its colour, as it last said it, so the lists show it while it is offline.
 */
export interface PairedEngine {
  readonly kind: "remote";
  readonly id: string;
  readonly name: string;
  readonly color?: string;
  readonly routes: EngineRoutes;
  readonly hosts: readonly string[];
  readonly port: number;
  readonly spkiPin: string;
  readonly deviceId?: string;
  readonly addedAt: number;
  readonly lastConnectedAt?: number;
  readonly tailcat?: string;
}

/** An engine of the registry. */
export type EngineEntry = OwnEngine | PairedEngine;

/** A paired engine as who pairs gives it; {@link pairedEngine} checks it. */
export type PairedEngineInput = Omit<PairedEngine, "kind" | "routes"> & { readonly routes?: EngineRoutes; readonly kind?: "remote" };

function validId(id: unknown): id is string {
  return typeof id === "string" && /^[a-zA-Z0-9_-]+$/.test(id);
}

/** `input` as a {@link PairedEngine} (its pin in lower case), or an error saying what is wrong with it. */
export function pairedEngine(input: PairedEngineInput): PairedEngine {
  if (!validId(input.id) || (input.deviceId !== undefined && !validId(input.deviceId))) throw new Error("Invalid id");
  if (input.id === OWN_ENGINE_ID) throw new Error(`"${OWN_ENGINE_ID}" is the id of the engine of this computer`);
  if (input.hosts.some((host) => host.trim() === "")) throw new Error(`Empty host for ${input.id}`);
  if (input.tailcat !== undefined && !PairingLink.isTailcatAddress(input.tailcat)) {
    // Not the address itself: it stays out of logs.
    throw new Error(`Bad remote access address for ${input.id}`);
  }
  if (!validPort(input.port)) throw new Error(`Bad port: ${input.port}`);
  if (!/^[0-9a-fA-F]{64}$/.test(input.spkiPin)) throw new Error("Invalid SPKI pin");
  const routes = input.routes === undefined
    ? { version: 1, source: "link", rows: input.hosts.map(host => ({ host, port: input.port })) } as const
    : readRoutes(input.routes, input.port);
  const hosts = routes.rows.map(row => row.host);
  // A stored pairing can lose its only tunnel before receiving any direct announcement.
  if (!hosts.length && !input.tailcat && !input.routes) throw new Error("Missing routes");
  return { ...input, kind: "remote", routes, hosts, spkiPin: input.spkiPin.toLowerCase() };
}

/** Whether `other` is dialled differently (another pin, hosts or port): its connection starts again. */
export function dialsDifferently(engine: EngineEntry, other: EngineEntry): boolean {
  if (engine.kind === "own") return other.kind !== "own" || engine.socket !== other.socket;
  if (other.kind === "own") return true;
  return engine.spkiPin !== other.spkiPin || engine.port !== other.port || (other.routes.source !== "engine" && engine.hosts.join("\n") !== other.hosts.join("\n"));
}

/** An engine that left the registry, and why (`reason` null: the user unpaired it). */
export interface HostRemoved {
  readonly engine: PairedEngine;
  readonly reason: ConnectionError | null;
}

/** What the registry stores (`engines.json`): `{version: 2, own, engines}`. */
export interface StoredEngines {
  readonly version: number;
  readonly own?: { readonly engineId?: string; readonly name?: string; readonly color?: string; readonly lastConnectedAt?: number };
  readonly engines: readonly PairedEngine[];
}

/** Where the registry is kept. */
export interface EngineStore {
  /** What is stored; null when nothing is yet. */
  load(): Promise<StoredEngines | null>;
  /** Replaces everything stored. */
  save(contents: StoredEngines): void | Promise<void>;
}

/** The registry in memory (tests). */
export class InMemoryEngineStore implements EngineStore {
  contents: StoredEngines | null;
  /** How many times it was saved. */
  saves = 0;

  constructor(initial: readonly PairedEngineInput[] | StoredEngines = []) {
    this.contents = "version" in initial ? initial : { version: JsonEngineStore.VERSION, engines: initial.map(pairedEngine) };
  }

  load(): Promise<StoredEngines | null> {
    return Promise.resolve(this.contents);
  }

  save(contents: StoredEngines): void {
    this.saves++;
    this.contents = contents;
  }
}

/** A text file of the app's data (`@koe/platform` gives the real one; the tests, one in memory or on disk). */
export interface TextFile {
  /** Its text; null when it does not exist. */
  read(): Promise<string | null>;
  /** Replaces it atomically. */
  write(text: string): Promise<void>;
  /** Copy the original bytes under equivalent protection without removing the source. */
  backup(): Promise<void>;
}

/** The versioned registry. A future format stays read-only. Damaged data requires a backup before replacement. */
export class JsonEngineStore implements EngineStore {
  static readonly FILE_NAME = "engines.json";
  static readonly VERSION = 2;

  private blocked = true;
  private needsBackup = false;
  private readonly file: TextFile;
  private readonly logger: ConnectionLogger;

  constructor(file: TextFile, logger: ConnectionLogger = NO_LOGGER) {
    this.file = file;
    this.logger = logger;
  }

  async load(): Promise<StoredEngines | null> {
    this.blocked = true;
    let text: string | null;
    try {
      text = await this.file.read();
    } catch {
      this.logger("engine_store_read_failed");
      return null;
    }
    this.needsBackup = false;
    this.blocked = false;
    if (text === null) return null;
    let json: { version?: unknown; own?: unknown; engines?: unknown };
    try {
      json = JSON.parse(text);
      if (typeof json !== "object" || json === null || Array.isArray(json)) throw new Error();
      if (json.version !== 1 && json.version !== JsonEngineStore.VERSION) {
        this.blocked = true;
        this.logger("engine_store_unsupported");
        return null;
      }
      if (!Array.isArray(json.engines)) throw new Error();
    } catch {
      this.logger("engine_store_unreadable");
      this.needsBackup = true;
      return null;
    }

    const own = readOwn(json.own);
    if (json.own !== undefined && (!json.own || typeof json.own !== "object" || Object.keys(own).length !== Object.keys(json.own).length)) this.needsBackup = true;
    const engines: PairedEngine[] = [];
    const legacy = json.version === 1;
    for (const raw of json.engines) {
      if (!legacy && raw?.routes?.version > 1) this.blocked = true;
      try {
        const engine = readEngine(raw, legacy);
        if (engine.id === own.engineId || engines.some(e => e.id === engine.id || e.spkiPin === engine.spkiPin)) throw new Error();
        if (raw.tailcat !== engine.tailcat || raw.color !== engine.color || raw.lastConnectedAt !== engine.lastConnectedAt) this.needsBackup = true;
        engines.push(engine);
      } catch {
        this.needsBackup = true;
        this.logger("engine_store_entry_skipped");
      }
    }
    const contents = { version: JsonEngineStore.VERSION, own, engines };
    if (legacy && !this.blocked) {
      try {
        await this.save(contents);
      } catch {
        // The original still supplies usable rows. A later write or restart retries migration.
        this.logger("engine_store_upgrade_failed");
      }
    }
    return contents;
  }

  async save(contents: StoredEngines): Promise<void> {
    if (this.blocked) throw new Error("Registry unavailable");
    if (this.needsBackup) {
      await this.file.backup();
      this.needsBackup = false;
    }
    await this.file.write(`${JSON.stringify(contents, null, 2)}\n`);
  }
}

function readOwn(raw: unknown): NonNullable<StoredEngines["own"]> {
  const o = (typeof raw === "object" && raw !== null ? raw : {}) as Record<string, unknown>;
  return {
    ...(validId(o.engineId) ? { engineId: o.engineId } : {}),
    ...(typeof o.name === "string" ? { name: o.name } : {}),
    ...(typeof o.color === "string" ? { color: o.color } : {}),
    ...(typeof o.lastConnectedAt === "number" ? { lastConnectedAt: o.lastConnectedAt } : {}),
  };
}

function readEngine(raw: unknown, legacy: boolean): PairedEngine {
  const o = (typeof raw === "object" && raw !== null ? raw : {}) as Record<string, unknown>;
  const text = (name: string): string => {
    const value = o[name];
    if (typeof value !== "string") throw new Error(`engine without ${name}`);
    return value;
  };
  const number = (name: string): number => {
    const value = o[name];
    if (typeof value !== "number") throw new Error(`engine without ${name}`);
    return value;
  };
  if (!Array.isArray(o.hosts) || !o.hosts.every((h) => typeof h === "string")) throw new Error("engine without hosts");
  if (o.deviceId !== undefined && !validId(o.deviceId)) throw new Error("Invalid device id");
  const port = number("port");
  const routes: EngineRoutes = legacy
    ? { version: 1, source: "legacy", rows: o.hosts.map(host => ({ host, port })) }
    : o.routes as EngineRoutes;
  if (!routes) throw new Error("Missing routes");
  // An address that is not valid any more is dropped, not the engine: its hosts still reach it.
  const tailcat = typeof o.tailcat === "string" && PairingLink.isTailcatAddress(o.tailcat) ? o.tailcat : undefined;
  if (legacy && !o.hosts.length && !tailcat) throw new Error("Missing legacy routes");
  return pairedEngine({
    id: text("id"),
    name: text("name"),
    hosts: o.hosts as string[],
    port,
    routes,
    spkiPin: text("spkiPin"),
    addedAt: number("addedAt"),
    ...(typeof o.deviceId === "string" ? { deviceId: o.deviceId } : {}),
    ...(typeof o.color === "string" ? { color: o.color } : {}),
    ...(typeof o.lastConnectedAt === "number" ? { lastConnectedAt: o.lastConnectedAt } : {}),
    ...(tailcat === undefined ? {} : { tailcat }),
  });
}

/**
 * The engines of the app (Android's `EngineRegistry`): the engine of this computer, implicit and
 * first, and the paired remote ones in the order they were added, kept in an {@link EngineStore}.
 *
 * - Pairing an engine again updates it, never duplicates it: the same `id`, or the same pinned SPKI (the
 *   same server under another id), is the same engine. A remote engine whose id is the own engine's
 *   `engine_id` is the own engine: it is not added.
 * - Unpairing is per engine and never global: a revoked device or an unauthenticated answer remove that
 *   engine only. The own engine is never removed.
 * - The client identity is one for every remote engine and lives in the Rust core (`koe-connections`):
 *   the registry never deletes it.
 *
 * Each mutation reads the last committed state and publishes only after save succeeds. {@link saved} waits for it.
 *
 * {@link shown} is what the app uses: every engine while several are allowed
 * (the account has Pro, {@link allowSeveral}), otherwise the own engine only. The paired ones stay stored, untouched,
 * and come back as they were when several are allowed again: they are hidden, never removed.
 */
export class EngineRegistry {
  private readonly state: StateValue<readonly EngineEntry[]>;
  private readonly severalState = new StateValue(false);
  private readonly shownState: StateValue<readonly EngineEntry[]>;
  private readonly hiddenState: StateValue<readonly PairedEngine[]>;
  private readonly changes: (() => void)[] = [];
  private saving: Promise<void> = Promise.resolve();
  private saveError: unknown = null;

  /** Engines as they leave, for the screens to tell the user why. */
  readonly removed = new Emitter<HostRemoved>();

  private readonly store: EngineStore;
  private readonly logger: ConnectionLogger;

  constructor(store: EngineStore, initial: StoredEngines | null = null, logger: ConnectionLogger = NO_LOGGER) {
    this.store = store;
    this.logger = logger;
    const own: OwnEngine = { kind: "own", id: OWN_ENGINE_ID, ...(initial?.own ?? {}) };
    const engines: PairedEngine[] = [];
    // What is stored is not trusted to have no duplicates.
    for (const engine of initial?.engines ?? []) {
      if (engine.id === own.engineId || engines.some((e) => e.id === engine.id || e.spkiPin === engine.spkiPin)) continue;
      engines.push(engine);
    }
    this.state = new StateValue<readonly EngineEntry[]>([own, ...engines]);
    this.shownState = new StateValue(EngineRegistry.shownOf(this.state.value, false));
    this.hiddenState = new StateValue(EngineRegistry.hiddenOf(this.state.value, this.shownState.value));
    this.state.subscribe(() => this.showAgain());
  }

  /** The engines shown of `entries`: all of them while several are allowed, otherwise the own engine only. */
  static shownOf(entries: readonly EngineEntry[], several: boolean): readonly EngineEntry[] {
    return several ? entries : entries.filter((engine) => engine.kind === "own");
  }

  /**
   * The engines the app connects to and shows: all of {@link entries} while several are allowed, otherwise the own
   * engine. Everything that opens a connection, lists the engines or follows their state reads this.
   */
  get shown(): ReadonlyState<readonly EngineEntry[]> {
    return this.shownState;
  }

  /** The paired engines left out of {@link shown}, in the order they were added: kept, never connected. */
  static hiddenOf(entries: readonly EngineEntry[], shown: readonly EngineEntry[]): readonly PairedEngine[] {
    return entries.filter((engine): engine is PairedEngine => engine.kind === "remote" && !shown.includes(engine));
  }

  /**
   * The paired engines out of view while only the own engine is allowed: never connected, but listed as needing Pro
   * where the engines are listed, so that none disappears without a trace.
   */
  get hidden(): ReadonlyState<readonly PairedEngine[]> {
    return this.hiddenState;
  }

  /** Whether more than one engine is shown: the account's Pro, which the app sets as it changes. */
  get several(): ReadonlyState<boolean> {
    return this.severalState;
  }

  /** Allows several engines, or only the own one: the one input of {@link shown}. */
  allowSeveral(allowed: boolean): void {
    if (this.severalState.value === allowed) return;
    this.severalState.set(allowed);
    this.showAgain();
  }

  /**
   * Whether another engine may be paired: only while several are allowed. Without them the app works with the own
   * engine, and a paired one is hidden, so there is none to pair again either. Asked before anything is sent.
   */
  allowsPairing(): boolean {
    return this.severalState.value;
  }

  private showAgain(): void {
    const next = EngineRegistry.shownOf(this.state.value, this.severalState.value);
    const hidden = EngineRegistry.hiddenOf(this.state.value, next);
    const kept = this.hiddenState.value;
    if (hidden.length !== kept.length || hidden.some((engine, i) => engine !== kept[i])) this.hiddenState.set(hidden);
    const current = this.shownState.value;
    if (next.length === current.length && next.every((engine, i) => engine === current[i])) return;
    this.shownState.set(next);
  }

  /** The registry with what `store` holds. */
  static async load(store: EngineStore, logger: ConnectionLogger = NO_LOGGER): Promise<EngineRegistry> {
    return new EngineRegistry(store, await store.load(), logger);
  }

  /** Every engine: the own one first, then the paired ones in the order they were added. */
  get entries(): ReadonlyState<readonly EngineEntry[]> {
    return this.state;
  }

  /** The engine of this computer. */
  get own(): OwnEngine {
    return this.state.value[0] as OwnEngine;
  }

  /** The paired remote engines, in the order they were added. */
  get engines(): readonly PairedEngine[] {
    return this.state.value.slice(1) as PairedEngine[];
  }

  get(id: EngineId): EngineEntry | undefined {
    return this.state.value.find((e) => e.id === id);
  }

  /** The own engine's Unix socket, as the supervisor says it (null: none yet). Not stored. */
  setOwnSocket(socket: string | null): void {
    const { socket: _was, ...rest } = this.own;
    if (_was === (socket ?? undefined)) return;
    this.state.set([socket === null ? rest : { ...rest, socket }, ...this.engines]);
  }

  /** The next round's direct endpoints, in order. The tunnel still uses the original service port. */
  directRoutes(id: string): EngineRoutes["rows"] {
    const entry = this.get(id);
    return entry?.kind === "remote" ? directSnapshot(entry.routes) : [];
  }

  /** Pair again in place, keeping the date and independent routes of the same pinned identity. */
  upsert(input: PairedEngineInput): Promise<EngineEntry> {
    const engine = pairedEngine(input);
    return this.change<EngineEntry>(() => {
      if (engine.id === this.own.engineId) return { result: this.own };
      const current = this.engines;
      const existing = current.find(e => e.id === engine.id) ?? current.find(e => e.spkiPin === engine.spkiPin);
      if (!existing) return { result: engine, engines: [...current, engine] };
      const samePin = existing.spkiPin === engine.spkiPin;
      const tailcat = engine.tailcat ?? (samePin ? existing.tailcat : undefined);
      const app = samePin ? existing.routes.app : undefined;
      const stored = {
        ...engine, addedAt: existing.addedAt,
        ...(tailcat === undefined ? {} : { tailcat }),
        ...(app === undefined ? {} : { routes: { ...engine.routes, app } }),
      };
      return { result: stored, engines: current.map(e => e === existing ? stored : e) };
    });
  }

  private update(id: string, transform: (engine: PairedEngine) => PairedEngineInput | null): Promise<PairedEngine | null> {
    return this.change(() => {
      const current = this.engines;
      const existing = current.find(e => e.id === id);
      if (!existing) return { result: null };
      const input = transform(existing);
      if (!input) return { result: null };
      const changed = pairedEngine(input);
      if (JSON.stringify(changed) === JSON.stringify(existing)) return { result: existing };
      return { result: changed, engines: current.map(e => e === existing ? changed : e) };
    });
  }

  /** Only call from the authenticated winner. Recheck the binding inside the write queue. */
  replaceAddresses(id: string, pin: string, addresses: readonly DirectAddress[] | undefined): Promise<PairedEngine | null> {
    if (addresses === undefined) return Promise.resolve(null);
    let rows: DirectAddress[];
    try {
      rows = engineRows(addresses);
    } catch {
      return Promise.resolve(null);
    }
    return this.update(id, engine => engine.spkiPin !== pin.toLowerCase() ? null : {
      ...engine, routes: { ...engine.routes, source: "engine", rows },
    });
  }

  /** Edit the app's single extra destination without touching the source, even if shadowed. */
  setAppEndpoint(id: string, value: Endpoint | null, expected?: PairedEngine): Promise<PairedEngine | null> {
    const app = value === null ? {} : { app: endpoint(value) };
    return this.update(id, engine => {
      if (expected && (expected.spkiPin !== engine.spkiPin || expected.deviceId !== engine.deviceId)) return null;
      const { app: _old, ...source } = engine.routes;
      return { ...engine, routes: { ...source, ...app } };
    });
  }

  /** Update welcome metadata, removing a remote pairing if the own engine identifies itself. */
  markConnected(id: EngineId, at: number, name?: string, engineId?: string, color?: string): Promise<EngineEntry | null> {
    const named = name !== undefined && name.trim() !== "" ? name : undefined;
    if (id !== OWN_ENGINE_ID) {
      return this.update(id, ({ color: _old, ...e }) => ({
        ...e, lastConnectedAt: at, name: named ?? e.name, ...(color === undefined ? {} : { color }),
      }));
    }
    return this.change(() => {
      const { color: _old, ...before } = this.own;
      const own = {
        ...before, lastConnectedAt: at,
        ...(named === undefined ? {} : { name: named }),
        ...(engineId === undefined ? {} : { engineId }),
        ...(color === undefined ? {} : { color }),
      };
      const same = this.engines.find(e => e.id === own.engineId);
      return {
        result: own, own, engines: this.engines.filter(e => e !== same),
        ...(same ? { removed: { engine: same, reason: null } } : {}),
      };
    });
  }

  rename(id: EngineId, name: string): Promise<EngineEntry | null> {
    if (name.trim() === "") return Promise.resolve(null);
    if (id !== OWN_ENGINE_ID) return this.update(id, e => ({ ...e, name }));
    return this.change(() => {
      const own = { ...this.own, name };
      return { result: own, own };
    });
  }

  setColor(id: EngineId, color: string): Promise<EngineEntry | null> {
    if (id !== OWN_ENGINE_ID) return this.update(id, e => ({ ...e, color }));
    return this.change(() => {
      const own = { ...this.own, color };
      return { result: own, own };
    });
  }

  setTailcat(id: string, pin: string, tailcat: string | null): Promise<PairedEngine | null> {
    if (tailcat !== null && !PairingLink.isTailcatAddress(tailcat)) return Promise.resolve(null);
    return this.update(id, ({ tailcat: _old, ...e }) => {
      if (e.spkiPin !== pin.toLowerCase()) return null;
      return tailcat === null ? e : { ...e, tailcat };
    });
  }

  remove(id: string, reason: ConnectionError | null = null): Promise<boolean> {
    return this.change(() => {
      const engine = this.engines.find(e => e.id === id);
      if (!engine) return { result: false };
      return { result: true, engines: this.engines.filter(e => e !== engine), removed: { engine, reason } };
    });
  }

  /** Waits for queued changes, including fire-and-forget metadata writes. */
  async saved(): Promise<void> {
    await this.saving;
    const error = this.saveError;
    this.saveError = null;
    if (error !== null) throw error;
  }

  private change<T>(stage: () => {
    result: T;
    own?: OwnEngine;
    engines?: readonly PairedEngine[];
    removed?: HostRemoved;
  }): Promise<T> {
    // Enqueue before running. Even a synchronous store may notify an observer that writes again.
    const operation = new Promise<T>((resolve, reject) => {
      this.changes.push(async () => {
        try {
          const { result, own, engines, removed } = stage();
          if (own || engines) {
            const { socket: _socket, kind: _kind, id: _id, ...storedOwn } = own ?? this.own;
            const entries = engines ?? this.engines;
            const write = this.store.save({ version: JsonEngineStore.VERSION, own: storedOwn, engines: entries });
            if (write) await write;
            // The supervisor can change the socket while the file is being written.
            const current: OwnEngine = {
              kind: "own", id: OWN_ENGINE_ID, ...storedOwn,
              ...(this.own.socket === undefined ? {} : { socket: this.own.socket }),
            };
            this.state.set([own ? current : this.own, ...entries]);
            if (removed) this.removed.emit(removed);
          }
          resolve(result);
        } catch (error) {
          reject(error);
        } finally {
          this.changes.shift();
          this.changes[0]?.();
        }
      });
    });
    this.saving = operation.then(() => undefined, (e: unknown) => {
      this.saveError = e;
      this.logger("engine_store_failed");
    });
    if (this.changes.length === 1) this.changes[0]!();
    return operation;
  }
}
