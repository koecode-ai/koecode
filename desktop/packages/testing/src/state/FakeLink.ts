import {
  type Answer,
  CallError,
  ConnectionError,
  EventQueue,
  type HostInfo,
  type HostState,
  type ProtocolSession,
  SESSION_OPEN,
  SessionContinuity,
  type SessionEvent,
  type SessionState,
  StateValue,
  type TransportKind,
} from "@koe/koewire-client";
import { ClientDispatcher, ClientStore, type EngineLink, EngineStore, type EngineStoreOptions } from "@koe/state";
import { type Frame, messageType } from "@koecode/koewire";
import { FakeRpcError, type RpcFields } from "../rpc";
import type { FakeHost } from "./FakeHost";

/** What the handshake of a session over `fake` would tell: its computer, its capabilities, who this device is where terminals are open and its `seq`, over the local socket unless said. */
export function fakeHostInfo(fake: FakeHost, transport: TransportKind = "unix"): HostInfo {
  return {
    protocolVersion: 5,
    authenticated: true,
    engine: {
      engineId: fake.engineId,
      engineName: fake.engineId,
      kind: "linux",
      os: "linux",
      arch: "arm64",
      engineVersion: "0.4.0",
      ...(fake.machine === undefined ? {} : { machine: fake.machine }),
    },
    appVersion: "0.4.0",
    hostName: fake.engineId,
    clientId: `c-${fake.engineId}`,
    deviceId: `d-${fake.engineId}`,
    // Read when asked: the fake's terminals may come after the session opened (the state reads it when a session opens).
    get terminalDevice() {
      return fake.terminalDevice;
    },
    capabilities: fake.capabilities,
    maxFrameBytes: 1 << 20,
    lastSeq: fake.seq,
    transport,
  };
}

/**
 * A protocol session over a {@link FakeHost} (Android's `FakeSession`): events and stream frames pushed
 * by the test, calls answered by the host, frames sent kept in {@link sent}. An error the host answers
 * (`FakeRpcError`) reaches the caller as the client's remote error (`CallError` of kind `remote`).
 */
export class FakeSession implements ProtocolSession {
  readonly host: HostInfo;
  readonly continuity: SessionContinuity;
  readonly watching: SessionContinuity["chatWatch"];
  readonly events = new EventQueue<SessionEvent>();
  readonly sent: Frame[] = [];

  private readonly fake: FakeHost;
  private readonly mutableState = new StateValue<SessionState>(SESSION_OPEN);

  constructor(fake: FakeHost, continuity: SessionContinuity, host: HostInfo = fakeHostInfo(fake)) {
    this.fake = fake;
    this.continuity = continuity;
    this.watching = continuity.chatWatch;
    this.host = host;
    fake.openSessions.add(this);
  }

  get state(): StateValue<SessionState> {
    return this.mutableState;
  }

  /** An event of the engine: `frame` with its `seq` (the builders number them). */
  emit(frame: Frame): void {
    this.events.push({ kind: "event", frame, seq: frame.seq ?? 0 });
  }

  /** A stream frame (`terminal.out`…): no `seq`. */
  stream(frame: Frame): void {
    this.events.push({ kind: "stream", frame });
  }

  /** The end of a resync, with or without a gap. */
  resynced(gap: boolean): void {
    this.events.push({ kind: "resynced", lastSeq: this.fake.seq, replayed: 0, gap });
  }

  async call(method: string, params?: RpcFields): Promise<Answer<RpcFields>> {
    if (this.mutableState.value.kind !== "open") throw CallError.disconnected(method, null);
    try {
      const asOfSeq = this.fake.seq;
      return { result: await this.fake.answer(method, params, this), asOfSeq };
    } catch (e) {
      if (!(e instanceof FakeRpcError)) throw e;
      throw CallError.remote(method, {
        code: e.code,
        message: e.message,
        ...(e.detail === undefined ? {} : { detail: e.detail }),
        ...(e.retryAfterMs === undefined ? {} : { retryAfterMs: e.retryAfterMs }),
      });
    }
  }

  send(frame: Frame): Promise<void> {
    if (this.mutableState.value.kind !== "open") return Promise.reject(CallError.disconnected(messageType(frame.message), null));
    this.sent.push(frame);
    this.fake.heard(frame, this);
    return Promise.resolve();
  }

  close(): void {
    this.fake.openSessions.delete(this);
    this.mutableState.set({ kind: "closed", error: null });
    this.events.close();
  }
}

/**
 * An engine's connection the test drives (Android's `FakeLink`): {@link connect} opens a
 * {@link FakeSession}, {@link drop} loses it. It starts connecting, as a connection the app just started.
 */
