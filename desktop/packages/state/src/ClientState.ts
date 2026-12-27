import {
  Emitter,
  type EngineConnections,
  type EngineEntry,
  type EngineId,
  type EngineRegistry,
  type HostState,
  NO_TUNNELS,
  type ReadonlyState,
  type SessionEvent,
  StateValue,
  type TunnelDemand,
} from "@koe/koewire-client";
import type { Session } from "@koecode/koewire";
import { type ConnectionSnapshot, projectConnection } from "./ConnectionPresentation";
import { SessionChat } from "./chat/SessionChat";
import type { EngineState } from "./EngineState";
import { type EngineLink, type EngineStatus, EngineStore, type EngineStoreOptions } from "./EngineStore";
import type { HeldListKind } from "./HeldList";
import type { MethodRef } from "./HostAction";
import type { Attention } from "./SessionFacts";
import type { SessionRef } from "./SessionRef";

/** Which engine an entry is: the one of this computer, or a paired remote one. */
export type EngineKind = "own" | "remote";

/** One engine as the screens see it: its name, its connection and its state. */
export class EngineView {
  readonly engineId: EngineId;
  /** The engine's name (the registry's); undefined for the own engine until it said one. */
  readonly name: string | undefined;
  readonly kind: EngineKind | undefined;
  /**
   * The engine's colour (`engine_color`, the registry's): the one it says, the same on every device; undefined from
   * an engine without colours or one never connected, which keeps its tag neutral.
   */
  readonly color: string | undefined;
  readonly snapshot: ConnectionSnapshot;
  readonly status: EngineStatus;
  /** The connection state underneath {@link status}. */
  readonly host: HostState;
  /** The engine's state. */
  readonly state: EngineState;

  constructor(
    engineId: EngineId,
    name: string | undefined,
    kind: EngineKind | undefined,
    status: EngineStatus,
    host: HostState,
    state: EngineState,
    color?: string,
    snapshot: ConnectionSnapshot = projectConnection(undefined, host, Date.now()),
  ) {
    this.engineId = engineId;
    this.name = name;
    this.kind = kind;
    this.color = color;
    this.snapshot = snapshot;
    this.status = status;
    this.host = host;
    this.state = state;
  }

  /** Open: actions can be sent now (otherwise they fail, or wait in the outbox). */
  get isConnected(): boolean {
    return this.status === "connected";
  }

  /**
   * Whether the lists have something of this engine (the iPhone's `HostConnections.listedEngineIds`): it is connected,
   * or its sessions or projects are still listed (one gone offline keeps its rows, dimmed). One that never connected
   * and lists nothing has nothing to tell apart.
   */
  get isListed(): boolean {
    return this.isConnected || this.state.sessions.size > 0 || this.state.projects.size > 0;
  }

  /** Whether this engine has `method`. */
  offers(method: MethodRef): boolean {
    return this.state.offers(method);
  }

  /** Whether `method` can be sent now: the engine is connected and has it. */
  canDo(method: MethodRef): boolean {
    return this.isConnected && this.offers(method);
  }
}

/** A session together with its address. */
export interface SessionItem {
  readonly ref: SessionRef;
  readonly session: Session;
  readonly attention: Attention | null;
}

/**
 * Every engine at once (Android's `ClientState`), in the registry's order, the own one first.
 * Each engine only changes its own part: one that drops or comes back leaves the others as they are.
 * Sessions are always named by {@link SessionRef}.
 */
export class ClientState {
  static readonly EMPTY = new ClientState();

  readonly engines: readonly EngineView[];

  constructor(engines: readonly EngineView[] = []) {
    this.engines = engines;
  }

  /**
   * The engines that count (the iPhone's `listedEngineIds`): those the lists have something of
   * ({@link EngineView.isListed}), in the registry's order. The one count the sidebar's headers and every engine
   * label follow.
   */
  get listedEngines(): EngineView[] {
    return this.engines.filter((engine) => engine.isListed);
  }

  /**
   * Whether the lists hold more than one engine's things (the iPhone's `listsSeveralEngines`): only then are the
   * engines told apart, with their headers and the engine labels.
   */
  get listsSeveralEngines(): boolean {
    return this.listedEngines.length > 1;
  }

  /** No engine at all: the empty state. */
  get isEmpty(): boolean {
    return this.engines.length === 0;
  }

  engine(engineId: EngineId): EngineView | undefined {
    return this.engines.find((engine) => engine.engineId === engineId);
  }

  session(ref: SessionRef): Session | undefined {
    return this.engine(ref.engineId)?.state.sessions.get(ref.sessionId);
  }

  /** The chat of `ref` held so far (empty and not loaded when none). */
  chat(ref: SessionRef): SessionChat {
    return this.engine(ref.engineId)?.state.chat(ref.sessionId) ?? SessionChat.EMPTY;
  }

  /** The list of `kind` for `key` on `engineId`, once a screen loaded it. */
  held<Key, List>(engineId: EngineId, kind: HeldListKind<Key, unknown, unknown, List>, key: Key): List | undefined {
    return this.engine(engineId)?.state.heldList(kind, key);
  }

