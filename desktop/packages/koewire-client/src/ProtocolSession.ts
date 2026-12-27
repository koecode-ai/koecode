import {
  type Capability,
  type ChatWatchParams,
  type EngineInfo,
  type Frame,
  KoeValue,
  type KoeWireError,
  type RpcError,
  type RpcErrorCode,
  type RpcMethod,
  RpcMethods,
} from "@koecode/koewire";
import type { ConnectionError } from "./ConnectionError";
import type { EventQueue, ReadonlyState } from "./observable";
import { ProtocolTimeouts, type SessionContinuity } from "./SessionContext";
import type { TransportKind } from "./transport";

/** The params or the result of a call, as they travel: a free map. */
export type RpcFields = ReadonlyMap<string, KoeValue>;

const NO_FIELDS: RpcFields = new Map();

/**
 * A protocol session with one engine over one connection (Android's `ProtocolSession`; `KoeWireSession` is
 * the only one here: the desktop app never speaks to a host older than KoeWire). Everything above the
 * connection only sees this.
 *
 * A session lives as long as its connection. What has to outlive it (the last `seq`, the `chat.watch`
 * subscription, the outbox of prompts) lives in the engine's {@link SessionContinuity}, and the next
 * session of that engine picks it up: it resyncs, watches again and resends.
 */
export interface ProtocolSession {
  readonly settings?: import("./host/RouteLearning").SessionSettings | undefined;
  readonly legacyForwardKey?: Promise<string | null> | undefined;

  /** The engine, as the handshake described it (KoeWire `welcome`). */
  readonly host: HostInfo;

  /** The chats it watches since it opened: the {@link SessionContinuity.chatWatch} its hello said. */
  readonly watching: ChatWatchParams | null;

  /** Open until the connection ends; then closed for good, with the reason. */
  readonly state: ReadonlyState<SessionState>;

  /**
   * Events (with their `seq`), stream frames and resync results, in order. One reader only; what arrives
   * before it reads is kept. It ends when the session closes.
   */
  readonly events: EventQueue<SessionEvent>;

  /** What this session keeps for the next one of the same engine. */
  readonly continuity: SessionContinuity;

  /**
   * Calls `method` on the engine and returns its answer. Rejects with a {@link CallError}: `remote` with
   * the engine's error, `timeout` after `timeoutMs`
   * ({@link ProtocolTimeouts.DEFAULT_CALL_MS} unless said), `disconnected` when the connection ends first.
   */
  call(method: string, params?: RpcFields, timeoutMs?: number): Promise<Answer<RpcFields>>;

  /** Sends a stream frame (`terminal.in`, `voice.handoff`). Rejects `disconnected` when closed. */
  send(frame: Frame): Promise<void>;

  /** Ends the session and its connection. Pending calls fail as `disconnected`. */
  close(): void;
}

/** What the handshake told about the engine. */
export interface HostInfo {
  /** The protocol of this connection (`welcome.protocol_version`). */
  readonly protocolVersion: number;
  /** Whether the engine trusts this client. False only while pairing. */
  readonly authenticated: boolean;
  /** The engine's identity. */
  readonly engine: EngineInfo;
  /** The engine's version (`auth_status.app_version`). */
  readonly appVersion: string;
  /** The engine machine's name (`auth_status.hostname`). */
  readonly hostName: string | undefined;
  /** The id the engine gives this connection. */
  readonly clientId: string;
  /** This device's id on the engine, when it has one (a paired remote engine). */
  readonly deviceId: string | undefined;
  /**
   * This device as the engine names it where a terminal is open (`welcome.terminal_device`): the same on every
   * connection of this device. Undefined while the engine does not trust this device.
   */
  readonly terminalDevice?: string | undefined;
  /** What the engine announced (`welcome.capabilities`). */
  readonly capabilities: ReadonlySet<Capability>;
  /** The largest frame either side may send. */
  readonly maxFrameBytes: number;
  /** The engine's event sequence number when the session opened. */
  readonly lastSeq: number;
  /** How the connection is carried: the local socket, TCP, or TCP through a forward (`connectionRole` reads it). */
  readonly transport: TransportKind;
}

/** The life of a {@link ProtocolSession}. `error` is null when the app closed it. */
export type SessionState = { readonly kind: "open" } | { readonly kind: "closed"; readonly error: ConnectionError | null };

export const SESSION_OPEN: SessionState = Object.freeze({ kind: "open" });

/** What a session delivers, in order. */
export type SessionEvent =
  /** An event (`session.*`, `project.*`, `chat.upsert`, `engine.notice`), with its `seq`. */
  | { readonly kind: "event"; readonly frame: Frame; readonly seq: number }
  /** A stream frame (`terminal.*`, `voice.handoff`…): live only, no `seq`, never replayed. */
  | { readonly kind: "stream"; readonly frame: Frame }
  /**
   * The end of the resync asked for when the session opened. With `gap` the engine could not replay what
   * was missed: the state reloads with `session.list` (and `project.list`, `chat.history`).
   */
  | { readonly kind: "resynced"; readonly lastSeq: number; readonly replayed: number; readonly gap: boolean };

