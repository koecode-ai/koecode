import { RouteLearning } from "./RouteLearning";
import { connectRound } from "./ConnectionRound";
import { ConnectionError } from "../ConnectionError";
import { type ConnectionLogger, NO_LOGGER, monotonicMs } from "../ConnectionLogger";
import type { FrameChannel, TransportDialer } from "../FrameChannel";
import { type ReadonlyState, StateValue } from "../observable";
import { KoeWireSession } from "../KoeWireSession";
import { CallError, type HostInfo, type ProtocolSession } from "../ProtocolSession";
import { type ClientDescription, type DeviceRpcResponder, NO_DEVICE_RPC, ProtocolTimeouts, SessionContinuity } from "../SessionContext";
import { type EngineId, type EngineTarget, OWN_ENGINE_ID, type TransportKind } from "../transport";
import { Backoff, type ReconnectPolicy } from "./Backoff";
import type { EngineRegistry } from "./EngineRegistry";
import type { ForwardSource, PairingForward } from "./RemoteForwards";

/** The connection state of one engine, as the screens show it. */
export type HostState =
  /** Not connecting. `error` says why it stopped when it was not the app's choice (the engine unpaired this device). */
  | { readonly kind: "disconnected"; readonly error: ConnectionError | null; readonly abandoned?: true }
  /** Asking the core to open the connection, or in the handshake. */
  | { readonly kind: "connecting" }
  /**
   * Open through `host` (of a remote engine's; none through the own engine's forward, `transport` `forward`,
   * which the screens call remote access and never show as its local address); `info` is what the handshake told.
   */
  | { readonly kind: "connected"; readonly host: string | undefined; readonly transport: TransportKind; readonly info: HostInfo }
  /** The last attempt failed with `error` (or the connection dropped); the next one in `retryInMs`. */
  | { readonly kind: "unreachable"; readonly error: ConnectionError; readonly retryInMs: number; readonly dropped?: true }
  /** The engine cannot be spoken to (`error`: incompatible protocol…): no retry until the user asks. */
  | { readonly kind: "incompatible"; readonly error: ConnectionError };

const DISCONNECTED: HostState = Object.freeze({ kind: "disconnected", error: null });

/** The mark of the desktop app on the local socket's WebSocket upgrade: the engine gives it the role `desktop_app`. */
export const DESKTOP_APP_HEADERS: Readonly<Record<string, string>> = Object.freeze({ "Koe-Client": "desktop_app" });

export interface HostConnectionOptions {
  readonly engineId: EngineId;
  readonly registry: EngineRegistry;
  readonly dialer: TransportDialer;
  /** What the app tells the engine in its `hello`, read at every connection (the device name may change). */
  readonly client: () => ClientDescription;
  readonly policy?: ReconnectPolicy;
  readonly timeouts?: ProtocolTimeouts;
  /** Milliseconds since 1970, for the registry's `lastConnectedAt`. */
  readonly wallClock?: () => number;
  /** Monotonic milliseconds, for connection deadlines and the outbox. */
  readonly clock?: () => number;
  readonly logger?: ConnectionLogger;
  /** Who answers this engine's calls to the client. */
  readonly deviceRpc?: DeviceRpcResponder;
  /** The extra headers of the upgrade for a target ({@link DESKTOP_APP_HEADERS} on the local socket unless said). */
  readonly headers?: (target: EngineTarget) => Readonly<Record<string, string>> | undefined;
  /** Where a remote engine with a remote access address gets a local forward to it (none: only its hosts). */
  readonly forwards?: ForwardSource;
}

interface Run {
  cancelled: boolean;
  controller: AbortController;
  wake: (() => void) | null;
  hostsOnly?: boolean;
}

type Attempt = { readonly forward?: PairingForward; readonly channel: FrameChannel; readonly session: KoeWireSession } | { readonly error: ConnectionError };

/** One generation per explicit connection, with continuity across retries and path changes. */
export class HostConnection {
  readonly engineId: EngineId;

  /** What survives this engine's reconnections. */
  readonly continuity: SessionContinuity;

  private readonly registry: EngineRegistry;
  private readonly dialer: TransportDialer;
  private readonly client: () => ClientDescription;
  private round = 0;
  private readonly backoff: Backoff;
  private readonly timeouts: ProtocolTimeouts;
  private readonly wallClock: () => number;
  private readonly clock: () => number;
  private readonly logger: ConnectionLogger;
  private readonly deviceRpc: DeviceRpcResponder;
  private readonly headers: (target: EngineTarget) => Readonly<Record<string, string>> | undefined;
  private readonly forwards: ForwardSource | undefined;