export class FakeLink implements EngineLink {
  readonly fake: FakeHost;
  readonly continuity: SessionContinuity;
  readonly state = new StateValue<HostState>({ kind: "connecting" });
  readonly session = new StateValue<ProtocolSession | null>(null);

  private readonly listeners = new Set<(session: ProtocolSession) => void>();
  private lastOpened: ProtocolSession | null = null;

  /** `clock`: monotonic milliseconds, for the outbox's time to live (`Date.now` follows Vitest's fake timers). */
  constructor(fake: FakeHost, clock: () => number = () => Date.now()) {
    this.fake = fake;
    this.continuity = new SessionContinuity({ clock });
  }

  get engineId(): string {
    return this.fake.engineId;
  }

  /** The session open now. */
  get current(): FakeSession {
    const session = this.session.value;
    if (!(session instanceof FakeSession)) throw new Error(`${this.engineId} is not connected`);
    return session;
  }

  onOpened(listener: (session: ProtocolSession) => void): () => void {
    this.listeners.add(listener);
    if (this.lastOpened !== null) listener(this.lastOpened);
    return () => this.listeners.delete(listener);
  }

  /** Opens a session; `transport`: the local socket unless said. */
  connect(o: { transport?: TransportKind } = {}): FakeSession {
    return this.open(new FakeSession(this.fake, this.continuity, fakeHostInfo(this.fake, o.transport)));
  }

  /** `opened`'s handshake is done: the link takes it. */
  open(opened: FakeSession): FakeSession {
    this.session.set(opened);
    this.lastOpened = opened;
    for (const listener of [...this.listeners]) listener(opened);
    this.state.set({ kind: "connected", host: `host-${this.engineId}`, transport: opened.host.transport, info: opened.host });
    return opened;
  }

  /** The app stops the connection (`HostConnection.disconnect`): the session closes and the engine reads as disconnected. */
  disconnect(): void {
    this.session.value?.close();
    this.session.set(null);
    this.state.set({ kind: "disconnected", error: null });
  }

  /** Loses the connection: the session closes and the engine reads as unreachable, about to retry. */
  drop(): void {
    this.session.value?.close();
    this.session.set(null);
    this.state.set({ kind: "unreachable", error: ConnectionError.connectionLost("dropped"), retryInMs: 1_000 });
  }
}

/**
 * Lets everything already set in motion run: every promise chain of the stores and the fakes, to its end
 * or to its next wait on a timer or a gate (Android's `runCurrent`). It does not move the clock, so it
 * works the same under Vitest's fake timers.
 */
export async function settle(): Promise<void> {
  for (let i = 0; i < 200; i++) await Promise.resolve();
}

/** A `ClientStore` holding `stores` as they are (for the dispatcher over one store). */
export function clientOf(...stores: EngineStore[]): ClientStore {
  const byLink = new Map(stores.map((store) => [store.link, store]));
  const entries = new StateValue(stores.map((store) => ({ engineId: store.engineId, name: store.engineId, kind: undefined, link: store.link })));
  return new ClientStore(entries, (link) => {
    const store = byLink.get(link);
    if (store === undefined) throw new Error(`no store for ${link.engineId}`);
    return store;
  });
}

/** A store against `host`, with a `dispatcher` over it. */
export class StoreRig {
  readonly host: FakeHost;
  readonly link: FakeLink;
  readonly store: EngineStore;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;

  constructor(host: FakeHost, link: FakeLink, store: EngineStore, client: ClientStore, dispatcher: ClientDispatcher) {
    this.host = host;
    this.link = link;
    this.store = store;
    this.client = client;
    this.dispatcher = dispatcher;
  }

  /** The session open now. */
  get session(): FakeSession {
    return this.link.current;
  }
}

/**
 * The {@link StoreRig} of `host`, connected unless `connect` is false, and the calls of its start
 * forgotten. `dispatcher` makes the dispatcher (the default one, unless a test needs its clock or its
 * message ids).
 */
export async function storeRig(
  host: FakeHost,
  o: { connect?: boolean; store?: EngineStoreOptions; dispatcher?: (client: ClientStore) => ClientDispatcher } = {},
): Promise<StoreRig> {
  const link = new FakeLink(host);
  // The role of the fake's local socket is Linux's (`desktop_app`) on every machine, unless a test says.
  const store = new EngineStore(link, { os: "linux", ...o.store });
  if (o.connect !== false) link.connect();
  const client = clientOf(store);
  const rig = new StoreRig(host, link, store, client, (o.dispatcher ?? ((c) => new ClientDispatcher(c)))(client));
  await settle();
  host.calls.length = 0;
  return rig;
}