export type CallErrorKind =
  /** The engine answered with an error (`error`). */
  | "remote"
  /** No answer within the timeout (`timeoutMs`). */
  | "timeout"
  /** The connection ended before the answer (`reason` is null when the app closed it). */
  | "disconnected"
  /** A prompt of the outbox that could not be delivered within its time to live (`timeoutMs`). */
  | "expired"
  /** The engine answered, but its result does not read as the schema's. */
  | "malformed";

/** Why a {@link ProtocolSession.call} failed (Android's `CallException`). */
export class CallError extends Error {
  readonly kind: CallErrorKind;
  readonly method: string;
  /** `remote`: the engine's error. */
  readonly error: RpcError | undefined;
  /** `timeout`: how long it waited; `expired`: the time to live. */
  readonly timeoutMs: number | undefined;
  /** `disconnected`: why the connection ended; null when the app closed it. */
  readonly reason: ConnectionError | null;
  /**
   * `disconnected`: the call had been sent (or was being sent), so the engine may have done it;
   * otherwise it never left.
   */
  readonly inFlight: boolean;

  private constructor(
    kind: CallErrorKind,
    method: string,
    message: string,
    o: { error?: RpcError; timeoutMs?: number; reason?: ConnectionError | null; inFlight?: boolean; cause?: unknown } = {},
  ) {
    super(message, o.cause === undefined ? undefined : { cause: o.cause });
    this.name = "CallError";
    this.kind = kind;
    this.method = method;
    this.error = o.error;
    this.timeoutMs = o.timeoutMs;
    this.reason = o.reason ?? null;
    this.inFlight = o.inFlight ?? false;
  }

  /** `remote`: the engine's error code. */
  get code(): RpcErrorCode | undefined {
    return this.error?.code;
  }

  /**
   * Whether the engine may have done the call although no answer came: it left and its answer did not
   * arrive in time, or the connection dropped with it on its way.
   */
  get mayHaveArrived(): boolean {
    return this.kind === "timeout" || (this.kind === "disconnected" && this.inFlight);
  }

  static remote(method: string, error: RpcError): CallError {
    return new CallError("remote", method, `${method} failed: ${error.code}: ${error.message}`, { error });
  }

  static timeout(method: string, timeoutMs: number): CallError {
    return new CallError("timeout", method, `${method}: no answer in ${timeoutMs} ms`, { timeoutMs });
  }

  static disconnected(method: string, reason: ConnectionError | null, inFlight = false): CallError {
    return new CallError("disconnected", method, `${method}: disconnected${reason === null ? "" : ` (${reason.message})`}`, {
      reason,
      inFlight,
      cause: reason ?? undefined,
    });
  }

  static expired(method: string, ttlMs: number): CallError {
    return new CallError("expired", method, `${method}: not delivered in ${ttlMs} ms`, { timeoutMs: ttlMs });
  }

  static malformed(method: string, cause: KoeWireError): CallError {
    return new CallError("malformed", method, `${method}: malformed result: ${cause.message}`, { cause });
  }
}

export function isOpen(session: ProtocolSession): boolean {
  return session.state.value.kind === "open";
}

/** What the engine answered, and the `seq` of its last event when it began the call: later events are not in it. */
export interface Answer<R> {
  readonly result: R;
  readonly asOfSeq: number;
}

/** Calls a method of the schema with its typed params and result (`malformed` when the result does not read). */
export async function call<P, R>(session: ProtocolSession, method: RpcMethod<P, R>, params: P, timeoutMs?: number): Promise<R> {
  return (await ask(session, method, params, timeoutMs)).result;
}

/** {@link call}, for what the engine's events keep up to date afterwards. */
export async function ask<P, R>(
  session: ProtocolSession,
  method: RpcMethod<P, R>,
  params: P,
  timeoutMs: number = ProtocolTimeouts.DEFAULT_CALL_MS,
): Promise<Answer<R>> {
  const { result, asOfSeq } = await session.call(method.name, KoeValue.asMap(method.params.toValue(params)) ?? NO_FIELDS, timeoutMs);
  try {
    return { result: method.result.fromValue(KoeValue.obj(result)), asOfSeq };
  } catch (e) {
    if (isWireError(e)) throw CallError.malformed(method.name, e);
    throw e;
  }
}

function isWireError(e: unknown): e is KoeWireError {
  return e instanceof Error && e.name === "KoeWireError";
}

/**
 * Chooses which chats arrive (`chat.watch`) and remembers it, so the next session of this engine watches
 * the same ones again when it opens.
 */
export async function watchChats(session: ProtocolSession, params: ChatWatchParams): Promise<void> {
  session.continuity.chatWatch = params;
  await call(session, RpcMethods.ChatWatch, params);
}

/**
 * Whether a connection with this `chat.watch` receives the `chat.upsert`s of `sessionId`
 * (protocol/schema/koewire/README.md «Which chats arrive»): none without a watch (null here),
 * every one with `all: true`, else those of `session_ids` (compared without case).
 */
export function chatWatchCovers(watch: ChatWatchParams | null, sessionId: string): boolean {
  if (watch === null) return false;
  if (watch.all === true) return true;
  const wanted = sessionId.toLowerCase();
  return (watch.sessionIds ?? []).some((id) => id.toLowerCase() === wanted);
}