  private loop: Run | null = null;
  private suspended = false;
  private resumeRequested = false;
  private waitingForRoutes = false;
  /** While {@link leave} tells the engine: {@link connect} does nothing. */
  private leaving = false;
  private closed = false;

  private readonly mutableState = new StateValue<HostState>(DISCONNECTED);
  private readonly mutableSession = new StateValue<ProtocolSession | null>(null);
  private readonly openedListeners = new Set<(session: ProtocolSession) => void>();
  private lastOpened: ProtocolSession | null = null;

  constructor(o: HostConnectionOptions) {
    this.engineId = o.engineId;
    this.registry = o.registry;
    this.dialer = o.dialer;
    this.client = o.client;
    this.backoff = new Backoff(o.policy);
    this.timeouts = o.timeouts ?? ProtocolTimeouts.defaults;
    this.wallClock = o.wallClock ?? Date.now;
    this.clock = o.clock ?? monotonicMs;
    this.logger = o.logger ?? NO_LOGGER;
    this.deviceRpc = o.deviceRpc ?? NO_DEVICE_RPC;
    this.headers = o.headers ?? ((target) => (target.kind === "unix" ? DESKTOP_APP_HEADERS : undefined));
    this.forwards = o.forwards;
    this.continuity = new SessionContinuity({ clock: this.clock, logger: this.logger });
  }

  get state(): ReadonlyState<HostState> {
    return this.mutableState;
  }

  /** The open protocol session, null while not connected. */
  get session(): ReadonlyState<ProtocolSession | null> {
    return this.mutableSession;
  }

  /**
   * Hears every protocol session this engine opens, in order, none skipped however fast they come and go
   * ({@link session} keeps only the current one); a new listener starts with the last one opened, if
   * any. The state applies each one's events in turn, so every event received is applied.
   */
  onOpened(listener: (session: ProtocolSession) => void): () => void {
    this.openedListeners.add(listener);
    if (this.lastOpened !== null) listener(this.lastOpened);
    return () => this.openedListeners.delete(listener);
  }

  /** Whether it is trying to keep the engine connected (connected, connecting or waiting to retry). */
  get isRunning(): boolean {
    return this.loop !== null;
  }

  /**
   * Starts keeping the engine connected (the user's «Connect», or the app starting). Already running, it
   * retries now. Also leaves `incompatible`.
   */
  connect(): void {
    if (this.leaving || this.closed) return;
    if (this.suspended) {
      this.resumeRequested = true;
      return;
    }
    this.waitingForRoutes = false;
    this.backoff.reset();
    if (this.loop) this.end("restart");
    const run: Run = { cancelled: false, controller: new AbortController(), wake: null };
    this.loop = run;
    void this.run(run);
  }

  /** Only a route-less engine waits here. A terminal refusal or explicit stop stays stopped. */
  routesAvailable(): void {
    if (this.waitingForRoutes) this.connect();
  }

  /** A newly visible pairing still needs a manual retry after a terminal refusal. */
  restoreRefusal(state: Extract<HostState, { kind: "incompatible" }>): void {
    this.mutableState.set(state);
  }

  suspend(): void {
    if (this.engineId === OWN_ENGINE_ID || this.suspended) return;
    this.suspended = true;
    this.resumeRequested = this.isRunning || this.waitingForRoutes;
    if (this.resumeRequested) this.end("stop");
  }

  resume(): void {
    if (!this.suspended) return;
    this.suspended = false;
    const requested = this.resumeRequested;
    this.resumeRequested = false;
    if (requested) this.connect();
  }

  networkChanged(): void {
    if (this.engineId !== OWN_ENGINE_ID && this.loop) this.connect();
  }

  wakeUp(): void {
    if (this.loop?.wake) this.connect();
  }

  forwardsReady(): void {
    if (this.loop?.hostsOnly || this.loop?.wake) this.connect();
  }

  /** Stops and closes the connection; the state keeps the error of an engine that unpaired this device. */
  disconnect(): void {
    this.resumeRequested = false;
    this.end("stop");
  }

