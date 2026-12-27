import {
  type Capability,
  type ChatWatchParams,
  type ClientInfo,
  type DeviceCapability,
  type RpcErrorCode,
  RpcMethods,
  type Session,
  type SessionSendParams,
  type SessionSendResult,
} from "@koecode/koewire";
import { type ConnectionLogger, NO_LOGGER, monotonicMs } from "./ConnectionLogger";
import { promptBytes } from "./promptImages";
import { Deferred, StateValue } from "./observable";
import { CallError, type ProtocolSession, type RpcFields, call, isOpen } from "./ProtocolSession";

/** What the app is, as it tells every engine (KoeWire `hello.client`, `pairing.claim.client`). */
export interface ClientDescription {
  /** This computer's name, shown in the engine's device list. */
  readonly deviceName: string;
  readonly appVersion: string;
  /** `Ubuntu 24.04`. */
  readonly osVersion?: string;
  readonly deviceModel?: string;
  /** The KoeWire capabilities the app announces (`hello.capabilities`). */
  readonly capabilities?: readonly Capability[];
  /** The device calls the app answers (`hello.device_capabilities`). */
  readonly deviceCapabilities?: readonly DeviceCapability[];
}

/** `client` as KoeWire's `ClientInfo`: always the kind `desktop_app`. */
export function toClientInfo(client: ClientDescription): ClientInfo {
  return {
    kind: "desktop_app",
    deviceName: client.deviceName,
    appVersion: client.appVersion,
    ...(client.osVersion === undefined ? {} : { osVersion: client.osVersion }),
    ...(client.deviceModel === undefined ? {} : { deviceModel: client.deviceModel }),
  };
}

/**
 * Why a connection is opened.
 * - `paired`: to the own engine or a paired one: an unauthenticated answer means it forgot this device.
 * - `pairing`: to pair: the engine is expected to answer unauthenticated, and the caller then claims.
 */
export type SessionMode = "paired" | "pairing";

/** The protocol's timings. */
export interface ProtocolTimeouts {
  /** A call without an answer in this time fails as `timeout`. */
  readonly callMs: number;
  /** One deadline from channel open through the validated welcome. */
  readonly handshakeMs: number;
}

export const ProtocolTimeouts = {
  DEFAULT_CALL_MS: 15_000,
  DEFAULT_HANDSHAKE_MS: 10_000,
  OUTBOX_TTL_MS: 120_000,
  defaults: Object.freeze({ callMs: 15_000, handshakeMs: 10_000 }) as ProtocolTimeouts,
} as const;

/** What a device call answers. */
export type DeviceAnswer =
  | { readonly kind: "result"; readonly value: RpcFields }
  /** `message`: protocol text (English, never shown). */
  | { readonly kind: "error"; readonly code: RpcErrorCode; readonly message: string }
  /** Not served: `unknown_method`. */
  | { readonly kind: "unknown" };

/**
 * Answers the engine's calls to this client (device RPC; Android's `DeviceRpcResponder`). The sessions
 * hand it every `rpc` of a paired engine, off the read path and through `answerSafely`: it has
 * `DEVICE_RPC_TIMEOUT_MS` to answer, and past it (`signal` is aborted then) or when it rejects, the engine
 * gets `internal`. The app's responder is the `DeviceRpcDispatcher` of the features' handlers.
 */
export type DeviceRpcResponder = (engineId: string, method: string, params: RpcFields | undefined, signal: AbortSignal) => Promise<DeviceAnswer>;

/** Serves nothing: every call is `unknown_method` (pairing sessions, tests). */
export const NO_DEVICE_RPC: DeviceRpcResponder = () => Promise.resolve({ kind: "unknown" });

/** Everything a protocol session needs besides its connection. */
export interface SessionContext {
  readonly routes?: import("./host/RouteLearning").RouteLearning;
  readonly client: ClientDescription;
  readonly mode: SessionMode;
  /** The engine's memory between sessions; one per engine, owned by its `HostConnection`. */
  readonly continuity: SessionContinuity;
  readonly timeouts?: ProtocolTimeouts;
  readonly logger?: ConnectionLogger;
  /** The engine's id as the app knows it (`own`, or its `engine_id`); absent while pairing. */
  readonly engineId?: string;
  /** Who answers the engine's calls to this client; nobody while pairing. */
  readonly deviceRpc?: DeviceRpcResponder;
}

/**
 * Where an engine's event sequence is: the last `seq` received, and the engine run it belongs to
 * (`welcome.boot_id`: `seq` starts again from 0 when the engine restarts). No `bootId` when the engine
 * never sent one.
 */
export interface SeqPosition {
  readonly seq: number;
  readonly bootId: string | undefined;
}

/** Before any event: the first session starts from the engine's own position instead of resyncing. */
export function isUnset(position: SeqPosition): boolean {
  return position.seq === 0 && position.bootId === undefined;
}

/**
 * What one engine's sessions hand to the next one (Android's `SessionContinuity`): the sequence
 * {@link position}, the `chat.watch` subscription and the outbox of prompts. One per engine, kept by its
 * `HostConnection` across reconnections; a new pairing starts a new one.
 *
 * The position moves when an event is received, in the session's reader, in order with the events
 * themselves: the state applies every session's events in order, none skipped, so what was received is
 * applied.
 */