  /** Whether engine `engineId` has `method`. */
  offers(engineId: EngineId, method: MethodRef): boolean {
    return this.engine(engineId)?.offers(method) === true;
  }

}

/** An engine of the registry with its connection, as {@link ClientStore} follows it (Android's `EngineEntry`). */
export interface EngineLinkEntry {
  readonly engineId: EngineId;
  readonly name: string | undefined;
  readonly kind: EngineKind | undefined;
  readonly color?: string | undefined;
  readonly link: EngineLink;
}

/** An engine's event, as {@link ClientStore.onEvent} hands it. */
export type EngineEventHandler = (engineId: EngineId, event: SessionEvent) => void;

/** Every pairing the app keeps, shown or not: what tells one from another, by engine id. */
export type EnginePairings = ReadonlyMap<EngineId, string>;

interface Held {
  entry: EngineLinkEntry;
  readonly store: EngineStore;
  view: EngineView;
  readonly stops: (() => void)[];
}

/**
 * One {@link EngineStore} per engine, following `entries` (an engine paired gets its store, an unpaired
 * one loses it), combined into {@link state} for the screens (Android's `ClientStore`).
 *
 * An engine may stop being followed for three reasons, told apart here for everyone:
 * - it lost its connection: its store stays, with its status;
 * - it is hidden (several engines are not allowed for now): it leaves {@link engineStores} and {@link state}, and comes
 *   back with a new store. What is live on it ends (watches, terminals); what the user has there is kept;
 * - its pairing is gone, removed or replaced by another one under the same id: {@link forgotten} says so, and only then
 *   what the user has there goes (unsaved text, a page's storage).
 */
export class ClientStore {
  private held: Held[] = [];
  private readonly mutableState = new StateValue<ClientState>(ClientState.EMPTY);
  private readonly mutableStores = new StateValue<readonly EngineStore[]>([]);
  private readonly forgottenEngines = new Emitter<EngineId>();
  private paired: EnginePairings;
  private readonly engineEvents = new Emitter<{ engineId: EngineId; event: SessionEvent }>();
  private readonly storeFactory: (link: EngineLink) => EngineStore;
  private readonly stops: (() => void)[] = [];
  private closed = false;

  /**
   * Where a user of loopback tunnels (a page of a remote engine) says to which engine it wants them, so that a
   * connection through the own engine's forward gets its tunnels forward (`EngineConnections.tunnels`); none without
   * connections.
   */
  readonly tunnels: TunnelDemand;

  constructor(
    entries: ReadonlyState<readonly EngineLinkEntry[]>,
    storeFactory: (link: EngineLink) => EngineStore = (link) => new EngineStore(link),
    /** What else ends with this store ({@link following}'s subscriptions). */
    onClose: readonly (() => void)[] = [],
    tunnels: TunnelDemand = NO_TUNNELS,
    /** The pairings kept, the hidden ones too; without it, an engine out of `entries` is one forgotten. */
    pairings?: ReadonlyState<EnginePairings>,
  ) {
    this.tunnels = tunnels;
    this.storeFactory = storeFactory;
    const listed = (next: readonly EngineLinkEntry[]): EnginePairings => new Map(next.map((entry) => [entry.engineId, ""]));
    this.paired = pairings?.value ?? listed(entries.value);
    this.stops.push(
      entries.subscribe((next) => {
        this.sync(next);
        if (pairings === undefined) this.keepPaired(listed(next));
      }),
      ...(pairings === undefined ? [] : [pairings.subscribe((next) => this.keepPaired(next))]),
      ...onClose,
    );
    this.sync(entries.value);
  }

  /** Every engine, combined. */
  get state(): ReadonlyState<ClientState> {
    return this.mutableState;
  }

  /** The store of `engineId`, while it is in the registry. */
  store(engineId: EngineId): EngineStore | undefined {
    return this.held.find((held) => held.entry.engineId === engineId)?.store;
  }

  /**
   * Whether the app may call `method` on engine `engineId` (`EngineState.canCall`): the one
   * answer the dispatcher and every screen use. False for an engine that is not in the registry.
   */
  canCall(engineId: EngineId, method: MethodRef): boolean {
    return this.store(engineId)?.state.value.canCall(method) === true;
  }

  /** Every store, in the registry's order. */
  stores(): EngineStore[] {
    return this.held.map((held) => held.store);
  }

  /** Every store, in the registry's order, as engines are paired and unpaired ({@link stores} now). */
  get engineStores(): ReadonlyState<readonly EngineStore[]> {
    return this.mutableStores;
  }

  /** The engines whose pairing is gone for good, as it goes: never one that is only hidden or disconnected. */
  get forgotten(): Pick<Emitter<EngineId>, "subscribe"> {
    return this.forgottenEngines;
  }