  private end(action: "restart" | "stop"): void {
    this.waitingForRoutes = false;
    const run = this.loop;
    this.loop = null;
    if (run !== null) {
      this.cancel(run);
      this.logger("connection_control", { action, round: this.round });
    }
    this.lastOpened = null;
    this.mutableSession.value?.close();
    this.mutableSession.set(null);
    if (this.mutableState.value.kind !== "disconnected") this.mutableState.set(DISCONNECTED);
  }

  /**
   * The user unpairs this engine: `tell` it on the open session, if there is one, then {@link disconnect}.
   * The session stops being this engine's first, so the close the engine answers with (`revoked`) is not
   * taken for the engine forgetting this device, and nothing connects it again meanwhile. An engine that
   * cannot be told is left as it is. It ends disconnected however `tell` ends.
   */
  async leave(tell: (session: ProtocolSession) => Promise<unknown>): Promise<void> {
    this.leaving = true;
    const run = this.loop;
    this.loop = null;
    try {
      const session = this.mutableSession.value;
      if (session !== null) {
        try {
          await tell(session);
        } catch (e) {
          if (!(e instanceof CallError)) throw e;
          this.logger("host_unpair_unanswered", { engine_id: this.engineId, error: e.kind });
        }
      }
    } finally {
      if (run !== null) this.cancel(run);
      this.disconnect();
      this.leaving = false;
    }
  }

  /** Disconnects and connects again (the engine's pin, addresses, port or socket changed). */
  restart(): void {
    this.disconnect();
    this.connect();
  }

  /** Disconnects for good (the engine left the registry). */
  close(): void {
    this.disconnect();
    this.closed = true;
  }

  // --- The loop -----------------------------------------------------------------------------------------

  private cancel(run: Run): void {
    run.cancelled = true;
    if (run.wake) {
      this.logger("connection_control", { action: "cancelWait", round: this.round });
      run.wake();
    }
    run.controller.abort();
    if (this.engineId === OWN_ENGINE_ID) this.dialer.cancel(this.engineId);
  }

  // The registry serializes writes. Waiting for the last includes every preceding snapshot.
  private savingRoutes: Promise<void> | null = null;

  private persistRoutes(write: Promise<unknown>): Promise<void> {
    const saved = write.catch(() => this.logger("route_save_failed", { engine_id: this.engineId }));
    const done = Promise.all([this.savingRoutes, saved]).then(() => {});
    this.savingRoutes = done;
    void done.then(() => {
      if (this.savingRoutes === done) this.savingRoutes = null;
    });
    return done;
  }

  private async run(run: Run): Promise<void> {
    try {
      while (this.loop === run) {
        if (this.savingRoutes) await this.savingRoutes;
        if (this.loop !== run) return;
        const entry = this.registry.get(this.engineId);
        if (!entry) return this.publish(run, DISCONNECTED);
        this.publish(run, { kind: "connecting" });
        if (this.loop !== run) return;
        const context = {
          routes: new RouteLearning(this.registry, entry, write => this.persistRoutes(write), this.forwards, this.logger),
          client: this.client(), mode: "paired" as const, continuity: this.continuity,
          timeouts: this.timeouts, logger: this.logger, engineId: this.engineId, deviceRpc: this.deviceRpc,
        };
        let attempt: Attempt;
        try {
          if (entry.kind === "own") {
            if (!entry.socket) return this.publish(run, DISCONNECTED);
            const target = { kind: "unix" as const, path: entry.socket };
            const headers = this.headers(target);
            const channel = await this.dialer.dial(this.engineId, target, headers ? { headers } : {});
            if (run.cancelled) return channel.close();
            attempt = { channel, session: await KoeWireSession.open(channel, context) };
          } else {
            const direct = this.registry.directRoutes(entry.id);
            const forward = this.forwards?.lease(entry.id) ?? null;
            run.hostsOnly = !forward;
            if (!direct.length && !entry.tailcat) {
              this.waitingForRoutes = true;
              this.logger("connection_round", { engine_id: entry.id, round: ++this.round });
              this.logger("connection_control", { action: "idle", round: this.round });
              return this.publish(run, { kind: "disconnected", error: null, abandoned: true });
            }
            attempt = await connectRound({ engineId: entry.id, round: ++this.round, direct, forward,
              dialer: this.dialer, pin: entry.spkiPin,
              context,
              clock: this.clock, signal: run.controller.signal });
          }
        } catch (e) {
          attempt = { error: asConnectionError(e) };
        }
        run.hostsOnly = false;
        if (this.loop !== run) {
          if ("session" in attempt) attempt.session.close();
          return;
        }
        let error: ConnectionError;
        if ("session" in attempt) {
          this.backoff.reset();
          const ended = await this.serve(attempt.channel, attempt.session, run, attempt.forward);
          if (this.loop !== run) return;
          if (ended === null) return this.publish(run, DISCONNECTED);
          error = ended;
        } else {
          error = attempt.error;
        }
        if (this.stopsOn(error, run)) return;
        const wait = this.backoff.next();
        this.logger("host_retry", { engine_id: this.engineId, error: error.kind, wait_ms: wait });
        this.publish(run, { kind: "unreachable", error, retryInMs: wait, ...("session" in attempt ? { dropped: true as const } : {}) });
        if (this.loop !== run) return;
        await this.sleep(wait, run);
        if (run.cancelled) return;
      }
    } finally {
      if (this.loop === run) this.loop = null;
    }
  }