export class SessionContinuity {
  private at: SeqPosition = { seq: 0, bootId: undefined };

  /** The last `chat.watch`, said by the hello of every new session; null watches none. */
  chatWatch: ChatWatchParams | null = null;

  /** The prompts not yet delivered. */
  readonly outbox: Outbox;

  constructor(o: { outboxTtlMs?: number; /** Monotonic milliseconds. */ clock?: () => number; logger?: ConnectionLogger } = {}) {
    this.outbox = new Outbox(o.outboxTtlMs ?? ProtocolTimeouts.OUTBOX_TTL_MS, o.clock ?? monotonicMs, o.logger ?? NO_LOGGER);
  }

  /** The last event received from this engine, and its engine run. A new session resyncs from it. */
  get position(): SeqPosition {
    return this.at;
  }

  /** The last event `seq` received from this engine; 0 before any. */
  get lastSeq(): number {
    return this.at.seq;
  }

  /**
   * Sends a prompt (`session.send`) through the {@link outbox}, over `session` when the engine is
   * connected, or queued for its next session when it is not (null). When the connection drops before
   * the answer, the next session of this engine resends it with the same `message_id` (idempotent),
   * until it is delivered or the outbox's time to live passes (`expired`). An engine's error is thrown
   * as `remote` and not retried.
   */
  sendPrompt(params: SessionSendParams, session: ProtocolSession | null): Promise<SessionSendResult> {
    return this.outbox.submit(params, session);
  }

  /** An event arrived: `seq` only ever moves forward. */
  recordSeq(seq: number): void {
    this.admit(seq);
  }

  /**
   * `seq` becomes the position if it is above it, in one step: false when it was received already, also
   * by another connection to the same engine at the same time.
   */
  admit(seq: number): boolean {
    if (seq <= this.at.seq) return false;
    this.at = { seq, bootId: this.at.bootId };
    return true;
  }

  /**
   * The engine said where its sequence is: the first `welcome`, one after a restart, a `resync_complete`
   * with a gap. `bootId` is the run it belongs to (the current one unless given; `null` for none).
   */
  resetSeq(seq: number, bootId?: string | null): void {
    this.at = { seq, bootId: bootId === undefined ? this.at.bootId : (bootId ?? undefined) };
  }
}

class OutboxEntry {
  readonly result = new Deferred<SessionSendResult>();
  /** Starting a delivery and expiring exclude each other. */
  private inFlight = false;
  private readonly createdAt: number;
  private timer: ReturnType<typeof setTimeout> | undefined;

  readonly params: SessionSendParams;
  private readonly ttlMs: number;
  private readonly clock: () => number;
  private readonly onSettled: (entry: OutboxEntry) => void;

  constructor(params: SessionSendParams, ttlMs: number, clock: () => number, onSettled: (entry: OutboxEntry) => void) {
    this.params = params;
    this.ttlMs = ttlMs;
    this.clock = clock;
    this.onSettled = onSettled;
    this.createdAt = clock();
    // Past its time it expires, unless a delivery runs: that one settles it when it ends.
    this.timer = setTimeout(() => this.expireIfIdle(), Math.max(0, ttlMs));
  }

  /** How long it may still wait, in ms. */
  remainingMs(): number {
    return this.ttlMs - (this.clock() - this.createdAt);
  }

  /** Starts a delivery, unless one runs or it was settled; past its time it expires instead. */
  begin(): boolean {
    if (this.result.isCompleted || this.inFlight) return false;
    if (this.remainingMs() <= 0) return this.expire();
    this.inFlight = true;
    return true;
  }

  /** A delivery ended; if the prompt's time ran out meanwhile and it got no answer, it expires. */
  end(): void {
    this.inFlight = false;
    if (this.remainingMs() <= 0) this.expire();
  }

  /** Expires the prompt unless a delivery runs. */
  expireIfIdle(): void {
    if (!this.inFlight) this.expire();
  }

  complete(result: SessionSendResult): void {
    if (this.result.resolve(result)) this.settled();
  }

  fail(error: unknown): void {
    if (this.result.reject(error)) this.settled();
  }

  private expire(): false {
    this.fail(CallError.expired(RpcMethods.SessionSend.name, this.ttlMs));
    return false;
  }

  private settled(): void {
    clearTimeout(this.timer);
    this.timer = undefined;
    this.onSettled(this);
  }
}

/**
 * Prompts (`session.send`) waiting for their answer, kept across reconnections for its time to live
 * (120 s; Android's `Outbox`). `session.send` is idempotent by `message_id`, so a prompt resent (after a
 * dropped connection, or a call that timed out) is never duplicated.
 *
 * A prompt has at most one delivery running. One that ends without an answer hands the prompt to the
 * session open now: the same one after a timeout, the next one after a dropped connection. A prompt only
 * expires while no delivery runs: one in flight when its time runs out settles it when it ends, so a
 * late answer is not reported as `expired` (and then resent by the user as a duplicate).
 */