  /**
   * Hears the events of engine `engineId`, or of every engine (`*`), also of the ones paired later: each
   * one after its store applied it, in the same order (`EngineStore.events`). The function returned stops it.
   */
  onEvent(engineId: EngineId | "*", handler: EngineEventHandler): () => void {
    return this.engineEvents.subscribe((item) => {
      if (engineId === "*" || engineId === item.engineId) handler(item.engineId, item.event);
    });
  }

  /** Stops following every engine. */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    for (const stop of this.stops) stop();
    for (const held of this.held) this.release(held);
    this.held = [];
    this.mutableStores.set([]);
    this.mutableState.set(ClientState.EMPTY);
  }

  private release(held: Held): void {
    for (const stop of held.stops) stop();
    held.store.close();
  }

  private viewOf(entry: EngineLinkEntry, store: EngineStore): EngineView {
    return new EngineView(entry.engineId, entry.name, entry.kind, store.status.value, store.connection.value, store.state.value, entry.color, store.snapshot.value);
  }

  /** Engine `held` changed: only its view is made again. */
  private refresh(held: Held): void {
    if (!this.held.includes(held)) return;
    held.view = this.viewOf(held.entry, held.store);
    this.publish();
  }

  private publish(): void {
    const views = this.held.map((held) => held.view);
    const current = this.mutableState.value;
    // Nothing a screen sees changed (the registry saved a connection time): the same value.
    if (views.length === current.engines.length && views.every((view, index) => view === current.engines[index])) return;
    this.mutableState.set(views.length === 0 ? ClientState.EMPTY : new ClientState(views));
  }

  private keepPaired(next: EnginePairings): void {
    if (this.closed) return;
    const before = this.paired;
    this.paired = next;
    for (const [engineId, pairing] of before) if (next.get(engineId) !== pairing) this.forgottenEngines.emit(engineId);
  }

  private sync(entries: readonly EngineLinkEntry[]): void {
    if (this.closed) return;
    const current = this.held;
    const next = entries.map((entry): Held => {
      const existing = current.find((held) => held.entry.engineId === entry.engineId && held.entry.link === entry.link);
      if (existing !== undefined) {
        if (existing.entry.name !== entry.name || existing.entry.kind !== entry.kind || existing.entry.color !== entry.color) {
          existing.entry = entry;
          existing.view = this.viewOf(entry, existing.store);
        }
        return existing;
      }
      const store = this.storeFactory(entry.link);
      const held: Held = { entry, store, view: this.viewOf(entry, store), stops: [] };
      const refresh = (): void => this.refresh(held);
      held.stops.push(
        store.state.subscribe(refresh),
        store.status.subscribe(refresh),
        store.snapshot.subscribe(refresh),
        store.connection.subscribe(refresh),
        store.events.subscribe((event) => this.engineEvents.emit({ engineId: held.entry.engineId, event })),
      );
      return held;
    });
    this.held = next;
    for (const gone of current) if (!next.includes(gone)) this.release(gone);
    this.mutableStores.set(next.map((held) => held.store));
    this.publish();
  }

  /**
   * The app's wiring: a store per connection of `connections`, named as `registry` names its engine, the
   * own one first: the engines it shows ({@link EngineRegistry.shown}). `options` are every store's (the logger, the system the app runs on).
   */
  static following(connections: EngineConnections, registry: EngineRegistry, options: EngineStoreOptions = {}): ClientStore {
    // Visibility changes precede connection teardown. Keep just the presentation and last path for
    // this exact pairing. A replacement, even under the same id, cannot inherit either.
    const hidden = new WeakMap<object, ConnectionSnapshot>();
    const compute = (): EngineLinkEntry[] =>
      registry.shown.value.flatMap((engine) => {
        const link = connections.get(engine.id);
        return link === undefined ? [] : [{ engineId: engine.id, name: engine.name, kind: engine.kind, color: engine.color, link }];
      });
    const entries = new StateValue<readonly EngineLinkEntry[]>(compute());
    const follow = (): void => entries.set(compute());
    // A pairing is the engine's certificate: its name, colour, addresses or socket may change.
    const pairingsOf = (engines: readonly EngineEntry[]): EnginePairings => new Map(engines.map((engine) => [engine.id, engine.kind === "own" ? "" : engine.spkiPin]));
    const pairings = new StateValue(pairingsOf(registry.entries.value));
    const stopHidden = registry.hidden.subscribe((engines) => {
      for (const engine of engines) {
        const snapshot = client.store(engine.id)?.snapshot.value;
        if (snapshot) hidden.set(engine, projectConnection(snapshot, { kind: "disconnected", error: null }, Date.now()));
      }
    });
    const client = new ClientStore(
      entries,
      (link) => {
        const entry = registry.get(link.engineId);
        return new EngineStore(link, options, entry && hidden.get(entry));
      },
      [stopHidden, registry.shown.subscribe(follow), connections.connections.subscribe(follow), registry.entries.subscribe((engines) => pairings.set(pairingsOf(engines)))],
      connections.tunnels,
      pairings,
    );
    return client;
  }
}