  /** Waits `ms`, less when the run is woken or cancelled. */
  private sleep(ms: number, run: Run): Promise<void> {
    return new Promise((resolve) => {
      const timer = setTimeout(done, ms);
      function done(): void {
        clearTimeout(timer);
        run.wake = null;
        resolve();
      }
      run.wake = done;
    });
  }

  private activeForward: PairingForward | undefined;

  async forwardPeer(): Promise<"direct" | "relay" | null> {
    return this.activeForward?.peer?.() ?? null;
  }

  private activeChannel?: FrameChannel | undefined;

  async directNetwork(): Promise<string | null> {
    return this.activeChannel?.directNetwork?.() ?? null;
  }

  /** Publishes the open session and waits for its end: its error, or null when the app closed it. */
  private async serve(channel: FrameChannel, session: KoeWireSession, run: Run, forward?: PairingForward): Promise<ConnectionError | null> {
    const info = session.host;
    try {
      this.mutableSession.set(session);
      if (this.loop !== run) return null;
      this.lastOpened = session;
      for (const listener of [...this.openedListeners]) {
        listener(session);
        if (this.loop !== run) return null;
      }
      this.registry.markConnected(
        this.engineId,
        this.wallClock(),
        info.engine.engineName,
        this.engineId === OWN_ENGINE_ID ? info.engine.engineId : undefined,
        info.engine.engineColor,
      );
      this.logger("host_connected", { engine_id: this.engineId, transport: channel.transport });
      this.activeChannel = channel;
      this.activeForward = forward;
      this.publish(run, { kind: "connected", host: channel.host, transport: channel.transport, info });
      const end = await session.state.first((state) => state.kind === "closed");
      if (this.savingRoutes) await this.savingRoutes;
      const error = end.kind === "closed" ? end.error : null;
      this.logger("host_disconnected", { engine_id: this.engineId, error: error?.kind });
      return error;
    } finally {
      if (this.activeChannel === channel) {
        this.activeChannel = undefined;
        this.activeForward = undefined;
      }
      if (this.mutableSession.value === session) this.mutableSession.set(null);
      session.close();
    }
  }

  /** Whether `error` ends the loop; if so, publishes why (and unpairs the engine when it forgot us). */
  private stopsOn(error: ConnectionError, run: Run): boolean {
    if (error.forgetsHost) {
      this.publish(run, { kind: "disconnected", error });
      // Only while this is still the engine's loop: an old one must not remove an engine just re-paired.
      if (this.loop === run) {
        // Removal can synchronously close this host. The terminal result already ended the round.
        this.loop = null;
        void this.registry.remove(this.engineId, error);
      }
      return true;
    }
    if (!error.reconnect) {
      this.loop = null;
      this.mutableState.set({ kind: "incompatible", error });
      return true;
    }
    return false;
  }

  /** Sets the state, unless `run` is no longer this engine's loop (disconnected meanwhile). */
  private publish(run: Run, state: HostState): void {
    if (this.loop === run) this.mutableState.set(state);
  }
}

function asConnectionError(e: unknown): ConnectionError {
  return e instanceof ConnectionError ? e : ConnectionError.connectionLost(`Connection failed: ${e instanceof Error ? e.message : String(e)}`, e);
}