export class Outbox {
  readonly sessions = new StateValue<{ connection: ProtocolSession; rows: ReadonlyMap<string, Session> } | null>(null);

  private waitForImages(connection: ProtocolSession, sessionId: string): Promise<void> {
    return new Promise((resolve, reject) => {
      let started = false;
      const finish = (error?: Error) => {
        clearTimeout(timer);
        stopRows();
        stopConnection();
        if (error) reject(error);
        else resolve();
      };
      const unavailable = () => finish(Error("session_image_channel_unsupported"));
      const check = () => {
        if (!isOpen(connection)) return finish(CallError.disconnected("session.send", null));
        const snapshot = this.sessions.value;
        if (snapshot?.connection !== connection) return;
        const target = snapshot.rows.get(sessionId);
        if (!target) return unavailable();
        if (target.status === "running") {
          if (target.imageInput) return finish();
        } else if (!started && target.status === "stopped") {
          started = true;
          void call(connection, RpcMethods.SessionStart, { sessionId }).catch(finish);
        }
      };
      const timer = setTimeout(unavailable, 30000);
      const stopRows = this.sessions.subscribe(check);
      const stopConnection = connection.state.subscribe(check);
      check();
    });
  }

  private readonly entries = new Map<string, OutboxEntry>();
  /** The last session that flushed: prompts submitted or handed off while it is open go through it. */
  private current: ProtocolSession | null = null;

  private readonly ttlMs: number;
  private readonly clock: () => number;
  private readonly logger: ConnectionLogger;

  constructor(ttlMs: number, clock: () => number, logger: ConnectionLogger = NO_LOGGER) {
    this.ttlMs = ttlMs;
    this.clock = clock;
    this.logger = logger;
  }

  /** How many prompts are waiting. */
  size(): number {
    return this.entries.size;
  }

  /** The `message_id`s waiting, oldest first. */
  pending(): string[] {
    return [...this.entries.keys()];
  }

  /**
   * Queues `params` (or joins the prompt already queued with its `message_id`), sends it now if `session`
   * or the last session that flushed is open, and waits for the answer from whichever session delivers
   * it. Without an open session (the engine is not connected) it only waits: the next session of the
   * engine flushes it.
   */
  submit(params: SessionSendParams, session: ProtocolSession | null): Promise<SessionSendResult> {
    let entry = this.entries.get(params.messageId);
    if (entry === undefined) {
      entry = new OutboxEntry(params, this.ttlMs, this.clock, (settled) => {
        if (this.entries.get(params.messageId) === settled) this.entries.delete(params.messageId);
      });
      this.entries.set(params.messageId, entry);
    }
    const target = session !== null && isOpen(session) ? session : this.current !== null && isOpen(this.current) ? this.current : null;
    if (target !== null) void this.deliver(entry, target);
    return entry.result.promise;
  }

  /**
   * Resends every prompt still waiting through `session`, just opened (each protocol session does it
   * once its handshake is done); the expired ones expire.
   */
  flush(session: ProtocolSession): void {
    this.current = session;
    for (const entry of [...this.entries.values()]) void this.deliver(entry, session);
  }

  private async deliver(entry: OutboxEntry, session: ProtocolSession): Promise<void> {
    // A reconnect or another flush can race this waiter. Only the head
    // of each session may start, and begin() claims it exactly once.
    for (const prior of this.entries.values()) {
      if (prior === entry) break;
      if (prior.params.sessionId !== entry.params.sessionId) continue;
      const resume = () => {
        if (isOpen(session)) void this.deliver(entry, session);
      };
      void prior.result.promise.then(resume, resume);
      return;
    }
    if (!entry.begin()) return;
    let tryAgain = false;
    try {
      if (entry.params.images?.length) {
        const sessionId = entry.params.sessionId;
        if (promptBytes(entry.params) > session.host.maxFrameBytes) throw Error("session_image_refused");
        await this.waitForImages(session, sessionId);
      }
      entry.complete(await call(session, RpcMethods.SessionSend, entry.params));
    } catch (e) {
      if (!(e instanceof CallError)) {
        // Not the connection's doing (the params do not encode…): resending would not help.
        this.logger("outbox_delivery_failed", { message_id: entry.params.messageId, error: String(e) });
        entry.fail(e);
      } else if (e.kind === "remote") {
        // The engine refused it (a session that no longer exists…): resending would not help.
        entry.fail(e);
      } else if (e.kind === "timeout") {
        tryAgain = true;
      }
      // Disconnected: the next session of this engine sends it.
    } finally {
      entry.end();
      if (!entry.result.isCompleted) this.handOff(entry, session, tryAgain);
    }
  }

  /**
   * A delivery over `failed` ended without an answer: the session open now tries again, `failed` itself
   * only when `tryAgain` (it timed out and it is still open).
   */
  private handOff(entry: OutboxEntry, failed: ProtocolSession, tryAgain: boolean): void {
    const next = this.current;
    if (next !== null && isOpen(next) && (next !== failed || tryAgain)) void this.deliver(entry, next);
  }
}
